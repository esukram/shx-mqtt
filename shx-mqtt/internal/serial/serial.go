// Package serial opens serial ports.
package serial

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// Config holds the line parameters as they are in the app options. There are
// always 8 data bits and there is no flow control, because the data is binary.
type Config struct {
	BaudRate string // 9600, 19200, 38400, 57600 or 115200
	Parity   string // none, even or odd
	StopBits string // 1 or 2
}

// ErrUnsupportedConfig means that a value in the Config is not valid for any port.
var ErrUnsupportedConfig = errors.New("not supported")

var (
	baudRates = map[string]uint32{
		"9600": unix.B9600, "19200": unix.B19200, "38400": unix.B38400, "57600": unix.B57600, "115200": unix.B115200,
	}
	parities = map[string]uint32{"none": 0, "even": unix.PARENB, "odd": unix.PARENB | unix.PARODD}
	stopBits = map[string]uint32{"1": 0, "2": unix.CSTOPB}
)

// controlFlags returns the termios control flags for c.
func (c Config) controlFlags() (uint32, error) {
	baudRate, ok := baudRates[c.BaudRate]
	if !ok {
		return 0, fmt.Errorf("baud rate %q is %w", c.BaudRate, ErrUnsupportedConfig)
	}
	parity, ok := parities[c.Parity]
	if !ok {
		return 0, fmt.Errorf("parity %q is %w", c.Parity, ErrUnsupportedConfig)
	}
	stop, ok := stopBits[c.StopBits]
	if !ok {
		return 0, fmt.Errorf("%q stop bits are %w", c.StopBits, ErrUnsupportedConfig)
	}
	return baudRate | parity | stop | unix.CS8 | unix.CREAD | unix.CLOCAL, nil
}

// Open opens a serial port with the line parameters in config. Other programs
// cannot open the port afterwards, but one that already has it open can still
// use it, unless it holds a lock (flock).
func Open(path string, config Config) (*os.File, error) {
	flags, err := config.controlFlags()
	if err != nil {
		return nil, err
	}
	// O_NONBLOCK: do not wait for a carrier signal, which the 3-wire cable does
	// not have. The file also needs it to support deadlines.
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := configure(fd, flags); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("configure %s: %w", path, err)
	}
	return os.NewFile(uintptr(fd), path), nil
}

func configure(fd int, controlFlags uint32) error {
	// The flock stops programs that also use it, even as root. TIOCEXCL stops
	// all other programs, but not root.
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	if err := unix.IoctlSetInt(fd, unix.TIOCEXCL, 0); err != nil {
		return fmt.Errorf("set exclusive mode: %w", err)
	}

	// All other flags stay off: no echo, no flow control, no translation of bytes.
	want := unix.Termios{Cflag: controlFlags}
	// With VMIN 0, a read without data returns io.EOF instead of waiting.
	want.Cc[unix.VMIN] = 1
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &want); err != nil {
		return fmt.Errorf("set parameters: %w", err)
	}
	// TCSETS succeeds even if the driver applies only some of the parameters.
	got, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return fmt.Errorf("get parameters: %w", err)
	}
	const line = unix.CBAUD | unix.CSIZE | unix.PARENB | unix.PARODD | unix.CSTOPB | unix.CRTSCTS | unix.CREAD | unix.CLOCAL
	if got.Cflag&line != want.Cflag || got.Iflag != 0 || got.Oflag != 0 || got.Lflag != 0 {
		// Not ErrUnsupportedConfig: a temporary USB error can also cause this.
		return errors.New("the driver did not apply the baud rate, parity or stop bits")
	}

	// Discard what was received before, for example a reply to another program.
	if err := unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCIOFLUSH); err != nil {
		return fmt.Errorf("discard old data: %w", err)
	}
	return nil
}
