package shx

import (
	"strings"
	"testing"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx/shxtest"
)

const (
	firmwareReply   = "\x7f\x7f\x00\x08\x4c\x10\x00\x00\x00\x01\x1e\x82"
	firmwareRefusal = "\x7f\x7f\x00\x07\x00\x10\x00\x00\x00\xff\x15"
)

// The controller must only ever see reads of the first instance of a record.
func TestRequestsAreValidReads(t *testing.T) {
	for _, r := range []request{readFirmwareVersion, readGeneralParameters} {
		header, sum := r.telegram[:len(r.telegram)-1], r.telegram[len(r.telegram)-1]
		if !strings.HasPrefix(header, "\x7f\x7f\x00\x06\x4c") || !strings.HasSuffix(header, "\x00\x00\x00") || len(header) != headerSize {
			t.Errorf("%s: % x is not a read of instance 0", r.name, r.telegram)
		}
		if got := checksum([]byte(header)); got != sum {
			t.Errorf("%s: checksum %#x, want %#x", r.name, sum, got)
		}
	}
}

func TestFindReply(t *testing.T) {
	badChecksum := firmwareReply[:len(firmwareReply)-1] + "\x83"
	tests := map[string]struct {
		received string
		found    bool
	}{
		"reply":                        {firmwareReply, true},
		"nothing":                      {"", false},
		"incomplete":                   {firmwareReply[:len(firmwareReply)-1], false},
		"bad checksum":                 {badChecksum, false},
		"after bad checksum":           {badChecksum + firmwareReply, true},
		"after truncated reply":        {firmwareReply[:10] + firmwareReply, true},
		"after noise with header byte": {"\x00\xff\x7f" + firmwareReply, true},
		"after boot log":               {"\x7f\x7f\x00\x08\x75\x4c\x00\x00\x00ok\xa2" + firmwareReply, true},
		"own echo":                     {readFirmwareVersion.telegram, false},
		"refusal":                      {firmwareRefusal, false},
		"other instance":               {"\x7f\x7f\x00\x08\x4c\x10\x00\x01\x00\x01\x1e\x83", false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			data, found := readFirmwareVersion.findReply([]byte(tt.received))
			if found != tt.found || found && string(data) != "\x01\x1e" {
				t.Errorf("got % x, %v, want found %v", data, found, tt.found)
			}
		})
	}
}

// The start of an incomplete reply and the start of the next one can have a
// correct checksum together. Line 2 would then show the session code. One of the
// 256 values leads to this checksum.
func TestFindReplySkipsJoinedReplies(t *testing.T) {
	reply := []byte(shxtest.Parameters("SOLARier VULCANO SHX", "< System  Example  >"))
	last := len(reply) - 1
	for value := range 256 {
		reply[109] = byte(value)
		reply[last] = checksum(reply[:last])
		data, found := readGeneralParameters.findReply([]byte(string(reply[:132]) + string(reply)))
		if !found || string(data) != string(reply[headerSize:last]) {
			t.Fatalf("value %d: did not find the complete reply", value)
		}
	}
}

func TestIsRefused(t *testing.T) {
	tests := map[string]struct {
		received string
		want     bool
	}{
		"refusal":               {firmwareRefusal, true},
		"incomplete":            {firmwareRefusal[:10], false},
		"reply":                 {firmwareReply, false},
		"of another request":    {"\x7f\x7f\x00\x07\x00\x0d\x00\x00\x00\xff\x12", false},
		"positive confirmation": {"\x7f\x7f\x00\x07\x00\x10\x00\x00\x00\x01\x17", false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := readFirmwareVersion.isRefused([]byte(tt.received)); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDecodeText(t *testing.T) {
	tests := map[string]struct{ field, want string }{
		"full field":         {"< System  Example  >", "< System  Example  >"},
		"padded with spaces": {"  Example           ", "  Example"},
		"old text after NUL": {"Example\x00old text\x00\x00\x00\x00", "Example"},
		"empty":              {strings.Repeat("\x00", 20), ""},
		"umlaut and euro":    {"K\xfcche \x80", "Küche €"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := decodeText([]byte(tt.field)); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestVersionString(t *testing.T) {
	if got := (Version{1, 2}).String(); got != "1.02" {
		t.Errorf("got %s, want 1.02", got)
	}
}
