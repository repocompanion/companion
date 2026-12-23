package guidance

import (
	"strings"
	"testing"

	"github.com/repocompanion/companion/internal/config"
	"github.com/repocompanion/companion/internal/store"
)

func TestLookupDocsIncludesFlowsRunbooksAndProjectDocs(t *testing.T) {
	docs := []*store.Doc{
		{
			Path: "org/patterns/sqs-consumer.md",
			Frontmatter: store.Frontmatter{
				ID: "sqs-consumer", Kind: "pattern", Title: "SQS consumer", Status: "approved",
				Topics: []string{"sqs", "queue"}, Languages: []string{"go"},
			},
			Body: "# SQS consumer\n\nConsume queues with retries.\n",
		},
		{
			Path: "projects/acme/api/flows/refund.md",
			Frontmatter: store.Frontmatter{
				ID: "refund-flow", Kind: "flow", Title: "Refund flow", Status: "approved",
				Topics: []string{"refund", "reversal", "payment"}, Languages: []string{"go"},
			},
			Body: "# Refund flow\n\nHandle a failed refund reversal for a payment.\n",
		},
		{
			Path: "projects/acme/api/runbooks/rollback.md",
			Frontmatter: store.Frontmatter{
				ID: "rollback", Kind: "runbook", Title: "Roll back a deployment", Status: "approved",
				Topics: []string{"deploy", "rollback"}, Languages: []string{"go"},
			},
			Body: "# Roll back a deployment\n\nRedeploy the previous image.\n",
		},
		{
			Path: "projects/acme/api/architecture.md",
			Frontmatter: store.Frontmatter{
				ID: "architecture", Kind: "project-doc", Title: "Payments API architecture", Status: "approved",
				Topics: []string{"architecture", "components"}, Languages: []string{"go"},
			},
			Body: "# Payments API architecture\n\nComponents and dependencies for the service.\n",
		},
	}
	ctx := &config.Context{Project: "acme/api", Team: "payments"}

	cases := []struct {
		task string
		want string
		kind string
	}{
		{task: "refund reversal failed payment", want: "projects/acme/api/flows/refund.md", kind: "flow"},
		{task: "rolling back a bad deployment", want: "projects/acme/api/runbooks/rollback.md", kind: "runbook"},
		{task: "payments api architecture components dependencies", want: "projects/acme/api/architecture.md", kind: "project-doc"},
	}
	for _, tc := range cases {
		results, err := LookupDocs(docs, ctx, tc.task, "go", 5)
		if err != nil {
			t.Fatal(err)
		}
		if len(results) == 0 {
			t.Fatalf("%q: no results", tc.task)
		}
		if results[0].Path != tc.want || results[0].Kind != tc.kind {
			t.Fatalf("%q: first = %s (%s), want %s (%s)", tc.task, results[0].Path, results[0].Kind, tc.want, tc.kind)
		}
		if !strings.Contains(results[0].Why, "guidance:") {
			t.Fatalf("%q: why = %q, want guidance signals", tc.task, results[0].Why)
		}
		if results[0].Snippet == "" || len(results[0].MatchedTerms) == 0 {
			t.Fatalf("%q: missing match metadata: %+v", tc.task, results[0])
		}
	}
}

func TestLookupDocsOmitsUnmatchedAndDeprecatedWhenLiveResultsExist(t *testing.T) {
	docs := []*store.Doc{
		{
			Path: "org/patterns/sqs.md",
			Frontmatter: store.Frontmatter{
				ID: "sqs-consumer", Kind: "pattern", Title: "SQS consumer", Status: "approved",
				Topics: []string{"sqs", "queue"},
			},
			Body: "# SQS consumer\n\nConsume queues.\n",
		},
		{
			Path: "org/standards/unrelated.md",
			Frontmatter: store.Frontmatter{
				ID: "unrelated", Kind: "standard", Title: "Office hours", Status: "approved",
			},
			Body: "# Office hours\n\nWe work from nine to five.\n",
		},
		{
			Path: "org/adr/old.md",
			Frontmatter: store.Frontmatter{
				ID: "old-queue", Kind: "adr", Title: "Old queue", Status: "deprecated",
				Topics: []string{"sqs", "queue"},
			},
			Body: "# Old queue\n\nDeprecated SQS consumer.\n",
		},
	}
	results, err := LookupDocs(docs, &config.Context{Project: "acme/api"}, "sqs queue", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Path != "org/patterns/sqs.md" {
		t.Fatalf("results = %+v", results)
	}
}
