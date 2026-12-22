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

func TestDeduplicateSearchTokensPreservesNegation(t *testing.T) {
	cases := []struct {
		query string
		want  []string
	}{
		{"ca ca", []string{"ca"}},
		{"không thịt", []string{"không", "thịt"}},
		{"không đường không dầu", []string{"không", "đường", "không", "dầu"}},
		{"thịt kho không thịt", []string{"thịt", "kho", "không", "thịt"}},
		{"không dầu không dầu", []string{"không", "dầu"}},
	}
	for _, tc := range cases {
		gotTokens := DeduplicateSearchTokens(TokenizeSearch(tc.query))
		got := make([]string, len(gotTokens))
		for i, tok := range gotTokens {
			got[i] = tok.Raw
		}
		if len(got) != len(tc.want) {
			t.Errorf("DeduplicateSearchTokens(%q) = %v, want %v", tc.query, got, tc.want)
			continue
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Errorf("DeduplicateSearchTokens(%q) = %v, want %v", tc.query, got, tc.want)
				break
			}
		}
	}
}

func TestRound8PhraseAndNegationTokenRules(t *testing.T) {
	matchPair := func(query, target string, qi, ti int) bool {
		qt := TokenizeSearch(query)
		tt := TokenizeSearch(target)
		ok, _ := MatchStrongPhraseToken(qt[qi], tt[ti], qt, tt, qi, ti)
		return ok
	}

	// 1. Direct negation: negated query token requires negated target token.
	if matchPair("không thịt", "Mực nhồi thịt bằng nồi chiên không dầu", 1, 2) {
		t.Error("expected negated 'thịt' in query NOT to match affirmative 'thịt' in target")
	}
	if matchPair("khong thit", "Thịt kho bằng nồi chiên không dầu", 1, 0) {
		t.Error("expected unaccented negated 'thit' NOT to match affirmative 'Thịt' in target")
	}
	if !matchPair("không thịt", "Kho quẹt không thịt", 1, 3) {
		t.Error("expected negated 'thịt' in query to match negated 'thịt' in target")
	}
	if !matchPair("khong thit", "Kho quẹt không thịt", 1, 3) {
		t.Error("expected unaccented negated 'thit' to match negated 'thịt' in target")
	}
	if matchPair("thịt kho", "Kho quẹt không thịt", 0, 3) {
		t.Error("expected affirmative 'thịt' NOT to match negated 'thịt' in target")
	}

	// 2. kho vs khô must respect accents and contiguous phrase position, not equal length.
	if matchPair("gà kho lá chanh", "Khô gà lá chanh", 1, 0) {
		t.Error("accented 'gà kho lá chanh' must not match 'Khô'")
	}
	if matchPair("thịt bò kho", "Thịt bò khô", 2, 2) {
		t.Error("accented 'thịt bò kho' must not match 'khô'")
	}
	if !matchPair("thit bo kho", "Thịt bò khô", 2, 2) {
		t.Error("unaccented 'thit bo kho' should match 'Thịt bò khô'")
	}
	if !matchPair("thit bo kho", "Thịt bò khô (công thức được chia sẻ từ người dùng)", 2, 2) {
		t.Error("unaccented 'thit bo kho' should match 'Thịt bò khô' even with suffix")
	}
	if !matchPair("kho ga", "Gỏi xoài khô gà tóp mỡ", 0, 2) {
		t.Error("unaccented 'kho ga' should match contiguous middle phrase 'khô gà'")
	}
	if matchPair("kho ga", "Gà nấu măng khô", 0, 3) {
		t.Error("unaccented 'kho ga' must not match separated 'khô' at end of 'Gà nấu măng khô'")
	}
	if !matchPair("kho muc nuong", "Mực khô nướng", 0, 1) {
		t.Error("unaccented 'kho muc nuong' should match 'Mực khô nướng'")
	}
	if !matchPair("kho muc nuong", "Khô mực nướng", 0, 0) {
		t.Error("unaccented 'kho muc nuong' should match 'Khô mực nướng'")
	}
	if matchPair("ga kho la chanh", "Khô gà lá chanh", 1, 0) {
		t.Error("unaccented 'ga kho la chanh' must not turn 'kho' into 'khô' in reversed order")
	}

	// 3. kho qua must exclude temporal phrase "qua đêm" when query is unaccented "kho qua".
	if matchPair("kho qua", "Cá kho qua đêm", 1, 2) {
		t.Error("unaccented 'kho qua' must not match temporal 'qua đêm' in 'Cá kho qua đêm'")
	}
	if !matchPair("cá kho qua đêm", "Cá kho qua đêm", 2, 2) {
		t.Error("explicit 'cá kho qua đêm' must match itself")
	}
	if !matchPair("kho qua", "Khổ qua hầm chay", 0, 0) {
		t.Error("unaccented 'kho qua' must match 'Khổ qua hầm chay'")
	}
	if !matchPair("kho qua", "Vịt kho khổ qua", 0, 2) {
		t.Error("unaccented 'kho qua' must match 'Vịt kho khổ qua'")
	}
	if matchPair("kho qua", "Cá quả kho chuối", 1, 1) {
		t.Error("unaccented 'kho qua' must not match 'quả'")
	}
}
