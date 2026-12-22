package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/nutrition"
	"comnhalacanh-backend/internal/recommendation"
	"comnhalacanh-backend/internal/textnorm"
	"comnhalacanh-backend/internal/units"
)

var (
	ErrInferenceTimeout     = errors.New("chat inference timeout")
	ErrInferenceUnavailable = errors.New("chat inference unavailable")
	errOutsideContext       = fmt.Errorf("%w: reference outside supplied context", ErrInferenceUnavailable)
)

// InferenceInput carries strictly Go-grounded context to the inference model.
type InferenceInput struct {
	UserMessage      string
	History          []HistoryTurn
	Servings         int
	FocusedRecipe    *catalog.Recipe
	Calculation      *CalculationSummary
	Nutrition        *nutrition.Estimate
	CandidateMatches []recommendation.RecipeMatch
	Taste            recommendation.TasteInput
}

// ModelReply is the raw structured output returned by an InferenceClient before Go verification.
type ModelReply struct {
	ReplyText           string   `json:"replyText"`
	ReferencedRecipeIDs []string `json:"referencedRecipeIds"`
}

// InferenceClient abstracts local grounded fallback and external Qwen inference endpoints.
type InferenceClient interface {
	Generate(ctx context.Context, input InferenceInput) (ModelReply, error)
}

// StreamingInferenceClient is optionally implemented by clients that can report
// replyText deltas while the model is still generating.
type StreamingInferenceClient interface {
	GenerateStream(ctx context.Context, input InferenceInput, onDelta func(string) error) (ModelReply, error)
}

var _ StreamingInferenceClient = (*QwenClient)(nil)

// DefaultQwenModel is the gateway alias for the IQ3_XXS and IQ3_S profiles.
const DefaultQwenModel = "qwen3.8-flash-next"

// QwenClient calls an OpenAI-compatible Qwen inference server.
// Credentials and user prompts are never logged.
type QwenClient struct {
	baseURL    string
	apiKey     string
	model      string
	timeout    time.Duration
	httpClient *http.Client
}

// NewQwenClient constructs a QwenClient targeting baseURL.
func NewQwenClient(baseURL, apiKey, model string, timeout time.Duration) *QwenClient {
	if model == "" {
		model = DefaultQwenModel
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &QwenClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		model:   model,
		timeout: timeout,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

type chatCompletionReq struct {
	Model       string              `json:"model"`
	Messages    []chatCompletionMsg `json:"messages"`
	Temperature float64             `json:"temperature"`
	MaxTokens   int                 `json:"max_tokens,omitempty"`
	Stream      bool                `json:"stream,omitempty"`
}

type chatCompletionMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatCompletionResp struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

type chatCompletionChunk struct {
	Choices []struct {
		FinishReason *string `json:"finish_reason"`
		Delta        struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Error json.RawMessage `json:"error"`
}

// maxUpstreamBytes caps one gateway response, streamed or not.
const maxUpstreamBytes = 1 << 20

// Generate sends grounded recipe/calculation context to Qwen and parses the reply.
func (c *QwenClient) Generate(ctx context.Context, input InferenceInput) (ModelReply, error) {
	return c.generate(ctx, input, nil)
}

// GenerateStream is Generate with replyText deltas passed to onDelta as they are decoded.
// An error from onDelta stops the request and is returned unchanged.
func (c *QwenClient) GenerateStream(ctx context.Context, input InferenceInput, onDelta func(string) error) (ModelReply, error) {
	return c.generate(ctx, input, onDelta)
}

func (c *QwenClient) generate(ctx context.Context, input InferenceInput, onDelta func(string) error) (ModelReply, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	stream := onDelta != nil
	payload, err := buildCompletionPayload(c.model, input, stream)
	if err != nil {
		return ModelReply{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return ModelReply{}, fmt.Errorf("%w: %v", ErrInferenceUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if isTimeoutErr(err) {
			return ModelReply{}, ErrInferenceTimeout
		}
		return ModelReply{}, fmt.Errorf("%w: %v", ErrInferenceUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		loggerFor(ctx).WarnContext(ctx, "inference response", "status", resp.StatusCode, "challenge", resp.Header.Get("cf-mitigated") == "challenge")
	}
	if err := statusError(resp.StatusCode); err != nil {
		return ModelReply{}, err
	}

	if stream && !isJSONResponse(resp.Header) {
		return readCompletionStream(ctx, resp.Body, input, onDelta)
	}
	return readCompletionJSON(ctx, resp.Body, input)
}

func buildCompletionPayload(model string, input InferenceInput, stream bool) ([]byte, error) {
	contextBlob, err := json.Marshal(buildModelContextPayload(input))
	if err != nil {
		return nil, fmt.Errorf("marshal chat context: %w", err)
	}

	systemPrompt := `Bạn là Bếp AI của ứng dụng Cơm Nhà Lá Cành.
Quy tắc bắt buộc:
1. Chỉ trả lời bằng tiếng Việt tự nhiên, ngắn gọn, dễ làm theo.
2. Chỉ sử dụng số liệu định lượng, lượng thiếu và dinh dưỡng từ phần "goCalculation" và "nutrition" do hệ thống cung cấp; KHÔNG tự bịa số liệu mới.
3. Khi dinh dưỡng có status là "partial", phải nêu rõ tạm tính X/Y nguyên liệu (calculatedLineCount/totalLineCount) và số nguyên liệu chính còn thiếu (missingMainCount/totalMainCount) nếu có. Khi seasoningOrOptionalOnly là true hoặc chưa tính được nguyên liệu chính nào, KHÔNG nêu số kcal của món.
4. Không gợi ý bất kỳ món nào chứa nguyên liệu trong danh sách "avoided".
5. Chỉ gắn ID món ăn hợp lệ có trong dữ liệu ngữ cảnh vào "referencedRecipeIds".
6. Trả lời dưới dạng JSON thuần: {"replyText": "...", "referencedRecipeIds": ["..."]}.`

	messages := make([]chatCompletionMsg, 0, 2+len(input.History)+1)
	messages = append(messages,
		chatCompletionMsg{Role: "system", Content: systemPrompt},
		chatCompletionMsg{Role: "system", Content: "Dữ liệu đã kiểm chứng từ Go:\n" + string(contextBlob)},
	)
	for _, h := range input.History {
		role := "user"
		if h.Role == "assistant" {
			role = "assistant"
		}
		messages = append(messages, chatCompletionMsg{Role: role, Content: h.Content})
	}
	messages = append(messages, chatCompletionMsg{Role: "user", Content: input.UserMessage})

	return json.Marshal(chatCompletionReq{
		Model:       model,
		Messages:    messages,
		Temperature: 0.2,
		MaxTokens:   900,
		Stream:      stream,
	})
}

// statusError maps a non-2xx gateway status to the inference errors.
func statusError(code int) error {
	switch {
	case code == http.StatusGatewayTimeout || code == http.StatusRequestTimeout:
		return ErrInferenceTimeout
	case code < 200 || code >= 300:
		return fmt.Errorf("%w: status %d", ErrInferenceUnavailable, code)
	}
	return nil
}

func isJSONResponse(h http.Header) bool {
	mt, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
	return mt == "application/json"
}

func readError(ctx context.Context, err error) error {
	if isTimeoutErr(err) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ErrInferenceTimeout
	}
	return fmt.Errorf("%w: read body", ErrInferenceUnavailable)
}

func readCompletionJSON(ctx context.Context, body io.Reader, input InferenceInput) (ModelReply, error) {
	raw, err := io.ReadAll(io.LimitReader(body, maxUpstreamBytes))
	if err != nil {
		return ModelReply{}, readError(ctx, err)
	}
	var parsed chatCompletionResp
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
		return ModelReply{}, fmt.Errorf("%w: malformed completion response", ErrInferenceUnavailable)
	}
	return finishReply(parsed.Choices[0].Message.Content, input)
}

// readCompletionStream reads an OpenAI-style SSE completion. Deltas come from the
// decoded replyText; the final reply is parsed from the complete joined content.
func readCompletionStream(ctx context.Context, body io.Reader, input InferenceInput, onDelta func(string) error) (ModelReply, error) {
	lr := &io.LimitedReader{R: body, N: maxUpstreamBytes + 1}
	br := bufio.NewReader(lr)
	var content strings.Builder
	ex := newReplyTextExtractor()
	finished := false

	handle := func(line string) (bool, error) {
		if line == "" || strings.HasPrefix(line, ":") {
			return false, nil
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		if field != "data" || value == "" {
			return false, nil
		}
		if value == "[DONE]" {
			return true, nil
		}
		var chunk chatCompletionChunk
		if err := json.Unmarshal([]byte(value), &chunk); err != nil {
			return false, fmt.Errorf("%w: malformed stream chunk", ErrInferenceUnavailable)
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			return false, fmt.Errorf("%w: upstream stream error", ErrInferenceUnavailable)
		}
		if len(chunk.Choices) == 0 {
			return false, nil
		}
		choice := chunk.Choices[0]
		if choice.FinishReason != nil && *choice.FinishReason != "" {
			finished = true
		}
		if choice.Delta.Content == "" {
			return false, nil
		}
		content.WriteString(choice.Delta.Content)
		if text := ex.Feed([]byte(choice.Delta.Content)); text != "" {
			if err := onDelta(text); err != nil {
				return false, err
			}
		}
		return false, nil
	}

	done := false
	for !done {
		line, readErr := br.ReadString('\n')
		if lr.N <= 0 {
			return ModelReply{}, fmt.Errorf("%w: response too large", ErrInferenceUnavailable)
		}
		if readErr != nil && readErr != io.EOF {
			return ModelReply{}, readError(ctx, readErr)
		}
		var err error
		if done, err = handle(strings.TrimRight(line, "\r\n")); err != nil {
			return ModelReply{}, err
		}
		if readErr == io.EOF {
			break
		}
	}
	if !done || !finished {
		return ModelReply{}, fmt.Errorf("%w: incomplete stream", ErrInferenceUnavailable)
	}
	if text := ex.Finish(); text != "" {
		if err := onDelta(text); err != nil {
			return ModelReply{}, err
		}
	}
	return finishReply(content.String(), input)
}

// finishReply parses the joined model content and rejects IDs outside the supplied context.
func finishReply(raw string, input InferenceInput) (ModelReply, error) {
	content := strings.TrimSpace(raw)
	if content == "" {
		return ModelReply{}, fmt.Errorf("%w: empty reply", ErrInferenceUnavailable)
	}
	reply := parseModelJSONOrText(content)
	for _, id := range reply.ReferencedRecipeIDs {
		permitted := input.FocusedRecipe != nil && id == input.FocusedRecipe.ID
		if input.FocusedRecipe == nil {
			for _, m := range input.CandidateMatches[:min(maxCandidates, len(input.CandidateMatches))] {
				if id == m.Recipe.ID {
					permitted = true
					break
				}
			}
		}
		if !permitted {
			return ModelReply{}, errOutsideContext
		}
	}
	return reply, nil
}

func isTimeoutErr(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func parseModelJSONOrText(content string) ModelReply {
	cleaned := strings.TrimSpace(content)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)

	var out ModelReply
	if err := json.Unmarshal([]byte(cleaned), &out); err == nil && strings.TrimSpace(out.ReplyText) != "" {
		return out
	}
	return ModelReply{ReplyText: content}
}

func buildModelContextPayload(input InferenceInput) map[string]any {
	payload := map[string]any{
		"servings": input.Servings,
		"avoided":  input.Taste.Avoided,
	}
	if input.FocusedRecipe != nil {
		payload["focusedRecipe"] = map[string]any{
			"id":              input.FocusedRecipe.ID,
			"title":           input.FocusedRecipe.Title,
			"defaultServings": input.FocusedRecipe.DefaultServings,
			"totalMinutes":    input.FocusedRecipe.TotalMinutes,
			"tips":            input.FocusedRecipe.Tips,
		}
	}
	if input.Calculation != nil {
		payload["goCalculation"] = input.Calculation
	}
	if input.Nutrition != nil {
		payload["nutrition"] = input.Nutrition
	}
	if len(input.CandidateMatches) > 0 {
		limit := min(maxCandidates, len(input.CandidateMatches))
		cands := make([]map[string]any, 0, limit)
		for _, m := range input.CandidateMatches[:limit] {
			cands = append(cands, map[string]any{
				"id":     m.Recipe.ID,
				"title":  m.Recipe.Title,
				"group":  m.Group,
				"reason": m.Reason,
			})
		}
		payload["candidates"] = cands
	}
	return payload
}

// LocalGroundedClient answers deterministically in Vietnamese using Go's precomputed calculations
// when no GPU/Qwen server is attached (CHAT_MODE=local).
type LocalGroundedClient struct{}

// NewLocalGroundedClient creates a deterministic local responder.
func NewLocalGroundedClient() *LocalGroundedClient {
	return &LocalGroundedClient{}
}

// Generate produces a Vietnamese reply strictly grounded in Go's calculation and catalog data.
func (c *LocalGroundedClient) Generate(_ context.Context, input InferenceInput) (ModelReply, error) {
	normMsg := textnorm.Normalize(input.UserMessage)

	if input.FocusedRecipe != nil && input.Calculation != nil {
		calc := input.Calculation
		ids := []string{input.FocusedRecipe.ID}

		// Question about nutrition / macros
		if containsAny(normMsg, "calo", "kcal", "dinh duong", "macro", "dam", "protein", "beo", "carb") {
			if input.Nutrition != nil {
				n := input.Nutrition
				noMainCalculated := n.SeasoningOrOptionalOnly || (n.TotalMainCount > 0 && n.CalculatedMainCount == 0)
				if noMainCalculated && n.Status != nutrition.StatusInsufficientData {
					reply := fmt.Sprintf(
						"Hiện chưa tính được nguyên liệu chính nào của món %s",
						input.FocusedRecipe.Title,
					)
					if n.TotalLineCount > 0 {
						reply += fmt.Sprintf(" (tạm tính %d/%d nguyên liệu", n.CalculatedLineCount, n.TotalLineCount)
						if n.MissingMainCount > 0 && n.TotalMainCount > 0 {
							reply += fmt.Sprintf(", thiếu %d/%d nguyên liệu chính", n.MissingMainCount, n.TotalMainCount)
						}
						reply += ")"
					}
					reply += ", nên không hiển thị năng lượng (kcal) cả món."
					if len(n.UncalculatedItems) > 0 {
						reply += " Chưa tính: " + strings.Join(n.UncalculatedItems, ", ") + "."
					}
					return ModelReply{ReplyText: reply, ReferencedRecipeIDs: ids}, nil
				}
				if n.PerServing != nil && n.Status != nutrition.StatusInsufficientData {
					p := n.PerServing
					reply := fmt.Sprintf(
						"Ước tính cho món %s (%d phần): mỗi phần khoảng %s kcal (đạm %s g, carbohydrate %s g, chất béo %s g).",
						input.FocusedRecipe.Title, n.Servings,
						units.FormatNumber(p.Kcal), units.FormatNumber(p.ProteinG),
						units.FormatNumber(p.CarbsG), units.FormatNumber(p.FatG),
					)
					if n.Status == nutrition.StatusPartial {
						if n.TotalLineCount > 0 {
							reply += fmt.Sprintf(" Tạm tính %d/%d nguyên liệu", n.CalculatedLineCount, n.TotalLineCount)
							if n.MissingMainCount > 0 && n.TotalMainCount > 0 {
								reply += fmt.Sprintf(" (thiếu %d/%d nguyên liệu chính)", n.MissingMainCount, n.TotalMainCount)
							}
							reply += "."
						}
						if len(n.UncalculatedItems) > 0 {
							reply += " Chưa tính: " + strings.Join(n.UncalculatedItems, ", ") + "."
						}
					} else if len(n.UncalculatedItems) > 0 {
						reply += " Chưa tính: " + strings.Join(n.UncalculatedItems, ", ") + "."
					}
					return ModelReply{ReplyText: reply, ReferencedRecipeIDs: ids}, nil
				}
			}
			return ModelReply{
				ReplyText:           fmt.Sprintf("Hiện chưa đủ dữ liệu dinh dưỡng cho toàn bộ nguyên liệu chính của món %s.", input.FocusedRecipe.Title),
				ReferencedRecipeIDs: ids,
			}, nil
		}

		// Question about cooking tips
		if containsAny(normMsg, "meo", "bi quyet", "luu y") && len(input.FocusedRecipe.Tips) > 0 {
			return ModelReply{
				ReplyText:           fmt.Sprintf("Mẹo nấu món %s: %s", input.FocusedRecipe.Title, strings.Join(input.FocusedRecipe.Tips, " ")),
				ReferencedRecipeIDs: ids,
			}, nil
		}

		// Default focused recipe sufficiency answer using Go's calculation
		switch calc.Group {
		case recommendation.GroupCookNow:
			return ModelReply{
				ReplyText: fmt.Sprintf(
					"Với nguyên liệu hiện có, bạn nấu được %d phần %s theo công thức gốc (%s).",
					calc.Servings, input.FocusedRecipe.Title, calc.Reason,
				),
				ReferencedRecipeIDs: ids,
			}, nil
		case recommendation.GroupNeedCheck:
			prompts := make([]string, 0, len(calc.UnknownItems))
			for _, u := range calc.UnknownItems {
				prompts = append(prompts, u.Prompt)
			}
			return ModelReply{
				ReplyText: fmt.Sprintf(
					"Để nấu %d phần %s, bếp cần kiểm tra lại lượng nguyên liệu chưa rõ: %s",
					calc.Servings, input.FocusedRecipe.Title, strings.Join(prompts, " "),
				),
				ReferencedRecipeIDs: ids,
			}, nil
		default:
			missingText := make([]string, 0, len(calc.MissingItems))
			for _, m := range calc.MissingItems {
				if m.RequiredQty != nil && m.MissingQty != nil && m.AvailableQty != nil {
					missingText = append(missingText, fmt.Sprintf("%s (công thức cần %s, bạn đang có %s, còn thiếu %s)",
						strings.ToLower(m.DisplayName),
						units.FormatQty(*m.RequiredQty, m.Unit),
						units.FormatQty(*m.AvailableQty, m.Unit),
						units.FormatQty(*m.MissingQty, m.Unit),
					))
				} else {
					missingText = append(missingText, m.Formatted)
				}
			}
			return ModelReply{
				ReplyText: fmt.Sprintf(
					"Nếu giữ nguyên lượng hiện có thì chưa đủ để nấu %d phần %s theo công thức gốc: còn thiếu %s. Bạn có thể giảm số phần hoặc bổ sung phần thiếu.",
					calc.Servings, input.FocusedRecipe.Title, strings.Join(missingText, "; "),
				),
				ReferencedRecipeIDs: ids,
			}, nil
		}
	}

	// General recommendation-based chat without focused recipe
	if len(input.CandidateMatches) > 0 {
		limit := min(3, len(input.CandidateMatches))
		lines := make([]string, 0, limit)
		ids := make([]string, 0, limit)
		for _, m := range input.CandidateMatches[:limit] {
			lines = append(lines, fmt.Sprintf("- %s: %s", m.Recipe.Title, m.Reason))
			ids = append(ids, m.Recipe.ID)
		}
		return ModelReply{
			ReplyText:           "Dựa trên nguyên liệu và khẩu vị hiện tại, bạn có thể tham khảo:\n" + strings.Join(lines, "\n"),
			ReferencedRecipeIDs: ids,
		}, nil
	}

	return ModelReply{
		ReplyText: "Hiện chưa tìm thấy món phù hợp với bộ lọc và nguyên liệu muốn tránh. Bạn thử nới thời gian nấu hoặc thêm nguyên liệu vào tủ lạnh nhé.",
	}, nil
}

func containsAny(haystack string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}
