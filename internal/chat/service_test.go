package chat

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/nutrition"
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

type streamingMock struct {
	deltas []string
	reply  ModelReply
	err    error
}

func (m *streamingMock) Generate(_ context.Context, _ InferenceInput) (ModelReply, error) {
	return m.reply, m.err
}

func (m *streamingMock) GenerateStream(_ context.Context, _ InferenceInput, onDelta func(string) error) (ModelReply, error) {
	for _, d := range m.deltas {
		if err := onDelta(d); err != nil {
			return ModelReply{}, err
		}
	}
	return m.reply, m.err
}

func TestServiceReplyStreamDeltasAndFallback(t *testing.T) {
	store, engine := newTestCatalogAndEngine(t)
	// A simple catalog lookup falls back to the card only when no delta reached the client.
	lookup := Request{TurnID: "t3", Message: "cách nấu thịt kho trứng", RecipeID: "thit-kho-trung", Servings: 2}

	t.Run("fallback card without deltas", func(t *testing.T) {
		svc := NewService(store, engine, &streamingMock{err: ErrInferenceUnavailable})
		resp, err := svc.ReplyStream(t.Context(), lookup, func(string) error { return nil })
		if err != nil {
			t.Fatalf("ReplyStream: %v", err)
		}
		if len(resp.Recipes) != 1 || resp.Recipes[0].ID != "thit-kho-trung" {
			t.Fatalf("expected fallback card, got %+v", resp.Recipes)
		}
	})

	t.Run("no fallback after deltas", func(t *testing.T) {
		svc := NewService(store, engine, &streamingMock{deltas: []string{"Bạn"}, err: ErrInferenceUnavailable})
		var got []string
		_, err := svc.ReplyStream(t.Context(), lookup, func(s string) error {
			got = append(got, s)
			return nil
		})
		if !errors.Is(err, ErrInferenceUnavailable) {
			t.Fatalf("err = %v, want ErrInferenceUnavailable", err)
		}
		if len(got) != 1 {
			t.Fatalf("deltas = %v", got)
		}
	})

	t.Run("streamed reply matches Reply", func(t *testing.T) {
		mock := &streamingMock{deltas: []string{"Xin", " chào"}, reply: ModelReply{ReplyText: "Xin chào", ReferencedRecipeIDs: []string{"rau-muong"}}}
		svc := NewService(store, engine, mock)
		req := Request{TurnID: "t4", Message: "Hôm nay nấu gì?"}
		want, err := svc.Reply(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		var deltas []string
		got, err := svc.ReplyStream(t.Context(), req, func(s string) error {
			deltas = append(deltas, s)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(deltas, "") != "Xin chào" || got.Reply != want.Reply || len(got.Recipes) != len(want.Recipes) {
			t.Fatalf("deltas %q, got %+v, want %+v", deltas, got, want)
		}
	})

	t.Run("non-streaming client sends no deltas", func(t *testing.T) {
		svc := NewService(store, engine, NewLocalGroundedClient())
		resp, err := svc.ReplyStream(t.Context(), Request{TurnID: "t5", Message: "Hôm nay nấu gì?"}, func(string) error {
			t.Fatal("unexpected delta")
			return nil
		})
		if err != nil || resp.TurnID != "t5" {
			t.Fatalf("resp %+v, err %v", resp, err)
		}
	})
}

func TestLocalGroundedClientNutritionMessages(t *testing.T) {
	client := NewLocalGroundedClient()
	rec := &catalog.Recipe{ID: "rec-1", Title: "Canh thử", DefaultServings: 2}
	calc := &CalculationSummary{RecipeID: "rec-1", Servings: 2, Group: recommendation.GroupCookNow}

	// Partial with missing main ingredient: mentions X/Y and missing main, never "tùy khẩu vị".
	replyPartial, err := client.Generate(context.Background(), InferenceInput{
		UserMessage:   "Món này bao nhiêu calo?",
		FocusedRecipe: rec,
		Calculation:   calc,
		Nutrition: &nutrition.Estimate{
			Status:              nutrition.StatusPartial,
			Servings:            2,
			PerServing:          &nutrition.MacroMetrics{Kcal: 120, ProteinG: 5, CarbsG: 10, FatG: 6},
			CalculatedLineCount: 2,
			TotalLineCount:      5,
			CalculatedMainCount: 1,
			TotalMainCount:      3,
			MissingMainCount:    2,
			UncalculatedItems:   []string{"Cá lóc (chưa có quy đổi)"},
		},
	})
	if err != nil {
		t.Fatalf("Generate partial: %v", err)
	}
	if !strings.Contains(replyPartial.ReplyText, "2/5") || !strings.Contains(replyPartial.ReplyText, "2/3") {
		t.Fatalf("expected X/Y and missing main counts in %q", replyPartial.ReplyText)
	}
	if strings.Contains(replyPartial.ReplyText, "tùy khẩu vị") {
		t.Fatalf("partial reply must not claim missing items are optional: %q", replyPartial.ReplyText)
	}

	// Seasoning-only (0 main ingredients calculated): must NOT quote dish kcal.
	replySeason, err := client.Generate(context.Background(), InferenceInput{
		UserMessage:   "Cho mình xem kcal món này",
		FocusedRecipe: rec,
		Calculation:   calc,
		Nutrition: &nutrition.Estimate{
			Status:                  nutrition.StatusPartial,
			Servings:                2,
			PerServing:              &nutrition.MacroMetrics{Kcal: 5.3, ProteinG: 0.2, CarbsG: 1.0, FatG: 0},
			CalculatedLineCount:     1,
			TotalLineCount:          7,
			CalculatedMainCount:     0,
			TotalMainCount:          2,
			MissingMainCount:        2,
			SeasoningOrOptionalOnly: true,
			UncalculatedItems:       []string{"Rong mứt"},
		},
	})
	if err != nil {
		t.Fatalf("Generate seasoningOnly: %v", err)
	}
	if strings.Contains(replySeason.ReplyText, "5,3") || strings.Contains(replySeason.ReplyText, "5.3") {
		t.Fatalf("seasoningOnly reply must NOT state dish kcal: %q", replySeason.ReplyText)
	}
	if !strings.Contains(replySeason.ReplyText, "1/7") || !strings.Contains(replySeason.ReplyText, "2/2") {
		t.Fatalf("expected counts in seasoningOnly reply: %q", replySeason.ReplyText)
	}
}
