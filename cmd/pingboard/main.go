// Command pingboard monitors HTTP endpoints and publishes a status page.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/ziyiyang2000/pingboard/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.New().Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
