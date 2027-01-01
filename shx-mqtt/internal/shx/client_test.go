package shx_test

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx/shxtest"
)

var parameters = shxtest.Parameters("SOLARier VULCANO SHX", "< System  Example  >")

// connection returns both ends of a buffered in-memory connection.
func connection(t *testing.T) (client, controller *os.File) {
	t.Helper()
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	return os.NewFile(uintptr(fds[0]), "client"), os.NewFile(uintptr(fds[1]), "controller")
}

// startSimulator returns a port that is connected to a simulated controller.
func startSimulator(t *testing.T, replies shxtest.Replies) *os.File {
	t.Helper()
	port, controller := connection(t)
	shxtest.Start(t, controller, replies)
	t.Cleanup(func() { _ = port.Close() })
	return port
}

func corrupt(reply string) string {
	return reply[:len(reply)-1] + string([]byte{reply[len(reply)-1] + 1})
}

func TestRead(t *testing.T) {
	t.Parallel()
	bootLog := "\x7f\x7f\x00\x08\x75\x4c\x00\x00\x00ok\xa2"
	tests := map[string]shxtest.Replies{
		"normal":         {Firmware: []string{shxtest.Firmware130}, Parameters: []string{parameters}},
		"noise":          {Firmware: []string{"\x00\x7f" + bootLog + shxtest.Firmware130}, Parameters: []string{"\xff\x7f\x7f" + parameters}},
		"no first reply": {Firmware: []string{"", shxtest.Firmware130}, Parameters: []string{"", "", parameters}},
		"late reply":     {Firmware: []string{"", shxtest.Firmware130}, Parameters: []string{shxtest.Firmware130 + parameters}},
	}
	for name, replies := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, err := shx.Connect(startSimulator(t, replies))
			if err != nil {
				t.Fatal(err)
			}
			if got := client.FirmwareVersion().String(); got != "1.30" {
				t.Errorf("got firmware %s, want 1.30", got)
			}
			got, err := client.MainScreen()
			if err != nil {
				t.Fatal(err)
			}
			if want := (shx.MainScreen{Line1: "SOLARier VULCANO SHX", Line2: "< System  Example  >"}); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// The simulator also checks that no further request follows the failure.
func TestConnectFails(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		replies []string
		want    string
	}{
		"other firmware": {[]string{"\x7f\x7f\x00\x08\x4c\x10\x00\x00\x00\x01\x14\x78"}, "firmware version 1.20 is not supported"},
		"refusal":        {[]string{"\x7f\x7f\x00\x07\x00\x10\x00\x00\x00\xff\x15"}, "refused"},
		"silence":        {[]string{"", "", ""}, "no valid reply (0 bytes received) after 3 attempts"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, err := shx.Connect(startSimulator(t, shxtest.Replies{Firmware: tt.replies}))
			if client != nil || err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, %v, want error with %q", client, err, tt.want)
			}
		})
	}
}

// The whole error is compared, because it must not contain received data.
func TestMainScreenFails(t *testing.T) {
	t.Parallel()
	bad := corrupt(parameters)
	client, err := shx.Connect(startSimulator(t, shxtest.Replies{
		Firmware: []string{shxtest.Firmware130}, Parameters: []string{bad, bad, bad},
	}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.MainScreen()
	want := "read general parameters: no valid reply (212 bytes received) after 3 attempts"
	if err == nil || err.Error() != want {
		t.Errorf("got error %v, want %s", err, want)
	}
}

// A noisy line must not extend the time limit.
func TestConnectTimesOutDespiteNoise(t *testing.T) {
	t.Parallel()
	port, controller := connection(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, err := io.WriteString(controller, "\x7f"); err != nil {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	start := time.Now()
	_, err := shx.Connect(port)
	if err == nil || !strings.Contains(err.Error(), "no valid reply") {
		t.Errorf("got %v, want no valid reply", err)
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Errorf("took %v", elapsed)
	}
	_ = port.Close()
	<-done
	_ = controller.Close()
}

func TestConnectStopsWhenConnectionIsLost(t *testing.T) {
	t.Parallel()
	port, controller := connection(t)
	t.Cleanup(func() { _ = port.Close() })
	go func() {
		_, _ = io.ReadFull(controller, make([]byte, 10))
		_ = controller.Close()
	}()
	start := time.Now()
	_, err := shx.Connect(port)
	if err == nil || !strings.Contains(err.Error(), "receive: EOF") {
		t.Errorf("got %v, want EOF", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("took %v, want no further attempt", elapsed)
	}
}

// failingWriter is a port that accepts only a part of each telegram.
type failingWriter struct {
	shx.Port
	writes int
}

func (*failingWriter) SetDeadline(time.Time) error { return nil }

func (w *failingWriter) Write([]byte) (int, error) {
	w.writes++
	return 4, os.ErrDeadlineExceeded
}

// Another telegram behind an incomplete one could be misunderstood.
func TestIncompleteWriteIsNotRepeated(t *testing.T) {
	port := &failingWriter{}
	if _, err := shx.Connect(port); err == nil || port.writes != 1 {
		t.Errorf("got error %v after %d writes, want an error after 1", err, port.writes)
	}
}
