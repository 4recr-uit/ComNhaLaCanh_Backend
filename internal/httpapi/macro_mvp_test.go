package httpapi

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/chat"
	"comnhalacanh-backend/internal/nutrition"
	"comnhalacanh-backend/internal/recommendation"
)

func TestGetRecipeMacroMVPIntegration(t *testing.T) {
	bundlePath := strings.TrimSpace(os.Getenv("MACRO_RUN014_BUNDLE_FILE"))
	seedPath := strings.TrimSpace(os.Getenv("MACRO_RUN014_SEED_FILE"))
	if bundlePath == "" || seedPath == "" {
		t.Skip("set MACRO_RUN014_BUNDLE_FILE and MACRO_RUN014_SEED_FILE to run GetRecipe MVP integration test")
	}

	bundle, err := nutrition.LoadMVPBundle(bundlePath)
	if err != nil {
		t.Fatalf("LoadMVPBundle: %v", err)
	}

	f, err := os.Open(seedPath)
	if err != nil {
		t.Fatalf("open seed: %v", err)
	}
	defer f.Close()

	var ds catalog.Dataset
	if strings.HasSuffix(seedPath, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			t.Fatalf("gzip reader: %v", err)
		}
		defer gz.Close()
		err = json.NewDecoder(gz).Decode(&ds)
	} else {
		err = json.NewDecoder(f).Decode(&ds)
	}
	if err != nil {
		t.Fatalf("decode seed: %v", err)
	}

	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}

	handler := NewHandler(ServerConfig{
		Store:           store,
		Logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		NutritionBundle: bundle,
		NutritionFlags: nutrition.MVPFlags{
			Enabled:         true,
			AllowCandidates: true,
		},
	})

	fetch := func(path string) recipeDetailDTO {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body.String())
		}
		var detail recipeDetailDTO
		if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		return detail
	}

	// Positive candidate: rec-05aa459a9293 (Sorbet việt quất)
	d2 := fetch("/v1/recipes/rec-05aa459a9293?servings=2")
	d4 := fetch("/v1/recipes/rec-05aa459a9293?servings=4")
	basis := d2.OfflineScaling.NutritionPerServing
	if d4.Nutrition.Total == nil || basis == nil || d4.OfflineScaling.NutritionPerServing == nil || *basis != *d4.OfflineScaling.NutritionPerServing || math.Round(basis.Kcal*40)/10 != d4.Nutrition.Total.Kcal {
		t.Fatal("input-total offline basis must reproduce the four-serving total")
	}
	for _, d := range []recipeDetailDTO{d2, d4} {
		if d.Nutrition.Status != nutrition.StatusComplete {
			t.Fatalf("expected complete for %s servings=%d, got %+v", d.ID, d.SelectedServings, d.Nutrition)
		}
		if !d.Nutrition.IsUnverifiedCandidate || d.Nutrition.VerificationStatus != "unverified" || d.Nutrition.DisplayLabel != nutrition.UnverifiedCandidateLabel {
			t.Fatalf("missing unverified candidate label on %s: %+v", d.ID, d.Nutrition)
		}
		if d.Nutrition.Total == nil || d.Nutrition.PerServing == nil {
			t.Fatalf("missing macro totals on %s: %+v", d.ID, d.Nutrition)
		}
		if d.Nutrition.ScopeLabel != nutrition.InputTotalsLabelComplete {
			t.Fatalf("unexpected scopeLabel on %s: %q", d.ID, d.Nutrition.ScopeLabel)
		}
	}
	if math.Abs(d4.Nutrition.Total.Kcal-d2.Nutrition.Total.Kcal*2) > 0.2 {
		t.Fatalf("total kcal did not double 2->4: %v vs %v", d2.Nutrition.Total.Kcal, d4.Nutrition.Total.Kcal)
	}
	if math.Abs(d4.Nutrition.PerServing.Kcal-d2.Nutrition.PerServing.Kcal) > 0.1 {
		t.Fatalf("perServing kcal drifted 2->4: %v vs %v", d2.Nutrition.PerServing.Kcal, d4.Nutrition.PerServing.Kcal)
	}
	t.Logf("rec-05aa459a9293 servings=2 total=%+v per=%+v counts=%d/%d main=%d/%d", d2.Nutrition.Total, d2.Nutrition.PerServing, d2.Nutrition.CalculatedLineCount, d2.Nutrition.TotalLineCount, d2.Nutrition.CalculatedMainCount, d2.Nutrition.TotalMainCount)
	t.Logf("rec-05aa459a9293 servings=4 total=%+v per=%+v", d4.Nutrition.Total, d4.Nutrition.PerServing)

	// Key input-totals cases from prompt:
	for _, rid := range []string{"rec-9efb93c97568", "rec-4115eab35340", "rec-de1c200aed4d"} {
		d := fetch("/v1/recipes/" + rid)
		if d.Nutrition.Total == nil || d.Nutrition.CalculatedMainCount != d.Nutrition.TotalMainCount {
			t.Fatalf("expected all main lines calculated for %s, got %+v", rid, d.Nutrition)
		}
		t.Logf("%s (%s): status=%s scope=%q counts=%d/%d main=%d/%d opt=%v total=%+v per=%+v uncalc=%v",
			d.ID, d.Title, d.Nutrition.Status, d.Nutrition.ScopeLabel,
			d.Nutrition.CalculatedLineCount, d.Nutrition.TotalLineCount,
			d.Nutrition.CalculatedMainCount, d.Nutrition.TotalMainCount,
			d.Nutrition.IncludedOptionalItems, d.Nutrition.Total, d.Nutrition.PerServing, d.Nutrition.UncalculatedItems)
	}
	almond := fetch("/v1/recipes/rec-de1c200aed4d")
	if len(almond.Nutrition.IncludedOptionalItems) == 0 {
		t.Fatalf("expected optional honey included on rec-de1c200aed4d, got %+v", almond.Nutrition)
	}

	// Verify chat service returns the exact same nutrition numbers as GetRecipe.
	chatSvc := chat.NewService(store, recommendation.NewEngine(store), chat.NewLocalGroundedClient())
	chatSvc.SetNutrition(bundle, nutrition.MVPFlags{Enabled: true, AllowCandidates: true})
	chatResp, err := chatSvc.Reply(context.Background(), chat.Request{
		TurnID:   "parity-1",
		Message:  "Món này bao nhiêu calo?",
		RecipeID: "rec-05aa459a9293",
		Servings: 2,
	})
	if err != nil {
		t.Fatalf("chat.Reply: %v", err)
	}
	if chatResp.Nutrition == nil || chatResp.Nutrition.Total == nil || chatResp.Nutrition.PerServing == nil {
		t.Fatalf("chat response missing nutrition: %+v", chatResp)
	}
	if *chatResp.Nutrition.Total != *d2.Nutrition.Total || *chatResp.Nutrition.PerServing != *d2.Nutrition.PerServing {
		t.Fatalf("chat vs GetRecipe mismatch: chat=%+v/%+v detail=%+v/%+v",
			chatResp.Nutrition.Total, chatResp.Nutrition.PerServing,
			d2.Nutrition.Total, d2.Nutrition.PerServing)
	}

	// Flags OFF must NOT return unverified candidate data.
	handlerOff := NewHandler(ServerConfig{
		Store:           store,
		Logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		NutritionBundle: bundle,
		NutritionFlags:  nutrition.MVPFlags{Enabled: false, AllowCandidates: false},
	})
	reqOff := httptest.NewRequest(http.MethodGet, "/v1/recipes/rec-05aa459a9293?servings=2", nil)
	recOff := httptest.NewRecorder()
	handlerOff.ServeHTTP(recOff, reqOff)
	var detailOff recipeDetailDTO
	if err := json.Unmarshal(recOff.Body.Bytes(), &detailOff); err != nil {
		t.Fatalf("decode off: %v", err)
	}
	if detailOff.Nutrition.IsUnverifiedCandidate || detailOff.Nutrition.Total != nil {
		t.Fatalf("flagsOff leaked candidate data: %+v", detailOff.Nutrition)
	}
}
