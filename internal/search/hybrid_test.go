package search

import (
	"slices"
	"strings"
	"testing"

	"github.com/repocompanion/companion/internal/store"
)

func TestTokenizeSplitsCamelCasePathsAndStems(t *testing.T) {
	got := Tokenize("deadLetterQueue internal/messaging/consumer_run.go")
	want := []string{"dead", "let", "queu", "internal", "messag", "consum", "run", "go"}
	if !slices.Equal(got, want) {
		t.Fatalf("Tokenize = %v, want %v", got, want)
	}
}

func TestTokenizeNormalizesInflections(t *testing.T) {
	groups := [][]string{
		{"retry", "retries", "retrying", "retried"},
		{"queue", "queues", "queued"},
		{"consume", "consumer", "consumers", "consuming"},
		{"idempotent", "idempotency"},
		{"migration", "migrations"},
		{"dependency", "dependencies"},
		{"deploy", "deployment", "deployments", "deploying"},
		{"handler", "handle", "handlers", "handling"},
	}
	for _, group := range groups {
		var first string
		for i, word := range group {
			got := Tokenize(word)
			if len(got) != 1 {
				t.Fatalf("Tokenize(%q) = %v, want one stem", word, got)
			}
			if i == 0 {
				first = got[0]
				continue
			}
			if got[0] != first {
				t.Errorf("%q stems to %q, want %q (group %v)", word, got[0], first, group)
			}
		}
	}
}

func TestSearchMatchesCamelCaseAndReferenceSymbol(t *testing.T) {
	docs := []*store.Doc{{
		Path: "org/patterns/sqs.md",
		Frontmatter: store.Frontmatter{
			ID: "sqs-consumer", Kind: "pattern", Title: "SQS consumer",
			Status: "approved", Topics: []string{"sqs", "queue"},
			ReferenceImpls: []store.ReferenceImpl{{Repo: "acme/api", Path: "internal/messaging/consumer.go", Symbol: "Consumer.Run"}},
		},
		Body: "# SQS consumer\n\nUse a dead-letter queue.\n",
	}}
	hits, err := Search(docs, "deadLetterQueue ConsumerRun", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Path != "org/patterns/sqs.md" {
		t.Fatalf("hits = %+v", hits)
	}
	if !strings.Contains(hits[0].Why, "refs") {
		t.Fatalf("why = %q, want refs signal", hits[0].Why)
	}
}

func TestSearchSectionChunkingAvoidsLongDocDilution(t *testing.T) {
	long := strings.Builder{}
	long.WriteString("---\nid: long\ntitle: Operations handbook\nstatus: approved\n---\n# Operations handbook\n\n")
	long.WriteString("## Overview\n\n" + strings.Repeat("Routine operational detail for services and databases. ", 40) + "\n")
	long.WriteString("## Trace context propagation\n\n")
	long.WriteString("Propagate W3C trace context across service boundaries.\n\n")
	long.WriteString("## Cleanup\n\n" + strings.Repeat("More unrelated operational notes and checklists. ", 30) + "\n")
	longDoc, err := store.ParseDoc("org/standards/handbook.md", long.String())
	if err != nil {
		t.Fatal(err)
	}
	shortDoc, err := store.ParseDoc("org/patterns/http.md", `---
id: http
kind: pattern
title: HTTP client
status: approved
---
# HTTP client

Propagate trace context headers on outbound calls.
`)
	if err != nil {
		t.Fatal(err)
	}
	hits, err := Search([]*store.Doc{shortDoc, longDoc}, "trace context propagation across services", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) < 2 || hits[0].Path != "org/standards/handbook.md" {
		t.Fatalf("hits = %+v", hits)
	}
	if hits[0].Section != "Trace context propagation" {
		t.Fatalf("section = %q", hits[0].Section)
	}
	if !strings.Contains(hits[0].Why, "headings") {
		t.Fatalf("why = %q, want heading match", hits[0].Why)
	}
}

func TestSearchSectionSnippetAndLineAreFileRelative(t *testing.T) {
	raw := `---
id: deploy
kind: runbook
title: Deploy guide
status: approved
---
# Deploy guide

Intro text.

## Rollback

Redeploy the previous green image tag.
`
	doc, err := store.ParseDoc("projects/acme/api/runbooks/deploy.md", raw)
	if err != nil {
		t.Fatal(err)
	}
	hits, err := Search([]*store.Doc{doc}, "previous green release", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %+v", hits)
	}
	if hits[0].Section != "Rollback" {
		t.Fatalf("section = %q", hits[0].Section)
	}
	if hits[0].Line != 13 {
		t.Fatalf("line = %d, want 13", hits[0].Line)
	}
	if !strings.Contains(hits[0].Snippet, "previous green") {
		t.Fatalf("snippet = %q", hits[0].Snippet)
	}
}

func TestSearchIgnoresHeadingsInsideCodeFences(t *testing.T) {
	body := "# Example\n\n```markdown\n## Not a section\n\nsqs detail\n```\n"
	doc := &store.Doc{Path: "org/patterns/example.md", Frontmatter: store.Frontmatter{Title: "Example", Status: "approved"}, Body: body}
	hits, err := Search([]*store.Doc{doc}, "sqs", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %+v", hits)
	}
	if hits[0].Section != "Example" {
		t.Fatalf("section = %q, want Example (heading inside fence must be content)", hits[0].Section)
	}
}

func TestSearchTrigramFallbackFindsTypo(t *testing.T) {
	docs := []*store.Doc{{
		Path: "org/standards/observability.md",
		Frontmatter: store.Frontmatter{
			ID: "observability", Kind: "standard", Title: "Observability", Status: "approved",
		},
		Body: "# Observability\n\nEmit logs, metrics and traces.\n",
	}}
	hits, err := Search(docs, "observabilty", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %+v", hits)
	}
	if !strings.Contains(hits[0].Why, "fuzzy: observabilty~observability") {
		t.Fatalf("why = %q, want fuzzy match note", hits[0].Why)
	}
	if len(hits[0].MatchedTerms) != 1 || hits[0].MatchedTerms[0] != "observabilty" {
		t.Fatalf("matched terms = %v", hits[0].MatchedTerms)
	}
	// A short unrelated term must not fuzzy-match.
	if unknown, err := Search(docs, "zzzzzz", 5); err != nil || len(unknown) != 0 {
		t.Fatalf("unknown query = %+v, %v", unknown, err)
	}
}

func TestSearchRelatedDocsRerank(t *testing.T) {
	base := &store.Doc{
		Path: "org/patterns/sqs.md",
		Frontmatter: store.Frontmatter{
			ID: "sqs-consumer", Kind: "pattern", Title: "SQS consumer", Status: "approved",
		},
		Body: "# SQS consumer\n\nRetry queue failures.\n",
	}
	neighbor := &store.Doc{
		Path: "projects/acme/api/flows/refund.md",
		Frontmatter: store.Frontmatter{
			ID: "refund-flow", Kind: "flow", Title: "Refund flow", Status: "approved",
		},
		Body: "# Refund flow\n\nRefund queue retry behavior.\n",
	}
	without, err := Search([]*store.Doc{base, neighbor}, "queue retry", 5)
	if err != nil {
		t.Fatal(err)
	}
	linked := *neighbor
	linked.Frontmatter.Related = []string{"sqs-consumer"}
	with, err := Search([]*store.Doc{base, &linked}, "queue retry", 5)
	if err != nil {
		t.Fatal(err)
	}
	scoreWithout := byPath(without)["projects/acme/api/flows/refund.md"]
	scoreWith := byPath(with)["projects/acme/api/flows/refund.md"]
	if scoreWith <= scoreWithout {
		t.Fatalf("related link did not boost score: with=%.2f without=%.2f", scoreWith, scoreWithout)
	}
	refund := findPath(with, "projects/acme/api/flows/refund.md")
	if refund == nil || !strings.Contains(refund.Why, "related: sqs-consumer") {
		t.Fatalf("related why = %+v", refund)
	}
}

func TestSearchMetadataSignals(t *testing.T) {
	approved := &store.Doc{
		Path: "org/patterns/a.md",
		Frontmatter: store.Frontmatter{
			ID: "a", Title: "Approved", Status: "approved",
			Topics: []string{"payments"}, Languages: []string{"go"},
		},
		Body: "Charge handling.",
	}
	deprecated := &store.Doc{
		Path: "org/patterns/b.md",
		Frontmatter: store.Frontmatter{
			ID: "b", Title: "Deprecated", Status: "deprecated",
			Topics: []string{"payments"}, Languages: []string{"go"},
		},
		Body: "Charge handling.",
	}
	hits, err := Search([]*store.Doc{deprecated, approved}, "payments go", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[0].Path != "org/patterns/a.md" {
		t.Fatalf("hits = %+v", hits)
	}
	if !strings.Contains(hits[0].Why, "topics") || !strings.Contains(hits[0].Why, "languages") {
		t.Fatalf("why = %q", hits[0].Why)
	}
	if hits[0].Score <= hits[1].Score {
		t.Fatalf("approved score %.2f <= deprecated score %.2f", hits[0].Score, hits[1].Score)
	}
}

func byPath(results []Result) map[string]float64 {
	out := map[string]float64{}
	for _, r := range results {
		out[r.Path] = r.Score
	}
	return out
}

func findPath(results []Result, path string) *Result {
	for i := range results {
		if results[i].Path == path {
			return &results[i]
		}
	}
	return nil
}
