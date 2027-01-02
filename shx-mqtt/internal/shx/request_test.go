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

// The allowed records are written out again here, so that a mistake in
// readRecord makes the test fail.
func TestReadRecordAllowsOnlySafeRecords(t *testing.T) {
	type record struct{ recordType, index int }
	safe := map[record]bool{{0x0f, 1}: true}
	for i := range 32 {
		safe[record{0x0a, i}] = true
	}
	for i := range 8 {
		safe[record{0x09, i}] = true
		safe[record{0x09, 12 + i}] = true
	}
	for i := range 150 {
		safe[record{0x15, i}] = true
	}
	indexes := []int{-1 << 16, -256, 1 << 16, 1<<16 + 1, 1<<32 + 1}
	for i := -20; i <= 600; i++ {
		indexes = append(indexes, i)
	}
	for recordType := range 256 {
		for _, index := range indexes {
			r, err := readRecord(byte(recordType), index)
			if safe[record{recordType, index}] {
				want := string([]byte{0x7f, 0x7f, 0, 6, 0x4c, byte(recordType), 0, byte(index), 0})
				if err != nil || len(r.telegram) != 10 || r.telegram[:9] != want {
					t.Errorf("type %#02x, index %d: got % x, %v", recordType, index, r.telegram, err)
				}
			} else if err == nil || r.telegram != "" {
				t.Errorf("type %#02x, index %d: got % x, want an error", recordType, index, r.telegram)
			}
		}
	}
}

func TestReadRecordTelegrams(t *testing.T) {
	for want, record := range map[string]struct {
		recordType byte
		index      int
	}{
		"\x7f\x7f\x00\x06\x4c\x0a\x00\x1d\x00\x78": {inputRecord, 29},  // X1.14
		"\x7f\x7f\x00\x06\x4c\x09\x00\x10\x00\x6a": {outputRecord, 16}, // Y1.5
		"\x7f\x7f\x00\x06\x4c\x0f\x00\x01\x00\x61": {boardRecord, 1},
		"\x7f\x7f\x00\x06\x4c\x15\x00\x95\x00\xfb": {nameRecord, 149},
	} {
		if r, err := readRecord(record.recordType, record.index); err != nil || r.telegram != want {
			t.Errorf("got % x, %v, want % x", r.telegram, err, want)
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

// After an incomplete write, the app opens the port again and reads the firmware
// version first. If the controller still has the incomplete request, it must not
// see a request in the combination of both that is not allowed.
func TestFirmwareRequestIsSafeAfterIncompleteRequest(t *testing.T) {
	requests := []request{readFirmwareVersion, readGeneralParameters}
	for recordType := range 256 {
		for index := range 256 {
			if r, err := readRecord(byte(recordType), index); err == nil {
				requests = append(requests, r)
			}
		}
	}
	allowed := map[string]bool{}
	for _, r := range requests {
		allowed[r.telegram] = true
	}
	size := len(readFirmwareVersion.telegram)
	for _, r := range requests {
		for sent := 1; sent < size; sent++ {
			received := r.telegram[:sent] + readFirmwareVersion.telegram
			for start := 0; start+size <= len(received); start++ {
				telegram := received[start : start+size]
				valid := strings.HasPrefix(telegram, "\x7f\x7f\x00\x06") && checksum([]byte(telegram[:size-1])) == telegram[size-1]
				if valid && !allowed[telegram] {
					t.Errorf("%d bytes of %s: the controller sees % x", sent, r.name, telegram)
				}
			}
		}
	}
}

// The telegrams are written out, so that a mistake in the layout makes the test
// fail. The records are those of X1.10 and Y1.5.
func TestWriteRecordTelegrams(t *testing.T) {
	const (
		input  = "\x00\x00\x8e\x00\x00\x04\x00\x00\x00\x00\x00\x00\x00\x00\x00"
		output = "\x00\x00\x8e\x1e\x50\x64\x00\x00\x00\x02\x00\xef\x1e\x00\x00\x00\x00\x0c\x0f\x06\x14"
	)
	for name, tt := range map[string]struct {
		recordType byte
		index      int
		record     string
		mode       Mode
		want       string
	}{
		"input on": {inputRecord, 25, input, On,
			"\x7f\x7f\x00\x15\x53\x0a\x00\x19\x00\x01\x00\x8e\x00\x00\x04\x00\x03\xe8\x00\x00\x00\x00\x00\x00\x08"},
		"input off": {inputRecord, 25, input, Off,
			"\x7f\x7f\x00\x15\x53\x0a\x00\x19\x00\x01\x00\x8e\x00\x00\x04\x00\x00\x00\x00\x00\x00\x00\x00\x00\x1d"},
		"input auto": {inputRecord, 25, "\x01" + input[1:], Auto,
			"\x7f\x7f\x00\x15\x53\x0a\x00\x19\x00\x00\x00\x8e\x00\x00\x04\x00\x00\x00\x00\x00\x00\x00\x00\x00\x1c"},
		"output on": {outputRecord, 16, output, On,
			"\x7f\x7f\x00\x1b\x53\x09\x00\x10\x00\x01\x00\x8e\x1e\x50\x50\x00\x00\x00\x02\x00\xef\x1e\x00\x00\x00\x00\x0c\x0f\x06\x14\x17"},
		"output off": {outputRecord, 16, output, Off,
			"\x7f\x7f\x00\x1b\x53\x09\x00\x10\x00\x01\x00\x8e\x1e\x50\x00\x00\x00\x00\x02\x00\xef\x1e\x00\x00\x00\x00\x0c\x0f\x06\x14\xc7"},
	} {
		read, err := readRecord(tt.recordType, tt.index)
		if err != nil {
			t.Fatal(err)
		}
		data, err := withMode(tt.recordType, []byte(tt.record), tt.mode)
		if err != nil {
			t.Fatal(err)
		}
		if got := writeRecord(read, data).telegram; got != tt.want {
			t.Errorf("%s: got % x, want % x", name, got, tt.want)
		}
	}
}

func TestDecodeMode(t *testing.T) {
	for _, tt := range []struct {
		operatingMode   byte
		manualValue, on int
		want            Mode
	}{
		{0, 1000, 1000, Auto}, {1, 1000, 1000, On}, {1, 0, 1000, Off},
		{1, 30, 100, UnknownMode}, {1, 0, 0, Off}, {2, 0, 100, UnknownMode},
	} {
		if got := decodeMode(tt.operatingMode, tt.manualValue, tt.on); got != tt.want {
			t.Errorf("%+v: got %d", tt, got)
		}
	}
}
