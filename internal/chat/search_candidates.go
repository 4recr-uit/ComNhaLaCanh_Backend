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
	maxSearchWords = 8  // longest food phrase searched; also bounds the number of searches
	searchPageSize = 12 // extra rows so that avoided recipes can be dropped
)

var (
	// "các món ăn làm từ ức gà", "nấu gì với ức gà", "gợi ý món có tôm"
	ingredientLead = regexp.MustCompile(`^.*?\b(?:mon|gi)\b.*?\b(?:tu|voi|co|bang) `)
	// Everything up to the wish or cooking verb: "tui muốn ăn", "mình thèm", "hôm nay ăn", "có 600g".
	// It does not depend on how the speaker refers to themselves, so typos there are harmless.
	wishLead = regexp.MustCompile(`^(?:\S+ ){0,5}?(?:muon|them|thich|dinh|tinh|can|co|lam|nau|an) ` +
		`(?:(?:duoc|an|lam|nau|che bien|mon|may|cac|nhung|mot|vai|it|chut|them|\d+\S*|kg|g|gr|gam|gram|ky) )*`)
	// Trailing question or occasion: "… thì làm gì ngon", "… cho bữa tối", "… hôm nay".
	chatTail = regexp.MustCompile(` (?:(?:thi )?(?:lam|nau|an|che bien) (?:duoc )?(?:mon )?(?:gi|sao)\b.*` +
		`|cho (?:\d+|con|be|nguoi|bua|gia dinh|ca nha|toi nay|hom nay).*|(?:hom|toi|trua|sang) nay.*)$`)
	// Foods the user does not want ("món không có tôm") and complaints ("bị mặn") must not be searched for.
	unwantedCues = []string{"dị ứng", "không có", "không ăn", "không dùng", "không thích", "không muốn", "không chứa",
		"không được ăn", "đừng", "tránh", "kiêng", "ghét", "trừ", "ngoài", "bị"}
	// "tiểu đường" must not find sugar recipes.
	illness = regexp.MustCompile(`(?:đái tháo đường|tiểu đường|đường huyết|dai thao duong|tieu duong|duong huyet)`)
	// Greetings and thanks need no recipes unless they also ask for something.
	smallTalk   = regexp.MustCompile(`^(?:(?:xin )?chao|hello|hi|alo|cam on|tam biet)\b`)
	request     = regexp.MustCompile(`\b(?:gi|nau|an|mon|lam)\b`)
	unwantedEnd = map[string]bool{"thi": true, "nen": true, "nau": true, "lam": true, "goi": true, "giup": true, "xin": true, "nhung": true, "hom": true, "toi": true}
	// Words that name no food: "muốn ăn gì đó ngon" is an open question.
	openWords = regexp.MustCompile(`^(?:(?:gi|nao|do|day|thi|goi|y|mon|ngon|nhanh|gon|le|de|don|gian|re|la|mieng|nhe|bung|no|com|bua|toi|trua|sang|chieu|nay|hom|duoc|muon|them|thich|can|co|tui|minh|em)(?: |$))+$`)
	// Openings that no dish name starts with.
	wishStart = regexp.MustCompile(`^(?:muon|them|thich|can|co|dinh|tinh|an) `)
	// Questions that are about what is in the fridge.
	pantryQuestion = regexp.MustCompile(`\b(?:tu lanh|tu bep|co san|san co|dang co|con lai|nguyen lieu)\b`)
	particles      = map[string]bool{"nha": true, "nhé": true, "nhe": true, "nè": true, "đi": true, "quá": true, "ghê": true, "luôn": true, "à": true, "ạ": true, "rồi": true, "coi": true}
)

// foodQuery is the food named in a chat message. Tokens keep their accents.
type foodQuery struct {
	full []string // the message without its opening and closing phrases
	lead int      // words of full before the food itself; 0 when it starts with the food
	// named reports that the user asked for something specific, so unrelated dishes are no answer.
	named bool
}

func foldTokens(tokens []string) string { return textnorm.Normalize(strings.Join(tokens, " ")) }

// wantedWords returns the words of msg without the foods the user wants to avoid.
// Accents are compared when the message has them: "tự dưng" is not "đừng".
func wantedWords(msg string) []string {
	tokens := strings.Fields(illness.ReplaceAllString(catalog.TitleWords(msg), " "))
	plain := foldTokens(tokens) == strings.Join(tokens, " ")
	var out []string
	for i := 0; i < len(tokens); {
		end := i
		for _, cue := range unwantedCues {
			if plain {
				if cue == "đừng" || cue == "bị" { // also "dùng" and "bí" without accents
					continue
				}
				cue = textnorm.Normalize(cue)
			}
			if words := strings.Fields(cue); i+len(words) < len(tokens) && strings.Join(tokens[i:i+len(words)], " ") == cue {
				end = i + len(words)
				break
			}
		}
		if end == i {
			out = append(out, tokens[i])
			i++
			continue
		}
		for i = end; i < len(tokens) && !unwantedEnd[textnorm.Normalize(tokens[i])]; i++ {
		}
	}
	return out
}

// foodPhrases finds ingredient names anywhere in the message, for wordings parseFoodQuery does
// not know. Each food is followed by up to two more words first ("mực xào", then "mực").
func foodPhrases(tokens []string, ingredients map[string]catalog.Ingredient) []string {
	const longest = 4
	plain := foldTokens(tokens) == strings.Join(tokens, " ")
	spans := make(map[string]bool)
	for i := range tokens {
		for n := 1; n <= longest && i+n <= len(tokens); n++ {
			if span := tokens[i : i+n]; !openWords.MatchString(foldTokens(span)) {
				spans[strings.Join(span, " ")] = false
			}
		}
	}
	mark := func(name string) {
		name = textnorm.NormalizePreservingAccents(name)
		if plain {
			name = textnorm.Normalize(name)
		}
		if _, asked := spans[name]; asked {
			spans[name] = true
		}
	}
	for _, ing := range ingredients {
		mark(ing.Name)
		for _, alias := range ing.Aliases {
			mark(alias)
		}
	}
	var out []string
	for n := longest; n > 0; n-- { // longer names are more specific
		for i := 0; i+n <= len(tokens); i++ {
			if !spans[strings.Join(tokens[i:i+n], " ")] {
				continue
			}
			for end := min(i+n+2, len(tokens)); end >= i+n; end-- {
				out = append(out, strings.Join(tokens[i:end], " "))
			}
		}
	}
	return out
}

func parseFoodQuery(msg string) foodQuery {
	tokens := wantedWords(msg)
	named := namedRequest.MatchString(foldTokens(tokens))
	for n := -1; n != len(tokens); {
		n = len(tokens)
		tokens = tokens[:n-len(strings.Fields(titleSuffix.FindString(foldTokens(tokens))))]
		tokens = tokens[:len(tokens)-len(strings.Fields(chatTail.FindString(foldTokens(tokens))))]
		for len(tokens) > 1 && particles[tokens[len(tokens)-1]] {
			tokens = tokens[:len(tokens)-1]
		}
	}
	q := foldTokens(tokens)
	if lead := ingredientLead.FindString(q); lead != "" {
		tokens, named = tokens[len(strings.Fields(lead)):], true
	} else {
		tokens = tokens[len(strings.Fields(titlePrefix.FindString(q))):]
	}
	lead := 0
	if found := wishLead.FindString(foldTokens(tokens)); found != "" {
		lead, named = len(strings.Fields(found)), true
	}
	if openWords.MatchString(foldTokens(tokens[lead:])) || len(tokens) == lead {
		return foodQuery{}
	}
	return foodQuery{full: tokens[:min(len(tokens), lead+maxSearchWords)], lead: lead, named: named}
}

// phrases lists the searches to try, most specific first. The whole text goes first because dish
// names also contain cooking verbs ("canh cá nấu măng chua"). Then trailing words are dropped,
// so "bún mắm miền tây" finds "Bún mắm" and "tui muốn ăn thịt lợn" finds "thịt lợn".
func (f foodQuery) phrases() []string {
	var out []string
	add := func(tokens []string, shortest int) {
		for n := len(tokens); n >= max(1, shortest); n-- {
			out = append(out, strings.Join(tokens[:n], " "))
		}
	}
	if f.lead > 0 {
		if !wishStart.MatchString(foldTokens(f.full)) {
			add(f.full, f.lead+1)
		}
		add(f.full[f.lead:], 1)
		return out
	}
	add(f.full, min(2, len(f.full)))
	return out
}

// regionalVariant swaps the northern and southern words for pork. Titles use either one.
func regionalVariant(phrase string) string {
	words, changed := strings.Fields(phrase), false
	for i, w := range words {
		switch w {
		case "lợn", "lon":
			words[i], changed = "heo", true
		case "heo":
			words[i], changed = "lợn", true
		}
	}
	if !changed {
		return ""
	}
	return strings.Join(words, " ")
}

// searchCandidates finds catalog recipes close to a question that matched no exact title.
// Recipes that contain an avoided ingredient are never returned. usePantry reports whether
// pantry suggestions still suit the question when nothing was found: only when it names no food.
func (s *Service) searchCandidates(ctx context.Context, idx *catalog.RecipeIndex, ingredients map[string]catalog.Ingredient, req Request, servings int) (matches []recommendation.RecipeMatch, usePantry bool, err error) {
	food := parseFoodQuery(req.Message)
	if matches, err = s.searchPhrases(ctx, idx, food.phrases(), req, servings); err != nil || len(matches) > 0 {
		return matches, false, err
	}
	foods := foodPhrases(wantedWords(req.Message), ingredients)
	matches, err = s.searchPhrases(ctx, idx, foods[:min(len(foods), maxSearchWords)], req, servings)
	q := textnorm.Normalize(req.Message)
	usePantry = len(foods) == 0 && !food.named && (!smallTalk.MatchString(q) || request.MatchString(q)) || pantryQuestion.MatchString(q)
	return matches, usePantry, err
}

// searchPhrases returns the recipes for the first phrase that finds any.
func (s *Service) searchPhrases(ctx context.Context, idx *catalog.RecipeIndex, phrases []string, req Request, servings int) ([]recommendation.RecipeMatch, error) {
	for _, phrase := range phrases {
		var items []catalog.RecipeSummary
		for _, query := range []string{phrase, regionalVariant(phrase)} {
			if query == "" {
				continue
			}
			page, err := s.store.ListRecipes(ctx, catalog.RecipeFilter{Query: query, PageSize: searchPageSize})
			if err != nil {
				return nil, err
			}
			items = append(items, page.Items...)
		}
		if len(items) > 0 {
			return s.evaluateCandidates(ctx, idx, items, req, servings)
		}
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
