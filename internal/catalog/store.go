package catalog

import "context"

// Store defines read and idempotent import operations for the recipe and ingredient catalog.
type Store interface {
	SearchIngredients(ctx context.Context, query string, limit int) ([]Ingredient, error)
	GetIngredientsByIDs(ctx context.Context, ids []string) (map[string]Ingredient, error)
	ListRecipes(ctx context.Context, filter RecipeFilter) (RecipePage, error)
	GetRecipe(ctx context.Context, id string) (Recipe, error)
	ListAllRecipes(ctx context.Context) ([]Recipe, error)
	UpsertDataset(ctx context.Context, ds Dataset) error
}
