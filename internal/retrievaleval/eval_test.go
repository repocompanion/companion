package retrievaleval

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/repocompanion/companion/internal/config"
	"github.com/repocompanion/companion/internal/guidance"
	"github.com/repocompanion/companion/internal/search"
	"github.com/repocompanion/companion/internal/store"
)

func fixture(t *testing.T) ([]*store.Doc, []Query) {
	t.Helper()
	docs, err := LoadStore(filepath.Join("testdata", "store"))
	if err != nil {
		t.Fatalf("load fixture store: %v", err)
	}
	queries, err := LoadQueries(filepath.Join("testdata", "golden.json"))
	if err != nil {
		t.Fatalf("load golden queries: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("fixture store has no docs")
	}
	byPath := map[string]bool{}
	for _, d := range docs {
		byPath[d.Path] = true
	}
	for _, q := range queries {
		for _, p := range q.Expected {
			if !byPath[p] {
				t.Errorf("query %q expects missing path %q", q.ID, p)
			}
		}
	}
	return docs, queries
}

func TestEvaluateMetrics(t *testing.T) {
	docs := []*store.Doc{
		{Path: "a.md"}, {Path: "b.md"}, {Path: "x.md"}, {Path: "y.md"},
	}
	queries := []Query{
		{ID: "first", Query: "q", Expected: []string{"a.md", "b.md"}},
		{ID: "second", Query: "q", Expected: []string{"c.md"}},
		{ID: "miss", Query: "q", Expected: []string{"z.md"}},
	}
	ranked := map[string][]string{
		"first":  {"x.md", "a.md", "b.md"},
		"second": {"x.md", "y.md", "x.md", "x.md", "x.md", "c.md"},
		"miss":   {"x.md"},
	}
	m, err := Evaluate(docs, queries, func(_ []*store.Doc, q Query) ([]string, error) {
		return ranked[q.ID], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if m.Queries != 3 {
		t.Fatalf("queries = %d, want 3", m.Queries)
	}
	// recall@5: first has 2/2 (both in top 5), second 0/1 (c.md at rank 6),
	// miss 0/1. Average = 1/3.
	if want := 1.0 / 3.0; math.Abs(m.RecallAt5-want) > 1e-9 {
		t.Fatalf("recall@5 = %.6f, want %.6f", m.RecallAt5, want)
	}
	// MRR: first rank 2 (1/2), second rank 6 (1/6), miss 0.
	// Average = (1/2 + 1/6) / 3 = 2/9.
	wantMRR := (1.0/2.0 + 1.0/6.0) / 3.0
	if math.Abs(m.MRR-wantMRR) > 1e-9 {
		t.Fatalf("mrr = %.6f, want %.6f", m.MRR, wantMRR)
	}
	if m.Outcomes[1].Rank != 6 {
		t.Fatalf("second rank = %d, want 6", m.Outcomes[1].Rank)
	}
}

func TestRetrievalEvaluation(t *testing.T) {
	docs, queries := fixture(t)
	searchRank := func(docs []*store.Doc, q Query) ([]string, error) {
		hits, err := search.Search(docs, q.Query, len(docs)+1)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(hits))
		for _, h := range hits {
			out = append(out, h.Path)
		}
		return out, nil
	}
	guidanceRank := func(docs []*store.Doc, q Query) ([]string, error) {
		project := q.Project
		if project == "" {
			project = "acme/api"
		}
		team := q.Team
		if team == "" {
			team = "payments"
		}
		ctx := &config.Context{Project: project, Team: team}
		results, err := guidance.LookupDocs(docs, ctx, q.Query, q.Language, 20)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(results))
		for _, r := range results {
			out = append(out, r.Path)
		}
		return out, nil
	}

	sm, err := Evaluate(docs, queries, searchRank)
	if err != nil {
		t.Fatal(err)
	}
	gm, err := Evaluate(docs, queries, guidanceRank)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + sm.Format("search") + gm.Format("guidance"))

	// Quality gates against the golden set. Baseline (before section-level
	// hybrid ranking) measured search recall@5=0.806/MRR=0.778 and guidance
	// recall@5=0.694/MRR=0.622.
	if sm.RecallAt5 < 0.95 || sm.MRR < 0.90 {
		t.Fatalf("search quality regressed: %s", sm.Format("search"))
	}
	if gm.RecallAt5 < 0.95 || gm.MRR < 0.90 {
		t.Fatalf("guidance quality regressed: %s", gm.Format("guidance"))
	}

	// Determinism: the same inputs must produce identical rankings and metrics.
	sm2, err := Evaluate(docs, queries, searchRank)
	if err != nil {
		t.Fatal(err)
	}
	gm2, err := Evaluate(docs, queries, guidanceRank)
	if err != nil {
		t.Fatal(err)
	}
	if sm.RecallAt5 != sm2.RecallAt5 || sm.MRR != sm2.MRR {
		t.Fatalf("search evaluation is not deterministic: %+v vs %+v", sm, sm2)
	}
	if gm.RecallAt5 != gm2.RecallAt5 || gm.MRR != gm2.MRR {
		t.Fatalf("guidance evaluation is not deterministic: %+v vs %+v", gm, gm2)
	}
}
