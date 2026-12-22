package catalog_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

func TestPostgresDerivedAvoidTagsParity(t *testing.T) {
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
		catalog.Ingredient{ID: "test-tom-kho", Name: "Tôm khô", State: "raw", StateLabel: "Khô", Category: "seafood", DefaultUnit: "g", SupportedUnits: []string{"g"}},
		catalog.Ingredient{ID: "test-dau-phong", Name: "Đậu phộng rang", Aliases: []string{"Lạc rang"}, State: "raw", StateLabel: "Rang", Category: "nuts", DefaultUnit: "g", SupportedUnits: []string{"g"}, AvoidTags: []string{"mushroom"}},
		catalog.Ingredient{ID: "test-tom-chay", Name: "Tôm chay", State: "raw", StateLabel: "Chay", Category: "vegetarian", DefaultUnit: "g", SupportedUnits: []string{"g"}},
	)
	if err = store.UpsertDataset(t.Context(), ds); err != nil {
		t.Fatal(err)
	}

	ids := []string{"test-tom-kho", "test-dau-phong", "test-tom-chay"}
	wantTags := map[string][]string{
		"test-tom-kho":   {"shrimp"},
		"test-dau-phong": {"mushroom", "peanut"},
		"test-tom-chay":  nil,
	}

	byID, err := store.GetIngredientsByIDs(t.Context(), ids)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range wantTags {
		if got := byID[id].AvoidTags; len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
			t.Errorf("GetIngredientsByIDs(%s).AvoidTags = %v, want %v", id, got, want)
		}
	}

	found, err := store.SearchIngredients(t.Context(), "tom kho", 20)
	if err != nil {
		t.Fatal(err)
	}
	var sawShrimp bool
	for _, ing := range found {
		if ing.ID == "test-tom-kho" {
			sawShrimp = reflect.DeepEqual(ing.AvoidTags, []string{"shrimp"})
		}
	}
	if !sawShrimp {
		t.Errorf("SearchIngredients did not return derived shrimp tag for test-tom-kho: %+v", found)
	}

	_, ingMap, err := catalog.MatchData(t.Context(), store)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range wantTags {
		if got := ingMap[id].AvoidTags; len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
			t.Errorf("MatchData(%s).AvoidTags = %v, want %v", id, got, want)
		}
	}

	// The stored column must hold exactly what the dataset gave, with no derived tags written back.
	stored := map[string]string{}
	for _, id := range ids {
		var raw string
		if err := pool.QueryRow(t.Context(), `SELECT avoid_tags::text FROM ingredients WHERE id=$1`, id).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		stored[id] = raw
	}
	wantStored := map[string][]string{
		"test-tom-kho":   {},
		"test-dau-phong": {"mushroom"},
		"test-tom-chay":  {},
	}
	for id, want := range wantStored {
		var got []string
		if err := json.Unmarshal([]byte(stored[id]), &got); err != nil {
			t.Fatalf("avoid_tags for %s is not a JSON array: %q", id, stored[id])
		}
		if !reflect.DeepEqual(got, want) && !(len(got) == 0 && len(want) == 0) {
			t.Errorf("stored avoid_tags for %s = %v, want %v", id, got, want)
		}
	}
}
