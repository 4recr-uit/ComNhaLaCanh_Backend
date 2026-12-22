package catalog_test

import (
	"os"
	"testing"

	"comnhalacanh-backend/internal/catalog"
)

// TestRealCatalogAvoidTagsCoverage guards against shipping a catalog where an avoidable
// option silently matches nothing. It reads the real catalog through the same read path
// the recommendation engine uses, and runs only when RUN014_SEED_JSON points at the file.
func TestRealCatalogAvoidTagsCoverage(t *testing.T) {
	path := os.Getenv("RUN014_SEED_JSON")
	if path == "" {
		t.Skip("RUN014_SEED_JSON not set; real-catalog avoid tag coverage skipped")
	}
	ds, err := catalog.LoadDatasetFromFile(path)
	if err != nil {
		t.Fatalf("LoadDatasetFromFile(%s): %v", path, err)
	}
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	ids := make([]string, 0, len(ds.Ingredients))
	for _, ing := range ds.Ingredients {
		ids = append(ids, ing.ID)
	}
	byID, err := store.GetIngredientsByIDs(t.Context(), ids)
	if err != nil {
		t.Fatal(err)
	}

	counts := map[string]int{}
	for _, ing := range byID {
		for _, tag := range ing.AvoidTags {
			counts[tag]++
		}
	}
	t.Logf("ingredients=%d avoid tag counts=%v", len(byID), counts)
	for _, tag := range []string{"shrimp", "peanut", "mushroom"} {
		if counts[tag] == 0 {
			t.Errorf("no ingredient in the real catalog has avoid tag %q; avoidance would silently do nothing", tag)
		}
	}
}
