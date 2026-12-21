package catalog

import (
	"context"
	"regexp"
	"strings"

	"comnhalacanh-backend/internal/textnorm"
	"golang.org/x/text/unicode/norm"
)

// RecipeIndex is immutable and lives for exactly one catalog snapshot.
type RecipeIndex struct {
	byID    map[string]*Recipe
	byTitle map[string][]*Recipe
}

var punctuation = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func TitleWords(text string) string {
	return strings.TrimSpace(punctuation.ReplaceAllString(strings.ToLower(norm.NFC.String(text)), " "))
}

func indexTitles(rows []Recipe) *RecipeIndex {
	idx := &RecipeIndex{make(map[string]*Recipe, len(rows)), make(map[string][]*Recipe, len(rows))}
	for n := range rows {
		r := &rows[n]
		idx.byID[r.ID] = r
		key := textnorm.Normalize(TitleWords(r.Title))
		if key != "" {
			idx.byTitle[key] = append(idx.byTitle[key], r)
		}
	}
	return idx
}

func (idx *RecipeIndex) ByID(id string) *Recipe { return idx.byID[id] }

// ByTitle preserves collisions for unaccented input. Accents can disambiguate
// variants, but never use catalog order to choose between identical titles.
func (idx *RecipeIndex) ByTitle(words string) []*Recipe {
	key := textnorm.Normalize(words)
	rows := idx.byTitle[key]
	if key == words || len(rows) < 2 {
		return rows
	}
	var exact []*Recipe
	for _, r := range rows {
		if TitleWords(r.Title) == words {
			exact = append(exact, r)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return rows
}

// ChatData returns a title lookup and the corresponding ingredient snapshot.
func ChatData(ctx context.Context, store Store) (*RecipeIndex, map[string]Ingredient, error) {
	switch s := store.(type) {
	case *PostgresStore:
		snap, err := s.snapshot(ctx)
		if err != nil {
			return nil, nil, err
		}
		return snap.titles, snap.ingredients, nil
	case *MemoryStore:
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.titles, s.chatIngredients, nil
	default:
		rows, ings, err := MatchData(ctx, store)
		if err != nil {
			return nil, nil, err
		}
		return indexTitles(rows), ings, nil
	}
}
