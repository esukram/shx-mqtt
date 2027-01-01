package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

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

// runApp runs the app on a simulated serial port with a simulated controller
// and returns its log. The app stops directly after it has read everything.
func runApp(t *testing.T, replies shxtest.Replies) (log string, err error) {
	t.Helper()
	path, device := serialtest.NewPort(t)
	shxtest.Start(t, device, replies)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var buffer bytes.Buffer
	err = run(ctx, slog.New(slog.NewTextHandler(&buffer, nil)), writeOptions(t, fmt.Sprintf(`{"device": %q, "baud_rate": "57600", "parity": "none", "stop_bits": "1"}`, path)))
	return buffer.String(), err
}

func TestAppLogsSystem(t *testing.T) {
	log, err := runApp(t, shxtest.Replies{
		Firmware:   []string{shxtest.Firmware130},
		Parameters: []string{shxtest.Parameters("SOLARier VULCANO SHX", "< System  Example  >")},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"baud_rate=57600 parity=none stop_bits=1", "firmware=1.30", `line1="SOLARier VULCANO SHX"`, `line2="< System  Example  >"`} {
		if !strings.Contains(log, want) {
			t.Errorf("log has no %s:\n%s", want, log)
		}
	}
	if strings.Contains(log, shxtest.Secret) {
		t.Errorf("log contains other parameters:\n%s", log)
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
		if err := logSystem(slog.New(slog.DiscardHandler), opts); err == nil || !strings.Contains(err.Error(), want) {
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
