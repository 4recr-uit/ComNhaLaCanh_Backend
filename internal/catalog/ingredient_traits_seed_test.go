package catalog

import (
	"os"
	"testing"
)

// TestRun014SeedTraits checks derived traits on the full catalog. It is skipped unless
// RUN014_SEED_JSON points to a seed file; the file is only read.
func TestRun014SeedTraits(t *testing.T) {
	path := os.Getenv("RUN014_SEED_JSON")
	if path == "" {
		t.Skip("RUN014_SEED_JSON not set")
	}
	ds, err := LoadDatasetFromFile(path)
	if err != nil {
		t.Fatalf("LoadDatasetFromFile: %v", err)
	}
	store, err := NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	_, ingMap, err := MatchData(t.Context(), store)
	if err != nil {
		t.Fatalf("MatchData: %v", err)
	}
	var staples int
	for id, ing := range ingMap {
		if ing.MatchKey == "" {
			t.Errorf("ingredient %s has an empty match key", id)
		}
		if ing.Staple {
			staples++
		}
	}
	t.Logf("%d ingredients referenced by recipes, %d staples", len(ingMap), staples)
	if staples == 0 {
		t.Error("expected some staples in the full catalog")
	}
	pepper, okP := ingMap[ingredientIDByNameSeed(ds, "Tiêu")]
	pepperGround, okG := ingMap[ingredientIDByNameSeed(ds, "Tiêu xay")]
	if okP && okG && pepper.MatchKey != pepperGround.MatchKey {
		t.Errorf("Tiêu and Tiêu xay must share a match key, got %q and %q", pepper.MatchKey, pepperGround.MatchKey)
	}
}

func ingredientIDByNameSeed(ds Dataset, name string) string {
	for _, ing := range ds.Ingredients {
		if ing.Name == name {
			return ing.ID
		}
	}
	return ""
}
