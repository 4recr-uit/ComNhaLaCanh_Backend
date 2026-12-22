package catalog

import (
	"context"
	"fmt"
	"testing"
)

func buildScaledSearchStore(b *testing.B, count int) *MemoryStore {
	b.Helper()
	ds := buildSearchFixtureDataset()
	baseLen := len(ds.Recipes)
	for len(ds.Recipes) < count {
		i := len(ds.Recipes)
		src := ds.Recipes[i%baseLen]
		r := src
		r.ID = fmt.Sprintf("bench-%05d", i)
		r.EditorialOrder = 100 + i
		r.Ingredients = make([]RecipeIngredient, len(src.Ingredients))
		for j, line := range src.Ingredients {
			line.ID = fmt.Sprintf("%s-ing-%d", r.ID, j)
			r.Ingredients[j] = line
		}
		r.Steps = []CookingStep{{ID: r.ID + "-s1", Order: 1, Instruction: "Nấu."}}
		ds.Recipes = append(ds.Recipes, r)
	}
	ds.Recipes = ds.Recipes[:count]
	store, err := NewMemoryStore(ds)
	if err != nil {
		b.Fatalf("NewMemoryStore(%d): %v", count, err)
	}
	return store
}

func BenchmarkMemoryStoreSearchScale(b *testing.B) {
	ctx := context.Background()
	cases := []struct {
		name   string
		filter RecipeFilter
	}{
		{"browse", RecipeFilter{Query: "", PageSize: 20}},
		{"exact_title", RecipeFilter{Query: "thịt kho", PageSize: 20}},
		{"multi_token_title", RecipeFilter{Query: "rau muong xao toi", PageSize: 20}},
		{"no_result", RecipeFilter{Query: "mon khong ton tai xyz", PageSize: 20}},
		{"auto_ing_fallback", RecipeFilter{Query: "nước dừa", Scope: "auto", PageSize: 20}},
		{"explicit_ing", RecipeFilter{Query: "tỏi", Scope: "ingredient", PageSize: 20}},
		{"filtered", RecipeFilter{Query: "thịt kho", Category: "main", MaxMinutes: 35, PageSize: 20}},
	}
	for _, size := range []int{1000, 5000, 10000} {
		store := buildScaledSearchStore(b, size)
		for _, tc := range cases {
			b.Run(fmt.Sprintf("n=%d/%s", size, tc.name), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if _, err := store.ListRecipes(ctx, tc.filter); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
