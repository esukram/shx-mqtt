// Package shxtest simulates an SHX controller for tests.
package shxtest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

// The telegrams that the simulator accepts, besides those for Records. They are
// written out here and not taken from package shx, so that a mistake there makes
// the tests fail.
const (
	firmwareRequest   = "\x7f\x7f\x00\x06\x4c\x10\x00\x00\x00\x61"
	parametersRequest = "\x7f\x7f\x00\x06\x4c\x0d\x00\x00\x00\x5e"
)

// Firmware130 is the reply of a controller with firmware 1.30.
const Firmware130 = "\x7f\x7f\x00\x08\x4c\x10\x00\x00\x00\x01\x1e\x82"

// Unexpected is an entry of a record that the app must not read any more: the
// test fails if it does.
const Unexpected = "unexpected"

// What the simulator does with a write.
const (
	Accept = "accept" // confirm it and change the record
	Ignore = "ignore" // confirm it, but keep the record
	Refuse = "refuse"
)

// Replies are what the simulator sends. Firmware and Parameters are raw bytes:
// one entry for each expected request, in this order. An empty entry means no
// reply.
type Replies struct {
	Firmware   []string
	Parameters []string
	// Records are the data of other records, which can be read in any order. Each
	// read of a record gets its next entry, and then always the last one. An
	// empty entry means no reply.
	Records map[Record][]string
	// Writes has one entry for each expected write, in this order. An empty entry
	// means no answer.
	Writes []string

	sent map[Record]string // the data of the last reply for each record
}

// Record identifies a record of the controller.
type Record struct {
	Type  byte
	Index int
}

// safe reports whether the real controller can read the record without damage.
// These limits are not taken from package shx, like the telegrams above.
func (r Record) safe() bool {
	switch r.Type {
	case 0x0a: // X0.1 to X1.16
		return r.Index <= 31
	case 0x09: // Y0.1 to Y0.8 and Y1.1 to Y1.8
		return r.Index <= 7 || r.Index >= 12 && r.Index <= 19
	case 0x0f: // the second board
		return r.Index == 1
	case 0x15: // custom names
		return r.Index <= 149
	}
	return false
}

// writable reports whether the app may write data to the record. Sent is what the
// simulator has sent last for it. The app may only change the operating mode and
// the manual value, and only for outputs and for inputs that are a switch.
func (r Record) writable(data, sent string) bool {
	if !r.safe() || sent == "" || len(data) != len(sent) {
		return false
	}
	var start, end int // of the manual value
	var on string
	switch {
	case r.Type == 0x0a && data[1] == 0:
		start, end, on = 7, 9, "\x03\xe8"
	case r.Type == 0x09 && data[4] <= 100:
		start, end, on = 5, 6, data[4:5]
	default:
		return false
	}
	manual, off := data[start:end], strings.Repeat("\x00", end-start)
	switch data[0] {
	case 0: // automatic
		return data[1:] == sent[1:]
	case 1:
		return (manual == on || manual == off) && data[1:start] == sent[1:start] && data[end:] == sent[end:]
	}
	return false
}

// Parameters returns a general parameters reply with the main screen lines. All
// other data, such as the session code, is "x", so that it is visible in a test
// if the app uses it by mistake.
func Parameters(line1, line2 string) string {
	data := bytes.Repeat([]byte("x"), 202)
	copy(data[116:136], fmt.Sprintf("%-20s", line1))
	copy(data[136:156], fmt.Sprintf("%-20s", line2))
	return addChecksum("\x7f\x7f\x00\xd0\x4c\x0d\x00\x00\x00" + string(data))
}

// Input returns the data of an input record. The value is in tenths. Bytes that
// the app must not use are "x".
func Input(inputType, nameID, position byte, value int16) string {
	return "x" + string([]byte{inputType, nameID}) + "xxxxxxxxx" + string([]byte{position}) + bigEndian(value)
}

// Output returns the data of an output record. The value is in percent.
func Output(nameID, minimum, maximum byte, value int16) string {
	return "xx" + string([]byte{nameID, minimum, maximum}) + "xxxxxxxx" + bigEndian(value) + "xxxxxx"
}

// Name returns the data of a custom name record.
func Name(text string) string {
	return fmt.Sprintf("%-16s", text)
}

func bigEndian(value int16) string {
	return string([]byte{byte(value >> 8), byte(value)})
}

func addChecksum(telegram string) string {
	sum := 1
	for _, b := range []byte(telegram) {
		sum += int(b)
	}
	return telegram + string([]byte{byte(sum)})
}

// Start answers the requests on conn until the other side closes the
// connection. The test fails if the simulator receives anything else than the
// expected requests. Close the other side before the cleanup of t ends.
func Start(t testing.TB, conn io.ReadWriteCloser, replies Replies) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		serve(t, conn, &replies)
	}()
	t.Cleanup(func() {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("simulator: the connection is still open")
		}
		_ = conn.Close()
		<-done
		if len(replies.Firmware)+len(replies.Parameters)+len(replies.Writes) > 0 {
			t.Errorf("simulator: %d firmware requests, %d parameter requests and %d writes are missing",
				len(replies.Firmware), len(replies.Parameters), len(replies.Writes))
		}
	})
}

// next returns the reply to request.
func (r *Replies) next(request string) (string, error) {
	var queue *[]string
	switch request {
	case firmwareRequest:
		queue = &r.Firmware
	case parametersRequest:
		queue = &r.Parameters
	default:
		if request[4] == 0x53 {
			return r.write(request)
		}
		return r.record(request)
	}
	if len(*queue) == 0 {
		return "", errors.New("unexpected request")
	}
	reply := (*queue)[0]
	*queue = (*queue)[1:]
	return reply, nil
}

func (r *Replies) record(request string) (string, error) {
	record := Record{Type: request[5], Index: int(request[6])<<8 | int(request[7])}
	valid := addChecksum("\x7f\x7f\x00\x06\x4c" + request[5:8] + "\x00")
	if request != valid || !record.safe() {
		return "", errors.New("FORBIDDEN telegram")
	}
	entries := r.Records[record]
	if len(entries) == 0 {
		return "", errors.New("unexpected request")
	}
	data := entries[0]
	if len(entries) > 1 {
		r.Records[record] = entries[1:]
	}
	switch data {
	case "":
		return "", nil
	case Unexpected:
		return "", errors.New("unexpected request")
	}
	if r.sent == nil {
		r.sent = map[Record]string{}
	}
	r.sent[record] = data
	length := string([]byte{0, byte(len(data) + 6)})
	return addChecksum("\x7f\x7f" + length + request[4:9] + data), nil
}

func (r *Replies) write(request string) (string, error) {
	record := Record{Type: request[5], Index: int(request[6])<<8 | int(request[7])}
	last := len(request) - 1
	data := request[9:last]
	if request[:2] != "\x7f\x7f" || request[8] != 0 || request != addChecksum(request[:last]) || !record.writable(data, r.sent[record]) {
		return "", errors.New("FORBIDDEN write")
	}
	if len(r.Writes) == 0 {
		return "", errors.New("unexpected write")
	}
	action := r.Writes[0]
	r.Writes = r.Writes[1:]
	status := "\x01"
	switch action {
	case "":
		return "", nil
	case Accept:
		r.Records[record] = []string{data}
	case Refuse:
		status = "\xff"
	}
	return addChecksum("\x7f\x7f\x00\x07\x00" + request[5:9] + status), nil
}

// readTelegram reads one telegram with the length that it contains.
func readTelegram(conn io.Reader) (string, error) {
	telegram := make([]byte, 4)
	n, err := io.ReadFull(conn, telegram)
	if err != nil {
		return string(telegram[:n]), err
	}
	rest := make([]byte, int(telegram[2])<<8|int(telegram[3]))
	n, err = io.ReadFull(conn, rest)
	return string(telegram) + string(rest[:n]), err
}

func serve(t testing.TB, conn io.ReadWriter, replies *Replies) {
	for {
		request, err := readTelegram(conn)
		if err != nil {
			if request != "" {
				t.Errorf("simulator: incomplete telegram % x", request)
			}
			return
		}
		if len(request) < len(firmwareRequest) {
			t.Errorf("simulator: FORBIDDEN telegram % x", request)
			return
		}
		reply, err := replies.next(request)
		if err != nil {
			t.Errorf("simulator: %v % x", err, request)
			return
		}
		// Byte by byte, as on a serial line.
		for i := range len(reply) {
			if _, err := io.WriteString(conn, reply[i:i+1]); err != nil {
				return
			}
		}
	}
}
