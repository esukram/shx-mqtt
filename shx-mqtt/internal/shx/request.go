package shx

import "bytes"

// headerSize is the number of bytes before the data of a telegram.
const headerSize = 9

// A request is a complete read telegram and the size of the data in its reply.
//
// The telegrams are constants on purpose: some reads corrupt the memory of the
// controller, so nothing here can build a telegram at run time. See
// docs/safety.md before you add one.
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
