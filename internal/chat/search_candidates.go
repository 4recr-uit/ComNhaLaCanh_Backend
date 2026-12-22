package chat

import (
	"context"
	"regexp"
	"strings"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/recommendation"
	"comnhalacanh-backend/internal/textnorm"
)

const (
	maxSearchWords = 8  // longest phrase searched; also bounds the number of searches
	searchPageSize = 12 // extra rows so that avoided recipes can be dropped
)

var (
	// "các món ăn làm từ ức gà", "nấu gì với ức gà", "gợi ý món có tôm"
	ingredientLead = regexp.MustCompile(`^.*?\b(?:mon|gi)\b.*?\b(?:tu|voi|co|bang) `)
	// A negated question ("món không có tôm") must not search for the unwanted food.
	negated = regexp.MustCompile(`\b(?:khong|chang|dung|tranh|kieng|di ung|tru|ngoai)\b`)
)

// searchPhrase returns the part of msg that names a dish or an ingredient, accents kept.
func searchPhrase(msg string) []string {
	tokens := strings.Fields(catalog.TitleWords(msg))
	fold := func() string { return textnorm.Normalize(strings.Join(tokens, " ")) }
	tokens = tokens[:len(tokens)-len(strings.Fields(titleSuffix.FindString(fold())))]
	if negated.MatchString(fold()) {
		return nil
	}
	if lead := ingredientLead.FindString(fold()); lead != "" {
		tokens = tokens[len(strings.Fields(lead)):]
	} else {
		tokens = tokens[len(strings.Fields(titlePrefix.FindString(fold()))):]
	}
	return tokens[:min(len(tokens), maxSearchWords)]
}

// searchCandidates finds catalog recipes close to a question that matched no exact title.
// Trailing words are dropped until something matches, so "bún mắm miền tây" finds "Bún mắm".
// Recipes that contain an avoided ingredient are never returned.
func (s *Service) searchCandidates(ctx context.Context, idx *catalog.RecipeIndex, req Request, servings int) ([]recommendation.RecipeMatch, error) {
	tokens := searchPhrase(req.Message)
	for n := len(tokens); n >= min(2, len(tokens)) && n > 0; n-- {
		page, err := s.store.ListRecipes(ctx, catalog.RecipeFilter{Query: strings.Join(tokens[:n], " "), PageSize: searchPageSize})
		if err != nil {
			return nil, err
		}
		if len(page.Items) == 0 {
			continue
		}
		return s.evaluateCandidates(ctx, idx, page.Items, req, servings)
	}
	return nil, nil
}

func (s *Service) evaluateCandidates(ctx context.Context, idx *catalog.RecipeIndex, items []catalog.RecipeSummary, req Request, servings int) ([]recommendation.RecipeMatch, error) {
	recipes := make([]*catalog.Recipe, 0, len(items))
	var ids []string
	for _, item := range items {
		rec := idx.ByID(item.ID)
		if rec == nil {
			continue
		}
		recipes = append(recipes, rec)
		for _, line := range rec.Ingredients {
			ids = append(ids, line.IngredientID)
		}
	}
	for _, item := range req.Pantry {
		ids = append(ids, item.IngredientID)
	}
	detail, err := s.store.GetIngredientsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	matches := make([]recommendation.RecipeMatch, 0, maxCandidates)
	for _, rec := range recipes {
		match, blocked := recommendation.EvaluateWithIngredients(*rec, detail, recommendation.Request{
			Pantry: req.Pantry, Servings: servings, Taste: req.Taste,
		})
		if blocked {
			continue
		}
		if matches = append(matches, match); len(matches) == maxCandidates {
			break
		}
	}
	return matches, nil
}
