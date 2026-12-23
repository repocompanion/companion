package gitx

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRunEnforcesOutputLimit(t *testing.T) {
	_, err := run(context.Background(), "", nil, 4, 1024, "version")
	if !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("err = %v, want ErrOutputLimit", err)
	}
	if !strings.Contains(err.Error(), "stdout exceeds 4 bytes") {
		t.Fatalf("error should name the limited stream: %v", err)
	}
	if strings.Contains(err.Error(), "signal: killed") {
		t.Fatalf("output limit should be reported instead of the kill: %v", err)
	}
}

func TestCappedBufferBoundary(t *testing.T) {
	buf := newCappedBuffer("stdout", 5, nil)
	if n, err := buf.Write([]byte("12345")); err != nil || n != 5 {
		t.Fatalf("exact-limit write = %d, %v", n, err)
	}
	if buf.Exceeded() {
		t.Fatal("exact-limit write marked as exceeded")
	}
	if _, err := buf.Write(nil); err != nil {
		t.Fatalf("empty write: %v", err)
	}
	if _, err := buf.Write([]byte("x")); !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("overflow write err = %v, want ErrOutputLimit", err)
	}
	if !buf.Exceeded() {
		t.Fatal("overflow write was not recorded")
	}
	if got := buf.String(); got != "12345" {
		t.Fatalf("buffer = %q, want the first 5 bytes", got)
	}
}
