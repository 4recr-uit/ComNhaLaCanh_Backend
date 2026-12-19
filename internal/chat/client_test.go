package chat

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQwenModelInRequest(t *testing.T) {
	for _, tc := range []struct{ name, configured, want string }{
		{"default", "", "qwen3.8-flash-next"},
		{"4B override", "qwen3-4b-instruct-2507", "qwen3-4b-instruct-2507"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Model string `json:"model"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Errorf("decode request: %v", err)
				}
				if req.Model != tc.want {
					t.Errorf("model = %q, want %q", req.Model, tc.want)
				}
				w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
			}))
			defer gateway.Close()

			client := NewQwenClient(gateway.URL, "", tc.configured, 0)
			if _, err := client.Generate(t.Context(), InferenceInput{UserMessage: "Có món gì?"}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
