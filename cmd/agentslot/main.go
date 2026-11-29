// Command agentslot is the official AgentSlot CLI for developers and coding agents.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/agentslot-ai/cli/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(cli.Run(ctx, os.Args[1:], cli.DefaultIO()))
}
