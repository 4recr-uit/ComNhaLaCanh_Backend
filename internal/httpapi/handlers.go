package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/chat"
	"comnhalacanh-backend/internal/nutrition"
	"comnhalacanh-backend/internal/recommendation"
	"comnhalacanh-backend/internal/units"
)

const maxBodyBytes = 1 << 20 // 1 MiB

type Handlers struct {
	nutritionBundle *nutrition.MVPBundle
	nutritionFlags  nutrition.MVPFlags
	logger          *slog.Logger
	store           catalog.Store
	engine          *recommendation.Engine
	chat            *chat.Service
	readyCheck      func(ctx context.Context) error
}

func NewHandlers(store catalog.Store, engine *recommendation.Engine, chatSvc *chat.Service) *Handlers {
	return &Handlers{
		logger: slog.Default(),
		store:  store,
		engine: engine,
		chat:   chatSvc,
	}
}

func (h *Handlers) Healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handlers) Readyz(w http.ResponseWriter, r *http.Request) {
	if h.readyCheck != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := h.readyCheck(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

type ingredientItemDTO struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	State          string   `json:"state"`
	StateLabel     string   `json:"stateLabel"`
	Category       string   `json:"category"`
	DefaultUnit    string   `json:"defaultUnit"`
	SupportedUnits []string `json:"supportedUnits"`
	AvoidTags      []string `json:"avoidTags,omitempty"`
}

func (h *Handlers) SearchIngredients(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 || v > 100 {
			writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Tham số limit phải từ 1 đến 100.", map[string]string{"limit": "Giá trị từ 1 đến 100"}, false)
			return
		}
		limit = v
	}

	ings, err := h.store.SearchIngredients(r.Context(), q, limit)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, CodeUnknown, "Không thể tải danh sách nguyên liệu.", nil, true)
		return
	}

	items := make([]ingredientItemDTO, 0, len(ings))
	for _, ing := range ings {
		items = append(items, ingredientItemDTO{
			ID:             ing.ID,
			Name:           ing.Name,
			State:          ing.State,
			StateLabel:     ing.StateLabel,
			Category:       ing.Category,
			DefaultUnit:    ing.DefaultUnit,
			SupportedUnits: ing.SupportedUnits,
			AvoidTags:      ing.AvoidTags,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handlers) ListRecipes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := catalog.RecipeFilter{
		Query:    q.Get("q"),
		Scope:    strings.TrimSpace(q.Get("scope")),
		Category: strings.TrimSpace(q.Get("category")),
		Sort:     strings.TrimSpace(q.Get("sort")),
		Cursor:   strings.TrimSpace(q.Get("cursor")),
	}

	fieldErrs := map[string]string{}
	if scope, ok := catalog.NormalizeSearchScope(filter.Scope); !ok {
		fieldErrs["scope"] = "scope chỉ hỗ trợ auto, title hoặc ingredient"
	} else {
		filter.Scope = scope
	}
	if rawMax := strings.TrimSpace(q.Get("maxMinutes")); rawMax != "" {
		v, err := strconv.Atoi(rawMax)
		if err != nil || v < 0 {
			fieldErrs["maxMinutes"] = "Thời gian tối đa phải là số nguyên >= 0"
		} else {
			filter.MaxMinutes = v
		}
	}
	if rawPageSize := strings.TrimSpace(q.Get("pageSize")); rawPageSize != "" {
		v, err := strconv.Atoi(rawPageSize)
		if err != nil || v <= 0 || v > 50 {
			fieldErrs["pageSize"] = "pageSize phải từ 1 đến 50"
		} else {
			filter.PageSize = v
		}
	}
	if filter.Sort != "" && filter.Sort != "editorial" && filter.Sort != "quickest" {
		fieldErrs["sort"] = "sort chỉ hỗ trợ editorial hoặc quickest"
	}
	if rawIDs := strings.TrimSpace(q.Get("ids")); rawIDs != "" {
		for _, id := range strings.Split(rawIDs, ",") {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				filter.IDs = append(filter.IDs, trimmed)
			}
		}
	}
	if len(fieldErrs) > 0 {
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Tham số tìm kiếm không hợp lệ.", fieldErrs, false)
		return
	}

	page, err := h.store.ListRecipes(r.Context(), filter)
	if err != nil {
		if errors.Is(err, catalog.ErrInvalidCursor) {
			writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Con trỏ phân trang không hợp lệ hoặc không khớp bộ lọc.", map[string]string{"cursor": "Cursor không hợp lệ"}, false)
			return
		}
		if errors.Is(err, catalog.ErrInvalidScope) {
			writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Phạm vi tìm kiếm không hợp lệ.", map[string]string{"scope": "scope chỉ hỗ trợ auto, title hoặc ingredient"}, false)
			return
		}
		writeError(w, r, http.StatusInternalServerError, CodeUnknown, "Không thể tải danh sách công thức.", nil, true)
		return
	}

	writeJSON(w, http.StatusOK, page)
}

type scaledIngredientDTO struct {
	ID           string                 `json:"id"`
	IngredientID string                 `json:"ingredientId"`
	DisplayName  string                 `json:"displayName"`
	Quantity     *float64               `json:"quantity,omitempty"`
	Unit         string                 `json:"unit,omitempty"`
	DisplayUnit  string                 `json:"displayUnit,omitempty"`
	Note         string                 `json:"note,omitempty"`
	Formatted    string                 `json:"formatted"`
	Role         catalog.IngredientRole `json:"role"`
}

type recipeDetailDTO struct {
	OfflineScaling   recipeOfflineScalingDTO `json:"offlineScaling"`
	ID               string                  `json:"id"`
	Title            string                  `json:"title"`
	Summary          string                  `json:"summary"`
	Category         string                  `json:"category"`
	SourceCategory   string                  `json:"sourceCategory,omitempty"`
	Difficulty       string                  `json:"difficulty"`
	SpiceLevel       string                  `json:"spiceLevel"`
	TotalMinutes     *int                    `json:"totalMinutes,omitempty"`
	DefaultServings  int                     `json:"defaultServings"`
	SelectedServings int                     `json:"selectedServings"`
	ImageURL         *string                 `json:"imageUrl,omitempty"`
	Source           string                  `json:"source"`
	Tags             []string                `json:"tags"`
	Ingredients      []scaledIngredientDTO   `json:"ingredients"`
	Steps            []catalog.CookingStep   `json:"steps"`
	Tips             []string                `json:"tips"`
	Nutrition        nutrition.Estimate      `json:"nutrition"`
}

// Additive metadata lets offline clients scale from original values, never from
// already rounded display quantities or nutrition at another serving count.
type recipeOfflineScalingDTO struct {
	Version              int                     `json:"version"`
	BaseServings         int                     `json:"baseServings"`
	IngredientQuantities map[string]float64      `json:"ingredientQuantities"`
	NutritionPerServing  *nutrition.MacroMetrics `json:"nutritionPerServing,omitempty"`
}

func (h *Handlers) GetRecipe(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Thiếu mã công thức.", map[string]string{"id": "Bắt buộc"}, false)
		return
	}

	rec, err := h.store.GetRecipe(r.Context(), id)
	if err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, r, http.StatusNotFound, CodeNotFound, "Món ăn không còn khả dụng.", nil, false)
			return
		}
		writeError(w, r, http.StatusInternalServerError, CodeUnknown, "Không thể tải công thức.", nil, true)
		return
	}

	servings := rec.DefaultServings
	if raw := strings.TrimSpace(r.URL.Query().Get("servings")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 50 {
			writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Số phần phải từ 1 đến 50.", map[string]string{"servings": "Số phần phải từ 1 đến 50"}, false)
			return
		}
		servings = v
	}

	ingIDs := make([]string, 0, len(rec.Ingredients))
	for _, line := range rec.Ingredients {
		ingIDs = append(ingIDs, line.IngredientID)
	}
	ingMap, err := h.store.GetIngredientsByIDs(r.Context(), ingIDs)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, CodeUnknown, "Không thể tải thông tin nguyên liệu.", nil, true)
		return
	}

	scale := float64(servings) / float64(rec.DefaultServings)
	scaledIngs := make([]scaledIngredientDTO, 0, len(rec.Ingredients))
	for _, line := range rec.Ingredients {
		dto := scaledIngredientDTO{
			ID:           line.ID,
			IngredientID: line.IngredientID,
			DisplayName:  line.DisplayName,
			Unit:         line.Unit,
			DisplayUnit:  units.DisplayLabel(line.Unit),
			Note:         line.Note,
			Role:         line.Role,
		}
		if line.Quantity != nil {
			q := math.Round((*line.Quantity*scale)*100) / 100
			dto.Quantity = &q
			dto.Formatted = units.FormatQty(q, line.Unit)
		} else if line.Note != "" {
			dto.Formatted = line.Note
		}
		scaledIngs = append(scaledIngs, dto)
	}

	var est nutrition.Estimate
	if h.nutritionFlags.Enabled {
		est = h.nutritionBundle.CalculateWithFlags(rec, ingMap, servings, h.nutritionFlags)
	} else {
		est = nutrition.Calculate(rec, ingMap, servings)
	}
	baseNutrition := est
	quantities := make(map[string]float64)
	for _, line := range rec.Ingredients {
		if line.Quantity != nil {
			quantities[line.ID] = *line.Quantity
		}
	}

	writeJSON(w, http.StatusOK, recipeDetailDTO{
		OfflineScaling:   recipeOfflineScalingDTO{Version: 1, BaseServings: rec.DefaultServings, IngredientQuantities: quantities, NutritionPerServing: baseNutrition.PerServingBasis},
		ID:               rec.ID,
		Title:            rec.Title,
		Summary:          rec.Summary,
		Category:         rec.Category,
		SourceCategory:   rec.SourceCategory,
		Difficulty:       rec.Difficulty,
		SpiceLevel:       rec.SpiceLevel,
		TotalMinutes:     rec.TotalMinutes,
		DefaultServings:  rec.DefaultServings,
		SelectedServings: servings,
		ImageURL:         rec.ImageURL,
		Source:           rec.Source,
		Tags:             rec.Tags,
		Ingredients:      scaledIngs,
		Steps:            rec.Steps,
		Tips:             rec.Tips,
		Nutrition:        est,
	})
}

func (h *Handlers) Recommend(w http.ResponseWriter, r *http.Request) {
	var req recommendation.Request
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Dữ liệu yêu cầu gợi ý không hợp lệ.", nil, false)
		return
	}

	fieldErrs := map[string]string{}
	if req.Servings == 0 {
		req.Servings = 2
	} else if req.Servings < 1 || req.Servings > 50 {
		fieldErrs["servings"] = "Số phần phải từ 1 đến 50"
	}
	if req.MaxMinutes != nil && *req.MaxMinutes < 0 {
		fieldErrs["maxMinutes"] = "Thời gian tối đa phải >= 0"
	}
	for i, p := range req.Pantry {
		if strings.TrimSpace(p.IngredientID) == "" {
			fieldErrs["pantry"] = "Mỗi nguyên liệu cần có ingredientId"
			break
		}
		if p.Quantity != nil {
			if *p.Quantity <= 0 || math.IsNaN(*p.Quantity) || math.IsInf(*p.Quantity, 0) {
				fieldErrs["pantry."+strconv.Itoa(i)+".quantity"] = "Lượng nguyên liệu phải > 0"
			}
			if _, ok := units.NormalizeUnit(p.Unit); p.Unit != "" && !ok {
				fieldErrs["pantry."+strconv.Itoa(i)+".unit"] = "Đơn vị không được hỗ trợ"
			}
		}
	}
	if len(fieldErrs) > 0 {
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Thông tin tủ lạnh hoặc bộ lọc chưa hợp lệ.", fieldErrs, false)
		return
	}

	resp, err := h.engine.Recommend(r.Context(), req)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, CodeUnknown, "Không thể tính gợi ý món ăn.", nil, true)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *Handlers) Chat(w http.ResponseWriter, r *http.Request) {
	var req chat.Request
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Dữ liệu hội thoại không hợp lệ.", nil, false)
		return
	}

	ctx := chat.WithLogger(r.Context(), h.logger.With("requestId", RequestIDFromContext(r.Context())))
	resp, err := h.chat.Reply(ctx, req)
	if err != nil {
		switch {
		case errors.Is(err, chat.ErrInvalidChatInput):
			writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Nội dung câu hỏi hoặc tham số chưa hợp lệ (tối đa 500 ký tự, số phần từ 1 đến 50).", map[string]string{"message": "Kiểm tra lại nội dung và số phần"}, false)
		case errors.Is(err, chat.ErrRecipeNotFound):
			writeError(w, r, http.StatusNotFound, CodeNotFound, "Công thức đang hỏi không còn tồn tại.", nil, false)
		case errors.Is(err, chat.ErrRecipeAvoided):
			writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Công thức này chứa nguyên liệu bạn đã chọn tránh.", map[string]string{"recipeId": "Chứa nguyên liệu trong danh sách tránh"}, false)
		case errors.Is(err, chat.ErrInferenceTimeout):
			writeError(w, r, http.StatusGatewayTimeout, CodeTimeout, "Bếp AI đang phản hồi chậm. Bạn vẫn có thể xem gợi ý món và dinh dưỡng, hoặc thử gửi lại.", nil, true)
		case errors.Is(err, chat.ErrInferenceUnavailable):
			writeError(w, r, http.StatusServiceUnavailable, CodeServiceUnavailable, "Bếp AI tạm gián đoạn. Bạn vẫn có thể tìm món, xem cách nấu và macro bình thường.", nil, true)
		default:
			writeError(w, r, http.StatusInternalServerError, CodeUnknown, "Không thể xử lý câu hỏi lúc này.", nil, true)
		}
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}
