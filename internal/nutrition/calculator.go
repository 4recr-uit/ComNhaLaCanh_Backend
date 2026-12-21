package nutrition

import (
	"fmt"
	"math"
	"sort"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/units"
)

// Status constants for nutrition calculation completeness.
const (
	StatusComplete         = "complete"
	StatusPartial          = "partial"
	StatusInsufficientData = "insufficient_data"
)

// MacroMetrics holds rounded kcal and macronutrients.
type MacroMetrics struct {
	Kcal     float64 `json:"kcal"`
	ProteinG float64 `json:"proteinG"`
	CarbsG   float64 `json:"carbsG"`
	FatG     float64 `json:"fatG"`
}

// SourceAttribution identifies a food composition reference used in the calculation.
type SourceAttribution struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Estimate represents the calculated nutrition for a recipe at a chosen serving count.
type Estimate struct {
	// Internal unrounded basis for recipe downloads; not part of chat/recommendation JSON.
	PerServingBasis         *MacroMetrics       `json:"-"`
	Status                  string              `json:"status"`
	Servings                int                 `json:"servings"`
	PerServing              *MacroMetrics       `json:"perServing,omitempty"`
	Total                   *MacroMetrics       `json:"total,omitempty"`
	UncalculatedItems       []string            `json:"uncalculatedItems,omitempty"`
	Assumptions             []string            `json:"assumptions"`
	Sources                 []SourceAttribution `json:"sources,omitempty"`
	Message                 string              `json:"message,omitempty"`
	VerificationStatus      string              `json:"verificationStatus,omitempty"`
	IsUnverifiedCandidate   bool                `json:"isUnverifiedCandidate,omitempty"`
	DisplayLabel            string              `json:"displayLabel,omitempty"`
	CalculatedLineCount     int                 `json:"calculatedLineCount,omitempty"`
	TotalLineCount          int                 `json:"totalLineCount,omitempty"`
	CalculatedMainCount     int                 `json:"calculatedMainCount,omitempty"`
	TotalMainCount          int                 `json:"totalMainCount,omitempty"`
	MissingMainCount        int                 `json:"missingMainCount,omitempty"`
	IncludedOptionalItems   []string            `json:"includedOptionalItems,omitempty"`
	SeasoningOrOptionalOnly bool                `json:"seasoningOrOptionalOnly,omitempty"`
	ScopeLabel              string              `json:"scopeLabel,omitempty"`
}

// Calculate computes estimated kcal and macros for rec scaled to servings.
// It uses recipe required quantities (including ingredients the user still needs to buy),
// accumulates an unrounded per-serving basis across convertible edible grams, and rounds only on output.
func Calculate(rec catalog.Recipe, ingMap map[string]catalog.Ingredient, servings int) Estimate {
	if servings <= 0 {
		servings = rec.DefaultServings
	}
	// Accumulate a single, serving-independent basis. Multiplying after summing
	// keeps online results identical to offline scaling, even at rounding edges.
	scale := 1.0 / float64(rec.DefaultServings)

	var (
		totalKcal    float64
		totalProtein float64
		totalCarbs   float64
		totalFat     float64
		uncalculated []string
		missingMain  bool
		sourceSet    = make(map[string]SourceAttribution)
		assumptions  = defaultAssumptions()
	)

	for _, line := range rec.Ingredients {
		if line.Role == catalog.RoleOptional {
			continue
		}

		ing, hasIng := ingMap[line.IngredientID]
		if line.Quantity == nil || line.Unit == "" {
			if line.Role == catalog.RoleMain {
				missingMain = true
			}
			label := line.DisplayName
			if line.Note != "" {
				label = fmt.Sprintf("%s (%s)", line.DisplayName, line.Note)
			}
			uncalculated = append(uncalculated, label)
			continue
		}

		if !hasIng || ing.NutritionProfile == nil {
			if line.Role == catalog.RoleMain {
				missingMain = true
			}
			uncalculated = append(uncalculated, fmt.Sprintf("%s (thiếu dữ liệu dinh dưỡng)", line.DisplayName))
			continue
		}

		scaledQty := *line.Quantity * scale
		grams, ok := units.ToGrams(scaledQty, line.Unit, ing.ConversionMap())
		if !ok {
			if line.Role == catalog.RoleMain {
				missingMain = true
			}
			uncalculated = append(uncalculated, fmt.Sprintf("%s (chưa có quy đổi gram cho %s)", line.DisplayName, units.DisplayLabel(line.Unit)))
			continue
		}

		np := ing.NutritionProfile
		edibleGrams := grams * np.EdiblePortionFactor
		factor := edibleGrams / 100.0

		totalKcal += factor * np.KcalPer100g
		totalProtein += factor * np.ProteinGPer100g
		totalCarbs += factor * np.CarbsGPer100g
		totalFat += factor * np.FatGPer100g

		srcKey := np.SourceCode + "|" + np.SourceVersion
		sourceSet[srcKey] = SourceAttribution{
			Code:    np.SourceCode,
			Name:    np.SourceName,
			Version: np.SourceVersion,
		}
	}

	sources := make([]SourceAttribution, 0, len(sourceSet))
	for _, s := range sourceSet {
		sources = append(sources, s)
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].Code < sources[j].Code })

	if missingMain {
		return Estimate{
			Status:            StatusInsufficientData,
			Servings:          servings,
			UncalculatedItems: uncalculated,
			Assumptions:       assumptions,
			Sources:           sources,
			Message:           "Chưa đủ dữ liệu",
		}
	}

	total := &MacroMetrics{
		Kcal:     round1(totalKcal * float64(servings)),
		ProteinG: round1(totalProtein * float64(servings)),
		CarbsG:   round1(totalCarbs * float64(servings)),
		FatG:     round1(totalFat * float64(servings)),
	}
	perServing := &MacroMetrics{
		Kcal:     round1(totalKcal),
		ProteinG: round1(totalProtein),
		CarbsG:   round1(totalCarbs),
		FatG:     round1(totalFat),
	}

	status := StatusComplete
	msg := ""
	if len(uncalculated) > 0 {
		status = StatusPartial
		msg = "Kết quả ước tính chưa bao gồm các gia vị nêm tùy khẩu vị hoặc mục chưa rõ định lượng."
	}

	return Estimate{
		PerServingBasis:   &MacroMetrics{Kcal: totalKcal, ProteinG: totalProtein, CarbsG: totalCarbs, FatG: totalFat},
		Status:            status,
		Servings:          servings,
		PerServing:        perServing,
		Total:             total,
		UncalculatedItems: uncalculated,
		Assumptions:       assumptions,
		Sources:           sources,
		Message:           msg,
	}
}

func defaultAssumptions() []string {
	return []string{
		"Tính theo định lượng phần ăn được ghi trong công thức (bao gồm phần nguyên liệu cần mua thêm).",
		"Dầu ăn và gia vị có định lượng được tính toàn bộ theo công thức; gia vị ghi 'Vừa đủ' không quy đổi ra số 0.",
		"Giá trị dinh dưỡng là ước tính tham khảo theo Bảng thành phần thực phẩm Việt Nam (VDD) và USDA FoodData Central.",
	}
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
