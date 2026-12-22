package catalog

import (
	"sort"
	"strings"

	"comnhalacanh-backend/internal/textnorm"
)

// ingredientRankKey orders ingredient search results. A lower tier ranks first;
// within a tier, accent-respecting matches come first, then the ingredient that
// appears in more distinct recipes, then ID for a stable order.
type ingredientRankKey struct {
	tier    int
	accent  bool
	recipes int
	id      string
}

func (a ingredientRankKey) less(b ingredientRankKey) bool {
	if a.tier != b.tier {
		return a.tier < b.tier
	}
	if a.accent != b.accent {
		return a.accent
	}
	if a.recipes != b.recipes {
		return a.recipes > b.recipes
	}
	return a.id < b.id
}

// rankIngredients sorts matches in place by relevance to query. recipeCounts maps
// ingredient ID to the number of distinct recipes using it. The function is pure
// so MemoryStore and PostgresStore produce identical orderings.
func rankIngredients(query string, matches []Ingredient, recipeCounts map[string]int) {
	type ranked struct {
		ing Ingredient
		key ingredientRankKey
	}
	items := make([]ranked, len(matches))

	if len(textnorm.Tokenize(query)) == 0 {
		for i, ing := range matches {
			items[i] = ranked{ing: ing, key: ingredientRankKey{recipes: recipeCounts[ing.ID], id: ing.ID}}
		}
	} else {
		q := newRankQuery(query)
		for i, ing := range matches {
			tier, accent := q.classify(ing)
			items[i] = ranked{ing: ing, key: ingredientRankKey{tier: tier, accent: accent, recipes: recipeCounts[ing.ID], id: ing.ID}}
		}
	}

	sort.Slice(items, func(i, j int) bool { return items[i].key.less(items[j].key) })
	for i := range items {
		matches[i] = items[i].ing
	}
}

// rankQuery holds the query in its accent-preserving and accent-folded forms.
type rankQuery struct {
	raw       string
	fold      string
	rawTerms  []string
	foldTerms []string
}

func newRankQuery(query string) rankQuery {
	raw := textnorm.NormalizePreservingAccents(query)
	fold := textnorm.NormalizeFolded(query)
	return rankQuery{
		raw:       raw,
		fold:      fold,
		rawTerms:  strings.Fields(raw),
		foldTerms: strings.Fields(fold),
	}
}

// classify returns the best tier for ing and whether the match respects accents.
func (q rankQuery) classify(ing Ingredient) (int, bool) {
	nameRaw := textnorm.NormalizePreservingAccents(ing.Name)
	nameFold := textnorm.NormalizeFolded(ing.Name)
	aliasRaw := make([]string, 0, len(ing.Aliases))
	aliasFold := make([]string, 0, len(ing.Aliases))
	for _, a := range ing.Aliases {
		if r := textnorm.NormalizePreservingAccents(a); r != "" {
			aliasRaw = append(aliasRaw, r)
			aliasFold = append(aliasFold, textnorm.NormalizeFolded(a))
		}
	}

	switch {
	case nameRaw == q.raw:
		return 1, true
	case nameFold == q.fold:
		return 2, false
	}
	if containsString(aliasRaw, q.raw, true) {
		return 3, true
	}
	if containsString(aliasFold, q.fold, true) {
		return 4, false
	}
	if startsWithPhrase(nameFold, q.fold) {
		return 5, startsWithPhrase(nameRaw, q.raw)
	}
	if containsPhrase(nameFold, q.fold) {
		return 6, containsPhrase(nameRaw, q.raw)
	}
	if containsString(aliasFold, q.fold, false) {
		return 7, containsString(aliasRaw, q.raw, false)
	}
	if matched, accent := q.allTermsWhole(nameRaw, nameFold, aliasRaw, aliasFold); matched {
		return 8, accent
	}
	return 9, false
}

// allTermsWhole reports whether every query term is a whole word in the name or in some single alias.
// accent is true when every term also matches with its diacritics.
func (q rankQuery) allTermsWhole(nameRaw, nameFold string, aliasRaw, aliasFold []string) (matched bool, accent bool) {
	accentOK := len(q.rawTerms) == len(q.foldTerms)
	for i, term := range q.foldTerms {
		if !containsPhrase(nameFold, term) && !containsString(aliasFold, term, false) {
			return false, false
		}
		if accentOK && !containsPhrase(nameRaw, q.rawTerms[i]) && !containsString(aliasRaw, q.rawTerms[i], false) {
			accentOK = false
		}
	}
	return true, accentOK
}

// containsString reports whether any value equals needle (exact=true) or contains it at word boundaries.
func containsString(values []string, needle string, exact bool) bool {
	for _, v := range values {
		if exact && v == needle {
			return true
		}
		if !exact && containsPhrase(v, needle) {
			return true
		}
	}
	return false
}

// startsWithPhrase reports whether hay begins with phrase at a word boundary.
func startsWithPhrase(hay, phrase string) bool {
	return phrase != "" && (hay == phrase || strings.HasPrefix(hay, phrase+" "))
}

// containsPhrase reports whether phrase occurs in hay starting and ending on word boundaries.
func containsPhrase(hay, phrase string) bool {
	if phrase == "" {
		return false
	}
	for start := 0; start <= len(hay); {
		i := strings.Index(hay[start:], phrase)
		if i < 0 {
			return false
		}
		i += start
		end := i + len(phrase)
		if (i == 0 || hay[i-1] == ' ') && (end == len(hay) || hay[end] == ' ') {
			return true
		}
		start = i + 1
	}
	return false
}

// countRecipesPerIngredient returns the number of distinct recipes that use each ingredient ID.
func countRecipesPerIngredient(recipes map[string]Recipe) map[string]int {
	counts := make(map[string]int)
	for _, rec := range recipes {
		seen := make(map[string]struct{}, len(rec.Ingredients))
		for _, line := range rec.Ingredients {
			if _, ok := seen[line.IngredientID]; ok {
				continue
			}
			seen[line.IngredientID] = struct{}{}
			counts[line.IngredientID]++
		}
	}
	return counts
}
