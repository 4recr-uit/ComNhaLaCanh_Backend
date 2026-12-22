package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"comnhalacanh-backend/internal/chat"
)

const streamChatBody = `{"turnId":"s1","message":"Hôm nay nấu gì?"}`

// streamChatClient emits fixed deltas; if gate is set it waits on gate after the first delta.
type streamChatClient struct {
	deltas []string
	reply  chat.ModelReply
	err    error
	gate   <-chan struct{}
}

func (c *streamChatClient) Generate(context.Context, chat.InferenceInput) (chat.ModelReply, error) {
	return c.reply, c.err
}

func (c *streamChatClient) GenerateStream(ctx context.Context, _ chat.InferenceInput, onDelta func(string) error) (chat.ModelReply, error) {
	for i, d := range c.deltas {
		if err := onDelta(d); err != nil {
			return chat.ModelReply{}, err
		}
		if i == 0 && c.gate != nil {
			select {
			case <-c.gate:
			case <-ctx.Done():
				return chat.ModelReply{}, ctx.Err()
			}
		}
	}
	return c.reply, c.err
}

type sseEvent struct{ name, data string }

func readSSEEvent(t *testing.T, br *bufio.Reader) sseEvent {
	t.Helper()
	var ev sseEvent
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read SSE event: %v (partial %+v)", err, ev)
		}
		line = strings.TrimSuffix(line, "\n")
		if line == "" {
			if ev.name != "" {
				return ev
			}
			continue
		}
		name, value, _ := strings.Cut(line, ": ")
		switch name {
		case "event":
			ev.name = value
		case "data":
			ev.data = value
		}
	}
}

func readAllSSEEvents(t *testing.T, body io.Reader) []sseEvent {
	t.Helper()
	var events []sseEvent
	br := bufio.NewReader(body)
	for {
		line, err := br.ReadString('\n')
		if errors.Is(err, io.EOF) {
			return events
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(line, "event: ") {
			ev := sseEvent{name: strings.TrimSpace(strings.TrimPrefix(line, "event: "))}
			data, err := br.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			ev.data = strings.TrimSpace(strings.TrimPrefix(data, "data: "))
			events = append(events, ev)
		}
	}
}

func postChat(t *testing.T, base, body, token string, accept string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+"/v1/chat", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestChatStreamDeliversDeltasBeforeCompletion(t *testing.T) {
	gate := make(chan struct{})
	srv := httptest.NewServer(setupTestServer(t, &streamChatClient{
		deltas: []string{"Xin", " chào"},
		reply:  chat.ModelReply{ReplyText: "Xin chào"},
		gate:   gate,
	}, 0, chatTestAccounts{}))
	defer srv.Close()

	resp := postChat(t, srv.URL, streamChatBody, "test-chat-access", "text/event-stream")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-cache, no-store, no-transform" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := resp.Header.Get("X-Accel-Buffering"); got != "no" {
		t.Fatalf("X-Accel-Buffering = %q", got)
	}

	br := bufio.NewReader(resp.Body)
	first := readSSEEvent(t, br)
	if first.name != "delta" || first.data != `{"text":"Xin"}` {
		t.Fatalf("first event = %+v", first)
	}
	// The upstream is still blocked here, so the first delta was delivered early.
	close(gate)

	second := readSSEEvent(t, br)
	if second.name != "delta" || second.data != `{"text":" chào"}` {
		t.Fatalf("second event = %+v", second)
	}
	done := readSSEEvent(t, br)
	if done.name != "done" {
		t.Fatalf("expected done, got %+v", done)
	}

	plain := postChat(t, srv.URL, streamChatBody, "test-chat-access", "")
	want, err := io.ReadAll(plain.Body)
	if err != nil {
		t.Fatal(err)
	}
	if done.data != strings.TrimSpace(string(want)) {
		t.Fatalf("done = %s\nwant  = %s", done.data, want)
	}
	var parsed chat.Response
	if err := json.Unmarshal([]byte(done.data), &parsed); err != nil || parsed.Reply != "Xin chào" || parsed.TurnID != "s1" {
		t.Fatalf("done payload %+v, err %v", parsed, err)
	}
}

func TestChatStreamPreStreamErrorsStayJSON(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		token  string
		client chat.InferenceClient
		status int
		code   string
	}{
		{"timeout", streamChatBody, "test-chat-access", &streamChatClient{err: chat.ErrInferenceTimeout}, http.StatusGatewayTimeout, CodeTimeout},
		{"unavailable", streamChatBody, "test-chat-access", &streamChatClient{err: chat.ErrInferenceUnavailable}, http.StatusServiceUnavailable, CodeServiceUnavailable},
		{"invalid input", `{"turnId":"s1","message":"   "}`, "test-chat-access", &streamChatClient{}, http.StatusBadRequest, CodeInvalidInput},
		{"unauthenticated", streamChatBody, "", &streamChatClient{}, http.StatusUnauthorized, CodeUnauthenticated},
		{"invalid token", streamChatBody, "wrong", &streamChatClient{}, http.StatusUnauthorized, CodeUnauthenticated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(setupTestServer(t, tc.client, 0, chatTestAccounts{}))
			defer srv.Close()

			resp := postChat(t, srv.URL, tc.body, tc.token, "text/event-stream")
			raw, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tc.status, raw)
			}
			if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Fatalf("Content-Type = %q", ct)
			}
			var env ErrorEnvelope
			if err := json.Unmarshal(raw, &env); err != nil || env.Error.Code != tc.code {
				t.Fatalf("envelope %s, err %v", raw, err)
			}
		})
	}
}

func TestChatStreamMidStreamFailureSendsErrorEvent(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code string
	}{
		{"unavailable", chat.ErrInferenceUnavailable, CodeServiceUnavailable},
		{"timeout", chat.ErrInferenceTimeout, CodeTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(setupTestServer(t, &streamChatClient{deltas: []string{"Xin"}, err: tc.err}, 0, chatTestAccounts{}))
			defer srv.Close()

			resp := postChat(t, srv.URL, streamChatBody, "test-chat-access", "text/event-stream")
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200 once streaming started", resp.StatusCode)
			}
			events := readAllSSEEvents(t, resp.Body)
			if len(events) != 2 || events[0].name != "delta" || events[1].name != "error" {
				t.Fatalf("events = %+v", events)
			}
			var env ErrorEnvelope
			if err := json.Unmarshal([]byte(events[1].data), &env); err != nil || env.Error.Code != tc.code || !env.Error.Retryable {
				t.Fatalf("error event %s, err %v", events[1].data, err)
			}
		})
	}
}

func TestChatWithoutAcceptIsUnchangedJSON(t *testing.T) {
	srv := httptest.NewServer(setupTestServer(t, &streamChatClient{
		deltas: []string{"Xin"},
		reply:  chat.ModelReply{ReplyText: "Xin chào"},
	}, 0, chatTestAccounts{}))
	defer srv.Close()

	resp := postChat(t, srv.URL, streamChatBody, "test-chat-access", "")
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("status %d, Content-Type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if bytes.Contains(raw, []byte("event:")) {
		t.Fatalf("unexpected SSE framing: %s", raw)
	}
	var parsed chat.Response
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Reply != "Xin chào" {
		t.Fatalf("body %s, err %v", raw, err)
	}
}
