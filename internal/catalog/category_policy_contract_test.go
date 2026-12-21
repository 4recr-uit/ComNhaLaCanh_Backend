package catalog

import (
	"encoding/json"
	"os"
	"testing"
)

func TestCategoryPolicyFixtureIsVersioned(t *testing.T) {
	var policy struct {
		Version int            `json:"version"`
		Cases   []categoryCase `json:"cases"`
	}
	if err := json.Unmarshal(CategoryPolicyJSON, &policy); err != nil {
		t.Fatal(err)
	}
	if policy.Version != 1 || len(policy.Cases) < 40 {
		t.Fatal("category policy or regression cases missing")
	}
	if os.Getenv("CHECK_PIPELINE_CATEGORY_POLICY") == "1" {
		other, err := os.ReadFile("../../../vietnamese_recipe_dataset/src/recipe_dataset/processing/recipe_category_policy.json")
		if err != nil {
			t.Fatal(err)
		}
		if string(other) != string(CategoryPolicyJSON) {
			t.Fatal("pipeline category policy differs")
		}
	}
}
