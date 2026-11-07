package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := bootstrap.Main(ctx, "worker", os.LookupEnv, os.Stderr)
	stop()
	os.Exit(code)
}
