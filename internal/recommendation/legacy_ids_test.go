package recommendation

import (
	"context"
	"os"
	"testing"

	"comnhalacanh-backend/internal/catalog"
)

const (
	canonPork = "ing-a072a0284dae"
	canonEgg  = "ing-7018987212d6"
)

// syntheticCatalog builds a small catalog that uses production-style ing-... IDs.
func syntheticCatalog(t *testing.T, recipes []catalog.Recipe) (*Engine, *catalog.MemoryStore) {
	t.Helper()
	ds := catalog.Dataset{
		Ingredients: []catalog.Ingredient{
			{ID: canonPork, Name: "Thịt ba chỉ", State: "raw", StateLabel: "Tươi", DefaultUnit: "g"},
			{ID: canonEgg, Name: "Trứng gà", State: "raw", StateLabel: "Tươi", DefaultUnit: "qua"},
		},
		Recipes: recipes,
	}
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	return NewEngine(store), store
}

func thitKhoTrung() catalog.Recipe {
	return catalog.Recipe{
		ID:              "thit-kho-trung",
		Title:           "Thịt kho trứng",
		Category:        "main",
		Difficulty:      "easy",
		SpiceLevel:      "none",
		TotalMinutes:    intPtr(40),
		DefaultServings: 2,
		Source:          "test",
		Ingredients: []catalog.RecipeIngredient{
			{IngredientID: canonPork, DisplayName: "Thịt ba chỉ", Quantity: floatPtr(300), Unit: "g", Role: catalog.RoleMain},
			{IngredientID: canonEgg, DisplayName: "Trứng gà", Quantity: floatPtr(2), Unit: "qua", Role: catalog.RoleMain},
		},
		Steps: []catalog.CookingStep{{ID: "s1", Order: 1, Instruction: "Kho."}},
	}
}

func TestLegacyPantryIDsResolveToCanonical(t *testing.T) {
	engine, _ := syntheticCatalog(t, []catalog.Recipe{thitKhoTrung()})
	ctx := context.Background()

	tests := []struct {
		name   string
		pantry []PantryItem
		want   string
	}{
		{
			name: "legacy slugs only",
			pantry: []PantryItem{
				{IngredientID: "thit-ba-chi", Quantity: floatPtr(300), Unit: "g"},
				{IngredientID: "trung-ga", Quantity: floatPtr(2), Unit: "qua"},
			},
			want: GroupCookNow,
		},
		{
			name: "legacy and canonical quantities are summed",
			pantry: []PantryItem{
				{IngredientID: "thit-ba-chi", Quantity: floatPtr(200), Unit: "g"},
				{IngredientID: canonPork, Quantity: floatPtr(100), Unit: "g"},
				{IngredientID: canonEgg, Quantity: floatPtr(2), Unit: "qua"},
			},
			want: GroupCookNow,
		},
		{
			name: "stale legacy state is cleared so the pantry bucket is found",
			pantry: []PantryItem{
				{IngredientID: "thit-ba-chi", State: "fried", Quantity: floatPtr(300), Unit: "g"},
				{IngredientID: canonEgg, Quantity: floatPtr(2), Unit: "qua"},
			},
			want: GroupCookNow,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := engine.Recommend(ctx, Request{Pantry: tt.pantry, Servings: 2})
			if err != nil {
				t.Fatalf("Recommend: %v", err)
			}
			m, ok := findMatch(resp.CookNow, "thit-kho-trung")
			if !ok {
				t.Fatalf("expected recipe in %s, got cook=%d check=%d more=%d", tt.want, len(resp.CookNow), len(resp.NeedCheck), len(resp.NeedMore))
			}
			if m.Group != tt.want || len(m.MissingItems) != 0 {
				t.Fatalf("unexpected match: group=%s missing=%+v", m.Group, m.MissingItems)
			}
		})
	}
}

func TestLegacyPantryDoesNotMutateCallerSlice(t *testing.T) {
	engine, _ := syntheticCatalog(t, []catalog.Recipe{thitKhoTrung()})
	pantry := []PantryItem{
		{IngredientID: "thit-ba-chi", State: "fried", Quantity: floatPtr(300), Unit: "g"},
	}
	if _, err := engine.Recommend(context.Background(), Request{Pantry: pantry, Servings: 2}); err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	if pantry[0].IngredientID != "thit-ba-chi" || pantry[0].State != "fried" {
		t.Fatalf("caller pantry mutated: %+v", pantry[0])
	}
}

func TestResolvePantryItemRules(t *testing.T) {
	ingMap := map[string]catalog.Ingredient{
		canonPork: {ID: canonPork, State: "raw"},
		"dau-an":  {ID: "dau-an", State: "raw"},
	}
	tests := []struct {
		name   string
		in     PantryItem
		wantID string
		wantSt string
	}{
		{name: "legacy with canonical present is rewritten and state cleared", in: PantryItem{IngredientID: "thit-ba-chi", State: "fried"}, wantID: canonPork, wantSt: ""},
		{name: "legacy slug present in catalog is left alone", in: PantryItem{IngredientID: "dau-an", State: "fried"}, wantID: "dau-an", wantSt: "fried"},
		{name: "legacy whose canonical is absent is left alone", in: PantryItem{IngredientID: "trung-ga", State: "raw"}, wantID: "trung-ga", wantSt: "raw"},
		{name: "unknown id is left alone", in: PantryItem{IngredientID: "unknown", State: "raw"}, wantID: "unknown", wantSt: "raw"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolvePantryItem(tt.in, ingMap)
			if got.IngredientID != tt.wantID || got.State != tt.wantSt {
				t.Fatalf("resolvePantryItem(%+v) = %+v, want id=%s state=%q", tt.in, got, tt.wantID, tt.wantSt)
			}
		})
	}
}

func TestLegacyPantryOnEvaluationPaths(t *testing.T) {
	recipe := thitKhoTrung()
	engine, store := syntheticCatalog(t, []catalog.Recipe{recipe})
	ctx := context.Background()
	req := Request{
		Servings: 2,
		Pantry: []PantryItem{
			{IngredientID: "thit-ba-chi", Quantity: floatPtr(300), Unit: "g"},
			{IngredientID: "trung-ga", Quantity: floatPtr(2), Unit: "qua"},
		},
	}

	t.Run("EvaluateRecipe", func(t *testing.T) {
		match, blocked, err := engine.EvaluateRecipe(ctx, recipe, req)
		if err != nil {
			t.Fatalf("EvaluateRecipe: %v", err)
		}
		if blocked || match.Group != GroupCookNow {
			t.Fatalf("expected cook_now, got blocked=%v group=%s missing=%+v", blocked, match.Group, match.MissingItems)
		}
	})

	t.Run("EvaluateWithIngredients", func(t *testing.T) {
		// Mirrors chat: the ingredient map only holds the recipe's and pantry's records.
		ingMap, err := store.GetIngredientsByIDs(ctx, []string{canonPork, canonEgg})
		if err != nil {
			t.Fatalf("GetIngredientsByIDs: %v", err)
		}
		match, blocked := EvaluateWithIngredients(recipe, ingMap, req)
		if blocked || match.Group != GroupCookNow {
			t.Fatalf("expected cook_now, got blocked=%v group=%s missing=%+v", blocked, match.Group, match.MissingItems)
		}
	})
}

func TestSeedSlugPantryUnaffectedByLegacyMap(t *testing.T) {
	engine, _ := newTestEngine(t)
	resp, err := engine.Recommend(context.Background(), Request{
		Servings: 2,
		Pantry: []PantryItem{
			{IngredientID: "thit-ba-chi", Quantity: floatPtr(300), Unit: "g"},
			{IngredientID: "trung-ga", Quantity: floatPtr(4), Unit: "qua"},
		},
	})
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	if resp.FilteredOutAll || resp.EmptyPantry {
		t.Fatalf("seed slug pantry should produce recipes, got %+v", resp.Message)
	}
	if len(resp.CookNow)+len(resp.NeedCheck)+len(resp.NeedMore) == 0 {
		t.Fatal("expected seed slug pantry to produce matches")
	}
}

// TestLegacyIDsExistInRealCatalog checks every slug against a full catalog export.
// It is opt-in because the export is large: set RUN014_SEED_JSON to its path.
func TestLegacyIDsExistInRealCatalog(t *testing.T) {
	path := os.Getenv("RUN014_SEED_JSON")
	if path == "" {
		t.Skip("RUN014_SEED_JSON not set; real-catalog legacy ID check skipped")
	}
	ds, err := catalog.LoadDatasetFromFile(path)
	if err != nil {
		t.Fatalf("LoadDatasetFromFile(%s): %v", path, err)
	}
	known := make(map[string]struct{}, len(ds.Ingredients))
	for _, ing := range ds.Ingredients {
		known[ing.ID] = struct{}{}
	}
	if len(legacyIngredientIDs) != 23 {
		t.Fatalf("expected 23 legacy mappings, got %d", len(legacyIngredientIDs))
	}
	for slug, canonical := range legacyIngredientIDs {
		if _, ok := known[canonical]; !ok {
			t.Errorf("legacy %q maps to %q which is absent from the catalog", slug, canonical)
		}
	}
}

type lookupCountingStore struct {
	*catalog.MemoryStore
	lookups int
}

func (s *lookupCountingStore) GetIngredientsByIDs(ctx context.Context, ids []string) (map[string]catalog.Ingredient, error) {
	s.lookups++
	return s.MemoryStore.GetIngredientsByIDs(ctx, ids)
}

func TestLegacyPantryNeedsNoExtraIngredientLookup(t *testing.T) {
	_, memory := syntheticCatalog(t, []catalog.Recipe{thitKhoTrung()})
	store := &lookupCountingStore{MemoryStore: memory}
	engine := NewEngine(store)
	lookups := func(id string) int {
		store.lookups = 0
		if _, err := engine.Recommend(context.Background(), Request{Servings: 2, Pantry: []PantryItem{{IngredientID: id}}}); err != nil {
			t.Fatalf("Recommend(%s): %v", id, err)
		}
		return store.lookups
	}
	if legacy, canonical := lookups("thit-ba-chi"), lookups(canonPork); legacy != canonical {
		t.Fatalf("legacy slug caused %d ingredient lookups, canonical ID %d", legacy, canonical)
	}
}
