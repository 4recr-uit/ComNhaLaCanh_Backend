package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const emptyV3Payload = `{"schemaVersion":"macro-bundle/v3","verificationStatus":"candidate","displayLabel":"test","stats":{"totalProfiles":0,"totalConversions":0,"lineExceptions":0,"totalSources":0},"sourceCredits":{},"profiles":[],"conversions":[],"lineExceptions":{}}`

// buildEnvelope wraps payload in a sidecar envelope whose digest covers the exact payload bytes.
func buildEnvelope(t *testing.T, schema, payload string) []byte {
	t.Helper()
	sum := sha256.Sum256([]byte(payload))
	return []byte(fmt.Sprintf(`{"integrity":{"schemaVersion":%q,"algorithm":"sha256","payloadSha256":%q},"payload":%s}`,
		schema, hex.EncodeToString(sum[:]), payload))
}

func writeTempFile(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bundle.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write temp bundle: %v", err)
	}
	return path
}

func newCapturingLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

func TestLoadNutritionBundleValidV3(t *testing.T) {
	path := writeTempFile(t, buildEnvelope(t, "macro-bundle/v3", emptyV3Payload))
	var logs bytes.Buffer
	if b := loadNutritionBundle(newCapturingLogger(&logs), path); b == nil {
		t.Fatalf("expected v3 bundle to load, logs=%s", logs.String())
	}
	if strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Fatalf("unexpected ERROR log for valid bundle: %s", logs.String())
	}
}

func TestLoadNutritionBundleFailuresReturnNilWithErrorLog(t *testing.T) {
	validEnvelope := buildEnvelope(t, "macro-bundle/v3", emptyV3Payload)
	tampered := strings.Replace(string(validEnvelope), `"verificationStatus":"candidate"`, `"verificationStatus":"verified"`, 1)
	if tampered == string(validEnvelope) {
		t.Fatal("test setup: tampering did not change the payload")
	}

	cases := map[string]string{
		"v2 schema":        writeTempFile(t, buildEnvelope(t, "macro-bundle/v2", emptyV3Payload)),
		"payload modified": writeTempFile(t, []byte(tampered)),
		"file missing":     filepath.Join(t.TempDir(), "does-not-exist.json"),
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			if b := loadNutritionBundle(newCapturingLogger(&logs), path); b != nil {
				t.Fatalf("expected nil bundle, got %+v", b)
			}
			out := logs.String()
			if !strings.Contains(out, `"level":"ERROR"`) {
				t.Fatalf("expected ERROR log, got %s", out)
			}
			escaped, err := json.Marshal(path)
			if err != nil {
				t.Fatalf("marshal path: %v", err)
			}
			if !strings.Contains(out, string(escaped[1:len(escaped)-1])) {
				t.Fatalf("expected log to include path %q, got %s", path, out)
			}
			if !strings.Contains(out, `"error":"`) {
				t.Fatalf("expected log to include cause, got %s", out)
			}
		})
	}
}
