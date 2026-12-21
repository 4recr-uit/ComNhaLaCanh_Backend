package chat

import (
	"regexp"
	"strings"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/recommendation"
	"comnhalacanh-backend/internal/textnorm"
)

// Only accept complete title slots. A short known title must not silently
// replace a more specific (possibly unknown) variant.
var (
	reference    = regexp.MustCompile(`\b(?:mon|cong thuc|cach lam|cach nau) (?:nay|do)\b`)
	titlePrefix  = regexp.MustCompile(`^(?:(?:ban|bep|hay|xin|vui long|toi muon|minh muon|cho minh|cho toi|chi minh|chi toi|huong dan|doi sang|chuyen sang|xem|cach nau|cach lam|cac buoc lam|cac buoc nau|cong thuc|nguyen lieu|thanh phan|meo|thoi gian nau|dinh duong|cua|cho|mon|nau|lam) )+`)
	titleSuffix  = regexp.MustCompile(`(?: (?:cho \d+ (?:nguoi|phan|suat)|lam the nao|lam nhu the nao|nau nhu the nao|nhu the nao|lam sao|nau sao|can nguyen lieu gi|can nhung nguyen lieu gi|can nhung gi|gom nhung gi|co bao nhieu calo|bao nhieu calo|mat bao lau|nau bao lau|bao lau|co du khong|nhe|voi|duoc khong|giup minh|giup toi))+$`)
	namedRequest = regexp.MustCompile(`\b(?:cach nau|cach lam|cong thuc|doi sang|chuyen sang|huong dan nau|huong dan lam) .+`)
	followUp     = regexp.MustCompile(`\b(mon nay|mon do|buoc [0-9]+|buoc tiep|nguyen lieu|meo|bao lau|bao nhieu calo|con thieu|cach lam|cach nau)\b`)
	suggestion   = regexp.MustCompile(`\b(goi y mon|hom nay nau gi|an gi hom nay|nau mon gi|doi mon|nau gi voi)\b`)
)

func findTitle(idx *catalog.RecipeIndex, msg string) ([]*catalog.Recipe, string) {
	words := catalog.TitleWords(msg)
	q := textnorm.Normalize(words)
	if rows := idx.ByTitle(words); len(rows) > 0 {
		return rows, q
	}
	tokens := strings.Fields(words)
	first := len(strings.Fields(titlePrefix.FindString(q)))
	last := len(tokens) - len(strings.Fields(titleSuffix.FindString(q)))
	// Try progressively shorter prefixes so that titles beginning in "món"
	// or "nấu" can still win. Do not drop arbitrary words from the title.
	for _, end := range []int{len(tokens), last} {
		for start := 0; start <= min(first, 12) && start < end; start++ {
			if rows := idx.ByTitle(strings.Join(tokens[start:end], " ")); len(rows) > 0 {
				return rows, q
			}
		}
		if last == len(tokens) {
			break
		}
	}
	return nil, q
}

func resolveRecipe(idx *catalog.RecipeIndex, req Request, history []HistoryTurn,
	ingredients map[string]catalog.Ingredient, avoided map[string]struct{}) (*catalog.Recipe, *Response, error) {
	current := idx.ByID(req.RecipeID)
	if req.RecipeID != "" && current == nil {
		return nil, nil, ErrRecipeNotFound
	}
	rows, q := findTitle(idx, req.Message)
	if len(rows) == 0 {
		if suggestion.MatchString(q) {
			return nil, nil, nil
		}
		if namedRequest.MatchString(q) && !reference.MatchString(q) {
			return nil, &Response{TurnID: strings.TrimSpace(req.TurnID), Reply: "Bếp chưa xác định được món. Bạn cho mình tên cụ thể của một công thức nhé.", Recipes: []catalog.RecipeSummary{}}, nil
		}
		if current != nil {
			rows = []*catalog.Recipe{current}
		} else if followUp.MatchString(q) {
			for n := len(history) - 1; n >= 0; n-- {
				if history[n].Role != "user" {
					continue
				}
				previous, prevQ := findTitle(idx, history[n].Content)
				if len(previous) > 0 {
					rows = previous
					break
				}
				if !followUp.MatchString(prevQ) || namedRequest.MatchString(prevQ) {
					break
				}
			}
		}
	}
	if len(rows) == 0 {
		return nil, nil, nil
	}

	var allowed []*catalog.Recipe
	for _, r := range rows {
		if recommendation.ContainsAvoidedIngredient(*r, ingredients, avoided) {
			if current == r {
				return nil, nil, ErrRecipeAvoided
			}
			continue
		}
		if current == r {
			return current, nil, nil
		}
		allowed = append(allowed, r)
	}
	switch len(allowed) {
	case 0:
		return nil, nil, ErrRecipeAvoided
	case 1:
		return allowed[0], nil, nil
	}
	cards := make([]catalog.RecipeSummary, 0, 3)
	for _, r := range allowed[:min(3, len(allowed))] {
		cards = append(cards, r.ToSummary())
	}
	return nil, &Response{TurnID: strings.TrimSpace(req.TurnID), Reply: "Có nhiều công thức cùng tên. Bạn chọn một phiên bản bên dưới nhé.", Recipes: cards}, nil
}

// Match only unqualified recipe lookups. Never echo instructions, upstream
// error bodies, amounts or nutritional claims when the gateway is unavailable.
func cardLookup(msg, title string) bool {
	q := textnorm.Normalize(catalog.TitleWords(msg))
	name := textnorm.Normalize(catalog.TitleWords(title))
	for _, prefix := range []string{"", "cach nau", "cach lam", "huong dan cach nau", "huong dan cach lam", "cong thuc", "nguyen lieu"} {
		if q != "" && q == prefix || q == strings.TrimSpace(prefix+" "+name) {
			return true
		}
	}
	return false
}
