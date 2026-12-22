package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"comnhalacanh-backend/internal/auth"
	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/chat"
	"comnhalacanh-backend/internal/recommendation"
)

func setupTestServer(t *testing.T, chatClient chat.InferenceClient, ratePerMin int, accounts ...AuthService) http.Handler {
	t.Helper()
	seedPath := filepath.Join("..", "..", "data", "seed.json")
	ds, err := catalog.LoadDatasetFromFile(seedPath)
	if err != nil {
		t.Fatalf("LoadDatasetFromFile: %v", err)
	}
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	var accountService AuthService
	if len(accounts) > 0 {
		accountService = accounts[0]
	}
	return NewHandler(ServerConfig{
		Auth:       accountService,
		Store:      store,
		ChatClient: chatClient,
		RatePerMin: ratePerMin,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

type chatTestAccounts struct{ rateLimitAuthService }

func (chatTestAccounts) Me(_ context.Context, token string) (auth.User, error) {
	if token != "test-chat-access" {
		return auth.User{}, auth.ErrUnauthenticated
	}
	return auth.User{ID: "chat-user"}, nil
}

type failingChatClient struct {
	err error
}

func (f failingChatClient) Generate(_ context.Context, _ chat.InferenceInput) (chat.ModelReply, error) {
	return chat.ModelReply{}, f.err
}

func TestHTTPContracts_SuccessAndErrors(t *testing.T) {
	handler := setupTestServer(t, nil, 0, chatTestAccounts{})

	// 1. Health check + X-Request-Id header
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz = %d", rec.Code)
	}
	if rec.Header().Get("X-Request-Id") == "" {
		t.Fatalf("expected X-Request-Id header")
	}

	// 2. GET /v1/ingredients?q=dau%20phu
	req = httptest.NewRequest(http.MethodGet, "/v1/ingredients?q=dau%20phu", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/ingredients = %d", rec.Code)
	}
	var ingResp struct {
		Items []ingredientItemDTO `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ingResp); err != nil || len(ingResp.Items) < 2 {
		t.Fatalf("unexpected ingredients response: %s", rec.Body.String())
	}

	// 3. GET /v1/recipes/thit-kho-trung?servings=2
	req = httptest.NewRequest(http.MethodGet, "/v1/recipes/thit-kho-trung?servings=2", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/recipes/thit-kho-trung = %d: %s", rec.Code, rec.Body.String())
	}
	var detail recipeDetailDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if detail.SelectedServings != 2 || *detail.Ingredients[0].Quantity != 250 {
		t.Fatalf("expected 2 servings with 250 g pork belly, got %+v", detail)
	}

	// 4. GET /v1/recipes/missing -> 404 NOT_FOUND
	req = httptest.NewRequest(http.MethodGet, "/v1/recipes/does-not-exist", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
	var errEnv ErrorEnvelope
	_ = json.Unmarshal(rec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodeNotFound || errEnv.Error.RequestID == "" {
		t.Fatalf("unexpected 404 envelope: %+v", errEnv)
	}

	// 5. POST /v1/recommendations with invalid servings -> 400 INVALID_INPUT
	req = httptest.NewRequest(http.MethodPost, "/v1/recommendations", bytes.NewBufferString(`{"servings": 999}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for servings=999, got %d", rec.Code)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodeInvalidInput || errEnv.Error.FieldErrors["servings"] == "" {
		t.Fatalf("unexpected 400 envelope: %+v", errEnv)
	}

	// 6. POST /v1/recommendations success (4 servings vs 300 g pork)
	body := `{
		"servings": 4,
		"pantry": [
			{"ingredientId": "thit-ba-chi", "quantity": 300, "unit": "g"},
			{"ingredientId": "trung-ga", "quantity": 4, "unit": "qua"},
			{"ingredientId": "nuoc-dua", "quantity": 400, "unit": "ml"},
			{"ingredientId": "hanh-tim", "quantity": 2, "unit": "cu"},
			{"ingredientId": "nuoc-mam", "quantity": 2, "unit": "thia-canh"},
			{"ingredientId": "duong", "quantity": 1, "unit": "thia-canh"},
			{"ingredientId": "tieu"}
		]
	}`
	req = httptest.NewRequest(http.MethodPost, "/v1/recommendations", bytes.NewBufferString(body))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/recommendations = %d: %s", rec.Code, rec.Body.String())
	}
	var recResp recommendation.Response
	_ = json.Unmarshal(rec.Body.Bytes(), &recResp)
	if len(recResp.NeedMore) == 0 || recResp.NeedMore[0].Recipe.ID != "thit-kho-trung" {
		t.Fatalf("expected thit-kho-trung in needMore, got %+v", recResp.NeedMore)
	}
	foundPorkMissing200 := false
	for _, miss := range recResp.NeedMore[0].MissingItems {
		if miss.IngredientID == "thit-ba-chi" && miss.MissingQty != nil && *miss.MissingQty == 200 && miss.Unit == "g" {
			foundPorkMissing200 = true
		}
	}
	if !foundPorkMissing200 {
		t.Fatalf("expected thit-ba-chi missing 200 g, got %+v", recResp.NeedMore[0].MissingItems)
	}

	// 7. POST /v1/chat invalid empty message -> 400 INVALID_INPUT
	req = httptest.NewRequest(http.MethodPost, "/v1/chat", bytes.NewBufferString(`{"turnId":"t1","message":"   "}`))
	req.Header.Set("Authorization", "Bearer test-chat-access")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty chat message, got %d", rec.Code)
	}
}

func TestHTTPContracts_RecipeSearchScopeAndPagination(t *testing.T) {
	handler := setupTestServer(t, nil, 0)

	// Default scope=auto matches title for "thit kho" and returns matchedScope + matchStage + rankKey.
	req := httptest.NewRequest(http.MethodGet, "/v1/recipes?q=thit%20kho&sort=editorial&pageSize=20", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/recipes?q=thit+kho = %d: %s", rec.Code, rec.Body.String())
	}
	var p catalog.RecipePage
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode page: %v", err)
	}
	if p.MatchedScope != catalog.SearchScopeTitle || p.MatchStage != catalog.SearchStageStrictTitle || p.Total != 1 || p.Items[0].ID != "thit-kho-trung" || p.Items[0].RankKey == "" {
		t.Fatalf("unexpected thit kho page: %+v", p)
	}

	// Auto fallback to ingredient for "nuoc dua" (must exclude dau-hu whose summary contains "đưa cơm").
	req = httptest.NewRequest(http.MethodGet, "/v1/recipes?q=nuoc%20dua", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/recipes?q=nuoc+dua = %d: %s", rec.Code, rec.Body.String())
	}
	p = catalog.RecipePage{}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode page: %v", err)
	}
	if p.MatchedScope != catalog.SearchScopeIngredient || p.MatchStage != catalog.SearchStageStrictIngredient || p.Total != 1 || p.Items[0].ID != "thit-kho-trung" {
		t.Fatalf("unexpected nuoc dua page: %+v", p)
	}

	// Explicit scope=title for "nuoc dua" must return 0.
	req = httptest.NewRequest(http.MethodGet, "/v1/recipes?q=nuoc%20dua&scope=title", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/recipes?scope=title = %d", rec.Code)
	}
	p = catalog.RecipePage{}
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if p.Total != 0 || p.MatchedScope != "" || p.MatchStage != "" {
		t.Fatalf("expected empty title match for nuoc dua, got %+v", p)
	}

	// Invalid scope -> 400 INVALID_INPUT with fieldErrors.scope.
	req = httptest.NewRequest(http.MethodGet, "/v1/recipes?q=thit&scope=summary", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid scope, got %d", rec.Code)
	}
	var errEnv ErrorEnvelope
	_ = json.Unmarshal(rec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodeInvalidInput || errEnv.Error.FieldErrors["scope"] == "" {
		t.Fatalf("unexpected invalid scope envelope: %+v", errEnv)
	}
}

func TestHTTPContracts_RateLimitAndChatFailures(t *testing.T) {
	// Health endpoints must not be rate-limited or consume user quota.
	limited := setupTestServer(t, nil, 1)
	for i := 0; i < 3; i++ {
		for _, path := range []string{"/healthz", "/readyz"} {
			reqH := httptest.NewRequest(http.MethodGet, path, nil)
			reqH.RemoteAddr = "192.0.2.10:1234"
			recH := httptest.NewRecorder()
			limited.ServeHTTP(recH, reqH)
			if recH.Code != http.StatusOK {
				t.Fatalf("health probe %s attempt %d = %d, want 200", path, i+1, recH.Code)
			}
		}
	}

	// Rate limiting -> 429 RATE_LIMITED on API endpoints
	req1 := httptest.NewRequest(http.MethodGet, "/v1/ingredients?q=thit", nil)
	req1.RemoteAddr = "192.0.2.10:1234"
	rec1 := httptest.NewRecorder()
	limited.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("first request = %d", rec1.Code)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/v1/ingredients?q=thit", nil)
	req2.RemoteAddr = "192.0.2.10:1234"
	rec2 := httptest.NewRecorder()
	limited.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second request expected 429, got %d", rec2.Code)
	}
	var errEnv ErrorEnvelope
	_ = json.Unmarshal(rec2.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodeRateLimited || !errEnv.Error.Retryable {
		t.Fatalf("unexpected 429 envelope: %+v", errEnv)
	}

	// Chat timeout -> 504 TIMEOUT while recommendations remain healthy
	timeoutHandler := setupTestServer(t, failingChatClient{err: chat.ErrInferenceTimeout}, 0, chatTestAccounts{})
	reqT := httptest.NewRequest(http.MethodPost, "/v1/chat", bytes.NewBufferString(`{"turnId":"t1","message":"Hôm nay nấu gì?"}`))
	reqT.Header.Set("Authorization", "Bearer test-chat-access")
	recT := httptest.NewRecorder()
	timeoutHandler.ServeHTTP(recT, reqT)
	if recT.Code != http.StatusGatewayTimeout {
		t.Fatalf("expected 504, got %d", recT.Code)
	}
	_ = json.Unmarshal(recT.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodeTimeout || !errEnv.Error.Retryable {
		t.Fatalf("unexpected 504 envelope: %+v", errEnv)
	}

	// Chat unavailable via mock Qwen HTTP 503 -> 503 SERVICE_UNAVAILABLE while GET /v1/recipes still works
	qwenMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer qwenMock.Close()

	qwenClient := chat.NewQwenClient(qwenMock.URL, "", chat.DefaultQwenModel, 2*time.Second)
	downHandler := setupTestServer(t, qwenClient, 0, chatTestAccounts{})
	reqD := httptest.NewRequest(http.MethodPost, "/v1/chat", bytes.NewBufferString(`{"turnId":"t1","message":"Hôm nay nấu gì?"}`))
	reqD.Header.Set("Authorization", "Bearer test-chat-access")
	recD := httptest.NewRecorder()
	downHandler.ServeHTTP(recD, reqD)
	if recD.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", recD.Code)
	}

	reqCatalog := httptest.NewRequest(http.MethodGet, "/v1/recipes", nil)
	recCatalog := httptest.NewRecorder()
	downHandler.ServeHTTP(recCatalog, reqCatalog)
	if recCatalog.Code != http.StatusOK {
		t.Fatalf("catalog must keep working when chat model is down, got %d", recCatalog.Code)
	}
}

func TestReadyz_SuccessAndFailure(t *testing.T) {
	seedPath := filepath.Join("..", "..", "data", "seed.json")
	ds, err := catalog.LoadDatasetFromFile(seedPath)
	if err != nil {
		t.Fatalf("LoadDatasetFromFile: %v", err)
	}
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}

	okHandler := NewHandler(ServerConfig{
		Store:  store,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	reqOK := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	recOK := httptest.NewRecorder()
	okHandler.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("GET /readyz = %d, want 200", recOK.Code)
	}

	failHandler := NewHandler(ServerConfig{
		Store:  store,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		ReadyCheck: func(_ context.Context) error {
			return errors.New("db ping failed: postgres://user:secret@host/db")
		},
	})
	reqFail := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	recFail := httptest.NewRecorder()
	failHandler.ServeHTTP(recFail, reqFail)
	if recFail.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz when unready = %d, want 503", recFail.Code)
	}
	if bytes.Contains(recFail.Body.Bytes(), []byte("secret")) || bytes.Contains(recFail.Body.Bytes(), []byte("postgres://")) {
		t.Fatalf("/readyz must not leak internal details: %s", recFail.Body.String())
	}
}
