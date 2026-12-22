package catalog

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"golang.org/x/text/unicode/norm"
)

func TestDeriveAvoidTags(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		aliases []string
		want    []string
	}{
		// shrimp
		{name: "tom", input: "Tôm", want: []string{"shrimp"}},
		{name: "tom tuoi", input: "Tôm tươi", want: []string{"shrimp"}},
		{name: "tom kho", input: "Tôm khô", want: []string{"shrimp"}},
		{name: "mam tom", input: "Mắm tôm", want: []string{"shrimp"}},
		{name: "mam ruoc Hue", input: "Mắm ruốc Huế", want: []string{"shrimp"}},
		{name: "tep kho", input: "Tép khô", want: []string{"shrimp"}},
		{name: "tep", input: "Tép", want: []string{"shrimp"}},
		{name: "banh phong tom", input: "Bánh phồng tôm", want: []string{"shrimp"}},
		{name: "mi tom", input: "Mì tôm", want: []string{"shrimp"}},
		{name: "ruoc kho", input: "Ruốc khô", want: []string{"shrimp"}},
		{name: "ruoc tep", input: "Ruốc tép", want: []string{"shrimp"}},
		{name: "tom va thit xay", input: "Tôm và thịt xay", want: []string{"shrimp"}},
		{name: "banh trang slash phong tom", input: "Bánh tráng/ phồng tôm", want: []string{"shrimp"}},
		{name: "cha lua slash banh tom chien", input: "Chả lụa/ nem chua/ bánh tôm chiên", want: []string{"shrimp"}},

		// peanut
		{name: "dau phong rang", input: "Đậu phộng rang", want: []string{"peanut"}},
		{name: "bo lac", input: "Bơ lạc", want: []string{"peanut"}},
		{name: "lac rang", input: "Lạc rang", want: []string{"peanut"}},
		{name: "dau phung rang", input: "Đậu phụng rang", want: []string{"peanut"}},
		{name: "me rang slash dau phong rang", input: "Mè rang/ đậu phộng rang", want: []string{"peanut"}},
		{name: "toi slash chanh slash ot slash vung slash lac slash rau kinh gioi", input: "Tỏi/ chanh/ ớt/ vừng/ lạc/ rau kinh giới", want: []string{"peanut"}},
		{name: "day lac slash lac rang", input: "Dây lạc/ lạc rang", want: []string{"peanut"}},

		// mushroom
		{name: "nam rom", input: "Nấm rơm", want: []string{"mushroom"}},
		{name: "moc nhi kho", input: "Mộc nhĩ khô", want: []string{"mushroom"}},
		{name: "nam tuyet", input: "Nấm tuyết", want: []string{"mushroom"}},
		{name: "hat nem nam huong", input: "Hạt nêm nấm hương", want: []string{"mushroom"}},
		{name: "dau truffle", input: "Dầu truffle", want: []string{"mushroom"}},
		{name: "nam mai tuyet nhi", input: "Nấm mai tuyết nhĩ", want: []string{"mushroom"}},
		{name: "ngan nhi", input: "Ngân nhĩ", want: []string{"mushroom"}},
		{name: "dong co", input: "Đông cô khô", want: []string{"mushroom"}},
		{name: "linh chi", input: "Linh chi", want: []string{"mushroom"}},
		{name: "shiitake", input: "Shiitake", want: []string{"mushroom"}},
		{name: "enoki", input: "Nấm enoki", want: []string{"mushroom"}},

		// none
		{name: "toi tep", input: "Tép tỏi", want: nil},
		{name: "tep toi", input: "Tỏi tép", want: nil},
		{name: "lac xa", input: "Lạc xá", want: nil},
		{name: "hanh tep", input: "Hành tép", want: nil},
		{name: "ruoc ga cay or cha bong ga cay", input: "Ruốc gà cay hoặc chà bông gà cay", want: nil},
		{name: "ruoc bong", input: "Ruốc bông", want: nil},
		{name: "oc ruoc", input: "Ốc ruốc", want: nil},
		{name: "tom chay", input: "Tôm chay", want: nil},
		{name: "banh phong tom chay", input: "Bánh phồng tôm chay", want: nil},
		{name: "mam ruoc chay", input: "Mắm ruốc chay", want: nil},
		{name: "ca lac", input: "Cá lạc", want: nil},
		{name: "day lac slash day chuoi", input: "Dây lạc/ dây chuối", want: nil},
		{name: "nam men instant", input: "Nấm men instant", want: nil},
		{name: "nam kefir", input: "Nấm Kefir", want: nil},
		{name: "thit bo", input: "Thịt bò", want: nil},
		{name: "rau thom", input: "Rau thơm", want: nil},
		{name: "empty", input: "", want: nil},

		// mixed
		{name: "tom chay slash tom kho", input: "Tôm chay/ tôm khô", want: []string{"shrimp"}},
		{name: "tep toi comma tep kho", input: "Tép tỏi, tép khô", want: []string{"shrimp"}},
		{name: "dau phong comma nam huong", input: "Đậu phộng, nấm hương", want: []string{"peanut", "mushroom"}},
		{name: "ruoc nam", input: "Ruốc nấm", want: []string{"mushroom"}},
		{name: "tom plus lac plus nam", input: "Tôm + lạc + nấm", want: []string{"shrimp", "peanut", "mushroom"}},
		{name: "tom in parentheses", input: "Bánh (tôm) chiên", want: []string{"shrimp"}},
		{name: "tom after dash", input: "Chả - tôm", want: []string{"shrimp"}},
		{name: "hoac splits segments", input: "Tép tỏi hoặc tôm", want: []string{"shrimp"}},

		// alias-only and accent handling
		{name: "alias only", input: "Hạt nêm", aliases: []string{"Nấm hương"}, want: []string{"mushroom"}},
		{name: "decomposed tom", input: norm.NFD.String("Tôm"), want: []string{"shrimp"}},
		{name: "uppercase TOM", input: "TÔM KHÔ", want: []string{"shrimp"}},
		{name: "unaccented tom", input: "tom", want: nil},
		{name: "unaccented lac", input: "lac rang", want: nil},
		{name: "unaccented nam", input: "nam rom", want: nil},
		{name: "substring no match", input: "Tomato", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := deriveAvoidTags(tt.input, tt.aliases)
			if len(got) == 0 && len(tt.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("deriveAvoidTags(%q, %q) = %v, want %v", tt.input, tt.aliases, got, tt.want)
			}
		})
	}
}

func TestRecipeTitleAvoidTags(t *testing.T) {
	tests := []struct {
		title string
		want  []string
	}{
		// shrimp
		{title: "Salad tôm bơ", want: []string{"shrimp"}},
		{title: "Gỏi rau má trộn mắm tôm", want: []string{"shrimp"}},
		{title: "Canh bề bề (canh tôm tít)", want: []string{"shrimp"}},
		{title: "Mắm ruốc xào sả", want: []string{"shrimp"}},
		// peanut
		{title: "Bánh quy đậu phộng", want: []string{"peanut"}},
		// mushroom
		{title: "Nấm chiên bột", want: []string{"mushroom"}},
		{title: "Ruốc nấm chay", want: []string{"mushroom"}},
		// none
		{title: "Bún đậu mắm tôm chay", want: nil},
		{title: "Mắm ruốc xào thịt chay từ đậu hũ", want: nil},
		{title: "Chà bông (ruốc) thịt bò", want: nil},
		{title: "Ruốc cá nục", want: nil},
		{title: "Bánh bông lan sốt ruốc", want: nil},
		{title: "Ốc ruốc xào sả ớt", want: nil},
		{title: "Lạc xá", want: nil},
		{title: "Cá lạc nấu canh chua", want: nil},
		{title: "Tép tỏi ngâm", want: nil},
		{title: "Socola truffle hoa hồng", want: nil},
		{title: "Sữa chua từ nấm sữa Kefir", want: nil},
		{title: "Bánh khoai tây hình nấm", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			got := RecipeTitleAvoidTags(tt.title)
			if len(got) == 0 && len(tt.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("RecipeTitleAvoidTags(%q) = %v, want %v", tt.title, got, tt.want)
			}
		})
	}
}

func TestWithDerivedAvoidTagsUnionsAndPreservesStored(t *testing.T) {
	stored := []string{"mushroom"}
	ing := withDerivedAvoidTags(Ingredient{Name: "Đậu phộng rang", Aliases: []string{"Lạc"}, AvoidTags: stored})
	if want := []string{"mushroom", "peanut"}; !reflect.DeepEqual(ing.AvoidTags, want) {
		t.Fatalf("AvoidTags = %v, want %v", ing.AvoidTags, want)
	}
	if !reflect.DeepEqual(stored, []string{"mushroom"}) || cap(stored) != 1 {
		t.Fatalf("stored slice modified: %v", stored)
	}

	dup := withDerivedAvoidTags(Ingredient{Name: "Tôm khô", AvoidTags: []string{"Shrimp", "shrimp", "peanut"}})
	if want := []string{"Shrimp", "peanut"}; !reflect.DeepEqual(dup.AvoidTags, want) {
		t.Fatalf("deduplicated AvoidTags = %v, want %v", dup.AvoidTags, want)
	}

	none := withDerivedAvoidTags(Ingredient{Name: "Thịt bò"})
	if len(none.AvoidTags) != 0 {
		t.Fatalf("expected no tags, got %v", none.AvoidTags)
	}
}

func TestMemoryStoreDerivesAvoidTagsWithoutMutatingDataset(t *testing.T) {
	ds := Dataset{
		Ingredients: []Ingredient{
			{ID: "tom-kho", Name: "Tôm khô", Aliases: []string{"Tôm sấy"}, State: "raw", DefaultUnit: "g", SupportedUnits: []string{"g"}},
			{ID: "dau-phong", Name: "Đậu phộng rang", State: "raw", DefaultUnit: "g", SupportedUnits: []string{"g"}, AvoidTags: []string{"mushroom"}},
			{ID: "thit-bo", Name: "Thịt bò", State: "raw", DefaultUnit: "g", SupportedUnits: []string{"g"}},
		},
		Recipes: []Recipe{
			{ID: "r1", Title: "Món thử", DefaultServings: 2, Source: "test", Ingredients: []RecipeIngredient{
				{IngredientID: "tom-kho", DisplayName: "Tôm khô", Role: RoleMain},
			}, Steps: []CookingStep{{ID: "r1-s1", Order: 1, Instruction: "Xào tôm."}}},
		},
	}
	original := slices.Clone(ds.Ingredients)
	for i := range original {
		original[i].Aliases = slices.Clone(original[i].Aliases)
	}

	store, err := NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	for i := range ds.Ingredients {
		if !reflect.DeepEqual(ds.Ingredients[i].AvoidTags, original[i].AvoidTags) {
			t.Fatalf("caller dataset AvoidTags mutated for %s: %v", ds.Ingredients[i].ID, ds.Ingredients[i].AvoidTags)
		}
		if !reflect.DeepEqual(ds.Ingredients[i].Aliases, original[i].Aliases) {
			t.Fatalf("caller dataset Aliases mutated for %s", ds.Ingredients[i].ID)
		}
	}

	got, err := store.GetIngredientsByIDs(context.Background(), []string{"tom-kho", "dau-phong", "thit-bo"})
	if err != nil {
		t.Fatalf("GetIngredientsByIDs: %v", err)
	}
	if want := []string{"shrimp"}; !reflect.DeepEqual(got["tom-kho"].AvoidTags, want) {
		t.Fatalf("tom-kho AvoidTags = %v, want %v", got["tom-kho"].AvoidTags, want)
	}
	if want := []string{"mushroom", "peanut"}; !reflect.DeepEqual(got["dau-phong"].AvoidTags, want) {
		t.Fatalf("dau-phong AvoidTags = %v, want %v", got["dau-phong"].AvoidTags, want)
	}
	if len(got["thit-bo"].AvoidTags) != 0 {
		t.Fatalf("thit-bo AvoidTags = %v, want none", got["thit-bo"].AvoidTags)
	}

	_, ingMap, err := MatchData(context.Background(), store)
	if err != nil {
		t.Fatalf("MatchData: %v", err)
	}
	if want := []string{"shrimp"}; !reflect.DeepEqual(ingMap["tom-kho"].AvoidTags, want) {
		t.Fatalf("MatchData tom-kho AvoidTags = %v, want %v", ingMap["tom-kho"].AvoidTags, want)
	}
	_, chatMap, err := ChatData(context.Background(), store)
	if err != nil {
		t.Fatalf("ChatData: %v", err)
	}
	if want := []string{"shrimp"}; !reflect.DeepEqual(chatMap["tom-kho"].AvoidTags, want) {
		t.Fatalf("ChatData tom-kho AvoidTags = %v, want %v", chatMap["tom-kho"].AvoidTags, want)
	}

	found, err := store.SearchIngredients(context.Background(), "tom", 20)
	if err != nil {
		t.Fatalf("SearchIngredients: %v", err)
	}
	if len(found) == 0 || !reflect.DeepEqual(found[0].AvoidTags, []string{"shrimp"}) {
		t.Fatalf("SearchIngredients result not enriched: %+v", found)
	}
}
