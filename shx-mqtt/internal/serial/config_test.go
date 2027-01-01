package serial

import (
	"testing"

	"golang.org/x/sys/unix"
)

// Parity needs a real port, so only its flags are tested.
func TestParityFlags(t *testing.T) {
	for parity, want := range map[string]uint32{"none": 0, "even": unix.PARENB, "odd": unix.PARENB | unix.PARODD} {
		got, err := Config{BaudRate: "57600", Parity: parity, StopBits: "1"}.controlFlags()
		if got &= unix.PARENB | unix.PARODD; err != nil || got != want {
			t.Errorf("%s: got %#x, %v, want %#x", parity, got, err, want)
		}
	}
}
