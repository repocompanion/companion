// Package retrievaleval provides a deterministic, offline evaluation harness
// for local document retrieval. It loads a fixture docs store and a golden set
// of natural-language tasks with expected document paths, then reports
// recall@5 and mean reciprocal rank (MRR).
package retrievaleval

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/repocompanion/companion/internal/store"
)

// RecallK is the cutoff used for recall@K.
const RecallK = 5

// Query is one golden retrieval task.
type Query struct {
	ID       string   `json:"id"`
	Query    string   `json:"query"`
	Language string   `json:"language,omitempty"`
	Project  string   `json:"project,omitempty"`
	Team     string   `json:"team,omitempty"`
	Expected []string `json:"expected"`
	Notes    string   `json:"notes,omitempty"`
}

// Outcome records the ranking result for one query.
type Outcome struct {
	ID        string   `json:"id"`
	Query     string   `json:"query"`
	Rank      int      `json:"rank"` // 1-based rank of the first expected doc; 0 if absent
	RecallAt5 float64  `json:"recall_at_5"`
	Expected  []string `json:"expected"`
	Retrieved []string `json:"retrieved,omitempty"`
}

// Metrics is the aggregate result for a retriever on a golden query set.
type Metrics struct {
	Queries   int       `json:"queries"`
	RecallAt5 float64   `json:"recall_at_5"`
	MRR       float64   `json:"mrr"`
	Outcomes  []Outcome `json:"outcomes,omitempty"`
}

// RankFunc returns ranked document paths for a query. Order is significant.
type RankFunc func(docs []*store.Doc, q Query) ([]string, error)

// LoadStore walks a fixture docs store.
func LoadStore(root string) ([]*store.Doc, error) {
	return store.WalkDocsAt(root, "")
}

// LoadQueries reads a golden JSON query set.
func LoadQueries(path string) ([]Query, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var queries []Query
	if err := json.Unmarshal(raw, &queries); err != nil {
		return nil, fmt.Errorf("%s: parse golden queries: %w", path, err)
	}
	seen := map[string]bool{}
	for _, q := range queries {
		if strings.TrimSpace(q.ID) == "" {
			return nil, fmt.Errorf("%s: query has no id", path)
		}
		if seen[q.ID] {
			return nil, fmt.Errorf("%s: duplicate query id %q", path, q.ID)
		}
		seen[q.ID] = true
		if strings.TrimSpace(q.Query) == "" {
			return nil, fmt.Errorf("%s: query %q has no text", path, q.ID)
		}
		if len(q.Expected) == 0 {
			return nil, fmt.Errorf("%s: query %q has no expected documents", path, q.ID)
		}
	}
	if len(queries) == 0 {
		return nil, fmt.Errorf("%s: no golden queries", path)
	}
	return queries, nil
}

// Evaluate runs rank for every query and aggregates recall@5 and MRR.
//
// Recall@5 is the average over queries of |expected ∩ top 5| / |expected|.
// MRR is the average of 1/rank for the first expected document in the ranked
// result, and 0 when no expected document appears.
func Evaluate(docs []*store.Doc, queries []Query, rank RankFunc) (Metrics, error) {
	if len(queries) == 0 {
		return Metrics{}, fmt.Errorf("no queries to evaluate")
	}
	var metrics Metrics
	metrics.Queries = len(queries)
	metrics.Outcomes = make([]Outcome, 0, len(queries))
	var recallSum, rrSum float64
	for _, q := range queries {
		ranked, err := rank(docs, q)
		if err != nil {
			return Metrics{}, fmt.Errorf("query %q: %w", q.ID, err)
		}
		out := Score(q, ranked)
		recallSum += out.RecallAt5
		if out.Rank > 0 {
			rrSum += 1 / float64(out.Rank)
		}
		metrics.Outcomes = append(metrics.Outcomes, out)
	}
	metrics.RecallAt5 = recallSum / float64(len(queries))
	metrics.MRR = rrSum / float64(len(queries))
	return metrics, nil
}

// Score computes per-query metrics for ranked document paths.
func Score(q Query, ranked []string) Outcome {
	out := Outcome{
		ID:        q.ID,
		Query:     q.Query,
		Expected:  append([]string(nil), q.Expected...),
		Retrieved: append([]string(nil), ranked...),
	}
	if len(q.Expected) == 0 {
		return out
	}
	expected := map[string]bool{}
	for _, p := range q.Expected {
		expected[p] = true
	}
	first := 0
	for i, p := range ranked {
		if first == 0 && expected[p] && i+1 <= len(ranked) {
			first = i + 1
		}
	}
	out.Rank = first
	limit := RecallK
	if len(ranked) < limit {
		limit = len(ranked)
	}
	found := 0
	for i := 0; i < limit; i++ {
		if expected[ranked[i]] {
			found++
			delete(expected, ranked[i])
		}
	}
	out.RecallAt5 = float64(found) / float64(len(q.Expected))
	return out
}

// Format renders a compact summary plus per-query ranks for reports and tests.
func (m Metrics) Format(name string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: queries=%d recall@5=%.3f mrr=%.3f\n", name, m.Queries, m.RecallAt5, m.MRR)
	for _, o := range m.Outcomes {
		fmt.Fprintf(&b, "  %-32s rank=%-2d recall@5=%.2f\n", o.ID, o.Rank, o.RecallAt5)
	}
	return b.String()
}
