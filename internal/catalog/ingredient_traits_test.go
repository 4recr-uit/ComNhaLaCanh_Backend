package catalog

import (
	"context"
	"testing"

	"comnhalacanh-backend/internal/textnorm"
)

func traitIngredient(id, name, category string) Ingredient {
	return Ingredient{ID: id, Name: name, State: "raw", StateLabel: "Tươi", Category: category, DefaultUnit: "g", SupportedUnits: []string{"g"}}
}

func TestStapleByCategoryAndName(t *testing.T) {
	cases := []struct {
		name     string
		category string
		want     bool
	}{
		{"Hạt nêm", "seasonings", true},
		{"Hạt nêm", "seasoning", true},
		{"Dầu hào", "oil", true},
		{"Lá cà ri", "aromatic", true},
		{"Tỏi", "vegetables", true},
		{"Hành tím", "vegetables", true},
		{"Nước", "beverages", true},
		{"Thịt bò", "fresh_meat", false},
		{"Cà chua", "vegetables", false},
	}
	for _, tc := range cases {
		ing := enrichIngredient(traitIngredient("ing-x", tc.name, tc.category))
		if ing.Staple != tc.want {
			t.Errorf("Staple(%q, %q) = %v, want %v", tc.name, tc.category, ing.Staple, tc.want)
		}
	}
}

func TestStapleExceptionsNeverStaple(t *testing.T) {
	for _, name := range []string{"Giăm bông", "Cải thảo muối", "Bắp hạt", "Bột chiên giòn", "Bột lọc"} {
		ing := enrichIngredient(traitIngredient("ing-x", name, "seasonings"))
		if ing.Staple {
			t.Errorf("%q with seasonings category must not be staple", name)
		}
	}
}

func TestStapleNameIsAccentSensitive(t *testing.T) {
	if enrichIngredient(traitIngredient("ing-x", "Toi", "vegetables")).Staple {
		t.Error("unaccented \"Toi\" must not match the staple name \"tỏi\"")
	}
	if !enrichIngredient(traitIngredient("ing-x", "  TỎI  ", "vegetables")).Staple {
		t.Error("case and surrounding whitespace must not block the staple name match")
	}
}

func TestMatchKeysShareReviewedGroups(t *testing.T) {
	key := func(name string) string {
		return enrichIngredient(traitIngredient("ing-id-"+name, name, "others")).MatchKey
	}
	if key("Tiêu xay") != key("Tiêu") || key("Tiêu") != "tiêu" {
		t.Errorf("Tiêu and Tiêu xay must share key tiêu, got %q and %q", key("Tiêu"), key("Tiêu xay"))
	}
	if key("Thịt ba chỉ bò") == key("Thịt ba chỉ") {
		t.Error("Thịt ba chỉ bò must not share a key with Thịt ba chỉ")
	}
	if key("Thịt ba chỉ bò") != "ing-id-Thịt ba chỉ bò" {
		t.Errorf("ungrouped ingredient must use its own ID, got %q", key("Thịt ba chỉ bò"))
	}
	if key("Tieu") == key("Tiêu") {
		t.Error("unaccented Tieu must not match Tiêu")
	}
}

func TestMatchGroupsWellFormed(t *testing.T) {
	seen := map[string]int{}
	for i, group := range ingredientMatchGroups {
		if len(group) < 2 {
			t.Errorf("group %d has %d member(s), want more than one", i, len(group))
		}
		for _, name := range group {
			norm := textnorm.NormalizePreservingAccents(name)
			if prev, dup := seen[norm]; dup {
				t.Errorf("name %q appears in group %d and group %d", name, prev, i)
			}
			seen[norm] = i
		}
	}
}

func TestStoresExposeTraitsThroughMatchDataAndLookups(t *testing.T) {
	ds := Dataset{
		Ingredients: []Ingredient{
			traitIngredient("ing-garlic", "Tỏi", "vegetables"),
			traitIngredient("ing-pepper-ground", "Tiêu xay", "spices"),
			traitIngredient("ing-pepper", "Tiêu", "spices"),
			traitIngredient("ing-pork-belly-beef", "Thịt ba chỉ bò", "fresh_meat"),
		},
		Recipes: []Recipe{{
			ID: "rec-trait", Title: "Trait", DefaultServings: 2, Source: "test",
			Steps: []CookingStep{{ID: "step-1", Order: 1, Instruction: "Nấu"}},
			Ingredients: []RecipeIngredient{
				{IngredientID: "ing-garlic", DisplayName: "Tỏi", Role: RoleMain, Quantity: ptrFloat(5), Unit: "g"},
				{IngredientID: "ing-pepper", DisplayName: "Tiêu", Role: RoleRequiredSeasoning, Quantity: ptrFloat(2), Unit: "g"},
				{IngredientID: "ing-pepper-ground", DisplayName: "Tiêu xay", Role: RoleRequiredSeasoning, Quantity: ptrFloat(2), Unit: "g"},
				{IngredientID: "ing-pork-belly-beef", DisplayName: "Thịt ba chỉ bò", Role: RoleMain, Quantity: ptrFloat(100), Unit: "g"},
			},
		}},
	}
	store, err := NewMemoryStore(ds)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ids := []string{"ing-garlic", "ing-pepper", "ing-pepper-ground", "ing-pork-belly-beef"}

	byID, err := store.GetIngredientsByIDs(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	assertTraits(t, "GetIngredientsByIDs", byID)

	_, ingMap, err := MatchData(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	assertTraits(t, "MatchData", ingMap)
}

func assertTraits(t *testing.T, source string, got map[string]Ingredient) {
	t.Helper()
	want := map[string]struct {
		staple bool
		key    string
	}{
		"ing-garlic":          {staple: true, key: "tỏi"},
		"ing-pepper":          {staple: false, key: "tiêu"},
		"ing-pepper-ground":   {staple: false, key: "tiêu"},
		"ing-pork-belly-beef": {staple: false, key: "ing-pork-belly-beef"},
	}
	for id, w := range want {
		ing, ok := got[id]
		if !ok {
			t.Errorf("%s: missing %s", source, id)
			continue
		}
		if ing.Staple != w.staple || ing.MatchKey != w.key {
			t.Errorf("%s(%s) traits = staple %v key %q, want staple %v key %q", source, id, ing.Staple, ing.MatchKey, w.staple, w.key)
		}
	}
}

func ptrFloat(v float64) *float64 { return &v }

// Interchangeable names must agree on being a staple, or one spelling would count as a core ingredient.
func TestMatchGroupsAgreeOnStapleNames(t *testing.T) {
	for _, group := range ingredientMatchGroups {
		_, want := stapleNameSet[textnorm.NormalizePreservingAccents(group[0])]
		for _, name := range group[1:] {
			if _, got := stapleNameSet[textnorm.NormalizePreservingAccents(name)]; got != want {
				t.Errorf("group %q: staple by name = %v for %q, want %v", group[0], got, name, want)
			}
		}
	}
}
