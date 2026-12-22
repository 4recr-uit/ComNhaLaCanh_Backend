package chat

import (
	"strings"
	"testing"
)

const extractWant = "Bạn để\nráo \"x\" \\ á 😀 😀."

func extractAll(parts ...string) string {
	x := newReplyTextExtractor()
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(x.Feed([]byte(p)))
	}
	b.WriteString(x.Finish())
	return b.String()
}

func TestReplyTextExtractorSplitAtEveryPosition(t *testing.T) {
	for _, tc := range []struct{ name, payload, want string }{
		{
			name:    "escapes, raw utf-8 and surrogate pair",
			payload: `{"replyText": "Bạn để\nráo \"x\" \\ \u00e1 😀 \ud83d\ude00.", "referencedRecipeIds": ["rec-1"]}`,
			want:    extractWant,
		},
		{
			name:    "fields in reversed order",
			payload: `{"referencedRecipeIds": ["rec-1"], "replyText": "Bạn để\nráo \"x\" \\ \u00e1 😀 \ud83d\ude00."}`,
			want:    extractWant,
		},
		{
			name:    "nested decoy keys and braces are never emitted",
			payload: `{"meta": {"replyText": "no", "s": "}]\"{"}, "list": [{"a": "\\"}], "replyText": "Bạn để\nráo \"x\" \\ \u00e1 😀 \ud83d\ude00.", "n": 1.5e3, "ok": true}`,
			want:    extractWant,
		},
		{
			name:    "markdown fence and leading whitespace",
			payload: "\n ```json\n {\"replyText\": \"Bạn để\\nráo \\\"x\\\" \\\\ \\u00e1 😀 \\ud83d\\ude00.\", \"referencedRecipeIds\": []}\n```",
			want:    extractWant,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractAll(tc.payload); got != tc.want {
				t.Fatalf("whole payload = %q, want %q", got, tc.want)
			}
			for i := 0; i <= len(tc.payload); i++ {
				if got := extractAll(tc.payload[:i], tc.payload[i:]); got != tc.want {
					t.Fatalf("split at %d = %q, want %q", i, got, tc.want)
				}
			}
			parts := make([]string, 0, len(tc.payload))
			for i := 0; i < len(tc.payload); i++ {
				parts = append(parts, tc.payload[i:i+1])
			}
			if got := extractAll(parts...); got != tc.want {
				t.Fatalf("byte by byte = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReplyTextExtractorOutputIsCompleteUTF8(t *testing.T) {
	// Feeding the emoji one byte at a time must never emit a partial rune.
	x := newReplyTextExtractor()
	payload := []byte(`{"replyText": "😀"}`)
	var out []byte
	for _, c := range payload {
		out = append(out, x.Feed([]byte{c})...)
		if !isValidUTF8Prefix(out) {
			t.Fatalf("emitted invalid utf-8 prefix %q", out)
		}
	}
	if string(out) != "😀" {
		t.Fatalf("got %q", out)
	}
}

func isValidUTF8Prefix(b []byte) bool {
	return strings.ToValidUTF8(string(b), "\uFFFD") == string(b)
}

func TestReplyTextExtractorPlainText(t *testing.T) {
	for _, tc := range []struct{ name, content string }{
		{"sentence", "Xin chào, bạn \"ơi\"\nMón này dễ làm."},
		{"word start", "Hello world"},
		{"fence that is not json", "```go\nfmt.Println(\"hi\")\n```"},
		{"object without replyText", `{"answer": "x"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.content
			if strings.HasPrefix(tc.content, "{") {
				want = ""
			}
			if got := extractAll(tc.content); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
			for i := 0; i <= len(tc.content); i++ {
				if got := extractAll(tc.content[:i], tc.content[i:]); got != want {
					t.Fatalf("split at %d = %q, want %q", i, got, want)
				}
			}
		})
	}
}

func TestReplyTextExtractorStopsOnMalformedJSON(t *testing.T) {
	// Malformed JSON emits nothing more; the final reply is parsed from the full content.
	if got := extractAll(`{"replyText" "Bạn"`); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}
