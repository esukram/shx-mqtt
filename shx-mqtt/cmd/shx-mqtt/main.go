// Command shx-mqtt connects a SOLARier SHX heating controller to Home Assistant via MQTT.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/homeassistant"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/serial"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx"
)

// optionsPath is where Home Assistant stores the app options.
const optionsPath = "/data/options.json"

// supervisorURL is the address of the Supervisor API inside an app.
const supervisorURL = "http://supervisor"

// version is set at build time through -ldflags.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	slog.Info("starting shx-mqtt", "version", version)
	if err := run(ctx, slog.Default(), optionsPath, supervisorURL); err != nil {
		slog.Error("shx-mqtt failed", "error", err)
		os.Exit(1)
	}
	slog.Info("stopping shx-mqtt")
}

// run reads the controller once and publishes the result until ctx is done.
func run(ctx context.Context, log *slog.Logger, optionsPath, supervisorURL string) error {
	err := connect(ctx, log, optionsPath, supervisorURL)
	if ctx.Err() != nil {
		return nil // stopped, which is not an error
	}
	return err
}

func connect(ctx context.Context, log *slog.Logger, optionsPath, supervisorURL string) error {
	opts, err := readOptions(optionsPath)
	if err != nil {
		return err
	}
	system, err := readSystem(ctx, log, opts)
	if err != nil {
		return err
	}
	broker, err := homeassistant.FindBroker(ctx, supervisorURL, os.Getenv("SUPERVISOR_TOKEN"))
	if err != nil {
		return err
	}
	return homeassistant.Publish(ctx, log, broker, system)
}

// options are the app options in config.yaml, which also defines the defaults.
type options struct {
	Device   string `json:"device"`
	BaudRate string `json:"baud_rate"`
	Parity   string `json:"parity"`
	StopBits string `json:"stop_bits"`
}

func readOptions(optionsPath string) (options, error) {
	var opts options
	data, err := os.ReadFile(optionsPath)
	if err != nil {
		return opts, fmt.Errorf("read options: %w", err)
	}
	if err := json.Unmarshal(data, &opts); err != nil {
		return opts, fmt.Errorf("read options: %w", err)
	}
	if opts.Device == "" {
		return opts, errors.New(`the option "device" is not set`)
	}
	return opts, nil
}

func readSystem(ctx context.Context, log *slog.Logger, opts options) (homeassistant.System, error) {
	var system homeassistant.System
	log.Info("opening the serial port",
		"device", opts.Device, "baud_rate", opts.BaudRate, "parity", opts.Parity, "stop_bits", opts.StopBits)
	port, err := serial.Open(opts.Device, serial.Config{
		BaudRate: opts.BaudRate, Parity: opts.Parity, StopBits: opts.StopBits,
	})
	if err != nil {
		return system, err
	}
	defer func() { _ = port.Close() }()
	// Closing the port ends a running read, so that the app stops at once.
	defer context.AfterFunc(ctx, func() { _ = port.Close() })()

	client, err := shx.Connect(port)
	if err != nil {
		return system, err
	}
	log.Info("connected to the SHX", "firmware", client.FirmwareVersion())

	screen, err := client.MainScreen()
	if err != nil {
		return system, err
	}
	log.Info("main screen", "line1", screen.Line1, "line2", screen.Line2)
	return homeassistant.System{
		Model:    screen.Line1,
		Firmware: client.FirmwareVersion().String(),
		Name:     screen.Line2,
	}, nil
}
