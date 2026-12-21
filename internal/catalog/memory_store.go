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
	recipes         map[string]Recipe
	recOrder        []string
	collections     map[string]Collection
}

// NewMemoryStore creates an initialized MemoryStore populated with ds.
func NewMemoryStore(ds Dataset) (*MemoryStore, error) {
	s := &MemoryStore{
		ingredients: make(map[string]Ingredient),
		recipes:     make(map[string]Recipe),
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
		s.ingredients[ing.ID] = cloneIngredient(ing)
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
	s.chatIngredients = maps.Clone(s.ingredients)

	return nil
}

// SearchIngredients matches query terms against ingredient name, aliases, and state label (accent-insensitive).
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

	out := make([]Ingredient, 0, min(limit, len(s.ingOrder)))
	for _, id := range s.ingOrder {
		ing := s.ingredients[id]
		if len(terms) == 0 || textnorm.ContainsAllTerms(ing.SearchName, terms) {
			out = append(out, cloneIngredient(ing))
			if len(out) >= limit {
				break
			}
		}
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

	filterHash := computeFilterHash(filter, sortMode)
	offset := 0
	if filter.Cursor != "" {
		parsedOffset, parsedHash, err := decodeCursor(filter.Cursor)
		if err != nil || parsedHash != filterHash {
			return RecipePage{}, ErrInvalidCursor
		}
		offset = parsedOffset
	}

	terms := textnorm.Tokenize(filter.Query)
	var idSet map[string]struct{}
	if len(filter.IDs) > 0 {
		idSet = make(map[string]struct{}, len(filter.IDs))
		for _, id := range filter.IDs {
			idSet[id] = struct{}{}
		}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	matched := make([]Recipe, 0, len(s.recipes))
	for _, rec := range s.recipes {
		if idSet != nil {
			if _, ok := idSet[rec.ID]; !ok {
				continue
			}
		}
		if filter.Category != "" && filter.Category != "all" && rec.Category != filter.Category {
			continue
		}
		if filter.MaxMinutes > 0 {
			if rec.TotalMinutes == nil || *rec.TotalMinutes > filter.MaxMinutes {
				continue
			}
		}
		if len(terms) > 0 {
			searchTarget := s.buildRecipeSearchTextLocked(rec)
			if !textnorm.ContainsAllTerms(searchTarget, terms) {
				continue
			}
		}
		matched = append(matched, rec)
	}

	sortRecipes(matched, sortMode)

	total := len(matched)
	if offset > total {
		offset = total
	}
	end := min(offset+pageSize, total)

	items := make([]RecipeSummary, 0, end-offset)
	for _, rec := range matched[offset:end] {
		items = append(items, rec.ToSummary())
	}

	var nextCursor string
	if end < total {
		nextCursor = encodeCursor(end, filterHash)
	}

	return RecipePage{
		Items:      items,
		NextCursor: nextCursor,
		Total:      total,
	}, nil
}

func (s *MemoryStore) buildRecipeSearchTextLocked(rec Recipe) string {
	var b strings.Builder
	b.WriteString(textnorm.Normalize(rec.Title))
	b.WriteByte(' ')
	b.WriteString(textnorm.Normalize(rec.Summary))
	for _, line := range rec.Ingredients {
		b.WriteByte(' ')
		b.WriteString(textnorm.Normalize(line.DisplayName))
		if ing, ok := s.ingredients[line.IngredientID]; ok {
			b.WriteByte(' ')
			b.WriteString(ing.SearchName)
		}
	}
	return b.String()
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

func computeFilterHash(f RecipeFilter, sortMode string) string {
	sortedIDs := make([]string, len(f.IDs))
	copy(sortedIDs, f.IDs)
	sort.Strings(sortedIDs)

	raw := fmt.Sprintf("%s|%s|%d|%s|%s", textnorm.Normalize(f.Query), f.Category, f.MaxMinutes, strings.Join(sortedIDs, ","), sortMode)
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
