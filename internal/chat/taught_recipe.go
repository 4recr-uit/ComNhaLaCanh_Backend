package chat

import (
	"regexp"
	"strings"

	"comnhalacanh-backend/internal/catalog"
)

const (
	maxOpeningWords = 80 // the dish is named before its ingredients
	maxTitleWords   = 12
	maxTaughtCards  = 2 // several recipes can share one title
)

// The opening of a reply ends at the ingredient list or the first list item.
var openingEnd = regexp.MustCompile(`(?im)^\s*(?:[•*–-]|\d+[.)])\s|nguyên liệu\s*:|cách làm\s*:`)

// taughtRecipes finds the catalog recipes whose title the reply opens with. The model sometimes
// teaches a dish that was not among the candidates it received, so it cannot cite its ID.
// Accents must match, and the longest title wins ("Gà kho gừng" over "Gà kho").
func taughtRecipes(idx *catalog.RecipeIndex, reply string) []*catalog.Recipe {
	if end := openingEnd.FindStringIndex(reply); end != nil {
		reply = reply[:end[0]]
	}
	words := strings.Fields(catalog.TitleWords(reply))
	words = words[:min(len(words), maxOpeningWords)]
	for n := min(maxTitleWords, len(words)); n >= 2; n-- {
		for i := 0; i+n <= len(words); i++ {
			phrase := strings.Join(words[i:i+n], " ")
			for _, title := range []string{phrase, regionalVariant(phrase)} {
				if title == "" {
					continue
				}
				var found []*catalog.Recipe
				for _, r := range idx.ByTitle(title) {
					if catalog.TitleWords(r.Title) == title && len(found) < maxTaughtCards {
						found = append(found, r)
					}
				}
				if len(found) > 0 {
					return found
				}
			}
		}
	}
	return nil
}
