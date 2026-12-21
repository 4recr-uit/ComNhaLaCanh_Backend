package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/recommendation"
	"comnhalacanh-backend/internal/testcatalog"
	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

func TestRecipeCategoryHTTPParityMemoryAndPostgres(t *testing.T) {
	for _, kind := range []string{"memory", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			fixture := testcatalog.Categories(t)
			ctx := context.Background()
			var store catalog.Store
			if kind == "memory" {
				mem, err := catalog.NewMemoryStore(fixture.Dataset)
				if err != nil {
					t.Fatal(err)
				}
				store = mem
			} else {
				pool := testdb.New(t)
				list, err := migrations.Embedded()
				if err != nil {
					t.Fatal(err)
				}
				if err = migrations.Apply(ctx, pool, list); err != nil {
					t.Fatal(err)
				}
				pg := catalog.NewPostgresStore(pool)
				if err = pg.UpsertDataset(ctx, fixture.Dataset); err != nil {
					t.Fatal(err)
				}
				// The existing category column remains the source value, not a lossy rewrite.
				var raw string
				if err = pool.QueryRow(ctx, "SELECT category FROM recipes WHERE id='category-water-spinach'").Scan(&raw); err != nil || raw != "mon_xao" {
					t.Fatalf("source changed: %s %v", raw, err)
				}
				// Keep a real account bookmark and revision while the catalog is normalized/reimported.
				const uid = "17bcb851-5007-43fd-82da-7ec077338b88"
				for _, sql := range []string{
					"INSERT INTO users(id,email,email_normalized,display_name) VALUES('" + uid + "','category@example.test','category@example.test','Category test')",
					"INSERT INTO notebook_sync_state(user_id,revision) VALUES('" + uid + "',1)",
					"INSERT INTO notebook_favorites(user_id,recipe_id) VALUES('" + uid + "','category-water-spinach')",
				} {
					if _, err = pool.Exec(ctx, sql); err != nil {
						t.Fatal(err)
					}
				}
				if err = pg.UpsertDataset(ctx, fixture.Dataset); err != nil {
					t.Fatal(err)
				}
				var bookmarks int
				var revision int
				if err = pool.QueryRow(ctx, "SELECT count(*) FROM notebook_favorites WHERE recipe_id='category-water-spinach'").Scan(&bookmarks); err != nil || bookmarks != 1 {
					t.Fatal("bookmark lost", bookmarks, err)
				}
				if err = pool.QueryRow(ctx, "SELECT revision FROM notebook_sync_state WHERE user_id=$1", uid).Scan(&revision); err != nil || revision != 1 {
					t.Fatal("bookmark revision changed", revision, err)
				}
				// A new store represents an API restart with the legacy source-only DB still intact.
				store = catalog.NewPostgresStore(pool)
			}
			handler := NewHandler(ServerConfig{Store: store, Auth: chatTestAccounts{}, RatePerMin: 100000, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
			request := func(method, path, body string) *httptest.ResponseRecorder {
				t.Helper()
				req := httptest.NewRequest(method, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer test-chat-access")
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, req)
				if w.Code != http.StatusOK {
					t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
				}
				return w
			}
			for _, category := range []string{"all", "main", "soup", "vegetable", "other"} {
				expected := map[string]bool{}
				for id, group := range fixture.Expected {
					if category == "all" || category == group {
						expected[id] = true
					}
				}
				seen := map[string]bool{}
				cursor := ""
				for pass := 0; pass < 100; pass++ {
					params := url.Values{"category": {category}, "pageSize": {"2"}, "cursor": {cursor}}
					w := request("GET", "/v1/recipes?"+params.Encode(), "")
					var page catalog.RecipePage
					if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
						t.Fatal(err)
					}
					if page.Total != len(expected) {
						t.Fatalf("%s total=%d want=%d", category, page.Total, len(expected))
					}
					for _, item := range page.Items {
						if !expected[item.ID] || seen[item.ID] || item.Category != fixture.Expected[item.ID] {
							t.Fatalf("wrong/repeated item: %+v", item)
						}
						seen[item.ID] = true
					}
					if page.NextCursor == "" {
						break
					}
					cursor = page.NextCursor
				}
				if len(seen) != len(expected) {
					t.Fatalf("%s pagination lost IDs: got %d want %d", category, len(seen), len(expected))
				}
				if category != "all" {
					w := request("POST", "/v1/recommendations", fmt.Sprintf(`{"servings":2,"pantry":[],"category":%q}`, category))
					var response recommendation.Response
					if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
						t.Fatal(err)
					}
					if len(response.GeneralSuggestions) == 0 {
						t.Fatal("empty category recommendations", category)
					}
					for _, rec := range response.GeneralSuggestions {
						if rec.Category != category {
							t.Fatal("recommendation category mismatch", rec)
						}
					}
				}
			}
			for id, expected := range fixture.Expected {
				w := request("GET", "/v1/recipes/"+id, "")
				var detail recipeDetailDTO
				if err := json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
					t.Fatal(err)
				}
				if detail.ID != id || detail.Category != expected {
					t.Fatalf("detail differs from list: %+v", detail)
				}
				if source := fixture.Sources[id]; source != "main" && source != "soup" && source != "vegetable" && detail.SourceCategory != source {
					t.Fatalf("source not preserved: %+v", detail)
				}
			}
			w := request("GET", "/v1/recipes?category=soup&pageSize=1", "")
			var first catalog.RecipePage
			_ = json.Unmarshal(w.Body.Bytes(), &first)
			bad := httptest.NewRecorder()
			handler.ServeHTTP(bad, httptest.NewRequest("GET", "/v1/recipes?category=vegetable&cursor="+url.QueryEscape(first.NextCursor), nil))
			if bad.Code != 400 {
				t.Fatal("old category cursor was reused", bad.Code)
			}
			w = request("GET", "/v1/recipes?category=soup&q=Canh&maxMinutes=20&ids=category-production-soup,category-production-squid", "")
			var combined catalog.RecipePage
			_ = json.Unmarshal(w.Body.Bytes(), &combined)
			if combined.Total != 1 || combined.Items[0].ID != "category-production-soup" {
				t.Fatal("combined filters mismatch", w.Body.String())
			}
			w = request("POST", "/v1/chat", `{"turnId":"category-chat","message":"Món này cần nguyên liệu gì?","recipeId":"category-production-soup","servings":2}`)
			var chat struct {
				Recipes []catalog.RecipeSummary `json:"recipes"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &chat)
			if len(chat.Recipes) != 1 || chat.Recipes[0].Category != "soup" || chat.Recipes[0].SourceCategory != "mon_canh" {
				t.Fatal("chat card category mismatch", w.Body.String())
			}
		})
	}
}
