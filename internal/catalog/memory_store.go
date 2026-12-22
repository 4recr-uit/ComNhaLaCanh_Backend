package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	"sync"

	"comnhalacanh-backend/internal/textnorm"
)

// MemoryStore is an in-memory implementation of Store suitable for development,
// standalone mode without PostgreSQL, and fast deterministic tests.
type MemoryStore struct {
	titles          *RecipeIndex
	chatIngredients map[string]Ingredient
	mu              sync.RWMutex
	ingredients     map[string]Ingredient
	ingOrder        []string
	ingRecipeCounts map[string]int
	recipes         map[string]Recipe
	recOrder        []string
	searchDocs      map[string]SearchDocument
	collections     map[string]Collection
}

// NewMemoryStore creates an initialized MemoryStore populated with ds.
func NewMemoryStore(ds Dataset) (*MemoryStore, error) {
	s := &MemoryStore{
		ingredients: make(map[string]Ingredient),
		recipes:     make(map[string]Recipe),
		searchDocs:  make(map[string]SearchDocument),
		collections: make(map[string]Collection),
	}
	if err := s.UpsertDataset(context.Background(), ds); err != nil {
		return nil, err
	}
	return s, nil
}

// CheckReady verifies that the in-memory catalog has been populated.
func (s *MemoryStore) CheckReady(_ context.Context) error {
	if s == nil {
		return errors.New("memory store not initialized")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.ingredients) == 0 || len(s.recipes) == 0 {
		return errors.New("memory catalog is empty")
	}
	return nil
}

// UpsertDataset validates and idempotently replaces/adds catalog records without duplicating entries.
func (s *MemoryStore) UpsertDataset(_ context.Context, ds Dataset) error {
	if err := ValidateAndNormalizeDataset(&ds); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, ing := range ds.Ingredients {
		if _, exists := s.ingredients[ing.ID]; !exists {
			s.ingOrder = append(s.ingOrder, ing.ID)
		}
		s.ingredients[ing.ID] = withDerivedAvoidTags(cloneIngredient(ing))
	}

	for _, rec := range ds.Recipes {
		if _, exists := s.recipes[rec.ID]; !exists {
			s.recOrder = append(s.recOrder, rec.ID)
		}
		s.recipes[rec.ID] = cloneRecipe(rec)
	}

	for _, col := range ds.Collections {
		s.collections[col.ID] = col
	}
	// Upserts replace complete ingredient and recipe values. Readers can
	// continue using the previous snapshot after releasing the store lock.
	rows := make([]Recipe, 0, len(s.recOrder))
	for _, id := range s.recOrder {
		rows = append(rows, s.recipes[id])
	}
	s.titles = indexTitles(rows)
	s.ingRecipeCounts = countRecipesPerIngredient(s.recipes)
	s.chatIngredients = maps.Clone(s.ingredients)
	s.searchDocs = make(map[string]SearchDocument, len(s.recipes))
	for id, rec := range s.recipes {
		s.searchDocs[id] = BuildSearchDocument(rec, s.ingredients)
	}

	return nil
}

// SearchIngredients matches query terms against ingredient name, aliases, and state label (accent-insensitive),
// then ranks all matches before truncating to limit.
func (s *MemoryStore) SearchIngredients(_ context.Context, query string, limit int) ([]Ingredient, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	terms := textnorm.Tokenize(query)

	s.mu.RLock()
	defer s.mu.RUnlock()

	matches := make([]Ingredient, 0, len(s.ingOrder))
	for _, id := range s.ingOrder {
		ing := s.ingredients[id]
		if len(terms) == 0 || textnorm.ContainsAllTerms(ing.SearchName, terms) {
			matches = append(matches, ing)
		}
	}
	rankIngredients(query, matches, s.ingRecipeCounts)
	if len(matches) > limit {
		matches = matches[:limit]
	}

	out := make([]Ingredient, 0, len(matches))
	for _, ing := range matches {
		out = append(out, cloneIngredient(ing))
	}
	return out, nil
}

// GetIngredientsByIDs returns a map of found ingredients keyed by ID.
func (s *MemoryStore) GetIngredientsByIDs(_ context.Context, ids []string) (map[string]Ingredient, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make(map[string]Ingredient, len(ids))
	for _, id := range ids {
		if ing, ok := s.ingredients[id]; ok {
			out[id] = cloneIngredient(ing)
		}
	}
	return out, nil
}

// GetRecipe returns a full recipe by ID or ErrNotFound.
func (s *MemoryStore) GetRecipe(_ context.Context, id string) (Recipe, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rec, ok := s.recipes[id]
	if !ok {
		return Recipe{}, ErrNotFound
	}
	return cloneRecipe(rec), nil
}

// ListAllRecipes returns all recipes sorted by editorial order then ID.
func (s *MemoryStore) ListAllRecipes(_ context.Context) ([]Recipe, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]Recipe, 0, len(s.recipes))
	for _, rec := range s.recipes {
		out = append(out, cloneRecipe(rec))
	}
	sortRecipes(out, "editorial")
	return out, nil
}

// ListRecipes filters, sorts, and paginates recipe summaries using an opaque filter-bound cursor.
func (s *MemoryStore) ListRecipes(_ context.Context, filter RecipeFilter) (RecipePage, error) {
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 50 {
		pageSize = 50
	}

	sortMode := filter.Sort
	if sortMode == "" {
		sortMode = "editorial"
	}

	scope, ok := NormalizeSearchScope(filter.Scope)
	if !ok {
		return RecipePage{}, ErrInvalidScope
	}

	filterHash := computeFilterHash(filter, scope, sortMode)
	offset := 0
	if filter.Cursor != "" {
		parsedOffset, parsedHash, err := decodeCursor(filter.Cursor)
		if err != nil || parsedHash != filterHash {
			return RecipePage{}, ErrInvalidCursor
		}
		offset = parsedOffset
	}

	trimmedQuery := strings.TrimSpace(filter.Query)
	queryTokens := prepareSearchQueryTokens(filter.Query)
	if trimmedQuery != "" && len(queryTokens) == 0 {
		// Query contained only punctuation/separators (e.g. "!!!", "---"): return 0 results, not browse mode.
		return RecipePage{Items: []RecipeSummary{}, Total: 0}, nil
	}
	var idSet map[string]struct{}
	if len(filter.IDs) > 0 {
		idSet = make(map[string]struct{}, len(filter.IDs))
		for _, id := range filter.IDs {
			idSet[id] = struct{}{}
		}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	candidates := make([]Recipe, 0, len(s.recipes))
	for _, rec := range s.recipes {
		if idSet != nil {
			if _, ok := idSet[rec.ID]; !ok {
				continue
			}
		}
		if !MatchesRecipeCategory(rec, filter.Category) {
			continue
		}
		if filter.MaxMinutes > 0 {
			if rec.TotalMinutes == nil || *rec.TotalMinutes > filter.MaxMinutes {
				continue
			}
		}
		candidates = append(candidates, rec)
	}

	var matched []rankedRecipe
	var matchedScope string
	var matchStage string

	if len(queryTokens) == 0 {
		matched = make([]rankedRecipe, len(candidates))
		for i, rec := range candidates {
			matched[i] = rankedRecipe{recipe: rec}
		}
	} else {
		matched, matchedScope, matchStage = matchCandidates(queryTokens, scope, candidates, func(id string) SearchDocument {
			return s.searchDocs[id]
		})
	}

	sortRankedRecipes(matched, sortMode)

	total := len(matched)
	if offset > total {
		offset = total
	}
	end := min(offset+pageSize, total)

	items := make([]RecipeSummary, 0, end-offset)
	for _, item := range matched[offset:end] {
		summary := item.recipe.ToSummary()
		if item.hasKey {
			summary.RankKey = item.rank.Key()
		}
		items = append(items, summary)
	}

	var nextCursor string
	if end < total {
		nextCursor = encodeCursor(end, filterHash)
	}

	return RecipePage{
		Items:        items,
		NextCursor:   nextCursor,
		Total:        total,
		MatchedScope: matchedScope,
		MatchStage:   matchStage,
	}, nil
}

func matchCandidates(
	queryTokens []textnorm.SearchToken,
	scope string,
	candidates []Recipe,
	docFor func(id string) SearchDocument,
) ([]rankedRecipe, string, string) {
	// Evaluate strict tokens and high-confidence position/phrase-contextual matches
	// together so a single unordered strict match (e.g. "Gà kho lá chanh" for
	// "kho ga la chanh", or "Vịt kho khổ qua" for "kho qua") cannot hide a stronger
	// phrase match ("Khô gà lá chanh", "Khổ qua hầm chay") in either single-set or
	// chunked ID searches.
	if res, matchedScope := matchCandidatesWithCtx(queryTokens, scope, candidates, docFor, textnorm.MatchStrongPhraseToken); len(res) > 0 {
		stage := SearchStageStrictTitle
		if matchedScope == SearchScopeIngredient {
			stage = SearchStageStrictIngredient
		}
		return res, matchedScope, stage
	}
	// Level 2 fallback: only for completely unaccented queries that produced zero primary matches.
	if !textnorm.HasAnyAccent(queryTokens) {
		if res, matchedScope := matchCandidatesWithCtx(queryTokens, scope, candidates, docFor, textnorm.MatchSearchTokenRelaxedInPhraseContext); len(res) > 0 {
			stage := SearchStageRelaxedTitle
			if matchedScope == SearchScopeIngredient {
				stage = SearchStageRelaxedIngredient
			}
			return res, matchedScope, stage
		}
	}
	return nil, "", ""
}

func matchCandidatesWith(
	queryTokens []textnorm.SearchToken,
	scope string,
	candidates []Recipe,
	docFor func(id string) SearchDocument,
	matchFn matchTokenFn,
) ([]rankedRecipe, string) {
	return matchCandidatesWithCtx(queryTokens, scope, candidates, docFor, wrapMatchFn(matchFn))
}

func matchCandidatesWithCtx(
	queryTokens []textnorm.SearchToken,
	scope string,
	candidates []Recipe,
	docFor func(id string) SearchDocument,
	matchFn matchTokenCtxFn,
) ([]rankedRecipe, string) {
	if scope == SearchScopeTitle || scope == SearchScopeAuto {
		titleMatches := make([]rankedRecipe, 0)
		for _, rec := range candidates {
			if rank, ok := matchTitleWithCtx(queryTokens, docFor(rec.ID), rec, matchFn); ok {
				titleMatches = append(titleMatches, rankedRecipe{recipe: rec, rank: rank, hasKey: true})
			}
		}
		if len(titleMatches) > 0 || scope == SearchScopeTitle {
			if len(titleMatches) > 0 {
				return titleMatches, SearchScopeTitle
			}
			return nil, ""
		}
	}

	// Auto fallback uses strict single-ingredient matching; explicit scope=ingredient also allows multi-ingredient matches.
	allowMulti := scope == SearchScopeIngredient
	ingMatches := make([]rankedRecipe, 0)
	for _, rec := range candidates {
		if rank, ok := matchIngredientsWithCtx(queryTokens, docFor(rec.ID), rec, allowMulti, matchFn); ok {
			ingMatches = append(ingMatches, rankedRecipe{recipe: rec, rank: rank, hasKey: true})
		}
	}
	if len(ingMatches) > 0 {
		return ingMatches, SearchScopeIngredient
	}
	return nil, ""
}

func sortRecipes(recipes []Recipe, sortMode string) {
	sort.SliceStable(recipes, func(i, j int) bool {
		a, b := recipes[i], recipes[j]
		if sortMode == "quickest" {
			ma := int(^uint(0) >> 1)
			if a.TotalMinutes != nil {
				ma = *a.TotalMinutes
			}
			mb := int(^uint(0) >> 1)
			if b.TotalMinutes != nil {
				mb = *b.TotalMinutes
			}
			if ma != mb {
				return ma < mb
			}
		}
		if a.EditorialOrder != b.EditorialOrder {
			return a.EditorialOrder < b.EditorialOrder
		}
		return a.ID < b.ID
	})
}

type cursorPayload struct {
	Offset int    `json:"o"`
	Hash   string `json:"h"`
}

func computeFilterHash(f RecipeFilter, scope, sortMode string) string {
	sortedIDs := make([]string, len(f.IDs))
	copy(sortedIDs, f.IDs)
	sort.Strings(sortedIDs)

	raw := fmt.Sprintf("%s|%s|%s|%s|%d|%s|%s",
		SearchRulesVersion,
		textnorm.NormalizePreservingAccents(f.Query),
		scope,
		f.Category,
		f.MaxMinutes,
		strings.Join(sortedIDs, ","),
		sortMode,
	)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:8])
}

func encodeCursor(offset int, hash string) string {
	b, _ := json.Marshal(cursorPayload{Offset: offset, Hash: hash})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(cursor string) (int, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, "", err
	}
	var p cursorPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.Offset < 0 || p.Hash == "" {
		return 0, "", ErrInvalidCursor
	}
	return p.Offset, p.Hash, nil
}

func cloneIngredient(in Ingredient) Ingredient {
	out := in
	out.Aliases = append([]string(nil), in.Aliases...)
	out.AvoidTags = append([]string(nil), in.AvoidTags...)
	out.SupportedUnits = append([]string(nil), in.SupportedUnits...)
	out.UnitConversions = append([]UnitConversion(nil), in.UnitConversions...)
	if in.NutritionProfile != nil {
		cp := *in.NutritionProfile
		out.NutritionProfile = &cp
	}
	return out
}

func cloneRecipe(in Recipe) Recipe {
	out := in
	out.Tags = append([]string(nil), in.Tags...)
	out.Tips = append([]string(nil), in.Tips...)
	out.Ingredients = append([]RecipeIngredient(nil), in.Ingredients...)
	out.Steps = append([]CookingStep(nil), in.Steps...)
	return out
}
