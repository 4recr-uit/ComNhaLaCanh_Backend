package chat

import (
	"strings"
	"testing"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/recommendation"
)

func TestParseFoodQuery(t *testing.T) {
	for msg, want := range map[string]string{
		"Hướng dẫn làm món ức gà chiên bơ tỏi": "ức gà chiên bơ tỏi",
		"cách làm bún mắm miền tây nhé":        "bún mắm miền tây",
		"cach lam bun mam mien tay":            "bun mam mien tay",
		"các món ăn làm từ ức gà":              "ức gà",
		"Nấu gì với ức gà?":                    "ức gà",
		"gợi ý món có tôm":                     "tôm",
		"món ngon từ đậu hũ cho 4 người":       "đậu hũ",
		"Túi muốn làm gà":                      "gà",
		"tui muốn ăn thịt lợn":                 "thịt lợn",
		"tôi muốn ăn thịt lợn":                 "thịt lợn",
		"mình thèm gà quá":                     "gà",
		"hôm nay ăn gà nha":                    "gà",
		"tui tính nấu bún bò cho bữa tối":      "bún bò",
		"có gà nè, làm gì ngon":                "gà",
		"tôi có 600g cá lăng trong tủ lạnh":    "cá lăng trong tủ lạnh",
		"gợi ý món không có tôm":               "",
		"mình dị ứng tôm thì nấu món gì":       "",
		"muốn ăn gì đó ngon":                   "",
		"hôm nay nấu gì":                       "",
		"tủ lạnh còn gì nấu được":              "",
		"ê nấu giùm tui món gì từ tôm coi":     "tôm",
		"?!": "",
	} {
		food := parseFoodQuery(msg)
		if got := strings.Join(food.full[food.lead:], " "); got != want {
			t.Errorf("%q: got %q, want %q", msg, got, want)
		}
	}
}

func TestWantedWords(t *testing.T) {
	for msg, want := range map[string]string{
		"Tự dưng thèm rau muống quá":             "tự dưng thèm rau muống quá",
		"tu dung them rau muong":                 "tu dung them rau muong",
		"gợi ý món gà không có hành":             "gợi ý món gà",
		"mình dị ứng tôm thì nấu món gì":         "mình thì nấu món gì",
		"không có lò nướng thì làm rau muống":    "thì làm rau muống",
		"không biết nấu rau muống":               "không biết nấu rau muống",
		"mẹ tôi bị tiểu đường nên ăn gì":         "mẹ tôi nên ăn gì",
		"nguoi tieu duong an gi":                 "nguoi an gi",
		"canh bi do":                             "canh bi do",
		"rau muống xào không bị đen thì làm sao": "rau muống xào không thì làm sao",
	} {
		if got := strings.Join(wantedWords(msg), " "); got != want {
			t.Errorf("%q: got %q, want %q", msg, got, want)
		}
	}
}

func TestFoodPhrases(t *testing.T) {
	ingredients := map[string]catalog.Ingredient{
		"a": {Name: "Rau muống"}, "b": {Name: "Rau"}, "c": {Name: "Thịt heo", Aliases: []string{"Thịt lợn"}},
	}
	for msg, want := range map[string]string{
		"chồng em khoái rau muống lắm": "rau muống lắm|rau muống|rau muống lắm|rau muống|rau",
		"nha con thit lon":             "thit lon",
		"hôm nay nấu gì":               "",
	} {
		if got := strings.Join(foodPhrases(strings.Fields(msg), ingredients), "|"); got != want {
			t.Errorf("%q: got %q, want %q", msg, got, want)
		}
	}
}

func TestPantryOnlyAnswersOpenQuestions(t *testing.T) {
	store, engine := newTestCatalogAndEngine(t)
	for msg, want := range map[string]bool{
		"hôm nay nấu gì":                         true,
		"muốn ăn gì đó ngon":                     true,
		"muốn nấu món gì đó từ đồ trong tủ lạnh": true,
		"tui muốn ăn thịt lợn":                   false,
		"Túi muốn làm gà":                        false,
		"Tự dưng thèm trứng quá":                 false,
		"dùng trứng nấu gì":                      false,
		"chào bạn":                               false,
		"chào bạn, hôm nay nấu gì":               true,
	} {
		client := &recordingClient{}
		_, err := NewService(store, engine, client).Reply(t.Context(), Request{
			Message: msg, Pantry: []recommendation.PantryItem{{IngredientID: "rau-muong"}},
		})
		if err != nil || len(client.inputs) != 1 {
			t.Fatalf("%q: %v", msg, err)
		}
		pantry := false
		for _, m := range client.inputs[0].CandidateMatches {
			pantry = pantry || strings.HasPrefix(m.Recipe.Title, "Rau muống")
		}
		if pantry != want {
			t.Errorf("%q: pantry dishes offered = %v, want %v", msg, pantry, want)
		}
	}
}

func TestPorkWordsAreInterchangeable(t *testing.T) {
	for in, want := range map[string]string{"thịt lợn kho": "thịt heo kho", "sườn heo": "sườn lợn", "gà": ""} {
		if got := regionalVariant(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// Dishes without an exact title must reach the model with similar recipes, not a canned reply.
func TestUnknownDishUsesSimilarRecipes(t *testing.T) {
	store, engine := newTestCatalogAndEngine(t)
	for _, tc := range []struct {
		msg     string
		avoided []string
		want    string // expected first candidate; "" means none
	}{
		{msg: "Cách làm thịt kho trứng miền tây", want: "thit-kho-trung"},
		{msg: "hướng dẫn làm món trứng chiên hành lá phô mai", want: "trung-chien-hanh"},
		{msg: "Cách làm canh rau ngót tôm khô", avoided: []string{"shrimp"}},
		{msg: "cách làm ức gà chiên bơ tỏi"},
	} {
		client := &recordingClient{}
		resp, err := NewService(store, engine, client).Reply(t.Context(), Request{
			Message: tc.msg, Taste: recommendation.TasteInput{Avoided: tc.avoided},
		})
		if err != nil || resp.Reply != "ok" || len(client.inputs) != 1 {
			t.Fatalf("%q: %+v %v, %d model calls", tc.msg, resp, err, len(client.inputs))
		}
		in := client.inputs[0]
		if in.FocusedRecipe != nil || resp.Calculation != nil {
			t.Errorf("%q: a similar recipe was treated as the requested one", tc.msg)
		}
		got := ""
		if len(in.CandidateMatches) > 0 {
			got = in.CandidateMatches[0].Recipe.ID
		}
		if got != tc.want {
			t.Errorf("%q: first candidate %q, want %q", tc.msg, got, tc.want)
		}
	}
}
