package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"comnhalacanh-backend/internal/textnorm"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore implements Store backed by PostgreSQL via pgx/v5.
type PostgresStore struct {
	pool    *pgxpool.Pool
	cacheMu sync.Mutex
	cached  *matchSnapshot
}

// NewPostgresStore wraps an existing pgxpool.Pool.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

// CheckReady verifies PostgreSQL connectivity and that core catalog tables exist.
func (s *PostgresStore) CheckReady(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return errors.New("postgres pool not initialized")
	}
	var schemaReady bool
	if err := s.pool.QueryRow(ctx, `
		SELECT to_regclass('public.ingredients') IS NOT NULL
		   AND to_regclass('public.recipes') IS NOT NULL
	`).Scan(&schemaReady); err != nil {
		return err
	}
	if !schemaReady {
		return errors.New("database schema not initialized")
	}
	return nil
}

// CountRecords returns the current number of ingredients and recipes in PostgreSQL.
func (s *PostgresStore) CountRecords(ctx context.Context) (ingredients int, recipes int, err error) {
	if s == nil || s.pool == nil {
		return 0, 0, errors.New("postgres pool not initialized")
	}
	err = s.pool.QueryRow(ctx, `
		SELECT (SELECT COUNT(*) FROM ingredients),
		       (SELECT COUNT(*) FROM recipes)
	`).Scan(&ingredients, &recipes)
	return ingredients, recipes, err
}

// UpsertDataset writes ingredients, conversions, nutrition profiles, recipes, steps, and collections
// inside a single transaction so re-importing never produces duplicate records.
func (s *PostgresStore) UpsertDataset(ctx context.Context, ds Dataset) error {
	if err := ValidateAndNormalizeDataset(&ds); err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, ing := range ds.Ingredients {
		aliasesJSON, _ := json.Marshal(nonNilStrings(ing.Aliases))
		avoidJSON, _ := json.Marshal(nonNilStrings(ing.AvoidTags))
		unitsJSON, _ := json.Marshal(nonNilStrings(ing.SupportedUnits))

		_, err := tx.Exec(ctx, `
			INSERT INTO ingredients (
				id, name, search_name, aliases, state, state_label, category,
				avoid_tags, default_unit, supported_units, updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NOW())
			ON CONFLICT (id) DO UPDATE SET
				name = EXCLUDED.name,
				search_name = EXCLUDED.search_name,
				aliases = EXCLUDED.aliases,
				state = EXCLUDED.state,
				state_label = EXCLUDED.state_label,
				category = EXCLUDED.category,
				avoid_tags = EXCLUDED.avoid_tags,
				default_unit = EXCLUDED.default_unit,
				supported_units = EXCLUDED.supported_units,
				updated_at = NOW()
		`, ing.ID, ing.Name, ing.SearchName, aliasesJSON, ing.State, ing.StateLabel, ing.Category, avoidJSON, ing.DefaultUnit, unitsJSON)
		if err != nil {
			return fmt.Errorf("upsert ingredient %s: %w", ing.ID, err)
		}

		if _, err := tx.Exec(ctx, `DELETE FROM ingredient_unit_conversions WHERE ingredient_id = $1`, ing.ID); err != nil {
			return fmt.Errorf("clear conversions %s: %w", ing.ID, err)
		}
		for _, conv := range ing.UnitConversions {
			if _, err := tx.Exec(ctx, `
				INSERT INTO ingredient_unit_conversions (ingredient_id, unit, grams_per_unit, basis_note)
				VALUES ($1,$2,$3,$4)
			`, ing.ID, conv.Unit, conv.GramsPerUnit, conv.BasisNote); err != nil {
				return fmt.Errorf("insert conversion %s/%s: %w", ing.ID, conv.Unit, err)
			}
		}

		if ing.NutritionProfile != nil {
			np := ing.NutritionProfile
			if _, err := tx.Exec(ctx, `
				INSERT INTO nutrition_profiles (
					ingredient_id, source_code, source_name, source_version, food_state,
					edible_portion_factor, kcal_per_100g, protein_g_per_100g, carbs_g_per_100g, fat_g_per_100g, updated_at
				) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NOW())
				ON CONFLICT (ingredient_id) DO UPDATE SET
					source_code = EXCLUDED.source_code,
					source_name = EXCLUDED.source_name,
					source_version = EXCLUDED.source_version,
					food_state = EXCLUDED.food_state,
					edible_portion_factor = EXCLUDED.edible_portion_factor,
					kcal_per_100g = EXCLUDED.kcal_per_100g,
					protein_g_per_100g = EXCLUDED.protein_g_per_100g,
					carbs_g_per_100g = EXCLUDED.carbs_g_per_100g,
					fat_g_per_100g = EXCLUDED.fat_g_per_100g,
					updated_at = NOW()
			`, ing.ID, np.SourceCode, np.SourceName, np.SourceVersion, np.FoodState, np.EdiblePortionFactor, np.KcalPer100g, np.ProteinGPer100g, np.CarbsGPer100g, np.FatGPer100g); err != nil {
				return fmt.Errorf("upsert nutrition %s: %w", ing.ID, err)
			}
		}
	}

	ingMap := make(map[string]Ingredient, len(ds.Ingredients))
	for _, ing := range ds.Ingredients {
		ingMap[ing.ID] = ing
	}

	for _, rec := range ds.Recipes {
		tagsJSON, _ := json.Marshal(nonNilStrings(rec.Tags))
		tipsJSON, _ := json.Marshal(nonNilStrings(rec.Tips))
		searchText := buildRecipeSearchText(rec, ingMap)

		if _, err := tx.Exec(ctx, `
			INSERT INTO recipes (
				id, title, search_text, summary, category, difficulty, spice_level,
				total_minutes, default_servings, editorial_order,
				image_url, image_alt, image_source_url, image_license, image_attribution,
				source, tags, tips, updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,NOW())
			ON CONFLICT (id) DO UPDATE SET
				title = EXCLUDED.title,
				search_text = EXCLUDED.search_text,
				summary = EXCLUDED.summary,
				category = EXCLUDED.category,
				difficulty = EXCLUDED.difficulty,
				spice_level = EXCLUDED.spice_level,
				total_minutes = EXCLUDED.total_minutes,
				default_servings = EXCLUDED.default_servings,
				editorial_order = EXCLUDED.editorial_order,
				image_url = EXCLUDED.image_url,
				image_alt = EXCLUDED.image_alt,
				image_source_url = EXCLUDED.image_source_url,
				image_license = EXCLUDED.image_license,
				image_attribution = EXCLUDED.image_attribution,
				source = EXCLUDED.source,
				tags = EXCLUDED.tags,
				tips = EXCLUDED.tips,
				updated_at = NOW()
		`, rec.ID, rec.Title, searchText, rec.Summary, recipeStorageCategory(rec), rec.Difficulty, rec.SpiceLevel,
			rec.TotalMinutes, rec.DefaultServings, rec.EditorialOrder,
			rec.ImageURL, rec.ImageAlt, rec.ImageSourceURL, rec.ImageLicense, rec.ImageAttribution,
			rec.Source, tagsJSON, tipsJSON); err != nil {
			return fmt.Errorf("upsert recipe %s: %w", rec.ID, err)
		}

		if _, err := tx.Exec(ctx, `DELETE FROM recipe_ingredients WHERE recipe_id = $1`, rec.ID); err != nil {
			return fmt.Errorf("clear recipe ingredients %s: %w", rec.ID, err)
		}
		for idx, line := range rec.Ingredients {
			lineID := line.ID
			if lineID == "" {
				lineID = fmt.Sprintf("%s-ing-%d", rec.ID, idx+1)
			}
			var unitPtr *string
			if line.Unit != "" {
				u := line.Unit
				unitPtr = &u
			}
			var notePtr *string
			if line.Note != "" {
				n := line.Note
				notePtr = &n
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO recipe_ingredients (id, recipe_id, line_order, ingredient_id, display_name, quantity, unit, note, role)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			`, lineID, rec.ID, idx+1, line.IngredientID, line.DisplayName, line.Quantity, unitPtr, notePtr, string(line.Role)); err != nil {
				return fmt.Errorf("insert recipe ingredient %s: %w", lineID, err)
			}
		}

		if _, err := tx.Exec(ctx, `DELETE FROM cooking_steps WHERE recipe_id = $1`, rec.ID); err != nil {
			return fmt.Errorf("clear cooking steps %s: %w", rec.ID, err)
		}
		for idx, step := range rec.Steps {
			stepID := step.ID
			if stepID == "" {
				stepID = fmt.Sprintf("%s-step-%d", rec.ID, idx+1)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO cooking_steps (id, recipe_id, step_order, instruction, image_url)
				VALUES ($1,$2,$3,$4,$5)
			`, stepID, rec.ID, step.Order, step.Instruction, step.ImageURL); err != nil {
				return fmt.Errorf("insert cooking step %s: %w", stepID, err)
			}
		}
	}

	for _, col := range ds.Collections {
		recIDsJSON, _ := json.Marshal(nonNilStrings(col.RecipeIDs))
		if _, err := tx.Exec(ctx, `
			INSERT INTO collections (id, title, description, cover_url, recipe_ids, editorial_order)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (id) DO UPDATE SET
				title = EXCLUDED.title,
				description = EXCLUDED.description,
				cover_url = EXCLUDED.cover_url,
				recipe_ids = EXCLUDED.recipe_ids,
				editorial_order = EXCLUDED.editorial_order
		`, col.ID, col.Title, col.Description, col.CoverURL, recIDsJSON, col.EditorialOrder); err != nil {
			return fmt.Errorf("upsert collection %s: %w", col.ID, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	s.cacheMu.Lock()
	s.cached = nil
	s.cacheMu.Unlock()
	return nil
}

// SearchIngredients searches ingredients using accent-insensitive normalized matching.
func (s *PostgresStore) SearchIngredients(ctx context.Context, query string, limit int) ([]Ingredient, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	terms := textnorm.Tokenize(query)

	rows, err := s.pool.Query(ctx, `
		SELECT id, name, search_name, aliases, state, state_label, category, avoid_tags, default_unit, supported_units
		FROM ingredients
		ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}

	matched := make([]Ingredient, 0)
	for rows.Next() {
		var ing Ingredient
		var aliasesJSON, avoidJSON, unitsJSON []byte
		if err := rows.Scan(
			&ing.ID, &ing.Name, &ing.SearchName, &aliasesJSON,
			&ing.State, &ing.StateLabel, &ing.Category, &avoidJSON,
			&ing.DefaultUnit, &unitsJSON,
		); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(aliasesJSON, &ing.Aliases)
		_ = json.Unmarshal(avoidJSON, &ing.AvoidTags)
		_ = json.Unmarshal(unitsJSON, &ing.SupportedUnits)

		if len(terms) == 0 || textnorm.ContainsAllTerms(ing.SearchName, terms) {
			matched = append(matched, ing)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	matchedIDs := make([]string, 0, len(matched))
	for _, ing := range matched {
		matchedIDs = append(matchedIDs, ing.ID)
	}
	recipeCounts, err := s.ingredientRecipeCounts(ctx, matchedIDs)
	if err != nil {
		return nil, err
	}
	rankIngredients(query, matched, recipeCounts)
	if len(matched) > limit {
		matched = matched[:limit]
	}

	returnedIDs := make([]string, 0, len(matched))
	for _, ing := range matched {
		returnedIDs = append(returnedIDs, ing.ID)
	}
	if err := s.attachIngredientDetails(ctx, matched, returnedIDs); err != nil {
		return nil, err
	}
	for i := range matched {
		matched[i] = withDerivedAvoidTags(matched[i])
	}
	return matched, nil
}

// ingredientRecipeCounts returns the number of distinct recipes using each of ids.
func (s *PostgresStore) ingredientRecipeCounts(ctx context.Context, ids []string) (map[string]int, error) {
	counts := make(map[string]int, len(ids))
	if len(ids) == 0 {
		return counts, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT ingredient_id, count(DISTINCT recipe_id)
		FROM recipe_ingredients
		WHERE ingredient_id = ANY($1)
		GROUP BY ingredient_id
	`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		counts[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return counts, nil
}

// GetIngredientsByIDs loads a map of ingredients with their conversions and nutrition profiles.
func (s *PostgresStore) GetIngredientsByIDs(ctx context.Context, ids []string) (map[string]Ingredient, error) {
	if len(ids) == 0 {
		return map[string]Ingredient{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, search_name, aliases, state, state_label, category, avoid_tags, default_unit, supported_units
		FROM ingredients
		WHERE id = ANY($1)
	`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]Ingredient, 0, len(ids))
	foundIDs := make([]string, 0, len(ids))
	for rows.Next() {
		var ing Ingredient
		var aliasesJSON, avoidJSON, unitsJSON []byte
		if err := rows.Scan(
			&ing.ID, &ing.Name, &ing.SearchName, &aliasesJSON,
			&ing.State, &ing.StateLabel, &ing.Category, &avoidJSON,
			&ing.DefaultUnit, &unitsJSON,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(aliasesJSON, &ing.Aliases)
		_ = json.Unmarshal(avoidJSON, &ing.AvoidTags)
		_ = json.Unmarshal(unitsJSON, &ing.SupportedUnits)
		list = append(list, ing)
		foundIDs = append(foundIDs, ing.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if err := s.attachIngredientDetails(ctx, list, foundIDs); err != nil {
		return nil, err
	}

	out := make(map[string]Ingredient, len(list))
	for _, ing := range list {
		out[ing.ID] = withDerivedAvoidTags(ing)
	}
	return out, nil
}

func (s *PostgresStore) attachIngredientDetails(ctx context.Context, list []Ingredient, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	idxByID := make(map[string]int, len(list))
	for i, ing := range list {
		idxByID[ing.ID] = i
	}

	cRows, err := s.pool.Query(ctx, `
		SELECT ingredient_id, unit, grams_per_unit, basis_note
		FROM ingredient_unit_conversions
		WHERE ingredient_id = ANY($1)
	`, ids)
	if err != nil {
		return err
	}
	defer cRows.Close()
	for cRows.Next() {
		var ingID string
		var conv UnitConversion
		if err := cRows.Scan(&ingID, &conv.Unit, &conv.GramsPerUnit, &conv.BasisNote); err != nil {
			return err
		}
		if idx, ok := idxByID[ingID]; ok {
			list[idx].UnitConversions = append(list[idx].UnitConversions, conv)
		}
	}
	if err := cRows.Err(); err != nil {
		return err
	}

	nRows, err := s.pool.Query(ctx, `
		SELECT ingredient_id, source_code, source_name, source_version, food_state,
		       edible_portion_factor, kcal_per_100g, protein_g_per_100g, carbs_g_per_100g, fat_g_per_100g
		FROM nutrition_profiles
		WHERE ingredient_id = ANY($1)
	`, ids)
	if err != nil {
		return err
	}
	defer nRows.Close()
	for nRows.Next() {
		var ingID string
		var np NutritionProfile
		if err := nRows.Scan(
			&ingID, &np.SourceCode, &np.SourceName, &np.SourceVersion, &np.FoodState,
			&np.EdiblePortionFactor, &np.KcalPer100g, &np.ProteinGPer100g, &np.CarbsGPer100g, &np.FatGPer100g,
		); err != nil {
			return err
		}
		if idx, ok := idxByID[ingID]; ok {
			cp := np
			list[idx].NutritionProfile = &cp
		}
	}
	return nRows.Err()
}

// GetRecipe returns a full recipe with ordered ingredients and steps.
func (s *PostgresStore) GetRecipe(ctx context.Context, id string) (Recipe, error) {
	var rec Recipe
	var tagsJSON, tipsJSON []byte
	var summary, diff, source *string
	err := s.pool.QueryRow(ctx, `
		SELECT id, title, summary, category, difficulty, spice_level,
		       total_minutes, default_servings, editorial_order,
		       image_url, image_alt, image_source_url, image_license, image_attribution,
		       source, tags, tips
		FROM recipes
		WHERE id = $1
	`, id).Scan(
		&rec.ID, &rec.Title, &summary, &rec.Category, &diff, &rec.SpiceLevel,
		&rec.TotalMinutes, &rec.DefaultServings, &rec.EditorialOrder,
		&rec.ImageURL, &rec.ImageAlt, &rec.ImageSourceURL, &rec.ImageLicense, &rec.ImageAttribution,
		&source, &tagsJSON, &tipsJSON,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Recipe{}, ErrNotFound
		}
		return Recipe{}, err
	}
	if summary != nil {
		rec.Summary = *summary
	}
	if diff != nil {
		rec.Difficulty = *diff
	}
	if source != nil {
		rec.Source = *source
	}
	_ = json.Unmarshal(tagsJSON, &rec.Tags)
	_ = json.Unmarshal(tipsJSON, &rec.Tips)

	iRows, err := s.pool.Query(ctx, `
		SELECT id, ingredient_id, display_name, quantity, unit, note, role
		FROM recipe_ingredients
		WHERE recipe_id = $1
		ORDER BY line_order ASC
	`, id)
	if err != nil {
		return Recipe{}, err
	}
	defer iRows.Close()
	for iRows.Next() {
		var line RecipeIngredient
		var unitPtr, notePtr *string
		var roleStr string
		if err := iRows.Scan(&line.ID, &line.IngredientID, &line.DisplayName, &line.Quantity, &unitPtr, &notePtr, &roleStr); err != nil {
			return Recipe{}, err
		}
		if unitPtr != nil {
			line.Unit = *unitPtr
		}
		if notePtr != nil {
			line.Note = *notePtr
		}
		line.Role = IngredientRole(roleStr)
		rec.Ingredients = append(rec.Ingredients, line)
	}
	if err := iRows.Err(); err != nil {
		return Recipe{}, err
	}

	sRows, err := s.pool.Query(ctx, `
		SELECT id, step_order, instruction, image_url
		FROM cooking_steps
		WHERE recipe_id = $1
		ORDER BY step_order ASC
	`, id)
	if err != nil {
		return Recipe{}, err
	}
	defer sRows.Close()
	for sRows.Next() {
		var step CookingStep
		if err := sRows.Scan(&step.ID, &step.Order, &step.Instruction, &step.ImageURL); err != nil {
			return Recipe{}, err
		}
		rec.Steps = append(rec.Steps, step)
	}
	if err := sRows.Err(); err != nil {
		return Recipe{}, err
	}

	NormalizeRecipeCategory(&rec)
	return rec, nil
}

// ListAllRecipes returns all recipes with ingredients and steps ordered by editorial order.
func (s *PostgresStore) ListAllRecipes(ctx context.Context) ([]Recipe, error) {
	rows, err := s.pool.Query(ctx, `SELECT id FROM recipes ORDER BY editorial_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]Recipe, 0, len(ids))
	for _, id := range ids {
		rec, err := s.GetRecipe(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

// ListRecipes filters, sorts, and paginates recipe summaries from PostgreSQL
// using the immutable precomputed catalog snapshot (titles, ingredients, aliases,
// and normalized SearchDocuments). This eliminates N+1 queries and per-request
// catalog tokenization while guaranteeing exact parity with MemoryStore.
func (s *PostgresStore) ListRecipes(ctx context.Context, filter RecipeFilter) (RecipePage, error) {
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
		return RecipePage{Items: []RecipeSummary{}, Total: 0}, nil
	}

	snap, err := s.snapshot(ctx)
	if err != nil {
		return RecipePage{}, err
	}
	var idSet map[string]struct{}
	if len(filter.IDs) > 0 {
		idSet = make(map[string]struct{}, len(filter.IDs))
		for _, id := range filter.IDs {
			idSet[id] = struct{}{}
		}
	}

	candidates := make([]Recipe, 0, len(snap.recipes))
	for _, rec := range snap.recipes {
		if idSet != nil {
			if _, ok := idSet[rec.ID]; !ok {
				continue
			}
		}
		if !MatchesRecipeCategory(rec, filter.Category) {
			continue
		}
		if filter.MaxMinutes > 0 && (rec.TotalMinutes == nil || *rec.TotalMinutes > filter.MaxMinutes) {
			continue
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
			return snap.searchDocs[id]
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

func buildRecipeSearchText(rec Recipe, ingMap map[string]Ingredient) string {
	var b strings.Builder
	b.WriteString(textnorm.Normalize(rec.Title))
	b.WriteByte(' ')
	b.WriteString(textnorm.Normalize(rec.Summary))
	for _, line := range rec.Ingredients {
		b.WriteByte(' ')
		b.WriteString(textnorm.Normalize(line.DisplayName))
		if ing, ok := ingMap[line.IngredientID]; ok {
			b.WriteByte(' ')
			b.WriteString(ing.SearchName)
		}
	}
	return b.String()
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
