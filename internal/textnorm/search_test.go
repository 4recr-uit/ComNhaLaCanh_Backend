package textnorm

import (
	"testing"

	"golang.org/x/text/unicode/norm"
)

func TestTokenizeSearchAndNormalization(t *testing.T) {
	// NFD decomposed input must normalize identically to NFC.
	nfd := norm.NFD.String("Thịt kho,   ĐẬU-HŨ (nước dừa)!")
	tokens := TokenizeSearch(nfd)
	wantRaw := []string{"thịt", "kho", "đậu", "hũ", "nước", "dừa"}
	wantFolded := []string{"thit", "kho", "dau", "hu", "nuoc", "dua"}
	if len(tokens) != len(wantRaw) {
		t.Fatalf("len(tokens) = %d, want %d (%+v)", len(tokens), len(wantRaw), tokens)
	}
	for i := range wantRaw {
		if tokens[i].Raw != wantRaw[i] || tokens[i].Folded != wantFolded[i] {
			t.Fatalf("token[%d] = %+v, want raw=%q folded=%q", i, tokens[i], wantRaw[i], wantFolded[i])
		}
	}
}

func TestMatchSearchTokenConfusionPairs(t *testing.T) {
	tok := func(s string) SearchToken {
		ts := TokenizeSearch(s)
		if len(ts) != 1 {
			t.Fatalf("expected 1 token for %q, got %+v", s, ts)
		}
		return ts[0]
	}

	tests := []struct {
		query  string
		target string
		want   bool
		exact  bool
	}{
		// kho / khoai / khô / khổ / khói
		{"kho", "kho", true, true},
		{"kho", "khoai", false, false},
		{"kho", "khô", false, false},
		{"kho", "khổ", false, false},
		{"kho", "khói", false, false},
		{"khô", "khô", true, true},
		{"khô", "kho", false, false},
		{"khổ", "khổ", true, true},
		{"khổ", "kho", false, false},
		{"khói", "khói", true, true},
		{"khói", "kho", false, false},
		{"khoai", "khoai", true, true},
		{"khoai", "kho", false, false},

		// cá / cà / canh
		{"cá", "cá", true, true},
		{"cá", "cà", false, false},
		{"cá", "canh", false, false},
		{"cà", "cà", true, true},
		{"cà", "cá", false, false},
		{"cà", "canh", false, false},
		{"ca", "cá", true, false},
		{"ca", "cà", true, false},
		{"ca", "canh", false, false},

		// bò / bơ / bột
		{"bò", "bò", true, true},
		{"bò", "bơ", false, false},
		{"bò", "bột", false, false},
		{"bơ", "bơ", true, true},
		{"bơ", "bò", false, false},
		{"bơ", "bột", false, false},
		{"bo", "bò", true, false},
		{"bo", "bơ", true, false},
		{"bo", "bột", false, false},

		// gà / gạo
		{"gà", "gà", true, true},
		{"gà", "gạo", false, false},
		{"ga", "gà", true, false},
		{"ga", "gạo", false, false},

		// dừa / dưa / đưa
		{"dừa", "dừa", true, true},
		{"dừa", "dưa", false, false},
		{"dừa", "đưa", false, false},
		{"dưa", "dừa", false, false},
		{"dưa", "đưa", false, false},
		{"đưa", "dừa", false, false},
		{"dua", "dừa", true, false},

		// đ / d
		{"đậu", "đậu", true, true},
		{"đậu", "dậu", false, false},
		{"dau", "đậu", true, false},
		{"dau", "dầu", true, false},
	}

	for _, tc := range tests {
		got, gotExact := MatchSearchToken(tok(tc.query), tok(tc.target))
		if got != tc.want || gotExact != tc.exact {
			t.Errorf("MatchSearchToken(%q, %q) = (%v, %v), want (%v, %v)",
				tc.query, tc.target, got, gotExact, tc.want, tc.exact)
		}
	}
}
