package chat

import (
	"context"
	"testing"

	"comnhalacanh-backend/internal/recommendation"
)

type fixedClient struct{ reply ModelReply }

func (c fixedClient) Generate(context.Context, InferenceInput) (ModelReply, error) {
	return c.reply, nil
}

func TestReplyLinksTheDishItTeaches(t *testing.T) {
	store, engine := newTestCatalogAndEngine(t)
	for _, tc := range []struct {
		name, reply string
		cited       []string
		avoided     []string
		want        []string
	}{
		{name: "not a candidate", reply: "Bếp hướng dẫn bạn làm món Đậu hũ sốt cà chua nhé.\n\nNguyên liệu:\n• Đậu hũ", want: []string{"dau-hu"}},
		{name: "taught dish comes first", reply: "Bạn thử thịt kho trứng nhé.\n1. Ướp thịt.\nHoặc Trứng chiên hành lá.", cited: []string{"trung-chien-hanh"}, want: []string{"thit-kho-trung", "trung-chien-hanh"}},
		{name: "already cited", reply: "Bạn thử Thịt kho trứng nhé.", cited: []string{"thit-kho-trung"}, want: []string{"thit-kho-trung"}},
		{name: "avoided ingredient", reply: "Bạn thử Canh rau ngót tôm nhé.", avoided: []string{"shrimp"}},
		{name: "invented dish", reply: "Bạn thử gà kho lá é nhé.\n1. Ướp gà."},
		{name: "only mentioned after the steps", reply: "Bạn thử gà kho lá é nhé.\n1. Ướp gà.\nĂn kèm Rau muống xào tỏi."},
		{name: "different accents", reply: "Bạn thử thịt khô trứng nhé."},
	} {
		client := fixedClient{ModelReply{ReplyText: tc.reply, ReferencedRecipeIDs: tc.cited}}
		resp, err := NewService(store, engine, client).Reply(t.Context(), Request{
			Message: "tối nay đổi vị", Taste: recommendation.TasteInput{Avoided: tc.avoided},
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		var got []string
		for _, card := range resp.Recipes {
			got = append(got, card.ID)
		}
		if len(got) != len(tc.want) {
			t.Errorf("%s: cards %v, want %v", tc.name, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s: cards %v, want %v", tc.name, got, tc.want)
			}
		}
	}
}
