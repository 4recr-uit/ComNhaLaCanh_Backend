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
const SupportedBundleSchemaVersion = "macro-bundle/v3"

// UnverifiedCandidateLabel is the mandatory UI label for internal candidate estimates.
const UnverifiedCandidateLabel = "Ước tính – chưa xác minh"

// Input-totals display labels and mandatory disclaimer for macro-run014.
const (
	InputTotalsLabelComplete = "Ước tính từ nguyên liệu trước khi nấu"
	InputTotalsLabelPartial  = "Tổng các nguyên liệu đã tính"
	InputTotalsLabelNoData   = "Chưa đủ dữ liệu nguyên liệu"
	InputTotalsDisclaimer    = "Các giá trị chỉ là ước tính từ nguyên liệu trước khi nấu. Dinh dưỡng thực tế của món ăn có thể khác do cách chế biến và lượng nguyên liệu sử dụng."
	AvailableCarbAssumption  = "Một số nguyên liệu dùng carb không gồm chất xơ (available carbohydrate) nên tổng carb có thể thấp hơn."
)

// MVPFlags controls the nutrition MVP rollout. Enabled defaults to false in production.
type MVPFlags struct {
	Enabled         bool
	AllowCandidates bool
}

// BundleProfile represents a single default nutrient profile from FINAL (one per app_id).
type BundleProfile struct {
	AppID              string   `json:"appId"`
	NameVI             string   `json:"nameVi"`
	KcalPer100g        *float64 `json:"kcalPer100g"`
	ProteinGPer100g    *float64 `json:"proteinGPer100g"`
	CarbsGPer100g      *float64 `json:"carbsGPer100g"`
	FatGPer100g        *float64 `json:"fatGPer100g"`
	Source             string   `json:"source"`
	SourceVersion      string   `json:"sourceVersion"`
	FoodCode           string   `json:"foodCode"`
	MatchType          string   `json:"matchType"`
	LicenseScope       string   `json:"licenseScope"`
	CarbType           string   `json:"carbType"`
	Basis              string   `json:"basis"`
	VerificationStatus string   `json:"verificationStatus"`
}

// BundleConversion represents an ingredient-specific unit-to-gram conversion with its own source.
type BundleConversion struct {
	AppID                string  `json:"appId"`
	Unit                 string  `json:"unit"`
	GramsPerUnit         float64 `json:"gramsPerUnit"`
	Source               string  `json:"source"`
	SourceName           string  `json:"sourceName"`
	SourceVersion        string  `json:"sourceVersion"`
	SourceCode           string  `json:"sourceCode"`
	WeightBasis          string  `json:"weightBasis"`
	ReconciliationStatus string  `json:"reconciliationStatus"`
	VerificationStatus   string  `json:"verificationStatus"`
}

// LineException marks a specific recipe ingredient line excluded from calculation.
type LineException struct {
	Action      string `json:"action"`
	Reason      string `json:"reason"`
	ContentHash string `json:"contentHash"`
}

// BundleStats captures expected counts for integrity validation.
type BundleStats struct {
	TotalProfiles              int `json:"totalProfiles"`
	TotalConversions           int `json:"totalConversions"`
	LineExceptions             int `json:"lineExceptions"`
	V2LineExceptionsKept       int `json:"v2LineExceptionsKept"`
	CookedInputExceptionsAdded int `json:"cookedInputExceptionsAdded"`
	TotalSources               int `json:"totalSources"`
}

// BundleIntegrity captures schema and digest metadata for the sidecar file.
type BundleIntegrity struct {
	SchemaVersion string `json:"schemaVersion"`
	Algorithm     string `json:"algorithm"`
	PayloadSHA256 string `json:"payloadSha256"`
}

type bundleEnvelope struct {
	Integrity BundleIntegrity `json:"integrity"`
	Payload   json.RawMessage `json:"payload"`
}

// MVPBundle holds read-only macro-bundle/v3 overlay data without altering recipes.
type MVPBundle struct {
	SchemaVersion      string                   `json:"schemaVersion"`
	VerificationStatus string                   `json:"verificationStatus"`
	DisplayLabel       string                   `json:"displayLabel"`
	Stats              BundleStats              `json:"stats"`
	Integrity          BundleIntegrity          `json:"-"`
	SourceCredits      map[string]string        `json:"sourceCredits"`
	Profiles           []BundleProfile          `json:"profiles"`
	Conversions        []BundleConversion       `json:"conversions"`
	LineExceptions     map[string]LineException `json:"lineExceptions"`

	profilesByID  map[string]BundleProfile
	convsByIDUnit map[convKey]BundleConversion
}

type convKey struct {
	appID string
	unit  string
}

var volumeUnitPriority = []string{"ml", "thia-canh", "thia-ca-phe", "l"}

var volumeUnitToML = map[string]float64{
	"ml":          1.0,
	"thia-ca-phe": 5.0,
	"thia-canh":   15.0,
	"l":           1000.0,
}

// LoadMVPBundle reads, verifies the SHA-256 digest over the exact payload bytes,
// validates schema/counts/profiles/conversions, and indexes a macro-bundle/v3 file.
func LoadMVPBundle(path string) (*MVPBundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read nutrition MVP bundle: %w", err)
	}
	return ParseMVPBundle(data)
}

// ParseMVPBundle parses and validates raw macro-bundle/v3 JSON bytes.
func ParseMVPBundle(data []byte) (*MVPBundle, error) {
	var env bundleEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("parse nutrition MVP bundle envelope: %w", err)
	}
	if len(env.Payload) == 0 {
		return nil, fmt.Errorf("nutrition MVP bundle missing payload")
	}
	if env.Integrity.SchemaVersion != SupportedBundleSchemaVersion {
		return nil, fmt.Errorf("bundle integrity schemaVersion mismatch: %q (expected %q)", env.Integrity.SchemaVersion, SupportedBundleSchemaVersion)
	}
	if env.Integrity.Algorithm != "sha256" || len(env.Integrity.PayloadSHA256) != 64 || !isLowerHex(env.Integrity.PayloadSHA256) {
		return nil, fmt.Errorf("bundle integrity digest missing or invalid (alg=%q len=%d)", env.Integrity.Algorithm, len(env.Integrity.PayloadSHA256))
	}
	sum := sha256.Sum256(env.Payload)
	actualDigest := hex.EncodeToString(sum[:])
	if actualDigest != env.Integrity.PayloadSHA256 {
		return nil, fmt.Errorf("bundle payload sha256 mismatch: expected=%s actual=%s", env.Integrity.PayloadSHA256, actualDigest)
	}

	var bundle MVPBundle
	if err := json.Unmarshal(env.Payload, &bundle); err != nil {
		return nil, fmt.Errorf("parse nutrition MVP bundle payload: %w", err)
	}
	bundle.Integrity = env.Integrity
	if err := bundle.Validate(); err != nil {
		return nil, err
	}
	bundle.BuildIndexes()
	return &bundle, nil
}

// Validate checks bundle schema version, integrity metadata, count consistency,
// unique app_ids, basis, finite non-negative macros, allowed sources, and conversions.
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

	seenProfiles := make(map[string]struct{}, len(b.Profiles))
	for i, p := range b.Profiles {
		appID := strings.TrimSpace(p.AppID)
		if appID == "" {
			return fmt.Errorf("bundle profile[%d] missing appId", i)
		}
		if _, dup := seenProfiles[appID]; dup {
			return fmt.Errorf("bundle duplicate profile appId %q", appID)
		}
		seenProfiles[appID] = struct{}{}

		if !isAllowedSource(p.Source) {
			return fmt.Errorf("bundle profile %q has disallowed source %q", appID, p.Source)
		}
		if strings.TrimSpace(p.SourceVersion) == "" || strings.TrimSpace(p.FoodCode) == "" {
			return fmt.Errorf("bundle profile %q missing sourceVersion or foodCode", appID)
		}
		if strings.TrimSpace(p.Basis) != "per_100g_edible" {
			return fmt.Errorf("bundle profile %q has invalid basis %q (expected per_100g_edible)", appID, p.Basis)
		}
		if !isValidMacroPtr(p.KcalPer100g) ||
			!isValidMacroPtr(p.ProteinGPer100g) ||
			!isValidMacroPtr(p.CarbsGPer100g) ||
			!isValidMacroPtr(p.FatGPer100g) {
			return fmt.Errorf("bundle profile %q has invalid macro values", appID)
		}
	}

	seenConvs := make(map[convKey]struct{}, len(b.Conversions))
	for i, c := range b.Conversions {
		appID := strings.TrimSpace(c.AppID)
		if appID == "" {
			return fmt.Errorf("bundle conversion[%d] missing appId", i)
		}
		unit := normalizeConvUnit(c.Unit)
		if unit == "" {
			return fmt.Errorf("bundle conversion[%d] (%s) missing unit", i, appID)
		}
		key := convKey{appID: appID, unit: unit}
		if _, dup := seenConvs[key]; dup {
			return fmt.Errorf("bundle duplicate conversion (%s, %s)", appID, unit)
		}
		seenConvs[key] = struct{}{}

		if c.GramsPerUnit <= 0 || math.IsNaN(c.GramsPerUnit) || math.IsInf(c.GramsPerUnit, 0) {
			return fmt.Errorf("bundle conversion (%s, %s) invalid gramsPerUnit %v", appID, unit, c.GramsPerUnit)
		}
		if !isAllowedSource(c.SourceName) || strings.TrimSpace(c.SourceVersion) == "" || strings.TrimSpace(c.SourceCode) == "" {
			return fmt.Errorf("bundle conversion (%s, %s) invalid source metadata %q/%q/%q", appID, unit, c.SourceName, c.SourceCode, c.SourceVersion)
		}
		if strings.ToLower(strings.TrimSpace(c.WeightBasis)) != "edible" {
			return fmt.Errorf("bundle conversion (%s, %s) invalid weightBasis %q", appID, unit, c.WeightBasis)
		}
		recon := strings.ToLower(strings.TrimSpace(c.ReconciliationStatus))
		if recon != "compatible" && recon != "reconciled_same_source" {
			return fmt.Errorf("bundle conversion (%s, %s) invalid reconciliationStatus %q", appID, unit, c.ReconciliationStatus)
		}
	}

	return nil
}

// BuildIndexes builds O(1) lookup maps for profiles by appId and conversions by (appId, unit).
func (b *MVPBundle) BuildIndexes() {
	b.profilesByID = make(map[string]BundleProfile, len(b.Profiles))
	for _, p := range b.Profiles {
		if appID := strings.TrimSpace(p.AppID); appID != "" {
			b.profilesByID[appID] = p
		}
	}

	b.convsByIDUnit = make(map[convKey]BundleConversion, len(b.Conversions))
	for _, c := range b.Conversions {
		appID := strings.TrimSpace(c.AppID)
		unit := normalizeConvUnit(c.Unit)
		if appID != "" && unit != "" {
			b.convsByIDUnit[convKey{appID: appID, unit: unit}] = c
		}
	}
}

// CalculateWithFlags runs the macro-bundle/v3 pre-cook input-totals calculator
// using strict app_id lookup (no line state), line exception hash checks,
// exact and volume-derived gram conversions, and candidate labeling.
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
		totalKcal         float64
		totalProtein      float64
		totalCarbs        float64
		totalFat          float64
		calcLines         int
		totalLines        int
		calcMainLines     int
		totalMainLines    int
		usedUnverified    bool
		usedAvailableCarb bool
		uncalculated      []string
		includedOptional  []string
		sourceSet         = make(map[string]SourceAttribution)
		assumptions       = []string{
			InputTotalsDisclaimer,
			"Tính từ lượng phần ăn được ghi trong công thức trước khi nấu; bao gồm gia vị và mục tùy chọn có đủ định lượng và hồ sơ.",
		}
	)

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

		// 1. Line exception (check hash first; reject line either way).
		if exc, hasExc := b.LineExceptions[lineID]; hasExc {
			expectedHash := computeLineContentHash(rec.ID, lineID, lineOrder, line.IngredientID, line.Quantity, line.Unit, string(line.Role))
			if exc.ContentHash == "" || exc.ContentHash != expectedHash {
				uncalculated = append(uncalculated, fmt.Sprintf("%s (%s)", line.DisplayName, insufficientDataReasonLabel))
				continue
			}
			uncalculated = append(uncalculated, fmt.Sprintf("%s (%s)", line.DisplayName, exceptionReasonLabel(exc.Reason)))
			continue
		}

		// 2. Missing quantity or unit.
		if line.Quantity == nil || math.IsNaN(*line.Quantity) || math.IsInf(*line.Quantity, 0) || *line.Quantity <= 0 || strings.TrimSpace(line.Unit) == "" {
			label := line.DisplayName
			if line.Note != "" {
				label = fmt.Sprintf("%s (%s)", line.DisplayName, line.Note)
			}
			uncalculated = append(uncalculated, fmt.Sprintf("%s (thiếu định lượng hoặc đơn vị)", label))
			continue
		}

		// 3. Profile lookup by app_id (no line state).
		prof, ok := b.lookupProfile(line.IngredientID)
		if !ok {
			uncalculated = append(uncalculated, fmt.Sprintf("%s (thiếu hồ sơ dinh dưỡng)", line.DisplayName))
			continue
		}
		if prof.VerificationStatus != "verified" {
			if !flags.AllowCandidates {
				uncalculated = append(uncalculated, fmt.Sprintf("%s (hồ sơ chưa xác minh)", line.DisplayName))
				continue
			}
			usedUnverified = true
		}

		// 4. Convert to grams (g/kg direct, exact (app_id, unit), or volume-derived).
		scaledQty := *line.Quantity * scale
		grams, ok := b.convertToGrams(scaledQty, line.Unit, line.IngredientID, flags.AllowCandidates, &usedUnverified)
		if !ok {
			uncalculated = append(uncalculated, fmt.Sprintf("%s (chưa có quy đổi hợp lệ cho %s)", line.DisplayName, units.DisplayLabel(line.Unit)))
			continue
		}

		factor := grams / 100.0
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
		if strings.EqualFold(strings.TrimSpace(prof.CarbType), "available") {
			usedAvailableCarb = true
		}

		sourceSet[prof.Source] = SourceAttribution{
			Code:    prof.Source,
			Name:    b.sourceCredit(prof.Source),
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
		return Estimate{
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
	}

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

	if usedAvailableCarb {
		assumptions = append(assumptions, AvailableCarbAssumption)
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
		est.Assumptions = append(est.Assumptions, UnverifiedCandidateLabel+".")
	}
	return est
}

// insufficientDataReasonLabel is the user-facing reason for line exceptions without a specific category.
const insufficientDataReasonLabel = "chưa đủ dữ liệu để tính"

// exceptionReasonLabel maps a bundle line-exception reason to a short user-facing label.
// A reason may hold several parts joined by ';' or '|'; the first category in the order
// below that appears anywhere in the reason wins. The raw reason is never shown to users.
func exceptionReasonLabel(reason string) string {
	switch {
	case strings.Contains(reason, "shared_group"):
		return "lượng dùng chung cho nhiều nguyên liệu"
	case strings.Contains(reason, "alternative"):
		return "có nguyên liệu thay thế"
	case strings.Contains(reason, "whole_or_shell"), strings.Contains(reason, "edible_portion"):
		return "chưa rõ phần ăn được"
	case strings.Contains(reason, "range_embedded_mass"):
		return "lượng ghi theo khoảng"
	case strings.Contains(reason, "cooked_input"):
		return "nguyên liệu đã nấu chín"
	default:
		return insufficientDataReasonLabel
	}
}

func (b *MVPBundle) sourceCredit(source string) string {
	if b.SourceCredits != nil {
		if credit := strings.TrimSpace(b.SourceCredits[source]); credit != "" {
			return credit
		}
	}
	return source
}

func (b *MVPBundle) lookupProfile(appID string) (BundleProfile, bool) {
	if b.profilesByID == nil {
		b.BuildIndexes()
	}
	p, ok := b.profilesByID[strings.TrimSpace(appID)]
	return p, ok
}

func (b *MVPBundle) convertToGrams(
	qty float64,
	rawUnit string,
	appID string,
	allowCandidates bool,
	usedUnverified *bool,
) (float64, bool) {
	code := normalizeConvUnit(rawUnit)
	if code == "" {
		return 0, false
	}
	// Direct mass units (g, kg) are always exact.
	if grams, ok := units.ToGrams(qty, code, nil); ok {
		return grams, true
	}

	if b.convsByIDUnit == nil {
		b.BuildIndexes()
	}

	appID = strings.TrimSpace(appID)
	// Exact (app_id, unit) match.
	if c, exists := b.convsByIDUnit[convKey{appID: appID, unit: code}]; exists {
		if c.VerificationStatus != "verified" && !allowCandidates {
			return 0, false
		}
		if c.VerificationStatus != "verified" {
			*usedUnverified = true
		}
		return units.ToGrams(qty, code, map[string]float64{code: c.GramsPerUnit})
	}

	// Derive between volume units using priority order: ml, thia-canh, thia-ca-phe, l.
	targetML, isVol := volumeUnitToML[code]
	if !isVol {
		return 0, false
	}
	for _, baseUnit := range volumeUnitPriority {
		if baseUnit == code {
			continue
		}
		c, exists := b.convsByIDUnit[convKey{appID: appID, unit: baseUnit}]
		if !exists {
			continue
		}
		if c.VerificationStatus != "verified" && !allowCandidates {
			return 0, false
		}
		if c.VerificationStatus != "verified" {
			*usedUnverified = true
		}
		baseML := volumeUnitToML[baseUnit]
		gramsPerML := c.GramsPerUnit / baseML
		return qty * targetML * gramsPerML, true
	}
	return 0, false
}

func normalizeConvUnit(raw string) string {
	if code, ok := units.NormalizeUnit(raw); ok {
		return code
	}
	return strings.ToLower(strings.TrimSpace(raw))
}

func isAllowedSource(sourceName string) bool {
	switch strings.TrimSpace(sourceName) {
	case "MEXT_STFCJ_2023",
		"MFDS_KFIND_2026",
		"TFDA_8543",
		"THAI_FCD_V3",
		"UK_COFID_2021",
		"USDA_FDC_FOUNDATION",
		"USDA_FDC_SR_LEGACY":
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
