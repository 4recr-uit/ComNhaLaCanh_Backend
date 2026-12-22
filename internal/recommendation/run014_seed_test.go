package recommendation

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"comnhalacanh-backend/internal/catalog"
)

// TestRun014SeedRanking runs against the full catalog. It is skipped unless RUN014_SEED_JSON
// points to a seed file; the file is only read.
func TestRun014SeedRanking(t *testing.T) {
	path := os.Getenv("RUN014_SEED_JSON")
	if path == "" {
		t.Skip("RUN014_SEED_JSON not set")
	}
	ds, err := catalog.LoadDatasetFromFile(path)
	if err != nil {
		t.Fatalf("LoadDatasetFromFile: %v", err)
	}
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	engine := NewEngine(store)

	porkID := ingredientIDByName(t, ds, "Thịt ba chỉ")
	garlicID := ingredientIDByName(t, ds, "Tỏi")
	recipes, ingMap, err := catalog.MatchData(context.Background(), store)
	if err != nil {
		t.Fatalf("MatchData: %v", err)
	}
	porkKey := ingMap[porkID].MatchKey

	start := time.Now()
	res, err := engine.Recommend(context.Background(), Request{Servings: 2, Pantry: []PantryItem{
		pantryItemG(porkID, 300),
		{IngredientID: garlicID},
	}})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	t.Logf("Recommend over %d recipes took %s; cookNow=%d needCheck=%d needMore=%d",
		len(recipes), elapsed, len(res.CookNow), len(res.NeedCheck), len(res.NeedMore))

	sharesPork := map[string]bool{}
	for _, rec := range recipes {
		for _, line := range rec.Ingredients {
			if line.Role == catalog.RoleMain && ingMap[line.IngredientID].MatchKey == porkKey {
				sharesPork[rec.ID] = true
			}
		}
	}
	for name, group := range map[string][]RecipeMatch{"cook_now": res.CookNow, "need_check": res.NeedCheck, "need_more": res.NeedMore} {
		if len(group) > 50 {
			t.Errorf("%s has %d items, want at most 50", name, len(group))
		}
		for _, m := range group {
			if !sharesPork[m.Recipe.ID] {
				t.Errorf("%s contains %q, which has no core pork line", name, m.Recipe.ID)
			}
			if strings.TrimSpace(m.Reason) == "" {
				t.Errorf("%s item %q has an empty reason", name, m.Recipe.ID)
			}
		}
	}
}

func ingredientIDByName(t *testing.T, ds catalog.Dataset, name string) string {
	t.Helper()
	for _, ing := range ds.Ingredients {
		if strings.EqualFold(strings.TrimSpace(ing.Name), name) {
			return ing.ID
		}
	}
	t.Fatalf("ingredient %q not found in seed", name)
	return ""
}

func pantryItemG(id string, grams float64) PantryItem {
	return PantryItem{IngredientID: id, Quantity: floatPtr(grams), Unit: "g"}
}
