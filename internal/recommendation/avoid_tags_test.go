package recommendation

import (
	"context"
	"path/filepath"
	"testing"

	"comnhalacanh-backend/internal/catalog"
)

// withUntaggedShrimpRecipes adds two ingredients without stored avoid tags: plain shrimp (used
// on an optional line) and vegetarian "Tôm chay". Recipes using them have no stored avoid tags either.
func withUntaggedShrimpRecipes(t *testing.T) catalog.Dataset {
	t.Helper()
	ds, err := catalog.LoadDatasetFromFile(filepath.Join("..", "..", "data", "seed.json"))
	if err != nil {
		t.Fatalf("LoadDatasetFromFile: %v", err)
	}
	ds.Ingredients = append(ds.Ingredients,
		catalog.Ingredient{ID: "test-tom", Name: "Tôm", State: "raw", StateLabel: "Tươi", DefaultUnit: "g", SupportedUnits: []string{"g"}},
		catalog.Ingredient{ID: "test-tom-chay", Name: "Tôm chay", State: "raw", StateLabel: "Chay", DefaultUnit: "g", SupportedUnits: []string{"g"}},
		catalog.Ingredient{ID: "test-rau", Name: "Rau xà lách", State: "raw", StateLabel: "Tươi", DefaultUnit: "g", SupportedUnits: []string{"g"}},
	)
	steps := []catalog.CookingStep{{ID: "test-step", Order: 1, Instruction: "Nấu chín."}}
	ds.Recipes = append(ds.Recipes,
		catalog.Recipe{
			ID: "test-canh-tom", Title: "Canh tôm thử", Category: "soup", Difficulty: "easy", SpiceLevel: "none",
			DefaultServings: 2, Source: "test", Steps: steps,
			Ingredients: []catalog.RecipeIngredient{
				{IngredientID: "test-tom", DisplayName: "Tôm", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleOptional},
			},
		},
		catalog.Recipe{
			ID: "test-banh-chay", Title: "Bánh chay thử", Category: "soup", Difficulty: "easy", SpiceLevel: "none",
			DefaultServings: 2, Source: "test", Steps: steps,
			Ingredients: []catalog.RecipeIngredient{
				{IngredientID: "test-tom-chay", DisplayName: "Tôm chay", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
			},
		},
		// The title names shrimp, but the ingredient list does not.
		catalog.Recipe{
			ID: "test-salad-tom-bo", Title: "Salad tôm bơ", Category: "soup", Difficulty: "easy", SpiceLevel: "none",
			DefaultServings: 2, Source: "test", Steps: steps,
			Ingredients: []catalog.RecipeIngredient{
				{IngredientID: "test-rau", DisplayName: "Rau xà lách", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
			},
		},
	)
	return ds
}

func TestUntaggedShrimpRecipeRemovedWhenAvoided(t *testing.T) {
	ctx := context.Background()
	store, err := catalog.NewMemoryStore(withUntaggedShrimpRecipes(t))
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	engine := NewEngine(store)

	without, err := engine.Recommend(ctx, Request{})
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	if !hasSuggestion(without, "test-canh-tom") || !hasSuggestion(without, "test-banh-chay") {
		t.Fatalf("without avoided both test recipes must be suggested")
	}

	with, err := engine.Recommend(ctx, Request{Taste: TasteInput{Avoided: []string{"shrimp"}}})
	if err != nil {
		t.Fatalf("Recommend with avoided: %v", err)
	}
	if hasSuggestion(with, "test-canh-tom") {
		t.Fatalf("recipe with optional untagged shrimp line must be removed when shrimp is avoided")
	}
	if !hasSuggestion(with, "test-banh-chay") {
		t.Fatalf("vegetarian Tôm chay recipe must remain when shrimp is avoided")
	}

	if !hasSuggestion(without, "test-salad-tom-bo") {
		t.Fatalf("without avoided the title-only shrimp recipe must be suggested")
	}
	if hasSuggestion(with, "test-salad-tom-bo") {
		t.Fatalf("recipe titled with shrimp must be removed when shrimp is avoided even without a shrimp ingredient")
	}
	peanut, err := engine.Recommend(ctx, Request{Taste: TasteInput{Avoided: []string{"peanut"}}})
	if err != nil {
		t.Fatalf("Recommend with peanut avoided: %v", err)
	}
	if !hasSuggestion(peanut, "test-salad-tom-bo") {
		t.Fatalf("avoiding peanut must not remove the shrimp-titled recipe")
	}

	recs, err := store.ListAllRecipes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var canhTom catalog.Recipe
	for _, r := range recs {
		if r.ID == "test-canh-tom" {
			canhTom = r
		}
	}
	_, blocked, err := engine.EvaluateRecipe(ctx, canhTom, Request{Servings: 2, Taste: TasteInput{Avoided: []string{"shrimp"}}})
	if err != nil {
		t.Fatalf("EvaluateRecipe: %v", err)
	}
	if !blocked {
		t.Fatalf("EvaluateRecipe must block untagged shrimp recipe when shrimp is avoided")
	}
}

func hasSuggestion(resp Response, id string) bool {
	for _, s := range resp.GeneralSuggestions {
		if s.ID == id {
			return true
		}
	}
	for _, group := range [][]RecipeMatch{resp.CookNow, resp.NeedCheck, resp.NeedMore} {
		if _, ok := findMatch(group, id); ok {
			return true
		}
	}
	return false
}
