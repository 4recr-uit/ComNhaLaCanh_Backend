package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

type categoryCase struct {
	Name           string `json:"name"`
	Title          string `json:"title"`
	SourceCategory string `json:"sourceCategory"`
	Ingredients    []struct {
		Name    string `json:"name"`
		Primary bool   `json:"primary"`
	} `json:"ingredients"`
	Expected string `json:"expected"`
}

func categoryCases(t *testing.T) []categoryCase {
	t.Helper()
	var fixture struct {
		Cases []categoryCase `json:"cases"`
	}
	if err := json.Unmarshal(CategoryPolicyJSON, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture.Cases
}
func TestSharedCategoryPolicyPreservesIDsAndSource(t *testing.T) {
	for _, c := range categoryCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			rec := Recipe{ID: "preserve-" + c.Name, Title: c.Title, Category: c.SourceCategory}
			for n, i := range c.Ingredients {
				role := RoleOptional
				if i.Primary {
					role = RoleMain
				}
				rec.Ingredients = append(rec.Ingredients, RecipeIngredient{ID: fmt.Sprint(n), IngredientID: fmt.Sprint(n), DisplayName: i.Name, Role: role})
			}
			before := cloneRecipe(rec)
			NormalizeRecipeCategory(&rec)
			if rec.Category != c.Expected {
				t.Fatalf("got %s want %s (%+v)", rec.Category, c.Expected, rec)
			}
			if rec.ID != before.ID || !reflect.DeepEqual(rec.Ingredients, before.Ingredients) {
				t.Fatal("normalization changed identity or recipe lines")
			}
			if recipeStorageCategory(rec) != c.SourceCategory {
				t.Fatalf("source lost: %+v", rec)
			}
			once := rec
			NormalizeRecipeCategory(&rec)
			if !reflect.DeepEqual(rec, once) {
				t.Fatal("normalization is not idempotent")
			}
			if !MatchesRecipeCategory(rec, c.Expected) || !MatchesRecipeCategory(rec, "all") || (c.SourceCategory != "other" && !MatchesRecipeCategory(rec, c.SourceCategory)) {
				t.Fatal("normalized/source filter mismatch")
			}
		})
	}
}
func TestCategoryListsKeepOtherVisibleAndResetCursor(t *testing.T) {
	ds, err := LoadDatasetFromFile("../../data/seed.json")
	if err != nil {
		t.Fatal(err)
	}
	base := cloneRecipe(ds.Recipes[0])
	base.ID = "source-soup"
	base.Title = "Canh thử nghiệm"
	base.Category = "mon_canh"
	base.SourceCategory = ""
	other := cloneRecipe(base)
	other.ID = "source-dessert"
	other.Title = "Chè thử nghiệm"
	other.Category = "mon_che"
	ds.Recipes = append(ds.Recipes, base, other)
	store, err := NewMemoryStore(ds)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first, err := store.ListRecipes(ctx, RecipeFilter{Category: "soup", PageSize: 1})
	if err != nil || first.Total < 2 || first.NextCursor == "" {
		t.Fatalf("%+v %v", first, err)
	}
	if _, err = store.ListRecipes(ctx, RecipeFilter{Category: "vegetable", Cursor: first.NextCursor}); err != ErrInvalidCursor {
		t.Fatal("cursor crossed application groups", err)
	}
	filtered, err := store.ListRecipes(ctx, RecipeFilter{Category: "soup", Query: "thử nghiệm", IDs: []string{base.ID, other.ID}})
	if err != nil || len(filtered.Items) != 1 || filtered.Items[0].ID != base.ID || filtered.Items[0].SourceCategory != "mon_canh" {
		t.Fatalf("%+v %v", filtered, err)
	}
	rec, err := store.GetRecipe(ctx, other.ID)
	if err != nil || rec.Category != "other" {
		t.Fatalf("%+v %v", rec, err)
	}
	all, err := store.ListRecipes(ctx, RecipeFilter{IDs: []string{other.ID}})
	if err != nil || len(all.Items) != 1 {
		t.Fatalf("other disappeared from All: %+v %v", all, err)
	}
	if err = store.UpsertDataset(ctx, ds); err != nil {
		t.Fatal(err)
	}
	again, _ := store.GetRecipe(ctx, base.ID)
	if again.ID != base.ID || again.SourceCategory != "mon_canh" || again.Category != "soup" {
		t.Fatal(again)
	}
}
