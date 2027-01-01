package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/serial"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/serial/serialtest"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx/shxtest"
)

func writeOptions(t *testing.T, content string) (path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "options.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func serialOptions(t *testing.T, device string) (path string) {
	t.Helper()
	return writeOptions(t, fmt.Sprintf(`{"device": %q, "baud_rate": "57600", "parity": "none", "stop_bits": "1"}`, device))
}

// logBuffer calls stop when the app has logged the main screen, its last value.
type logBuffer struct {
	bytes.Buffer
	stop func()
}

func (b *logBuffer) Write(line []byte) (int, error) {
	if bytes.Contains(line, []byte("main screen")) {
		b.stop()
	}
	return b.Buffer.Write(line)
}

// runApp runs the app on a simulated serial port with a simulated controller
// until it has read everything. It returns the log without the times and with
// PORT as the device.
func runApp(t *testing.T, replies shxtest.Replies) (log string, err error) {
	t.Helper()
	path, device := serialtest.NewPort(t)
	shxtest.Start(t, device, replies)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	buffer := logBuffer{stop: cancel}
	handler := slog.NewTextHandler(&buffer, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	})
	err = run(ctx, slog.New(handler), serialOptions(t, path))
	return strings.ReplaceAll(buffer.String(), path, "PORT"), err
}

// The whole log is compared, because it must not contain other received data,
// such as the session code.
func TestAppLogsSystem(t *testing.T) {
	log, err := runApp(t, shxtest.Replies{
		Firmware:   []string{shxtest.Firmware130},
		Parameters: []string{shxtest.Parameters("SOLARier VULCANO SHX", "< System  Example  >")},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `level=INFO msg="opening the serial port" device=PORT baud_rate=57600 parity=none stop_bits=1
level=INFO msg="connected to the SHX" firmware=1.30
level=INFO msg="main screen" line1="SOLARier VULCANO SHX" line2="< System  Example  >"
`
	if log != want {
		t.Errorf("got log:\n%s\nwant:\n%s", log, want)
	}
}

// The controller does not answer, and the app is stopped after the first request.
func TestAppStopsDuringRead(t *testing.T) {
	path, device := serialtest.NewPort(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stopped time.Time
	more := make(chan int, 1)
	go func() {
		request := make([]byte, 10)
		_, _ = io.ReadFull(device, request)
		stopped = time.Now()
		cancel()
		n, _ := io.ReadFull(device, request) // ends when the app closes the port
		more <- n
	}()
	if err := run(ctx, slog.New(slog.DiscardHandler), serialOptions(t, path)); err != nil {
		t.Errorf("got %v, want no error", err)
	}
	if n := <-more; n > 0 {
		t.Errorf("the app sent %d bytes after the stop", n)
	}
	if elapsed := time.Since(stopped); elapsed > 500*time.Millisecond {
		t.Errorf("took %v, want an immediate stop", elapsed)
	}
}

// The simulator fails the test if the app sends a second request.
func TestAppStopsOnOtherFirmware(t *testing.T) {
	_, err := runApp(t, shxtest.Replies{Firmware: []string{"\x7f\x7f\x00\x08\x4c\x10\x00\x00\x00\x01\x14\x78"}})
	if err == nil || !strings.Contains(err.Error(), "1.20 is not supported") {
		t.Errorf("got %v, want unsupported firmware", err)
	}
}

func TestReadOptions(t *testing.T) {
	got, err := readOptions(writeOptions(t, `{"device": "/dev/ttyUSB0", "baud_rate": "9600", "parity": "even", "stop_bits": "2"}`))
	if want := (options{"/dev/ttyUSB0", "9600", "even", "2"}); err != nil || got != want {
		t.Errorf("got %v, %v, want %v", got, err, want)
	}
	for _, content := range []string{`{"device": null}`, `{}`, `{`} {
		if _, err := readOptions(writeOptions(t, content)); err == nil {
			t.Errorf("%s: no error", content)
		}
	}
}

// Each invalid value must reach the serial port, which rejects it.
func TestAppUsesSerialOptions(t *testing.T) {
	for want, opts := range map[string]options{
		`baud rate "x"`: {"/missing", "x", "none", "1"},
		`parity "x"`:    {"/missing", "57600", "x", "1"},
		`"x" stop bits`: {"/missing", "57600", "none", "x"},
	} {
		if err := logSystem(t.Context(), slog.New(slog.DiscardHandler), opts); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want error with %s", err, want)
		}
	}
}

// Home Assistant offers the values in config.yaml, so the app must accept them all.
func TestAppSupportsAllValuesInConfig(t *testing.T) {
	config, err := os.ReadFile("../../config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	find := func(pattern string) string {
		match := regexp.MustCompile("(?m)^  " + pattern + "$").FindSubmatch(config)
		if match == nil {
			t.Fatalf("config.yaml has no %s", pattern)
		}
		return string(match[1])
	}
	defaults := serial.Config{
		BaudRate: find(`baud_rate: "(.*)"`), Parity: find(`parity: (\w+)`), StopBits: find(`stop_bits: "(.*)"`),
	}
	if want := (serial.Config{BaudRate: "57600", Parity: "none", StopBits: "1"}); defaults != want {
		t.Errorf("got defaults %v, want %v", defaults, want)
	}
	for option, set := range map[string]func(*serial.Config, string){
		"baud_rate": func(c *serial.Config, v string) { c.BaudRate = v },
		"parity":    func(c *serial.Config, v string) { c.Parity = v },
		"stop_bits": func(c *serial.Config, v string) { c.StopBits = v },
	} {
		for value := range strings.SplitSeq(find(option+`: list\((.*)\)`), "|") {
			c := defaults
			set(&c, value)
			// The values are checked before the port is opened.
			if _, err := serial.Open("/missing", c); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s %s: %v", option, value, err)
			}
		}
	}
}
