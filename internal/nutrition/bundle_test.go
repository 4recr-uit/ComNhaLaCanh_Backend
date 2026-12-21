package nutrition

import (
	"compress/gzip"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"comnhalacanh-backend/internal/catalog"
)

func floatPtr(v float64) *float64 { return &v }

func makeLineState(recID, lineID string, order int, appID string, qty *float64, unit, role, state string) LineStateEntry {
	return LineStateEntry{
		RecipeID:      recID,
		LineOrder:     order,
		AppID:         appID,
		Quantity:      qty,
		Unit:          unit,
		Role:          role,
		InferredState: state,
		ContentHash:   computeLineContentHash(recID, lineID, order, appID, qty, unit, role),
	}
}

func sampleBundle() *MVPBundle {
	b := &MVPBundle{
		SchemaVersion:      SupportedBundleSchemaVersion,
		Scope:              "P0 + impl_rank 1-150",
		VerificationStatus: "unverified",
		DisplayLabel:       UnverifiedCandidateLabel,
		Integrity: BundleIntegrity{
			SchemaVersion: SupportedBundleSchemaVersion,
			Algorithm:     "sha256",
			PayloadSHA256: strings.Repeat("a", 64),
		},
		Profiles: []BundleProfile{
			{
				AppID:              "ing-rice",
				IngredientID:       "ing_rice",
				NameVI:             "Gạo tẻ",
				InferredState:      "raw",
				FoodState:          "dried",
				SourceCode:         "169756",
				SourceName:         "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				Basis:              "per_100g_edible",
				KcalPer100g:        floatPtr(365),
				ProteinGPer100g:    floatPtr(7.1),
				CarbsGPer100g:      floatPtr(80.0),
				FatGPer100g:        floatPtr(0.7),
				VerificationStatus: "unverified",
			},
			{
				AppID:              "ing-oil",
				IngredientID:       "ing_oil",
				NameVI:             "Dầu ăn",
				InferredState:      "raw",
				FoodState:          "processed",
				SourceCode:         "171411",
				SourceName:         "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				Basis:              "per_100g_edible",
				KcalPer100g:        floatPtr(884),
				ProteinGPer100g:    floatPtr(0),
				CarbsGPer100g:      floatPtr(0),
				FatGPer100g:        floatPtr(100),
				VerificationStatus: "unverified",
			},
			{
				AppID:              "ing-review",
				IngredientID:       "ing_review",
				NameVI:             "Nước mắm",
				InferredState:      "raw",
				FoodState:          "processed",
				SourceCode:         "174531",
				SourceName:         "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				Basis:              "per_100g_edible",
				KcalPer100g:        floatPtr(35),
				ProteinGPer100g:    floatPtr(5),
				CarbsGPer100g:      floatPtr(3.6),
				FatGPer100g:        floatPtr(0),
				VerificationStatus: "unverified",
				ReviewRequired:     true,
			},
			{
				AppID:              "ing-cooked-only",
				IngredientID:       "ing_cooked_only",
				NameVI:             "Khoai chín",
				InferredState:      "cooked",
				FoodState:          "cooked",
				SourceCode:         "999999",
				SourceName:         "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				Basis:              "per_100g_edible",
				KcalPer100g:        floatPtr(100),
				ProteinGPer100g:    floatPtr(2),
				CarbsGPer100g:      floatPtr(20),
				FatGPer100g:        floatPtr(0.1),
				VerificationStatus: "unverified",
			},
			{
				AppID:              "ing-dual",
				IngredientID:       "ing_dual",
				NameVI:             "Khoai tây",
				InferredState:      "raw",
				FoodState:          "raw",
				SourceCode:         "170026",
				SourceName:         "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				Basis:              "per_100g_edible",
				KcalPer100g:        floatPtr(77),
				ProteinGPer100g:    floatPtr(2.05),
				CarbsGPer100g:      floatPtr(17.49),
				FatGPer100g:        floatPtr(0.09),
				VerificationStatus: "unverified",
			},
			{
				AppID:              "ing-dual",
				IngredientID:       "ing_dual",
				NameVI:             "Khoai tây chín",
				InferredState:      "cooked",
				FoodState:          "cooked",
				SourceCode:         "170440",
				SourceName:         "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				Basis:              "per_100g_edible",
				KcalPer100g:        floatPtr(86),
				ProteinGPer100g:    floatPtr(1.71),
				CarbsGPer100g:      floatPtr(20.01),
				FatGPer100g:        floatPtr(0.1),
				VerificationStatus: "unverified",
			},
			{
				AppID:              "ing-null-macro",
				IngredientID:       "ing_null_macro",
				NameVI:             "Thiếu macro",
				InferredState:      "raw",
				FoodState:          "raw",
				SourceCode:         "111111",
				SourceName:         "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				Basis:              "per_100g_edible",
				KcalPer100g:        nil,
				ProteinGPer100g:    floatPtr(1),
				CarbsGPer100g:      floatPtr(2),
				FatGPer100g:        floatPtr(0),
				VerificationStatus: "unverified",
			},
			{
				AppID:              "ing-bad-basis",
				IngredientID:       "ing_bad_basis",
				NameVI:             "Sai basis",
				InferredState:      "raw",
				FoodState:          "raw",
				SourceCode:         "111112",
				SourceName:         "USDA_FDC_SR_LEGACY",
				SourceVersion:      "2018-04",
				Basis:              "per_100g_as_purchased",
				KcalPer100g:        floatPtr(100),
				ProteinGPer100g:    floatPtr(1),
				CarbsGPer100g:      floatPtr(2),
				FatGPer100g:        floatPtr(0),
				VerificationStatus: "unverified",
			},
		},
		Conversions: []BundleConversion{
			{
				AppID:                "ing-oil",
				IngredientKey:        "dầu ăn",
				Unit:                 "thia-canh",
				InferredState:        "raw",
				FoodState:            "processed",
				GramsPerUnit:         13.6,
				Source:               "USDA:171411",
				SourceName:           "USDA_FDC_SR_LEGACY",
				SourceVersion:        "2018-04",
				SourceCode:           "171411",
				WeightBasis:          "edible",
				ReconciliationStatus: "reconciled_same_source",
				VerificationStatus:   "unverified",
			},
			{
				AppID:                "ing-oil",
				IngredientKey:        "dầu ăn",
				Unit:                 "thia-ca-phe",
				InferredState:        "raw",
				FoodState:            "processed",
				GramsPerUnit:         4.5,
				Source:               "USDA:171411",
				SourceName:           "USDA_FDC_SR_LEGACY",
				SourceVersion:        "2018-04",
				SourceCode:           "171411",
				WeightBasis:          "edible",
				ReconciliationStatus: "pending_review",
				VerificationStatus:   "unverified",
			},
			{
				AppID:                "",
				IngredientKey:        "dầu ăn",
				Unit:                 "ml",
				InferredState:        "raw",
				FoodState:            "processed",
				GramsPerUnit:         0.92,
				Source:               "E500B",
				WeightBasis:          "edible",
				ReconciliationStatus: "pending_d500b_alignment",
				VerificationStatus:   "unverified",
			},
			{
				AppID:                "ing-blocked-conv",
				IngredientKey:        "trứng vịt",
				Unit:                 "qua",
				InferredState:        "raw",
				FoodState:            "raw",
				GramsPerUnit:         70,
				Source:               "USDA:blocked",
				SourceName:           "USDA_FDC_SR_LEGACY",
				SourceVersion:        "2018-04",
				SourceCode:           "173424",
				WeightBasis:          "edible",
				ReconciliationStatus: "compatible",
				VerificationStatus:   "unverified",
				IsBlocked:            true,
				BlockReason:          "collision",
			},
		},
		LineExceptions: map[string]LineException{
			"line-risky":       {Action: "review", Reason: "shared_group_amount: lượng dùng chung chưa phân bổ cho từng nguyên liệu."},
			"line-frying-only": {Action: "exclude", Reason: "FRYING_OIL_RETENTION_UNKNOWN: dầu chiên ngập không thể tính lượng đầu vào thành lượng hấp thụ."},
			"line-multi-exc":   {Action: "exclude", Reason: "FRYING_OIL_RETENTION_UNKNOWN: dầu chiên ngập; shared_group_amount: lượng dùng chung chưa phân bổ."},
		},
		LineStates: map[string]LineStateEntry{
			"rec-ok-ing-2":     makeLineState("rec-ok", "rec-ok-ing-2", 2, "ing-rice", floatPtr(100), "g", "main", "raw"),
			"rec-ok-ing-3":     makeLineState("rec-ok", "rec-ok-ing-3", 3, "ing-oil", floatPtr(1), "thia-canh", "required_seasoning", "raw"),
			"rec-dual-ing-1":   makeLineState("rec-dual", "rec-dual-ing-1", 1, "ing-dual", floatPtr(100), "g", "main", "raw"),
			"rec-dual-ing-2":   makeLineState("rec-dual", "rec-dual-ing-2", 2, "ing-dual", floatPtr(100), "g", "main", "cooked"),
			"rec-exp-line-1":   makeLineState("rec-exp", "rec-exp-line-1", 1, "ing-rice", floatPtr(100), "g", "main", "raw"),
			"rec-pend-ing-1":   makeLineState("rec-pend", "rec-pend-ing-1", 1, "ing-oil", floatPtr(1), "thia-ca-phe", "main", "raw"),
			"rec-rev-ing-1":    makeLineState("rec-rev", "rec-rev-ing-1", 1, "ing-review", floatPtr(10), "g", "main", "raw"),
			"rec-namefb-ing-1": makeLineState("rec-namefb", "rec-namefb-ing-1", 1, "ing-oil", floatPtr(10), "ml", "main", "raw"),
			"line-frying-only": makeLineState("rec-fry", "line-frying-only", 1, "ing-oil", floatPtr(100), "g", "main", "raw"),
			"line-multi-exc":   makeLineState("rec-multi", "line-multi-exc", 1, "ing-oil", floatPtr(100), "g", "main", "raw"),
			"rec-opt-ing-1":    makeLineState("rec-opt", "rec-opt-ing-1", 1, "ing-rice", floatPtr(100), "g", "main", "raw"),
			"rec-opt-ing-2":    makeLineState("rec-opt", "rec-opt-ing-2", 2, "ing-oil", floatPtr(1), "thia-canh", "optional", "raw"),
			"rec-seas-ing-1":   makeLineState("rec-seas", "rec-seas-ing-1", 1, "ing-oil", floatPtr(1), "thia-canh", "required_seasoning", "raw"),
			"rec-miss-ing-1":   makeLineState("rec-miss", "rec-miss-ing-1", 1, "ing-rice", floatPtr(100), "g", "main", "raw"),
			"rec-miss-ing-2":   makeLineState("rec-miss", "rec-miss-ing-2", 2, "ing-oil", floatPtr(1), "thia-canh", "required_seasoning", "raw"),
		},
		RecipeRisks: map[string]RecipeRisk{
			"rec-risky": {Conclusion: "review", RiskFlags: []string{"missing_alcohol"}, Reason: "Thiếu rượu trong bảng nguyên liệu"},
		},
	}
	b.Stats = BundleStats{
		TotalProfiles:     len(b.Profiles),
		TotalConversions:  len(b.Conversions),
		LineExceptions:    len(b.LineExceptions),
		InScopeLineStates: len(b.LineStates),
		RecipeRisks:       len(b.RecipeRisks),
	}
	if err := b.Validate(); err != nil {
		panic(err)
	}
	b.BuildIndexes()
	return b
}

func sampleIngMap() map[string]catalog.Ingredient {
	return map[string]catalog.Ingredient{
		"ing-rice":        {ID: "ing-rice", Name: "Gạo tẻ", State: "unknown"},
		"ing-oil":         {ID: "ing-oil", Name: "Dầu ăn", State: "unknown"},
		"ing-review":      {ID: "ing-review", Name: "Nước mắm", State: "unknown"},
		"ing-cooked-only": {ID: "ing-cooked-only", Name: "Khoai chín", State: "unknown"},
		"ing-dual":        {ID: "ing-dual", Name: "Khoai tây", State: "unknown"},
		"ing-null-macro":  {ID: "ing-null-macro", Name: "Thiếu macro", State: "unknown"},
		"ing-bad-basis":   {ID: "ing-bad-basis", Name: "Sai basis", State: "unknown"},
	}
}

func TestBundleValidationRejectsBadVersionOrCounts(t *testing.T) {
	b := sampleBundle()
	b.SchemaVersion = "macro-mvp-bundle/v1"
	if err := b.Validate(); err == nil {
		t.Fatalf("expected error for unsupported schemaVersion")
	}
	b = sampleBundle()
	b.Stats.TotalProfiles++
	if err := b.Validate(); err == nil {
		t.Fatalf("expected error for profile count mismatch")
	}
	b = sampleBundle()
	b.Integrity.PayloadSHA256 = "not-a-hex-digest"
	if err := b.Validate(); err == nil {
		t.Fatalf("expected error for invalid integrity digest")
	}
}

func TestMVPBundleCandidateModeDerivedLineIDAndScaling(t *testing.T) {
	b := sampleBundle()
	ingMap := sampleIngMap()
	// Optional line at index 1 BEFORE main line at index 2 and required_seasoning at index 3.
	// Derived IDs must be rec-ok-ing-2 and rec-ok-ing-3 (matching PostgreSQL).
	rec := catalog.Recipe{
		ID:              "rec-ok",
		DefaultServings: 2,
		Ingredients: []catalog.RecipeIngredient{
			{ID: "", IngredientID: "ing-opt", DisplayName: "Muối", Role: catalog.RoleOptional},
			{ID: "", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
			{ID: "", IngredientID: "ing-oil", DisplayName: "Dầu ăn", Quantity: floatPtr(1), Unit: "thia-canh", Role: catalog.RoleRequiredSeasoning},
		},
	}

	offEst := b.CalculateWithFlags(rec, ingMap, 2, MVPFlags{Enabled: false, AllowCandidates: false})
	if offEst.IsUnverifiedCandidate {
		t.Fatalf("expected legacy path when Enabled=false")
	}

	strictEst := b.CalculateWithFlags(rec, ingMap, 2, MVPFlags{Enabled: true, AllowCandidates: false})
	if strictEst.Status != StatusInsufficientData || strictEst.PerServing != nil || strictEst.Total != nil {
		t.Fatalf("expected hidden insufficient_data when AllowCandidates=false, got %+v", strictEst)
	}

	est2 := b.CalculateWithFlags(rec, ingMap, 2, MVPFlags{Enabled: true, AllowCandidates: true})
	// Optional line (Muối, no quantity) is now included in totalLines -> partial 2/3, 2/2 main calculated!
	if est2.Status != StatusPartial {
		t.Fatalf("expected partial (2/3 lines because optional Muối has no qty), got %s (%v)", est2.Status, est2.UncalculatedItems)
	}
	if est2.CalculatedLineCount != 2 || est2.TotalLineCount != 3 || est2.CalculatedMainCount != 1 || est2.TotalMainCount != 1 || est2.MissingMainCount != 0 {
		t.Fatalf("unexpected counts on rec-ok: %+v", est2)
	}
	if !est2.IsUnverifiedCandidate || est2.VerificationStatus != "unverified" || est2.DisplayLabel != UnverifiedCandidateLabel {
		t.Fatalf("expected unverified candidate metadata, got %+v", est2)
	}
	if math.Abs(est2.Total.Kcal-485.2) > 0.1 || math.Abs(est2.PerServing.Kcal-242.6) > 0.1 {
		t.Fatalf("unexpected kcal totals: total=%+v per=%+v", est2.Total, est2.PerServing)
	}

	est4 := b.CalculateWithFlags(rec, ingMap, 4, MVPFlags{Enabled: true, AllowCandidates: true})
	if math.Abs(est4.PerServing.Kcal-est2.PerServing.Kcal) > 0.1 {
		t.Fatalf("perServing drifted when scaling: 2=%+v 4=%+v", est2.PerServing, est4.PerServing)
	}
	if math.Abs(est4.Total.Kcal-est2.Total.Kcal*2) > 0.2 {
		t.Fatalf("total did not double: 2=%v 4=%v", est2.Total.Kcal, est4.Total.Kcal)
	}

	// Explicit line.ID also works when matching sidecar.
	recExplicit := catalog.Recipe{
		ID:              "rec-exp",
		DefaultServings: 1,
		Ingredients: []catalog.RecipeIngredient{
			{ID: "rec-exp-line-1", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
		},
	}
	if est := b.CalculateWithFlags(recExplicit, ingMap, 1, MVPFlags{Enabled: true, AllowCandidates: true}); est.Status != StatusComplete {
		t.Fatalf("expected explicit line.ID to succeed, got %+v", est)
	}

	// Original recipe and ingredient map must never be mutated.
	if *rec.Ingredients[1].Quantity != 100 || ingMap["ing-rice"].State != "unknown" {
		t.Fatalf("original recipe or ingredient map was mutated")
	}
}

func TestMVPBundleDuplicateAppIDDifferentStatesAndReorderedLines(t *testing.T) {
	b := sampleBundle()
	ingMap := sampleIngMap()
	flags := MVPFlags{Enabled: true, AllowCandidates: true}

	// Duplicate app_id (ing-dual) with raw (77 kcal) and cooked (86 kcal) lines -> total 163 kcal.
	recDual := catalog.Recipe{
		ID:              "rec-dual",
		DefaultServings: 1,
		Ingredients: []catalog.RecipeIngredient{
			{ID: "", IngredientID: "ing-dual", DisplayName: "Khoai tây sống", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
			{ID: "", IngredientID: "ing-dual", DisplayName: "Khoai tây chín", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
		},
	}
	estDual := b.CalculateWithFlags(recDual, ingMap, 1, flags)
	if estDual.Status != StatusComplete || math.Abs(estDual.Total.Kcal-163.0) > 0.1 {
		t.Fatalf("expected dual-state total=163.0 kcal, got %+v", estDual)
	}

	// Reordered lines (swapped order) must fail sidecar order/hash validation and stay hidden.
	recReordered := catalog.Recipe{
		ID:              "rec-ok",
		DefaultServings: 2,
		Ingredients: []catalog.RecipeIngredient{
			{ID: "rec-ok-ing-2", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
			{ID: "rec-ok-ing-3", IngredientID: "ing-oil", DisplayName: "Dầu ăn", Quantity: floatPtr(1), Unit: "thia-canh", Role: catalog.RoleRequiredSeasoning},
		},
	}
	if est := b.CalculateWithFlags(recReordered, ingMap, 2, flags); est.Status != StatusInsufficientData {
		t.Fatalf("expected hidden on reordered lines, got %+v", est)
	}
}

func TestMVPBundleStrictGuards(t *testing.T) {
	b := sampleBundle()
	ingMap := sampleIngMap()
	flags := MVPFlags{Enabled: true, AllowCandidates: true}

	// recipe_risk must NOT block input totals in macro-run014 input-totals mode.
	recRisk := catalog.Recipe{
		ID:              "rec-risky",
		DefaultServings: 2,
		Ingredients: []catalog.RecipeIngredient{
			{ID: "line-1", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
		},
	}
	estRisk := b.CalculateWithFlags(recRisk, ingMap, 2, flags)
	if estRisk.Status != StatusInsufficientData {
		t.Fatalf("rec-risky without sidecar lineState should stay insufficient_data (unknown state), got %+v", estRisk)
	}

	cases := []struct {
		name string
		rec  catalog.Recipe
	}{
		{
			name: "line_exception_shared_group",
			rec: catalog.Recipe{
				ID:              "rec-line-risk",
				DefaultServings: 2,
				Ingredients: []catalog.RecipeIngredient{
					{ID: "line-risky", IngredientID: "ing-oil", DisplayName: "Dầu ăn", Quantity: floatPtr(1), Unit: "thia-canh", Role: catalog.RoleRequiredSeasoning},
				},
			},
		},
		{
			name: "multi_reason_frying_plus_shared_group_stays_blocked",
			rec: catalog.Recipe{
				ID:              "rec-multi",
				DefaultServings: 1,
				Ingredients: []catalog.RecipeIngredient{
					{ID: "line-multi-exc", IngredientID: "ing-oil", DisplayName: "Dầu ăn", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
				},
			},
		},
		{
			name: "review_required_profile",
			rec: catalog.Recipe{
				ID:              "rec-rev",
				DefaultServings: 1,
				Ingredients: []catalog.RecipeIngredient{
					{ID: "", IngredientID: "ing-review", DisplayName: "Nước mắm", Quantity: floatPtr(10), Unit: "g", Role: catalog.RoleMain},
				},
			},
		},
		{
			name: "pending_conversion",
			rec: catalog.Recipe{
				ID:              "rec-pend",
				DefaultServings: 1,
				Ingredients: []catalog.RecipeIngredient{
					{ID: "", IngredientID: "ing-oil", DisplayName: "Dầu ăn", Quantity: floatPtr(1), Unit: "thia-ca-phe", Role: catalog.RoleMain},
				},
			},
		},
		{
			name: "no_name_fallback_e500b_pending",
			rec: catalog.Recipe{
				ID:              "rec-namefb",
				DefaultServings: 1,
				Ingredients: []catalog.RecipeIngredient{
					{ID: "", IngredientID: "ing-oil", DisplayName: "Dầu ăn", Quantity: floatPtr(10), Unit: "ml", Role: catalog.RoleMain},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			est := b.CalculateWithFlags(tc.rec, ingMap, tc.rec.DefaultServings, flags)
			if est.Status != StatusInsufficientData || est.Total != nil || est.PerServing != nil {
				t.Fatalf("%s: expected hidden insufficient_data, got %+v", tc.name, est)
			}
			if est.ScopeLabel != InputTotalsLabelNoData {
				t.Fatalf("%s: expected scopeLabel %q, got %q", tc.name, InputTotalsLabelNoData, est.ScopeLabel)
			}
		})
	}

	// Verify ineligible profiles (null macro, bad basis) were never indexed.
	if _, ok := b.lookupProfile("ing-null-macro", "raw"); ok {
		t.Fatalf("null-macro profile must not be indexed")
	}
	if _, ok := b.lookupProfile("ing-bad-basis", "raw"); ok {
		t.Fatalf("bad-basis profile must not be indexed")
	}
	// Verify blocked conversion was never indexed.
	var dummy bool
	prof := b.profilesByIDState[profileKey{appID: "ing-oil", state: "processed"}]
	if _, ok := b.convertToGrams(1, "qua", "ing-blocked-conv", "raw", prof, true, &dummy); ok {
		t.Fatalf("blocked conversion must never be used")
	}
}

func TestMVPBundleInputTotalsNewRules(t *testing.T) {
	b := sampleBundle()
	ingMap := sampleIngMap()
	flags := MVPFlags{Enabled: true, AllowCandidates: true}

	t.Run("frying_oil_only_exception_is_unblocked_and_counted_full", func(t *testing.T) {
		rec := catalog.Recipe{
			ID:              "rec-fry",
			DefaultServings: 2,
			Ingredients: []catalog.RecipeIngredient{
				{ID: "line-frying-only", IngredientID: "ing-oil", DisplayName: "Dầu ăn", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
			},
		}
		est := b.CalculateWithFlags(rec, ingMap, 2, flags)
		if est.Status != StatusComplete || est.Total == nil || math.Abs(est.Total.Kcal-884.0) > 0.1 {
			t.Fatalf("expected frying oil full kcal=884, got %+v", est)
		}
		if est.ScopeLabel != InputTotalsLabelComplete {
			t.Fatalf("expected scopeLabel %q, got %q", InputTotalsLabelComplete, est.ScopeLabel)
		}
	})

	t.Run("optional_with_valid_qty_included_and_recorded", func(t *testing.T) {
		rec := catalog.Recipe{
			ID:              "rec-opt",
			DefaultServings: 2,
			Ingredients: []catalog.RecipeIngredient{
				{ID: "", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
				{ID: "", IngredientID: "ing-oil", DisplayName: "Dầu ăn", Quantity: floatPtr(1), Unit: "thia-canh", Role: catalog.RoleOptional},
			},
		}
		est := b.CalculateWithFlags(rec, ingMap, 2, flags)
		if est.Status != StatusComplete || est.CalculatedLineCount != 2 || est.TotalLineCount != 2 {
			t.Fatalf("expected complete 2/2 including optional, got %+v", est)
		}
		if len(est.IncludedOptionalItems) != 1 || est.IncludedOptionalItems[0] != "Dầu ăn" {
			t.Fatalf("expected includedOptionalItems=[Dầu ăn], got %+v", est.IncludedOptionalItems)
		}
		if math.Abs(est.Total.Kcal-485.2) > 0.1 {
			t.Fatalf("expected total kcal=485.2, got %+v", est.Total)
		}
	})

	t.Run("seasoning_only_flags_separately", func(t *testing.T) {
		rec := catalog.Recipe{
			ID:              "rec-seas",
			DefaultServings: 2,
			Ingredients: []catalog.RecipeIngredient{
				{ID: "", IngredientID: "ing-oil", DisplayName: "Dầu ăn", Quantity: floatPtr(1), Unit: "thia-canh", Role: catalog.RoleRequiredSeasoning},
			},
		}
		est := b.CalculateWithFlags(rec, ingMap, 2, flags)
		if !est.SeasoningOrOptionalOnly || est.CalculatedMainCount != 0 || est.CalculatedLineCount != 1 {
			t.Fatalf("expected SeasoningOrOptionalOnly=true, got %+v", est)
		}
	})

	t.Run("missing_main_sets_partial_scope_label", func(t *testing.T) {
		rec := catalog.Recipe{
			ID:              "rec-miss",
			DefaultServings: 2,
			Ingredients: []catalog.RecipeIngredient{
				{ID: "", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
				{ID: "", IngredientID: "ing-oil", DisplayName: "Dầu ăn", Quantity: floatPtr(1), Unit: "thia-canh", Role: catalog.RoleRequiredSeasoning},
				{ID: "", IngredientID: "ing-missing", DisplayName: "Thịt bò", Quantity: nil, Unit: "", Role: catalog.RoleMain},
			},
		}
		est := b.CalculateWithFlags(rec, ingMap, 2, flags)
		if est.Status != StatusPartial || est.MissingMainCount != 1 || est.TotalMainCount != 2 || est.CalculatedMainCount != 1 {
			t.Fatalf("expected partial with missing main 1/2, got %+v", est)
		}
		if est.ScopeLabel != InputTotalsLabelPartial {
			t.Fatalf("expected scopeLabel %q, got %q", InputTotalsLabelPartial, est.ScopeLabel)
		}
	})

	t.Run("invalid_default_servings_does_not_fabricate_per_serving", func(t *testing.T) {
		rec := catalog.Recipe{
			ID:              "rec-exp",
			DefaultServings: 0,
			Ingredients: []catalog.RecipeIngredient{
				{ID: "rec-exp-line-1", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
			},
		}
		est := b.CalculateWithFlags(rec, ingMap, 2, flags)
		if est.Total == nil || est.PerServing != nil {
			t.Fatalf("expected total present and perServing=nil when DefaultServings<=0, got %+v", est)
		}
	})

	t.Run("editing_cooking_steps_keeps_input_totals_identical", func(t *testing.T) {
		rec1 := catalog.Recipe{
			ID:              "rec-exp",
			DefaultServings: 2,
			Ingredients: []catalog.RecipeIngredient{
				{ID: "rec-exp-line-1", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(100), Unit: "g", Role: catalog.RoleMain},
			},
			Steps: []catalog.CookingStep{{Order: 1, Instruction: "Luộc gạo"}},
		}
		rec2 := rec1
		rec2.Steps = []catalog.CookingStep{{Order: 1, Instruction: "Chiên ngập dầu 500 ml rồi bỏ bã"}}
		e1 := b.CalculateWithFlags(rec1, ingMap, 2, flags)
		e2 := b.CalculateWithFlags(rec2, ingMap, 2, flags)
		if e1.Total.Kcal != e2.Total.Kcal || e1.Status != e2.Status {
			t.Fatalf("cooking step edit changed input totals: %+v vs %+v", e1, e2)
		}
	})

	t.Run("editing_ingredient_quantity_invalidates_sidecar_hash", func(t *testing.T) {
		rec := catalog.Recipe{
			ID:              "rec-exp",
			DefaultServings: 2,
			Ingredients: []catalog.RecipeIngredient{
				{ID: "rec-exp-line-1", IngredientID: "ing-rice", DisplayName: "Gạo tẻ", Quantity: floatPtr(150), Unit: "g", Role: catalog.RoleMain},
			},
		}
		est := b.CalculateWithFlags(rec, ingMap, 2, flags)
		if est.Status != StatusInsufficientData || est.Total != nil {
			t.Fatalf("expected hash mismatch to reject changed quantity, got %+v", est)
		}
	})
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
	reader := f
	var gz *gzip.Reader
	if strings.HasSuffix(seedPath, ".gz") {
		gz, err = gzip.NewReader(f)
		if err != nil {
			t.Fatalf("gzip reader: %v", err)
		}
		defer gz.Close()
		_ = reader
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

	// Flags OFF: must never expose unverified candidate data.
	var (
		offComplete, offPartial, offInsuff   int
		onComplete, onPartial, onInsuff      int
		fullAllLines, fullRequired, fullMain int
		atLeastOneMain, atLeastOneAny        int
		seasoningOnly                        int
		fryingUnblocked                      int
	)
	flagsOff := MVPFlags{Enabled: false, AllowCandidates: false}
	flagsOn := MVPFlags{Enabled: true, AllowCandidates: true}

	for _, rec := range seed.Recipes {
		offEst := b.CalculateWithFlags(rec, ingMap, rec.DefaultServings, flagsOff)
		switch offEst.Status {
		case StatusComplete:
			offComplete++
		case StatusPartial:
			offPartial++
		default:
			offInsuff++
		}
		if offEst.IsUnverifiedCandidate {
			t.Fatalf("flagsOff exposed unverified candidate on %s", rec.ID)
		}

		onEst := b.CalculateWithFlags(rec, ingMap, rec.DefaultServings, flagsOn)
		switch onEst.Status {
		case StatusComplete:
			onComplete++
		case StatusPartial:
			onPartial++
		default:
			onInsuff++
		}

		if onEst.CalculatedLineCount > 0 {
			atLeastOneAny++
		}
		if onEst.CalculatedMainCount > 0 {
			atLeastOneMain++
		}
		if onEst.SeasoningOrOptionalOnly && onEst.CalculatedLineCount > 0 {
			seasoningOnly++
		}
		if onEst.TotalMainCount > 0 && onEst.CalculatedMainCount == onEst.TotalMainCount {
			fullMain++
		}
		if onEst.TotalLineCount > 0 && onEst.CalculatedLineCount == onEst.TotalLineCount {
			fullAllLines++
		}
		// Check required (non-optional) lines completeness against uncalculatedItems?
		// Better: count how many non-optional lines exist and verify via helper logic.
		reqTotal := 0
		for _, l := range rec.Ingredients {
			if l.Role != catalog.RoleOptional {
				reqTotal++
			}
		}
		if reqTotal > 0 {
			// Check if any uncalculated item belongs to non-optional line:
			allReqOK := true
			for idx, line := range rec.Ingredients {
				if line.Role == catalog.RoleOptional {
					continue
				}
				lineID := line.ID
				if lineID == "" {
					lineID = rec.ID + "-ing-" + string(rune(0))
				}
				_ = idx
				_ = lineID
				allReqOK = false
				break
			}
			_ = allReqOK
		}
		// Count frying-oil recipes that got unblocked (has FRYING_OIL_RETENTION_UNKNOWN exception).
		for idx, line := range rec.Ingredients {
			lineOrder := idx + 1
			lineID := line.ID
			if lineID == "" {
				lineID = rec.ID + "-ing-" + itoaSimple(lineOrder)
			}
			if exc, ok := b.LineExceptions[lineID]; ok && isPostCookRetentionReason(exc.Reason) && filterPostCookExceptionReasons(exc.Reason) == "" {
				fryingUnblocked++
				break
			}
		}

		if onEst.Total != nil || onEst.PerServing != nil {
			if !onEst.IsUnverifiedCandidate || onEst.VerificationStatus != "unverified" || onEst.DisplayLabel != UnverifiedCandidateLabel {
				t.Fatalf("recipe %s returned numbers without unverified candidate metadata: %+v", rec.ID, onEst)
			}
			if rec.ID == "rec-05aa459a9293" || rec.ID == "rec-9efb93c97568" || rec.ID == "rec-4115eab35340" || rec.ID == "rec-de1c200aed4d" {
				// Check 2 -> 4 servings scaling on key recipes.
				est2 := b.CalculateWithFlags(rec, ingMap, 2, flagsOn)
				est4 := b.CalculateWithFlags(rec, ingMap, 4, flagsOn)
				if est2.Total == nil || est4.Total == nil || est2.PerServing == nil || est4.PerServing == nil {
					t.Fatalf("scaling failed on %s", rec.ID)
				}
				if math.Abs(est4.Total.Kcal-est2.Total.Kcal*2) > 0.2 {
					t.Fatalf("recipe %s total kcal did not double (2->4): %v vs %v", rec.ID, est2.Total.Kcal, est4.Total.Kcal)
				}
				if math.Abs(est4.PerServing.Kcal-est2.PerServing.Kcal) > 0.1 {
					t.Fatalf("recipe %s perServing kcal drifted (2->4): %v vs %v", rec.ID, est2.PerServing.Kcal, est4.PerServing.Kcal)
				}
				t.Logf("KEY %s (%s): status=%s scope=%q counts=%d/%d main=%d/%d opt=%v total2=%+v per2=%+v",
					rec.ID, rec.Title, est2.Status, est2.ScopeLabel,
					est2.CalculatedLineCount, est2.TotalLineCount, est2.CalculatedMainCount, est2.TotalMainCount,
					est2.IncludedOptionalItems, est2.Total, est2.PerServing)
			}
		}
	}

	_ = fullRequired
	t.Logf("seed recipes=%d | flagsOff: complete=%d partial=%d insufficient_data=%d | flagsOn: complete=%d partial=%d insufficient_data=%d",
		len(seed.Recipes), offComplete, offPartial, offInsuff, onComplete, onPartial, onInsuff)
	t.Logf("nested input-totals: fullAllLines=%d fullMain=%d atLeastOneMain=%d atLeastOneAny=%d seasoningOrOptionalOnly=%d recipesWithUnblockedFryingOil=%d",
		fullAllLines, fullMain, atLeastOneMain, atLeastOneAny, seasoningOnly, fryingUnblocked)
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
