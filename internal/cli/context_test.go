package cli

import (
	"context"
	"testing"

	"github.com/spf13/cobra"
)

func TestExecuteContextPropagatesToCommand(t *testing.T) {
	a := &App{}
	root := newRootCommand(a)
	var got context.Context
	root.AddCommand(&cobra.Command{
		Use: "probe",
		RunE: func(cmd *cobra.Command, args []string) error {
			got = a.ctx()
			return nil
		},
	})
	root.SetArgs([]string{"probe"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := root.ExecuteContext(ctx); err != nil {
		t.Fatal(err)
	}
	if got != ctx {
		t.Fatalf("command context = %v, want the ExecuteContext context", got)
	}
}
