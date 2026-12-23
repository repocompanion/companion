package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"

	"github.com/repocompanion/companion/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	root := cli.NewRootCommand()
	err := root.ExecuteContext(ctx)
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			fmt.Fprintln(os.Stderr, "companion: interrupted")
		} else if !errors.Is(err, cli.ErrPending) {
			fmt.Fprintln(os.Stderr, "companion:", err)
		}
		os.Exit(cli.ExitCode(err))
	}
}
