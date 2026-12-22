package catalog

import (
	"context"
	"reflect"
	"testing"

	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

func rankTestIngredient(id, name, stateLabel string, aliases ...string) Ingredient {
	return Ingredient{
		ID:          id,
		Name:        name,
		State:       "raw",
		StateLabel:  stateLabel,
		Aliases:     aliases,
		Category:    "test",
		DefaultUnit: "g",
	}
}

func ingredientIDs(list []Ingredient) []string {
	out := make([]string, 0, len(list))
	for _, ing := range list {
		out = append(out, ing.ID)
	}
	return out
}

func TestRankIngredientsOrdering(t *testing.T) {
	tests := []struct {
		name   string
		query  string
		items  []Ingredient
		counts map[string]int
		want   []string
	}{
		{
			name:  "exact name with accents beats longer name",
			query: "thịt ba chỉ",
			items: []Ingredient{
				rankTestIngredient("thit-ba-chi-bo", "Thịt ba chỉ bò", "Tươi"),
				rankTestIngredient("thit-ba-chi", "Thịt ba chỉ", "Tươi"),
			},
			counts: map[string]int{"thit-ba-chi-bo": 50},
			want:   []string{"thit-ba-chi", "thit-ba-chi-bo"},
		},
		{
			name:  "unaccented query still puts exact name first",
			query: "thit ba chi",
			items: []Ingredient{
				rankTestIngredient("thit-ba-chi-bo", "Thịt ba chỉ bò", "Tươi"),
				rankTestIngredient("thit-ba-chi", "Thịt ba chỉ", "Tươi"),
			},
			counts: map[string]int{"thit-ba-chi-bo": 50},
			want:   []string{"thit-ba-chi", "thit-ba-chi-bo"},
		},
		{
			name:  "state label noise ranks below exact name",
			query: "cà chua",
			items: []Ingredient{
				rankTestIngredient("ca-ro", "Cá rô", "Chưa xác định"),
				rankTestIngredient("ca-chua", "Cà chua", "Tươi"),
			},
			counts: map[string]int{"ca-ro": 100, "ca-chua": 1},
			want:   []string{"ca-chua", "ca-ro"},
		},
		{
			name:  "accent-exact alias beats folded alias",
			query: "ba rọi",
			items: []Ingredient{
				rankTestIngredient("ba-roi-tuoi", "Ba rọi tươi", "Tươi"),
				rankTestIngredient("thit-ba-chi", "Thịt ba chỉ", "Tươi", "ba rọi"),
			},
			counts: map[string]int{"ba-roi-tuoi": 100},
			want:   []string{"thit-ba-chi", "ba-roi-tuoi"},
		},
		{
			name:  "folded alias exact beats name prefix",
			query: "ba roi",
			items: []Ingredient{
				rankTestIngredient("ba-roi-tuoi", "Ba rọi tươi", "Tươi"),
				rankTestIngredient("thit-ba-chi", "Thịt ba chỉ", "Tươi", "ba rọi"),
			},
			counts: map[string]int{"ba-roi-tuoi": 100},
			want:   []string{"thit-ba-chi", "ba-roi-tuoi"},
		},
		{
			name:  "same tier ordered by recipe count then id",
			query: "tỏi",
			items: []Ingredient{
				rankTestIngredient("toi-ta", "Tỏi ta", "Tươi"),
				rankTestIngredient("toi-kho", "Tỏi khô", "Khô"),
				rankTestIngredient("toi-tay", "Tỏi tây", "Tươi"),
			},
			counts: map[string]int{"toi-ta": 3, "toi-kho": 3, "toi-tay": 10},
			want:   []string{"toi-tay", "toi-kho", "toi-ta"},
		},
		{
			name:  "accent-respecting phrase match wins before popularity",
			query: "thịt bò",
			items: []Ingredient{
				rankTestIngredient("heo-thit-bo-plain", "Heo thit bo", "Tươi"),
				rankTestIngredient("heo-thit-bo", "Heo thịt bò", "Tươi"),
			},
			counts: map[string]int{"heo-thit-bo-plain": 100},
			want:   []string{"heo-thit-bo", "heo-thit-bo-plain"},
		},
		{
			name:  "blank query orders by recipe count then id",
			query: "   ",
			items: []Ingredient{
				rankTestIngredient("b", "B", "Tươi"),
				rankTestIngredient("a", "A", "Tươi"),
				rankTestIngredient("c", "C", "Tươi"),
			},
			counts: map[string]int{"a": 2, "b": 2, "c": 5},
			want:   []string{"c", "a", "b"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			matches := append([]Ingredient(nil), tt.items...)
			rankIngredients(tt.query, matches, tt.counts)
			if got := ingredientIDs(matches); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("rankIngredients(%q) = %v, want %v", tt.query, got, tt.want)
			}
		})
	}
}

// rankStoreFixture is shared by the memory and PostgreSQL parity tests.
func rankStoreFixture() Dataset {
	ings := []Ingredient{
		rankTestIngredient("thit-ba-chi", "Thịt ba chỉ", "Tươi", "ba rọi"),
		rankTestIngredient("thit-ba-chi-bo", "Thịt ba chỉ bò", "Tươi"),
		rankTestIngredient("thit-bo", "Thịt bò", "Tươi"),
		rankTestIngredient("ca-chua", "Cà chua", "Tươi"),
		rankTestIngredient("ca-ro", "Cá rô", "Chưa xác định"),
	}
	mk := func(id string, ingIDs ...string) Recipe {
		lines := make([]RecipeIngredient, 0, len(ingIDs))
		for _, ingID := range ingIDs {
			lines = append(lines, RecipeIngredient{IngredientID: ingID, DisplayName: ingID, Role: RoleMain})
		}
		return Recipe{
			ID:              id,
			Title:           "Món " + id,
			Category:        "main",
			Difficulty:      "easy",
			SpiceLevel:      "none",
			DefaultServings: 2,
			EditorialOrder:  1,
			Source:          "test-rank",
			Ingredients:     lines,
			Steps:           []CookingStep{{ID: id + "-s1", Order: 1, Instruction: "Nấu chín."}},
		}
	}
	return Dataset{
		Ingredients: ings,
		Recipes: []Recipe{
			mk("r-1", "thit-bo", "ca-ro"),
			mk("r-2", "thit-bo"),
			mk("r-3", "thit-bo", "thit-ba-chi-bo"),
			mk("r-4", "ca-ro"),
			mk("r-5", "ca-ro"),
			mk("r-6", "ca-chua"),
		},
	}
}

func runIngredientRankSuite(t *testing.T, store Store) {
	t.Helper()
	ctx := context.Background()
	cases := []struct {
		query string
		limit int
		want  []string
	}{
		{"thịt ba chỉ", 20, []string{"thit-ba-chi", "thit-ba-chi-bo"}},
		{"thit ba chi", 20, []string{"thit-ba-chi", "thit-ba-chi-bo"}},
		{"cà chua", 20, []string{"ca-chua", "ca-ro"}},
		{"ba rọi", 20, []string{"thit-ba-chi"}},
		// Popularity (thit-bo: 3 recipes) decides before ID; limit must apply after ranking.
		{"thịt", 2, []string{"thit-bo", "thit-ba-chi-bo"}},
	}
	for _, tc := range cases {
		got, err := store.SearchIngredients(ctx, tc.query, tc.limit)
		if err != nil {
			t.Fatalf("SearchIngredients(%q): %v", tc.query, err)
		}
		if ids := ingredientIDs(got); !reflect.DeepEqual(ids, tc.want) {
			t.Fatalf("SearchIngredients(%q, %d) = %v, want %v", tc.query, tc.limit, ids, tc.want)
		}
	}
}

func TestMemoryStoreIngredientRanking(t *testing.T) {
	ds := rankStoreFixture()
	store, err := NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	runIngredientRankSuite(t, store)

	// Recipe counts must follow later upserts: thit-ba-chi now appears in one recipe, tying thit-ba-chi-bo.
	ds.Recipes = append(ds.Recipes, Recipe{
		ID: "r-7", Title: "Thịt kho", Category: "main", Difficulty: "easy", SpiceLevel: "none",
		DefaultServings: 2, EditorialOrder: 7, Source: "test-rank",
		Ingredients: []RecipeIngredient{{IngredientID: "thit-ba-chi", DisplayName: "Thịt ba chỉ", Role: RoleMain}},
		Steps:       []CookingStep{{ID: "r-7-s1", Order: 1, Instruction: "Kho."}},
	})
	if err := store.UpsertDataset(context.Background(), ds); err != nil {
		t.Fatalf("UpsertDataset: %v", err)
	}
	got, err := store.SearchIngredients(context.Background(), "thịt", 2)
	if err != nil {
		t.Fatalf("SearchIngredients: %v", err)
	}
	if want := []string{"thit-bo", "thit-ba-chi"}; !reflect.DeepEqual(ingredientIDs(got), want) {
		t.Fatalf("after upsert SearchIngredients(thịt, 2) = %v, want %v", ingredientIDs(got), want)
	}
}

func TestPostgresStoreIngredientRankingParity(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	list, err := migrations.Embedded()
	if err != nil {
		t.Fatalf("migrations.Embedded: %v", err)
	}
	if err := migrations.Apply(ctx, pool, list); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}
	pgStore := NewPostgresStore(pool)
	if err := pgStore.UpsertDataset(ctx, rankStoreFixture()); err != nil {
		t.Fatalf("UpsertDataset: %v", err)
	}
	runIngredientRankSuite(t, pgStore)
}
