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

func buildRound7Dataset(items []Recipe) Dataset {
	ings := []Ingredient{
		{ID: "thit-ga", Name: "Thịt gà", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "la-chanh", Name: "Lá chanh", State: "raw", StateLabel: "Tươi", Category: "seasoning", DefaultUnit: "g"},
		{ID: "muc", Name: "Mực", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "kho-qua", Name: "Khổ qua", State: "raw", StateLabel: "Tươi", Category: "vegetable", DefaultUnit: "qua"},
		{ID: "ca-qua", Name: "Cá quả", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "thit-heo", Name: "Thịt heo", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "mam-ruoc", Name: "Mắm ruốc", State: "raw", StateLabel: "Mắm", Category: "seasoning", DefaultUnit: "g"},
	}
	recipes := make([]Recipe, len(items))
	for i, r := range items {
		if r.Category == "" {
			r.Category = "main"
		}
		if r.Difficulty == "" {
			r.Difficulty = "easy"
		}
		if r.SpiceLevel == "" {
			r.SpiceLevel = "none"
		}
		if r.TotalMinutes == nil {
			r.TotalMinutes = intPtr(30)
		}
		if r.DefaultServings == 0 {
			r.DefaultServings = 4
		}
		if r.EditorialOrder == 0 {
			r.EditorialOrder = i + 1
		}
		if r.Source == "" {
			r.Source = "round7-test"
		}
		if len(r.Steps) == 0 {
			r.Steps = []CookingStep{{ID: r.ID + "-s1", Order: 1, Instruction: "Nấu chín."}}
		}
		if len(r.Ingredients) == 0 {
			r.Ingredients = []RecipeIngredient{{IngredientID: "thit-heo", DisplayName: "Thịt heo", Role: RoleMain}}
		}
		recipes[i] = r
	}
	return Dataset{Ingredients: ings, Recipes: recipes}
}

func assertRound7BehaviorOnStore(t *testing.T, makeStore func(Dataset) Store) {
	t.Helper()
	ctx := context.Background()

	// 1. Dried chicken vs braised chicken with same words inverted.
	khoGa := Recipe{ID: "rec-77e94aa7161a", Title: "Khô gà lá chanh (Công thức được chia sẻ từ người dùng)"}
	gaKho := Recipe{ID: "rec-bbcc3400655c", Title: "Gà kho lá chanh"}
	for name, set := range map[string][]Recipe{
		"setA":     {khoGa},
		"setB_fwd": {khoGa, gaKho},
		"setB_rev": {gaKho, khoGa},
	} {
		s := makeStore(buildRound7Dataset(set))
		for _, scope := range []string{SearchScopeAuto, SearchScopeTitle} {
			page, err := s.ListRecipes(ctx, RecipeFilter{Query: "kho ga la chanh", Scope: scope})
			if err != nil {
				t.Fatalf("%s kho ga la chanh scope=%s: %v", name, scope, err)
			}
			got := recipeTitles(page)
			if len(got) == 0 || got[0] != khoGa.Title {
				t.Errorf("%s q=\"kho ga la chanh\" scope=%s stage=%s got=%v want first=%q", name, scope, page.MatchStage, got, khoGa.Title)
			}

			pageShort, err := s.ListRecipes(ctx, RecipeFilter{Query: "kho ga", Scope: scope})
			if err != nil {
				t.Fatalf("%s kho ga scope=%s: %v", name, scope, err)
			}
			gotShort := recipeTitles(pageShort)
			if len(gotShort) == 0 || gotShort[0] != khoGa.Title {
				t.Errorf("%s q=\"kho ga\" scope=%s stage=%s got=%v want first=%q", name, scope, pageShort.MatchStage, gotShort, khoGa.Title)
			}

			accKho, err := s.ListRecipes(ctx, RecipeFilter{Query: "khô gà lá chanh", Scope: scope})
			if err != nil {
				t.Fatalf("%s khô gà lá chanh: %v", name, err)
			}
			if gotAcc := recipeTitles(accKho); !reflect.DeepEqual(gotAcc, []string{khoGa.Title}) {
				t.Errorf("%s q=\"khô gà lá chanh\" scope=%s got=%v want=[%q]", name, scope, gotAcc, khoGa.Title)
			}

			if len(set) == 2 {
				pageRev, err := s.ListRecipes(ctx, RecipeFilter{Query: "ga kho la chanh", Scope: scope})
				if err != nil {
					t.Fatalf("%s ga kho la chanh: %v", name, err)
				}
				if gotRev := recipeTitles(pageRev); len(gotRev) == 0 || gotRev[0] != gaKho.Title {
					t.Errorf("%s q=\"ga kho la chanh\" scope=%s got=%v want first=%q", name, scope, gotRev, gaKho.Title)
				}
				accGa, err := s.ListRecipes(ctx, RecipeFilter{Query: "gà kho lá chanh", Scope: scope})
				if err != nil {
					t.Fatalf("%s gà kho lá chanh: %v", name, err)
				}
				if gotAccGa := recipeTitles(accGa); !reflect.DeepEqual(gotAccGa, []string{gaKho.Title}) {
					t.Errorf("%s q=\"gà kho lá chanh\" scope=%s got=%v want=[%q]", name, scope, gotAccGa, gaKho.Title)
				}
			}
		}
	}

	// Both "Mực khô nướng" and "Khô mực nướng" must match "kho muc nuong".
	mucSet := []Recipe{
		{ID: "rec-muc-1", Title: "Mực khô nướng"},
		{ID: "rec-muc-2", Title: "Khô mực nướng"},
	}
	sMuc := makeStore(buildRound7Dataset(mucSet))
	for _, scope := range []string{SearchScopeAuto, SearchScopeTitle} {
		page, err := sMuc.ListRecipes(ctx, RecipeFilter{Query: "kho muc nuong", Scope: scope})
		if err != nil {
			t.Fatalf("kho muc nuong: %v", err)
		}
		gotSet := map[string]bool{}
		for _, it := range page.Items {
			gotSet[it.ID] = true
		}
		if !gotSet["rec-muc-1"] || !gotSet["rec-muc-2"] {
			t.Errorf("kho muc nuong scope=%s stage=%s got=%v want both muc dishes", scope, page.MatchStage, recipeTitles(page))
		}
	}

	// 2. "kho qua" must keep "khổ qua" phrase dishes and exclude "quả" + "kho" dishes.
	khoQuaMixed := []Recipe{
		{ID: "rec-658e8aa1baa9", Title: "Khổ qua hầm chay", Ingredients: []RecipeIngredient{{IngredientID: "kho-qua", DisplayName: "Khổ qua", Role: RoleMain}}},
		{ID: "rec-766ae8d7eaf8", Title: "Vịt kho khổ qua", Ingredients: []RecipeIngredient{{IngredientID: "kho-qua", DisplayName: "Khổ qua", Role: RoleMain}}},
		{ID: "rec-92ee08160663", Title: "Cá quả kho chuối", Ingredients: []RecipeIngredient{{IngredientID: "ca-qua", DisplayName: "Cá quả", Role: RoleMain}}},
		{ID: "rec-qua-1", Title: "Quả chay kho cá", Ingredients: []RecipeIngredient{{IngredientID: "ca-qua", DisplayName: "Cá quả", Role: RoleMain}}},
		{ID: "rec-qua-2", Title: "Rau củ quả luộc chấm kho quẹt", Ingredients: []RecipeIngredient{{IngredientID: "mam-ruoc", DisplayName: "Mắm ruốc", Role: RoleMain}}},
		{ID: "rec-kq-canh", Title: "Canh khổ qua nhồi thịt", Ingredients: []RecipeIngredient{{IngredientID: "kho-qua", DisplayName: "Khổ qua", Role: RoleMain}}},
	}
	sKQ := makeStore(buildRound7Dataset(khoQuaMixed))
	for _, scope := range []string{SearchScopeAuto, SearchScopeTitle} {
		page, err := sKQ.ListRecipes(ctx, RecipeFilter{Query: "kho qua", Scope: scope})
		if err != nil {
			t.Fatalf("kho qua scope=%s: %v", scope, err)
		}
		gotIDs := map[string]bool{}
		for _, it := range page.Items {
			gotIDs[it.ID] = true
		}
		wantPresent := []string{"rec-658e8aa1baa9", "rec-766ae8d7eaf8", "rec-kq-canh"}
		for _, id := range wantPresent {
			if !gotIDs[id] {
				t.Errorf("kho qua scope=%s stage=%s missing %s, got=%v", scope, page.MatchStage, id, recipeTitles(page))
			}
		}
		wantAbsent := []string{"rec-92ee08160663", "rec-qua-1", "rec-qua-2"}
		for _, id := range wantAbsent {
			if gotIDs[id] {
				t.Errorf("kho qua scope=%s stage=%s wrongly included %s, got=%v", scope, page.MatchStage, id, recipeTitles(page))
			}
		}

		// "cá quả kho" must still match "Cá quả kho chuối" first.
		caQuaKho, err := sKQ.ListRecipes(ctx, RecipeFilter{Query: "cá quả kho", Scope: scope})
		if err != nil {
			t.Fatalf("cá quả kho: %v", err)
		}
		if got := recipeTitles(caQuaKho); len(got) == 0 || got[0] != "Cá quả kho chuối" {
			t.Errorf("cá quả kho scope=%s got=%v want first=Cá quả kho chuối", scope, got)
		}

		// "canh kho qua" must still match "Canh khổ qua nhồi thịt".
		canhKQ, err := sKQ.ListRecipes(ctx, RecipeFilter{Query: "canh kho qua", Scope: scope})
		if err != nil {
			t.Fatalf("canh kho qua: %v", err)
		}
		if got := recipeTitles(canhKQ); !reflect.DeepEqual(got, []string{"Canh khổ qua nhồi thịt"}) {
			t.Errorf("canh kho qua scope=%s got=%v want=[Canh khổ qua nhồi thịt]", scope, got)
		}

		// Accented "khổ qua" matches exactly the 3 bitter melon dishes.
		accKQ, err := sKQ.ListRecipes(ctx, RecipeFilter{Query: "khổ qua", Scope: scope})
		if err != nil {
			t.Fatalf("khổ qua: %v", err)
		}
		if len(accKQ.Items) != 3 {
			t.Errorf("khổ qua scope=%s got=%v want 3 dishes", scope, recipeTitles(accKQ))
		}
	}

	// Subset WITHOUT any "khổ qua" dish must NOT return "quả" + "kho" dishes for "kho qua".
	onlyQuaKho := []Recipe{
		{ID: "rec-92ee08160663", Title: "Cá quả kho chuối", Ingredients: []RecipeIngredient{{IngredientID: "ca-qua", DisplayName: "Cá quả", Role: RoleMain}}},
		{ID: "rec-qua-1", Title: "Quả chay kho cá", Ingredients: []RecipeIngredient{{IngredientID: "ca-qua", DisplayName: "Cá quả", Role: RoleMain}}},
		{ID: "rec-qua-2", Title: "Rau củ quả luộc chấm kho quẹt", Ingredients: []RecipeIngredient{{IngredientID: "mam-ruoc", DisplayName: "Mắm ruốc", Role: RoleMain}}},
	}
	sQuaOnly := makeStore(buildRound7Dataset(onlyQuaKho))
	for _, scope := range []string{SearchScopeAuto, SearchScopeTitle} {
		page, err := sQuaOnly.ListRecipes(ctx, RecipeFilter{Query: "kho qua", Scope: scope})
		if err != nil {
			t.Fatalf("onlyQuaKho kho qua: %v", err)
		}
		if len(page.Items) != 0 {
			t.Errorf("onlyQuaKho q=\"kho qua\" scope=%s stage=%s got=%v want=[]", scope, page.MatchStage, recipeTitles(page))
		}
	}

	// 3. Direct negation "không thịt" must not match "thịt kho" / "thit kho",
	// while "không dầu" in "Thịt kho bằng nồi chiên không dầu" must NOT block it.
	negSet := []Recipe{
		{ID: "rec-7ff48ac7d77b", Title: "Kho quẹt không thịt", Ingredients: []RecipeIngredient{{IngredientID: "mam-ruoc", DisplayName: "Mắm ruốc", Role: RoleMain}}},
		{ID: "rec-thit-khong-dau", Title: "Thịt kho bằng nồi chiên không dầu", Ingredients: []RecipeIngredient{{IngredientID: "thit-heo", DisplayName: "Thịt heo", Role: RoleMain}}},
		{ID: "rec-thit-kho-tau", Title: "Thịt kho tàu", Ingredients: []RecipeIngredient{{IngredientID: "thit-heo", DisplayName: "Thịt heo", Role: RoleMain}}},
	}
	sNeg := makeStore(buildRound7Dataset(negSet))
	for _, scope := range []string{SearchScopeAuto, SearchScopeTitle} {
		for _, q := range []string{"thịt kho", "thit kho"} {
			page, err := sNeg.ListRecipes(ctx, RecipeFilter{Query: q, Scope: scope})
			if err != nil {
				t.Fatalf("neg %q: %v", q, err)
			}
			ids := make([]string, len(page.Items))
			for i, it := range page.Items {
				ids[i] = it.ID
				if it.ID == "rec-7ff48ac7d77b" {
					t.Errorf("q=%q scope=%s wrongly matched negated dish %q", q, scope, it.Title)
				}
			}
			foundNoOil := false
			for _, id := range ids {
				if id == "rec-thit-khong-dau" {
					foundNoOil = true
				}
			}
			if !foundNoOil {
				t.Errorf("q=%q scope=%s wrongly excluded %q, got=%v", q, scope, "Thịt kho bằng nồi chiên không dầu", recipeTitles(page))
			}
		}

		// Explicit negation queries must still find "Kho quẹt không thịt" first.
		for _, q := range []string{"không thịt", "khong thit", "kho quẹt không thịt"} {
			page, err := sNeg.ListRecipes(ctx, RecipeFilter{Query: q, Scope: scope})
			if err != nil {
				t.Fatalf("explicit neg %q: %v", q, err)
			}
			if got := recipeTitles(page); len(got) == 0 || got[0] != "Kho quẹt không thịt" {
				t.Errorf("explicit neg q=%q scope=%s got=%v want first=Kho quẹt không thịt", q, scope, got)
			}
		}
	}

	// 4. Chunked 40 + 2 partitioning parity with full-set query.
	fillers := make([]Recipe, 40)
	for i := range fillers {
		fillers[i] = Recipe{
			ID:    "fill-" + string(rune('a'+(i%26))) + string(rune('0'+(i/26))),
			Title: "Canh rau nấu tôm",
			Ingredients: []RecipeIngredient{
				{IngredientID: "thit-heo", DisplayName: "Tôm tươi", Role: RoleMain},
			},
		}
	}
	assertChunkedParity := func(q string, a, b Recipe) {
		all := append(append([]Recipe{}, fillers...), a, b)
		sAll := makeStore(buildRound7Dataset(all))
		allIDs := make([]string, len(all))
		for i, r := range all {
			allIDs[i] = r.ID
		}
		fullPage, err := sAll.ListRecipes(ctx, RecipeFilter{Query: q, Scope: SearchScopeAuto, IDs: allIDs, PageSize: 50})
		if err != nil {
			t.Fatalf("full query %q: %v", q, err)
		}

		// Put a in chunk 1 (first 40) and b in chunk 2 (last 2), then swap.
		for name, ordered := range map[string][]Recipe{
			"a_in_1_b_in_2": append(append([]Recipe{a}, fillers[:39]...), fillers[39], b),
			"b_in_1_a_in_2": append(append([]Recipe{b}, fillers[:39]...), fillers[39], a),
		} {
			s := makeStore(buildRound7Dataset(ordered))
			chunk1 := make([]string, 40)
			for i := 0; i < 40; i++ {
				chunk1[i] = ordered[i].ID
			}
			chunk2 := []string{ordered[40].ID, ordered[41].ID}

			p1, err := s.ListRecipes(ctx, RecipeFilter{Query: q, Scope: SearchScopeAuto, IDs: chunk1, PageSize: 50})
			if err != nil {
				t.Fatalf("%s chunk1 %q: %v", name, q, err)
			}
			p2, err := s.ListRecipes(ctx, RecipeFilter{Query: q, Scope: SearchScopeAuto, IDs: chunk2, PageSize: 50})
			if err != nil {
				t.Fatalf("%s chunk2 %q: %v", name, q, err)
			}
			bestPrio := 999
			var winners []RecipeSummary
			for _, p := range []RecipePage{p1, p2} {
				if len(p.Items) == 0 {
					continue
				}
				pr := SearchStagePriority(p.MatchStage)
				if pr < bestPrio {
					bestPrio = pr
					winners = nil
				}
				if pr == bestPrio {
					winners = append(winners, p.Items...)
				}
			}
			// Sort merged winners by RankKey ascending (exact Android NotebookViewModel logic).
			for i := 0; i < len(winners); i++ {
				for j := i + 1; j < len(winners); j++ {
					if winners[j].RankKey < winners[i].RankKey {
						winners[i], winners[j] = winners[j], winners[i]
					}
				}
			}
			gotIDs := make([]string, len(winners))
			for i, it := range winners {
				gotIDs[i] = it.ID
			}
			wantIDs := make([]string, len(fullPage.Items))
			for i, it := range fullPage.Items {
				wantIDs[i] = it.ID
			}
			if !reflect.DeepEqual(gotIDs, wantIDs) {
				t.Errorf("chunk parity %s q=%q gotIDs=%v wantIDs=%v (p1.stage=%s p2.stage=%s)", name, q, gotIDs, wantIDs, p1.MatchStage, p2.MatchStage)
			}
		}
	}

	assertChunkedParity("kho ga la chanh", khoGa, gaKho)
	assertChunkedParity("kho qua",
		Recipe{ID: "rec-658e8aa1baa9", Title: "Khổ qua hầm chay"},
		Recipe{ID: "rec-766ae8d7eaf8", Title: "Vịt kho khổ qua"},
	)
}

func TestRound7SearchAndRankingMemory(t *testing.T) {
	assertRound7BehaviorOnStore(t, func(ds Dataset) Store {
		s, err := NewMemoryStore(ds)
		if err != nil {
			t.Fatalf("NewMemoryStore: %v", err)
		}
		return s
	})
}

func TestRound7SearchAndRankingPostgres(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	list, err := migrations.Embedded()
	if err != nil {
		t.Fatalf("migrations.Embedded: %v", err)
	}
	if err := migrations.Apply(ctx, pool, list); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}
	assertRound7BehaviorOnStore(t, func(ds Dataset) Store {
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

var _ = json.Marshal
var _ = httptest.NewServer
var _ = http.StatusOK
