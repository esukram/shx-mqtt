// Package shx reads data from a SOLARier SHX heating controller and sets the mode
// of its switches and outputs.
package shx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"golang.org/x/text/encoding/charmap"
)

const (
	attempts     = 3
	replyTimeout = time.Second
	pause        = 20 * time.Millisecond // before each telegram
)

// supportedVersion is the only firmware that the requests are known to be safe for.
var supportedVersion = Version{Major: 1, Minor: 30}

// ErrNoReply means that the controller does not answer, or not in a readable way.
var ErrNoReply = errors.New("no valid reply")

// ErrUnsupportedFirmware means that it is not safe to send more requests.
var ErrUnsupportedFirmware = errors.New("not supported")

var errRefused = errors.New("the controller refused the request")

// Port is an open connection to the controller.
type Port interface {
	io.ReadWriter
	SetDeadline(t time.Time) error
}

// Version is the version of the controller firmware.
type Version struct {
	Major, Minor byte
}

func (v Version) String() string {
	return fmt.Sprintf("%d.%02d", v.Major, v.Minor)
}

// MainScreen is the text on the main screen of the controller.
type MainScreen struct {
	Line1, Line2 string
}

// Client talks to a controller with a supported firmware. It is not safe for
// concurrent use.
type Client struct {
	port    Port
	version Version
}

// Connect returns a client after a successful CheckFirmware.
func Connect(port Port) (*Client, error) {
	c := &Client{port: port}
	if err := c.CheckFirmware(); err != nil {
		return nil, err
	}
	return c, nil
}

// CheckFirmware reads the firmware version and fails if it is not supported.
// Call it again before later reads, because the controller can restart with
// other firmware. After an error, do not use the client any more.
func (c *Client) CheckFirmware() error {
	data, err := c.read(readFirmwareVersion)
	if err != nil {
		return err
	}
	c.version = Version{Major: data[0], Minor: data[1]}
	if c.version != supportedVersion {
		return fmt.Errorf("firmware version %s is %w, only %s", c.version, ErrUnsupportedFirmware, supportedVersion)
	}
	return nil
}

// FirmwareVersion returns the version that CheckFirmware has read last.
func (c *Client) FirmwareVersion() Version {
	return c.version
}

// MainScreen reads the two lines of the main screen.
func (c *Client) MainScreen() (MainScreen, error) {
	data, err := c.read(readGeneralParameters)
	if err != nil {
		return MainScreen{}, err
	}
	return MainScreen{Line1: decodeText(data[116:136]), Line2: decodeText(data[136:156])}, nil
}

// read sends r until the controller answers it. Only a missing reply is worth
// another attempt: all other errors mean that the connection is broken.
func (c *Client) read(r request) ([]byte, error) {
	var err error
	for range attempts {
		var data []byte
		data, err = c.exchange(r)
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, ErrNoReply) {
			return nil, fmt.Errorf("read %s: %w", r.name, err)
		}
	}
	return nil, fmt.Errorf("read %s: %w after %d attempts", r.name, err, attempts)
}

// exchange sends r once and waits for the reply. Its errors must not contain
// received bytes, because the general parameters include the session code.
func (c *Client) exchange(r request) ([]byte, error) {
	time.Sleep(pause)
	if err := c.port.SetDeadline(time.Now().Add(replyTimeout)); err != nil {
		return nil, fmt.Errorf("set deadline: %w", err)
	}
	if _, err := io.WriteString(c.port, r.telegram); err != nil {
		return nil, fmt.Errorf("send: %w", err)
	}
	var received []byte
	chunk := make([]byte, 256)
	for {
		n, err := c.port.Read(chunk)
		received = append(received, chunk[:n]...)
		if data, found := r.findReply(received); found {
			return data, nil
		}
		if r.isRefused(received) {
			return nil, errRefused
		}
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return nil, fmt.Errorf("%w (%d bytes received)", ErrNoReply, len(received))
		}
		if err != nil {
			return nil, fmt.Errorf("receive: %w", err)
		}
	}
}

// decodeText decodes a text field. A text that is shorter than its field ends
// with a NUL byte or is padded with spaces.
func decodeText(field []byte) string {
	text, _, _ := bytes.Cut(field, []byte{0})
	var b []rune
	for _, c := range bytes.TrimRight(text, " ") {
		b = append(b, charmap.Windows1252.DecodeByte(c))
	}
	return string(b)
}
