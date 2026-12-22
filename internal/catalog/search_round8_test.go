package catalog

import (
	"context"
	"fmt"
	"reflect"
	"testing"
)

func round8Recipe(id, title string, order int, ingName string) Recipe {
	return Recipe{
		ID:              id,
		Title:           title,
		Summary:         "Dữ liệu giả lập cho kiểm thử vòng 8.",
		Category:        "main",
		Difficulty:      "easy",
		SpiceLevel:      "none",
		TotalMinutes:    intPtr(30),
		DefaultServings: 4,
		EditorialOrder:  order,
		Source:          "test-fixture-round8",
		Ingredients: []RecipeIngredient{
			{IngredientID: id + "-ing", DisplayName: ingName, Role: RoleMain},
		},
		Steps: []CookingStep{
			{ID: id + "-s1", Order: 1, Instruction: "Thực hiện theo hướng dẫn."},
		},
	}
}

func round8Dataset(recipes []Recipe) Dataset {
	ings := make([]Ingredient, 0, len(recipes))
	for _, r := range recipes {
		ings = append(ings, Ingredient{
			ID:          r.ID + "-ing",
			Name:        r.Ingredients[0].DisplayName,
			Category:    "other",
			State:       "fresh",
			DefaultUnit: "g",
		})
	}
	return Dataset{
		Ingredients: ings,
		Recipes:     recipes,
	}
}

func TestRound8NegationQueries(t *testing.T) {
	base := []Recipe{
		round8Recipe("rec-7ff48ac7d77b", "Kho quẹt không thịt", 1, "Nước mắm"),
		round8Recipe("rec-79fbdea2976a", "Thịt kho trứng không cần nước dừa", 2, "Thịt heo"),
		round8Recipe("rec-59995af36366", "Mực nhồi thịt bằng nồi chiên không dầu", 3, "Mực"),
		round8Recipe("rec-thit-kho-ncd", "Thịt kho bằng nồi chiên không dầu", 4, "Thịt heo"),
		round8Recipe("rec-double-neg", "Bánh flan không đường không dầu", 5, "Trứng gà"),
	}
	withoutMeatless := []Recipe{
		round8Recipe("rec-79fbdea2976a", "Thịt kho trứng không cần nước dừa", 2, "Thịt heo"),
		round8Recipe("rec-59995af36366", "Mực nhồi thịt bằng nồi chiên không dầu", 3, "Mực"),
		round8Recipe("rec-thit-kho-ncd", "Thịt kho bằng nồi chiên không dầu", 4, "Thịt heo"),
		round8Recipe("rec-double-neg", "Bánh flan không đường không dầu", 5, "Trứng gà"),
	}

	ctx := context.Background()
	store, err := NewMemoryStore(round8Dataset(base))
	if err != nil {
		t.Fatal(err)
	}
	storeNoMeatless, err := NewMemoryStore(round8Dataset(withoutMeatless))
	if err != nil {
		t.Fatal(err)
	}

	for _, scope := range []string{SearchScopeTitle, SearchScopeAuto} {
		for _, q := range []string{"không thịt", "khong thit"} {
			p, err := store.ListRecipes(ctx, RecipeFilter{Query: q, Scope: scope, PageSize: 20})
			if err != nil {
				t.Fatal(err)
			}
			got := idsOf(p)
			want := []string{"rec-7ff48ac7d77b"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("base q=%q scope=%q: got %v, want %v", q, scope, got, want)
			}

			pEmpty, err := storeNoMeatless.ListRecipes(ctx, RecipeFilter{Query: q, Scope: scope, PageSize: 20})
			if err != nil {
				t.Fatal(err)
			}
			if len(pEmpty.Items) != 0 || pEmpty.Total != 0 {
				t.Errorf("without meatless q=%q scope=%q: got %v, want []", q, scope, idsOf(pEmpty))
			}
		}

		for _, q := range []string{"thịt kho", "thit kho"} {
			p, err := store.ListRecipes(ctx, RecipeFilter{Query: q, Scope: scope, PageSize: 20})
			if err != nil {
				t.Fatal(err)
			}
			got := idsOf(p)
			want := []string{"rec-79fbdea2976a", "rec-thit-kho-ncd"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("reverse q=%q scope=%q: got %v, want %v", q, scope, got, want)
			}
		}

		for _, q := range []string{"không đường không dầu", "khong duong khong dau"} {
			p, err := store.ListRecipes(ctx, RecipeFilter{Query: q, Scope: scope, PageSize: 20})
			if err != nil {
				t.Fatal(err)
			}
			got := idsOf(p)
			want := []string{"rec-double-neg"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("double neg q=%q scope=%q: got %v, want %v", q, scope, got, want)
			}
		}

		for _, q := range []string{"không dầu", "nồi chiên không dầu"} {
			p, err := store.ListRecipes(ctx, RecipeFilter{Query: q, Scope: scope, PageSize: 20})
			if err != nil {
				t.Fatal(err)
			}
			got := idsOf(p)
			if q == "không dầu" {
				want := []string{"rec-double-neg", "rec-thit-kho-ncd", "rec-59995af36366"}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("q=%q scope=%q: got %v, want %v", q, scope, got, want)
				}
			} else {
				want := []string{"rec-thit-kho-ncd", "rec-59995af36366"}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("q=%q scope=%q: got %v, want %v", q, scope, got, want)
				}
			}
		}

		// Exact title lookup for each recipe must return itself first.
		for _, r := range base {
			p, err := store.ListRecipes(ctx, RecipeFilter{Query: r.Title, Scope: scope, PageSize: 20})
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Items) == 0 || p.Items[0].ID != r.ID {
				t.Errorf("exact title %q scope=%q: got %v, want %s first", r.Title, scope, idsOf(p), r.ID)
			}
		}
	}
}

func TestRound8KhoVsDriedDisambiguation(t *testing.T) {
	runCases := func(t *testing.T, withSuffix bool) {
		t.Helper()
		driedChickenTitle := "Khô gà lá chanh"
		driedBeefTitle := "Thịt bò khô"
		if withSuffix {
			driedChickenTitle += " (Công thức được chia sẻ từ người dùng)"
			driedBeefTitle += " (Công thức được chia sẻ từ người dùng)"
		}
		recipes := []Recipe{
			round8Recipe("ga-kho", "Gà kho lá chanh", 1, "Thịt gà"),
			round8Recipe("kho-ga-lc", driedChickenTitle, 2, "Thịt gà"),
			round8Recipe("kho-ga-exact", "Khô gà", 3, "Thịt gà"),
			round8Recipe("goi-xoai-1", "Gỏi xoài khô gà tóp mỡ", 4, "Xoài"),
			round8Recipe("goi-xoai-2", "Gỏi xoài khô gà chanh ớt", 5, "Xoài"),
			round8Recipe("ga-mang-kho", "Gà nấu măng khô", 6, "Măng khô"),
			round8Recipe("bo-kho", "Thịt bò kho", 7, "Thịt bò"),
			round8Recipe("bo-kho-dried", driedBeefTitle, 8, "Thịt bò"),
			round8Recipe("muc-kho-nuong", "Mực khô nướng", 9, "Mực"),
			round8Recipe("kho-muc-nuong", "Khô mực nướng", 10, "Mực"),
		}
		store, err := NewMemoryStore(round8Dataset(recipes))
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()

		tests := []struct {
			query   string
			want    []string
			forbid  []string
			wantTop string
		}{
			{query: "gà kho lá chanh", want: []string{"ga-kho"}, forbid: []string{"kho-ga-lc"}},
			{query: "khô gà lá chanh", want: []string{"kho-ga-lc"}, forbid: []string{"ga-kho"}},
			{query: "thịt bò kho", want: []string{"bo-kho"}, forbid: []string{"bo-kho-dried"}},
			{query: "thit bo kho", want: []string{"bo-kho", "bo-kho-dried"}, wantTop: "bo-kho"},
			{query: "kho ga la chanh", wantTop: "kho-ga-lc"},
			{query: "ga kho la chanh", want: []string{"ga-kho"}, forbid: []string{"kho-ga-lc"}},
			{query: "kho ga", wantTop: "kho-ga-exact", want: []string{"kho-ga-exact", "kho-ga-lc", "goi-xoai-1", "goi-xoai-2"}, forbid: []string{"ga-mang-kho"}},
			{query: "ga kho", forbid: []string{"kho-ga-exact", "kho-ga-lc", "goi-xoai-1", "goi-xoai-2", "ga-mang-kho"}},
			{query: "kho muc nuong", want: []string{"kho-muc-nuong", "muc-kho-nuong"}},
		}

		for _, tc := range tests {
			p, err := store.ListRecipes(ctx, RecipeFilter{Query: tc.query, Scope: SearchScopeAuto, PageSize: 20})
			if err != nil {
				t.Fatal(err)
			}
			got := idsOf(p)
			if tc.wantTop != "" && (len(got) == 0 || got[0] != tc.wantTop) {
				t.Errorf("suffix=%v q=%q: top=%v, wantTop=%s", withSuffix, tc.query, got, tc.wantTop)
			}
			if len(tc.want) > 0 {
				gotSet := make(map[string]bool, len(got))
				for _, id := range got {
					gotSet[id] = true
				}
				for _, id := range tc.want {
					if !gotSet[id] {
						t.Errorf("suffix=%v q=%q: missing %s in %v", withSuffix, tc.query, id, got)
					}
				}
			}
			for _, f := range tc.forbid {
				for _, id := range got {
					if id == f {
						t.Errorf("suffix=%v q=%q: forbidden %s present in %v", withSuffix, tc.query, f, got)
					}
				}
			}
		}
	}

	t.Run("without_suffix", func(t *testing.T) { runCases(t, false) })
	t.Run("with_suffix", func(t *testing.T) { runCases(t, true) })
}

func TestRound8KhoQuaOvernightDisambiguation(t *testing.T) {
	full := []Recipe{
		round8Recipe("ca-kho-qua-dem", "Cá kho qua đêm", 1, "Cá"),
		round8Recipe("kho-qua-ham-chay", "Khổ qua hầm chay", 2, "Khổ qua"),
		round8Recipe("vit-kho-kho-qua", "Vịt kho khổ qua", 3, "Vịt"),
		round8Recipe("ca-qua-kho-chuoi", "Cá quả kho chuối", 4, "Cá quả"),
		round8Recipe("canh-kho-qua", "Canh khổ qua nhồi thịt", 5, "Khổ qua"),
	}
	onlyOvernight := []Recipe{
		round8Recipe("ca-kho-qua-dem", "Cá kho qua đêm", 1, "Cá"),
	}
	ctx := context.Background()
	storeFull, err := NewMemoryStore(round8Dataset(full))
	if err != nil {
		t.Fatal(err)
	}
	storeOnly, err := NewMemoryStore(round8Dataset(onlyOvernight))
	if err != nil {
		t.Fatal(err)
	}

	p, err := storeFull.ListRecipes(ctx, RecipeFilter{Query: "kho qua", Scope: SearchScopeAuto, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	got := idsOf(p)
	if len(got) == 0 || got[0] != "kho-qua-ham-chay" {
		t.Errorf("kho qua full: got %v, want kho-qua-ham-chay first", got)
	}
	for _, id := range got {
		if id == "ca-kho-qua-dem" || id == "ca-qua-kho-chuoi" {
			t.Errorf("kho qua full: forbidden %s in %v", id, got)
		}
	}

	pOnly, err := storeOnly.ListRecipes(ctx, RecipeFilter{Query: "kho qua", Scope: SearchScopeAuto, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(pOnly.Items) != 0 {
		t.Errorf("kho qua only overnight: got %v, want []", idsOf(pOnly))
	}

	explicit := map[string]string{
		"cá kho qua đêm": "ca-kho-qua-dem",
		"cá quả kho":     "ca-qua-kho-chuoi",
		"canh kho qua":   "canh-kho-qua",
		"khổ qua":        "kho-qua-ham-chay",
	}
	for q, wantTop := range explicit {
		pe, err := storeFull.ListRecipes(ctx, RecipeFilter{Query: q, Scope: SearchScopeAuto, PageSize: 20})
		if err != nil {
			t.Fatal(err)
		}
		if len(pe.Items) == 0 || pe.Items[0].ID != wantTop {
			t.Errorf("explicit q=%q: got %v, wantTop=%s", q, idsOf(pe), wantTop)
		}
	}
}

func TestRound8Chunk42PaginationAndOrderInvariance(t *testing.T) {
	recipes := []Recipe{
		round8Recipe("rec-7ff48ac7d77b", "Kho quẹt không thịt", 1, "Nước mắm"),
		round8Recipe("rec-thit-kho-ncd", "Thịt kho bằng nồi chiên không dầu", 2, "Thịt heo"),
		round8Recipe("ga-kho", "Gà kho lá chanh", 3, "Thịt gà"),
		round8Recipe("kho-ga-lc", "Khô gà lá chanh", 4, "Thịt gà"),
		round8Recipe("kho-qua-ham-chay", "Khổ qua hầm chay", 5, "Khổ qua"),
		round8Recipe("ca-kho-qua-dem", "Cá kho qua đêm", 6, "Cá"),
	}
	for i := len(recipes); i < 42; i++ {
		recipes = append(recipes, round8Recipe(fmt.Sprintf("filler-%02d", i), fmt.Sprintf("Món ăn gia đình %02d", i), 10+i, "Gia vị"))
	}
	ctx := context.Background()
	store, err := NewMemoryStore(round8Dataset(recipes))
	if err != nil {
		t.Fatal(err)
	}

	allIDs := make([]string, len(recipes))
	for i, r := range recipes {
		allIDs[i] = r.ID
	}
	// Put competing dishes in chunk 40+2 (indices 40 and 41).
	swapIDs := append([]string(nil), allIDs...)
	// Move kho-ga-lc and rec-thit-kho-ncd into the 2-element tail chunk.
	for i := range swapIDs {
		switch swapIDs[i] {
		case "kho-ga-lc":
			swapIDs[i], swapIDs[40] = swapIDs[40], swapIDs[i]
		case "rec-thit-kho-ncd":
			swapIDs[i], swapIDs[41] = swapIDs[41], swapIDs[i]
		}
	}

	for _, q := range []string{"không thịt", "khong thit", "gà kho lá chanh", "kho ga la chanh", "kho qua"} {
		full, err := store.ListRecipes(ctx, RecipeFilter{Query: q, Scope: SearchScopeAuto, IDs: allIDs, PageSize: 50})
		if err != nil {
			t.Fatal(err)
		}
		p1, err := store.ListRecipes(ctx, RecipeFilter{Query: q, Scope: SearchScopeAuto, IDs: swapIDs[:40], PageSize: 50})
		if err != nil {
			t.Fatal(err)
		}
		p2, err := store.ListRecipes(ctx, RecipeFilter{Query: q, Scope: SearchScopeAuto, IDs: swapIDs[40:], PageSize: 50})
		if err != nil {
			t.Fatal(err)
		}
		mergedIDs, mergedScope, mergedStage := mergeChunkPages([]RecipePage{p1, p2})
		if !reflect.DeepEqual(mergedIDs, idsOf(full)) || mergedScope != full.MatchedScope || mergedStage != full.MatchStage {
			t.Errorf("chunk 40+2 q=%q: got %v (%s/%s), want %v (%s/%s)",
				q, mergedIDs, mergedScope, mergedStage, idsOf(full), full.MatchedScope, full.MatchStage)
		}
		// Reverse chunk order must match too.
		revIDs, revScope, revStage := mergeChunkPages([]RecipePage{p2, p1})
		if !reflect.DeepEqual(revIDs, idsOf(full)) || revScope != full.MatchedScope || revStage != full.MatchStage {
			t.Errorf("chunk 2+40 q=%q: got %v (%s/%s), want %v (%s/%s)",
				q, revIDs, revScope, revStage, idsOf(full), full.MatchedScope, full.MatchStage)
		}
	}

	// Small page cursor traversal check.
	page1, err := store.ListRecipes(ctx, RecipeFilter{Query: "gia dinh", Scope: SearchScopeAuto, PageSize: 5})
	if err != nil {
		t.Fatal(err)
	}
	if page1.NextCursor == "" || len(page1.Items) != 5 {
		t.Fatalf("expected page1 size 5 with cursor, got len=%d cursor=%q", len(page1.Items), page1.NextCursor)
	}
	page2, err := store.ListRecipes(ctx, RecipeFilter{Query: "gia dinh", Scope: SearchScopeAuto, PageSize: 5, Cursor: page1.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(page2.Items) != 5 {
		t.Fatalf("expected page2 size 5, got %d", len(page2.Items))
	}
	if page1.Total != page2.Total {
		t.Fatalf("total mismatch across pages: %d vs %d", page1.Total, page2.Total)
	}
}
