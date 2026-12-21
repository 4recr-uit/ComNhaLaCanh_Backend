package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"testing"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/nutrition"
)

type offlineScalingCase struct {
	Servings    int                   `json:"servings"`
	Ingredients []scaledIngredientDTO `json:"ingredients"`
	Nutrition   nutrition.Estimate    `json:"nutrition"`
}
type offlineScalingRecipe struct {
	Base  recipeDetailDTO      `json:"base"`
	Cases []offlineScalingCase `json:"cases"`
}

// This fixture is consumed by Android as well as Go: online handler output is the
// interoperability reference for scaling offline, including fractional quantities.
func TestOfflineScalingSharedFixture(t *testing.T) {
	ds, err := catalog.LoadDatasetFromFile("../../data/seed.json")
	if err != nil {
		t.Fatal(err)
	}
	fractional := ds.Recipes[0]
	fractional.ID = "offline-fractional"
	fractional.DefaultServings = 3
	fractional.Ingredients = append([]catalog.RecipeIngredient(nil), fractional.Ingredients...)
	quantity := 0.10001
	fractional.Ingredients[0].Quantity = &quantity
	ds.Recipes = append(ds.Recipes, fractional)
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(ServerConfig{Store: store, RatePerMin: 1000, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	read := func(id string, servings int) recipeDetailDTO {
		path := "/v1/recipes/" + id
		if servings > 0 {
			path += "?servings=" + strconv.Itoa(servings)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var detail recipeDetailDTO
		if err := json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
			t.Fatal(err)
		}
		return detail
	}
	fixture := struct {
		Recipes []offlineScalingRecipe `json:"recipes"`
	}{Recipes: []offlineScalingRecipe{}}
	for _, recipe := range ds.Recipes {
		base := read(recipe.ID, 0)
		if base.OfflineScaling.BaseServings != recipe.DefaultServings || base.OfflineScaling.Version != 1 {
			t.Fatal("invalid basis")
		}
		for _, line := range recipe.Ingredients {
			q, ok := base.OfflineScaling.IngredientQuantities[line.ID]
			if line.Quantity == nil {
				if ok {
					t.Fatal("unknown quantity became known")
				}
			} else if !ok || q != *line.Quantity {
				t.Fatal("basis was rounded")
			}
		}
		if base.Nutrition.Status == nutrition.StatusInsufficientData && base.OfflineScaling.NutritionPerServing != nil {
			t.Fatal("invented nutrition basis")
		}
		entry := offlineScalingRecipe{Base: base}
		for _, servings := range []int{1, 2, 3, 4, 7, 12, 50} {
			detail := read(recipe.ID, servings)
			if !reflect.DeepEqual(detail.OfflineScaling, base.OfflineScaling) {
				t.Fatal("offline basis changed with requested servings")
			}
			entry.Cases = append(entry.Cases, offlineScalingCase{servings, detail.Ingredients, detail.Nutrition})
		}
		fixture.Recipes = append(fixture.Recipes, entry)
	}
	want, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	const path = "../../contracts/offline-recipes-v1.json"
	if os.Getenv("UPDATE_OFFLINE_FIXTURE") == "1" {
		if err = os.WriteFile(path, append(want, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimSpace(got), bytes.TrimSpace(want)) {
		t.Fatal("offline fixture drift; regenerate deliberately and update Android's copy")
	}
}
