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
	"time"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/homeassistant"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/serial"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx"
)

// optionsPath is where Home Assistant stores the app options.
const optionsPath = "/data/options.json"

// supervisorURL is the address of the Supervisor API inside an app.
const supervisorURL = "http://supervisor"

// pollInterval is the time between two reads of all ports. A read of all ports
// of two boards takes about 6 seconds.
const pollInterval = 30 * time.Second

// version is set at build time through -ldflags.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	slog.Info("starting shx-mqtt", "version", version)
	if err := run(ctx, slog.Default(), optionsPath, supervisorURL, time.Tick(pollInterval)); err != nil {
		slog.Error("shx-mqtt failed", "error", err)
		os.Exit(1)
	}
	slog.Info("stopping shx-mqtt")
}

// run publishes the ports of the controller until ctx is done, a read fails or
// the firmware is not supported. It reads them at the start and at each tick.
func run(ctx context.Context, log *slog.Logger, optionsPath, supervisorURL string, ticks <-chan time.Time) error {
	err := connect(ctx, log, optionsPath, supervisorURL, ticks)
	if ctx.Err() != nil {
		return nil // stopped, which is not an error
	}
	return err
}

func connect(ctx context.Context, log *slog.Logger, optionsPath, supervisorURL string, ticks <-chan time.Time) error {
	opts, err := readOptions(optionsPath)
	if err != nil {
		return err
	}
	conn, err := openPort(log, opts)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	// Closing the port ends a running read, so that the app stops at once.
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	client, system, err := readSystem(log, conn)
	if err != nil {
		return err
	}
	ports, state, err := findPorts(client, log, opts.labels())
	if err != nil {
		return err
	}
	log.Info("found the ports", "entities", len(ports))
	for _, p := range ports {
		system.Entities = append(system.Entities, p.Entity)
	}
	broker, err := homeassistant.FindBroker(ctx, supervisorURL, os.Getenv("SUPERVISOR_TOKEN"))
	if err != nil {
		return err
	}

	states := make(chan homeassistant.State, 1)
	states <- state
	// A failed poll ends the app, so that the values become unavailable.
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go func() { stop(poll(ctx, client, ports, ticks, states)) }()
	err = homeassistant.Publish(ctx, log, broker, system, states)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

// options are the app options in config.yaml, which also defines the defaults.
type options struct {
	Device   string `json:"device"`
	BaudRate string `json:"baud_rate"`
	Parity   string `json:"parity"`
	StopBits string `json:"stop_bits"`
	Labels   []struct {
		Port string `json:"port"`
		Name string `json:"name"`
	} `json:"labels"`
}

// labels returns the names of ports that the user has set.
func (o options) labels() map[string]string {
	labels := map[string]string{}
	for _, l := range o.Labels {
		labels[l.Port] = l.Name
	}
	return labels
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

func openPort(log *slog.Logger, opts options) (*os.File, error) {
	log.Info("opening the serial port",
		"device", opts.Device, "baud_rate", opts.BaudRate, "parity", opts.Parity, "stop_bits", opts.StopBits)
	return serial.Open(opts.Device, serial.Config{
		BaudRate: opts.BaudRate, Parity: opts.Parity, StopBits: opts.StopBits,
	})
}

func readSystem(log *slog.Logger, conn shx.Port) (*shx.Client, homeassistant.System, error) {
	var system homeassistant.System
	client, err := shx.Connect(conn)
	if err != nil {
		return nil, system, err
	}
	log.Info("connected to the SHX", "firmware", client.FirmwareVersion())

	screen, err := client.MainScreen()
	if err != nil {
		return nil, system, err
	}
	log.Info("main screen", "line1", screen.Line1, "line2", screen.Line2)
	system.Model = screen.Line1
	system.Firmware = client.FirmwareVersion().String()
	system.Name = screen.Line2
	return client, system, nil
}
