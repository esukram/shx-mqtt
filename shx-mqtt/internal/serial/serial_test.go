package serial_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/serial"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/serial/serialtest"
)

var defaults = serial.Config{BaudRate: "57600", Parity: "none", StopBits: "1"}

func open(t *testing.T) (port, device *os.File) {
	t.Helper()
	path, device := serialtest.NewPort(t)
	port, err := serial.Open(path, defaults)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = port.Close() })
	return port, device
}

func setDeadline(t *testing.T, d time.Duration, files ...*os.File) {
	t.Helper()
	for _, f := range files {
		if err := f.SetDeadline(time.Now().Add(d)); err != nil {
			t.Fatal(err)
		}
	}
}

// A pseudo terminal works with any baud rate, so a wrong one is only visible here.
func TestOpenSetsLineParameters(t *testing.T) {
	tests := map[serial.Config]uint32{
		defaults:                unix.B57600,
		{"9600", "none", "1"}:   unix.B9600,
		{"19200", "none", "1"}:  unix.B19200,
		{"38400", "none", "1"}:  unix.B38400,
		{"115200", "none", "2"}: unix.B115200 | unix.CSTOPB,
	}
	for config, want := range tests {
		path, device := serialtest.NewPort(t)
		port, err := serial.Open(path, config)
		if err != nil {
			t.Fatal(config, err)
		}
		got, err := unix.IoctlGetTermios(int(device.Fd()), unix.TCGETS)
		if err != nil {
			t.Fatal(err)
		}
		const line = unix.CBAUD | unix.CSIZE | unix.PARENB | unix.PARODD | unix.CSTOPB | unix.CRTSCTS
		if got.Cflag&line != want|unix.CS8 {
			t.Errorf("%v: got flags %#x, want %#x", config, got.Cflag&line, want|unix.CS8)
		}
		_ = port.Close()
	}
}

// A pseudo terminal does not support parity and ignores it without an error.
func TestOpenFailsWhenDriverIgnoresParameters(t *testing.T) {
	path, _ := serialtest.NewPort(t)
	port, err := serial.Open(path, serial.Config{BaudRate: "57600", Parity: "even", StopBits: "1"})
	if err == nil {
		_ = port.Close()
		t.Error("no error")
	}
}

func TestOpenRejectsInvalidConfig(t *testing.T) {
	path, _ := serialtest.NewPort(t)
	for _, config := range []serial.Config{{}, {"1200", "none", "1"}, {"57600", "mark", "1"}, {"57600", "none", "3"}} {
		if port, err := serial.Open(path, config); err == nil || !strings.Contains(err.Error(), "not supported") {
			_ = port.Close()
			t.Errorf("%v: got %v, want not supported", config, err)
		}
	}
}

func TestPortTransfersAllBytesUnchanged(t *testing.T) {
	port, device := open(t)
	setDeadline(t, 2*time.Second, port, device)
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	for name, pair := range map[string][2]*os.File{"send": {port, device}, "receive": {device, port}} {
		if _, err := pair[0].Write(all); err != nil {
			t.Fatal(name, err)
		}
		got := make([]byte, len(all))
		if _, err := io.ReadFull(pair[1], got); err != nil || string(got) != string(all) {
			t.Errorf("%s: got % x, %v", name, got, err)
		}
	}
}

func TestReadWaitsUntilDeadline(t *testing.T) {
	port, _ := open(t)
	setDeadline(t, 100*time.Millisecond, port)
	start := time.Now()
	_, err := port.Read(make([]byte, 1))
	if !errors.Is(err, os.ErrDeadlineExceeded) || time.Since(start) < 90*time.Millisecond {
		t.Errorf("got %v after %v, want a timeout after 100ms", err, time.Since(start))
	}
}

func TestReadFailsWhenDeviceDisappears(t *testing.T) {
	port, device := open(t)
	setDeadline(t, 2*time.Second, port)
	_ = device.Close()
	if _, err := port.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("got %v, want an immediate error", err)
	}
}

func TestOpenDiscardsOldData(t *testing.T) {
	path, device := serialtest.NewPort(t)
	// Another program has the port open and did not read its data.
	other, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unix.Close(other) }()
	if _, err := io.WriteString(device, "old\n"); err != nil {
		t.Fatal(err)
	}
	fds := []unix.PollFd{{Fd: int32(other), Events: unix.POLLIN}}
	if n, err := unix.Poll(fds, 2000); n != 1 {
		t.Fatal("old data did not arrive", err)
	}

	port, err := serial.Open(path, defaults)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = port.Close() }()
	if _, err := io.WriteString(device, "new"); err != nil {
		t.Fatal(err)
	}
	setDeadline(t, 2*time.Second, port)
	got := make([]byte, 3)
	if _, err := io.ReadFull(port, got); err != nil || string(got) != "new" {
		t.Errorf("got %q, %v, want new", got, err)
	}
}

func TestOpenFails(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	used, _ := serialtest.NewPort(t)
	port, err := serial.Open(used, defaults)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = port.Close() }()
	for name, path := range map[string]string{"missing": file + "x", "not a terminal": file, "in use": used} {
		if port, err := serial.Open(path, defaults); err == nil {
			_ = port.Close()
			t.Errorf("%s: no error", name)
		}
	}
}
