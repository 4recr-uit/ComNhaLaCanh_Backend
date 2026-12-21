package chat

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/recommendation"
	"golang.org/x/text/unicode/norm"
)

type recordingClient struct{ inputs []InferenceInput }

func (r *recordingClient) Generate(_ context.Context, in InferenceInput) (ModelReply, error) {
	r.inputs = append(r.inputs, in)
	return ModelReply{ReplyText: "ok"}, nil
}

func TestResolveRecipe(t *testing.T) {
	store, engine := newTestCatalogAndEngine(t)
	rec, err := store.GetRecipe(t.Context(), "rau-muong")
	if err != nil {
		t.Fatal(err)
	}
	rec.Title = "Rau muống xào tỏi kiểu Ý"
	rec.ID = "test-variant"
	ds, err := catalog.LoadDatasetFromFile("../../data/seed.json")
	if err != nil {
		t.Fatal(err)
	}
	ds.Recipes = append(ds.Recipes, rec)
	if err = store.UpsertDataset(t.Context(), ds); err != nil {
		t.Fatal(err)
	}
	client := &recordingClient{}
	svc := NewService(store, engine, client)
	for _, tc := range []struct {
		req Request
		id  string
	}{
		{Request{Message: "Hướng dẫn cách nấu rau muống xào tỏi kiểu Ý?"}, rec.ID},
		{Request{Message: "RAU MUONG XAO TOI KIEU Y", Pantry: []recommendation.PantryItem{{IngredientID: "trung-ga"}}}, rec.ID},
		{Request{Message: norm.NFD.String("Chỉ mình cách làm rau muống xào tỏi!")}, "rau-muong"},
		{Request{Message: "Đổi sang thịt kho trứng", RecipeID: rec.ID}, "thit-kho-trung"},
		{Request{Message: "Bước 2 làm gì?", History: []HistoryTurn{{Role: "user", Content: "Công thức rau muống xào tỏi"}, {Role: "assistant", Content: "Thịt kho trứng"}}}, "rau-muong"},
		{Request{Message: "Rau muống xào tỏi cần những gì?"}, "rau-muong"},
		{Request{Message: "Nguyên liệu của món thịt kho trứng cho 4 người"}, "thit-kho-trung"},
	} {
		resp, err := svc.Reply(t.Context(), tc.req)
		if err != nil || resp.Calculation == nil || resp.Calculation.RecipeID != tc.id || len(resp.Recipes) != 1 || resp.Recipes[0].ID != tc.id {
			t.Fatalf("%q: %+v %v", tc.req.Message, resp, err)
		}
		last := client.inputs[len(client.inputs)-1]
		if last.FocusedRecipe == nil || last.FocusedRecipe.ID != tc.id || len(last.CandidateMatches) != 0 {
			t.Fatalf("bad context for %q", tc.req.Message)
		}
	}
	if client.inputs[len(client.inputs)-1].Servings != 4 {
		t.Fatal("lost explicit servings")
	}
	_, err = svc.Reply(t.Context(), Request{Message: "Cách làm canh rau ngót tôm", Taste: recommendation.TasteInput{Avoided: []string{"shrimp"}}})
	if !errors.Is(err, ErrRecipeAvoided) {
		t.Fatalf("avoid filter %v", err)
	}
	_, err = svc.Reply(t.Context(), Request{Message: "rau muong xao toi", RecipeID: "invalid-id"})
	if !errors.Is(err, ErrRecipeNotFound) {
		t.Fatalf("invalid id %v", err)
	}
	got, err := svc.Reply(t.Context(), Request{Message: "Cách làm rau muống xào tỏi sao hỏa", RecipeID: rec.ID})
	if err != nil || got.Calculation != nil || len(got.Recipes) > 0 {
		t.Fatalf("invented variant %+v", got)
	}
}

func TestAmbiguousRecipesAndRefresh(t *testing.T) {
	s, e := newTestCatalogAndEngine(t)
	c := &recordingClient{}
	svc := NewService(s, e, c)
	req := Request{Message: "Cách làm thịt kho trứng"}
	if _, err := svc.Reply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	ds, err := catalog.LoadDatasetFromFile("../../data/seed.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.GetRecipe(t.Context(), "thit-kho-trung")
	if err != nil {
		t.Fatal(err)
	}
	r.ID = "second-recipe"
	ds.Recipes = append(ds.Recipes, r)
	if err = s.UpsertDataset(t.Context(), ds); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Reply(t.Context(), req)
	if err != nil || len(got.Recipes) != 2 || got.Calculation != nil || len(c.inputs) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	req.RecipeID = r.ID
	got, err = svc.Reply(t.Context(), req)
	if err != nil || got.Calculation == nil || got.Calculation.RecipeID != r.ID {
		t.Fatalf("explicit choice lost: %+v %v", got, err)
	}
}

func TestChatThroughQwenContract(t *testing.T) {
	s, e := newTestCatalogAndEngine(t)
	for _, id := range []string{"rau-muong", "thit-kho-trung"} {
		t.Run(id, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body chatCompletionReq
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) < 3 {
					t.Error("bad request")
					return
				}
				_, raw, _ := strings.Cut(body.Messages[1].Content, "\n")
				var selected struct {
					FocusedRecipe struct{ ID string }
					GoCalculation CalculationSummary
				}
				if err := json.Unmarshal([]byte(raw), &selected); err != nil || selected.FocusedRecipe.ID != "rau-muong" || selected.GoCalculation.RecipeID != "rau-muong" {
					t.Errorf("bad focus: %s", raw)
				}
				content, _ := json.Marshal(ModelReply{ReplyText: "test", ReferencedRecipeIDs: []string{id}})
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(content)}}}})
			}))
			defer server.Close()
			svc := NewService(s, e, NewQwenClient(server.URL, "", "", 0))
			got, err := svc.Reply(t.Context(), Request{Message: "Cach lam rau muong xao toi"})
			if id == "rau-muong" && (err != nil || got.Reply != "test") {
				t.Fatalf("%+v %v", got, err)
			}
			if id != "rau-muong" && !errors.Is(err, ErrInferenceUnavailable) {
				t.Fatal("accepted unrelated source")
			}
		})
	}
}

func TestOutageCardAndLongHistory(t *testing.T) {
	s, e := newTestCatalogAndEngine(t)
	req := Request{Message: "Cách làm rau muống xào tỏi", History: []HistoryTurn{{Role: "assistant", Content: strings.Repeat("ớ", 3500)}}}
	c := &recordingClient{}
	if _, err := NewService(s, e, c).Reply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if len([]rune(c.inputs[0].History[0].Content)) != 3000 || len([]rune(req.History[0].Content)) != 3500 {
		t.Fatal("history limit or mutation")
	}
	down := NewService(s, e, &mockClient{err: ErrInferenceUnavailable})
	got, err := down.Reply(t.Context(), req)
	if err != nil || len(got.Recipes) != 1 || got.Recipes[0].ID != "rau-muong" || got.Calculation != nil || !strings.Contains(got.Reply, "gián đoạn") {
		t.Fatalf("%+v %v", got, err)
	}
	req.Message = "Tôi dị ứng, món này an toàn không?"
	req.RecipeID = "rau-muong"
	if _, err := down.Reply(t.Context(), req); !errors.Is(err, ErrInferenceUnavailable) {
		t.Fatalf("unsafe fallback %v", err)
	}
}
