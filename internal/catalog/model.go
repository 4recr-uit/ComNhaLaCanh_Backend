package catalog

import "time"

// IngredientRole classifies how strictly an ingredient affects recommendations and nutrition.
type IngredientRole string

const (
	RoleMain              IngredientRole = "main"
	RoleRequiredSeasoning IngredientRole = "required_seasoning"
	RoleToTaste           IngredientRole = "to_taste"
	RoleOptional          IngredientRole = "optional"
)

// Dataset represents the full editorial catalog loaded from seed.json or imported into PostgreSQL.
type Dataset struct {
	Ingredients []Ingredient `json:"ingredients"`
	Recipes     []Recipe     `json:"recipes"`
	Collections []Collection `json:"collections"`
}

// UnitConversion captures an ingredient-specific unit-to-gram conversion with its source note.
type UnitConversion struct {
	Unit         string  `json:"unit"`
	GramsPerUnit float64 `json:"gramsPerUnit"`
	BasisNote    string  `json:"basisNote"`
}

// NutritionProfile stores per-100g edible values and attribution metadata.
type NutritionProfile struct {
	SourceCode          string  `json:"sourceCode"`
	SourceName          string  `json:"sourceName"`
	SourceVersion       string  `json:"sourceVersion"`
	FoodState           string  `json:"foodState"`
	EdiblePortionFactor float64 `json:"ediblePortionFactor"`
	KcalPer100g         float64 `json:"kcalPer100g"`
	ProteinGPer100g     float64 `json:"proteinGPer100g"`
	CarbsGPer100g       float64 `json:"carbsGPer100g"`
	FatGPer100g         float64 `json:"fatGPer100g"`
}

// Ingredient is a canonical ingredient entry distinguished by state (e.g. raw vs fried).
type Ingredient struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	SearchName       string            `json:"searchName,omitempty"`
	Aliases          []string          `json:"aliases"`
	State            string            `json:"state"`
	StateLabel       string            `json:"stateLabel"`
	Category         string            `json:"category"`
	AvoidTags        []string          `json:"avoidTags"`
	DefaultUnit      string            `json:"defaultUnit"`
	SupportedUnits   []string          `json:"supportedUnits"`
	UnitConversions  []UnitConversion  `json:"unitConversions"`
	NutritionProfile *NutritionProfile `json:"nutritionProfile,omitempty"`
	// Staple and MatchKey are derived on read by enrichIngredient, never persisted.
	Staple   bool   `json:"-"`
	MatchKey string `json:"-"`
}

// ConversionMap returns unit -> gramsPerUnit for this ingredient.
func (i Ingredient) ConversionMap() map[string]float64 {
	if len(i.UnitConversions) == 0 {
		return nil
	}
	m := make(map[string]float64, len(i.UnitConversions))
	for _, c := range i.UnitConversions {
		m[c.Unit] = c.GramsPerUnit
	}
	return m
}

// RecipeIngredient is a single ingredient line in a recipe.
type RecipeIngredient struct {
	ID           string         `json:"id"`
	IngredientID string         `json:"ingredientId"`
	DisplayName  string         `json:"displayName"`
	Quantity     *float64       `json:"quantity,omitempty"`
	Unit         string         `json:"unit,omitempty"`
	Note         string         `json:"note,omitempty"`
	Role         IngredientRole `json:"role"`
}

// CookingStep is an ordered cooking instruction in a recipe.
type CookingStep struct {
	ID          string  `json:"id"`
	Order       int     `json:"order"`
	Instruction string  `json:"instruction"`
	ImageURL    *string `json:"imageUrl,omitempty"`
}

// Recipe is a full editorial Vietnamese recipe.
type Recipe struct {
	ID               string             `json:"id"`
	Title            string             `json:"title"`
	Summary          string             `json:"summary"`
	Category         string             `json:"category"`
	SourceCategory   string             `json:"sourceCategory,omitempty"`
	Difficulty       string             `json:"difficulty"`
	SpiceLevel       string             `json:"spiceLevel"`
	TotalMinutes     *int               `json:"totalMinutes,omitempty"`
	DefaultServings  int                `json:"defaultServings"`
	EditorialOrder   int                `json:"editorialOrder"`
	ImageURL         *string            `json:"imageUrl,omitempty"`
	ImageAlt         *string            `json:"imageAlt,omitempty"`
	ImageSourceURL   *string            `json:"imageSourceUrl,omitempty"`
	ImageLicense     *string            `json:"imageLicense,omitempty"`
	ImageAttribution *string            `json:"imageAttribution,omitempty"`
	Source           string             `json:"source"`
	Tags             []string           `json:"tags"`
	Ingredients      []RecipeIngredient `json:"ingredients"`
	Steps            []CookingStep      `json:"steps"`
	Tips             []string           `json:"tips"`
	UpdatedAt        time.Time          `json:"updatedAt,omitempty"`
}

// RecipeSummary is the lightweight projection returned by list/search endpoints and chat cards.
type RecipeSummary struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Summary         string   `json:"summary"`
	Category        string   `json:"category"`
	SourceCategory  string   `json:"sourceCategory,omitempty"`
	Difficulty      string   `json:"difficulty"`
	SpiceLevel      string   `json:"spiceLevel"`
	TotalMinutes    *int     `json:"totalMinutes,omitempty"`
	DefaultServings int      `json:"defaultServings"`
	ImageURL        *string  `json:"imageUrl,omitempty"`
	Tags            []string `json:"tags"`
	Source          string   `json:"source"`
	RankKey         string   `json:"rankKey,omitempty"`
}

// ToSummary converts a full Recipe into a RecipeSummary.
func (r Recipe) ToSummary() RecipeSummary {
	tags := make([]string, len(r.Tags))
	copy(tags, r.Tags)
	return RecipeSummary{
		ID:              r.ID,
		Title:           r.Title,
		Summary:         r.Summary,
		Category:        r.Category,
		SourceCategory:  r.SourceCategory,
		Difficulty:      r.Difficulty,
		SpiceLevel:      r.SpiceLevel,
		TotalMinutes:    r.TotalMinutes,
		DefaultServings: r.DefaultServings,
		ImageURL:        r.ImageURL,
		Tags:            tags,
		Source:          r.Source,
	}
}

// Collection groups curated recipes in editorial order.
type Collection struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Description    string   `json:"description,omitempty"`
	CoverURL       *string  `json:"coverUrl,omitempty"`
	RecipeIDs      []string `json:"recipeIds"`
	EditorialOrder int      `json:"editorialOrder"`
}

// RecipeFilter configures list/search queries on the catalog store.
type RecipeFilter struct {
	Query      string
	Scope      string // "auto" (default), "title", or "ingredient"
	Category   string
	MaxMinutes int
	IDs        []string
	Sort       string // "editorial" (default) or "quickest"
	Cursor     string
	PageSize   int
}

// RecipePage is a paginated result set for recipes.
type RecipePage struct {
	Items        []RecipeSummary `json:"items"`
	NextCursor   string          `json:"nextCursor,omitempty"`
	Total        int             `json:"total"`
	MatchedScope string          `json:"matchedScope,omitempty"`
	MatchStage   string          `json:"matchStage,omitempty"`
}
