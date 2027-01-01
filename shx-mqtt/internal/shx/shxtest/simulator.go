// Package shxtest simulates an SHX controller for tests.
package shxtest

import (
	"bytes"
	"fmt"
	"io"
	"testing"
	"time"
)

// The only telegrams that the simulator accepts. They are written out here and
// not taken from package shx, so that a mistake there makes the tests fail.
const (
	firmwareRequest   = "\x7f\x7f\x00\x06\x4c\x10\x00\x00\x00\x61"
	parametersRequest = "\x7f\x7f\x00\x06\x4c\x0d\x00\x00\x00\x5e"
)

// Firmware130 is the reply of a controller with firmware 1.30.
const Firmware130 = "\x7f\x7f\x00\x08\x4c\x10\x00\x00\x00\x01\x1e\x82"

// Replies are the raw bytes that the simulator sends: one entry for each
// expected request, in this order. An empty entry means no reply.
type Replies struct {
	Firmware   []string
	Parameters []string
}

// Parameters returns a general parameters reply with the main screen lines. All
// other data, such as the session code, is "x", so that it is visible in a test
// if the app uses it by mistake.
func Parameters(line1, line2 string) string {
	data := bytes.Repeat([]byte("x"), 202)
	copy(data[116:136], fmt.Sprintf("%-20s", line1))
	copy(data[136:156], fmt.Sprintf("%-20s", line2))
	telegram := append([]byte("\x7f\x7f\x00\xd0\x4c\x0d\x00\x00\x00"), data...)
	sum := 1
	for _, b := range telegram {
		sum += int(b)
	}
	return string(append(telegram, byte(sum)))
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
		if len(replies.Firmware)+len(replies.Parameters) > 0 {
			t.Errorf("simulator: %d firmware and %d parameter requests are missing",
				len(replies.Firmware), len(replies.Parameters))
		}
	})
}

func serve(t testing.TB, conn io.ReadWriter, replies *Replies) {
	for {
		request := make([]byte, len(firmwareRequest))
		if n, err := io.ReadFull(conn, request); err != nil {
			if n > 0 {
				t.Errorf("simulator: incomplete telegram % x", request[:n])
			}
			return
		}
		var queue *[]string
		switch string(request) {
		case firmwareRequest:
			queue = &replies.Firmware
		case parametersRequest:
			queue = &replies.Parameters
		default:
			t.Errorf("simulator: FORBIDDEN telegram % x", request)
			return
		}
		if len(*queue) == 0 {
			t.Errorf("simulator: unexpected request % x", request)
			return
		}
		reply := (*queue)[0]
		*queue = (*queue)[1:]
		// Byte by byte, as on a serial line.
		for i := range len(reply) {
			if _, err := io.WriteString(conn, reply[i:i+1]); err != nil {
				return
			}
		}
	}
}
