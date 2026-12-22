package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

func buildRound6SubsetDataset(titles []string) Dataset {
	ings := []Ingredient{
		{ID: "thit-bo", Name: "Thịt bò", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "kho-qua", Name: "Khổ qua", State: "raw", StateLabel: "Tươi", Category: "vegetable", DefaultUnit: "qua"},
		{ID: "thit-bam", Name: "Thịt băm", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "ca-tim", Name: "Cà tím", State: "raw", StateLabel: "Tươi", Category: "vegetable", DefaultUnit: "qua"},
		{ID: "ca-ro", Name: "Cá rô", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "ca-loc", Name: "Cá lóc", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "thit-ga", Name: "Thịt gà", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "muc", Name: "Mực", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "gung", Name: "Gừng", State: "raw", StateLabel: "Tươi", Category: "seasoning", DefaultUnit: "g"},
		{ID: "tieu", Name: "Tiêu", State: "ground", StateLabel: "Xay", Category: "seasoning", DefaultUnit: "g"},
		{ID: "la-chanh", Name: "Lá chanh", State: "raw", StateLabel: "Tươi", Category: "seasoning", DefaultUnit: "g"},
	}

	ingFor := func(title string) []RecipeIngredient {
		switch title {
		case "Thịt bò khô":
			return []RecipeIngredient{{IngredientID: "thit-bo", DisplayName: "Thịt bò", Role: RoleMain}}
		case "Canh khổ qua nhồi thịt":
			return []RecipeIngredient{
				{IngredientID: "kho-qua", DisplayName: "Khổ qua", Role: RoleMain},
				{IngredientID: "thit-bam", DisplayName: "Thịt băm", Role: RoleMain},
			}
		case "Cà kho tiêu":
			return []RecipeIngredient{
				{IngredientID: "ca-tim", DisplayName: "Cà tím", Role: RoleMain},
				{IngredientID: "tieu", DisplayName: "Tiêu", Role: RoleRequiredSeasoning},
			}
		case "Cá rô kho gừng":
			return []RecipeIngredient{
				{IngredientID: "ca-ro", DisplayName: "Cá rô", Role: RoleMain},
				{IngredientID: "gung", DisplayName: "Gừng", Role: RoleRequiredSeasoning},
			}
		case "Cá lóc kho tộ":
			return []RecipeIngredient{
				{IngredientID: "ca-loc", DisplayName: "Cá lóc", Role: RoleMain},
			}
		case "Khô gà lá chanh":
			return []RecipeIngredient{
				{IngredientID: "thit-ga", DisplayName: "Thịt gà", Role: RoleMain},
				{IngredientID: "la-chanh", DisplayName: "Lá chanh", Role: RoleRequiredSeasoning},
			}
		case "Khô mực nướng":
			return []RecipeIngredient{
				{IngredientID: "muc", DisplayName: "Mực", Role: RoleMain},
			}
		case "Bò kho":
			return []RecipeIngredient{{IngredientID: "thit-bo", DisplayName: "Thịt bò", Role: RoleMain}}
		case "Cà kho":
			return []RecipeIngredient{{IngredientID: "ca-tim", DisplayName: "Cà tím", Role: RoleMain}}
		default:
			return []RecipeIngredient{{IngredientID: "thit-bo", DisplayName: "Thịt bò", Role: RoleMain}}
		}
	}

	recipes := make([]Recipe, 0, len(titles))
	for i, title := range titles {
		id := "r-" + string(rune('a'+i))
		recipes = append(recipes, Recipe{
			ID:              id,
			Title:           title,
			Summary:         "",
			Category:        "main",
			Difficulty:      "easy",
			SpiceLevel:      "none",
			TotalMinutes:    intPtr(30),
			DefaultServings: 4,
			EditorialOrder:  i + 1,
			Source:          "round6-test",
			Ingredients:     ingFor(title),
			Steps:           []CookingStep{{ID: id + "-s1", Order: 1, Instruction: "Nấu chín."}},
		})
	}
	return Dataset{Ingredients: ings, Recipes: recipes}
}

func recipeTitles(page RecipePage) []string {
	out := make([]string, len(page.Items))
	for i, it := range page.Items {
		out[i] = it.Title
	}
	return out
}

func assertRound6BehaviorOnStore(t *testing.T, makeStore func(Dataset) Store) {
	t.Helper()
	ctx := context.Background()

	// Group 1: kho / khô / khổ contextual matching
	dryAndBitter := []string{"Thịt bò khô", "Canh khổ qua nhồi thịt"}
	s1 := makeStore(buildRound6SubsetDataset(dryAndBitter))
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"bo kho", []string{}},
		{"bò kho", []string{}},
		{"thit kho", []string{}},
		{"thịt kho", []string{}},
		{"thit bo kho", []string{"Thịt bò khô"}},
		{"kho qua", []string{"Canh khổ qua nhồi thịt"}},
		{"canh kho qua", []string{"Canh khổ qua nhồi thịt"}},
	} {
		for _, scope := range []string{SearchScopeTitle, SearchScopeAuto} {
			page, err := s1.ListRecipes(ctx, RecipeFilter{Query: tc.query, Scope: scope})
			if err != nil {
				t.Fatalf("q=%q scope=%s err=%v", tc.query, scope, err)
			}
			got := recipeTitles(page)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("dryAndBitter q=%q scope=%s stage=%s got=%v want=%v", tc.query, scope, page.MatchStage, got, tc.want)
			}
		}
	}

	dried := []string{"Khô gà lá chanh", "Khô mực nướng"}
	s2 := makeStore(buildRound6SubsetDataset(dried))
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"khô gà lá chanh", []string{"Khô gà lá chanh"}},
		{"kho ga la chanh", []string{"Khô gà lá chanh"}},
		{"khô mực nướng", []string{"Khô mực nướng"}},
		{"kho muc nuong", []string{"Khô mực nướng"}},
		{"kho ga", []string{"Khô gà lá chanh"}},
		{"kho muc", []string{"Khô mực nướng"}},
	} {
		for _, scope := range []string{SearchScopeTitle, SearchScopeAuto} {
			page, err := s2.ListRecipes(ctx, RecipeFilter{Query: tc.query, Scope: scope})
			if err != nil {
				t.Fatalf("q=%q scope=%s err=%v", tc.query, scope, err)
			}
			got := recipeTitles(page)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("dried q=%q scope=%s stage=%s got=%v want=%v", tc.query, scope, page.MatchStage, got, tc.want)
			}
		}
	}

	// Group 2: ca kho ranking (fish dishes must precede eggplant dish; exact title stays first)
	caKho := []string{"Cà kho tiêu", "Cá rô kho gừng", "Cá lóc kho tộ"}
	s3 := makeStore(buildRound6SubsetDataset(caKho))
	for _, scope := range []string{SearchScopeTitle, SearchScopeAuto} {
		page, err := s3.ListRecipes(ctx, RecipeFilter{Query: "ca kho", Scope: scope})
		if err != nil {
			t.Fatalf("ca kho scope=%s err=%v", scope, err)
		}
		got := recipeTitles(page)
		want := []string{"Cá rô kho gừng", "Cá lóc kho tộ", "Cà kho tiêu"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ca kho scope=%s got=%v want=%v", scope, got, want)
		}

		caHuyen, err := s3.ListRecipes(ctx, RecipeFilter{Query: "cà kho", Scope: scope})
		if err != nil {
			t.Fatalf("cà kho err=%v", err)
		}
		if got := recipeTitles(caHuyen); !reflect.DeepEqual(got, []string{"Cà kho tiêu"}) {
			t.Errorf("cà kho scope=%s got=%v want=[Cà kho tiêu]", scope, got)
		}

		caSac, err := s3.ListRecipes(ctx, RecipeFilter{Query: "cá kho", Scope: scope})
		if err != nil {
			t.Fatalf("cá kho err=%v", err)
		}
		if got := recipeTitles(caSac); !reflect.DeepEqual(got, []string{"Cá rô kho gừng", "Cá lóc kho tộ"}) {
			t.Errorf("cá kho scope=%s got=%v want=[Cá rô kho gừng Cá lóc kho tộ]", scope, got)
		}
	}

	// Reversed input order must still rank fish dishes ahead of Cà kho tiêu
	caKhoRev := []string{"Cá lóc kho tộ", "Cá rô kho gừng", "Cà kho tiêu"}
	s3Rev := makeStore(buildRound6SubsetDataset(caKhoRev))
	pageRev, err := s3Rev.ListRecipes(ctx, RecipeFilter{Query: "ca kho", Scope: SearchScopeAuto})
	if err != nil {
		t.Fatalf("ca kho reversed err=%v", err)
	}
	if len(pageRev.Items) != 3 || pageRev.Items[2].Title != "Cà kho tiêu" {
		t.Errorf("ca kho reversed got=%v, want Cà kho tiêu last", recipeTitles(pageRev))
	}

	// Exact title match "Cà kho" keeps priority over non-exact fish dishes
	caKhoExact := []string{"Cá rô kho gừng", "Cà kho", "Cá lóc kho tộ"}
	s4 := makeStore(buildRound6SubsetDataset(caKhoExact))
	pageExact, err := s4.ListRecipes(ctx, RecipeFilter{Query: "ca kho", Scope: SearchScopeAuto})
	if err != nil {
		t.Fatalf("ca kho exact err=%v", err)
	}
	if got := recipeTitles(pageExact); len(got) != 3 || got[0] != "Cà kho" {
		t.Errorf("ca kho exact title priority got=%v, want Cà kho first", got)
	}
}

func TestRound6SearchAndRankingMemory(t *testing.T) {
	assertRound6BehaviorOnStore(t, func(ds Dataset) Store {
		s, err := NewMemoryStore(ds)
		if err != nil {
			t.Fatalf("NewMemoryStore: %v", err)
		}
		return s
	})
}

func TestRound6SearchAndRankingPostgres(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	list, err := migrations.Embedded()
	if err != nil {
		t.Fatalf("migrations.Embedded: %v", err)
	}
	if err := migrations.Apply(ctx, pool, list); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}
	assertRound6BehaviorOnStore(t, func(ds Dataset) Store {
		if _, err := pool.Exec(ctx, `TRUNCATE recipes, ingredients CASCADE`); err != nil {
			t.Fatalf("truncate: %v", err)
		}
		s := NewPostgresStore(pool)
		if err := s.UpsertDataset(ctx, ds); err != nil {
			t.Fatalf("UpsertDataset: %v", err)
		}
		return s
	})
}

// Keep unused imports referenced if HTTP test helpers are added later.
var _ = json.Marshal
var _ = httptest.NewServer
var _ = http.StatusOK
