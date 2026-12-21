package nutrition

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/units"
)

// SupportedBundleSchemaVersion is the exact sidecar bundle schema supported by this loader.
const SupportedBundleSchemaVersion = "macro-mvp-bundle/v2"

// UnverifiedCandidateLabel is the mandatory UI label for internal candidate estimates.
const UnverifiedCandidateLabel = "Ước tính – chưa xác minh"

// Input-totals display labels and mandatory disclaimer for macro-run014.
const (
	InputTotalsLabelComplete = "Ước tính từ nguyên liệu trước khi nấu"
	InputTotalsLabelPartial  = "Tổng các nguyên liệu đã tính"
	InputTotalsLabelNoData   = "Chưa đủ dữ liệu nguyên liệu"
	InputTotalsDisclaimer    = "Các giá trị chỉ là ước tính từ nguyên liệu trước khi nấu. Dinh dưỡng thực tế của món ăn có thể khác do cách chế biến và lượng nguyên liệu sử dụng."
)

// MVPFlags controls the nutrition MVP rollout. Enabled defaults to false in production.
type MVPFlags struct {
	Enabled         bool
	AllowCandidates bool
}

// BundleProfile represents a single provenance-tracked nutrient profile from macro-run014.
type BundleProfile struct {
	AppID               string   `json:"appId"`
	IngredientID        string   `json:"ingredientId"`
	NameVI              string   `json:"nameVi"`
	Batch               string   `json:"batch"`
	InferredState       string   `json:"inferredState"`
	FoodState           string   `json:"foodState"`
	SourceCode          string   `json:"sourceCode"`
	SourceName          string   `json:"sourceName"`
	SourceVersion       string   `json:"sourceVersion"`
	Basis               string   `json:"basis"`
	EdiblePortionFactor *float64 `json:"ediblePortionFactor"`
	KcalPer100g         *float64 `json:"kcalPer100g"`
	ProteinGPer100g     *float64 `json:"proteinGPer100g"`
	CarbsGPer100g       *float64 `json:"carbsGPer100g"`
	FatGPer100g         *float64 `json:"fatGPer100g"`
	VerificationStatus  string   `json:"verificationStatus"`
	ReviewRequired      bool     `json:"reviewRequired"`
	IsBlocked           bool     `json:"isBlocked"`
	Risks               []string `json:"risks"`
}

// BundleConversion represents an ingredient- and state-specific unit-to-gram conversion.
type BundleConversion struct {
	AppID                string   `json:"appId"`
	IngredientKey        string   `json:"ingredientKey"`
	Unit                 string   `json:"unit"`
	InferredState        string   `json:"inferredState"`
	FoodState            string   `json:"foodState"`
	GramsPerUnit         float64  `json:"gramsPerUnit"`
	Source               string   `json:"source"`
	SourceName           string   `json:"sourceName"`
	SourceVersion        string   `json:"sourceVersion"`
	SourceCode           string   `json:"sourceCode"`
	WeightBasis          string   `json:"weightBasis"`
	Batch                string   `json:"batch"`
	VerificationStatus   string   `json:"verificationStatus"`
	IsBlocked            bool     `json:"isBlocked"`
	BlockReason          string   `json:"blockReason"`
	ReconciliationStatus string   `json:"reconciliationStatus"`
	Risks                []string `json:"risks"`
}

// LineStateEntry holds a verified per-line inferred_state record from C500/lines.jsonl.
type LineStateEntry struct {
	RecipeID      string   `json:"r"`
	LineOrder     int      `json:"o"`
	AppID         string   `json:"a"`
	Quantity      *float64 `json:"q,omitempty"`
	Unit          string   `json:"u"`
	Role          string   `json:"rl"`
	InferredState string   `json:"s"`
	ContentHash   string   `json:"h"`
}

// LineException marks a specific recipe ingredient line with an unresolved risk or exclusion.
type LineException struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
}

// RecipeRisk marks a recipe whose nutrition must stay hidden pending human review.
type RecipeRisk struct {
	Conclusion    string   `json:"conclusion"`
	RiskFlags     []string `json:"riskFlags"`
	Reason        string   `json:"reason"`
	ShortEvidence string   `json:"shortEvidence,omitempty"`
	ReviewOrigin  string   `json:"reviewOrigin,omitempty"`
	RecipeHash    string   `json:"recipeHash,omitempty"`
}

// StepReviewRecord captures hash-pinned cooking-step review evidence.
type StepReviewRecord struct {
	RecipeID           string   `json:"recipeId"`
	Title              string   `json:"title"`
	RecipeHash         string   `json:"recipeHash"`
	Decision           string   `json:"decision"`
	VerificationStatus string   `json:"verificationStatus"`
	RiskFlags          []string `json:"riskFlags"`
	ShortEvidence      string   `json:"shortEvidence"`
	Reason             string   `json:"reason"`
}

// BundleStats captures expected counts for integrity validation.
type BundleStats struct {
	ScopeAppIDs            int `json:"scopeAppIds"`
	TotalProfiles          int `json:"totalProfiles"`
	ReviewRequiredProfiles int `json:"reviewRequiredProfiles"`
	VerifiedProfiles       int `json:"verifiedProfiles"`
	TotalConversions       int `json:"totalConversions"`
	BlockedConversions     int `json:"blockedConversions"`
	PendingConversions     int `json:"pendingConversions"`
	VerifiedConversions    int `json:"verifiedConversions"`
	LineExceptions         int `json:"lineExceptions"`
	RecipeRisks            int `json:"recipeRisks"`
	StepReviewCandidates   int `json:"stepReviewCandidates"`
	TotalSeedLines         int `json:"totalSeedLines"`
	InScopeLineStates      int `json:"inScopeLineStates"`
	OutOfScopeLines        int `json:"outOfScopeLines"`
	C500Mismatches         int `json:"c500Mismatches"`
}

// BundleIntegrity captures schema and digest metadata for the sidecar file.
type BundleIntegrity struct {
	SchemaVersion string `json:"schemaVersion"`
	Algorithm     string `json:"algorithm"`
	PayloadSHA256 string `json:"payloadSha256"`
}

// MVPBundle holds read-only macro-run014 P0/P1 overlay data without altering recipes.
type MVPBundle struct {
	SchemaVersion      string                      `json:"schemaVersion"`
	Scope              string                      `json:"scope"`
	VerificationStatus string                      `json:"verificationStatus"`
	DisplayLabel       string                      `json:"displayLabel"`
	Stats              BundleStats                 `json:"stats"`
	Integrity          BundleIntegrity             `json:"integrity"`
	Profiles           []BundleProfile             `json:"profiles"`
	Conversions        []BundleConversion          `json:"conversions"`
	LineExceptions     map[string]LineException    `json:"lineExceptions"`
	LineStates         map[string]LineStateEntry   `json:"lineStates"`
	RecipeRisks        map[string]RecipeRisk       `json:"recipeRisks"`
	StepReviewRecords  map[string]StepReviewRecord `json:"stepReviewRecords"`

	profilesByIDState map[profileKey]BundleProfile
	convsByIDUnit     map[convKey]BundleConversion
}

type profileKey struct {
	appID string
	state string
}

type convKey struct {
	appID string
	unit  string
	state string
}

// LoadMVPBundle reads, validates version/integrity, and indexes a sidecar mvp_nutrition_bundle.json file.
func LoadMVPBundle(path string) (*MVPBundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read nutrition MVP bundle: %w", err)
	}
	var bundle MVPBundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		return nil, fmt.Errorf("parse nutrition MVP bundle: %w", err)
	}
	if err := bundle.Validate(); err != nil {
		return nil, err
	}
	bundle.BuildIndexes()
	return &bundle, nil
}

// Validate checks bundle schema version, integrity metadata, and count consistency.
func (b *MVPBundle) Validate() error {
	if b.SchemaVersion != SupportedBundleSchemaVersion {
		return fmt.Errorf("unsupported nutrition MVP bundle schemaVersion %q (expected %q)", b.SchemaVersion, SupportedBundleSchemaVersion)
	}
	if b.Integrity.SchemaVersion != SupportedBundleSchemaVersion {
		return fmt.Errorf("bundle integrity schemaVersion mismatch: %q", b.Integrity.SchemaVersion)
	}
	if b.Integrity.Algorithm != "sha256" || len(b.Integrity.PayloadSHA256) != 64 || !isLowerHex(b.Integrity.PayloadSHA256) {
		return fmt.Errorf("bundle integrity digest missing or invalid (alg=%q len=%d)", b.Integrity.Algorithm, len(b.Integrity.PayloadSHA256))
	}
	if b.Stats.TotalProfiles != len(b.Profiles) {
		return fmt.Errorf("bundle profile count mismatch: stats=%d actual=%d", b.Stats.TotalProfiles, len(b.Profiles))
	}
	if b.Stats.TotalConversions != len(b.Conversions) {
		return fmt.Errorf("bundle conversion count mismatch: stats=%d actual=%d", b.Stats.TotalConversions, len(b.Conversions))
	}
	if b.Stats.LineExceptions != len(b.LineExceptions) {
		return fmt.Errorf("bundle lineExceptions count mismatch: stats=%d actual=%d", b.Stats.LineExceptions, len(b.LineExceptions))
	}
	if b.Stats.InScopeLineStates != len(b.LineStates) {
		return fmt.Errorf("bundle lineStates count mismatch: stats=%d actual=%d", b.Stats.InScopeLineStates, len(b.LineStates))
	}
	if b.Stats.RecipeRisks != len(b.RecipeRisks) {
		return fmt.Errorf("bundle recipeRisks count mismatch: stats=%d actual=%d", b.Stats.RecipeRisks, len(b.RecipeRisks))
	}
	if b.Stats.C500Mismatches != 0 {
		return fmt.Errorf("bundle contains %d C500 mismatches", b.Stats.C500Mismatches)
	}
	if b.LineStates == nil || len(b.LineStates) == 0 {
		return fmt.Errorf("bundle missing lineStates sidecar")
	}
	return nil
}

// BuildIndexes builds strict exact-match lookup maps for eligible profiles and reconciled conversions.
func (b *MVPBundle) BuildIndexes() {
	b.profilesByIDState = make(map[profileKey]BundleProfile, len(b.Profiles)*2)
	for _, p := range b.Profiles {
		if !isProfileEligible(p) {
			continue
		}
		fs := normState(p.FoodState)
		if p.AppID != "" && fs != "" {
			b.profilesByIDState[profileKey{appID: p.AppID, state: fs}] = p
		}
		ins := normState(p.InferredState)
		if p.AppID != "" && ins != "" && ins != fs {
			if _, exists := b.profilesByIDState[profileKey{appID: p.AppID, state: ins}]; !exists {
				b.profilesByIDState[profileKey{appID: p.AppID, state: ins}] = p
			}
		}
	}

	b.convsByIDUnit = make(map[convKey]BundleConversion, len(b.Conversions)*2)
	for _, c := range b.Conversions {
		if !isConversionEligible(c) {
			continue
		}
		unit, ok := units.NormalizeUnit(c.Unit)
		if !ok {
			unit = strings.ToLower(strings.TrimSpace(c.Unit))
		}
		fs := normState(c.FoodState)
		ins := normState(c.InferredState)
		b.convsByIDUnit[convKey{appID: c.AppID, unit: unit, state: fs}] = c
		if ins != "" && ins != fs {
			if _, exists := b.convsByIDUnit[convKey{appID: c.AppID, unit: unit, state: ins}]; !exists {
				b.convsByIDUnit[convKey{appID: c.AppID, unit: unit, state: ins}] = c
			}
		}
	}
}

// CalculateWithFlags runs the macro-run014 pre-cook input-totals calculator reusing
// units.ToGrams while enforcing feature flags, per-line state/hash validation,
// strict provenance guards, and candidate labeling.
// It sums all listed ingredient lines (including seasonings and optional items with
// valid quantity and profile) at the moment they enter cooking, without using
// recipeRisks, stepReviewRecords, or post-cooking loss/retention heuristics.
func (b *MVPBundle) CalculateWithFlags(
	rec catalog.Recipe,
	ingMap map[string]catalog.Ingredient,
	servings int,
	flags MVPFlags,
) Estimate {
	if !flags.Enabled {
		return Calculate(rec, ingMap, servings)
	}

	baseServings := rec.DefaultServings
	if servings <= 0 && baseServings > 0 {
		servings = baseServings
	}
	validServings := baseServings > 0 && servings > 0
	scale := 1.0
	if validServings {
		scale = 1.0 / float64(baseServings)
	}

	if b == nil {
		return hiddenEstimate(servings, InputTotalsLabelNoData, nil, nil)
	}

	var (
		totalKcal        float64
		totalProtein     float64
		totalCarbs       float64
		totalFat         float64
		calcLines        int
		totalLines       int
		calcMainLines    int
		totalMainLines   int
		usedUnverified   bool
		uncalculated     []string
		includedOptional []string
		sourceSet        = make(map[string]SourceAttribution)
		assumptions      = []string{
			InputTotalsDisclaimer,
			"Tính từ lượng phần ăn được ghi trong công thức trước khi nấu; bao gồm gia vị và mục tùy chọn có đủ định lượng và hồ sơ.",
			"Không sử dụng ước lượng hao hụt sau nấu, lượng dầu hấp thụ hay dữ liệu từ bước nấu; chỉ sử dụng hồ sơ khớp mã, trạng thái dòng, nguồn và đơn vị đã đối chiếu.",
		}
	)

	// Iterate the original rec.Ingredients slice (including RoleOptional)
	// so derived line IDs match PostgreSQL (recipeID-ing-{index 1-based}).
	for idx, line := range rec.Ingredients {
		totalLines++
		if line.Role == catalog.RoleMain {
			totalMainLines++
		}

		lineOrder := idx + 1
		lineID := line.ID
		if lineID == "" {
			lineID = fmt.Sprintf("%s-ing-%d", rec.ID, lineOrder)
		}

		if exc, hasExc := b.LineExceptions[lineID]; hasExc {
			if remaining := filterPostCookExceptionReasons(exc.Reason); remaining != "" {
				uncalculated = append(uncalculated, fmt.Sprintf("%s (rủi ro dòng: %s)", line.DisplayName, remaining))
				continue
			}
		}

		if line.Quantity == nil || math.IsNaN(*line.Quantity) || math.IsInf(*line.Quantity, 0) || *line.Quantity <= 0 || strings.TrimSpace(line.Unit) == "" {
			label := line.DisplayName
			if line.Note != "" {
				label = fmt.Sprintf("%s (%s)", line.DisplayName, line.Note)
			}
			uncalculated = append(uncalculated, fmt.Sprintf("%s (thiếu định lượng hoặc đơn vị)", label))
			continue
		}

		// Determine per-line state strictly from LineStates sidecar when present.
		state := ""
		if ls, hasLS := b.LineStates[lineID]; hasLS {
			if !validateLineStateEntry(ls, rec.ID, lineID, lineOrder, line) {
				uncalculated = append(uncalculated, fmt.Sprintf("%s (dữ liệu dòng không khớp sidecar)", line.DisplayName))
				continue
			}
			state = normState(ls.InferredState)
		} else if ing, hasIng := ingMap[line.IngredientID]; hasIng {
			// Outside C500 sidecar scope: never default to "raw"; accept only explicit non-unknown state.
			st := normState(ing.State)
			if st != "" && st != "unknown" {
				state = st
			}
		}

		if state == "" || state == "unknown" {
			uncalculated = append(uncalculated, fmt.Sprintf("%s (trạng thái chưa xác định)", line.DisplayName))
			continue
		}

		prof, ok := b.lookupProfile(line.IngredientID, state)
		if !ok {
			uncalculated = append(uncalculated, fmt.Sprintf("%s (thiếu hồ sơ khớp trạng thái %s)", line.DisplayName, state))
			continue
		}
		if prof.VerificationStatus != "verified" {
			if !flags.AllowCandidates {
				uncalculated = append(uncalculated, fmt.Sprintf("%s (hồ sơ chưa xác minh)", line.DisplayName))
				continue
			}
			usedUnverified = true
		}

		scaledQty := *line.Quantity * scale
		grams, ok := b.convertToGrams(scaledQty, line.Unit, line.IngredientID, state, prof, flags.AllowCandidates, &usedUnverified)
		if !ok {
			uncalculated = append(uncalculated, fmt.Sprintf("%s (chưa có quy đổi hợp lệ cho %s)", line.DisplayName, units.DisplayLabel(line.Unit)))
			continue
		}

		edibleFactor := 1.0
		if prof.EdiblePortionFactor != nil {
			if math.IsNaN(*prof.EdiblePortionFactor) || math.IsInf(*prof.EdiblePortionFactor, 0) || *prof.EdiblePortionFactor <= 0 || *prof.EdiblePortionFactor > 1.0 {
				uncalculated = append(uncalculated, fmt.Sprintf("%s (hệ số phần ăn được không hợp lệ)", line.DisplayName))
				continue
			}
			edibleFactor = *prof.EdiblePortionFactor
		}
		factor := (grams * edibleFactor) / 100.0

		totalKcal += factor * *prof.KcalPer100g
		totalProtein += factor * *prof.ProteinGPer100g
		totalCarbs += factor * *prof.CarbsGPer100g
		totalFat += factor * *prof.FatGPer100g
		calcLines++
		if line.Role == catalog.RoleMain {
			calcMainLines++
		}
		if line.Role == catalog.RoleOptional {
			includedOptional = append(includedOptional, line.DisplayName)
		}

		srcKey := prof.SourceCode + "|" + prof.SourceVersion
		sourceSet[srcKey] = SourceAttribution{
			Code:    prof.SourceCode,
			Name:    prof.SourceName,
			Version: prof.SourceVersion,
		}
	}

	sources := make([]SourceAttribution, 0, len(sourceSet))
	for _, s := range sourceSet {
		sources = append(sources, s)
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].Code < sources[j].Code })

	missingMain := totalMainLines - calcMainLines
	if missingMain < 0 {
		missingMain = 0
	}

	if calcLines == 0 {
		est := Estimate{
			Status:              StatusInsufficientData,
			Servings:            servings,
			UncalculatedItems:   uncalculated,
			Assumptions:         []string{InputTotalsDisclaimer},
			Sources:             sources,
			Message:             InputTotalsLabelNoData,
			ScopeLabel:          InputTotalsLabelNoData,
			CalculatedLineCount: 0,
			TotalLineCount:      totalLines,
			CalculatedMainCount: 0,
			TotalMainCount:      totalMainLines,
			MissingMainCount:    missingMain,
		}
		return est
	}

	// Match the offline API by scaling the unrounded per-serving basis.
	multiplier := 1.0
	var basis, perServing *MacroMetrics
	if validServings {
		multiplier = float64(servings)
		basis = &MacroMetrics{Kcal: totalKcal, ProteinG: totalProtein, CarbsG: totalCarbs, FatG: totalFat}
		perServing = &MacroMetrics{Kcal: round1(totalKcal), ProteinG: round1(totalProtein), CarbsG: round1(totalCarbs), FatG: round1(totalFat)}
	}
	total := &MacroMetrics{
		Kcal:     round1(totalKcal * multiplier),
		ProteinG: round1(totalProtein * multiplier),
		CarbsG:   round1(totalCarbs * multiplier),
		FatG:     round1(totalFat * multiplier),
	}

	seasoningOrOptionalOnly := calcMainLines == 0
	status := StatusComplete
	scopeLabel := InputTotalsLabelComplete
	msg := InputTotalsDisclaimer
	if len(uncalculated) > 0 {
		status = StatusPartial
		if missingMain > 0 {
			scopeLabel = InputTotalsLabelPartial
			msg = fmt.Sprintf("Tạm tính %d/%d nguyên liệu · thiếu %d/%d nguyên liệu chính.", calcLines, totalLines, missingMain, totalMainLines)
		} else {
			scopeLabel = fmt.Sprintf("Tạm tính %d/%d nguyên liệu", calcLines, totalLines)
			msg = fmt.Sprintf("Tạm tính %d/%d nguyên liệu.", calcLines, totalLines)
		}
	}

	if len(includedOptional) > 0 {
		assumptions = append(assumptions, fmt.Sprintf("Đã tính mục tùy chọn: %s.", strings.Join(includedOptional, ", ")))
	}

	est := Estimate{
		PerServingBasis:         basis,
		Status:                  status,
		Servings:                servings,
		PerServing:              perServing,
		Total:                   total,
		UncalculatedItems:       uncalculated,
		Assumptions:             assumptions,
		Sources:                 sources,
		Message:                 msg,
		VerificationStatus:      "verified",
		CalculatedLineCount:     calcLines,
		TotalLineCount:          totalLines,
		CalculatedMainCount:     calcMainLines,
		TotalMainCount:          totalMainLines,
		MissingMainCount:        missingMain,
		IncludedOptionalItems:   includedOptional,
		SeasoningOrOptionalOnly: seasoningOrOptionalOnly,
		ScopeLabel:              scopeLabel,
	}
	if usedUnverified {
		est.VerificationStatus = "unverified"
		est.IsUnverifiedCandidate = true
		est.DisplayLabel = UnverifiedCandidateLabel
		est.Assumptions = append(est.Assumptions, UnverifiedCandidateLabel+" (chế độ thử nghiệm nội bộ).")
	}
	return est
}

// filterPostCookExceptionReasons removes only post-cooking loss/retention tokens
// (such as FRYING_OIL_RETENTION_UNKNOWN or discard_water_step) from a single or
// compound line-exception reason string. Any independent data-integrity reason
// is preserved so post-cooking reasons never mask real data errors.
func filterPostCookExceptionReasons(reason string) string {
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return ""
	}
	rawParts := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == ';' || r == '|'
	})
	var kept []string
	for _, part := range rawParts {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if isPostCookRetentionReason(p) {
			continue
		}
		kept = append(kept, p)
	}
	return strings.Join(kept, "; ")
}

func isPostCookRetentionReason(token string) bool {
	upper := strings.ToUpper(token)
	if strings.Contains(upper, "FRYING_OIL_RETENTION_UNKNOWN") {
		return true
	}
	if strings.Contains(upper, "DISCARD_WATER_STEP") {
		return true
	}
	return false
}

func (b *MVPBundle) lookupProfile(appID, state string) (BundleProfile, bool) {
	if b.profilesByIDState == nil {
		b.BuildIndexes()
	}
	p, ok := b.profilesByIDState[profileKey{appID: appID, state: state}]
	return p, ok
}

func (b *MVPBundle) convertToGrams(
	qty float64,
	rawUnit string,
	appID string,
	lineState string,
	prof BundleProfile,
	allowCandidates bool,
	usedUnverified *bool,
) (float64, bool) {
	code, ok := units.NormalizeUnit(rawUnit)
	if !ok {
		return 0, false
	}
	// Direct mass units (g, kg) are always exact.
	if grams, ok := units.ToGrams(qty, code, nil); ok {
		return grams, true
	}

	if b.convsByIDUnit == nil {
		b.BuildIndexes()
	}

	// Strictly match exact appID + unit + state + source provenance (NO name fallback).
	statesToTry := []string{normState(prof.FoodState)}
	if normState(lineState) != normState(prof.FoodState) {
		statesToTry = append(statesToTry, normState(lineState))
	}

	for _, st := range statesToTry {
		c, exists := b.convsByIDUnit[convKey{appID: appID, unit: code, state: st}]
		if !exists {
			continue
		}
		if c.SourceCode != prof.SourceCode || c.SourceName != prof.SourceName || c.SourceVersion != prof.SourceVersion {
			continue
		}
		if c.VerificationStatus != "verified" && !allowCandidates {
			return 0, false
		}
		if c.VerificationStatus != "verified" {
			*usedUnverified = true
		}
		return units.ToGrams(qty, code, map[string]float64{code: c.GramsPerUnit})
	}
	return 0, false
}

func isProfileEligible(p BundleProfile) bool {
	if p.IsBlocked || p.ReviewRequired || p.AppID == "" {
		return false
	}
	if !isAllowedSource(p.SourceName) || strings.TrimSpace(p.SourceCode) == "" || strings.TrimSpace(p.SourceVersion) == "" {
		return false
	}
	if strings.TrimSpace(p.Basis) != "per_100g_edible" {
		return false
	}
	if p.EdiblePortionFactor != nil {
		if math.IsNaN(*p.EdiblePortionFactor) || math.IsInf(*p.EdiblePortionFactor, 0) || *p.EdiblePortionFactor <= 0 || *p.EdiblePortionFactor > 1.0 {
			return false
		}
	}
	return isValidMacroPtr(p.KcalPer100g) &&
		isValidMacroPtr(p.ProteinGPer100g) &&
		isValidMacroPtr(p.CarbsGPer100g) &&
		isValidMacroPtr(p.FatGPer100g)
}

func isConversionEligible(c BundleConversion) bool {
	if c.IsBlocked || c.AppID == "" {
		return false
	}
	if c.GramsPerUnit <= 0 || math.IsNaN(c.GramsPerUnit) || math.IsInf(c.GramsPerUnit, 0) {
		return false
	}
	if !isAllowedSource(c.SourceName) || strings.TrimSpace(c.SourceCode) == "" || strings.TrimSpace(c.SourceVersion) == "" {
		return false
	}
	if strings.ToLower(strings.TrimSpace(c.WeightBasis)) != "edible" {
		return false
	}
	recon := strings.ToLower(strings.TrimSpace(c.ReconciliationStatus))
	return recon == "compatible" || recon == "reconciled_same_source"
}

func isAllowedSource(sourceName string) bool {
	switch strings.TrimSpace(sourceName) {
	case "USDA_FDC_SR_LEGACY", "USDA_FDC_FOUNDATION":
		return true
	default:
		return false
	}
}

func isValidMacroPtr(v *float64) bool {
	if v == nil {
		return false
	}
	return !math.IsNaN(*v) && !math.IsInf(*v, 0) && *v >= 0
}

func validateLineStateEntry(ls LineStateEntry, recipeID, lineID string, lineOrder int, line catalog.RecipeIngredient) bool {
	if ls.RecipeID != recipeID || ls.LineOrder != lineOrder || ls.AppID != line.IngredientID {
		return false
	}
	if ls.Role != string(line.Role) || ls.Unit != line.Unit {
		return false
	}
	if (ls.Quantity == nil) != (line.Quantity == nil) {
		return false
	}
	if ls.Quantity != nil && math.Abs(*ls.Quantity-*line.Quantity) > 1e-6 {
		return false
	}
	expectedHash := computeLineContentHash(recipeID, lineID, lineOrder, line.IngredientID, line.Quantity, line.Unit, string(line.Role))
	return ls.ContentHash != "" && ls.ContentHash == expectedHash
}

func computeLineContentHash(recipeID, lineID string, lineOrder int, appID string, quantity *float64, unit, role string) string {
	payload := strings.Join([]string{
		strings.TrimSpace(recipeID),
		strings.TrimSpace(lineID),
		strconv.Itoa(lineOrder),
		strings.TrimSpace(appID),
		formatQtyCanonical(quantity),
		strings.TrimSpace(unit),
		strings.TrimSpace(role),
	}, "|")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func formatQtyCanonical(qty *float64) string {
	if qty == nil {
		return ""
	}
	val := *qty
	if val == 0 {
		return "0"
	}
	s := strconv.FormatFloat(val, 'f', 6, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "-0" {
		return "0"
	}
	return s
}

func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func hiddenEstimate(servings int, msg string, uncalculated []string, sources []SourceAttribution) Estimate {
	return Estimate{
		Status:            StatusInsufficientData,
		Servings:          servings,
		UncalculatedItems: uncalculated,
		Assumptions: []string{
			"Thông tin dinh dưỡng bị ẩn khi thiếu dữ liệu quan trọng hoặc có rủi ro chưa xử lý.",
		},
		Sources: sources,
		Message: msg,
	}
}

func normState(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
