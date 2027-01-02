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
	"path/filepath"
	"sync"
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

// pollIntervals are the values of the option "poll_interval", the time between
// two reads of all ports. They must be longer than a read of all ports and than
// the broker connection may take (see stablePolls).
var pollIntervals = map[string]time.Duration{"15": 15 * time.Second, "30": 30 * time.Second}

// The delay before the next attempt after a failure. It doubles each time.
const (
	minDelay = time.Second
	maxDelay = time.Minute
)

// quietTime is the time before the first telegram of each connection. The
// controller can still wait for the rest of a write that broke off, also if the
// app was started again since then. Together with the first telegram, it could be
// another valid write. So this is about three times as long as one real
// controller waited, see docs/recovery.md.
const quietTime = 10 * time.Second

// version is set at build time through -ldflags.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	slog.Info("starting shx-mqtt", "version", version)
	if err := run(ctx, slog.Default(), optionsPath, supervisorURL, time.Tick, time.After); err != nil {
		slog.Error("shx-mqtt failed", "error", err)
		os.Exit(1)
	}
	slog.Info("stopping shx-mqtt")
}

// run publishes the ports of the controller until ctx is done. It reads them at
// the start and then at each tick of the poll interval. After a failure, it waits
// with after and starts again from the beginning. It also waits with after for the
// quietTime. It fails only if another attempt cannot help or is not safe: the
// options are invalid or the firmware is not supported.
func run(ctx context.Context, log *slog.Logger, optionsPath, supervisorURL string, tick, after func(time.Duration) <-chan time.Time) error {
	opts, err := readOptions(optionsPath)
	if err != nil {
		return err
	}
	interval, ok := pollIntervals[opts.PollInterval]
	if !ok {
		return fmt.Errorf("poll interval %q is not supported", opts.PollInterval)
	}
	log.Info("read the options", "poll_interval", interval, "filter_temperatures", opts.FilterTemperatures)
	ticks := tick(interval)
	delay := minDelay
	stable := func() {
		if delay > minDelay {
			log.Info("the connection is stable again")
		}
		delay = minDelay
	}
	// An attempt can fail before it has read all ports. So the next one must log
	// the rest, but not the same ports again.
	logged := map[string]bool{}
	controls := newControls(log, filepath.Join(filepath.Dir(optionsPath), controlsFile), opts.Controls)
	for {
		err := connect(ctx, log, opts, supervisorURL, logged, controls, ticks, after, stable)
		if ctx.Err() != nil {
			return nil // stopped, which is not an error
		}
		if errors.Is(err, shx.ErrUnsupportedFirmware) || errors.Is(err, serial.ErrUnsupportedConfig) {
			return err
		}
		message := "connection failed, trying again after the delay"
		if errors.Is(err, shx.ErrNoReply) {
			// Wrong options look the same as a controller that is switched off.
			message = "the SHX does not answer, trying again after the delay; check that it is switched on, " +
				"its cable, the option device, and the serial port settings baud_rate, parity and stop_bits"
		}
		log.Warn(message, "error", err, "delay", delay)
		select {
		case <-after(delay):
		case <-ctx.Done():
			return nil
		}
		delay = min(2*delay, maxDelay)
	}
}

// connect opens the port and publishes until ctx is done or something fails. It
// calls stable when the connection has worked for a while. Logged is for
// findPorts. When it returns, the port is closed and the polling has ended.
func connect(ctx context.Context, log *slog.Logger, opts options, supervisorURL string, logged map[string]bool, controls *controls, ticks <-chan time.Time, after func(time.Duration) <-chan time.Time, stable func()) error {
	ctx, stop := context.WithCancelCause(ctx)
	var polling sync.WaitGroup
	defer polling.Wait()
	defer stop(nil)
	conn, err := openPort(log, opts)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	// Closing the port ends a running read, so that the app stops at once.
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	select {
	case <-after(quietTime):
	case <-ctx.Done():
		return ctx.Err()
	}
	client, system, err := readSystem(log, conn)
	if err != nil {
		return err
	}
	ports, named, state, err := findPorts(client, log, opts.labels(), opts.Controls, logged, opts.FilterTemperatures)
	if err != nil {
		return err
	}
	for _, p := range ports {
		system.Entities = append(system.Entities, p.entities...)
	}
	log.Info("found the ports", "entities", len(system.Entities))
	supervisor := homeassistant.Supervisor{
		URL: supervisorURL, Token: os.Getenv("SUPERVISOR_TOKEN"), Socket: os.Getenv("SUPERVISOR_SOCKET"),
	}
	if err := fillLabels(ctx, log, supervisor, named); err != nil {
		// Only the configuration page needs them.
		log.Warn("could not add the names from the SHX to the labels", "error", err)
	}
	broker, err := supervisor.FindBroker(ctx)
	if err != nil {
		return err
	}

	states := make(chan homeassistant.State, 1)
	states <- state
	// A failed poll ends the connection to the broker, so that the values become
	// unavailable.
	controls.restore()
	polling.Go(func() { stop(poll(ctx, log, client, ports, state, controls, ticks, states, stable)) })
	err = homeassistant.Publish(ctx, log, broker, system, states, controls.choose)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

// options are the app options in config.yaml, which also defines the defaults.
type options struct {
	PollInterval       string         `json:"poll_interval"` // in seconds
	FilterTemperatures bool           `json:"filter_temperatures"`
	Labels             []label        `json:"labels"`
	Controls           []string       `json:"controls"` // the ports that the user can control
	Device             string         `json:"device"`
	Serial             serialSettings `json:"serial"`
}

type serialSettings struct {
	BaudRate string `json:"baud_rate"`
	Parity   string `json:"parity"`
	StopBits string `json:"stop_bits"`
}

// labels returns the names of ports that the user has set.
func (o options) labels() map[string]string {
	labels := map[string]string{}
	for _, l := range o.Labels {
		if l.Name != "" {
			labels[l.Port] = l.Name
		}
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

func openPort(log *slog.Logger, opts options) (*connection, error) {
	log.Info("opening the serial port",
		"device", opts.Device, "baud_rate", opts.Serial.BaudRate, "parity", opts.Serial.Parity, "stop_bits", opts.Serial.StopBits)
	file, err := serial.Open(opts.Device, serial.Config(opts.Serial))
	if err != nil {
		return nil, err
	}
	return &connection{file: file}, nil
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
