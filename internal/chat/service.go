package chat

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/nutrition"
	"comnhalacanh-backend/internal/recommendation"
	"comnhalacanh-backend/internal/textnorm"
)

const (
	MaxMessageLength = 500
	MaxHistoryTurns  = 6
)

var (
	ErrInvalidChatInput = errors.New("invalid chat input")
	ErrRecipeNotFound   = errors.New("recipe not found")
	ErrRecipeAvoided    = errors.New("recipe contains avoided ingredient")
	servingPattern      = regexp.MustCompile(`(\d+)\s*(phan|nguoi|suat)`)
)

// HistoryTurn represents one prior conversation turn passed by the client (stateless guest mode).
type HistoryTurn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Request is the POST /v1/chat request payload.
type Request struct {
	TurnID   string                      `json:"turnId"`
	Message  string                      `json:"message"`
	RecipeID string                      `json:"recipeId,omitempty"`
	Servings int                         `json:"servings,omitempty"`
	Pantry   []recommendation.PantryItem `json:"pantry,omitempty"`
	Taste    recommendation.TasteInput   `json:"taste,omitempty"`
	History  []HistoryTurn               `json:"history,omitempty"`
}

// CalculationSummary is the authoritative Go-computed state attached to chat responses.
type CalculationSummary struct {
	RecipeID       string                       `json:"recipeId"`
	Servings       int                          `json:"servings"`
	Group          string                       `json:"group"`
	Reason         string                       `json:"reason"`
	MissingItems   []recommendation.MissingItem `json:"missingItems"`
	UnknownItems   []recommendation.UnknownItem `json:"unknownItems"`
	SeasoningNotes []string                     `json:"seasoningNotes,omitempty"`
}

// Response is the POST /v1/chat response payload.
type Response struct {
	TurnID      string                  `json:"turnId"`
	Reply       string                  `json:"reply"`
	Recipes     []catalog.RecipeSummary `json:"recipes"`
	Calculation *CalculationSummary     `json:"calculation,omitempty"`
	Nutrition   *nutrition.Estimate     `json:"nutrition,omitempty"`
}

// Service coordinates catalog lookup, Go recommendation/nutrition computation, and model inference.
type Service struct {
	store  catalog.Store
	engine *recommendation.Engine
	client InferenceClient
}

// NewService creates a chat Service.
func NewService(store catalog.Store, engine *recommendation.Engine, client InferenceClient) *Service {
	return &Service{
		store:  store,
		engine: engine,
		client: client,
	}
}

// Reply validates the request, computes authoritative Go data, invokes InferenceClient,
// and strips any hallucinated or avoided recipe IDs before returning.
func (s *Service) Reply(ctx context.Context, req Request) (Response, error) {
	turnID := strings.TrimSpace(req.TurnID)
	msg := strings.TrimSpace(req.Message)
	if msg == "" || utf8.RuneCountInString(msg) > MaxMessageLength {
		return Response{}, fmt.Errorf("%w: message must be between 1 and %d characters", ErrInvalidChatInput, MaxMessageLength)
	}
	if req.Servings < 0 || req.Servings > 50 {
		return Response{}, fmt.Errorf("%w: servings must be between 1 and 50", ErrInvalidChatInput)
	}

	history := req.History
	if len(history) > MaxHistoryTurns {
		history = history[len(history)-MaxHistoryTurns:]
	}

	servings := req.Servings
	if inferred, ok := extractServingsFromQuestion(msg); ok {
		servings = inferred
	}
	if servings <= 0 {
		servings = 2
	}

	allRecipes, err := s.store.ListAllRecipes(ctx)
	if err != nil {
		return Response{}, err
	}

	recipeByID := make(map[string]catalog.Recipe, len(allRecipes))
	ingIDSet := make(map[string]struct{})
	for _, r := range allRecipes {
		recipeByID[r.ID] = r
		for _, line := range r.Ingredients {
			ingIDSet[line.IngredientID] = struct{}{}
		}
	}
	for _, p := range req.Pantry {
		if p.IngredientID != "" {
			ingIDSet[p.IngredientID] = struct{}{}
		}
	}
	ingIDs := make([]string, 0, len(ingIDSet))
	for id := range ingIDSet {
		ingIDs = append(ingIDs, id)
	}
	ingMap, err := s.store.GetIngredientsByIDs(ctx, ingIDs)
	if err != nil {
		return Response{}, err
	}

	avoided := make(map[string]struct{}, len(req.Taste.Avoided))
	for _, a := range req.Taste.Avoided {
		if n := textnorm.Normalize(a); n != "" {
			avoided[n] = struct{}{}
		}
	}

	var focused *catalog.Recipe
	var calcSummary *CalculationSummary
	var nutritionEst *nutrition.Estimate

	if req.RecipeID != "" {
		rec, exists := recipeByID[req.RecipeID]
		if !exists {
			return Response{}, ErrRecipeNotFound
		}
		if recommendation.ContainsAvoidedIngredient(rec, ingMap, avoided) {
			return Response{}, ErrRecipeAvoided
		}
		focused = &rec

		if req.Servings == 0 {
			if inferred, ok := extractServingsFromQuestion(msg); ok {
				servings = inferred
			} else {
				servings = rec.DefaultServings
			}
		}

		match, _, err := s.engine.EvaluateRecipe(ctx, rec, recommendation.Request{
			Pantry:   req.Pantry,
			Servings: servings,
			Taste:    req.Taste,
		})
		if err != nil {
			return Response{}, err
		}

		calcSummary = &CalculationSummary{
			RecipeID:       rec.ID,
			Servings:       servings,
			Group:          match.Group,
			Reason:         match.Reason,
			MissingItems:   match.MissingItems,
			UnknownItems:   match.UnknownItems,
			SeasoningNotes: match.SeasoningNotes,
		}
		est := nutrition.Calculate(rec, ingMap, servings)
		nutritionEst = &est
	}

	recResp, err := s.engine.Recommend(ctx, recommendation.Request{
		Pantry:   req.Pantry,
		Servings: servings,
		Taste:    req.Taste,
	})
	if err != nil {
		return Response{}, err
	}
	candidates := make([]recommendation.RecipeMatch, 0, len(recResp.CookNow)+len(recResp.NeedCheck)+len(recResp.NeedMore))
	candidates = append(candidates, recResp.CookNow...)
	candidates = append(candidates, recResp.NeedCheck...)
	candidates = append(candidates, recResp.NeedMore...)

	modelReply, err := s.client.Generate(ctx, InferenceInput{
		UserMessage:      msg,
		History:          history,
		Servings:         servings,
		FocusedRecipe:    focused,
		Calculation:      calcSummary,
		Nutrition:        nutritionEst,
		CandidateMatches: candidates,
		Taste:            req.Taste,
	})
	if err != nil {
		return Response{}, err
	}

	// Grounded verification: keep only existing recipes that do NOT violate avoided ingredients.
	cards := make([]catalog.RecipeSummary, 0, len(modelReply.ReferencedRecipeIDs))
	seenCards := make(map[string]struct{}, len(modelReply.ReferencedRecipeIDs))
	for _, id := range modelReply.ReferencedRecipeIDs {
		if _, seen := seenCards[id]; seen {
			continue
		}
		rec, exists := recipeByID[id]
		if !exists {
			continue
		}
		if recommendation.ContainsAvoidedIngredient(rec, ingMap, avoided) {
			continue
		}
		seenCards[id] = struct{}{}
		cards = append(cards, rec.ToSummary())
	}

	// If focused recipe is valid and no cards survived (e.g. model forgot to list it), include focused card.
	if focused != nil && len(cards) == 0 {
		cards = append(cards, focused.ToSummary())
	}

	return Response{
		TurnID:      turnID,
		Reply:       strings.TrimSpace(modelReply.ReplyText),
		Recipes:     cards,
		Calculation: calcSummary,
		Nutrition:   nutritionEst,
	}, nil
}

func extractServingsFromQuestion(msg string) (int, bool) {
	norm := textnorm.Normalize(msg)
	matches := servingPattern.FindStringSubmatch(norm)
	if len(matches) < 2 {
		return 0, false
	}
	n, err := strconv.Atoi(matches[1])
	if err != nil || n <= 0 || n > 50 {
		return 0, false
	}
	return n, true
}
