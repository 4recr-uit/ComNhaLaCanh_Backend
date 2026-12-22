package recommendation

import (
	"context"
	"fmt"
	"testing"

	"comnhalacanh-backend/internal/catalog"
)

const (
	noOverlapMessage = "Chưa tìm thấy món dùng những nguyên liệu này. Bạn hãy tìm và chọn lại nguyên liệu trong Tủ lạnh, hoặc thêm nguyên liệu khác."
	filteredMessage  = "Không có món phù hợp với bộ lọc và nguyên liệu muốn tránh hiện tại. Bạn có thể nới thời gian nấu hoặc đổi loại món."
	canonGarlic      = "ing-617715c8e254"
	canonFish        = "ing-ca0000000001"
)

// largeCatalog returns more than 500 recipes whose main ingredient is fish, plus one egg dish.
func largeCatalog(t *testing.T) (*Engine, []catalog.Recipe) {
	t.Helper()
	ings := []catalog.Ingredient{
		{ID: canonPork, Name: "Thịt ba chỉ", State: "raw", StateLabel: "Tươi", DefaultUnit: "g"},
		{ID: canonEgg, Name: "Trứng gà", State: "raw", StateLabel: "Tươi", DefaultUnit: "qua"},
		{ID: canonGarlic, Name: "Tỏi", State: "raw", StateLabel: "Tươi", DefaultUnit: "tep"},
		{ID: canonFish, Name: "Cá basa", State: "raw", StateLabel: "Tươi", DefaultUnit: "g"},
	}
	recipes := make([]catalog.Recipe, 0, 601)
	for i := 0; i < 600; i++ {
		recipes = append(recipes, catalog.Recipe{
			ID:              fmt.Sprintf("ca-%03d", i),
			Title:           fmt.Sprintf("Cá kho %03d", i),
			Category:        "main",
			Difficulty:      "easy",
			SpiceLevel:      "none",
			TotalMinutes:    intPtr(20),
			DefaultServings: 2,
			Source:          "test",
			Ingredients: []catalog.RecipeIngredient{
				{IngredientID: canonFish, DisplayName: "Cá basa", Quantity: floatPtr(300), Unit: "g", Role: catalog.RoleMain},
			},
			Steps: []catalog.CookingStep{{ID: "s1", Order: 1, Instruction: "Kho."}},
		})
	}
	egg := thitKhoTrung()
	egg.ID = "trung-chien"
	egg.Title = "Trứng chiên"
	egg.TotalMinutes = intPtr(30)
	egg.Ingredients = []catalog.RecipeIngredient{
		{IngredientID: canonEgg, DisplayName: "Trứng gà", Quantity: floatPtr(2), Unit: "qua", Role: catalog.RoleMain},
	}
	recipes = append(recipes, egg)

	ds := catalog.Dataset{Ingredients: ings, Recipes: recipes}
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	return NewEngine(store), recipes
}

func TestLargeCatalogEmptyMessageDistinguishesNoOverlap(t *testing.T) {
	engine, _ := largeCatalog(t)
	ctx := context.Background()

	tests := []struct {
		name        string
		pantry      []PantryItem
		maxMinutes  *int
		wantMessage string
		wantFilter  bool
	}{
		{
			name:        "unknown ingredient shares nothing with the catalog",
			pantry:      []PantryItem{{IngredientID: "ing-unknown-zzzz", Quantity: floatPtr(1), Unit: "g"}},
			wantMessage: noOverlapMessage,
			wantFilter:  false,
		},
		{
			name:        "known ingredient no recipe uses as main",
			pantry:      []PantryItem{{IngredientID: canonGarlic, Quantity: floatPtr(2), Unit: "tep"}},
			wantMessage: noOverlapMessage,
			wantFilter:  false,
		},
		{
			name:        "overlap exists but maxMinutes removes every match",
			pantry:      []PantryItem{{IngredientID: "trung-ga", Quantity: floatPtr(2), Unit: "qua"}},
			maxMinutes:  intPtr(10),
			wantMessage: filteredMessage,
			wantFilter:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := engine.Recommend(ctx, Request{Pantry: tt.pantry, Servings: 2, MaxMinutes: tt.maxMinutes})
			if err != nil {
				t.Fatalf("Recommend: %v", err)
			}
			if resp.Message != tt.wantMessage {
				t.Fatalf("message = %q, want %q", resp.Message, tt.wantMessage)
			}
			if resp.FilteredOutAll != tt.wantFilter {
				t.Fatalf("FilteredOutAll = %v, want %v", resp.FilteredOutAll, tt.wantFilter)
			}
			if resp.EmptyPantry {
				t.Fatal("EmptyPantry must be false for a non-empty pantry")
			}
			if resp.CookNow == nil || resp.NeedCheck == nil || resp.NeedMore == nil {
				t.Fatal("expected non-nil empty group slices")
			}
			if len(resp.CookNow)+len(resp.NeedCheck)+len(resp.NeedMore) != 0 {
				t.Fatalf("expected no matches, got %+v", resp)
			}
		})
	}
}
