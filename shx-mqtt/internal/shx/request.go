package shx

import (
	"bytes"
	"fmt"
)

// headerSize is the number of bytes before the data of a telegram.
const headerSize = 9

// A request is a complete read telegram and the size of the data in its reply.
//
// Some reads corrupt the memory of the controller. So a telegram is either a
// constant or comes from readRecord, which refuses everything that is not known
// to be safe. See docs/safety.md before you add one.
type request struct {
	name     string
	telegram string
	dataSize int
}

var (
	readFirmwareVersion = request{
		name:     "firmware version",
		telegram: "\x7f\x7f\x00\x06\x4c\x10\x00\x00\x00\x61",
		dataSize: 2,
	}
	readGeneralParameters = request{
		name:     "general parameters",
		telegram: "\x7f\x7f\x00\x06\x4c\x0d\x00\x00\x00\x5e",
		dataSize: 202,
	}
)

// The types of the records that readRecord can read.
const (
	outputRecord = 0x09
	inputRecord  = 0x0a
	boardRecord  = 0x0f
	nameRecord   = 0x15
)

// The terminals of each board, and the number of records that it has for them.
const (
	boards          = 2
	InputsPerBoard  = 16
	OutputsPerBoard = 8
	outputRecords   = 12 // the last 4 have no terminal
)

const customNames = 150

// readRecord returns the request for a record. It is an error if the record is
// not known to be safe to read.
func readRecord(recordType byte, index int) (request, error) {
	var r request
	var safe bool
	switch recordType {
	case inputRecord:
		r.name, r.dataSize = "input", 15
		safe = index < boards*InputsPerBoard
	case outputRecord:
		r.name, r.dataSize = "output", 21
		safe = index < boards*outputRecords && index%outputRecords < OutputsPerBoard
	case boardRecord:
		r.name, r.dataSize = "board", 7
		safe = index == 1
	case nameRecord:
		r.name, r.dataSize = "custom name", 16
		safe = index < customNames
	}
	if !safe || index < 0 {
		return request{}, fmt.Errorf("record %d of type %#02x is not safe to read", index, recordType)
	}
	r.name = fmt.Sprintf("%s record %d", r.name, index)
	telegram := []byte{0x7f, 0x7f, 0x00, 0x06, 0x4c, recordType, 0x00, byte(index), 0x00}
	r.telegram = string(append(telegram, checksum(telegram)))
	return r, nil
}

// findReply returns the data of the first valid reply to r in received.
// Everything else, such as noise and replies to other requests, is skipped.
func (r request) findReply(received []byte) (data []byte, found bool) {
	length := r.dataSize + 6 // the bytes that follow the length field
	header := "\x7f\x7f" + string([]byte{byte(length >> 8), byte(length)}) + r.telegram[4:headerSize]
	return findTelegram(received, header, r.dataSize)
}

// isRefused reports whether received contains a refusal of r.
func (r request) isRefused(received []byte) bool {
	_, found := findTelegram(received, "\x7f\x7f\x00\x07\x00"+r.telegram[5:headerSize]+"\xff", 0)
	return found
}

// findTelegram returns the data of the first telegram in received that has the
// header and a correct checksum. A telegram that contains the header again is
// the beginning of an incomplete one, followed by the next. Its checksum can be
// correct by chance, so it is skipped.
func findTelegram(received []byte, header string, dataSize int) (data []byte, found bool) {
	end := len(header) + dataSize
	for {
		start := bytes.Index(received, []byte(header))
		if start < 0 || len(received) <= start+end {
			return nil, false
		}
		received = received[start:]
		if checksum(received[:end]) == received[end] && !bytes.Contains(received[1:end], []byte(header)) {
			return received[len(header):end], true
		}
		received = received[1:]
	}
}

func checksum(telegram []byte) byte {
	sum := byte(1)
	for _, b := range telegram {
		sum += b
	}
	return sum
}
