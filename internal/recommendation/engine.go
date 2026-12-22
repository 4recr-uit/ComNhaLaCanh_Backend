package recommendation

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/textnorm"
	"comnhalacanh-backend/internal/units"
)

// Group constants returned in recommendation results.
const (
	GroupCookNow   = "cook_now"
	GroupNeedCheck = "need_check"
	GroupNeedMore  = "need_more"
)

// PantryItem represents one ingredient entry provided by the user's fridge.
type PantryItem struct {
	IngredientID string   `json:"ingredientId"`
	State        string   `json:"state,omitempty"`
	Quantity     *float64 `json:"quantity,omitempty"`
	Unit         string   `json:"unit,omitempty"`
}

// TasteInput captures the user's taste preferences aligned with Android TastePreferences.
type TasteInput struct {
	SpiceLevel    string   `json:"spiceLevel,omitempty"`
	PreferredTags []string `json:"preferredTags,omitempty"`
	Avoided       []string `json:"avoided,omitempty"`
}

// Request specifies pantry contents, desired servings, filters, and taste preferences.
type Request struct {
	Pantry     []PantryItem `json:"pantry"`
	Servings   int          `json:"servings"`
	MaxMinutes *int         `json:"maxMinutes,omitempty"`
	Category   string       `json:"category,omitempty"`
	Taste      TasteInput   `json:"taste,omitempty"`
}

// MissingItem describes an ingredient or quantity deficit for a recipe.
type MissingItem struct {
	IngredientID string   `json:"ingredientId"`
	DisplayName  string   `json:"displayName"`
	RequiredQty  *float64 `json:"requiredQty,omitempty"`
	AvailableQty *float64 `json:"availableQty,omitempty"`
	MissingQty   *float64 `json:"missingQty,omitempty"`
	Unit         string   `json:"unit,omitempty"`
	DisplayUnit  string   `json:"displayUnit,omitempty"`
	Note         string   `json:"note,omitempty"`
	Formatted    string   `json:"formatted"`
}

// UnknownItem describes a pantry ingredient present without a measurable/convertible quantity.
type UnknownItem struct {
	IngredientID string   `json:"ingredientId"`
	DisplayName  string   `json:"displayName"`
	RequiredQty  *float64 `json:"requiredQty,omitempty"`
	Unit         string   `json:"unit,omitempty"`
	DisplayUnit  string   `json:"displayUnit,omitempty"`
	Prompt       string   `json:"prompt"`
}

// RecipeMatch is the evaluated recommendation entry for one recipe.
type RecipeMatch struct {
	Recipe           catalog.RecipeSummary `json:"recipe"`
	Group            string                `json:"group"`
	Servings         int                   `json:"servings"`
	Reason           string                `json:"reason"`
	MatchedMainCount int                   `json:"matchedMainCount"`
	TotalMainCount   int                   `json:"totalMainCount"`
	MissingItems     []MissingItem         `json:"missingItems"`
	UnknownItems     []UnknownItem         `json:"unknownItems"`
	SeasoningNotes   []string              `json:"seasoningNotes,omitempty"`
	TasteScore       int                   `json:"-"`
	// rankScore is the millionths-rounded ranking score; it is internal and never serialized.
	rankScore int64
}

// Response groups recommendations and communicates empty-pantry or over-filtered states.
type Response struct {
	Servings           int                     `json:"servings"`
	EmptyPantry        bool                    `json:"emptyPantry"`
	FilteredOutAll     bool                    `json:"filteredOutAll"`
	Message            string                  `json:"message,omitempty"`
	CookNow            []RecipeMatch           `json:"cookNow"`
	NeedCheck          []RecipeMatch           `json:"needCheck"`
	NeedMore           []RecipeMatch           `json:"needMore"`
	GeneralSuggestions []catalog.RecipeSummary `json:"generalSuggestions,omitempty"`
}

// Engine evaluates catalog recipes against a user's pantry and preferences.
type Engine struct {
	store catalog.Store
}

// NewEngine creates a recommendation Engine backed by store.
func NewEngine(store catalog.Store) *Engine {
	return &Engine{store: store}
}

// Recommend evaluates all catalog recipes for req and groups them into cook_now, need_check, and need_more.
func (e *Engine) Recommend(ctx context.Context, req Request) (Response, error) {
	if req.Servings <= 0 {
		req.Servings = 2
	}

	recipes, ingMap, err := catalog.MatchData(ctx, e.store)
	if err != nil {
		return Response{}, err
	}
	ingMap, err = e.withPantryIngredients(ctx, req.Pantry, ingMap)
	if err != nil {
		return Response{}, err
	}
	avoided := normalizeSet(req.Taste.Avoided)
	avoidedMemo := make(map[string]bool)
	preferred := normalizeSet(req.Taste.PreferredTags)

	resp := Response{
		Servings:  req.Servings,
		CookNow:   []RecipeMatch{},
		NeedCheck: []RecipeMatch{},
		NeedMore:  []RecipeMatch{},
	}

	// Bound the personalized result without truncating the searchable catalog.
	const maxGroup = 50
	large := len(recipes) > 500
	pantryAgg := aggregatePantry(req.Pantry, ingMap)
	// Overlap uses core ingredients when the pantry has any. If none of them appears in the
	// catalog, fall back to any main ingredient so a stray item plus staples still finds dishes.
	coreOverlap := large && pantryAgg.coreKeys > 0 && anySharesCoreIngredient(recipes, ingMap, pantryAgg)
	eligible := make([]*catalog.Recipe, 0, 256)

	for n := range recipes {
		rec := recipes[n]
		if !PassesFilters(rec, ingMap, req.Category, req.MaxMinutes, nil) {
			continue
		}
		if large && len(req.Pantry) > 0 {
			var overlaps bool
			if coreOverlap {
				overlaps = sharesCoreIngredient(&rec, ingMap, pantryAgg)
			} else {
				overlaps = sharesMainIngredient(&rec, ingMap, pantryAgg)
			}
			if !overlaps {
				continue
			}
		}
		if containsAvoided(rec, ingMap, avoided, avoidedMemo) {
			continue
		}

		eligible = append(eligible, &recipes[n])
		if large && len(req.Pantry) == 0 && len(eligible) >= maxGroup {
			break
		}
	}

	if len(eligible) == 0 {
		// Distinguish "no catalog recipe uses these ingredients" from "filters removed every match".
		if large && len(req.Pantry) > 0 && !anySharesMainIngredient(recipes, ingMap, pantryAgg) {
			resp.Message = "Chưa tìm thấy món dùng những nguyên liệu này. Bạn hãy tìm và chọn lại nguyên liệu trong Tủ lạnh, hoặc thêm nguyên liệu khác."
			return resp, nil
		}
		resp.FilteredOutAll = true
		resp.EmptyPantry = len(req.Pantry) == 0
		resp.Message = "Không có món phù hợp với bộ lọc và nguyên liệu muốn tránh hiện tại. Bạn có thể nới thời gian nấu hoặc đổi loại món."
		return resp, nil
	}

	if len(req.Pantry) == 0 {
		resp.EmptyPantry = true
		resp.Message = "Tủ lạnh chưa có nguyên liệu. Hãy thêm nguyên liệu đang có hoặc tham khảo các món gợi ý chung bên dưới."
		suggestions := make([]catalog.RecipeSummary, 0, len(eligible))
		for _, rec := range eligible {
			suggestions = append(suggestions, rec.ToSummary())
		}
		resp.GeneralSuggestions = suggestions
		return resp, nil
	}

	for _, rec := range eligible {
		match := EvaluateRecipeWithContext(*rec, ingMap, pantryAgg, req.Servings, req.Taste.SpiceLevel, preferred)
		switch match.Group {
		case GroupCookNow:
			resp.CookNow = append(resp.CookNow, match)
		case GroupNeedCheck:
			resp.NeedCheck = append(resp.NeedCheck, match)
		default:
			resp.NeedMore = append(resp.NeedMore, match)
		}
	}

	sortMatches(resp.CookNow)
	sortMatches(resp.NeedCheck)
	sortMatches(resp.NeedMore)
	if large {
		resp.CookNow = resp.CookNow[:min(len(resp.CookNow), maxGroup)]
		resp.NeedCheck = resp.NeedCheck[:min(len(resp.NeedCheck), maxGroup)]
		resp.NeedMore = resp.NeedMore[:min(len(resp.NeedMore), maxGroup)]
	}

	return resp, nil
}

// withPantryIngredients adds the pantry's ingredients that no recipe references, so they can join a
// match group. MatchData returns only recipe ingredients, and the shared map is copied only when
// something is missing, because the Postgres snapshot map is cached and must not change.
func (e *Engine) withPantryIngredients(ctx context.Context, pantry []PantryItem, ingMap map[string]catalog.Ingredient) (map[string]catalog.Ingredient, error) {
	var missing []string
	for _, p := range pantry {
		ids := []string{p.IngredientID}
		if canonical, ok := legacyIngredientIDs[p.IngredientID]; ok {
			// Installed apps send these slugs on every request; a known target needs no store lookup.
			if _, known := ingMap[canonical]; known {
				continue
			}
			ids = append(ids, canonical)
		}
		for _, id := range ids {
			if _, known := ingMap[id]; !known && id != "" {
				missing = append(missing, id)
			}
		}
	}
	if len(missing) == 0 {
		return ingMap, nil
	}
	extra, err := e.store.GetIngredientsByIDs(ctx, missing)
	if err != nil {
		return nil, err
	}
	if len(extra) == 0 {
		return ingMap, nil
	}
	out := make(map[string]catalog.Ingredient, len(ingMap)+len(extra))
	for id, ing := range ingMap {
		out[id] = ing
	}
	for id, ing := range extra {
		out[id] = ing
	}
	return out, nil
}

// EvaluateRecipe evaluates a single recipe against req (used by Bếp AI and detail checks).
func (e *Engine) EvaluateRecipe(ctx context.Context, rec catalog.Recipe, req Request) (RecipeMatch, bool, error) {
	if req.Servings <= 0 {
		req.Servings = rec.DefaultServings
	}
	ingMap, err := e.loadNeededIngredients(ctx, []catalog.Recipe{rec}, req.Pantry)
	if err != nil {
		return RecipeMatch{}, false, err
	}
	match, blocked := EvaluateWithIngredients(rec, ingMap, req)
	return match, blocked, nil
}

// EvaluateWithIngredients reuses the same detailed records as the nutrition calculation.
func EvaluateWithIngredients(rec catalog.Recipe, ingMap map[string]catalog.Ingredient, req Request) (RecipeMatch, bool) {
	avoided := normalizeSet(req.Taste.Avoided)
	if ContainsAvoidedIngredient(rec, ingMap, avoided) {
		return RecipeMatch{}, true
	}
	preferred := normalizeSet(req.Taste.PreferredTags)
	pantryAgg := aggregatePantry(req.Pantry, ingMap)
	return EvaluateRecipeWithContext(rec, ingMap, pantryAgg, req.Servings, req.Taste.SpiceLevel, preferred), false
}

// ContainsAvoidedIngredient reports whether rec contains any ingredient matching avoided IDs or avoidTags,
// or whose title names an avoided food. Recipes often omit that food from their list, so the title is
// checked too. The title check runs last because it is the costlier one.
func ContainsAvoidedIngredient(rec catalog.Recipe, ingMap map[string]catalog.Ingredient, avoided map[string]struct{}) bool {
	return containsAvoided(rec, ingMap, avoided, nil)
}

// containsAvoided is ContainsAvoidedIngredient with an optional memo of per-ingredient results,
// keyed by ID, that a caller reuses across the recipes of one request.
func containsAvoided(rec catalog.Recipe, ingMap map[string]catalog.Ingredient, avoided map[string]struct{}, memo map[string]bool) bool {
	if len(avoided) == 0 {
		return false
	}
	for _, line := range rec.Ingredients {
		hit, known := memo[line.IngredientID]
		if !known {
			hit = ingredientAvoided(line.IngredientID, ingMap, avoided)
			if memo != nil {
				memo[line.IngredientID] = hit
			}
		}
		if hit {
			return true
		}
	}
	if !anyDerivedAvoidTag(avoided) {
		return false
	}
	for _, tag := range catalog.RecipeTitleAvoidTags(rec.Title) {
		if _, hit := avoided[tag]; hit {
			return true
		}
	}
	return false
}

// ingredientAvoided reports whether the ingredient id matches an avoided ID or one of its avoid tags.
func ingredientAvoided(id string, ingMap map[string]catalog.Ingredient, avoided map[string]struct{}) bool {
	if _, ok := avoided[textnorm.Normalize(id)]; ok {
		return true
	}
	if ing, ok := ingMap[id]; ok {
		for _, tag := range ing.AvoidTags {
			if _, hit := avoided[textnorm.Normalize(tag)]; hit {
				return true
			}
		}
	}
	return false
}

func anyDerivedAvoidTag(avoided map[string]struct{}) bool {
	for tag := range avoided {
		if catalog.IsDerivedAvoidTag(tag) {
			return true
		}
	}
	return false
}

// PassesFilters checks category, maxMinutes, and avoided ingredients.
func PassesFilters(rec catalog.Recipe, ingMap map[string]catalog.Ingredient, category string, maxMinutes *int, avoided map[string]struct{}) bool {
	if ContainsAvoidedIngredient(rec, ingMap, avoided) {
		return false
	}
	if !catalog.MatchesRecipeCategory(rec, category) {
		return false
	}
	if maxMinutes != nil && *maxMinutes > 0 {
		if rec.TotalMinutes == nil || *rec.TotalMinutes > *maxMinutes {
			return false
		}
	}
	return true
}

type pantryKey struct {
	matchKey string
	state    string
}

type pantryBucket struct {
	lines []PantryItem
}

// pantryIndex groups pantry lines by (match key, state). core holds the keys of known non-staple
// pantry items, and coreKeys counts their distinct match keys. Overlap and pantry-use counting look
// only at core items, so staples alone never make a recipe a candidate.
type pantryIndex struct {
	buckets  map[pantryKey]*pantryBucket
	core     map[pantryKey]struct{}
	coreKeys int
}

// matchKeyOf returns the key that groups id with its interchangeable ingredients. Unknown IDs and
// ingredients without a key (hand-built maps) match only themselves.
func matchKeyOf(id string, ingMap map[string]catalog.Ingredient) string {
	if ing, ok := ingMap[id]; ok && ing.MatchKey != "" {
		return ing.MatchKey
	}
	return id
}

func aggregatePantry(items []PantryItem, ingMap map[string]catalog.Ingredient) *pantryIndex {
	idx := &pantryIndex{buckets: make(map[pantryKey]*pantryBucket, len(items)), core: make(map[pantryKey]struct{})}
	coreKeys := make(map[string]struct{})
	for _, item := range items {
		item = resolvePantryItem(item, ingMap)
		ing, ok := ingMap[item.IngredientID]
		state := strings.TrimSpace(item.State)
		if state == "" && ok {
			state = ing.State
		}
		key := pantryKey{
			matchKey: matchKeyOf(item.IngredientID, ingMap),
			state:    state,
		}
		b, exists := idx.buckets[key]
		if !exists {
			b = &pantryBucket{}
			idx.buckets[key] = b
		}
		b.lines = append(b.lines, item)
		if ok && !ing.Staple {
			idx.core[key] = struct{}{}
			coreKeys[key.matchKey] = struct{}{}
		}
	}
	idx.coreKeys = len(coreKeys)
	return idx
}

// lookup returns the pantry bucket that can satisfy a recipe line for ingredient id, or nil.
func (p *pantryIndex) lookup(id string, ingMap map[string]catalog.Ingredient) *pantryBucket {
	return p.buckets[pantryKey{matchKey: matchKeyOf(id, ingMap), state: ingMap[id].State}]
}

// hasCore reports whether the pantry holds a known non-staple item that satisfies id's key and state.
func (p *pantryIndex) hasCore(id string, ingMap map[string]catalog.Ingredient) bool {
	_, ok := p.core[pantryKey{matchKey: matchKeyOf(id, ingMap), state: ingMap[id].State}]
	return ok
}

// recipeHasCoreLine reports whether rec has a main ingredient that is not a staple.
func recipeHasCoreLine(rec *catalog.Recipe, ingMap map[string]catalog.Ingredient) bool {
	for _, ln := range rec.Ingredients {
		if ln.Role == catalog.RoleMain && !ingMap[ln.IngredientID].Staple {
			return true
		}
	}
	return false
}

// sharesMainIngredient reports whether any main ingredient of rec is present in the pantry.
func sharesMainIngredient(rec *catalog.Recipe, ingMap map[string]catalog.Ingredient, pantry *pantryIndex) bool {
	for _, ln := range rec.Ingredients {
		if ln.Role == catalog.RoleMain && pantry.lookup(ln.IngredientID, ingMap) != nil {
			return true
		}
	}
	return false
}

// sharesCoreIngredient is sharesMainIngredient restricted to core lines (non-staple mains). A recipe
// whose mains are all staples shares no core ingredient, so staples alone never pull it in.
func sharesCoreIngredient(rec *catalog.Recipe, ingMap map[string]catalog.Ingredient, pantry *pantryIndex) bool {
	for _, ln := range rec.Ingredients {
		if ln.Role != catalog.RoleMain || ingMap[ln.IngredientID].Staple {
			continue
		}
		if pantry.hasCore(ln.IngredientID, ingMap) {
			return true
		}
	}
	return false
}

// anySharesMainIngredient scans the whole catalog; it runs only on the empty-result path.
func anySharesMainIngredient(recipes []catalog.Recipe, ingMap map[string]catalog.Ingredient, pantry *pantryIndex) bool {
	for n := range recipes {
		if sharesMainIngredient(&recipes[n], ingMap, pantry) {
			return true
		}
	}
	return false
}

// anySharesCoreIngredient scans the whole catalog and stops at the first recipe that shares a core ingredient.
func anySharesCoreIngredient(recipes []catalog.Recipe, ingMap map[string]catalog.Ingredient, pantry *pantryIndex) bool {
	for n := range recipes {
		if sharesCoreIngredient(&recipes[n], ingMap, pantry) {
			return true
		}
	}
	return false
}

type mergedReqLine struct {
	ingredientID string
	displayName  string
	role         catalog.IngredientRole
	unit         string
	note         string
	hasQty       bool
	qty          float64
}

// Availability levels per core ingredient used for ranking. Anything below availUnknown is insufficient.
const (
	availEnough      = 1.0
	availUnknown     = 0.9
	availPartialBase = 0.5
	availPartialSpan = 0.4
)

// coreTally accumulates one core ingredient (match key) across the recipe lines that name it.
type coreTally struct {
	present   bool // some pantry item satisfies the key, whatever its quantity
	pantryUse bool // a non-staple pantry item satisfies the key
	avail     float64
}

func (t *coreTally) raise(level float64) {
	if level > t.avail {
		t.avail = level
	}
}

// convertPantryLine converts one pantry line into the recipe line's unit. The pantry item's own
// unit conversions apply first, so a group member with its own conversions still counts.
func convertPantryLine(p PantryItem, line mergedReqLine, ingMap map[string]catalog.Ingredient, lineConv map[string]float64) (float64, bool) {
	conv := lineConv
	if p.IngredientID != line.ingredientID {
		conv = ingMap[p.IngredientID].ConversionMap()
	}
	converted, ok := units.Convert(*p.Quantity, p.Unit, line.unit, conv)
	if !ok && p.IngredientID != line.ingredientID {
		converted, ok = units.Convert(*p.Quantity, p.Unit, line.unit, lineConv)
	}
	return converted, ok
}

// EvaluateRecipeWithContext computes missing/unknown status, group, rank score, and reason for rec.
func EvaluateRecipeWithContext(
	rec catalog.Recipe,
	ingMap map[string]catalog.Ingredient,
	pantry *pantryIndex,
	servings int,
	spicePref string,
	preferred map[string]struct{},
) RecipeMatch {
	scale := float64(servings) / float64(rec.DefaultServings)

	// Merge identical ingredient+role lines before comparing against pantry.
	merged := make([]mergedReqLine, 0, len(rec.Ingredients))
	idxMap := make(map[string]int, len(rec.Ingredients))
	for _, line := range rec.Ingredients {
		if line.Role == catalog.RoleOptional {
			continue
		}
		key := line.IngredientID + "|" + string(line.Role)
		if idx, exists := idxMap[key]; exists && line.Quantity != nil && merged[idx].hasQty {
			conv := map[string]float64(nil)
			if ing, ok := ingMap[line.IngredientID]; ok {
				conv = ing.ConversionMap()
			}
			if converted, ok := units.Convert(*line.Quantity*scale, line.Unit, merged[idx].unit, conv); ok {
				merged[idx].qty += converted
				continue
			}
		}
		ml := mergedReqLine{
			ingredientID: line.IngredientID,
			displayName:  line.DisplayName,
			role:         line.Role,
			unit:         line.Unit,
			note:         line.Note,
		}
		if line.Quantity != nil {
			ml.hasQty = true
			ml.qty = *line.Quantity * scale
		}
		idxMap[key] = len(merged)
		merged = append(merged, ml)
	}

	// Core lines are main lines that are not staples. A recipe with no core line treats all its mains as core.
	hasCore := recipeHasCoreLine(&rec, ingMap)

	var (
		missingItems   = []MissingItem{}
		unknownItems   = []UnknownItem{}
		seasoningNotes = []string{}
		matchedMains   []string
		namedKeys      = make(map[string]struct{})
		tallies        = make(map[string]*coreTally)
		tallyOrder     []*coreTally
		missingStaples int
	)

	for _, line := range merged {
		ing := ingMap[line.ingredientID]
		conv := ing.ConversionMap()
		bucket := pantry.lookup(line.ingredientID, ingMap)
		core := line.role == catalog.RoleMain && (!hasCore || !ing.Staple)

		var tally *coreTally
		key := matchKeyOf(line.ingredientID, ingMap)
		if core {
			tally = tallies[key]
			if tally == nil {
				tally = &coreTally{}
				tallies[key] = tally
				tallyOrder = append(tallyOrder, tally)
			}
			tally.present = tally.present || bucket != nil
			tally.pantryUse = tally.pantryUse || pantry.hasCore(line.ingredientID, ingMap)
		}
		// settle records the availability level a satisfied core line reaches. Levels at or above
		// availUnknown are named in the reason text, since those ingredients are not in missingItems.
		settle := func(level float64) {
			if !core {
				return
			}
			tally.raise(level)
			if level < availUnknown {
				return
			}
			if _, seen := namedKeys[key]; !seen {
				namedKeys[key] = struct{}{}
				matchedMains = append(matchedMains, line.displayName)
			}
		}

		if line.role == catalog.RoleToTaste {
			if bucket == nil || len(bucket.lines) == 0 {
				note := line.note
				if note == "" {
					note = "Vừa đủ"
				}
				missingItems = append(missingItems, MissingItem{
					IngredientID: line.ingredientID,
					DisplayName:  line.displayName,
					Note:         note,
					Formatted:    fmt.Sprintf("%s (%s)", line.displayName, strings.ToLower(note)),
				})
			} else {
				seasoningNotes = append(seasoningNotes, fmt.Sprintf("Nêm %s tùy khẩu vị", strings.ToLower(line.displayName)))
			}
			continue
		}

		// RoleMain or RoleRequiredSeasoning
		if bucket == nil || len(bucket.lines) == 0 {
			var reqPtr, missPtr *float64
			formatted := line.displayName
			if line.hasQty {
				r := roundQty(line.qty)
				reqPtr = &r
				missPtr = &r
				formatted = fmt.Sprintf("%s %s", units.FormatQty(r, line.unit), strings.ToLower(line.displayName))
			}
			missingItems = append(missingItems, MissingItem{
				IngredientID: line.ingredientID,
				DisplayName:  line.displayName,
				RequiredQty:  reqPtr,
				MissingQty:   missPtr,
				Unit:         line.unit,
				DisplayUnit:  units.DisplayLabel(line.unit),
				Formatted:    formatted,
			})
			if ing.Staple {
				missingStaples++
			}
			continue
		}

		if !line.hasQty && ing.State == "unknown" && line.note != "" && !ing.Staple {
			// Imported quantities without a compatible measurement require confirmation.
			unknownItems = append(unknownItems, UnknownItem{IngredientID: line.ingredientID, DisplayName: line.displayName, Prompt: "Kiểm tra lượng " + line.displayName + " theo công thức: " + line.note})
			settle(availUnknown)
			continue
		}
		if !line.hasQty {
			// Recipe itself has no target quantity; presence suffices.
			settle(availEnough)
			continue
		}

		available := 0.0
		hasUnknown := false
		for _, pLine := range bucket.lines {
			if pLine.Quantity == nil || *pLine.Quantity <= 0 || strings.TrimSpace(pLine.Unit) == "" {
				hasUnknown = true
				continue
			}
			converted, ok := convertPantryLine(pLine, line, ingMap, conv)
			if !ok {
				hasUnknown = true
				continue
			}
			available += converted
		}

		diff := line.qty - available
		if diff <= 1e-6 {
			settle(availEnough)
			continue
		}

		if hasUnknown && ing.Staple {
			// A staple present without a usable quantity counts as available; staples are never assumed absent.
			settle(availEnough)
			continue
		}

		if hasUnknown {
			reqRounded := roundQty(line.qty)
			unknownItems = append(unknownItems, UnknownItem{
				IngredientID: line.ingredientID,
				DisplayName:  line.displayName,
				RequiredQty:  &reqRounded,
				Unit:         line.unit,
				DisplayUnit:  units.DisplayLabel(line.unit),
				Prompt:       fmt.Sprintf("Bạn có đủ %s %s không?", units.FormatQty(reqRounded, line.unit), strings.ToLower(line.displayName)),
			})
			settle(availUnknown)
			continue
		}

		if core {
			tally.raise(availPartialBase + availPartialSpan*math.Min(1, available/line.qty))
		}
		reqRounded := roundQty(line.qty)
		availRounded := roundQty(available)
		missRounded := roundQty(diff)
		if ing.Staple {
			missingStaples++
		}
		missingItems = append(missingItems, MissingItem{
			IngredientID: line.ingredientID,
			DisplayName:  line.displayName,
			RequiredQty:  &reqRounded,
			AvailableQty: &availRounded,
			MissingQty:   &missRounded,
			Unit:         line.unit,
			DisplayUnit:  units.DisplayLabel(line.unit),
			Formatted:    fmt.Sprintf("%s %s", units.FormatQty(missRounded, line.unit), strings.ToLower(line.displayName)),
		})
	}

	group := GroupCookNow
	if len(missingItems) > 0 {
		group = GroupNeedMore
	} else if len(unknownItems) > 0 {
		group = GroupNeedCheck
	}

	// Ranking inputs. Tallies are walked in recipe order, so the float sum is deterministic.
	var coverageSum float64
	matchedCore, usedPantryCore, insufficient := 0, 0, 0
	for _, t := range tallyOrder {
		coverageSum += t.avail
		if t.present {
			matchedCore++
		}
		if t.pantryUse {
			usedPantryCore++
		}
		if t.avail < availUnknown {
			insufficient++
		}
	}
	totalCore := len(tallyOrder)
	coverage := 0.0
	if totalCore > 0 {
		coverage = coverageSum / float64(totalCore)
	}
	pantryUse := 0.0
	if pantry.coreKeys > 0 {
		pantryUse = math.Min(1, float64(usedPantryCore)/float64(min(3, pantry.coreKeys)))
	}
	score := 0.5*coverage + 0.4*pantryUse -
		0.03*float64(min(5, missingStaples)) -
		0.05*float64(min(3, insufficient))

	reason := buildReason(group, servings, matchedMains, missingItems, unknownItems)
	tasteScore := computeTasteScore(rec, spicePref, preferred)

	return RecipeMatch{
		Recipe:           rec.ToSummary(),
		Group:            group,
		Servings:         servings,
		Reason:           reason,
		MatchedMainCount: matchedCore,
		TotalMainCount:   totalCore,
		MissingItems:     missingItems,
		UnknownItems:     unknownItems,
		SeasoningNotes:   seasoningNotes,
		TasteScore:       tasteScore,
		rankScore:        int64(math.Round(score * 1e6)),
	}
}

func buildReason(group string, servings int, matchedMains []string, missing []MissingItem, unknown []UnknownItem) string {
	switch group {
	case GroupCookNow:
		if len(matchedMains) > 0 {
			limit := min(2, len(matchedMains))
			parts := make([]string, limit)
			for i := 0; i < limit; i++ {
				parts[i] = strings.ToLower(matchedMains[i])
			}
			return fmt.Sprintf("Đủ %s cho %d phần", strings.Join(parts, ", "), servings)
		}
		return fmt.Sprintf("Đủ nguyên liệu cho %d phần", servings)
	case GroupNeedCheck:
		if len(unknown) > 0 {
			return unknown[0].Prompt
		}
		return "Cần kiểm tra lại lượng nguyên liệu đang có"
	default:
		var segments []string
		if len(matchedMains) > 0 {
			limit := min(2, len(matchedMains))
			parts := make([]string, limit)
			for i := 0; i < limit; i++ {
				parts[i] = strings.ToLower(matchedMains[i])
			}
			segments = append(segments, "Có "+strings.Join(parts, ", "))
		}
		if len(missing) > 0 {
			limit := min(2, len(missing))
			missParts := make([]string, limit)
			for i := 0; i < limit; i++ {
				missParts[i] = missing[i].Formatted
			}
			missText := "thiếu " + strings.Join(missParts, ", ")
			if len(missing) > limit {
				missText += fmt.Sprintf(" và %d mục khác", len(missing)-limit)
			}
			if len(segments) > 0 {
				segments = append(segments, missText)
			} else {
				segments = append(segments, "Thiếu "+strings.Join(missParts, ", "))
			}
		}
		return strings.Join(segments, ", ")
	}
}

func computeTasteScore(rec catalog.Recipe, spicePref string, preferred map[string]struct{}) int {
	score := 0
	for _, tag := range rec.Tags {
		if _, ok := preferred[textnorm.Normalize(tag)]; ok {
			score += 2
		}
	}
	switch spicePref {
	case "no_chilli":
		if rec.SpiceLevel == "none" {
			score += 1
		}
	case "mild", "medium", "hot":
		if rec.SpiceLevel == spicePref {
			score += 1
		}
	}
	return score
}

func sortMatches(matches []RecipeMatch) {
	sort.SliceStable(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		if a.rankScore != b.rankScore {
			return a.rankScore > b.rankScore
		}
		if len(a.MissingItems) != len(b.MissingItems) {
			return len(a.MissingItems) < len(b.MissingItems)
		}
		if a.TasteScore != b.TasteScore {
			return a.TasteScore > b.TasteScore
		}
		ma := minutesOrMax(a.Recipe.TotalMinutes)
		mb := minutesOrMax(b.Recipe.TotalMinutes)
		if ma != mb {
			return ma < mb
		}
		return a.Recipe.ID < b.Recipe.ID
	})
}

func minutesOrMax(m *int) int {
	if m == nil {
		return math.MaxInt
	}
	return *m
}

func roundQty(v float64) float64 {
	return math.Round(v*100) / 100
}

func normalizeSet(items []string) map[string]struct{} {
	if len(items) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(items))
	for _, item := range items {
		if n := textnorm.Normalize(item); n != "" {
			out[n] = struct{}{}
		}
	}
	return out
}

func (e *Engine) loadNeededIngredients(ctx context.Context, recipes []catalog.Recipe, pantry []PantryItem) (map[string]catalog.Ingredient, error) {
	idSet := make(map[string]struct{})
	for _, rec := range recipes {
		for _, line := range rec.Ingredients {
			idSet[line.IngredientID] = struct{}{}
		}
	}
	for _, p := range pantry {
		if p.IngredientID != "" {
			idSet[p.IngredientID] = struct{}{}
		}
	}
	ids := make([]string, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	return e.store.GetIngredientsByIDs(ctx, ids)
}
