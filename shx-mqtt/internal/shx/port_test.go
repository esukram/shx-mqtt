package shx_test

import (
	"strings"
	"testing"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx/shxtest"
)

// connectTo returns a client for a simulated controller with the records.
func connectTo(t *testing.T, records map[shxtest.Record]string) *shx.Client {
	t.Helper()
	entries := map[shxtest.Record][]string{}
	for record, data := range records {
		entries[record] = []string{data}
	}
	client, err := shx.Connect(startSimulator(t, shxtest.Replies{
		Firmware: []string{shxtest.Firmware130}, Records: entries,
	}))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestInput(t *testing.T) {
	t.Parallel()
	value := func(v float64) *float64 { return &v }
	tests := map[string]struct {
		board, number, index int
		data                 string
		want                 shx.Input
	}{
		"temperature": {0, 1, 0, "\x00\x01\x4c\x00\x00\x0a\x00\x03\xb6\x00\x00\x00\x00\x00\x10",
			shx.Input{NameID: 76, Type: shx.Temperature, Value: value(1.6)}},
		"below zero": {0, 3, 2, "\x00\x01\x01\x00\x00\x14\x00\xff\x61\x00\x00\x00\x00\xff\xe9",
			shx.Input{NameID: 1, Type: shx.Temperature, Value: value(-2.3)}},
		"not connected": {0, 16, 15, "\x00\x01\x00\x00\x00\x04\x00\x00\xc9\x00\x00\x00\x00\x7f\xff",
			shx.Input{Type: shx.Temperature}},
		"no valid value": {1, 9, 24, "\x00\x01\x00\x00\x00\x04\x00\x00\xc9\x00\x00\x00\x00\x80\x00",
			shx.Input{Type: shx.Temperature}},
		"switch": {1, 4, 19, "\x00\x00\x7d\x00\x00\x00\x00\x03\xe8\x00\x00\x00\x00\x03\xe8",
			shx.Input{NameID: 125, Type: shx.Switch, Value: value(100)}},
		"room dial": {1, 1, 16, "\x00\x04\x7b\x00\x00\x00\x00\x00\xc9\x00\x00\x00\x02\xff\xff",
			shx.Input{NameID: 123, Type: shx.RoomDial, Value: value(-0.1), Position: 2}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client := connectTo(t, map[shxtest.Record]string{{Type: 0x0a, Index: tt.index}: tt.data})
			got, err := client.Input(tt.board, tt.number)
			if err != nil {
				t.Fatal(err)
			}
			if (got.Value == nil) != (tt.want.Value == nil) || got.Value != nil && *got.Value != *tt.want.Value {
				t.Errorf("got value %v, want %v", got.Value, tt.want.Value)
			}
			got.Value, tt.want.Value = nil, nil
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestOutput(t *testing.T) {
	t.Parallel()
	client := connectTo(t, map[shxtest.Record]string{
		{Type: 0x09, Index: 0}:  "\x00\x00\x2f\x2d\x64\x64\x00\x00\x00\x02\x00\xef\x1e\x00\x37\x26\x03\x14\x1d\x0c\x1a",
		{Type: 0x09, Index: 19}: "\x00\x00\x7d\x64\x64\x64\x00\x00\x00\x02\x00\xef\x1e\x00\x00\x26\x03\x14\x1d\x0c\x1a",
	})
	for _, tt := range []struct {
		board, number int
		want          shx.Output
	}{
		{0, 1, shx.Output{NameID: 47, Min: 45, Max: 100, Value: 55}},
		{1, 8, shx.Output{NameID: 125, Min: 100, Max: 100, Value: 0}},
	} {
		if got, err := client.Output(tt.board, tt.number); err != nil || got != tt.want {
			t.Errorf("Y%d.%d: got %+v, %v, want %+v", tt.board, tt.number, got, err, tt.want)
		}
	}
}

func TestHasSecondBoard(t *testing.T) {
	t.Parallel()
	for data, want := range map[string]bool{
		"\x01\x00\x01\x00\x00\x00\x00": true,
		"\x00\x00\x01\x00\x00\x00\x00": false,
	} {
		client := connectTo(t, map[shxtest.Record]string{{Type: 0x0f, Index: 1}: data})
		if got, err := client.HasSecondBoard(); err != nil || got != want {
			t.Errorf("% x: got %v, %v, want %v", data, got, err, want)
		}
	}
}

// The simulator fails the test if the client requests any other name.
func TestCustomName(t *testing.T) {
	t.Parallel()
	client := connectTo(t, map[shxtest.Record]string{
		{Type: 0x15, Index: 0}:   "Example\x00old text",
		{Type: 0x15, Index: 149}: "R\xfcckk\xfchlung     ",
	})
	for id, want := range map[byte]string{0: "", 1: "", 100: "", 101: "Example", 250: "Rückkühlung", 251: "", 255: ""} {
		if got, err := client.CustomName(id); err != nil || got != want {
			t.Errorf("ID %d: got %q, %v, want %q", id, got, err, want)
		}
	}
}

// The simulator fails the test if the client sends a request.
func TestMissingTerminalsAreNotRead(t *testing.T) {
	t.Parallel()
	client := connectTo(t, nil)
	for _, terminal := range [][2]int{{-1, 16}, {0, 0}, {0, 17}, {1, 17}, {2, 1}} {
		if _, err := client.Input(terminal[0], terminal[1]); err == nil || !strings.Contains(err.Error(), "not safe") {
			t.Errorf("X%d.%d: got %v, want an error", terminal[0], terminal[1], err)
		}
	}
	for _, terminal := range [][2]int{{-1, 8}, {0, 0}, {0, 9}, {0, 13}, {1, 9}, {2, 1}} {
		if _, err := client.Output(terminal[0], terminal[1]); err == nil || !strings.Contains(err.Error(), "not safe") {
			t.Errorf("Y%d.%d: got %v, want an error", terminal[0], terminal[1], err)
		}
	}
}
