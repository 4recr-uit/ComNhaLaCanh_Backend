package chat

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/recommendation"
)

func newUntaggedShrimpCatalog(t *testing.T) (*catalog.MemoryStore, *recommendation.Engine) {
	t.Helper()
	ds, err := catalog.LoadDatasetFromFile(filepath.Join("..", "..", "data", "seed.json"))
	if err != nil {
		t.Fatalf("LoadDatasetFromFile: %v", err)
	}
	quantity := 100.0
	steps := []catalog.CookingStep{{ID: "test-step", Order: 1, Instruction: "Nấu chín."}}
	ds.Ingredients = append(ds.Ingredients,
		catalog.Ingredient{ID: "test-tom", Name: "Tôm", State: "raw", StateLabel: "Tươi", DefaultUnit: "g", SupportedUnits: []string{"g"}},
	)
	ds.Recipes = append(ds.Recipes, catalog.Recipe{
		ID: "test-canh-tom", Title: "Canh tôm thử", Category: "soup", Difficulty: "easy", SpiceLevel: "none",
		DefaultServings: 2, Source: "test", Steps: steps,
		Ingredients: []catalog.RecipeIngredient{
			{IngredientID: "test-tom", DisplayName: "Tôm", Quantity: &quantity, Unit: "g", Role: catalog.RoleOptional},
		},
	})
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	return store, recommendation.NewEngine(store)
}

// An untagged shrimp ingredient must still block the recipe in chat, both when focused and
// when a model reply references it.
func TestChatRespectsUntaggedAvoidedIngredient(t *testing.T) {
	store, engine := newUntaggedShrimpCatalog(t)
	ctx := context.Background()

	focused := NewService(store, engine, NewLocalGroundedClient())
	_, err := focused.Reply(ctx, Request{
		TurnID:   "turn-focus",
		Message:  "Cách làm món này?",
		RecipeID: "test-canh-tom",
		Taste:    recommendation.TasteInput{Avoided: []string{"shrimp"}},
	})
	if !errors.Is(err, ErrRecipeAvoided) {
		t.Fatalf("focused avoided recipe: expected ErrRecipeAvoided, got %v", err)
	}

	mock := &mockClient{reply: ModelReply{
		ReplyText:           "Gợi ý món cho bạn.",
		ReferencedRecipeIDs: []string{"test-canh-tom", "rau-muong"},
	}}
	svc := NewService(store, engine, mock)
	resp, err := svc.Reply(ctx, Request{
		TurnID:  "turn-model",
		Message: "Hôm nay nấu gì?",
		Taste:   recommendation.TasteInput{Avoided: []string{"shrimp"}},
	})
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if len(resp.Recipes) != 1 || resp.Recipes[0].ID != "rau-muong" {
		t.Fatalf("expected only rau-muong after removing untagged shrimp recipe, got %+v", resp.Recipes)
	}

	if _, err := focused.Reply(ctx, Request{TurnID: "turn-plain", Message: "Cách làm món này?", RecipeID: "test-canh-tom"}); errors.Is(err, ErrRecipeAvoided) {
		t.Fatalf("without avoided the recipe must not be blocked")
	}
}
