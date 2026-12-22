package chat

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/nutrition"
	"comnhalacanh-backend/internal/recommendation"
	"comnhalacanh-backend/internal/textnorm"
)

const (
	MaxMessageLength = 500
	MaxHistoryTurns  = 6
	maxCandidates    = 5
)

var (
	ErrInvalidChatInput = errors.New("invalid chat input")
	ErrRecipeNotFound   = errors.New("recipe not found")
	ErrRecipeAvoided    = errors.New("recipe contains avoided ingredient")
	servingPattern      = regexp.MustCompile(`(\d+)\s*(phan|nguoi|suat)`)
)

type loggerKey struct{}

// WithLogger attaches request-scoped metadata without logging the conversation.
func WithLogger(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, logger)
}

func loggerFor(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(loggerKey{}).(*slog.Logger); ok {
		return logger
	}
	return slog.Default()
}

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
	store           catalog.Store
	engine          *recommendation.Engine
	client          InferenceClient
	nutritionBundle *nutrition.MVPBundle
	nutritionFlags  nutrition.MVPFlags
}

// NewService creates a chat Service.
func NewService(store catalog.Store, engine *recommendation.Engine, client InferenceClient) *Service {
	return &Service{
		store:  store,
		engine: engine,
		client: client,
	}
}

// SetNutrition configures the shared macro-bundle/v3 calculator and feature flags for chat replies.
func (s *Service) SetNutrition(bundle *nutrition.MVPBundle, flags nutrition.MVPFlags) {
	s.nutritionBundle = bundle
	s.nutritionFlags = flags
}

// Reply validates the request, computes authoritative Go data, invokes InferenceClient,
// and strips any hallucinated or avoided recipe IDs before returning.
func (s *Service) Reply(ctx context.Context, req Request) (Response, error) {
	return s.reply(ctx, req, nil)
}

// ReplyStream is Reply with reply deltas passed to onDelta while the model generates.
// Clients without streaming support produce no deltas; the final Response is the same.
// Once a delta has been emitted, failures are returned instead of the catalog fallback.
func (s *Service) ReplyStream(ctx context.Context, req Request, onDelta func(string) error) (Response, error) {
	return s.reply(ctx, req, onDelta)
}

func (s *Service) reply(ctx context.Context, req Request, onDelta func(string) error) (Response, error) {
	turnID := strings.TrimSpace(req.TurnID)
	msg := strings.TrimSpace(req.Message)
	if msg == "" || utf8.RuneCountInString(msg) > MaxMessageLength {
		return Response{}, fmt.Errorf("%w: message must be between 1 and %d characters", ErrInvalidChatInput, MaxMessageLength)
	}
	if req.Servings < 0 || req.Servings > 50 {
		return Response{}, fmt.Errorf("%w: servings must be between 1 and 50", ErrInvalidChatInput)
	}

	for _, p := range req.Pantry {
		if p.Quantity != nil && *p.Quantity <= 0 {
			return Response{}, fmt.Errorf("%w: quantity must be positive", ErrInvalidChatInput)
		}
	}
	history := req.History
	if len(history) > MaxHistoryTurns {
		history = history[len(history)-MaxHistoryTurns:]
	}

	// The gateway accepts at most 3000 characters per historical message.
	// A full recipe reply can exceed that. Keep the original client data intact.
	history = append([]HistoryTurn(nil), history...)
	for i := range history {
		if utf8.RuneCountInString(history[i].Content) > 3000 {
			history[i].Content = string([]rune(history[i].Content)[:3000])
		}
	}
	servings := req.Servings
	if inferred, ok := extractServingsFromQuestion(msg); ok {
		servings = inferred
	}
	if servings <= 0 {
		servings = 2
	}

	start := time.Now()
	idx, ingMap, err := catalog.ChatData(ctx, s.store)
	if err != nil {
		return Response{}, err
	}
	loaded := time.Now()
	avoided := make(map[string]struct{}, len(req.Taste.Avoided))
	for _, a := range req.Taste.Avoided {
		if n := textnorm.Normalize(a); n != "" {
			avoided[n] = struct{}{}
		}
	}

	focused, clarify, err := resolveRecipe(idx, req, history, ingMap, avoided)
	if err != nil {
		return Response{}, err
	}
	if clarify != nil {
		return *clarify, nil
	}
	resolved := time.Now()
	var calcSummary *CalculationSummary
	var nutritionEst *nutrition.Estimate
	var candidates []recommendation.RecipeMatch

	if focused != nil {
		rec := *focused
		if req.Servings == 0 {
			if inferred, ok := extractServingsFromQuestion(msg); ok {
				servings = inferred
			} else {
				servings = rec.DefaultServings
			}
		}

		ids := make([]string, 0, len(rec.Ingredients)+len(req.Pantry))
		for _, line := range rec.Ingredients {
			ids = append(ids, line.IngredientID)
		}
		for _, item := range req.Pantry {
			ids = append(ids, item.IngredientID)
		}
		detail, err := s.store.GetIngredientsByIDs(ctx, ids)
		if err != nil {
			return Response{}, err
		}
		match, blocked := recommendation.EvaluateWithIngredients(rec, detail, recommendation.Request{
			Pantry:   req.Pantry,
			Servings: servings,
			Taste:    req.Taste,
		})
		if blocked {
			return Response{}, ErrRecipeAvoided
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
		var est nutrition.Estimate
		if s.nutritionFlags.Enabled {
			est = s.nutritionBundle.CalculateWithFlags(rec, detail, servings, s.nutritionFlags)
		} else {
			est = nutrition.Calculate(rec, detail, servings)
		}
		nutritionEst = &est
	} else if found, usePantry, err := s.searchCandidates(ctx, idx, ingMap, req, servings); err != nil {
		return Response{}, err
	} else if len(found) > 0 {
		candidates = found
	} else if usePantry && len(req.Pantry) > 0 {
		recResp, err := s.engine.Recommend(ctx, recommendation.Request{
			Pantry:   req.Pantry,
			Servings: servings,
			Taste:    req.Taste,
		})
		if err != nil {
			return Response{}, err
		}
		for _, group := range [][]recommendation.RecipeMatch{recResp.CookNow, recResp.NeedCheck, recResp.NeedMore} {
			candidates = append(candidates, group[:min(len(group), maxCandidates-len(candidates))]...)
		}
	}
	prepared := time.Now()
	input := InferenceInput{
		UserMessage:      msg,
		History:          history,
		Servings:         servings,
		FocusedRecipe:    focused,
		Calculation:      calcSummary,
		Nutrition:        nutritionEst,
		CandidateMatches: candidates,
		Taste:            req.Taste,
	}
	var modelReply ModelReply
	emitted := false
	if sc, ok := s.client.(StreamingInferenceClient); ok && onDelta != nil {
		modelReply, err = sc.GenerateStream(ctx, input, func(text string) error {
			emitted = true
			return onDelta(text)
		})
	} else {
		modelReply, err = s.client.Generate(ctx, input)
	}
	loggerFor(ctx).InfoContext(ctx, "chat stages",
		"catalog_ms", loaded.Sub(start).Milliseconds(), "resolve_ms", resolved.Sub(loaded).Milliseconds(),
		"prepare_ms", prepared.Sub(resolved).Milliseconds(), "gateway_ms", time.Since(prepared).Milliseconds(),
		"focused", focused != nil, "candidates", len(candidates), "failed", err != nil,
		"timeout", errors.Is(err, ErrInferenceTimeout))
	if err != nil {
		// An unavailable gateway cannot validate generated text. For simple
		// catalog lookups only, offer the already filtered card without
		// inventing an answer or claiming that model inference succeeded.
		// Once deltas reached the client, the reply cannot switch to a card.
		if !emitted && ctx.Err() == nil && focused != nil && len(avoided) == 0 && !errors.Is(err, errOutsideContext) &&
			(errors.Is(err, ErrInferenceTimeout) || errors.Is(err, ErrInferenceUnavailable)) &&
			cardLookup(msg, focused.Title) {
			return Response{TurnID: turnID, Reply: "Bếp AI đang tạm gián đoạn. Bạn có thể mở thẻ công thức bên dưới để xem cách làm.",
				Recipes: []catalog.RecipeSummary{focused.ToSummary()}}, nil
		}
		return Response{}, err
	}

	// Grounded verification: keep only existing recipes that do NOT violate avoided ingredients.
	var cardIDs []string
	if focused == nil {
		for _, rec := range taughtRecipes(idx, modelReply.ReplyText) {
			// A cited recipe with this title is the one the model was given.
			if slices.ContainsFunc(modelReply.ReferencedRecipeIDs, func(id string) bool {
				cited := idx.ByID(id)
				return cited != nil && catalog.TitleWords(cited.Title) == catalog.TitleWords(rec.Title)
			}) {
				continue
			}
			cardIDs = append(cardIDs, rec.ID)
		}
	}
	cardIDs = append(cardIDs, modelReply.ReferencedRecipeIDs...)
	cards := make([]catalog.RecipeSummary, 0, len(cardIDs))
	seenCards := make(map[string]struct{}, len(cardIDs))
	for _, id := range cardIDs {
		if _, seen := seenCards[id]; seen {
			continue
		}
		ptr := idx.ByID(id)
		if ptr == nil || (focused != nil && focused.ID != id) {
			continue
		}
		rec := *ptr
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
