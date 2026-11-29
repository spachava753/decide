package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/spachava753/decide/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app := cli.DefaultApp()
	os.Exit(app.Run(ctx, os.Args[1:]))
}
