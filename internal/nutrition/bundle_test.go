package nutrition

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"comnhalacanh-backend/internal/catalog"
)

func floatPtr(v float64) *float64 { return &v }

func marshalEnvelopeV3(t *testing.T, b MVPBundle) []byte {
	t.Helper()
	b.SchemaVersion = SupportedBundleSchemaVersion
	b.Stats.TotalProfiles = len(b.Profiles)
	b.Stats.TotalConversions = len(b.Conversions)
	b.Stats.LineExceptions = len(b.LineExceptions)
	payloadBytes, err := json.Marshal(b)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	sum := sha256.Sum256(payloadBytes)
	integrity := BundleIntegrity{
		SchemaVersion: SupportedBundleSchemaVersion,
		Algorithm:     "sha256",
		PayloadSHA256: hex.EncodeToString(sum[:]),
	}
	intBytes, err := json.Marshal(integrity)
	if err != nil {
		t.Fatalf("marshal integrity: %v", err)
	}
	var buf bytes.Buffer
	buf.WriteString(`{"integrity":`)
	buf.Write(intBytes)
	buf.WriteString(`,"payload":`)
	buf.Write(payloadBytes)
	buf.WriteByte('}')
	return buf.Bytes()
}

// sampleBundleV3 uses strictly USDA FoodData Central numbers for test fixtures.
func sampleBundleV3() *MVPBundle {
	b := &MVPBundle{
		SchemaVersion:      SupportedBundleSchemaVersion,
		VerificationStatus: "unverified",
		DisplayLabel:       UnverifiedCandidateLabel,
		Integrity: BundleIntegrity{
			SchemaVersion: SupportedBundleSchemaVersion,
			Algorithm:     "sha256",
			PayloadSHA256: strings.Repeat("a", 64),
		},
		SourceCredits: map[string]string{
			"USDA_FDC_SR_LEGACY":  "U.S. Department of Agriculture, FoodData Central (SR Legacy 2018-04). Public Domain (CC0 1.0).",
			"USDA_FDC_FOUNDATION": "U.S. Department of Agriculture, FoodData Central (Foundation Foods). Public Domain (CC0 1.0).",
		},
		Profiles: []BundleProfile{
			{
				AppID:              "ing-rice",
				NameVI:             "Gạo tẻ",
				KcalPer100g:        floatPtr(365),
				ProteinGPer100g:    floatPtr(7.1),
				CarbsGPer100g:      floatPtr(80.0),
				FatGPer100g:        floatPtr(0.7),
				Source:             "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				FoodCode:           "169756",
				MatchType:          "exact",
				LicenseScope:       "open",
				CarbType:           "total",
				Basis:              "per_100g_edible",
				VerificationStatus: "unverified",
			},
			{
				AppID:              "ing-honey",
				NameVI:             "Mật ong",
				KcalPer100g:        floatPtr(304),
				ProteinGPer100g:    floatPtr(0.3),
				CarbsGPer100g:      floatPtr(82.4),
				FatGPer100g:        floatPtr(0.0),
				Source:             "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				FoodCode:           "169640",
				MatchType:          "exact",
				LicenseScope:       "open",
				CarbType:           "total",
				Basis:              "per_100g_edible",
				VerificationStatus: "unverified",
			},
			{
				AppID:              "ing-oil",
				NameVI:             "Dầu ăn",
				KcalPer100g:        floatPtr(884),
				ProteinGPer100g:    floatPtr(0),
				CarbsGPer100g:      floatPtr(0),
				FatGPer100g:        floatPtr(100),
				Source:             "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				FoodCode:           "171411",
				MatchType:          "representative",
				LicenseScope:       "open",
				CarbType:           "total",
				Basis:              "per_100g_edible",
				VerificationStatus: "unverified",
			},
			{
				AppID:              "ing-salt",
				NameVI:             "Muối",
				KcalPer100g:        floatPtr(0),
				ProteinGPer100g:    floatPtr(0),
				CarbsGPer100g:      floatPtr(0),
				FatGPer100g:        floatPtr(0),
				Source:             "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				FoodCode:           "173468",
				MatchType:          "exact",
				LicenseScope:       "open",
				CarbType:           "total",
				Basis:              "per_100g_edible",
				VerificationStatus: "unverified",
			},
			{
				AppID:              "ing-sugar",
				NameVI:             "Đường",
				KcalPer100g:        floatPtr(387),
				ProteinGPer100g:    floatPtr(0),
				CarbsGPer100g:      floatPtr(99.98),
				FatGPer100g:        floatPtr(0),
				Source:             "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				FoodCode:           "169655",
				MatchType:          "exact",
				LicenseScope:       "open",
				CarbType:           "total",
				Basis:              "per_100g_edible",
				VerificationStatus: "unverified",
			},
			{
				AppID:              "ing-avail-carb",
				NameVI:             "Nguyên liệu thử available carb",
				KcalPer100g:        floatPtr(100),
				ProteinGPer100g:    floatPtr(2),
				CarbsGPer100g:      floatPtr(20),
				FatGPer100g:        floatPtr(1),
				Source:             "USDA_FDC_FOUNDATION",
				SourceVersion:      "2026-10-29",
				FoodCode:           "999001",
				MatchType:          "exact",
				LicenseScope:       "open",
				CarbType:           "available",
				Basis:              "per_100g_edible",
				VerificationStatus: "unverified",
			},
		},
		Conversions: []BundleConversion{
			{
				AppID:                "ing-honey",
				Unit:                 "ml",
				GramsPerUnit:         1.4329,
				Source:               "USDA_FDC_SR_LEGACY",
				SourceName:           "USDA_FDC_SR_LEGACY",
				SourceVersion:        "2018-04",
				SourceCode:           "169640",
				WeightBasis:          "edible",
				ReconciliationStatus: "reconciled_same_source",
				VerificationStatus:   "unverified",
			},
			{
				AppID:                "ing-oil",
				Unit:                 "thia-canh",
				GramsPerUnit:         13.6,
				Source:               "USDA_FDC_SR_LEGACY",
				SourceName:           "USDA_FDC_SR_LEGACY",
				SourceVersion:        "2018-04",
				SourceCode:           "171411",
				WeightBasis:          "edible",
				ReconciliationStatus: "compatible",
				VerificationStatus:   "unverified",
			},
		},
		LineExceptions: map[string]LineException{},
	}
	b.Stats = BundleStats{
		TotalProfiles:    len(b.Profiles),
		TotalConversions: len(b.Conversions),
		LineExceptions:   len(b.LineExceptions),
		TotalSources:     len(b.SourceCredits),
	}
	b.BuildIndexes()
	return b
}

func TestParseMVPBundleRejectsTamperedAndInvalidData(t *testing.T) {
	base := *sampleBundleV3()
	raw := marshalEnvelopeV3(t, base)

	// Valid bundle loads cleanly.
	if _, err := ParseMVPBundle(raw); err != nil {
		t.Fatalf("expected valid bundle to parse, got %v", err)
	}

	// Tampering a single number inside payload must be rejected by SHA-256 check.
	tampered := bytes.Replace(raw, []byte("365"), []byte("366"), 1)
	if bytes.Equal(tampered, raw) {
		t.Fatal("failed to tamper payload bytes")
	}
	if _, err := ParseMVPBundle(tampered); err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("expected sha256 mismatch error on tampered payload, got %v", err)
	}

	// Disallowed source must be rejected even with a valid digest.
	badSrc := *sampleBundleV3()
	badSrc.Profiles = append([]BundleProfile(nil), badSrc.Profiles...)
	badSrc.Profiles[0].Source = "UNKNOWN_SOURCE"
	if _, err := ParseMVPBundle(marshalEnvelopeV3(t, badSrc)); err == nil || !strings.Contains(err.Error(), "disallowed source") {
		t.Fatalf("expected disallowed source error, got %v", err)
	}

	// Duplicate appId must be rejected.
	dup := *sampleBundleV3()
	dup.Profiles = append([]BundleProfile(nil), dup.Profiles...)
	dup.Profiles = append(dup.Profiles, dup.Profiles[0])
	if _, err := ParseMVPBundle(marshalEnvelopeV3(t, dup)); err == nil || !strings.Contains(err.Error(), "duplicate profile") {
		t.Fatalf("expected duplicate profile error, got %v", err)
	}

	// Invalid basis must be rejected.
	badBasis := *sampleBundleV3()
	badBasis.Profiles = append([]BundleProfile(nil), badBasis.Profiles...)
	badBasis.Profiles[0].Basis = "per_100g_raw"
	if _, err := ParseMVPBundle(marshalEnvelopeV3(t, badBasis)); err == nil || !strings.Contains(err.Error(), "invalid basis") {
		t.Fatalf("expected invalid basis error, got %v", err)
	}

	// Negative macro must be rejected.
	negMacro := *sampleBundleV3()
	negMacro.Profiles = append([]BundleProfile(nil), negMacro.Profiles...)
	negMacro.Profiles[0].FatGPer100g = floatPtr(-0.5)
	if _, err := ParseMVPBundle(marshalEnvelopeV3(t, negMacro)); err == nil || !strings.Contains(err.Error(), "invalid macro") {
		t.Fatalf("expected invalid macro error, got %v", err)
	}

	// v2 schema version must be rejected.
	v2 := []byte(`{"integrity":{"schemaVersion":"macro-mvp-bundle/v2","algorithm":"sha256","payloadSha256":"` + strings.Repeat("0", 64) + `"},"payload":{"schemaVersion":"macro-mvp-bundle/v2"}}`)
	if _, err := ParseMVPBundle(v2); err == nil {
		t.Fatal("expected v2 bundle to be rejected")
	}
}

func TestV3LineExceptionHashMismatchAndEvaluationOrder(t *testing.T) {
	b := sampleBundleV3()
	recID := "rec-exc"
	lineID := "rec-exc-ing-1"
	validHash := computeLineContentHash(recID, lineID, 1, "ing-rice", floatPtr(100), "g", string(catalog.RoleMain))
	b.LineExceptions[lineID] = LineException{
		Action:      "exclude",
		Reason:      "cooked_input",
		ContentHash: validHash,
	}

	flags := MVPFlags{Enabled: true, AllowCandidates: true}
	// Matching hash -> excluded with exception reason.
	recMatch := catalog.Recipe{
		ID:              recID,
		DefaultServings: 2,
		Ingredients: []catalog.RecipeIngredient{
			{ID: lineID, IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
			// Missing profile (e.g. Bột ngọt) must appear in uncalculatedItems.
			{ID: "rec-exc-ing-2", IngredientID: "ing-f5768df98209", DisplayName: "Bột ngọt", Quantity: floatPtr(5), Unit: "g", Role: catalog.RoleRequiredSeasoning},
		},
	}
	est := b.CalculateWithFlags(recMatch, nil, 2, flags)
	if est.Status != StatusInsufficientData {
		t.Fatalf("expected insufficient_data, got %s", est.Status)
	}
	if len(est.UncalculatedItems) != 2 {
		t.Fatalf("expected 2 uncalculated items, got %v", est.UncalculatedItems)
	}
	if !strings.Contains(est.UncalculatedItems[0], "(nguyên liệu đã nấu chín)") {
		t.Fatalf("expected cooked_input reason label, got %q", est.UncalculatedItems[0])
	}
	if !strings.Contains(est.UncalculatedItems[1], "Bột ngọt") || !strings.Contains(est.UncalculatedItems[1], "thiếu hồ sơ") {
		t.Fatalf("expected Bột ngọt missing profile reason, got %q", est.UncalculatedItems[1])
	}

	// Tampered line quantity -> hash mismatch reason.
	recBadHash := catalog.Recipe{
		ID:              recID,
		DefaultServings: 2,
		Ingredients: []catalog.RecipeIngredient{
			{ID: lineID, IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(250), Unit: "g", Role: catalog.RoleMain},
		},
	}
	estBad := b.CalculateWithFlags(recBadHash, nil, 2, flags)
	if len(estBad.UncalculatedItems) != 1 || !strings.Contains(estBad.UncalculatedItems[0], "(chưa đủ dữ liệu để tính)") {
		t.Fatalf("expected hash mismatch reason, got %v", estBad.UncalculatedItems)
	}
}

func TestV3VolumeDerivationAndNoDefaultPieceWeight(t *testing.T) {
	b := sampleBundleV3()
	flags := MVPFlags{Enabled: true, AllowCandidates: true}

	// Honey has ml = 1.4329 g/ml -> 2 thia-canh = 30 ml = 42.987 g -> kcal = 0.42987 * 304 = 130.68 -> 130.7.
	// Oil has thia-canh = 13.6 g -> 1 thia-ca-phe = (13.6 / 15) * 5 = 4.5333 g -> kcal = 0.045333 * 884 = 40.07 -> 40.1.
	// Rice in "qua" has no conversion -> uncalculated (no default piece weight!).
	rec := catalog.Recipe{
		ID:              "rec-vol",
		DefaultServings: 2,
		Ingredients: []catalog.RecipeIngredient{
			{ID: "rec-vol-1", IngredientID: "ing-honey", DisplayName: "Mật ong", Quantity: floatPtr(2), Unit: "thia-canh", Role: catalog.RoleMain},
			{ID: "rec-vol-2", IngredientID: "ing-oil", DisplayName: "Dầu ăn", Quantity: floatPtr(1), Unit: "thia-ca-phe", Role: catalog.RoleRequiredSeasoning},
			{ID: "rec-vol-3", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(1), Unit: "qua", Role: catalog.RoleMain},
		},
	}
	est := b.CalculateWithFlags(rec, nil, 2, flags)
	if est.Status != StatusPartial || est.Total == nil {
		t.Fatalf("expected partial with total, got %+v", est)
	}
	wantKcal := (2*15*1.4329/100.0)*304.0 + (1*5*(13.6/15.0)/100.0)*884.0
	if math.Abs(est.Total.Kcal-wantKcal) > 0.15 {
		t.Fatalf("expected total kcal ~%.2f, got %.2f", wantKcal, est.Total.Kcal)
	}
	if len(est.UncalculatedItems) != 1 || !strings.Contains(est.UncalculatedItems[0], "chưa có quy đổi hợp lệ") {
		t.Fatalf("expected rice qua conversion missing, got %v", est.UncalculatedItems)
	}
	// Sources must be grouped by source name (only 1 USDA_FDC_SR_LEGACY entry, not repeated per food_code).
	if len(est.Sources) != 1 || est.Sources[0].Code != "USDA_FDC_SR_LEGACY" {
		t.Fatalf("expected 1 grouped USDA source, got %+v", est.Sources)
	}
}

func TestV3ScalingFlagsOffSeasoningOnlyAndAvailableCarb(t *testing.T) {
	b := sampleBundleV3()
	rec := catalog.Recipe{
		ID:              "rec-scale",
		DefaultServings: 2,
		Ingredients: []catalog.RecipeIngredient{
			{ID: "s-1", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
			{ID: "s-2", IngredientID: "ing-avail-carb", DisplayName: "Mẫu avail", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
		},
	}

	// Flags OFF falls back to legacy Calculate (no ingMap nutrition -> insufficient_data).
	offEst := b.CalculateWithFlags(rec, nil, 2, MVPFlags{Enabled: false, AllowCandidates: false})
	if offEst.Status != StatusInsufficientData || offEst.IsUnverifiedCandidate {
		t.Fatalf("expected legacy behavior with flags off, got %+v", offEst)
	}

	// Flags ON: 2 -> 4 servings doubles total while perServing stays identical.
	flagsOn := MVPFlags{Enabled: true, AllowCandidates: true}
	est2 := b.CalculateWithFlags(rec, nil, 2, flagsOn)
	est4 := b.CalculateWithFlags(rec, nil, 4, flagsOn)
	if est2.Status != StatusComplete || est2.Total == nil || est4.Total == nil {
		t.Fatalf("expected complete estimates, got est2=%+v est4=%+v", est2, est4)
	}
	if math.Abs(est4.Total.Kcal-est2.Total.Kcal*2) > 0.1 {
		t.Fatalf("expected total kcal to double (2->4): %v vs %v", est2.Total.Kcal, est4.Total.Kcal)
	}
	if est4.PerServing.Kcal != est2.PerServing.Kcal {
		t.Fatalf("expected perServing unchanged: %v vs %v", est2.PerServing.Kcal, est4.PerServing.Kcal)
	}
	foundAvailAssumption := false
	for _, a := range est2.Assumptions {
		if strings.Contains(a, "carb không gồm chất xơ") {
			foundAvailAssumption = true
			break
		}
	}
	if !foundAvailAssumption {
		t.Fatalf("expected available carb assumption, got %v", est2.Assumptions)
	}

	// Seasoning-only recipe (0 calculated main ingredients).
	recSeason := catalog.Recipe{
		ID:              "rec-season",
		DefaultServings: 3,
		Ingredients: []catalog.RecipeIngredient{
			{ID: "se-1", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Unit: "g", Role: catalog.RoleMain},
			{ID: "se-2", IngredientID: "ing-sugar", DisplayName: "Đường", Quantity: floatPtr(10), Unit: "g", Role: catalog.RoleRequiredSeasoning},
		},
	}
	estS := b.CalculateWithFlags(recSeason, nil, 3, flagsOn)
	if !estS.SeasoningOrOptionalOnly || estS.CalculatedMainCount != 0 || estS.TotalMainCount != 1 {
		t.Fatalf("expected seasoningOrOptionalOnly=true, got %+v", estS)
	}
	if estS.Total == nil || math.Abs(estS.Total.Kcal-38.7) > 0.1 {
		t.Fatalf("expected total kcal 38.7, got %+v", estS.Total)
	}
}

func TestRealMacroRun014DatasetIntegration(t *testing.T) {
	bundlePath := strings.TrimSpace(os.Getenv("MACRO_RUN014_BUNDLE_FILE"))
	seedPath := strings.TrimSpace(os.Getenv("MACRO_RUN014_SEED_FILE"))
	if bundlePath == "" || seedPath == "" {
		t.Skip("set MACRO_RUN014_BUNDLE_FILE and MACRO_RUN014_SEED_FILE to run real dataset integration test")
	}

	b, err := LoadMVPBundle(bundlePath)
	if err != nil {
		t.Fatalf("LoadMVPBundle failed: %v", err)
	}
	if b.SchemaVersion != SupportedBundleSchemaVersion {
		t.Fatalf("unexpected schemaVersion %q", b.SchemaVersion)
	}

	f, err := os.Open(seedPath)
	if err != nil {
		t.Fatalf("open seed: %v", err)
	}
	defer f.Close()
	var gz *gzip.Reader
	if strings.HasSuffix(seedPath, ".gz") {
		gz, err = gzip.NewReader(f)
		if err != nil {
			t.Fatalf("gzip reader: %v", err)
		}
		defer gz.Close()
	}

	var seed struct {
		Ingredients []catalog.Ingredient `json:"ingredients"`
		Recipes     []catalog.Recipe     `json:"recipes"`
	}
	if gz != nil {
		err = json.NewDecoder(gz).Decode(&seed)
	} else {
		err = json.NewDecoder(f).Decode(&seed)
	}
	if err != nil {
		t.Fatalf("decode seed: %v", err)
	}

	ingMap := make(map[string]catalog.Ingredient, len(seed.Ingredients))
	for _, ing := range seed.Ingredients {
		ingMap[ing.ID] = ing
	}

	flagsOn := MVPFlags{Enabled: true, AllowCandidates: true}
	var (
		complete, partial, insuff      int
		fullMain, atLeastOneMain       int
		lineCalc, lineExc, lineMissQty int
		lineMissProf, lineMissConv     int
	)
	sampleIDs := map[string]bool{
		"rec-05aa459a9293": true,
		"rec-9efb93c97568": true,
		"rec-de1c200aed4d": true,
		"rec-26f8f8e14978": true,
		"rec-e836a102bb55": true,
	}

	for _, rec := range seed.Recipes {
		est := b.CalculateWithFlags(rec, ingMap, rec.DefaultServings, flagsOn)
		switch est.Status {
		case StatusComplete:
			complete++
		case StatusPartial:
			partial++
		default:
			insuff++
		}
		if est.TotalMainCount > 0 && est.CalculatedMainCount == est.TotalMainCount {
			fullMain++
		}
		if est.CalculatedMainCount > 0 {
			atLeastOneMain++
		}
		lineCalc += est.CalculatedLineCount
		for _, u := range est.UncalculatedItems {
			switch {
			case hasAnySuffix(u, exceptionLabelSuffixes):
				lineExc++
			case strings.Contains(u, "(thiếu định lượng hoặc đơn vị)"):
				lineMissQty++
			case strings.Contains(u, "(thiếu hồ sơ dinh dưỡng)"):
				lineMissProf++
			case strings.Contains(u, "(chưa có quy đổi hợp lệ cho"):
				lineMissConv++
			default:
				t.Fatalf("unexpected uncalculated reason on %s: %q", rec.ID, u)
			}
		}

		if sampleIDs[rec.ID] {
			var totK, perK float64
			if est.Total != nil {
				totK = est.Total.Kcal
			}
			if est.PerServing != nil {
				perK = est.PerServing.Kcal
			}
			t.Logf("SAMPLE %s (%s): status=%s lines=%d/%d main=%d/%d seasoningOnly=%v totalKcal=%.1f perKcal=%.1f servings=%d sources=%d",
				rec.ID, rec.Title, est.Status, est.CalculatedLineCount, est.TotalLineCount,
				est.CalculatedMainCount, est.TotalMainCount, est.SeasoningOrOptionalOnly,
				totK, perK, est.Servings, len(est.Sources))
		}
	}

	t.Logf("RECIPES=%d | complete=%d partial=%d insufficient_data=%d | fullMain=%d atLeastOneMain=%d",
		len(seed.Recipes), complete, partial, insuff, fullMain, atLeastOneMain)
	t.Logf("LINES | calc=%d exc=%d missingQtyUnit=%d missingProfile=%d missingConv=%d",
		lineCalc, lineExc, lineMissQty, lineMissProf, lineMissConv)
}

// exceptionLabelSuffixes are the user-facing reasons produced for excluded (exception) lines.
var exceptionLabelSuffixes = []string{
	"(lượng dùng chung cho nhiều nguyên liệu)",
	"(có nguyên liệu thay thế)",
	"(chưa rõ phần ăn được)",
	"(lượng ghi theo khoảng)",
	"(nguyên liệu đã nấu chín)",
	"(chưa đủ dữ liệu để tính)",
}

func hasAnySuffix(s string, suffixes []string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(s, suffix) {
			return true
		}
	}
	return false
}

func TestExceptionReasonLabel(t *testing.T) {
	cases := map[string]string{
		"shared_group_amount: lượng dùng chung chưa phân bổ.":                         "lượng dùng chung cho nhiều nguyên liệu",
		"alternative_ingredient: có phương án thay thế trong công thức.":              "có nguyên liệu thay thế",
		"Rà soát mass_overrides (whole_or_shell_basis_with_mass): Khối lượng cả con.": "chưa rõ phần ăn được",
		"Rà soát mass_overrides (edible_portion): cần tỷ lệ.":                         "chưa rõ phần ăn được",
		"Rà soát mass_overrides (range_embedded_mass): Khoảng khối lượng.":            "lượng ghi theo khoảng",
		"cooked_input":                                                  "nguyên liệu đã nấu chín",
		"shared_group_amount: x; cooked_input":                          "lượng dùng chung cho nhiều nguyên liệu",
		"state_ambiguous: dòng có phương án thay thế":                   "chưa đủ dữ liệu để tính",
		"herb_mismatch_basil: ghi 'Rau húng quế', không phải lá bạc hà": "chưa đủ dữ liệu để tính",
	}
	for reason, want := range cases {
		if got := exceptionReasonLabel(reason); got != want {
			t.Fatalf("exceptionReasonLabel(%q) = %q, want %q", reason, got, want)
		}
	}
}

func TestNilBundleWithFlagsOnReturnsInsufficientData(t *testing.T) {
	rec := catalog.Recipe{
		ID:              "rec-nil",
		DefaultServings: 2,
		Ingredients: []catalog.RecipeIngredient{
			{ID: "rec-nil-1", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
		},
	}
	var b *MVPBundle
	est := b.CalculateWithFlags(rec, nil, 2, MVPFlags{Enabled: true, AllowCandidates: true})
	if est.Status != StatusInsufficientData {
		t.Fatalf("expected insufficient_data with nil bundle, got %s", est.Status)
	}
	if est.Total != nil || est.PerServing != nil {
		t.Fatalf("expected no macro numbers with nil bundle, got total=%+v per=%+v", est.Total, est.PerServing)
	}
}
