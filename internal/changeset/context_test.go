package changeset

import (
	"context"
	"errors"
	"testing"
)

func TestPendingSyncReturnsCancellation(t *testing.T) {
	m, c := newChangesetFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := Result{Change: c}
	got, err := m.pendingSync(ctx, res, c, "sync fetch", errors.New("fetch failed"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if got.Pending {
		t.Fatal("cancellation should not be reported as a pending publish")
	}
	saved, err := m.State.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range saved.Changes {
		if change.ID == c.ID && (change.NeedsSync || change.Error != "") {
			t.Fatalf("cancellation persisted pending state: %+v", change)
		}
	}
}
