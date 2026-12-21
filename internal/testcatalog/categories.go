// Package testcatalog provides production-shaped category fixtures shared by integration tests.
package testcatalog

import (
	"encoding/json"
	"fmt"
	"testing"

	"comnhalacanh-backend/internal/catalog"
)

type Fixture struct {
	Dataset  catalog.Dataset
	Expected map[string]string
	Sources  map[string]string
}

func Categories(t *testing.T) Fixture {
	t.Helper()
	var policy struct {
		Cases []struct {
			Name, Title, SourceCategory, Expected string
			Ingredients                           []struct {
				Name    string
				Primary bool
			}
		}
	}
	if err := json.Unmarshal(catalog.CategoryPolicyJSON, &policy); err != nil {
		t.Fatal(err)
	}
	f := Fixture{Expected: map[string]string{}, Sources: map[string]string{}}
	for n, c := range policy.Cases {
		id := "category-" + c.Name
		minutes := 15
		r := catalog.Recipe{ID: id, Title: c.Title, Category: c.SourceCategory, DefaultServings: 2, TotalMinutes: &minutes, EditorialOrder: n, Source: "fixture:recipe-category-policy-v1"}
		f.Expected[id] = c.Expected
		f.Sources[id] = c.SourceCategory
		for i, line := range c.Ingredients {
			iid := fmt.Sprintf("%s-i%d", id, i)
			f.Dataset.Ingredients = append(f.Dataset.Ingredients, catalog.Ingredient{ID: iid, Name: line.Name, State: "raw", StateLabel: "Tươi", Category: "others", DefaultUnit: "g", SupportedUnits: []string{"g"}})
			role := catalog.RoleOptional
			if line.Primary {
				role = catalog.RoleMain
			}
			qty := 100.0
			r.Ingredients = append(r.Ingredients, catalog.RecipeIngredient{ID: iid, IngredientID: iid, DisplayName: line.Name, Quantity: &qty, Unit: "g", Role: role})
		}
		if len(r.Ingredients) == 0 {
			iid := id + "-water"
			f.Dataset.Ingredients = append(f.Dataset.Ingredients, catalog.Ingredient{ID: iid, Name: "Nước", State: "raw", StateLabel: "Nước", Category: "others", DefaultUnit: "ml", SupportedUnits: []string{"ml"}})
			r.Ingredients = []catalog.RecipeIngredient{{ID: iid, IngredientID: iid, DisplayName: "Nước", Role: catalog.RoleToTaste}}
		}
		r.Steps = []catalog.CookingStep{{ID: id + "-step", Order: 1, Instruction: "Chuẩn bị và chế biến nguyên liệu."}}
		f.Dataset.Recipes = append(f.Dataset.Recipes, r)
	}
	return f
}
