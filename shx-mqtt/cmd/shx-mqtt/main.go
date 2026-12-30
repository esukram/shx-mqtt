// Command shx-mqtt connects a SOLARier SHX heating controller to Home Assistant via MQTT.
package main

import (
	"context"
	"log/slog"
	"os/signal"
	"syscall"
)

// version is set at build time through -ldflags.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	slog.Info("starting shx-mqtt", "version", version)
	<-ctx.Done()
	slog.Info("stopping shx-mqtt")
}
