package auth

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"testing"
)

func TestSharedValidationPolicy(t *testing.T) {
	var fixture struct {
		Cases []struct {
			Name            string   `json:"name"`
			DisplayName     string   `json:"displayName"`
			Email           string   `json:"email"`
			Password        string   `json:"password"`
			RegisterErrors  []string `json:"registerErrors"`
			LoginErrors     []string `json:"loginErrors"`
			NormalizedEmail string   `json:"normalizedEmail"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("../../contracts/auth-policy.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			for _, pair := range []struct {
				got  map[string]string
				want []string
			}{{ValidateRegistration(tc.DisplayName, tc.Email, tc.Password), tc.RegisterErrors}, {ValidateLogin(tc.Email, tc.Password), tc.LoginErrors}} {
				keys := make([]string, 0, len(pair.got))
				for key := range pair.got {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				sort.Strings(pair.want)
				if !reflect.DeepEqual(keys, pair.want) {
					t.Fatalf("fields %v want %v", keys, pair.want)
				}
			}
			if NormalizeEmail(tc.Email) != tc.NormalizedEmail {
				t.Fatal("normalization differs from contract")
			}
		})
	}
}

func TestSharedWireModels(t *testing.T) {
	var fixture struct {
		Cases []struct {
			Operation      string          `json:"operation"`
			RequestSchema  string          `json:"requestSchema"`
			ResponseSchema string          `json:"responseSchema"`
			Request        json.RawMessage `json:"request"`
			Response       json.RawMessage `json:"response"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("../../contracts/auth-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	models := map[string]func() any{
		"GoogleChallenge": func() any { return &GoogleChallenge{} }, "GoogleLoginRequest": func() any { return &GoogleLoginRequest{} },
		"RegisterRequest": func() any { return &RegisterRequest{} }, "LoginRequest": func() any { return &LoginRequest{} }, "EmailLoginRequest": func() any { return &LoginRequest{} },
		"RefreshRequest": func() any { return &RefreshRequest{} },
		"LoginResponse":  func() any { return &LoginResponse{} }, "TokenResponse": func() any { return &TokenResponse{} }, "AuthUser": func() any { return &User{} },
	}
	for _, tc := range fixture.Cases {
		t.Run(tc.Operation, func(t *testing.T) {
			for _, sample := range []struct {
				name  string
				value json.RawMessage
			}{{tc.RequestSchema, tc.Request}, {tc.ResponseSchema, tc.Response}} {
				if sample.name == "" || sample.name == "ErrorEnvelope" {
					continue
				}
				factory, ok := models[sample.name]
				if !ok {
					t.Fatal("unrecognized model: ", sample.name)
				}
				model := factory()
				if err := json.Unmarshal(sample.value, model); err != nil {
					t.Fatal(err)
				}
				encoded, err := json.Marshal(model)
				if err != nil {
					t.Fatal(err)
				}
				var expected, actual any
				if err := json.Unmarshal(sample.value, &expected); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(encoded, &actual); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(actual, expected) {
					t.Fatalf("wire fields differ for %s", sample.name)
				}
			}
		})
	}
}

func TestSharedAuthFixtureTokensAreCanonical(t *testing.T) {
	data, err := os.ReadFile("../../contracts/auth-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture any
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	var visit func(any, string)
	visit = func(value any, parent string) {
		switch current := value.(type) {
		case map[string]any:
			for key, child := range current {
				if key == "accessToken" || key == "refreshToken" || key == "nonce" {
					token, ok := child.(string)
					if !ok || !validToken(token) {
						t.Errorf("fixture field %s.%s is not a canonical 32-byte base64url token", parent, key)
					}
				}
				visit(child, parent+"."+key)
			}
		case []any:
			for _, child := range current {
				visit(child, parent+"[]")
			}
		}
	}
	visit(fixture, "fixture")
}
