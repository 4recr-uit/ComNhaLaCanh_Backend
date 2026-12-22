package catalog

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

type evalDataset struct {
	Version     string      `json:"version"`
	Description string      `json:"description"`
	Queries     []evalQuery `json:"queries"`
}

type evalQuery struct {
	ID            string     `json:"id"`
	Group         string     `json:"group"`
	Query         string     `json:"query"`
	Scope         string     `json:"scope"`
	ExpectedScope string     `json:"expectedScope"`
	ExpectedTop   string     `json:"expectedTop"`
	Relevant      []string   `json:"relevant"`
	Forbidden     []string   `json:"forbidden"`
	BeforePairs   [][]string `json:"beforePairs"`
	ExpectEmpty   bool       `json:"expectEmpty"`
}

func TestSearchEvaluationSuite(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "search_eval_v1.json"))
	if err != nil {
		t.Fatalf("read eval dataset: %v", err)
	}
	var eval evalDataset
	if err := json.Unmarshal(raw, &eval); err != nil {
		t.Fatalf("parse eval dataset: %v", err)
	}
	// Also append an NFD Unicode decomposition variant dynamically from NFC.
	eval.Queries = append(eval.Queries, evalQuery{
		ID:            "norm-nfd",
		Group:         "G_normalization",
		Query:         norm.NFD.String("thịt kho"),
		Scope:         "auto",
		ExpectedScope: "title",
		ExpectedTop:   "thit-kho",
		Relevant:      []string{"thit-kho", "thit-kho-trung", "thit-kho-tau", "thit-kho-tieu", "thit-kho-chua-ngot", "thit-kho-gung", "thit-kho-sa-ot", "thit-kho-mang", "thit-kho-cu-cai", "thit-ba-chi-kho-trung", "thit-bam-kho-quet", "thit-ga-kho-gung"},
		Forbidden:     []string{"ga-kho-me", "ca-ri-bo", "bo-xao-bo-toi", "thit-bo-kho"},
	})

	store, err := NewMemoryStore(buildSearchFixtureDataset())
	if err != nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	ctx := context.Background()

	var (
		p5Hits, p5Denom, p5Queries, p5Full5        int
		p5FixedHits, p5FixedDenom, p5FixedCount    int
		p5FixedMacroSum                            float64
		p10Hits, p10Denom, p10Queries, p10Full     int
		p10FixedHits, p10FixedDenom, p10FixedCount int
		p10FixedMacroSum                           float64
		p5SmallCount                               int
		top1Hits, top1Total                        int
		mrrSum                                     float64
		recall10Sum                                float64
		recall10Queries                            int
		negTotal, negFalsePos                      int
		unexpectedEmpty                            int
		positiveTotal                              int
		failed                                     []string
		distinctIntents                            = make(map[string]struct{})
		groupStats                                 = make(map[string]*struct{ total, failed int })
	)

	for _, q := range eval.Queries {
		intentKey := strings.ToLower(strings.Join(strings.Fields(norm.NFC.String(q.Query)), " ")) + "|" + q.Scope
		distinctIntents[intentKey] = struct{}{}
		gs := groupStats[q.Group]
		if gs == nil {
			gs = &struct{ total, failed int }{}
			groupStats[q.Group] = gs
		}
		gs.total++

		page, err := store.ListRecipes(ctx, RecipeFilter{Query: q.Query, Scope: q.Scope, Sort: "editorial", PageSize: 50})
		if err != nil {
			t.Fatalf("query %s (%q): %v", q.ID, q.Query, err)
		}
		gotIDs := idsOf(page)
		pos := make(map[string]int, len(gotIDs))
		for i, id := range gotIDs {
			pos[id] = i
		}

		if q.ExpectEmpty {
			negTotal++
			if page.Total != 0 || len(gotIDs) != 0 || page.MatchedScope != "" {
				negFalsePos++
				gs.failed++
				failed = append(failed, q.ID)
				t.Errorf("[%s] %q: expected empty, got scope=%q items=%v", q.ID, q.Query, page.MatchedScope, gotIDs)
			}
			continue
		}

		positiveTotal++
		if page.Total == 0 {
			unexpectedEmpty++
			gs.failed++
			failed = append(failed, q.ID)
			t.Errorf("[%s] %q: unexpectedly returned 0 items", q.ID, q.Query)
			continue
		}
		queryFailed := false
		if q.ExpectedScope != "" && page.MatchedScope != q.ExpectedScope {
			queryFailed = true
			t.Errorf("[%s] %q: matchedScope=%q, want %q", q.ID, q.Query, page.MatchedScope, q.ExpectedScope)
		}
		if q.ExpectedTop != "" {
			top1Total++
			if len(gotIDs) > 0 && gotIDs[0] == q.ExpectedTop {
				top1Hits++
			} else {
				queryFailed = true
				t.Errorf("[%s] %q: expected top=%q, got %v", q.ID, q.Query, q.ExpectedTop, gotIDs)
			}
			if idx, ok := pos[q.ExpectedTop]; ok {
				mrrSum += 1.0 / float64(idx+1)
			}
		}
		for _, bad := range q.Forbidden {
			if _, found := pos[bad]; found {
				queryFailed = true
				t.Errorf("[%s] %q: forbidden %q appeared in %v", q.ID, q.Query, bad, gotIDs)
			}
		}
		for _, pair := range q.BeforePairs {
			if len(pair) != 2 {
				continue
			}
			pa, oka := pos[pair[0]]
			pb, okb := pos[pair[1]]
			if oka && okb && pa >= pb {
				queryFailed = true
				t.Errorf("[%s] %q: expected %q (pos %d) before %q (pos %d)", q.ID, q.Query, pair[0], pa, pair[1], pb)
			}
		}

		if len(q.Relevant) > 0 {
			relSet := make(map[string]bool, len(q.Relevant))
			for _, id := range q.Relevant {
				relSet[id] = true
			}
			p5Queries++
			lim5 := min(5, len(gotIDs))
			hits5 := 0
			for i := 0; i < lim5; i++ {
				p5Denom++
				if relSet[gotIDs[i]] {
					p5Hits++
					hits5++
				}
			}
			if len(q.Relevant) >= 5 {
				p5Full5++
				p5FixedCount++
				p5FixedHits += hits5
				p5FixedDenom += 5
				p5FixedMacroSum += float64(hits5) / 5.0
			} else {
				p5SmallCount++
			}

			p10Queries++
			lim10 := min(10, len(gotIDs))
			relIn10 := 0
			for i := 0; i < lim10; i++ {
				p10Denom++
				if relSet[gotIDs[i]] {
					p10Hits++
					relIn10++
				}
			}
			if len(q.Relevant) >= 10 {
				p10Full++
				p10FixedCount++
				p10FixedHits += relIn10
				p10FixedDenom += 10
				p10FixedMacroSum += float64(relIn10) / 10.0
			}
			recall10Sum += float64(relIn10) / float64(len(q.Relevant))
			recall10Queries++
		}
		if queryFailed {
			gs.failed++
			failed = append(failed, q.ID)
		}
	}

	p5 := float64(p5Hits) / float64(max(p5Denom, 1))
	p5FixedMicro := float64(p5FixedHits) / float64(max(p5FixedDenom, 1))
	p5FixedMacro := p5FixedMacroSum / float64(max(p5FixedCount, 1))
	p10 := float64(p10Hits) / float64(max(p10Denom, 1))
	p10FixedMicro := float64(p10FixedHits) / float64(max(p10FixedDenom, 1))
	p10FixedMacro := p10FixedMacroSum / float64(max(p10FixedCount, 1))
	top1Acc := float64(top1Hits) / float64(max(top1Total, 1))
	mrr := mrrSum / float64(max(top1Total, 1))
	recall10 := recall10Sum / float64(max(recall10Queries, 1))
	fpRate := float64(negFalsePos) / float64(max(negTotal, 1))
	emptyRate := float64(unexpectedEmpty) / float64(max(positiveTotal, 1))

	t.Logf("EVAL SUMMARY: total=%d distinctIntents=%d positive=%d negative=%d failed=%d %v", len(eval.Queries), len(distinctIntents), positiveTotal, negTotal, len(failed), failed)
	t.Logf("Standard Precision@5 (fixed denom=5, >=5 relevant): micro=%.4f (%d/%d) macro=%.4f across %d queries (%d queries had <5 relevant)", p5FixedMicro, p5FixedHits, p5FixedDenom, p5FixedMacro, p5FixedCount, p5SmallCount)
	t.Logf("Standard Precision@10 (fixed denom=10, >=10 relevant): micro=%.4f (%d/%d) macro=%.4f across %d queries", p10FixedMicro, p10FixedHits, p10FixedDenom, p10FixedMacro, p10FixedCount)
	t.Logf("All-query truncated Precision@5=%.4f (%d/%d across %d queries) Precision@10=%.4f (%d/%d across %d queries)", p5, p5Hits, p5Denom, p5Queries, p10, p10Hits, p10Denom, p10Queries)
	t.Logf("Top-1 Accuracy=%.4f (%d/%d) MRR=%.4f", top1Acc, top1Hits, top1Total, mrr)
	t.Logf("Recall@10=%.4f (across %d queries)", recall10, recall10Queries)
	t.Logf("Negative False Positive Rate=%.4f (%d/%d)", fpRate, negFalsePos, negTotal)
	t.Logf("Unexpected Empty Rate=%.4f (%d/%d)", emptyRate, unexpectedEmpty, positiveTotal)
	for g, st := range groupStats {
		t.Logf("GROUP %-22s total=%2d passed=%2d failed=%2d", g, st.total, st.total-st.failed, st.failed)
	}

	if p5 < 0.90 {
		t.Fatalf("Precision@5 = %.4f < 0.90", p5)
	}
	if p5FixedCount > 0 && p5FixedMicro < 0.90 {
		t.Fatalf("Fixed-denominator Precision@5 = %.4f < 0.90", p5FixedMicro)
	}
	if negFalsePos > 0 {
		t.Fatalf("Negative false positives = %d", negFalsePos)
	}
	if unexpectedEmpty > 0 {
		t.Fatalf("Unexpected empty results = %d", unexpectedEmpty)
	}
}
