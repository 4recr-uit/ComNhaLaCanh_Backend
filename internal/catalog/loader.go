package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"comnhalacanh-backend/internal/textnorm"
	"comnhalacanh-backend/internal/units"
)

var (
	ErrInvalidDataset = errors.New("invalid dataset")
	ErrInvalidCursor  = errors.New("invalid cursor")
	ErrInvalidScope   = errors.New("invalid search scope")
	ErrNotFound       = errors.New("not found")
)

// LoadDatasetFromFile reads and validates a JSON seed dataset from disk.
func LoadDatasetFromFile(path string) (Dataset, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Dataset{}, fmt.Errorf("read dataset %s: %w", path, err)
	}
	var ds Dataset
	if err := json.Unmarshal(raw, &ds); err != nil {
		return Dataset{}, fmt.Errorf("parse dataset %s: %w", path, err)
	}
	if err := ValidateAndNormalizeDataset(&ds); err != nil {
		return Dataset{}, err
	}
	return ds, nil
}

// ValidateAndNormalizeDataset validates all catalog invariants and populates normalized search fields.
func ValidateAndNormalizeDataset(ds *Dataset) error {
	if len(ds.Ingredients) == 0 {
		return fmt.Errorf("%w: ingredients list cannot be empty", ErrInvalidDataset)
	}
	if len(ds.Recipes) == 0 {
		return fmt.Errorf("%w: recipes list cannot be empty", ErrInvalidDataset)
	}

	ingIndex := make(map[string]Ingredient, len(ds.Ingredients))
	for i := range ds.Ingredients {
		ing := &ds.Ingredients[i]
		if strings.TrimSpace(ing.ID) == "" {
			return fmt.Errorf("%w: ingredient at index %d has empty id", ErrInvalidDataset, i)
		}
		if _, dup := ingIndex[ing.ID]; dup {
			return fmt.Errorf("%w: duplicate ingredient id %q", ErrInvalidDataset, ing.ID)
		}
		if strings.TrimSpace(ing.Name) == "" {
			return fmt.Errorf("%w: ingredient %q has empty name", ErrInvalidDataset, ing.ID)
		}
		if strings.TrimSpace(ing.State) == "" {
			return fmt.Errorf("%w: ingredient %q has empty state", ErrInvalidDataset, ing.ID)
		}
		if _, ok := units.NormalizeUnit(ing.DefaultUnit); !ok {
			return fmt.Errorf("%w: ingredient %q has unknown defaultUnit %q", ErrInvalidDataset, ing.ID, ing.DefaultUnit)
		}
		for _, c := range ing.UnitConversions {
			if _, ok := units.NormalizeUnit(c.Unit); !ok {
				return fmt.Errorf("%w: ingredient %q conversion has unknown unit %q", ErrInvalidDataset, ing.ID, c.Unit)
			}
			if c.GramsPerUnit <= 0 {
				return fmt.Errorf("%w: ingredient %q conversion %q must be > 0", ErrInvalidDataset, ing.ID, c.Unit)
			}
		}
		if ing.NutritionProfile != nil {
			np := ing.NutritionProfile
			if np.EdiblePortionFactor <= 0 || np.EdiblePortionFactor > 1 {
				return fmt.Errorf("%w: ingredient %q ediblePortionFactor must be in (0, 1]", ErrInvalidDataset, ing.ID)
			}
			if np.KcalPer100g < 0 || np.ProteinGPer100g < 0 || np.CarbsGPer100g < 0 || np.FatGPer100g < 0 {
				return fmt.Errorf("%w: ingredient %q has negative nutrition values", ErrInvalidDataset, ing.ID)
			}
		}
		ing.SearchName = buildIngredientSearchName(*ing)
		ingIndex[ing.ID] = *ing
	}

	recipeIndex := make(map[string]struct{}, len(ds.Recipes))
	for i := range ds.Recipes {
		rec := &ds.Recipes[i]
		if strings.TrimSpace(rec.ID) == "" {
			return fmt.Errorf("%w: recipe at index %d has empty id", ErrInvalidDataset, i)
		}
		if _, dup := recipeIndex[rec.ID]; dup {
			return fmt.Errorf("%w: duplicate recipe id %q", ErrInvalidDataset, rec.ID)
		}
		if strings.TrimSpace(rec.Title) == "" {
			return fmt.Errorf("%w: recipe %q has empty title", ErrInvalidDataset, rec.ID)
		}
		if rec.DefaultServings <= 0 {
			return fmt.Errorf("%w: recipe %q defaultServings must be > 0", ErrInvalidDataset, rec.ID)
		}
		if rec.TotalMinutes != nil && *rec.TotalMinutes <= 0 {
			return fmt.Errorf("%w: recipe %q totalMinutes must be > 0", ErrInvalidDataset, rec.ID)
		}
		if rec.SpiceLevel == "" {
			rec.SpiceLevel = "none"
		}
		if len(rec.Ingredients) == 0 {
			return fmt.Errorf("%w: recipe %q must have ingredients", ErrInvalidDataset, rec.ID)
		}
		for idx, line := range rec.Ingredients {
			if _, ok := ingIndex[line.IngredientID]; !ok {
				return fmt.Errorf("%w: recipe %q references unknown ingredientId %q", ErrInvalidDataset, rec.ID, line.IngredientID)
			}
			if strings.TrimSpace(line.DisplayName) == "" {
				return fmt.Errorf("%w: recipe %q ingredient %d has empty displayName", ErrInvalidDataset, rec.ID, idx)
			}
			if line.Quantity != nil && *line.Quantity <= 0 {
				return fmt.Errorf("%w: recipe %q ingredient %q quantity must be > 0", ErrInvalidDataset, rec.ID, line.IngredientID)
			}
			switch line.Role {
			case RoleMain, RoleRequiredSeasoning, RoleToTaste, RoleOptional:
			default:
				return fmt.Errorf("%w: recipe %q ingredient %q has invalid role %q", ErrInvalidDataset, rec.ID, line.IngredientID, line.Role)
			}
		}
		if len(rec.Steps) == 0 {
			return fmt.Errorf("%w: recipe %q must have cooking steps", ErrInvalidDataset, rec.ID)
		}
		stepOrders := make(map[int]struct{}, len(rec.Steps))
		for idx, step := range rec.Steps {
			if step.Order <= 0 {
				return fmt.Errorf("%w: recipe %q step %d order must be >= 1", ErrInvalidDataset, rec.ID, idx)
			}
			if _, dup := stepOrders[step.Order]; dup {
				return fmt.Errorf("%w: recipe %q has duplicate step order %d", ErrInvalidDataset, rec.ID, step.Order)
			}
			if strings.TrimSpace(step.Instruction) == "" {
				return fmt.Errorf("%w: recipe %q step %d has empty instruction", ErrInvalidDataset, rec.ID, step.Order)
			}
			stepOrders[step.Order] = struct{}{}
		}
		NormalizeRecipeCategory(rec)
		recipeIndex[rec.ID] = struct{}{}
	}

	colIndex := make(map[string]struct{}, len(ds.Collections))
	for i, col := range ds.Collections {
		if strings.TrimSpace(col.ID) == "" {
			return fmt.Errorf("%w: collection at index %d has empty id", ErrInvalidDataset, i)
		}
		if _, dup := colIndex[col.ID]; dup {
			return fmt.Errorf("%w: duplicate collection id %q", ErrInvalidDataset, col.ID)
		}
		seenRecipe := make(map[string]struct{}, len(col.RecipeIDs))
		for _, rid := range col.RecipeIDs {
			if _, ok := recipeIndex[rid]; !ok {
				return fmt.Errorf("%w: collection %q references unknown recipeId %q", ErrInvalidDataset, col.ID, rid)
			}
			if _, dup := seenRecipe[rid]; dup {
				return fmt.Errorf("%w: collection %q has duplicate recipeId %q", ErrInvalidDataset, col.ID, rid)
			}
			seenRecipe[rid] = struct{}{}
		}
		colIndex[col.ID] = struct{}{}
	}

	return nil
}

func buildIngredientSearchName(ing Ingredient) string {
	parts := make([]string, 0, 2+len(ing.Aliases))
	parts = append(parts, textnorm.Normalize(ing.Name))
	if ing.StateLabel != "" {
		parts = append(parts, textnorm.Normalize(ing.StateLabel))
	}
	for _, a := range ing.Aliases {
		if n := textnorm.Normalize(a); n != "" {
			parts = append(parts, n)
		}
	}
	return strings.Join(parts, " | ")
}
