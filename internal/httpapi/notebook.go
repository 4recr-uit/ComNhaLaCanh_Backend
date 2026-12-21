package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"comnhalacanh-backend/internal/auth"
	"comnhalacanh-backend/internal/notebook"
)

func mountNotebook(mux *http.ServeMux, accounts AuthService, store notebook.Store) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		if accounts == nil || store == nil {
			writeError(w, r, 503, CodeServiceUnavailable, "Đồng bộ Sổ tay tạm thời chưa khả dụng.", nil, true)
			return
		}
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			authError(w, r, auth.ErrUnauthenticated)
			return
		}
		user, err := accounts.Me(r.Context(), parts[1])
		if err != nil {
			authError(w, r, err)
			return
		}
		if r.Method == http.MethodGet {
			result, err := store.Read(r.Context(), user.ID)
			if err != nil {
				writeError(w, r, 503, CodeServiceUnavailable, "Chưa thể tải Sổ tay. Hãy thử lại.", nil, true)
				return
			}
			writeJSON(w, 200, result)
			return
		}
		// Pointers distinguish false/zero from a missing or null required field.
		var body struct {
			OperationID  string `json:"operationId"`
			RecipeID     string `json:"recipeId"`
			Saved        *bool  `json:"saved"`
			BaseRevision *int64 `json:"baseRevision"`
		}
		if !readAuthJSON(w, r, &body) {
			return
		}
		if body.Saved == nil || body.BaseRevision == nil {
			writeError(w, r, 400, CodeInvalidInput, "Thao tác Sổ tay không hợp lệ.", nil, false)
			return
		}
		mutation := notebook.Mutation{OperationID: body.OperationID, RecipeID: body.RecipeID, Saved: *body.Saved, BaseRevision: *body.BaseRevision}
		if !mutation.Valid() {
			writeError(w, r, 400, CodeInvalidInput, "Thao tác Sổ tay không hợp lệ.", nil, false)
			return
		}
		result, err := store.Apply(r.Context(), user.ID, mutation)
		switch {
		case errors.Is(err, notebook.ErrConflict):
			writeJSON(w, 409, struct {
				Error   ErrorBody         `json:"error"`
				Current notebook.Snapshot `json:"current"`
			}{Error: ErrorBody{Code: CodeConflict, Message: "Sổ tay đã thay đổi trên thiết bị khác.", Retryable: true, RequestID: RequestIDFromContext(r.Context())}, Current: result})
		case errors.Is(err, notebook.ErrLimit):
			writeError(w, r, 422, CodeInvalidInput, "Sổ tay đã đạt giới hạn 5000 món. Hãy bỏ lưu một số món.", nil, false)
		case errors.Is(err, notebook.ErrInvalid):
			writeError(w, r, 400, CodeInvalidInput, "Thao tác Sổ tay không hợp lệ.", nil, false)
		case err != nil:
			writeError(w, r, 503, CodeServiceUnavailable, "Chưa thể đồng bộ Sổ tay. Hãy thử lại.", nil, true)
		default:
			writeJSON(w, 200, result)
		}
	}
	mux.HandleFunc("GET /v1/me/favorites", handler)
	mux.HandleFunc("POST /v1/me/favorites", handler)
}
