package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"comnhalacanh-backend/internal/chat"
)

// wantsEventStream reports whether the client opted in with Accept: text/event-stream.
func wantsEventStream(r *http.Request) bool {
	for _, v := range r.Header.Values("Accept") {
		for _, part := range strings.Split(v, ",") {
			mt, _, _ := strings.Cut(part, ";")
			if strings.EqualFold(strings.TrimSpace(mt), "text/event-stream") {
				return true
			}
		}
	}
	return false
}

// chatFailure maps a chat error to its HTTP status and error body. The JSON response
// and the SSE error event share it.
func chatFailure(err error) (int, ErrorBody) {
	switch {
	case errors.Is(err, chat.ErrInvalidChatInput):
		return http.StatusBadRequest, ErrorBody{Code: CodeInvalidInput, Message: "Nội dung câu hỏi hoặc tham số chưa hợp lệ (tối đa 500 ký tự, số phần từ 1 đến 50).", FieldErrors: map[string]string{"message": "Kiểm tra lại nội dung và số phần"}}
	case errors.Is(err, chat.ErrRecipeNotFound):
		return http.StatusNotFound, ErrorBody{Code: CodeNotFound, Message: "Công thức đang hỏi không còn tồn tại."}
	case errors.Is(err, chat.ErrRecipeAvoided):
		return http.StatusBadRequest, ErrorBody{Code: CodeInvalidInput, Message: "Công thức này chứa nguyên liệu bạn đã chọn tránh.", FieldErrors: map[string]string{"recipeId": "Chứa nguyên liệu trong danh sách tránh"}}
	case errors.Is(err, chat.ErrInferenceTimeout):
		return http.StatusGatewayTimeout, ErrorBody{Code: CodeTimeout, Message: "Bếp AI đang phản hồi chậm. Bạn vẫn có thể xem gợi ý món và dinh dưỡng, hoặc thử gửi lại.", Retryable: true}
	case errors.Is(err, chat.ErrInferenceUnavailable):
		return http.StatusServiceUnavailable, ErrorBody{Code: CodeServiceUnavailable, Message: "Bếp AI tạm gián đoạn. Bạn vẫn có thể tìm món, xem cách nấu và macro bình thường.", Retryable: true}
	default:
		return http.StatusInternalServerError, ErrorBody{Code: CodeUnknown, Message: "Không thể xử lý câu hỏi lúc này.", Retryable: true}
	}
}

func writeChatError(w http.ResponseWriter, r *http.Request, err error) {
	status, body := chatFailure(err)
	body.RequestID = RequestIDFromContext(r.Context())
	writeJSON(w, status, ErrorEnvelope{Error: body})
}

// chatStream answers an opted-in request with server-sent events. Failures before the
// first delta keep the JSON error response, so SSE headers are written lazily.
func (h *Handlers) chatStream(ctx context.Context, w http.ResponseWriter, r *http.Request, req chat.Request) {
	sse := &sseWriter{w: w, rc: http.NewResponseController(w)}
	resp, err := h.chat.ReplyStream(ctx, req, sse.delta)
	if sse.err != nil {
		return // the client has gone; nothing more is written
	}
	if err != nil {
		if !sse.started {
			writeChatError(w, r, err)
			return
		}
		_, body := chatFailure(err)
		body.RequestID = RequestIDFromContext(r.Context())
		_ = sse.event("error", ErrorEnvelope{Error: body})
		return
	}
	_ = sse.event("done", resp)
}

// sseWriter writes text/event-stream events and flushes each one immediately.
type sseWriter struct {
	w       http.ResponseWriter
	rc      *http.ResponseController
	started bool
	err     error // first write failure; later events are not written
}

func (s *sseWriter) delta(text string) error {
	return s.event("delta", struct {
		Text string `json:"text"`
	}{text})
}

func (s *sseWriter) event(name string, payload any) error {
	if s.err != nil {
		return s.err
	}
	data, err := json.Marshal(payload)
	if err != nil {
		s.err = err
		return err
	}
	if !s.started {
		hdr := s.w.Header()
		hdr.Set("Content-Type", "text/event-stream; charset=utf-8")
		hdr.Set("Cache-Control", "no-cache, no-store, no-transform")
		hdr.Set("X-Accel-Buffering", "no")
		s.w.WriteHeader(http.StatusOK)
		s.started = true
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, data); err != nil {
		s.err = err
		return err
	}
	if err := s.rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		s.err = err
		return err
	}
	return nil
}
