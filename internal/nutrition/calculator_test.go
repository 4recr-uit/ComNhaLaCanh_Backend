package nutrition

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"comnhalacanh-backend/internal/catalog"
)

func loadNutritionTestData(t *testing.T) (catalog.Dataset, map[string]catalog.Ingredient) {
	t.Helper()
	seedPath := filepath.Join("..", "..", "data", "seed.json")
	ds, err := catalog.LoadDatasetFromFile(seedPath)
	if err != nil {
		t.Fatalf("LoadDatasetFromFile: %v", err)
	}
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	ids := make([]string, 0, len(ds.Ingredients))
	for _, ing := range ds.Ingredients {
		ids = append(ids, ing.ID)
	}
	ingMap, err := store.GetIngredientsByIDs(context.Background(), ids)
	if err != nil {
		t.Fatalf("GetIngredientsByIDs: %v", err)
	}
	return ds, ingMap
}

func findRecipe(t *testing.T, ds catalog.Dataset, id string) catalog.Recipe {
	t.Helper()
	for _, r := range ds.Recipes {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("recipe %q not found", id)
	return catalog.Recipe{}
}

// Verify thit-kho-trung against independent manual calculation and verify scaling invariance.
func TestCalculateThitKhoTrungAndScalingInvariance(t *testing.T) {
	ds, ingMap := loadNutritionTestData(t)
	rec := findRecipe(t, ds, "thit-kho-trung")

	// Independent manual calculation for 4 servings:
	// 500 g pork belly: 5*518 = 2590 kcal, P=5*9.3=46.5, C=0, F=5*53=265
	// 4 eggs (200 g): 2*143 = 286 kcal, P=2*12.6=25.2, C=2*0.7=1.4, F=2*9.5=19.0
	// 400 ml coconut water (400 g): 4*19 = 76 kcal, P=4*0.7=2.8, C=4*3.7=14.8, F=4*0.2=0.8
	// 2 shallots (30 g): 0.3*72 = 21.6 kcal, P=0.3*2.5=0.75, C=0.3*16.8=5.04, F=0.3*0.1=0.03
	// 2 tbsp fish sauce (36 g): 0.36*35 = 12.6 kcal, P=0.36*5.1=1.836, C=0.36*3.6=1.296, F=0
	// 1 tbsp sugar (12.5 g): 0.125*387 = 48.375 kcal, P=0, C=0.125*100=12.5, F=0
	// Total kcal = 3034.575 -> 3034.6; perServing (4) = 758.64375 -> 758.6
	est4 := Calculate(rec, ingMap, 4)
	if est4.Status != StatusPartial {
		t.Fatalf("expected partial status due to to_taste pepper, got %s", est4.Status)
	}
	if len(est4.UncalculatedItems) != 1 {
		t.Fatalf("expected 1 uncalculated item (Tiêu), got %v", est4.UncalculatedItems)
	}
	if math.Abs(est4.Total.Kcal-3034.6) > 0.1 {
		t.Fatalf("expected total kcal ~3034.6, got %v", est4.Total.Kcal)
	}
	if math.Abs(est4.PerServing.Kcal-758.6) > 0.1 {
		t.Fatalf("expected perServing kcal ~758.6, got %v", est4.PerServing.Kcal)
	}

	// Scaling invariance: doubling servings (4 -> 8) doubles total while preserving perServing.
	est8 := Calculate(rec, ingMap, 8)
	if est8.PerServing.Kcal != est4.PerServing.Kcal ||
		est8.PerServing.ProteinG != est4.PerServing.ProteinG ||
		est8.PerServing.CarbsG != est4.PerServing.CarbsG ||
		est8.PerServing.FatG != est4.PerServing.FatG {
		t.Fatalf("perServing changed on doubling servings: 4=%+v vs 8=%+v", est4.PerServing, est8.PerServing)
	}
	if math.Abs(est8.Total.Kcal-est4.Total.Kcal*2) > 0.2 {
		t.Fatalf("total kcal did not double: 4=%v 8=%v", est4.Total.Kcal, est8.Total.Kcal)
	}
}

// Verify missing main ingredient nutrition data yields insufficient_data and nil metrics (never 0).
func TestMissingMainIngredientReturnsInsufficientData(t *testing.T) {
	ds, ingMap := loadNutritionTestData(t)
	rec := findRecipe(t, ds, "dau-hu")

	// Remove nutrition profile for main ingredient dau-hu-chien.
	modified := ingMap["dau-hu-chien"]
	modified.NutritionProfile = nil
	ingMap["dau-hu-chien"] = modified

	est := Calculate(rec, ingMap, 3)
	if est.Status != StatusInsufficientData {
		t.Fatalf("expected StatusInsufficientData, got %s", est.Status)
	}
	if est.PerServing != nil || est.Total != nil {
		t.Fatalf("expected nil metrics when main ingredient lacks nutrition data, got total=%+v per=%+v", est.Total, est.PerServing)
	}
	if est.Message != "Chưa đủ dữ liệu" {
		t.Fatalf("unexpected message: %q", est.Message)
	}
}
