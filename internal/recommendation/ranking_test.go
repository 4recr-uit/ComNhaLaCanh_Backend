package recommendation

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"comnhalacanh-backend/internal/catalog"
)

// Synthetic catalogs for ranking, staples, groups and the large-catalog overlap filter.

func synthIng(id, name, category string) catalog.Ingredient {
	return catalog.Ingredient{ID: id, Name: name, State: "raw", StateLabel: "Tươi", Category: category, DefaultUnit: "g", SupportedUnits: []string{"g"}}
}

func synthMain(ingID, name string, grams float64) catalog.RecipeIngredient {
	return catalog.RecipeIngredient{IngredientID: ingID, DisplayName: name, Role: catalog.RoleMain, Quantity: floatPtr(grams), Unit: "g"}
}

func synthRole(ingID, name string, role catalog.IngredientRole, grams float64) catalog.RecipeIngredient {
	return catalog.RecipeIngredient{IngredientID: ingID, DisplayName: name, Role: role, Quantity: floatPtr(grams), Unit: "g"}
}

func synthRecipe(id, title string, lines ...catalog.RecipeIngredient) catalog.Recipe {
	return catalog.Recipe{
		ID: id, Title: title, DefaultServings: 2, Source: "test", Difficulty: "easy", SpiceLevel: "none",
		Ingredients: lines,
		Steps:       []catalog.CookingStep{{ID: id + "-step", Order: 1, Instruction: "Nấu"}},
	}
}

func synthEngine(t *testing.T, ings []catalog.Ingredient, recs []catalog.Recipe) *Engine {
	t.Helper()
	store, err := catalog.NewMemoryStore(catalog.Dataset{Ingredients: ings, Recipes: recs})
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	return NewEngine(store)
}

func recommend(t *testing.T, e *Engine, req Request) Response {
	t.Helper()
	res, err := e.Recommend(context.Background(), req)
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	return res
}

func ids(matches []RecipeMatch) []string {
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, m.Recipe.ID)
	}
	return out
}

func indexOf(list []string, id string) int {
	for i, v := range list {
		if v == id {
			return i
		}
	}
	return -1
}

func pantryItem(id string, grams float64) PantryItem {
	return PantryItem{IngredientID: id, Quantity: floatPtr(grams), Unit: "g"}
}

var (
	ingPork  = synthIng("ing-pork", "Thịt heo", "fresh_meat")
	ingEgg   = synthIng("ing-egg", "Trứng vịt", "egg")
	ingTofu  = synthIng("ing-tofu", "Đậu hũ non", "others")
	ingGarlc = synthIng("ing-garlic", "Tỏi", "vegetables")
)

// Pork 300 g on hand: the pork dish that is short on pork must still rank above a dish with no pork.
func TestRankingPrefersPantryMainsOverAbsentOnes(t *testing.T) {
	recs := []catalog.Recipe{
		synthRecipe("z-pork-egg", "Thịt heo kho trứng",
			synthMain("ing-pork", "Thịt heo", 400), synthMain("ing-egg", "Trứng vịt", 2)),
		synthRecipe("a-tofu-egg", "Đậu hũ sốt trứng",
			synthMain("ing-tofu", "Đậu hũ non", 200), synthMain("ing-egg", "Trứng vịt", 2)),
	}
	e := synthEngine(t, []catalog.Ingredient{ingPork, ingEgg, ingTofu}, recs)
	res := recommend(t, e, Request{Servings: 2, Pantry: []PantryItem{pantryItem("ing-pork", 300), pantryItem("ing-egg", 2)}})
	got := ids(res.NeedMore)
	if len(got) != 2 || got[0] != "z-pork-egg" {
		t.Fatalf("expected pork dish first in need_more, got %v", got)
	}
}

// A main ingredient with no quantity still counts as matched and as an unknown item.
func TestRankingCountsUnknownQuantityMains(t *testing.T) {
	recs := []catalog.Recipe{synthRecipe("pork-egg", "Thịt heo trứng",
		synthMain("ing-pork", "Thịt heo", 300), synthMain("ing-egg", "Trứng vịt", 2))}
	e := synthEngine(t, []catalog.Ingredient{ingPork, ingEgg}, recs)
	res := recommend(t, e, Request{Servings: 2, Pantry: []PantryItem{
		{IngredientID: "ing-pork"},
		pantryItem("ing-egg", 2),
	}})
	m, ok := findMatch(res.NeedCheck, "pork-egg")
	if !ok {
		t.Fatalf("expected pork-egg in need_check, got %+v", res)
	}
	if m.MatchedMainCount != 2 || m.TotalMainCount != 2 {
		t.Fatalf("expected 2 of 2 core mains present, got %d of %d", m.MatchedMainCount, m.TotalMainCount)
	}
}

// Two present mains beat one present main when both dishes are otherwise complete.
func TestRankingPrefersDishUsingMoreOfThePantry(t *testing.T) {
	ingBeef := synthIng("ing-beef", "Thịt bò", "fresh_meat")
	ingCarrot := synthIng("ing-carrot", "Cà rốt", "vegetables")
	recs := []catalog.Recipe{
		synthRecipe("a-single", "Thịt bò một mình", synthMain("ing-beef", "Thịt bò", 100)),
		synthRecipe("z-pair", "Thịt bò cà rốt", synthMain("ing-beef", "Thịt bò", 100), synthMain("ing-carrot", "Cà rốt", 100)),
	}
	e := synthEngine(t, []catalog.Ingredient{ingBeef, ingCarrot, ingPork}, recs)
	res := recommend(t, e, Request{Servings: 2, Pantry: []PantryItem{
		pantryItem("ing-beef", 500), pantryItem("ing-carrot", 500), pantryItem("ing-pork", 100),
	}})
	got := ids(res.CookNow)
	if len(got) != 2 || got[0] != "z-pair" {
		t.Fatalf("expected the two-main dish first in cook_now, got %v", got)
	}
}

// Owning only ground pepper satisfies a "Tiêu" line through the shared match key.
func TestGroupedPepperSatisfiesLine(t *testing.T) {
	ingPepper := synthIng("ing-pepper", "Tiêu", "spices")
	ingPepperGround := synthIng("ing-pepper-ground", "Tiêu xay", "spices")
	recs := []catalog.Recipe{synthRecipe("pork-pepper", "Thịt heo tiêu",
		synthMain("ing-pork", "Thịt heo", 100),
		synthRole("ing-pepper", "Tiêu", catalog.RoleRequiredSeasoning, 5))}
	e := synthEngine(t, []catalog.Ingredient{ingPork, ingPepper, ingPepperGround}, recs)
	res := recommend(t, e, Request{Servings: 2, Pantry: []PantryItem{
		pantryItem("ing-pork", 200), pantryItem("ing-pepper-ground", 10),
	}})
	if _, ok := findMatch(res.CookNow, "pork-pepper"); !ok {
		t.Fatalf("expected pork-pepper in cook_now with only ground pepper, got cookNow=%v needMore=%v", ids(res.CookNow), ids(res.NeedMore))
	}
}

// A staple present without a quantity does not block cook_now, and its name stays out of the reason.
func TestStapleWithoutQuantityIsAvailable(t *testing.T) {
	recs := []catalog.Recipe{synthRecipe("pork-garlic", "Thịt heo tỏi",
		synthMain("ing-pork", "Thịt heo", 100),
		synthMain("ing-garlic", "Tỏi", 10))}
	e := synthEngine(t, []catalog.Ingredient{ingPork, ingGarlc}, recs)
	res := recommend(t, e, Request{Servings: 2, Pantry: []PantryItem{
		pantryItem("ing-pork", 200), {IngredientID: "ing-garlic"},
	}})
	m, ok := findMatch(res.CookNow, "pork-garlic")
	if !ok {
		t.Fatalf("expected pork-garlic in cook_now, got needCheck=%v needMore=%v", ids(res.NeedCheck), ids(res.NeedMore))
	}
	if m.Reason != "Đủ thịt heo cho 2 phần" {
		t.Fatalf("staple must not be named in the reason, got %q", m.Reason)
	}
}

// A staple with a known quantity that is too small is still missing.
func TestInsufficientKnownStapleIsMissing(t *testing.T) {
	recs := []catalog.Recipe{synthRecipe("pork-garlic", "Thịt heo tỏi",
		synthMain("ing-pork", "Thịt heo", 100),
		synthMain("ing-garlic", "Tỏi", 10))}
	e := synthEngine(t, []catalog.Ingredient{ingPork, ingGarlc}, recs)
	res := recommend(t, e, Request{Servings: 2, Pantry: []PantryItem{
		pantryItem("ing-pork", 200), pantryItem("ing-garlic", 3),
	}})
	m, ok := findMatch(res.NeedMore, "pork-garlic")
	if !ok || len(m.MissingItems) != 1 || m.MissingItems[0].IngredientID != "ing-garlic" {
		t.Fatalf("expected garlic missing in need_more, got %+v", res)
	}
}

// An absent staple is never assumed to be owned.
func TestAbsentStapleIsMissing(t *testing.T) {
	recs := []catalog.Recipe{synthRecipe("pork-garlic", "Thịt heo tỏi",
		synthMain("ing-pork", "Thịt heo", 100),
		synthMain("ing-garlic", "Tỏi", 10))}
	e := synthEngine(t, []catalog.Ingredient{ingPork, ingGarlc}, recs)
	res := recommend(t, e, Request{Servings: 2, Pantry: []PantryItem{pantryItem("ing-pork", 200)}})
	m, ok := findMatch(res.NeedMore, "pork-garlic")
	if !ok || len(m.MissingItems) != 1 || m.MissingItems[0].IngredientID != "ing-garlic" {
		t.Fatalf("expected absent garlic missing, got %+v", res)
	}
}

// Raw and fried states of the same group never satisfy each other.
func TestStateSeparationWithinGroup(t *testing.T) {
	raw := synthIng("ing-tofu-raw", "Đậu phụ", "others")
	fried := synthIng("ing-tofu-fried", "Đậu phụ trắng", "others")
	fried.State = "fried"
	fried.StateLabel = "Chiên"
	recs := []catalog.Recipe{synthRecipe("tofu-fried", "Đậu chiên",
		synthMain("ing-tofu-fried", "Đậu phụ trắng", 300))}
	e := synthEngine(t, []catalog.Ingredient{raw, fried}, recs)
	res := recommend(t, e, Request{Servings: 2, Pantry: []PantryItem{pantryItem("ing-tofu-raw", 300)}})
	if _, ok := findMatch(res.CookNow, "tofu-fried"); ok {
		t.Fatal("raw tofu must not satisfy fried tofu")
	}
	if _, ok := findMatch(res.NeedMore, "tofu-fried"); !ok {
		t.Fatalf("expected tofu-fried in need_more, got %+v", res)
	}
}

// syntheticLargeCatalog builds more than 500 recipes: many garlic-only dishes, one pork dish, and filler.
func syntheticLargeCatalog(garlicFirst bool) ([]catalog.Ingredient, []catalog.Recipe) {
	ings := []catalog.Ingredient{ingPork, ingGarlc, synthIng("ing-odd", "Sầu riêng", "fresh_fruits")}
	var recs []catalog.Recipe
	for i := 0; i < 600; i++ {
		filler := fmt.Sprintf("ing-filler-%03d", i)
		ings = append(ings, synthIng(filler, fmt.Sprintf("Nguyên liệu %03d", i), "others"))
		recs = append(recs, synthRecipe(fmt.Sprintf("garlic-%03d", i), "Món tỏi",
			synthMain("ing-garlic", "Tỏi", 10), synthMain(filler, "Nguyên liệu", 50)))
	}
	recs = append(recs, synthRecipe("pork-garlic", "Thịt heo tỏi",
		synthMain("ing-pork", "Thịt heo", 100), synthMain("ing-garlic", "Tỏi", 10)))
	if garlicFirst {
		for i, j := 0, len(recs)-1; i < j; i, j = i+1, j-1 {
			recs[i], recs[j] = recs[j], recs[i]
		}
	}
	return ings, recs
}

// Large catalog: pork plus garlic returns the pork dish and no garlic-only dish.
func TestLargeCatalogPorkAndGarlicExcludesGarlicOnlyDishes(t *testing.T) {
	ings, recs := syntheticLargeCatalog(false)
	e := synthEngine(t, ings, recs)
	res := recommend(t, e, Request{Servings: 2, Pantry: []PantryItem{
		pantryItem("ing-pork", 300), {IngredientID: "ing-garlic"},
	}})
	all := append(append(append([]string{}, ids(res.CookNow)...), ids(res.NeedCheck)...), ids(res.NeedMore)...)
	if indexOf(all, "pork-garlic") < 0 {
		t.Fatalf("expected pork-garlic in results, got %v", all)
	}
	for _, id := range all {
		if strings.HasPrefix(id, "garlic-") {
			t.Fatalf("garlic-only dish %s must not match pork plus garlic", id)
		}
	}
}

// Large catalog: a pantry holding only staples still returns dishes that use them.
func TestLargeCatalogStaplesOnlyPantryStillReturnsRecipes(t *testing.T) {
	ings, recs := syntheticLargeCatalog(false)
	e := synthEngine(t, ings, recs)
	res := recommend(t, e, Request{Servings: 2, Pantry: []PantryItem{{IngredientID: "ing-garlic"}}})
	if len(res.CookNow)+len(res.NeedCheck)+len(res.NeedMore) == 0 {
		t.Fatalf("staples-only pantry must return recipes, got %+v", res)
	}
	if res.Message != "" {
		t.Fatalf("staples-only pantry must not report no overlap, got %q", res.Message)
	}
}

// Large catalog: one stray core item plus garlic falls back to the any-main rule and still yields dishes.
func TestLargeCatalogOddCoreItemFallsBackToAnyMain(t *testing.T) {
	ings, recs := syntheticLargeCatalog(false)
	e := synthEngine(t, ings, recs)
	res := recommend(t, e, Request{Servings: 2, Pantry: []PantryItem{
		pantryItem("ing-odd", 100), {IngredientID: "ing-garlic"},
	}})
	if len(res.CookNow)+len(res.NeedCheck)+len(res.NeedMore) == 0 {
		t.Fatalf("odd core item plus garlic must fall back and return garlic dishes, message=%q", res.Message)
	}
	if res.Message != "" {
		t.Fatalf("fallback must not report no overlap, got %q", res.Message)
	}
}

// Shuffling the recipe order must not change the result.
func TestRankingIsDeterministicAcrossRecipeOrder(t *testing.T) {
	ingsA, recsA := syntheticLargeCatalog(false)
	ingsB, recsB := syntheticLargeCatalog(true)
	req := Request{Servings: 2, Pantry: []PantryItem{
		pantryItem("ing-pork", 300), {IngredientID: "ing-garlic"}, pantryItem("ing-odd", 20),
	}}
	a := recommend(t, synthEngine(t, ingsA, recsA), req)
	b := recommend(t, synthEngine(t, ingsB, recsB), req)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("result depends on recipe order:\n a=%v\n b=%v", ids(a.NeedMore), ids(b.NeedMore))
	}
}
