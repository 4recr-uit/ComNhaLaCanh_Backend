package httpapi

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/chat"
	"comnhalacanh-backend/internal/textnorm"
)

// TestRun014Chat uses a loopback-only notebook gateway started by the offline
// verifier. No production URL, account, or credentials are needed.
func TestRun014Chat(t *testing.T) {
	path := os.Getenv("RUN014_SEED_GZ")
	if path == "" {
		t.Skip("optional full-catalog integration test")
	}
	var port uint16
	if _, err := fmt.Sscan(os.Getenv("RUN014_TEST_PORT"), &port); err != nil || port == 0 {
		t.Fatal("invalid loopback port")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	var ds catalog.Dataset
	if err = json.NewDecoder(z).Decode(&ds); err != nil {
		t.Fatal(err)
	}
	if len(ds.Recipes) != 14984 {
		t.Fatal("wrong dataset")
	}
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatal(err)
	}
	client := chat.NewQwenClient(fmt.Sprintf("http://127.0.0.1:%d", port), "loopback-test-only", "", 4*time.Second)
	handler := NewHandler(ServerConfig{Auth: chatTestAccounts{}, Store: store, ChatClient: client, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), RatePerMin: 2000})
	run := func(q, id string, servings int) chat.Response {
		t.Helper()
		b, _ := json.Marshal(chat.Request{TurnID: "offline", Message: q, RecipeID: id, Servings: servings})
		req := httptest.NewRequest(http.MethodPost, "/v1/chat", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer test-chat-access")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		var got chat.Response
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatalf("%q %d %s", q, w.Code, w.Body.String())
		}
		return got
	}
	const soup = "rec-093374d5e93a"
	for _, q := range []string{"Hướng dẫn cách nấu súp gà kiểu Ý", "cach nau sup ga kieu y", "Súp gà kiểu Ý"} {
		got := run(q, "", 8)
		if got.Calculation == nil || got.Calculation.RecipeID != soup || len(got.Recipes) != 1 || got.Recipes[0].ID != soup || strings.Count(got.Reply, "Bước ") != 4 || !strings.Contains(got.Reply, "Làm nóng nồi áp suất") {
			t.Fatal(got)
		}
	}
	if got := run("Bước 2 làm gì?", soup, 8); !strings.Contains(got.Reply, "Bước 2.") || strings.Contains(got.Reply, "Bước 1.") {
		t.Fatal(got)
	}
	if got := run("Đổi sang mực xào tỏi", soup, 2); got.Calculation == nil || got.Calculation.RecipeID != "rec-d784a6fcca08" || !strings.Contains(got.Reply, "Bước 1.") {
		t.Fatal(got)
	}
	if got := run("Cháo khoai môn", "", 2); got.Calculation != nil || len(got.Recipes) < 2 {
		t.Fatal(got)
	}
	if got := run("Cách nấu súp gà trên sao Hỏa", "", 2); got.Calculation != nil || len(got.Recipes) > 0 {
		t.Fatal(got)
	}
	if got := run("Hôm nay nấu gì?", "", 2); !strings.Contains(got.Reply, "Tủ lạnh") {
		t.Fatal(got)
	}
	idx, _, err := catalog.ChatData(t.Context(), store)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"name", "id"} {
		var elapsed []time.Duration
		for n := 0; n < len(ds.Recipes) && len(elapsed) < 100; n++ {
			r := ds.Recipes[(n*137)%len(ds.Recipes)]
			if len(idx.ByTitle(textnorm.Normalize(catalog.TitleWords(r.Title)))) != 1 {
				continue
			}
			q, id := "Cách nấu "+r.Title, ""
			if mode == "id" {
				q, id = "Cách làm", r.ID
			}
			start := time.Now()
			got := run(q, id, r.DefaultServings)
			elapsed = append(elapsed, time.Since(start))
			if got.Calculation == nil || got.Calculation.RecipeID != r.ID || len(got.Recipes) != 1 || got.Recipes[0].ID != r.ID || !strings.Contains(got.Reply, "Bước 1.") {
				t.Fatalf("%q want %s got %+v", q, r.ID, got)
			}
		}
		if len(elapsed) != 100 {
			t.Fatal("short sample")
		}
		sort.Slice(elapsed, func(i, j int) bool { return elapsed[i] < elapsed[j] })
		t.Logf("%s n=100 p50=%v p95=%v max=%v", mode, elapsed[49], elapsed[94], elapsed[99])
	}
}
