package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func sseEvent(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return "data: " + string(b) + "\n\n"
}

func deltaEvent(t *testing.T, content string) string {
	return sseEvent(t, map[string]any{"choices": []any{map[string]any{
		"index": 0, "finish_reason": nil, "delta": map[string]any{"content": content},
	}}})
}

func finishEvent(t *testing.T) string {
	return sseEvent(t, map[string]any{"choices": []any{map[string]any{
		"index": 0, "finish_reason": "stop", "delta": map[string]any{},
	}}})
}

func streamingGateway(t *testing.T, body string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, body)
	}))
}

func TestQwenStreamDeltasArriveBeforeUpstreamFinishes(t *testing.T) {
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseGateway := func() { releaseOnce.Do(func() { close(release) }) }
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !req.Stream {
			t.Errorf("stream request flag missing: %v", err)
		}
		if r.Header.Get("Accept") != "text/event-stream" {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, deltaEvent(t, `{"replyText":"Bạn`))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		io.WriteString(w, deltaEvent(t, ` nấu"}`))
		io.WriteString(w, finishEvent(t))
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(gateway.Close)
	t.Cleanup(releaseGateway)

	client := NewQwenClient(gateway.URL, "", "", 10*time.Second)
	firstDelta := make(chan string, 8)
	type result struct {
		reply ModelReply
		err   error
	}
	done := make(chan result, 1)
	go func() {
		reply, err := client.GenerateStream(t.Context(), InferenceInput{UserMessage: "Có món gì?"}, func(s string) error {
			firstDelta <- s
			return nil
		})
		done <- result{reply, err}
	}()

	select {
	case got := <-firstDelta:
		if got != "Bạn" {
			t.Fatalf("first delta = %q, want %q", got, "Bạn")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no delta arrived while upstream was still open")
	}
	releaseGateway()
	select {
	case res := <-done:
		if res.err != nil {
			t.Fatal(res.err)
		}
		if res.reply.ReplyText != "Bạn nấu" {
			t.Fatalf("reply = %q", res.reply.ReplyText)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stream did not finish")
	}
}

func TestQwenStreamFailures(t *testing.T) {
	const reply = `{"replyText":"Bạn nấu được"}`
	for _, tc := range []struct {
		name string
		body string
		want error
	}{
		{
			name: "mid-stream error object",
			body: deltaEvent(t, `{"replyText":"Bạn`) + `data: {"error":{"message":"boom"}}` + "\n\n" + "data: [DONE]\n\n",
			want: ErrInferenceUnavailable,
		},
		{
			name: "truncated without finish or DONE",
			body: deltaEvent(t, reply[:10]),
			want: ErrInferenceUnavailable,
		},
		{
			name: "finish without DONE",
			body: deltaEvent(t, reply) + finishEvent(t),
			want: ErrInferenceUnavailable,
		},
		{
			name: "DONE without finish",
			body: deltaEvent(t, reply) + "data: [DONE]\n\n",
			want: ErrInferenceUnavailable,
		},
		{
			name: "malformed chunk",
			body: "data: {not json\n\n" + "data: [DONE]\n\n",
			want: ErrInferenceUnavailable,
		},
		{
			name: "reply references id outside context",
			body: deltaEvent(t, `{"replyText":"x","referencedRecipeIds":["rec-999"]}`) + finishEvent(t) + "data: [DONE]\n\n",
			want: errOutsideContext,
		},
		{
			name: "upstream larger than 1 MiB",
			body: strings.Repeat(deltaEvent(t, strings.Repeat("a", 1000)), 1100) + finishEvent(t) + "data: [DONE]\n\n",
			want: ErrInferenceUnavailable,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gateway := streamingGateway(t, tc.body)
			defer gateway.Close()
			client := NewQwenClient(gateway.URL, "", "", 10*time.Second)
			_, err := client.GenerateStream(t.Context(), InferenceInput{UserMessage: "Có món gì?"}, func(string) error { return nil })
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestQwenStreamAcceptsCommentsCRLFAndLongLines(t *testing.T) {
	long := strings.Repeat("a", 100_000)
	body := ": keep-alive\n\n" +
		deltaEvent(t, `{"replyText":"`+long+`"}`) +
		finishEvent(t) + "data: [DONE]\n\n"
	gateway := streamingGateway(t, strings.ReplaceAll(body, "\n", "\r\n"))
	defer gateway.Close()

	client := NewQwenClient(gateway.URL, "", "", 10*time.Second)
	var deltas strings.Builder
	reply, err := client.GenerateStream(t.Context(), InferenceInput{UserMessage: "Có món gì?"}, func(s string) error {
		deltas.WriteString(s)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if reply.ReplyText != long || deltas.String() != long {
		t.Fatalf("reply len %d, deltas len %d, want %d", len(reply.ReplyText), deltas.Len(), len(long))
	}
}

func TestQwenStreamJSONFallbackHasNoDeltas(t *testing.T) {
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"replyText\":\"Xin chào\"}"}}]}`)
	}))
	defer gateway.Close()

	client := NewQwenClient(gateway.URL, "", "", 10*time.Second)
	deltas := 0
	reply, err := client.GenerateStream(t.Context(), InferenceInput{UserMessage: "Xin chào"}, func(string) error {
		deltas++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if reply.ReplyText != "Xin chào" || deltas != 0 {
		t.Fatalf("reply = %q, deltas = %d", reply.ReplyText, deltas)
	}
}

func TestQwenStreamTimeoutWhileReadingBody(t *testing.T) {
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, deltaEvent(t, `{"replyText":"Bạn`))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer gateway.Close()

	client := NewQwenClient(gateway.URL, "", "", 100*time.Millisecond)
	_, err := client.GenerateStream(t.Context(), InferenceInput{UserMessage: "Có món gì?"}, func(string) error { return nil })
	if !errors.Is(err, ErrInferenceTimeout) {
		t.Fatalf("err = %v, want ErrInferenceTimeout", err)
	}
}

func TestQwenStreamDeltaErrorStopsRequest(t *testing.T) {
	errClientGone := errors.New("client gone")
	gateway := streamingGateway(t, deltaEvent(t, `{"replyText":"a"}`)+deltaEvent(t, "x")+finishEvent(t)+"data: [DONE]\n\n")
	defer gateway.Close()

	client := NewQwenClient(gateway.URL, "", "", 10*time.Second)
	_, err := client.GenerateStream(t.Context(), InferenceInput{UserMessage: "Có món gì?"}, func(string) error {
		return errClientGone
	})
	if !errors.Is(err, errClientGone) {
		t.Fatalf("err = %v, want the delta error", err)
	}
}

func TestQwenNonStreamingRequestIsUnchanged(t *testing.T) {
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			t.Errorf("decode: %v", err)
		}
		if _, ok := raw["stream"]; ok {
			t.Error("non-streaming payload must not carry stream")
		}
		if r.Header.Get("Accept") != "" {
			t.Errorf("Accept = %q, want none", r.Header.Get("Accept"))
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer gateway.Close()

	client := NewQwenClient(gateway.URL, "", "", 0)
	if _, err := client.Generate(t.Context(), InferenceInput{UserMessage: "Có món gì?"}); err != nil {
		t.Fatal(err)
	}
}
