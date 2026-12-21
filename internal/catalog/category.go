package catalog

import (
	_ "embed"
	"encoding/json"
	"strings"

	"comnhalacanh-backend/internal/textnorm"
)

// CategoryPolicyJSON is mirrored by the Python pipeline and checked by the contract validator.
//
//go:embed recipe_category_policy.json
var CategoryPolicyJSON []byte

type categoryPolicy struct {
	Canonical                 []string `json:"canonical"`
	SoupCategories            []string `json:"soupCategories"`
	MainCategories            []string `json:"mainCategories"`
	VegetableCategories       []string `json:"vegetableCategories"`
	OtherCategories           []string `json:"otherCategories"`
	OtherTitlePrefixes        []string `json:"otherTitlePrefixes"`
	SoupTitlePrefixes         []string `json:"soupTitlePrefixes"`
	SoupTitleExclusions       []string `json:"soupTitleExclusions"`
	IgnoredIngredientPrefixes []string `json:"ignoredIngredientPrefixes"`
	PlantProteinExclusions    []string `json:"plantProteinExclusions"`
	ProteinPrefixes           []string `json:"proteinPrefixes"`
	AccentedProteinPrefixes   []string `json:"accentedProteinPrefixes"`
	VegetablePrefixes         []string `json:"vegetablePrefixes"`
}

var recipeCategoryPolicy = func() categoryPolicy {
	var p categoryPolicy
	if err := json.Unmarshal(CategoryPolicyJSON, &p); err != nil {
		panic(err)
	}
	return p
}()

func categoryWords(value string) string { return textnorm.Normalize(TitleWords(value)) }
func categoryHasPrefix(value string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if value == prefix || strings.HasPrefix(value, prefix+" ") {
			return true
		}
	}
	return false
}
func categoryContains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
func categoryProtein(name string) bool {
	p := recipeCategoryPolicy
	words := categoryWords(name)
	if categoryHasPrefix(words, p.IgnoredIngredientPrefixes) || categoryHasPrefix(words, p.PlantProteinExclusions) {
		return false
	}
	return categoryHasPrefix(words, p.ProteinPrefixes) || categoryHasPrefix(TitleWords(name), p.AccentedProteinPrefixes)
}
func categoryVegetable(name string) bool {
	words := categoryWords(name)
	return !categoryHasPrefix(words, recipeCategoryPolicy.IgnoredIngredientPrefixes) && categoryHasPrefix(words, recipeCategoryPolicy.VegetablePrefixes)
}

// NormalizeRecipeCategory projects a source category into the application's meal groups.
// It never changes IDs or source data. Unknown/standalone meals stay visible in All as other.
func NormalizeRecipeCategory(rec *Recipe) {
	source := rec.SourceCategory
	if source == "" {
		source = rec.Category
	}
	p := recipeCategoryPolicy
	sourceWords := categoryWords(source)
	if !categoryContains(p.Canonical, sourceWords) && source != "" {
		rec.SourceCategory = source
	}
	if categoryContains(p.Canonical, sourceWords) {
		rec.Category = sourceWords
		return
	}
	rec.Category = "other"
	title := categoryWords(rec.Title)
	if categoryContains(p.OtherCategories, sourceWords) || categoryHasPrefix(title, p.OtherTitlePrefixes) {
		return
	}
	if categoryContains(p.SoupCategories, sourceWords) || (categoryHasPrefix(TitleWords(rec.Title), p.SoupTitlePrefixes) && !categoryHasPrefix(TitleWords(rec.Title), p.SoupTitleExclusions)) {
		rec.Category = "soup"
		return
	}
	if categoryContains(p.MainCategories, sourceWords) {
		rec.Category = "main"
		return
	}
	for _, line := range rec.Ingredients {
		if line.Role == RoleMain && categoryProtein(line.DisplayName) {
			rec.Category = "main"
			return
		}
	}
	if categoryProtein(rec.Title) {
		rec.Category = "main"
		return
	}
	for _, line := range rec.Ingredients {
		if line.Role == RoleMain && categoryVegetable(line.DisplayName) {
			rec.Category = "vegetable"
			return
		}
	}
	if categoryContains(p.VegetableCategories, sourceWords) || categoryVegetable(rec.Title) {
		rec.Category = "vegetable"
	}
}

// Stored categories retain provenance; normalization is a read projection for old and new rows.
func recipeStorageCategory(rec Recipe) string {
	if rec.SourceCategory != "" {
		return rec.SourceCategory
	}
	return rec.Category
}

// MatchesRecipeCategory also preserves the legacy source-category query behavior.
func MatchesRecipeCategory(rec Recipe, category string) bool {
	if category == "" || category == "all" {
		return true
	}
	if category == "other" || categoryContains(recipeCategoryPolicy.Canonical, category) {
		return rec.Category == category
	}
	return rec.SourceCategory != "" && rec.SourceCategory == category
}
