package chat

import (
	"strings"
	"testing"

	"comnhalacanh-backend/internal/recommendation"
)

func TestSearchPhrase(t *testing.T) {
	for msg, want := range map[string]string{
		"Hướng dẫn làm món ức gà chiên bơ tỏi": "ức gà chiên bơ tỏi",
		"cách làm bún mắm miền tây nhé":        "bún mắm miền tây",
		"cach lam bun mam mien tay":            "bun mam mien tay",
		"các món ăn làm từ ức gà":              "ức gà",
		"Nấu gì với ức gà?":                    "ức gà",
		"gợi ý món có tôm":                     "tôm",
		"món ngon từ đậu hũ cho 4 người":       "đậu hũ",
		"gợi ý món không có tôm":               "",
		"mình dị ứng tôm thì nấu món gì":       "",
		"một hai ba bốn năm sáu bảy tám chín":  "một hai ba bốn năm sáu bảy tám",
		"?!": "",
	} {
		if got := strings.Join(searchPhrase(msg), " "); got != want {
			t.Errorf("%q: got %q, want %q", msg, got, want)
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
