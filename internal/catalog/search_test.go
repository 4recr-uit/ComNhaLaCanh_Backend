package catalog

import (
	"context"
	"fmt"
	"sort"
	"testing"
	"time"

	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

func intPtr(v int) *int { return &v }

func buildSearchFixtureDataset() Dataset {
	ings := []Ingredient{
		{ID: "thit-ba-chi", Name: "Thịt ba chỉ", Aliases: []string{"ba rọi", "thịt heo"}, State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "thit-bam", Name: "Thịt băm", Aliases: []string{"thịt xay"}, State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "thit-bo", Name: "Thịt bò", Aliases: []string{"bò thăn"}, State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "thit-ga", Name: "Thịt gà", Aliases: []string{"gà ta"}, State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "ca-loc", Name: "Cá lóc", Aliases: []string{"cá quả"}, State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "ca-ro", Name: "Cá rô", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "trung-ga", Name: "Trứng gà", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "qua"},
		{ID: "dau-hu-chien", Name: "Đậu hũ chiên", Aliases: []string{"đậu phụ chiên"}, State: "fried", StateLabel: "Đã chiên", Category: "protein", DefaultUnit: "mieng"},
		{ID: "dau-hu-trang", Name: "Đậu hũ trắng", Aliases: []string{"đậu phụ"}, State: "raw", StateLabel: "Chưa chiên", Category: "protein", DefaultUnit: "bia"},
		{ID: "ca-chua", Name: "Cà chua", State: "raw", StateLabel: "Tươi", Category: "vegetable", DefaultUnit: "qua"},
		{ID: "rau-muong", Name: "Rau muống", State: "raw", StateLabel: "Tươi", Category: "vegetable", DefaultUnit: "g"},
		{ID: "khoai-tay", Name: "Khoai tây", State: "raw", StateLabel: "Tươi", Category: "vegetable", DefaultUnit: "cu"},
		{ID: "khoai-mo", Name: "Khoai mỡ", State: "raw", StateLabel: "Tươi", Category: "vegetable", DefaultUnit: "g"},
		{ID: "kho-qua", Name: "Khổ qua", Aliases: []string{"mướp đắng"}, State: "raw", StateLabel: "Tươi", Category: "vegetable", DefaultUnit: "qua"},
		{ID: "nuoc-dua", Name: "Nước dừa", State: "raw", StateLabel: "Tươi", Category: "pantry", DefaultUnit: "ml"},
		{ID: "nuoc", Name: "Nước", State: "raw", StateLabel: "Sạch", Category: "pantry", DefaultUnit: "ml"},
		{ID: "toi", Name: "Tỏi", Aliases: []string{"tỏi ta"}, State: "raw", StateLabel: "Tươi", Category: "seasoning", DefaultUnit: "tep"},
		{ID: "ot", Name: "Ớt", State: "raw", StateLabel: "Tươi", Category: "seasoning", DefaultUnit: "qua"},
		{ID: "huong-thao-kho", Name: "Hương thảo khô", State: "dried", StateLabel: "Khô", Category: "seasoning", DefaultUnit: "g"},
		{ID: "bo-lat", Name: "Bơ lạt", State: "raw", StateLabel: "Lạnh", Category: "pantry", DefaultUnit: "g"},
		{ID: "bot-mi", Name: "Bột mì", State: "raw", StateLabel: "Khô", Category: "pantry", DefaultUnit: "g"},
		{ID: "gao", Name: "Gạo", State: "raw", StateLabel: "Khô", Category: "pantry", DefaultUnit: "g"},
		{ID: "me", Name: "Me", State: "raw", StateLabel: "Chua", Category: "seasoning", DefaultUnit: "g"},
		{ID: "hau", Name: "Hàu", State: "raw", StateLabel: "Tươi", Category: "protein", DefaultUnit: "g"},
		{ID: "dua-leo", Name: "Dưa leo", Aliases: []string{"dưa chuột"}, State: "raw", StateLabel: "Tươi", Category: "vegetable", DefaultUnit: "qua"},
		{ID: "gung", Name: "Gừng", State: "raw", StateLabel: "Tươi", Category: "seasoning", DefaultUnit: "g"},
		{ID: "hanh-la", Name: "Hành lá", State: "raw", StateLabel: "Tươi", Category: "vegetable", DefaultUnit: "nhanh"},
		{ID: "tieu", Name: "Tiêu", State: "ground", StateLabel: "Xay", Category: "seasoning", DefaultUnit: "g"},
	}

	mk := func(id, title, summary, cat string, mins, order int, lines ...RecipeIngredient) Recipe {
		return Recipe{
			ID:              id,
			Title:           title,
			Summary:         summary,
			Category:        cat,
			Difficulty:      "easy",
			SpiceLevel:      "none",
			TotalMinutes:    intPtr(mins),
			DefaultServings: 4,
			EditorialOrder:  order,
			Source:          "test-fixture",
			Ingredients:     lines,
			Steps:           []CookingStep{{ID: id + "-s1", Order: 1, Instruction: "Sơ chế và nấu chín."}},
		}
	}
	ing := func(ingID, display string, role IngredientRole) RecipeIngredient {
		return RecipeIngredient{IngredientID: ingID, DisplayName: display, Role: role}
	}

	recipes := []Recipe{
		// Deliberately give noisy/wrong dishes LOW editorial orders so old sorting fails loudly!
		mk("ga-kho-me", "Gà kho me", "Chua ngọt đậm đà đưa cơm.", "main", 35, 1,
			ing("thit-ga", "Thịt gà", RoleMain), ing("me", "Me", RoleRequiredSeasoning), ing("toi", "Tỏi", RoleRequiredSeasoning)),
		mk("ca-ri-bo", "Cà ri bò", "Thơm béo cùng khoai tây.", "main", 60, 2,
			ing("thit-bo", "Thịt bò", RoleMain), ing("khoai-tay", "Khoai tây", RoleMain), ing("nuoc-dua", "Nước dừa", RoleMain)),
		mk("bo-xao-bo-toi", "Bò xào bơ tỏi", "Thơm lừng hương thảo khô.", "main", 15, 3,
			ing("thit-bo", "Thịt bò", RoleMain), ing("bo-lat", "Bơ lạt", RoleMain), ing("toi", "Tỏi", RoleMain), ing("huong-thao-kho", "Hương thảo khô", RoleOptional)),
		mk("canh-khoai-mo-thit", "Canh khoai mỡ nấu thịt", "Mềm bùi, dễ ăn.", "soup", 30, 4,
			ing("khoai-mo", "Khoai mỡ", RoleMain), ing("thit-bam", "Thịt băm", RoleMain)),
		mk("thit-bo-kho", "Thịt bò khô", "Cay mặn nhâm nhi.", "main", 90, 5,
			ing("thit-bo", "Thịt bò", RoleMain), ing("ot", "Ớt", RoleRequiredSeasoning), ing("toi", "Tỏi", RoleRequiredSeasoning)),
		mk("canh-kho-qua", "Canh khổ qua nhồi thịt", "Thanh mát cho bữa cơm.", "soup", 40, 6,
			ing("kho-qua", "Khổ qua", RoleMain), ing("thit-bam", "Thịt băm", RoleMain)),
		mk("canh-hau", "Canh hàu", "Ngọt thanh, bổ dưỡng.", "soup", 20, 7,
			ing("hau", "Hàu", RoleMain), ing("ca-chua", "Cà chua", RoleMain)),

		// 12 genuine "thịt kho" dishes with HIGHER editorial orders
		mk("thit-ba-chi-kho-trung", "Thịt ba chỉ kho trứng", "Đậm đà cơm nhà.", "main", 50, 20,
			ing("thit-ba-chi", "Thịt ba chỉ", RoleMain), ing("trung-ga", "Trứng gà", RoleMain), ing("nuoc-dua", "Nước dừa", RoleOptional)),
		mk("thit-kho-chua-ngot", "Thịt kho chua ngọt", "Hài hòa chua ngọt.", "main", 30, 21,
			ing("thit-ba-chi", "Thịt ba chỉ", RoleMain), ing("toi", "Tỏi", RoleRequiredSeasoning)),
		mk("thit-kho-tieu", "Thịt kho tiêu", "Cay thơm tiêu xay.", "main", 25, 22,
			ing("thit-ba-chi", "Thịt ba chỉ", RoleMain), ing("tieu", "Tiêu", RoleRequiredSeasoning)),
		mk("thit-kho-tau", "Thịt kho tàu", "Mềm rục nước dừa.", "main", 60, 23,
			ing("thit-ba-chi", "Thịt ba chỉ", RoleMain), ing("trung-ga", "Trứng gà", RoleMain), ing("nuoc-dua", "Nước dừa", RoleMain)),
		mk("thit-kho-trung", "Thịt kho trứng", "Món tủ gia đình.", "main", 45, 24,
			ing("thit-ba-chi", "Thịt ba chỉ", RoleMain), ing("trung-ga", "Trứng gà", RoleMain), ing("nuoc-dua", "Nước dừa", RoleMain)),
		mk("thit-kho", "Thịt kho", "Bản truyền thống giản dị.", "main", 35, 30,
			ing("thit-ba-chi", "Thịt ba chỉ", RoleMain)),
		mk("thit-bam-kho-quet", "Thịt băm kho quẹt", "Ăn kèm rau luộc.", "main", 20, 25,
			ing("thit-bam", "Thịt băm", RoleMain), ing("tieu", "Tiêu", RoleRequiredSeasoning)),
		mk("thit-kho-gung", "Thịt kho gừng", "Ấm bụng ngày mưa.", "main", 30, 26,
			ing("thit-ba-chi", "Thịt ba chỉ", RoleMain), ing("gung", "Gừng", RoleMain)),
		mk("thit-kho-sa-ot", "Thịt kho sả ớt", "Cay thơm đậm vị.", "main", 30, 27,
			ing("thit-ba-chi", "Thịt ba chỉ", RoleMain), ing("ot", "Ớt", RoleRequiredSeasoning)),
		mk("thit-kho-mang", "Thịt kho măng", "Giòn ngon đậm đà.", "main", 40, 28,
			ing("thit-ba-chi", "Thịt ba chỉ", RoleMain)),
		mk("thit-kho-cu-cai", "Thịt kho củ cải", "Ngọt dịu củ cải.", "main", 40, 29,
			ing("thit-ba-chi", "Thịt ba chỉ", RoleMain)),
		mk("thit-ga-kho-gung", "Thịt gà kho gừng", "Thơm nồng gừng tươi.", "main", 30, 31,
			ing("thit-ga", "Thịt gà", RoleMain), ing("gung", "Gừng", RoleMain)),

		// Fish, beef, chicken, tofu, vegetables, soup, eggs, confusion words
		mk("ca-ro-kho-gung", "Cá rô kho gừng", "Thơm gừng không tanh.", "main", 35, 40,
			ing("ca-ro", "Cá rô", RoleMain), ing("gung", "Gừng", RoleMain)),
		mk("ca-loc-kho-to", "Cá lóc kho tộ", "Đậm vị miền Tây.", "main", 35, 41,
			ing("ca-loc", "Cá lóc", RoleMain), ing("tieu", "Tiêu", RoleRequiredSeasoning)),
		mk("ca-kho", "Cá kho", "Cá kho dân dã.", "main", 30, 45,
			ing("ca-ro", "Cá rô", RoleMain)),
		mk("ca-tim-kho", "Cà tím kho", "Món chay đưa cơm.", "vegetable", 25, 46,
			ing("ca-chua", "Cà chua", RoleMain)),
		mk("bo-kho", "Bò kho", "Sánh đậm, thơm gia vị.", "main", 75, 50,
			ing("thit-bo", "Thịt bò", RoleMain), ing("gung", "Gừng", RoleRequiredSeasoning)),
		mk("bap-bo-kho-gung", "Bắp bò kho gừng", "Mềm dai đậm vị.", "main", 65, 51,
			ing("thit-bo", "Thịt bò", RoleMain), ing("gung", "Gừng", RoleMain)),
		mk("ga-kho-gung", "Gà kho gừng", "Đậm đà cơm nóng.", "main", 30, 52,
			ing("thit-ga", "Thịt gà", RoleMain), ing("gung", "Gừng", RoleMain)),
		mk("chao-gao-rang", "Cháo gạo rang", "Ấm bụng sáng sớm.", "soup", 25, 53,
			ing("gao", "Gạo", RoleMain)),
		mk("bot-chien", "Bột chiên", "Giòn rụm ăn kèm trứng.", "main", 20, 54,
			ing("bot-mi", "Bột mì", RoleMain), ing("trung-ga", "Trứng gà", RoleMain)),
		mk("canh-chua-ca-loc", "Canh chua cá lóc", "Chua thanh miền Nam.", "soup", 30, 60,
			ing("ca-loc", "Cá lóc", RoleMain), ing("ca-chua", "Cà chua", RoleMain), ing("me", "Me", RoleMain)),
		mk("dau-hu-sot-ca-chua", "Đậu hũ sốt cà chua", "Mềm béo, giản đơn mà đưa cơm.", "vegetable", 20, 61,
			ing("dau-hu-chien", "Đậu hũ chiên", RoleMain), ing("ca-chua", "Cà chua", RoleMain), ing("nuoc", "Nước", RoleToTaste)),
		mk("dau-hu-hap", "Đậu hũ hấp nấm", "Thanh đạm nhẹ bụng.", "vegetable", 15, 62,
			ing("dau-hu-trang", "Đậu hũ trắng", RoleMain)),
		mk("rau-muong-xao-toi", "Rau muống xào tỏi", "Giòn xanh, thơm tỏi.", "vegetable", 15, 63,
			ing("rau-muong", "Rau muống", RoleMain), ing("toi", "Tỏi", RoleMain)),
		mk("khoai-tay-chien", "Khoai tây chiên", "Giòn vàng bé thích.", "vegetable", 20, 64,
			ing("khoai-tay", "Khoai tây", RoleMain)),
		mk("trung-chien", "Trứng chiên", "Nhanh gọn 10 phút.", "main", 10, 65,
			ing("trung-ga", "Trứng gà", RoleMain), ing("hanh-la", "Hành lá", RoleOptional)),
		mk("dua-leo-xao", "Dưa leo xào thịt", "Giòn ngọt thanh mát.", "vegetable", 15, 66,
			ing("dua-leo", "Dưa leo", RoleMain), ing("thit-ba-chi", "Thịt ba chỉ", RoleMain)),
	}

	return Dataset{Ingredients: ings, Recipes: recipes}
}

func runStoreSearchSuite(t *testing.T, store Store) {
	t.Helper()
	ctx := context.Background()

	// 1. "thịt kho" and "thit kho" and "THỊT   KHO": 10/10 top results relevant, exact first, bad items excluded.
	for _, q := range []string{"thịt kho", "thit kho", "THỊT   KHO"} {
		page, err := store.ListRecipes(ctx, RecipeFilter{Query: q, Sort: "editorial", PageSize: 20})
		if err != nil {
			t.Fatalf("ListRecipes(%q): %v", q, err)
		}
		if page.MatchedScope != SearchScopeTitle {
			t.Fatalf("query %q: matchedScope = %q, want title", q, page.MatchedScope)
		}
		if page.Total < 10 || len(page.Items) < 10 {
			t.Fatalf("query %q: expected >= 10 results, got total=%d items=%d", q, page.Total, len(page.Items))
		}
		if page.Items[0].ID != "thit-kho" {
			t.Fatalf("query %q: expected exact match thit-kho first, got %s (%s)", q, page.Items[0].ID, page.Items[0].Title)
		}
		forbidden := map[string]bool{
			"ga-kho-me":          true,
			"ca-ri-bo":           true,
			"bo-xao-bo-toi":      true,
			"canh-khoai-mo-thit": true,
			"thit-bo-kho":        true,
			"canh-kho-qua":       true,
		}
		for _, item := range page.Items {
			if forbidden[item.ID] {
				t.Fatalf("query %q: forbidden item %s (%s) leaked into title results", q, item.ID, item.Title)
			}
		}
		// Ensure rankKey ordering is strictly non-decreasing.
		for i := 1; i < len(page.Items); i++ {
			if page.Items[i-1].RankKey == "" || page.Items[i].RankKey == "" {
				t.Fatalf("query %q: missing rankKey", q)
			}
			if page.Items[i-1].RankKey > page.Items[i].RankKey {
				t.Fatalf("query %q: rankKey out of order at %d: %s > %s", q, i, page.Items[i-1].RankKey, page.Items[i].RankKey)
			}
		}
	}

	// Verify ranking tier order: "Thịt kho trứng" (prefix) must beat "Thịt ba chỉ kho trứng" (non-contiguous in-order).
	thitKho, _ := store.ListRecipes(ctx, RecipeFilter{Query: "thịt kho", PageSize: 20})
	posOf := func(page RecipePage, id string) int {
		for i, it := range page.Items {
			if it.ID == id {
				return i
			}
		}
		return -1
	}
	if posOf(thitKho, "thit-kho-trung") >= posOf(thitKho, "thit-ba-chi-kho-trung") {
		t.Fatalf("expected thit-kho-trung before thit-ba-chi-kho-trung, got %+v", thitKho.Items)
	}

	// 2. Regression table covering 30+ labeled queries (positive + negative + scope assertions).
	type queryExpect struct {
		query         string
		scope         string
		wantScope     string
		wantTop       string   // if non-empty, must be first item
		mustContain   []string // must appear in returned items
		mustExclude   []string // must NOT appear in returned items
		expectEmpty   bool
		labeledTop5OK map[string]bool // if non-nil, compute Precision@5 over min(5, len(items))
	}

	cases := []queryExpect{
		{
			query:       "thịt kho",
			wantScope:   "title",
			wantTop:     "thit-kho",
			mustContain: []string{"thit-kho-trung", "thit-kho-tau", "thit-kho-tieu", "thit-kho-chua-ngot", "thit-ba-chi-kho-trung"},
			mustExclude: []string{"ga-kho-me", "ca-ri-bo", "bo-xao-bo-toi", "canh-khoai-mo-thit", "thit-bo-kho", "canh-kho-qua"},
			labeledTop5OK: map[string]bool{
				"thit-kho": true, "thit-kho-trung": true, "thit-kho-tau": true, "thit-kho-tieu": true,
				"thit-kho-chua-ngot": true, "thit-kho-gung": true, "thit-kho-sa-ot": true,
				"thit-kho-mang": true, "thit-kho-cu-cai": true, "thit-ba-chi-kho-trung": true, "thit-bam-kho-quet": true,
			},
		},
		{
			query:       "thit kho",
			wantScope:   "title",
			wantTop:     "thit-kho",
			mustExclude: []string{"ga-kho-me", "ca-ri-bo", "bo-xao-bo-toi", "thit-bo-kho"},
			labeledTop5OK: map[string]bool{
				"thit-kho": true, "thit-kho-trung": true, "thit-kho-tau": true, "thit-kho-tieu": true,
				"thit-kho-chua-ngot": true, "thit-kho-gung": true, "thit-kho-sa-ot": true,
				"thit-kho-mang": true, "thit-kho-cu-cai": true, "thit-ba-chi-kho-trung": true, "thit-bam-kho-quet": true,
			},
		},
		{query: "THỊT   KHO", wantScope: "title", wantTop: "thit-kho", mustExclude: []string{"ga-kho-me"}},
		{query: "thịt kho trứng", wantScope: "title", wantTop: "thit-kho-trung", mustContain: []string{"thit-ba-chi-kho-trung"}, mustExclude: []string{"thit-kho-tau"}},
		{query: "thit kho tau", wantScope: "title", wantTop: "thit-kho-tau", mustExclude: []string{"thit-kho-trung"}},
		{query: "kho thịt", wantScope: "title", mustContain: []string{"thit-kho", "thit-kho-trung"}, mustExclude: []string{"ga-kho-me", "thit-bo-kho"}},
		{query: "cá kho", wantScope: "title", wantTop: "ca-kho", mustContain: []string{"ca-ro-kho-gung", "ca-loc-kho-to"}, mustExclude: []string{"ca-tim-kho", "canh-hau", "ca-ri-bo", "canh-kho-qua", "thit-bo-kho"}},
		{query: "ca kho", wantScope: "title", wantTop: "ca-kho", mustContain: []string{"ca-ro-kho-gung", "ca-loc-kho-to"}, mustExclude: []string{"canh-hau", "ca-ri-bo", "canh-kho-qua", "thit-bo-kho"}},
		{query: "cà kho", wantScope: "title", wantTop: "ca-tim-kho", mustExclude: []string{"ca-kho", "ca-ro-kho-gung", "ca-loc-kho-to"}},
		{query: "bò kho", wantScope: "title", wantTop: "bo-kho", mustContain: []string{"bap-bo-kho-gung"}, mustExclude: []string{"bo-xao-bo-toi", "ca-ri-bo", "thit-bo-kho", "bot-chien"}},
		{query: "bo kho", wantScope: "title", wantTop: "bo-kho", mustContain: []string{"bap-bo-kho-gung"}, mustExclude: []string{"bo-xao-bo-toi", "ca-ri-bo", "thit-bo-kho", "bot-chien"}},
		{query: "gà kho", wantScope: "title", mustContain: []string{"ga-kho-me", "ga-kho-gung", "thit-ga-kho-gung"}, mustExclude: []string{"chao-gao-rang", "thit-kho"}},
		{query: "gạo", wantScope: "title", wantTop: "chao-gao-rang", mustExclude: []string{"ga-kho-me", "ga-kho-gung"}},
		{query: "thịt bò", wantScope: "title", mustContain: []string{"thit-bo-kho"}, mustExclude: []string{"bo-xao-bo-toi", "bo-kho", "thit-kho"}},
		{query: "thịt bò khô", wantScope: "title", wantTop: "thit-bo-kho", mustExclude: []string{"bo-kho", "bap-bo-kho-gung", "thit-kho"}},
		{query: "canh chua", wantScope: "title", wantTop: "canh-chua-ca-loc", mustExclude: []string{"dau-hu-sot-ca-chua", "canh-hau"}},
		{query: "canh khổ qua", wantScope: "title", wantTop: "canh-kho-qua", mustExclude: []string{"thit-kho", "ca-kho", "canh-khoai-mo-thit"}},
		{query: "đậu hũ", wantScope: "title", mustContain: []string{"dau-hu-sot-ca-chua", "dau-hu-hap"}},
		{query: "dau hu", wantScope: "title", mustContain: []string{"dau-hu-sot-ca-chua", "dau-hu-hap"}},
		{query: "rau muống xào tỏi", wantScope: "title", wantTop: "rau-muong-xao-toi"},
		{query: "toi rau muong", wantScope: "title", wantTop: "rau-muong-xao-toi"},
		{query: "nước dừa", wantScope: "ingredient", mustContain: []string{"thit-kho-tau", "thit-kho-trung", "ca-ri-bo"}, mustExclude: []string{"dau-hu-sot-ca-chua"}},
		{query: "nuoc dua", wantScope: "ingredient", mustContain: []string{"thit-kho-tau", "thit-kho-trung", "ca-ri-bo"}, mustExclude: []string{"dau-hu-sot-ca-chua"}},
		{query: "khoai tây", wantScope: "title", wantTop: "khoai-tay-chien", mustExclude: []string{"thit-kho", "canh-khoai-mo-thit"}},
		{query: "trứng chiên", wantScope: "title", wantTop: "trung-chien", mustExclude: []string{"thit-kho-trung"}},
		{query: "ba rọi", scope: "auto", wantScope: "ingredient", mustContain: []string{"thit-kho-trung", "thit-kho-tau", "thit-kho"}, mustExclude: []string{"ca-ri-bo", "dau-hu-sot-ca-chua"}},
		{query: "tỏi", scope: "auto", wantScope: "title", mustContain: []string{"rau-muong-xao-toi", "bo-xao-bo-toi"}, mustExclude: []string{"thit-bo-kho"}},
		{query: "tỏi", scope: "ingredient", wantScope: "ingredient", mustContain: []string{"rau-muong-xao-toi", "bo-xao-bo-toi", "thit-bo-kho", "ga-kho-me", "thit-kho-chua-ngot"}},
		{query: "tỏi ớt", scope: "auto", expectEmpty: true},
		{query: "tỏi ớt", scope: "ingredient", wantScope: "ingredient", mustContain: []string{"thit-bo-kho"}},
		{query: "dưa leo", wantScope: "title", wantTop: "dua-leo-xao"},
		{query: "dừa", scope: "auto", wantScope: "ingredient", mustContain: []string{"thit-kho-tau", "thit-kho-trung"}, mustExclude: []string{"dua-leo-xao", "dau-hu-sot-ca-chua"}},
		{query: "bơ", wantScope: "title", wantTop: "bo-xao-bo-toi", mustExclude: []string{"bo-kho", "thit-bo-kho", "bot-chien"}},
		{query: "khói", expectEmpty: true},
		{query: "món không tồn tại xyz", expectEmpty: true},
		{query: "   ", wantScope: ""},
	}

	relevantHits, totalEvaluated := 0, 0
	for _, tc := range cases {
		page, err := store.ListRecipes(ctx, RecipeFilter{Query: tc.query, Scope: tc.scope, Sort: "editorial", PageSize: 50})
		if err != nil {
			t.Fatalf("query %q (scope=%q): unexpected error: %v", tc.query, tc.scope, err)
		}
		if tc.expectEmpty {
			if page.Total != 0 || len(page.Items) != 0 || page.MatchedScope != "" {
				t.Errorf("query %q (scope=%q): expected empty, got total=%d matchedScope=%q items=%v",
					tc.query, tc.scope, page.Total, page.MatchedScope, idsOf(page))
			}
			continue
		}
		if tc.query != "   " && page.Total == 0 {
			t.Errorf("query %q (scope=%q): unexpectedly returned 0 items", tc.query, tc.scope)
			continue
		}
		if page.MatchedScope != tc.wantScope {
			t.Errorf("query %q (scope=%q): matchedScope=%q, want %q", tc.query, tc.scope, page.MatchedScope, tc.wantScope)
		}
		if tc.wantTop != "" && (len(page.Items) == 0 || page.Items[0].ID != tc.wantTop) {
			t.Errorf("query %q: wantTop=%q, got %v", tc.query, tc.wantTop, idsOf(page))
		}
		present := make(map[string]bool, len(page.Items))
		for _, it := range page.Items {
			present[it.ID] = true
		}
		for _, id := range tc.mustContain {
			if !present[id] {
				t.Errorf("query %q (scope=%q): missing expected %q in %v", tc.query, tc.scope, id, idsOf(page))
			}
		}
		for _, id := range tc.mustExclude {
			if present[id] {
				t.Errorf("query %q (scope=%q): forbidden %q appeared in %v", tc.query, tc.scope, id, idsOf(page))
			}
		}
		if tc.labeledTop5OK != nil {
			limit := min(5, len(page.Items))
			for i := 0; i < limit; i++ {
				totalEvaluated++
				if tc.labeledTop5OK[page.Items[i].ID] {
					relevantHits++
				}
			}
		}
	}

	if totalEvaluated > 0 {
		precision := float64(relevantHits) / float64(totalEvaluated)
		if precision < 0.90 {
			t.Fatalf("Precision@5 = %.2f (%d/%d), want >= 0.90", precision, relevantHits, totalEvaluated)
		}
	}

	// 3. Multi-page cursor pagination stability: no duplicates, no drops, exact total.
	var collected []string
	seen := map[string]bool{}
	cursor := ""
	total := -1
	for {
		page, err := store.ListRecipes(ctx, RecipeFilter{Query: "thit kho", PageSize: 3, Cursor: cursor})
		if err != nil {
			t.Fatalf("paginated search failed: %v", err)
		}
		if total == -1 {
			total = page.Total
		} else if page.Total != total {
			t.Fatalf("total changed across pages: %d vs %d", page.Total, total)
		}
		for _, it := range page.Items {
			if seen[it.ID] {
				t.Fatalf("duplicate ID %q across pages", it.ID)
			}
			seen[it.ID] = true
			collected = append(collected, it.ID)
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if len(collected) != total {
		t.Fatalf("paginated items count = %d, want total %d", len(collected), total)
	}

	// 4. Cursor must be bound to accent-sensitive query, scope, sort, category, maxMinutes, ids.
	p1, _ := store.ListRecipes(ctx, RecipeFilter{Query: "cá kho", PageSize: 1})
	if p1.NextCursor == "" {
		t.Fatalf("expected nextCursor for 'cá kho' with pageSize=1")
	}
	badFilters := []RecipeFilter{
		{Query: "ca kho", PageSize: 1, Cursor: p1.NextCursor},
		{Query: "cá kho", Scope: "title", PageSize: 1, Cursor: p1.NextCursor},
		{Query: "cá kho", Sort: "quickest", PageSize: 1, Cursor: p1.NextCursor},
		{Query: "cá kho", Category: "main", PageSize: 1, Cursor: p1.NextCursor},
		{Query: "cá kho", MaxMinutes: 40, PageSize: 1, Cursor: p1.NextCursor},
		{Query: "cá kho", IDs: []string{"ca-kho"}, PageSize: 1, Cursor: p1.NextCursor},
	}
	for i, bf := range badFilters {
		if _, err := store.ListRecipes(ctx, bf); err != ErrInvalidCursor {
			t.Errorf("badFilter[%d] %+v: expected ErrInvalidCursor, got %v", i, bf, err)
		}
	}

	// 5. Invalid scope must return ErrInvalidScope.
	if _, err := store.ListRecipes(ctx, RecipeFilter{Query: "thit", Scope: "summary"}); err != ErrInvalidScope {
		t.Fatalf("expected ErrInvalidScope, got %v", err)
	}

	// 6. Quickest sort keeps search matching and sorts by ascending totalMinutes with rank tie-breaker.
	quick, err := store.ListRecipes(ctx, RecipeFilter{Query: "thit kho", Sort: "quickest", PageSize: 20})
	if err != nil {
		t.Fatalf("quickest search failed: %v", err)
	}
	for i := 1; i < len(quick.Items); i++ {
		if *quick.Items[i-1].TotalMinutes > *quick.Items[i].TotalMinutes {
			t.Fatalf("quickest sort violated: %d > %d", *quick.Items[i-1].TotalMinutes, *quick.Items[i].TotalMinutes)
		}
		if *quick.Items[i-1].TotalMinutes == *quick.Items[i].TotalMinutes && quick.Items[i-1].RankKey > quick.Items[i].RankKey {
			t.Fatalf("quickest tie-break rank violated between %s and %s", quick.Items[i-1].ID, quick.Items[i].ID)
		}
	}

	// 7. Empty query preserves editorial order.
	browse, err := store.ListRecipes(ctx, RecipeFilter{Query: "", PageSize: 5})
	if err != nil {
		t.Fatalf("browse failed: %v", err)
	}
	if browse.MatchedScope != "" || browse.Items[0].ID != "ga-kho-me" || browse.Items[0].RankKey != "" {
		t.Fatalf("unexpected browse result: scope=%q first=%+v", browse.MatchedScope, browse.Items[0])
	}

	// 8. Category and maxMinutes filters combine with search and title/ingredient scope decision.
	filtered, err := store.ListRecipes(ctx, RecipeFilter{Query: "thịt kho", Category: "main", MaxMinutes: 30, PageSize: 20})
	if err != nil {
		t.Fatalf("filtered search failed: %v", err)
	}
	for _, it := range filtered.Items {
		if it.Category != "main" || *it.TotalMinutes > 30 {
			t.Fatalf("filter violated by %+v", it)
		}
	}
}

func idsOf(page RecipePage) []string {
	out := make([]string, len(page.Items))
	for i, it := range page.Items {
		out[i] = it.ID
	}
	return out
}

func TestMemoryStoreSearchRegressionAndPrecision(t *testing.T) {
	store, err := NewMemoryStore(buildSearchFixtureDataset())
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	runStoreSearchSuite(t, store)
}

func TestPostgresStoreSearchParity(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	list, err := migrations.Embedded()
	if err != nil {
		t.Fatalf("migrations.Embedded: %v", err)
	}
	if err := migrations.Apply(ctx, pool, list); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}
	pgStore := NewPostgresStore(pool)
	ds := buildSearchFixtureDataset()
	if err := pgStore.UpsertDataset(ctx, ds); err != nil {
		t.Fatalf("UpsertDataset: %v", err)
	}
	runStoreSearchSuite(t, pgStore)
}

func TestMemoryStoreScalePerformance1200Recipes(t *testing.T) {
	ds := buildSearchFixtureDataset()
	baseLen := len(ds.Recipes)
	for i := 0; i < 1200; i++ {
		src := ds.Recipes[i%baseLen]
		r := src
		r.ID = fmt.Sprintf("gen-%04d", i)
		r.EditorialOrder = 100 + i
		r.Ingredients = make([]RecipeIngredient, len(src.Ingredients))
		for j, line := range src.Ingredients {
			line.ID = fmt.Sprintf("%s-ing-%d", r.ID, j)
			r.Ingredients[j] = line
		}
		r.Steps = []CookingStep{{ID: r.ID + "-s1", Order: 1, Instruction: "Nấu."}}
		ds.Recipes = append(ds.Recipes, r)
	}
	store, err := NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	ctx := context.Background()
	queries := []string{"thịt kho", "thit kho", "nước dừa", "tỏi", "cá kho"}
	for _, q := range queries {
		start := time.Now()
		var p RecipePage
		for iter := 0; iter < 50; iter++ {
			p, err = store.ListRecipes(ctx, RecipeFilter{Query: q, PageSize: 20})
			if err != nil {
				t.Fatalf("ListRecipes(%q): %v", q, err)
			}
		}
		avg := time.Since(start) / 50
		t.Logf("1200+ recipes q=%q total=%d matchedScope=%q avg=%v", q, p.Total, p.MatchedScope, avg)
		if avg > 50*time.Millisecond {
			t.Fatalf("search too slow for q=%q: avg=%v", q, avg)
		}
	}
	// Verify deterministic rankKey sorting across results.
	res, _ := store.ListRecipes(ctx, RecipeFilter{Query: "thịt kho", PageSize: 50})
	keys := make([]string, len(res.Items))
	for i, it := range res.Items {
		keys[i] = it.RankKey
	}
	if !sort.StringsAreSorted(keys) {
		t.Fatalf("rankKeys not sorted")
	}
}

func TestSubsetWithoutBraisedDishExcludesDryAndBitterMelon(t *testing.T) {
	ds := buildSearchFixtureDataset()
	subset := make([]Recipe, 0, 2)
	for _, r := range ds.Recipes {
		if r.ID == "thit-bo-kho" || r.ID == "canh-kho-qua" {
			subset = append(subset, r)
		}
	}
	if len(subset) != 2 {
		t.Fatalf("expected 2 recipes in subset, got %d", len(subset))
	}
	ds.Recipes = subset
	store, err := NewMemoryStore(ds)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// Must return 0 for both accented and unaccented "thịt kho"/"thit kho" in auto & title scopes.
	for _, q := range []string{"thit kho", "thịt kho"} {
		for _, scope := range []string{SearchScopeAuto, SearchScopeTitle} {
			p, err := store.ListRecipes(ctx, RecipeFilter{Query: q, Scope: scope, PageSize: 20})
			if err != nil {
				t.Fatal(err)
			}
			if p.Total != 0 || len(p.Items) != 0 || p.MatchStage != "" {
				t.Fatalf("q=%q scope=%q expected empty on non-braised subset, got stage=%q items=%v", q, scope, p.MatchStage, idsOf(p))
			}
		}
	}

	// Valid contextual phrase matches must still work on the non-braised subset.
	boKho, err := store.ListRecipes(ctx, RecipeFilter{Query: "thit bo kho", Scope: SearchScopeAuto, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if boKho.MatchStage != SearchStageStrictTitle || boKho.Total != 1 || boKho.Items[0].ID != "thit-bo-kho" {
		t.Fatalf("expected thit-bo-kho via strict_title, got %+v", boKho)
	}
	for _, q := range []string{"canh kho qua", "kho qua"} {
		kq, err := store.ListRecipes(ctx, RecipeFilter{Query: q, Scope: SearchScopeAuto, PageSize: 20})
		if err != nil {
			t.Fatal(err)
		}
		if kq.MatchStage != SearchStageStrictTitle || kq.Total != 1 || kq.Items[0].ID != "canh-kho-qua" {
			t.Fatalf("q=%q expected canh-kho-qua via strict_title, got %+v", q, kq)
		}
	}
}

func TestPostgresMigrationUpgrade5To6To7AndRollback(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	list, err := migrations.Embedded()
	if err != nil {
		t.Fatalf("migrations.Embedded: %v", err)
	}
	if len(list) < 7 {
		t.Fatalf("expected >= 7 migrations, got %d", len(list))
	}
	apply := func(n int) {
		t.Helper()
		if err := migrations.Apply(ctx, pool, list[:n]); err != nil {
			t.Fatalf("apply(%d): %v", n, err)
		}
	}
	// Version 5 -> 6 (notebook_sync)
	apply(5)
	apply(6)
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, email_normalized, display_name, email_verified_at)
		VALUES ('00000000-0000-0000-0000-000000000001', 'r@example.test', 'r@example.test', 'Review', now());
		INSERT INTO notebook_sync_state (user_id, revision) SELECT id, 1 FROM users;
		INSERT INTO notebook_favorites (user_id, recipe_id) SELECT user_id, 'thit-kho' FROM notebook_sync_state;
	`); err != nil {
		t.Fatalf("seed notebook bookmark: %v", err)
	}
	verify := func(wantIndex bool) {
		t.Helper()
		var favCount int
		var hasEditorial, hasMinutes bool
		if err := pool.QueryRow(ctx, `
			SELECT
				(SELECT count(*) FROM notebook_favorites WHERE recipe_id = 'thit-kho'),
				to_regclass('idx_recipes_editorial_id') IS NOT NULL,
				to_regclass('idx_recipes_minutes_editorial_id') IS NOT NULL
		`).Scan(&favCount, &hasEditorial, &hasMinutes); err != nil {
			t.Fatalf("verify: %v", err)
		}
		if favCount != 1 {
			t.Fatalf("expected bookmark preserved (count=1), got %d", favCount)
		}
		if hasEditorial != wantIndex || hasMinutes != wantIndex {
			t.Fatalf("expected search indexes=%v, got editorial=%v minutes=%v", wantIndex, hasEditorial, hasMinutes)
		}
	}
	// Version 6 -> 7 (recipe_search_indexes), idempotent re-apply
	apply(7)
	apply(7)
	verify(true)

	// Rollback 7 -> 6, bookmark stays intact and indexes dropped
	rolled, ver, err := migrations.NewRunner(pool).DownOne(ctx, list)
	if err != nil || rolled != 7 || ver != 6 {
		t.Fatalf("DownOne: rolled=%d ver=%d err=%v", rolled, ver, err)
	}
	verify(false)

	// Re-apply 6 -> 7 succeeds cleanly
	apply(7)
	verify(true)
}

func mergeChunkPages(pages []RecipePage) (ids []string, matchedScope string, matchStage string) {
	bestPriority := 100
	var winning []RecipePage
	for _, p := range pages {
		if len(p.Items) == 0 {
			continue
		}
		prio := SearchStagePriority(p.MatchStage)
		if prio < bestPriority {
			bestPriority = prio
			winning = []RecipePage{p}
			matchedScope = p.MatchedScope
			matchStage = p.MatchStage
		} else if prio == bestPriority {
			winning = append(winning, p)
		}
	}
	seen := make(map[string]RecipeSummary)
	for _, p := range winning {
		for _, it := range p.Items {
			seen[it.ID] = it
		}
	}
	merged := make([]RecipeSummary, 0, len(seen))
	for _, it := range seen {
		merged = append(merged, it)
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].RankKey != merged[j].RankKey {
			return merged[i].RankKey < merged[j].RankKey
		}
		return merged[i].ID < merged[j].ID
	})
	ids = make([]string, len(merged))
	for i, it := range merged {
		ids[i] = it.ID
	}
	return ids, matchedScope, matchStage
}

func TestSearchGlobalFallbackPartition42AndDifferential(t *testing.T) {
	ds := buildSearchFixtureDataset()
	for i := 1; i <= 7; i++ {
		r := ds.Recipes[0]
		r.ID = fmt.Sprintf("extra%d", i)
		r.Title = "Gà rán"
		r.EditorialOrder = 200 + i
		r.Ingredients = []RecipeIngredient{{IngredientID: "thit-ga", DisplayName: "Thịt gà", Role: RoleMain}}
		r.Steps = []CookingStep{{ID: r.ID + "-s1", Order: 1, Instruction: "Chiên."}}
		ds.Recipes = append(ds.Recipes, r)
	}
	if len(ds.Recipes) != 42 {
		t.Fatalf("expected 42 recipes in partition fixture, got %d", len(ds.Recipes))
	}
	store, err := NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	ctx := context.Background()

	// Exact round-2 review repro: chunk A (40 recipes with 12 strict title matches),
	// chunk B (2 recipes: "thit-bo-kho" and "canh-kho-qua" that only match via relaxed fallback).
	var chunkA, chunkB, allIDs []string
	for _, r := range ds.Recipes {
		allIDs = append(allIDs, r.ID)
		if r.ID == "thit-bo-kho" || r.ID == "canh-kho-qua" {
			chunkB = append(chunkB, r.ID)
		} else {
			chunkA = append(chunkA, r.ID)
		}
	}
	ref, err := store.ListRecipes(ctx, RecipeFilter{Query: "thit kho", Scope: SearchScopeAuto, IDs: allIDs, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	if ref.Total != 12 || ref.MatchStage != SearchStageStrictTitle || ref.MatchedScope != SearchScopeTitle {
		t.Fatalf("unexpected reference result: total=%d scope=%q stage=%q", ref.Total, ref.MatchedScope, ref.MatchStage)
	}
	pA, err := store.ListRecipes(ctx, RecipeFilter{Query: "thit kho", Scope: SearchScopeAuto, IDs: chunkA, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	pB, err := store.ListRecipes(ctx, RecipeFilter{Query: "thit kho", Scope: SearchScopeAuto, IDs: chunkB, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	if pA.MatchStage != SearchStageStrictTitle || pB.MatchStage != "" || len(pB.Items) != 0 {
		t.Fatalf("expected chunk A strict_title and chunk B empty (no false relaxed kho match), got %q vs %q (%v)", pA.MatchStage, pB.MatchStage, idsOf(pB))
	}

	// Verify global strict_title > relaxed_title priority using a valid relaxed fallback pair:
	// chunk with "Thịt bò kho" (strict_title) beats chunk with "Thịt bò khô" (relaxed_title).
	validDS := buildSearchFixtureDataset()
	validDS.Recipes = append(validDS.Recipes, Recipe{
		ID:              "thit-bo-kho-braised",
		Title:           "Thịt bò kho",
		Summary:         "Bò kho mềm.",
		Category:        "main",
		Difficulty:      "easy",
		SpiceLevel:      "none",
		TotalMinutes:    intPtr(60),
		DefaultServings: 4,
		EditorialOrder:  300,
		Source:          "test-fixture",
		Ingredients:     []RecipeIngredient{{IngredientID: "thit-bo", DisplayName: "Thịt bò", Role: RoleMain}},
		Steps:           []CookingStep{{ID: "thit-bo-kho-braised-s1", Order: 1, Instruction: "Kho mềm."}},
	})
	validStore, err := NewMemoryStore(validDS)
	if err != nil {
		t.Fatal(err)
	}
	pStrict, err := validStore.ListRecipes(ctx, RecipeFilter{Query: "thit bo kho", Scope: SearchScopeAuto, IDs: []string{"thit-bo-kho-braised"}, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	pRelaxed, err := validStore.ListRecipes(ctx, RecipeFilter{Query: "thit bo kho", Scope: SearchScopeAuto, IDs: []string{"thit-bo-kho"}, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	if pStrict.MatchStage != SearchStageStrictTitle || pRelaxed.MatchStage != SearchStageStrictTitle {
		t.Fatalf("expected both chunks in strict_title for 'thit bo kho', got %q vs %q", pStrict.MatchStage, pRelaxed.MatchStage)
	}
	pBoth, err := validStore.ListRecipes(ctx, RecipeFilter{Query: "thit bo kho", Scope: SearchScopeAuto, IDs: []string{"thit-bo-kho-braised", "thit-bo-kho"}, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, order := range [][]RecipePage{{pStrict, pRelaxed}, {pRelaxed, pStrict}} {
		gotIDs, gotScope, gotStage := mergeChunkPages(order)
		if gotScope != SearchScopeTitle || gotStage != SearchStageStrictTitle || len(gotIDs) != 2 || gotIDs[0] != "thit-bo-kho-braised" || gotIDs[1] != "thit-bo-kho" {
			t.Fatalf("strong phrase merge mismatch: got=%v (%q/%q) want=[thit-bo-kho-braised thit-bo-kho]", gotIDs, gotScope, gotStage)
		}
		if wantIDs := idsOf(pBoth); len(gotIDs) != len(wantIDs) || gotIDs[0] != wantIDs[0] || gotIDs[1] != wantIDs[1] {
			t.Fatalf("chunk merge != full query: got=%v want=%v", gotIDs, wantIDs)
		}
	}

	// Merging [A, B] and [B, A] must BOTH equal ref (12 strict items, zero relaxed false positives).
	for _, order := range [][]RecipePage{{pA, pB}, {pB, pA}} {
		gotIDs, gotScope, gotStage := mergeChunkPages(order)
		refIDs := idsOf(ref)
		if len(gotIDs) != len(refIDs) || gotScope != ref.MatchedScope || gotStage != ref.MatchStage {
			t.Fatalf("chunk merge mismatch: got=%d (%q/%q) want=%d (%q/%q)", len(gotIDs), gotScope, gotStage, len(refIDs), ref.MatchedScope, ref.MatchStage)
		}
		for i := range refIDs {
			if gotIDs[i] != refIDs[i] {
				t.Fatalf("order mismatch at %d: got %v want %v", i, gotIDs, refIDs)
			}
		}
	}

	// Differential chunking test across multiple chunk sizes & queries (all stages).
	queries := []string{"thit kho", "thịt kho", "ca kho", "canh kho qua", "thit bo kho", "nuoc dua", "toi", "khong-ton-tai-xyz"}
	scopes := []string{SearchScopeAuto, SearchScopeTitle, SearchScopeIngredient}
	for _, chunkSize := range []int{1, 5, 13, 20, 40, 42} {
		for _, q := range queries {
			for _, scope := range scopes {
				want, err := store.ListRecipes(ctx, RecipeFilter{Query: q, Scope: scope, IDs: allIDs, PageSize: 50})
				if err != nil {
					t.Fatal(err)
				}
				var chunkPages []RecipePage
				for start := 0; start < len(allIDs); start += chunkSize {
					end := start + chunkSize
					if end > len(allIDs) {
						end = len(allIDs)
					}
					p, err := store.ListRecipes(ctx, RecipeFilter{Query: q, Scope: scope, IDs: allIDs[start:end], PageSize: 50})
					if err != nil {
						t.Fatal(err)
					}
					chunkPages = append(chunkPages, p)
				}
				gotIDs, gotScope, gotStage := mergeChunkPages(chunkPages)
				wantIDs := idsOf(want)
				if len(gotIDs) != len(wantIDs) || gotScope != want.MatchedScope || gotStage != want.MatchStage {
					t.Fatalf("diff mismatch q=%q scope=%q chunk=%d: got=%v (%q/%q) want=%v (%q/%q)",
						q, scope, chunkSize, gotIDs, gotScope, gotStage, wantIDs, want.MatchedScope, want.MatchStage)
				}
				for i := range wantIDs {
					if gotIDs[i] != wantIDs[i] {
						t.Fatalf("diff order q=%q scope=%q chunk=%d at %d: got=%v want=%v",
							q, scope, chunkSize, i, gotIDs, wantIDs)
					}
				}
			}
		}
	}
}
