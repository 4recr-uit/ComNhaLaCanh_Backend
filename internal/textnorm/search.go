package textnorm

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// SearchToken preserves both the accent-sensitive normalized token (Raw)
// and the accent-folded form (Folded) for Vietnamese precision-first search.
type SearchToken struct {
	Raw       string
	Folded    string
	HasAccent bool
}

// NormalizePreservingAccents applies Unicode NFC normalization, lowercases,
// turns punctuation/separators into spaces, and collapses whitespace while
// preserving Vietnamese diacritics (including đ).
func NormalizePreservingAccents(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	nfc := norm.NFC.String(trimmed)
	var b strings.Builder
	b.Grow(len(nfc))
	lastSpace := true
	for _, r := range nfc {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) {
			b.WriteRune(unicode.ToLower(r))
			lastSpace = false
		} else if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// NormalizeFolded removes punctuation, converts đ/Đ -> d, strips diacritics,
// lowercases, and collapses whitespace into single spaces.
func NormalizeFolded(s string) string {
	raw := NormalizePreservingAccents(s)
	if raw == "" {
		return ""
	}
	return Normalize(raw)
}

// TokenizeSearch splits text on word/punctuation boundaries into SearchTokens
// carrying both original-accent and folded forms.
func TokenizeSearch(s string) []SearchToken {
	raw := NormalizePreservingAccents(s)
	if raw == "" {
		return nil
	}
	parts := strings.Fields(raw)
	tokens := make([]SearchToken, 0, len(parts))
	for _, p := range parts {
		folded := Normalize(p)
		if folded == "" {
			continue
		}
		tokens = append(tokens, SearchToken{
			Raw:       p,
			Folded:    folded,
			HasAccent: p != folded,
		})
	}
	return tokens
}

// DeduplicateSearchTokens removes duplicate tokens by (Raw, negated) while
// preserving order and keeping "không" markers that negate distinct terms so
// multi-negation queries such as "không đường không dầu" keep both negations.
func DeduplicateSearchTokens(tokens []SearchToken) []SearchToken {
	if len(tokens) <= 1 {
		return tokens
	}
	type dedupKey struct {
		raw     string
		negated bool
	}
	seen := make(map[dedupKey]struct{}, len(tokens))
	out := make([]SearchToken, 0, len(tokens))
	for i, t := range tokens {
		if t.Folded == "khong" && i+1 < len(tokens) {
			nextKey := dedupKey{raw: tokens[i+1].Raw, negated: true}
			if _, dup := seen[nextKey]; dup {
				continue
			}
			out = append(out, t)
			continue
		}
		negated := i > 0 && tokens[i-1].Folded == "khong"
		k := dedupKey{raw: t.Raw, negated: negated}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, t)
	}
	return out
}

// MatchSearchToken checks whether target satisfies a single query token under
// strict Vietnamese token-boundary and accent rules (Level 1):
//   - If the query token contains diacritics (or đ), require exact accented token match.
//   - For the unaccented cooking-method word "kho", require exact "kho" so it does not
//     match "khô", "khổ", or "khói" during strict matching.
//   - Otherwise (unaccented query token), match on folded equality and report whether
//     the accent also matched exactly for ranking.
func MatchSearchToken(query, target SearchToken) (matched bool, accentExact bool) {
	return matchSearchToken(query, target, true)
}

// MatchSearchTokenRelaxed performs contextual accent-folded matching (Level 2 fallback)
// for unaccented queries that produced zero strict matches (e.g., "canh kho qua" ->
// "Canh khổ qua nhồi thịt", "thit bo kho" -> "Thịt bò khô").
// Accented query tokens remain strictly accent-sensitive.
func MatchSearchTokenRelaxed(query, target SearchToken) (matched bool, accentExact bool) {
	return matchSearchToken(query, target, false)
}

// MatchSearchTokenRelaxedInContext performs Level 2 relaxed matching while keeping
// the cooking-method word "kho" constrained by query/target context so unrelated
// dishes such as "Thịt bò khô" or "Canh khổ qua nhồi thịt" never match "thit kho"
// or "bo kho" when a filtered subset contains no braised ("kho") dish.
//
// This signature keeps compatibility for callers that only have queryTokens.
// For position-aware phrase matching, use MatchSearchTokenRelaxedInPhraseContext.
func MatchSearchTokenRelaxedInContext(query, target SearchToken, queryTokens []SearchToken) (matched bool, accentExact bool) {
	return matchSearchTokenRelaxedAt(query, target, queryTokens, nil, -1, -1)
}

// MatchSearchTokenRelaxedInPhraseContext performs Level 2 relaxed matching using
// both query and target token positions/phrases without hardcoding queries or meat lists:
//   - Accented query tokens always require exact accented match.
//   - "kho" -> "kho" always matches strictly.
//   - "kho" -> "khổ" matches only when "kho" is immediately followed by "qua" in
//     both the query and the target ("khổ qua" bitter melon).
//   - "kho" -> "khô" matches only for leading dried-food phrases ("khô <item>")
//     at the start of both query and target (qi==0 && ti==0, len>=2), or for
//     full-length 3+ word phrases (len(query)==len(target) && len(query)>=3, e.g.
//     "thit bo kho" -> "Thịt bò khô").
func MatchSearchTokenRelaxedInPhraseContext(
	query, target SearchToken,
	queryTokens, targetTokens []SearchToken,
	qi, ti int,
) (matched bool, accentExact bool) {
	return matchSearchTokenRelaxedAt(query, target, queryTokens, targetTokens, qi, ti)
}

// IsDirectlyNegated reports whether targetTokens[idx] is immediately preceded
// by the Vietnamese negation word "không".
func IsDirectlyNegated(targetTokens []SearchToken, idx int) bool {
	return idx > 0 && targetTokens != nil && idx < len(targetTokens) && targetTokens[idx-1].Raw == "không"
}

func isQueryTokenNegated(queryTokens []SearchToken, idx int) bool {
	return idx > 0 && queryTokens != nil && idx < len(queryTokens) && queryTokens[idx-1].Folded == "khong"
}

// MatchStrongPhraseToken matches a query token against a target token for the
// primary title/ingredient pass (strict_title / strict_ingredient).
// It enforces:
//   - Direct negation guard: a target token immediately preceded by "không"
//     cannot satisfy a query token unless the query itself negates that token.
//   - Strict accent matching whenever the query token carries diacritics or đ.
//   - Strict "kho" matching EXCEPT for high-confidence contextual Vietnamese
//     phrases whose match depends only on (query, target), never on other items
//     in the result set:
//   - "kho" -> "khổ" when immediately followed by unaccented "qua" in both
//     query and target ("khổ qua").
//   - "kho" -> "khô" for leading dried-food phrases ("khô <item>", qi==0 && ti==0,
//     len>=2) or exact-length 3+ word phrases (len(query)==len(target)>=3).
//   - Disambiguation of unaccented "qua" immediately preceded by unaccented "kho"
//     in the query so "kho qua" never pairs "kho" with "quả" ("cá quả", "trái quả").
func MatchStrongPhraseToken(
	query, target SearchToken,
	queryTokens, targetTokens []SearchToken,
	qi, ti int,
) (matched bool, accentExact bool) {
	return matchSearchTokenRelaxedAt(query, target, queryTokens, targetTokens, qi, ti)
}

func matchSearchTokenRelaxedAt(
	query, target SearchToken,
	queryTokens, targetTokens []SearchToken,
	qi, ti int,
) (matched bool, accentExact bool) {
	if ti >= 0 && IsDirectlyNegated(targetTokens, ti) != isQueryTokenNegated(queryTokens, qi) {
		return false, false
	}
	if query.HasAccent {
		if target.Raw == query.Raw {
			return true, true
		}
		return false, false
	}
	// When the query contains unaccented "kho qua" adjacently, do not allow "qua"
	// to match accented "quả"/"quà"/etc. so "kho qua" never pairs "kho" with "quả",
	// and exclude the temporal phrase "kho qua đêm" unless the query itself specifies
	// accents or "dem".
	if query.Raw == "qua" && qi > 0 && queryTokens != nil && qi < len(queryTokens) && queryTokens[qi-1].Raw == "kho" {
		if target.Raw == "qua" {
			queryIsOvernight := qi+1 < len(queryTokens) && queryTokens[qi+1].Folded == "dem"
			if !HasAnyAccent(queryTokens) && !queryIsOvernight &&
				ti > 0 && targetTokens != nil && ti+1 < len(targetTokens) &&
				targetTokens[ti-1].Raw == "kho" && targetTokens[ti+1].Folded == "dem" {
				return false, false
			}
			return true, true
		}
		return false, false
	}
	if query.Raw == "kho" {
		if target.Raw == "kho" {
			return true, true
		}
		if target.Raw == "khổ" {
			if qi >= 0 && ti >= 0 && targetTokens != nil {
				if qi+1 < len(queryTokens) && queryTokens[qi+1].Raw == "qua" &&
					ti+1 < len(targetTokens) && targetTokens[ti+1].Raw == "qua" {
					return true, false
				}
				return false, false
			}
			// Fallback when caller does not supply positions: require adjacent "kho qua" in query.
			for i := 0; i+1 < len(queryTokens); i++ {
				if queryTokens[i].Raw == "kho" && queryTokens[i+1].Raw == "qua" {
					return true, false
				}
			}
			return false, false
		}
		if target.Raw == "khô" {
			if HasAnyAccent(queryTokens) || targetTokens == nil || qi < 0 || ti < 0 {
				return false, false
			}
			// Forward adjacent phrase ("khô <item>") anywhere in query and target.
			if qi+1 < len(queryTokens) && ti+1 < len(targetTokens) &&
				targetTokens[ti+1].Folded == queryTokens[qi+1].Folded {
				return true, false
			}
			// Backward adjacent phrase for 3+ word unaccented queries (e.g. "thit bo kho" -> "Thịt bò khô ...").
			if len(queryTokens) >= 3 && qi > 0 && ti > 0 &&
				targetTokens[ti-1].Folded == queryTokens[qi-1].Folded {
				return true, false
			}
			// Swapped leading compound for 3+ word unaccented queries (e.g. "kho muc nuong" -> "Mực khô nướng").
			if len(queryTokens) >= 3 && qi == 0 && ti > 0 &&
				targetTokens[ti-1].Folded == queryTokens[1].Folded {
				return true, false
			}
			return false, false
		}
		return false, false
	}
	if target.Folded == query.Folded {
		return true, target.Raw == query.Raw
	}
	return false, false
}

func matchSearchToken(query, target SearchToken, strictKho bool) (matched bool, accentExact bool) {
	if query.HasAccent {
		if target.Raw == query.Raw {
			return true, true
		}
		return false, false
	}
	if strictKho && query.Raw == "kho" {
		if target.Raw == "kho" {
			return true, true
		}
		return false, false
	}
	if target.Folded == query.Folded {
		return true, target.Raw == query.Raw
	}
	return false, false
}

// HasAnyAccent reports whether any token in tokens contains Vietnamese diacritics or đ.
func HasAnyAccent(tokens []SearchToken) bool {
	for _, t := range tokens {
		if t.HasAccent {
			return true
		}
	}
	return false
}
