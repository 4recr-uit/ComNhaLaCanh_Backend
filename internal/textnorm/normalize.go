package textnorm

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Normalize folds Vietnamese diacritics (including đ/Đ -> d), lowercases,
// trims outer whitespace, and collapses internal whitespace into single spaces.
// It mirrors the Android app's normalizeSearch behavior so search/matching stay aligned.
func Normalize(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}

	// Replace đ/Đ before NFD decomposition because they are distinct base letters.
	var pre strings.Builder
	pre.Grow(len(trimmed))
	for _, r := range trimmed {
		switch r {
		case 'đ', 'Đ':
			pre.WriteRune('d')
		default:
			pre.WriteRune(r)
		}
	}

	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	folded, _, err := transform.String(t, pre.String())
	if err != nil {
		folded = pre.String()
	}

	return strings.Join(strings.Fields(strings.ToLower(folded)), " ")
}

// Tokenize normalizes s and returns non-empty whitespace-separated terms.
func Tokenize(s string) []string {
	normalized := Normalize(s)
	if normalized == "" {
		return nil
	}
	return strings.Fields(normalized)
}

// ContainsAllTerms returns true when every term in query appears in normalized target text.
func ContainsAllTerms(targetNormalized string, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	for _, term := range terms {
		if !strings.Contains(targetNormalized, term) {
			return false
		}
	}
	return true
}
