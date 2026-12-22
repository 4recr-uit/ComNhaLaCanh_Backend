package catalog

import (
	"fmt"
	"sort"
	"strings"

	"comnhalacanh-backend/internal/textnorm"
)

const (
	SearchScopeAuto       = "auto"
	SearchScopeTitle      = "title"
	SearchScopeIngredient = "ingredient"
	SearchRulesVersion    = "v1"

	SearchStageStrictTitle       = "strict_title"
	SearchStageStrictIngredient  = "strict_ingredient"
	SearchStageRelaxedTitle      = "relaxed_title"
	SearchStageRelaxedIngredient = "relaxed_ingredient"
)

// SearchStagePriority returns the global precedence order of a matching stage
// (lower wins). Clients merging chunked ID searches pick the minimum priority
// stage across all non-empty chunks so chunking produces identical results to
// searching all IDs at once.
func SearchStagePriority(stage string) int {
	switch stage {
	case SearchStageStrictTitle:
		return 0
	case SearchStageStrictIngredient:
		return 1
	case SearchStageRelaxedTitle:
		return 2
	case SearchStageRelaxedIngredient:
		return 3
	default:
		return 99
	}
}

// NormalizeSearchScope returns the canonical scope value ("auto", "title", "ingredient")
// or false when the caller supplied an unsupported scope.
func NormalizeSearchScope(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", SearchScopeAuto:
		return SearchScopeAuto, true
	case SearchScopeTitle:
		return SearchScopeTitle, true
	case SearchScopeIngredient:
		return SearchScopeIngredient, true
	default:
		return "", false
	}
}

// SearchIngredientTerm stores a single ingredient display name, canonical name,
// or single alias tokenized on word boundaries. Separate entries are never merged
// so auto-fallback cannot match across unrelated ingredients.
type SearchIngredientTerm struct {
	Tokens []textnorm.SearchToken
	Role   IngredientRole
}

// SearchDocument separates a recipe's title from its ingredient units.
// Summary and ingredient state labels are intentionally excluded.
type SearchDocument struct {
	TitleTokens []textnorm.SearchToken
	Ingredients []SearchIngredientTerm
}

// BuildSearchDocument constructs a SearchDocument from a Recipe and optional ingredient map.
func BuildSearchDocument(rec Recipe, ingMap map[string]Ingredient) SearchDocument {
	doc := SearchDocument{
		TitleTokens: textnorm.TokenizeSearch(rec.Title),
	}
	seen := make(map[string]IngredientRole, len(rec.Ingredients)*2)
	addTerm := func(raw string, role IngredientRole) {
		tokens := textnorm.TokenizeSearch(raw)
		if len(tokens) == 0 {
			return
		}
		var b strings.Builder
		for i, t := range tokens {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(t.Raw)
		}
		key := b.String()
		if existing, ok := seen[key]; ok {
			if rolePriority(role) < rolePriority(existing) {
				seen[key] = role
				for i := range doc.Ingredients {
					if sameTokens(doc.Ingredients[i].Tokens, tokens) {
						doc.Ingredients[i].Role = role
						break
					}
				}
			}
			return
		}
		seen[key] = role
		doc.Ingredients = append(doc.Ingredients, SearchIngredientTerm{
			Tokens: tokens,
			Role:   role,
		})
	}

	for _, line := range rec.Ingredients {
		addTerm(line.DisplayName, line.Role)
		if ing, ok := ingMap[line.IngredientID]; ok {
			addTerm(ing.Name, line.Role)
			for _, alias := range ing.Aliases {
				addTerm(alias, line.Role)
			}
		}
	}
	return doc
}

func sameTokens(a, b []textnorm.SearchToken) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Raw != b[i].Raw {
			return false
		}
	}
	return true
}

func rolePriority(role IngredientRole) int {
	switch role {
	case RoleMain:
		return 0
	case RoleRequiredSeasoning:
		return 1
	case RoleToTaste:
		return 2
	case RoleOptional:
		return 3
	default:
		return 4
	}
}

// RecipeRank is the deterministic relevance ordering key shared across MemoryStore,
// PostgresStore, and multi-chunk Android Notebook merging via Key().
type RecipeRank struct {
	Scope           string
	MatchKind       int // 0 = title / single-ingredient, 1 = multi-ingredient
	Tier            int // 0 exact, 1 prefix, 2 phrase, 3 in-order, 4 out-of-order, 5 multi-ingredient
	ContextPenalty  int // lower is better; disambiguates common unaccented Vietnamese pairs (e.g. ca kho -> cá)
	AccentPenalty   int // fewer accent mismatches is better
	RolePriority    int // 0 for title; 0..4 for ingredient role
	SpanGap         int // (maxPos - minPos) - (len(q) - 1)
	FirstPos        int // index of first matched token
	UnmatchedTokens int // len(target) - len(q) (coverage)
	EditorialOrder  int
	RecipeID        string
}

// Compare returns negative if r ranks before other, positive if after, 0 if equal.
func (r RecipeRank) Compare(other RecipeRank) int {
	ra, rb := 0, 0
	if r.Scope == SearchScopeIngredient {
		ra = 1
	}
	if other.Scope == SearchScopeIngredient {
		rb = 1
	}
	if ra != rb {
		return ra - rb
	}
	if r.MatchKind != other.MatchKind {
		return r.MatchKind - other.MatchKind
	}
	// Preserve exact title/term match priority (tier 0), then prefer culinary
	// context disambiguation (e.g. "ca kho" -> "cá" over "cà") ahead of phrase tier.
	ea, eb := 1, 1
	if r.Tier == 0 {
		ea = 0
	}
	if other.Tier == 0 {
		eb = 0
	}
	if ea != eb {
		return ea - eb
	}
	if r.ContextPenalty != other.ContextPenalty {
		return r.ContextPenalty - other.ContextPenalty
	}
	if r.Tier != other.Tier {
		return r.Tier - other.Tier
	}
	if r.AccentPenalty != other.AccentPenalty {
		return r.AccentPenalty - other.AccentPenalty
	}
	if r.RolePriority != other.RolePriority {
		return r.RolePriority - other.RolePriority
	}
	if r.SpanGap != other.SpanGap {
		return r.SpanGap - other.SpanGap
	}
	if r.FirstPos != other.FirstPos {
		return r.FirstPos - other.FirstPos
	}
	if r.UnmatchedTokens != other.UnmatchedTokens {
		return r.UnmatchedTokens - other.UnmatchedTokens
	}
	if r.EditorialOrder != other.EditorialOrder {
		return r.EditorialOrder - other.EditorialOrder
	}
	return strings.Compare(r.RecipeID, other.RecipeID)
}

// Key encodes RecipeRank as an ASCII string whose lexicographical order matches Compare.
func (r RecipeRank) Key() string {
	scopeOrd := 0
	if r.Scope == SearchScopeIngredient {
		scopeOrd = 1
	}
	exactOrd := 1
	if r.Tier == 0 {
		exactOrd = 0
	}
	editorial := uint64(int64(r.EditorialOrder) + (1 << 31))
	return fmt.Sprintf("%d|%02d|%d|%02d|%02d|%02d|%02d|%04d|%04d|%04d|%011d|%s",
		scopeOrd,
		clampInt(r.MatchKind, 0, 99),
		exactOrd,
		clampInt(r.ContextPenalty, 0, 99),
		clampInt(r.Tier, 0, 99),
		clampInt(r.AccentPenalty, 0, 99),
		clampInt(r.RolePriority, 0, 99),
		clampInt(r.SpanGap, 0, 9999),
		clampInt(r.FirstPos, 0, 9999),
		clampInt(r.UnmatchedTokens, 0, 9999),
		editorial,
		r.RecipeID,
	)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

type rankedRecipe struct {
	recipe Recipe
	rank   RecipeRank
	hasKey bool
}

type tokenCandidate struct {
	pos         int
	accentExact bool
}

type seqMatch struct {
	tier            int
	accentPenalty   int
	spanGap         int
	firstPos        int
	unmatchedTokens int
}

func (m seqMatch) betterThan(other seqMatch) bool {
	if m.tier != other.tier {
		return m.tier < other.tier
	}
	if m.accentPenalty != other.accentPenalty {
		return m.accentPenalty < other.accentPenalty
	}
	if m.spanGap != other.spanGap {
		return m.spanGap < other.spanGap
	}
	if m.firstPos != other.firstPos {
		return m.firstPos < other.firstPos
	}
	return m.unmatchedTokens < other.unmatchedTokens
}

// matchTokenFn selects between strict (Level 1) and relaxed (Level 2) token matching.
type matchTokenFn func(query, target textnorm.SearchToken) (matched bool, accentExact bool)

type matchTokenCtxFn func(query, target textnorm.SearchToken, queryTokens, targetTokens []textnorm.SearchToken, qi, ti int) (matched bool, accentExact bool)

func wrapMatchFn(fn matchTokenFn) matchTokenCtxFn {
	return func(query, target textnorm.SearchToken, _, _ []textnorm.SearchToken, _, _ int) (bool, bool) {
		return fn(query, target)
	}
}

// culinaryAccentHints disambiguates common unaccented Vietnamese food phrases for
// ranking only (never excluding valid matches). For example, when a user types
// unaccented "ca kho", dishes with "cá" (fish) rank ahead of "cà" (eggplant/tomato).
type culinaryAccentHint struct {
	partnerFolded string
	preferredRaw  map[string]bool
}

var culinaryTokenHints = map[string][]culinaryAccentHint{
	"ca": {
		{partnerFolded: "kho", preferredRaw: map[string]bool{"cá": true}},
		{partnerFolded: "chua", preferredRaw: map[string]bool{"cà": true}},
		{partnerFolded: "tim", preferredRaw: map[string]bool{"cà": true}},
		{partnerFolded: "loc", preferredRaw: map[string]bool{"cá": true}},
		{partnerFolded: "ro", preferredRaw: map[string]bool{"cá": true}},
	},
	"bo": {
		{partnerFolded: "kho", preferredRaw: map[string]bool{"bò": true}},
		{partnerFolded: "xao", preferredRaw: map[string]bool{"bò": true}},
	},
	"dua": {
		{partnerFolded: "nuoc", preferredRaw: map[string]bool{"dừa": true}},
		{partnerFolded: "leo", preferredRaw: map[string]bool{"dưa": true}},
		{partnerFolded: "chuot", preferredRaw: map[string]bool{"dưa": true}},
	},
	"nuoc": {
		{partnerFolded: "dua", preferredRaw: map[string]bool{"nước": true}},
	},
	"dau": {
		{partnerFolded: "hu", preferredRaw: map[string]bool{"đậu": true}},
		{partnerFolded: "phu", preferredRaw: map[string]bool{"đậu": true}},
	},
	"hu": {
		{partnerFolded: "dau", preferredRaw: map[string]bool{"hũ": true, "hủ": true}},
	},
	"kho": {
		{partnerFolded: "qua", preferredRaw: map[string]bool{"khổ": true}},
	},
}

func computeContextPenalty(queryTokens, targetTokens []textnorm.SearchToken, matchFn matchTokenFn) int {
	if len(queryTokens) < 2 || textnorm.HasAnyAccent(queryTokens) {
		return 0
	}
	foldedSet := make(map[string]struct{}, len(queryTokens))
	for _, qt := range queryTokens {
		foldedSet[qt.Folded] = struct{}{}
	}
	penalty := 0
	for _, qt := range queryTokens {
		hints, ok := culinaryTokenHints[qt.Folded]
		if !ok {
			continue
		}
		var preferred map[string]bool
		for _, h := range hints {
			if _, present := foldedSet[h.partnerFolded]; present {
				preferred = h.preferredRaw
				break
			}
		}
		if len(preferred) == 0 {
			continue
		}
		matchedPreferred := false
		for _, tt := range targetTokens {
			if m, _ := matchFn(qt, tt); m && preferred[tt.Raw] {
				matchedPreferred = true
				break
			}
		}
		if !matchedPreferred {
			penalty++
		}
	}
	return penalty
}

// matchTitle evaluates all queryTokens against rec's title tokens.
func matchTitle(queryTokens []textnorm.SearchToken, doc SearchDocument, rec Recipe) (RecipeRank, bool) {
	return matchTitleWith(queryTokens, doc, rec, textnorm.MatchSearchToken)
}

func matchTitleWithCtx(queryTokens []textnorm.SearchToken, doc SearchDocument, rec Recipe, matchFn matchTokenCtxFn) (RecipeRank, bool) {
	m, ok := matchTokenSequenceWithCtx(queryTokens, doc.TitleTokens, matchFn)
	if !ok {
		return RecipeRank{}, false
	}
	return RecipeRank{
		Scope:           SearchScopeTitle,
		MatchKind:       0,
		Tier:            m.tier,
		ContextPenalty:  computeContextPenaltyCtx(queryTokens, doc.TitleTokens, matchFn),
		AccentPenalty:   m.accentPenalty,
		RolePriority:    0,
		SpanGap:         m.spanGap,
		FirstPos:        m.firstPos,
		UnmatchedTokens: m.unmatchedTokens,
		EditorialOrder:  rec.EditorialOrder,
		RecipeID:        rec.ID,
	}, true
}

func computeContextPenaltyCtx(queryTokens, targetTokens []textnorm.SearchToken, matchFn matchTokenCtxFn) int {
	if len(queryTokens) < 2 || textnorm.HasAnyAccent(queryTokens) {
		return 0
	}
	foldedSet := make(map[string]struct{}, len(queryTokens))
	for _, qt := range queryTokens {
		foldedSet[qt.Folded] = struct{}{}
	}
	penalty := 0
	for qi, qt := range queryTokens {
		hints, ok := culinaryTokenHints[qt.Folded]
		if !ok {
			continue
		}
		var preferred map[string]bool
		for _, h := range hints {
			if _, present := foldedSet[h.partnerFolded]; present {
				preferred = h.preferredRaw
				break
			}
		}
		if len(preferred) == 0 {
			continue
		}
		matchedPreferred := false
		for ti, tt := range targetTokens {
			if m, _ := matchFn(qt, tt, queryTokens, targetTokens, qi, ti); m && preferred[tt.Raw] {
				matchedPreferred = true
				break
			}
		}
		if !matchedPreferred {
			penalty++
		}
	}
	return penalty
}

func matchTitleWith(queryTokens []textnorm.SearchToken, doc SearchDocument, rec Recipe, matchFn matchTokenFn) (RecipeRank, bool) {
	return matchTitleWithCtx(queryTokens, doc, rec, wrapMatchFn(matchFn))
}

// matchIngredients evaluates queryTokens against doc.Ingredients.
// When allowMultiIngredient is false (used by scope=auto fallback), every query token
// must match within a single ingredient name/display name/alias entry.
// When allowMultiIngredient is true (used by explicit scope=ingredient), single-ingredient
// matches still rank strictly above multi-ingredient matches.
func matchIngredients(queryTokens []textnorm.SearchToken, doc SearchDocument, rec Recipe, allowMultiIngredient bool) (RecipeRank, bool) {
	return matchIngredientsWith(queryTokens, doc, rec, allowMultiIngredient, textnorm.MatchSearchToken)
}

func matchIngredientsWith(queryTokens []textnorm.SearchToken, doc SearchDocument, rec Recipe, allowMultiIngredient bool, matchFn matchTokenFn) (RecipeRank, bool) {
	return matchIngredientsWithCtx(queryTokens, doc, rec, allowMultiIngredient, wrapMatchFn(matchFn))
}

func matchIngredientsWithCtx(queryTokens []textnorm.SearchToken, doc SearchDocument, rec Recipe, allowMultiIngredient bool, matchFn matchTokenCtxFn) (RecipeRank, bool) {
	var best RecipeRank
	found := false

	for _, term := range doc.Ingredients {
		m, ok := matchTokenSequenceWithCtx(queryTokens, term.Tokens, matchFn)
		if !ok {
			continue
		}
		cand := RecipeRank{
			Scope:           SearchScopeIngredient,
			MatchKind:       0,
			Tier:            m.tier,
			ContextPenalty:  computeContextPenaltyCtx(queryTokens, term.Tokens, matchFn),
			AccentPenalty:   m.accentPenalty,
			RolePriority:    rolePriority(term.Role),
			SpanGap:         m.spanGap,
			FirstPos:        m.firstPos,
			UnmatchedTokens: m.unmatchedTokens,
			EditorialOrder:  rec.EditorialOrder,
			RecipeID:        rec.ID,
		}
		if !found || cand.Compare(best) < 0 {
			best = cand
			found = true
		}
	}
	if found || !allowMultiIngredient {
		return best, found
	}

	// Multi-ingredient match: every query token must match somewhere in at least one ingredient term.
	totalPenalty := 0
	worstRole := 0
	matchedIngCount := 0
	for qi, qt := range queryTokens {
		tokenMatched := false
		bestTokenPenalty := 1
		bestTokenRole := 4
		for _, term := range doc.Ingredients {
			for ti, tt := range term.Tokens {
				ok, exact := matchFn(qt, tt, queryTokens, term.Tokens, qi, ti)
				if !ok {
					continue
				}
				p := 0
				if !exact {
					p = 1
				}
				rp := rolePriority(term.Role)
				if !tokenMatched || p < bestTokenPenalty || (p == bestTokenPenalty && rp < bestTokenRole) {
					tokenMatched = true
					bestTokenPenalty = p
					bestTokenRole = rp
				}
			}
		}
		if !tokenMatched {
			return RecipeRank{}, false
		}
		totalPenalty += bestTokenPenalty
		if bestTokenRole > worstRole {
			worstRole = bestTokenRole
		}
		matchedIngCount++
	}

	return RecipeRank{
		Scope:           SearchScopeIngredient,
		MatchKind:       1,
		Tier:            5,
		ContextPenalty:  0,
		AccentPenalty:   totalPenalty,
		RolePriority:    worstRole,
		SpanGap:         0,
		FirstPos:        0,
		UnmatchedTokens: len(doc.Ingredients) - matchedIngCount,
		EditorialOrder:  rec.EditorialOrder,
		RecipeID:        rec.ID,
	}, true
}

func matchTokenSequence(queryTokens, targetTokens []textnorm.SearchToken) (seqMatch, bool) {
	return matchTokenSequenceWithCtx(queryTokens, targetTokens, wrapMatchFn(textnorm.MatchSearchToken))
}

func matchTokenSequenceWith(queryTokens, targetTokens []textnorm.SearchToken, matchFn matchTokenFn) (seqMatch, bool) {
	return matchTokenSequenceWithCtx(queryTokens, targetTokens, wrapMatchFn(matchFn))
}

func matchTokenSequenceWithCtx(queryTokens, targetTokens []textnorm.SearchToken, matchFn matchTokenCtxFn) (seqMatch, bool) {
	qn := len(queryTokens)
	tn := len(targetTokens)
	if qn == 0 || tn < qn {
		return seqMatch{}, false
	}

	// Fast precompute candidate positions per query token and fail fast if any token is absent.
	cands := make([][]tokenCandidate, qn)
	for qi, qt := range queryTokens {
		for ti, tt := range targetTokens {
			ok, exact := matchFn(qt, tt, queryTokens, targetTokens, qi, ti)
			if ok {
				cands[qi] = append(cands[qi], tokenCandidate{pos: ti, accentExact: exact})
			}
		}
		if len(cands[qi]) == 0 {
			return seqMatch{}, false
		}
	}

	unmatched := tn - qn

	// Tier 0 (exact), Tier 1 (starts with phrase), Tier 2 (contains exact phrase).
	bestPhrase := seqMatch{}
	foundPhrase := false
	for start := 0; start <= tn-qn; start++ {
		penalty := 0
		ok := true
		for qi := 0; qi < qn; qi++ {
			matched, exact := matchFn(queryTokens[qi], targetTokens[start+qi], queryTokens, targetTokens, qi, start+qi)
			if !matched {
				ok = false
				break
			}
			if !exact {
				penalty++
			}
		}
		if !ok {
			continue
		}
		tier := 2
		if tn == qn {
			tier = 0
		} else if start == 0 {
			tier = 1
		}
		cand := seqMatch{
			tier:            tier,
			accentPenalty:   penalty,
			spanGap:         0,
			firstPos:        start,
			unmatchedTokens: unmatched,
		}
		if !foundPhrase || cand.betterThan(bestPhrase) {
			bestPhrase = cand
			foundPhrase = true
		}
	}
	if foundPhrase {
		return bestPhrase, true
	}

	// Tier 3: all query tokens match in order (non-contiguous subsequence).
	if m, ok := findBestOrderedSubsequence(cands, unmatched); ok {
		return m, true
	}

	// Tier 4: all query tokens match in different order (distinct token positions).
	if m, ok := findBestUnorderedMatch(cands, tn, unmatched); ok {
		return m, true
	}

	return seqMatch{}, false
}

func findBestOrderedSubsequence(cands [][]tokenCandidate, unmatched int) (seqMatch, bool) {
	qn := len(cands)
	var best seqMatch
	found := false
	visited := 0
	const maxNodes = 256

	var dfs func(qi, prevPos, firstPos, penalty int)
	dfs = func(qi, prevPos, firstPos, penalty int) {
		if visited >= maxNodes {
			return
		}
		visited++
		if qi == qn {
			gap := (prevPos - firstPos) - (qn - 1)
			cand := seqMatch{
				tier:            3,
				accentPenalty:   penalty,
				spanGap:         gap,
				firstPos:        firstPos,
				unmatchedTokens: unmatched,
			}
			if !found || cand.betterThan(best) {
				best = cand
				found = true
			}
			return
		}
		for _, c := range cands[qi] {
			if qi > 0 && c.pos <= prevPos {
				continue
			}
			fp := firstPos
			if qi == 0 {
				fp = c.pos
			}
			p := penalty
			if !c.accentExact {
				p++
			}
			dfs(qi+1, c.pos, fp, p)
		}
	}
	dfs(0, -1, 0, 0)
	return best, found
}

func findBestUnorderedMatch(cands [][]tokenCandidate, targetLen, unmatched int) (seqMatch, bool) {
	qn := len(cands)
	used := make([]bool, targetLen)
	var best seqMatch
	found := false
	visited := 0
	const maxNodes = 256

	// Order search by fewest candidates first for fast pruning.
	order := make([]int, qn)
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		return len(cands[order[i]]) < len(cands[order[j]])
	})

	var dfs func(idx, minPos, maxPos, penalty int)
	dfs = func(idx, minPos, maxPos, penalty int) {
		if visited >= maxNodes {
			return
		}
		visited++
		if idx == qn {
			gap := (maxPos - minPos) - (qn - 1)
			if gap < 0 {
				gap = 0
			}
			cand := seqMatch{
				tier:            4,
				accentPenalty:   penalty,
				spanGap:         gap,
				firstPos:        minPos,
				unmatchedTokens: unmatched,
			}
			if !found || cand.betterThan(best) {
				best = cand
				found = true
			}
			return
		}
		qi := order[idx]
		for _, c := range cands[qi] {
			if used[c.pos] {
				continue
			}
			used[c.pos] = true
			lo, hi := minPos, maxPos
			if idx == 0 {
				lo, hi = c.pos, c.pos
			} else {
				if c.pos < lo {
					lo = c.pos
				}
				if c.pos > hi {
					hi = c.pos
				}
			}
			p := penalty
			if !c.accentExact {
				p++
			}
			dfs(idx+1, lo, hi, p)
			used[c.pos] = false
		}
	}
	dfs(0, 0, 0, 0)
	return best, found
}

func sortRankedRecipes(items []rankedRecipe, sortMode string) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if sortMode == "quickest" {
			ma := int(^uint(0) >> 1)
			if a.recipe.TotalMinutes != nil {
				ma = *a.recipe.TotalMinutes
			}
			mb := int(^uint(0) >> 1)
			if b.recipe.TotalMinutes != nil {
				mb = *b.recipe.TotalMinutes
			}
			if ma != mb {
				return ma < mb
			}
		}
		if a.hasKey && b.hasKey {
			if c := a.rank.Compare(b.rank); c != 0 {
				return c < 0
			}
		}
		if a.recipe.EditorialOrder != b.recipe.EditorialOrder {
			return a.recipe.EditorialOrder < b.recipe.EditorialOrder
		}
		return a.recipe.ID < b.recipe.ID
	})
}

func prepareSearchQueryTokens(rawQuery string) []textnorm.SearchToken {
	return textnorm.DeduplicateSearchTokens(textnorm.TokenizeSearch(rawQuery))
}
