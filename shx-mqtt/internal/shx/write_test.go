package shx_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx/shxtest"
)

// The records of X1.10, a switch that is off, and Y1.5, an output with the
// limits 30 and 80 percent.
const (
	switchAuto = "\x00\x00\x8e\x00\x00\x04\x00\x03\xe8\x00\x00\x00\x00\x00\x00"
	switchOn   = "\x01\x00\x8e\x00\x00\x04\x00\x03\xe8\x00\x00\x00\x00\x00\x00"
	switchOff  = "\x01\x00\x8e\x00\x00\x04\x00\x00\x00\x00\x00\x00\x00\x00\x00"
	outputAuto = "\x00\x00\x8e\x1e\x50\x64\x00\x00\x00\x02\x00\xef\x1e\x00\x00\x00\x00\x0c\x0f\x06\x14"
	outputOn   = "\x01\x00\x8e\x1e\x50\x50\x00\x00\x00\x02\x00\xef\x1e\x00\x00\x00\x00\x0c\x0f\x06\x14"
	outputOff  = "\x01\x00\x8e\x1e\x50\x00\x00\x00\x00\x02\x00\xef\x1e\x00\x00\x00\x00\x0c\x0f\x06\x14"
)

var (
	switchRecord = shxtest.Record{Type: 0x0a, Index: 25}
	outputRecord = shxtest.Record{Type: 0x09, Index: 16}
)

// setMode sets the mode of the terminal that belongs to the record. The
// simulator checks each write, and that there are exactly the expected ones.
func setMode(t *testing.T, record shxtest.Record, mode shx.Mode, entries []string, writes ...string) error {
	t.Helper()
	client, err := shx.Connect(startSimulator(t, shxtest.Replies{
		Firmware: []string{shxtest.Firmware130, shxtest.Firmware130},
		Records:  map[shxtest.Record][]string{record: entries},
		Writes:   writes,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if record == switchRecord {
		return client.SetInput(1, 10, mode)
	}
	return client.SetOutput(1, 5, mode)
}

func TestSetMode(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		record shxtest.Record
		before string
		mode   shx.Mode
		writes []string
	}{
		"switch on":              {switchRecord, switchAuto, shx.On, []string{shxtest.Accept}},
		"switch off":             {switchRecord, switchAuto, shx.Off, []string{shxtest.Accept}},
		"switch from on to off":  {switchRecord, switchOn, shx.Off, []string{shxtest.Accept}},
		"switch to auto":         {switchRecord, switchOff, shx.Auto, []string{shxtest.Accept}},
		"switch is already on":   {switchRecord, switchOn, shx.On, nil},
		"switch is already auto": {switchRecord, switchAuto, shx.Auto, nil},
		"output on":              {outputRecord, outputAuto, shx.On, []string{shxtest.Accept}},
		"output off":             {outputRecord, outputAuto, shx.Off, []string{shxtest.Accept}},
		"output to auto":         {outputRecord, outputOn, shx.Auto, []string{shxtest.Accept}},
		"output with other manual value": {outputRecord,
			"\x01\x00\x8e\x1e\x50\x28" + outputAuto[6:], shx.On, []string{shxtest.Accept}},
		// Otherwise nobody could end a manual mode with a wrong value.
		"damaged manual value to auto": {switchRecord,
			"\x01\x00\x8e\x00\x00\x04\x00\x7f\x7f" + switchAuto[9:], shx.Auto, []string{shxtest.Accept}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := setMode(t, tt.record, tt.mode, []string{tt.before}, tt.writes...); err != nil {
				t.Error(err)
			}
		})
	}
}

// After these errors, the connection still works, so they must be ErrNotSet.
func TestSetModeFails(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		record  shxtest.Record
		entries []string
		mode    shx.Mode
		writes  []string
		want    string
	}{
		"not a switch": {switchRecord, []string{"\x00\x01" + switchAuto[2:]}, shx.On, nil,
			"input record 25: could not set the mode: the input is not a switch"},
		"not a switch to auto": {switchRecord, []string{"\x01\x04" + switchAuto[2:]}, shx.Auto, nil,
			"input record 25: could not set the mode: the input is not a switch"},
		"unknown operating mode": {outputRecord, []string{"\x02" + outputAuto[1:]}, shx.Auto, nil,
			"output record 16: could not set the mode: unknown operating mode 2"},
		"maximum is zero": {outputRecord, []string{"\x00\x00\x8e\x00\x00" + outputAuto[5:]}, shx.On, nil,
			"output record 16: could not set the mode: the maximum of the output is 0 %"},
		"maximum is too high": {outputRecord, []string{"\x00\x00\x8e\x00\x65" + outputAuto[5:]}, shx.On, nil,
			"output record 16: could not set the mode: the maximum of the output is 101 %"},
		"different reads": {switchRecord, []string{switchAuto, "\x00\x00\x8f" + switchAuto[3:]}, shx.On, nil,
			"input record 25: could not set the mode: two reads have different settings"},
		"refused": {outputRecord, []string{outputAuto}, shx.On, []string{shxtest.Refuse},
			"output record 16: could not set the mode: the controller refused the request"},
		"ignored": {switchRecord, []string{switchAuto}, shx.On, []string{shxtest.Ignore},
			"input record 25: could not set the mode: it has other settings after the write"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := setMode(t, tt.record, tt.mode, tt.entries, tt.writes...)
			if !errors.Is(err, shx.ErrNotSet) || err.Error() != tt.want {
				t.Errorf("got %v, want %s", err, tt.want)
			}
		})
	}
}

// Another telegram after a write without an answer could be misunderstood. The
// simulator fails the test if the client sends one.
func TestSetModeWithoutAnswer(t *testing.T) {
	t.Parallel()
	port := startSimulator(t, shxtest.Replies{
		Firmware: []string{shxtest.Firmware130, shxtest.Firmware130},
		Records:  map[shxtest.Record][]string{outputRecord: {outputAuto, outputAuto, shxtest.Unexpected}},
		Writes:   []string{""},
	})
	client, err := shx.Connect(port)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetOutput(1, 5, shx.On); !errors.Is(err, shx.ErrNoReply) || errors.Is(err, shx.ErrNotSet) {
		t.Errorf("got %v, want only %v", err, shx.ErrNoReply)
	}
}

func TestSetModeChecksFirmware(t *testing.T) {
	t.Parallel()
	client, err := shx.Connect(startSimulator(t, shxtest.Replies{
		Firmware: []string{shxtest.Firmware130, "\x7f\x7f\x00\x08\x4c\x10\x00\x00\x00\x01\x14\x78"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetInput(1, 10, shx.On); !errors.Is(err, shx.ErrUnsupportedFirmware) {
		t.Errorf("got %v, want %v", err, shx.ErrUnsupportedFirmware)
	}
}

// The simulator fails the test if the client sends anything.
func TestUnknownModeIsNotSet(t *testing.T) {
	t.Parallel()
	client := connectTo(t, nil)
	for _, mode := range []shx.Mode{-1, 3} {
		want := fmt.Sprintf("output record 16: could not set the mode: unknown mode %d", mode)
		if err := client.SetOutput(1, 5, mode); !errors.Is(err, shx.ErrNotSet) || err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}

// The simulator fails the test if the client sends anything.
func TestMissingTerminalsAreNotSet(t *testing.T) {
	t.Parallel()
	client := connectTo(t, nil)
	for name, err := range map[string]error{
		"X0.17": client.SetInput(0, 17, shx.On),
		"X2.1":  client.SetInput(2, 1, shx.On),
		// The index of the record would be 0 after an overflow.
		"Y4611686018427387904.1": client.SetOutput(1<<62, 1, shx.On),
		"Y0.9":                   client.SetOutput(0, 9, shx.On),
		"Y2.1":                   client.SetOutput(2, 1, shx.On),
	} {
		if err == nil || !strings.Contains(err.Error(), "not safe") {
			t.Errorf("%s: got %v, want an error", name, err)
		}
	}
}
