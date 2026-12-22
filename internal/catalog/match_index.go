package catalog

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// Readers treat the shared rows and maps as immutable. Detailed steps still come from GetRecipe.
type matchSnapshot struct {
	titles      *RecipeIndex
	recipes     []Recipe
	ingredients map[string]Ingredient
	searchDocs  map[string]SearchDocument
	search      map[string]string
	expires     time.Time
}

func MatchData(ctx context.Context, store Store) ([]Recipe, map[string]Ingredient, error) {
	if pg, ok := store.(*PostgresStore); ok {
		snap, err := pg.snapshot(ctx)
		if err != nil {
			return nil, nil, err
		}
		return snap.recipes, snap.ingredients, nil
	}
	recipes, err := store.ListAllRecipes(ctx)
	if err != nil {
		return nil, nil, err
	}
	ids := map[string]bool{}
	for _, r := range recipes {
		for _, i := range r.Ingredients {
			ids[i.IngredientID] = true
		}
	}
	keys := make([]string, 0, len(ids))
	for id := range ids {
		keys = append(keys, id)
	}
	ingredients, err := store.GetIngredientsByIDs(ctx, keys)
	return recipes, ingredients, err
}

func (s *PostgresStore) snapshot(ctx context.Context) (*matchSnapshot, error) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if s.cached != nil && time.Now().Before(s.cached.expires) {
		return s.cached, nil
	}
	snap := &matchSnapshot{search: make(map[string]string), ingredients: make(map[string]Ingredient)}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,title,search_text,coalesce(summary,''),category,coalesce(difficulty,''),spice_level,total_minutes,default_servings,editorial_order,image_url,coalesce(source,''),tags,tips FROM recipes ORDER BY editorial_order,id`)
	if err != nil {
		return nil, err
	}
	byID := map[string]int{}
	for rows.Next() {
		var r Recipe
		var search string
		if err := rows.Scan(&r.ID, &r.Title, &search, &r.Summary, &r.Category, &r.Difficulty, &r.SpiceLevel, &r.TotalMinutes, &r.DefaultServings, &r.EditorialOrder, &r.ImageURL, &r.Source, &r.Tags, &r.Tips); err != nil {
			rows.Close()
			return nil, err
		}
		snap.search[r.ID] = search
		byID[r.ID] = len(snap.recipes)
		snap.recipes = append(snap.recipes, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT recipe_id,ingredient_id,display_name,quantity,coalesce(unit,''),coalesce(note,''),role FROM recipe_ingredients ORDER BY recipe_id,line_order`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var line RecipeIngredient
		if err := rows.Scan(&id, &line.IngredientID, &line.DisplayName, &line.Quantity, &line.Unit, &line.Note, &line.Role); err != nil {
			rows.Close()
			return nil, err
		}
		r := &snap.recipes[byID[id]]
		r.Ingredients = append(r.Ingredients, line)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT i.id,i.name,i.aliases,i.state,i.category,i.avoid_tags,COALESCE(c.items,'[]'::jsonb) FROM ingredients i LEFT JOIN (SELECT ingredient_id,jsonb_agg(jsonb_build_object('unit',unit,'gramsPerUnit',grams_per_unit,'basisNote',basis_note)) items FROM ingredient_unit_conversions GROUP BY ingredient_id) c ON c.ingredient_id=i.id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var i Ingredient
		var aliases, conversions []byte
		if err := rows.Scan(&i.ID, &i.Name, &aliases, &i.State, &i.Category, &i.AvoidTags, &conversions); err != nil {
			rows.Close()
			return nil, err
		}
		if len(aliases) > 0 {
			if err := json.Unmarshal(aliases, &i.Aliases); err != nil {
				rows.Close()
				return nil, err
			}
		}
		if err := json.Unmarshal(conversions, &i.UnitConversions); err != nil {
			rows.Close()
			return nil, err
		}
		snap.ingredients[i.ID] = enrichIngredient(i)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	snap.searchDocs = make(map[string]SearchDocument, len(snap.recipes))
	for i := range snap.recipes {
		NormalizeRecipeCategory(&snap.recipes[i])
		snap.searchDocs[snap.recipes[i].ID] = BuildSearchDocument(snap.recipes[i], snap.ingredients)
	}
	snap.titles = indexTitles(snap.recipes)
	snap.expires = time.Now().Add(5 * time.Minute)
	s.cached = snap
	return snap, nil
}
