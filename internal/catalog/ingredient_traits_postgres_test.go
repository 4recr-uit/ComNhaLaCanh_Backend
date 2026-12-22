package catalog_test

import (
	"testing"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

func TestPostgresIngredientTraitsParity(t *testing.T) {
	pool := testdb.New(t)
	list, err := migrations.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if err = migrations.Apply(t.Context(), pool, list); err != nil {
		t.Fatal(err)
	}
	store := catalog.NewPostgresStore(pool)

	ds := mustLoad(t)
	ds.Ingredients = append(ds.Ingredients,
		catalog.Ingredient{ID: "test-trait-toi", Name: "Tỏi", State: "raw", StateLabel: "Tươi", Category: "vegetables", DefaultUnit: "g", SupportedUnits: []string{"g"}},
		catalog.Ingredient{ID: "test-trait-tieu", Name: "Tiêu", State: "raw", StateLabel: "Tươi", Category: "spices", DefaultUnit: "g", SupportedUnits: []string{"g"}},
		catalog.Ingredient{ID: "test-trait-tieu-xay", Name: "Tiêu xay", State: "raw", StateLabel: "Xay", Category: "spices", DefaultUnit: "g", SupportedUnits: []string{"g"}},
		catalog.Ingredient{ID: "test-trait-giam-bong", Name: "Giăm bông", State: "raw", StateLabel: "Tươi", Category: "seasonings", DefaultUnit: "g", SupportedUnits: []string{"g"}},
		// Staple only through its category, so every read path has to load that column.
		catalog.Ingredient{ID: "test-trait-dau-hao", Name: "Dầu hào", State: "raw", StateLabel: "Đóng chai", Category: "seasonings", DefaultUnit: "g", SupportedUnits: []string{"g"}},
	)
	if err = store.UpsertDataset(t.Context(), ds); err != nil {
		t.Fatal(err)
	}

	want := map[string]struct {
		staple bool
		key    string
	}{
		"test-trait-toi":       {staple: true, key: "tỏi"},
		"test-trait-tieu":      {staple: false, key: "tiêu"},
		"test-trait-tieu-xay":  {staple: false, key: "tiêu"},
		"test-trait-giam-bong": {staple: false, key: "test-trait-giam-bong"},
		"test-trait-dau-hao":   {staple: true, key: "test-trait-dau-hao"},
	}
	ids := make([]string, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}

	byID, err := store.GetIngredientsByIDs(t.Context(), ids)
	if err != nil {
		t.Fatal(err)
	}
	_, ingMap, err := catalog.MatchData(t.Context(), store)
	if err != nil {
		t.Fatal(err)
	}
	for id, w := range want {
		for source, got := range map[string]catalog.Ingredient{"GetIngredientsByIDs": byID[id], "MatchData": ingMap[id]} {
			if got.Staple != w.staple || got.MatchKey != w.key {
				t.Errorf("%s(%s) traits = staple %v key %q, want staple %v key %q", source, id, got.Staple, got.MatchKey, w.staple, w.key)
			}
		}
	}
}
