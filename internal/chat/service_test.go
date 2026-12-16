package chat

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/recommendation"
)

func floatPtr(v float64) *float64 { return &v }

func newTestCatalogAndEngine(t *testing.T) (*catalog.MemoryStore, *recommendation.Engine) {
	t.Helper()
	seedPath := filepath.Join("..", "..", "data", "seed.json")
	ds, err := catalog.LoadDatasetFromFile(seedPath)
	if err != nil {
		t.Fatalf("LoadDatasetFromFile: %v", err)
	}
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	return store, recommendation.NewEngine(store)
}

type mockClient struct {
	reply ModelReply
	err   error
}

func (m *mockClient) Generate(_ context.Context, _ InferenceInput) (ModelReply, error) {
	return m.reply, m.err
}

// Acceptance test from FRIDGE_MVP_PLAN.md §1:
// Asking "Nếu giữ nguyên 300 g thịt thì nấu được 4 phần theo công thức này không?"
// returns Go calculation missing 200 g pork belly and valid thit-kho-trung card.
func TestAcceptance_300gPorkQuestionWithGoGrounding(t *testing.T) {
	store, engine := newTestCatalogAndEngine(t)
	svc := NewService(store, engine, NewLocalGroundedClient())

	resp, err := svc.Reply(context.Background(), Request{
		TurnID:   "turn-1",
		Message:  "Nếu giữ nguyên 300 g thịt thì nấu được 4 phần theo công thức này không?",
		RecipeID: "thit-kho-trung",
		Servings: 4,
		Pantry: []recommendation.PantryItem{
			{IngredientID: "thit-ba-chi", Quantity: floatPtr(300), Unit: "g"},
			{IngredientID: "trung-ga", Quantity: floatPtr(4), Unit: "qua"},
			{IngredientID: "nuoc-dua", Quantity: floatPtr(400), Unit: "ml"},
			{IngredientID: "hanh-tim", Quantity: floatPtr(2), Unit: "cu"},
			{IngredientID: "nuoc-mam", Quantity: floatPtr(2), Unit: "thia-canh"},
			{IngredientID: "duong", Quantity: floatPtr(1), Unit: "thia-canh"},
			{IngredientID: "tieu"},
		},
	})
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if resp.Calculation == nil || resp.Calculation.Group != recommendation.GroupNeedMore {
		t.Fatalf("expected need_more calculation, got %+v", resp.Calculation)
	}
	if len(resp.Calculation.MissingItems) != 1 || *resp.Calculation.MissingItems[0].MissingQty != 200 {
		t.Fatalf("expected missing 200 g pork, got %+v", resp.Calculation.MissingItems)
	}
	if !strings.Contains(resp.Reply, "200 g") {
		t.Fatalf("expected reply to mention 200 g deficit, got %q", resp.Reply)
	}
	if len(resp.Recipes) != 1 || resp.Recipes[0].ID != "thit-kho-trung" {
		t.Fatalf("expected thit-kho-trung card, got %+v", resp.Recipes)
	}
}

// Verify Go strips hallucinated IDs and avoided recipes returned by an external model.
func TestServiceStripsHallucinatedAndAvoidedRecipes(t *testing.T) {
	store, engine := newTestCatalogAndEngine(t)
	mock := &mockClient{
		reply: ModelReply{
			ReplyText:           "Gợi ý món cho bạn.",
			ReferencedRecipeIDs: []string{"non-existent-id", "canh-rau-ngot", "rau-muong"},
		},
	}
	svc := NewService(store, engine, mock)

	resp, err := svc.Reply(context.Background(), Request{
		TurnID:  "turn-2",
		Message: "Hôm nay nấu gì?",
		Taste:   recommendation.TasteInput{Avoided: []string{"shrimp"}},
	})
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if len(resp.Recipes) != 1 || resp.Recipes[0].ID != "rau-muong" {
		t.Fatalf("expected only rau-muong after filtering hallucinated/avoided IDs, got %+v", resp.Recipes)
	}
}

func TestServicePropagatesTimeoutAndUnavailableErrors(t *testing.T) {
	store, engine := newTestCatalogAndEngine(t)

	timeoutSvc := NewService(store, engine, &mockClient{err: ErrInferenceTimeout})
	_, err := timeoutSvc.Reply(context.Background(), Request{TurnID: "t1", Message: "Xin chào"})
	if !errors.Is(err, ErrInferenceTimeout) {
		t.Fatalf("expected ErrInferenceTimeout, got %v", err)
	}

	downSvc := NewService(store, engine, &mockClient{err: ErrInferenceUnavailable})
	_, err = downSvc.Reply(context.Background(), Request{TurnID: "t2", Message: "Xin chào"})
	if !errors.Is(err, ErrInferenceUnavailable) {
		t.Fatalf("expected ErrInferenceUnavailable, got %v", err)
	}
}
