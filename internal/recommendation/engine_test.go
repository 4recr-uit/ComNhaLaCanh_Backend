package recommendation

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"comnhalacanh-backend/internal/catalog"
)

func floatPtr(v float64) *float64 { return &v }
func intPtr(v int) *int           { return &v }

func newTestEngine(t *testing.T) (*Engine, *catalog.MemoryStore) {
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
	return NewEngine(store), store
}

func findMatch(matches []RecipeMatch, id string) (RecipeMatch, bool) {
	for _, m := range matches {
		if m.Recipe.ID == id {
			return m, true
		}
	}
	return RecipeMatch{}, false
}

// Acceptance scenario from FRIDGE_MVP_PLAN.md §1:
// 300 g pork belly, 4 eggs, and sufficient remaining ingredients ->
// 4 servings = need_more missing 200 g pork belly; 2 servings = cook_now.
func TestAcceptance_PorkAndEggs4To2Servings(t *testing.T) {
	engine, _ := newTestEngine(t)
	ctx := context.Background()

	pantry := []PantryItem{
		{IngredientID: "thit-ba-chi", Quantity: floatPtr(300), Unit: "g"},
		{IngredientID: "trung-ga", Quantity: floatPtr(4), Unit: "qua"},
		{IngredientID: "nuoc-dua", Quantity: floatPtr(500), Unit: "ml"},
		{IngredientID: "hanh-tim", Quantity: floatPtr(5), Unit: "cu"},
		{IngredientID: "nuoc-mam", Quantity: floatPtr(5), Unit: "thia-canh"},
		{IngredientID: "duong", Quantity: floatPtr(5), Unit: "thia-canh"},
		{IngredientID: "tieu", Quantity: floatPtr(10), Unit: "g"},
	}

	// 4 servings -> thit-kho-trung in need_more, missing 200 g thit-ba-chi.
	res4, err := engine.Recommend(ctx, Request{Pantry: pantry, Servings: 4})
	if err != nil {
		t.Fatalf("Recommend(4): %v", err)
	}
	m4, ok := findMatch(res4.NeedMore, "thit-kho-trung")
	if !ok {
		t.Fatalf("expected thit-kho-trung in need_more for 4 servings; cookNow=%+v needCheck=%+v", res4.CookNow, res4.NeedCheck)
	}
	if len(m4.MissingItems) != 1 || m4.MissingItems[0].IngredientID != "thit-ba-chi" || *m4.MissingItems[0].MissingQty != 200 {
		t.Fatalf("expected missing 200 g thit-ba-chi, got %+v", m4.MissingItems)
	}

	// 2 servings -> thit-kho-trung moves to cook_now.
	res2, err := engine.Recommend(ctx, Request{Pantry: pantry, Servings: 2})
	if err != nil {
		t.Fatalf("Recommend(2): %v", err)
	}
	if _, ok := findMatch(res2.CookNow, "thit-kho-trung"); !ok {
		t.Fatalf("expected thit-kho-trung in cook_now for 2 servings; needMore=%+v", res2.NeedMore)
	}
}

// Acceptance case 2 from FRIDGE_MVP_PLAN.md §4:
// Pork belly present with blank quantity + remaining sufficient for 4 servings -> need_check.
func TestAcceptance_UnknownQuantityMovesToNeedCheck(t *testing.T) {
	engine, _ := newTestEngine(t)
	ctx := context.Background()

	pantry := []PantryItem{
		{IngredientID: "thit-ba-chi"}, // blank quantity
		{IngredientID: "trung-ga", Quantity: floatPtr(4), Unit: "qua"},
		{IngredientID: "nuoc-dua", Quantity: floatPtr(400), Unit: "ml"},
		{IngredientID: "hanh-tim", Quantity: floatPtr(2), Unit: "cu"},
		{IngredientID: "nuoc-mam", Quantity: floatPtr(2), Unit: "thia-canh"},
		{IngredientID: "duong", Quantity: floatPtr(1), Unit: "thia-canh"},
		{IngredientID: "tieu"},
	}

	res, err := engine.Recommend(ctx, Request{Pantry: pantry, Servings: 4})
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	m, ok := findMatch(res.NeedCheck, "thit-kho-trung")
	if !ok {
		t.Fatalf("expected thit-kho-trung in need_check, got cookNow=%+v needMore=%+v", res.CookNow, res.NeedMore)
	}
	if len(m.UnknownItems) != 1 || m.UnknownItems[0].Prompt != "Bạn có đủ 500 g thịt ba chỉ không?" {
		t.Fatalf("unexpected unknown prompt: %+v", m.UnknownItems)
	}
}

// Acceptance case 3 from FRIDGE_MVP_PLAN.md §4:
// Duplicate pantry lines 100 g + 0.2 kg pork belly -> summed to 300 g, missing 200 g reported once.
func TestAcceptance_DuplicatePantryLinesMergedAndConverted(t *testing.T) {
	engine, _ := newTestEngine(t)
	ctx := context.Background()

	pantry := []PantryItem{
		{IngredientID: "thit-ba-chi", Quantity: floatPtr(100), Unit: "g"},
		{IngredientID: "thit-ba-chi", Quantity: floatPtr(0.2), Unit: "kg"},
		{IngredientID: "trung-ga", Quantity: floatPtr(4), Unit: "qua"},
		{IngredientID: "nuoc-dua", Quantity: floatPtr(400), Unit: "ml"},
		{IngredientID: "hanh-tim", Quantity: floatPtr(2), Unit: "cu"},
		{IngredientID: "nuoc-mam", Quantity: floatPtr(2), Unit: "thia-canh"},
		{IngredientID: "duong", Quantity: floatPtr(1), Unit: "thia-canh"},
		{IngredientID: "tieu"},
	}

	res, err := engine.Recommend(ctx, Request{Pantry: pantry, Servings: 4})
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	m, ok := findMatch(res.NeedMore, "thit-kho-trung")
	if !ok {
		t.Fatalf("expected thit-kho-trung in need_more")
	}
	if len(m.MissingItems) != 1 || *m.MissingItems[0].AvailableQty != 300 || *m.MissingItems[0].MissingQty != 200 {
		t.Fatalf("expected 300g available and 200g missing once, got %+v", m.MissingItems)
	}
}

// Acceptance case 4 from FRIDGE_MVP_PLAN.md §4:
// Avoiding shrimp hard-excludes canh-rau-ngot even when pantry has all ingredients.
func TestAcceptance_AvoidedIngredientExcludesRecipe(t *testing.T) {
	engine, _ := newTestEngine(t)
	ctx := context.Background()

	pantry := []PantryItem{
		{IngredientID: "rau-ngot", Quantity: floatPtr(300), Unit: "g"},
		{IngredientID: "tom-tuoi", Quantity: floatPtr(200), Unit: "g"},
		{IngredientID: "hanh-tim", Quantity: floatPtr(2), Unit: "cu"},
		{IngredientID: "dau-an", Quantity: floatPtr(2), Unit: "thia-ca-phe"},
		{IngredientID: "nuoc-mam", Quantity: floatPtr(2), Unit: "thia-ca-phe"},
		{IngredientID: "muoi"},
	}

	res, err := engine.Recommend(ctx, Request{
		Pantry:   pantry,
		Servings: 3,
		Taste:    TasteInput{Avoided: []string{"shrimp"}},
	})
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	for _, group := range [][]RecipeMatch{res.CookNow, res.NeedCheck, res.NeedMore} {
		if _, ok := findMatch(group, "canh-rau-ngot"); ok {
			t.Fatalf("expected canh-rau-ngot to be excluded when avoiding shrimp")
		}
	}
}

// Acceptance case 5 from FRIDGE_MVP_PLAN.md §4:
// Raw tofu (dau-hu-trang) must NOT satisfy fried tofu (dau-hu-chien) in dau-hu.
func TestAcceptance_TofuStateDistinction(t *testing.T) {
	engine, _ := newTestEngine(t)
	ctx := context.Background()

	pantry := []PantryItem{
		{IngredientID: "dau-hu-trang", Quantity: floatPtr(5), Unit: "bia"},
		{IngredientID: "ca-chua", Quantity: floatPtr(3), Unit: "qua"},
		{IngredientID: "hanh-tim", Quantity: floatPtr(1), Unit: "cu"},
		{IngredientID: "hanh-la", Quantity: floatPtr(2), Unit: "nhanh"},
		{IngredientID: "dau-an", Quantity: floatPtr(1), Unit: "thia-canh"},
		{IngredientID: "nuoc-tuong", Quantity: floatPtr(1), Unit: "thia-canh"},
		{IngredientID: "muoi"},
		{IngredientID: "duong"},
	}

	res, err := engine.Recommend(ctx, Request{Pantry: pantry, Servings: 3})
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	if _, ok := findMatch(res.CookNow, "dau-hu"); ok {
		t.Fatalf("dau-hu must NOT be cook_now when user only has raw dau-hu-trang")
	}
	m, ok := findMatch(res.NeedMore, "dau-hu")
	if !ok {
		t.Fatalf("expected dau-hu in need_more")
	}
	if len(m.MissingItems) != 1 || m.MissingItems[0].IngredientID != "dau-hu-chien" {
		t.Fatalf("expected missing dau-hu-chien, got %+v", m.MissingItems)
	}
}

func TestEmptyPantryAndFilteredOutAllRespectAvoided(t *testing.T) {
	engine, _ := newTestEngine(t)
	ctx := context.Background()

	emptyRes, err := engine.Recommend(ctx, Request{
		Servings: 2,
		Taste:    TasteInput{Avoided: []string{"shrimp"}},
	})
	if err != nil {
		t.Fatalf("Recommend empty: %v", err)
	}
	if !emptyRes.EmptyPantry || len(emptyRes.GeneralSuggestions) == 0 {
		t.Fatalf("expected emptyPantry=true with generalSuggestions, got %+v", emptyRes)
	}
	for _, s := range emptyRes.GeneralSuggestions {
		if s.ID == "canh-rau-ngot" {
			t.Fatalf("generalSuggestions must still respect avoided shrimp")
		}
	}

	filteredRes, err := engine.Recommend(ctx, Request{
		Pantry:     []PantryItem{{IngredientID: "thit-ba-chi", Quantity: floatPtr(300), Unit: "g"}},
		Servings:   2,
		Category:   "main",
		MaxMinutes: intPtr(5),
	})
	if err != nil {
		t.Fatalf("Recommend filtered out: %v", err)
	}
	if !filteredRes.FilteredOutAll || !strings.Contains(filteredRes.Message, "bộ lọc") {
		t.Fatalf("expected filteredOutAll=true with helpful message, got %+v", filteredRes)
	}
}

// Verify seasonings/oils are not assumed in pantry when absent.
func TestSeasoningsNotAssumedAvailable(t *testing.T) {
	engine, _ := newTestEngine(t)
	ctx := context.Background()

	pantry := []PantryItem{
		{IngredientID: "rau-muong", Quantity: floatPtr(400), Unit: "g"},
		{IngredientID: "toi", Quantity: floatPtr(5), Unit: "tep"},
	}

	res, err := engine.Recommend(ctx, Request{Pantry: pantry, Servings: 3})
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	m, ok := findMatch(res.NeedMore, "rau-muong")
	if !ok {
		t.Fatalf("expected rau-muong in need_more when oil/soy sauce/salt missing")
	}
	if len(m.MissingItems) != 3 {
		t.Fatalf("expected 3 missing seasoning/oil items (dau-an, nuoc-tuong, muoi), got %+v", m.MissingItems)
	}
}
