package shx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// Mode tells who controls a terminal.
type Mode int

// The modes of a terminal.
const (
	Auto Mode = iota // the controller
	On               // the user: an output runs at its maximum
	Off              // the user

	UnknownMode Mode = -1 // only as a result
)

// ErrUnconfirmed means that the controller has not answered a write.
var ErrUnconfirmed = errors.New("write not confirmed")

// ErrNotSet means that a mode could not be set or confirmed, for example because
// the controller has refused it. Read the terminal to know its mode. The client
// can still be used. After all other errors, do not use the client any more: it
// is not known what the controller has received.
var ErrNotSet = errors.New("could not set the mode")

// SetInput sets the mode of an input that is a switch. In the modes On and Off,
// the controller ignores the real switch. According to the vendor, a restart of
// the controller undoes it.
func (c *Client) SetInput(board, number int, mode Mode) error {
	return c.setMode(inputRecord, recordIndex(board, number, InputsPerBoard, InputsPerBoard), mode)
}

// SetOutput sets the mode of an output. In the modes On and Off, the controller
// ignores its own rules for this output, also those that protect the heating.
// According to the vendor, a restart of the controller undoes it.
func (c *Client) SetOutput(board, number int, mode Mode) error {
	return c.setMode(outputRecord, recordIndex(board, number, OutputsPerBoard, outputRecords), mode)
}

// setMode writes the record of a terminal at most once. It does not repeat a
// write without an answer, because the controller can have received a part of it.
func (c *Client) setMode(recordType byte, index int, mode Mode) error {
	r, err := readRecord(recordType, index)
	if err != nil {
		return err
	}
	if mode != Auto && mode != On && mode != Off {
		return fmt.Errorf("%s: %w: unknown mode %d", r.name, ErrNotSet, mode)
	}
	if err := c.CheckFirmware(); err != nil {
		return err
	}
	// A write replaces the whole record. A wrong reply can have a correct
	// checksum by chance, so only settings that were read twice are written back.
	first, err := c.read(r)
	if err != nil {
		return err
	}
	record, err := c.read(r)
	if err != nil {
		return err
	}
	if !sameSettings(recordType, first, record) {
		return fmt.Errorf("%s: %w: two reads have different settings", r.name, ErrNotSet)
	}
	changed, err := withMode(recordType, record, mode)
	if err != nil {
		return fmt.Errorf("%s: %w", r.name, err)
	}
	if bytes.Equal(changed, record) {
		return nil
	}
	_, err = c.exchange(writeRecord(r, changed))
	if errors.Is(err, errRefused) {
		return fmt.Errorf("%s: %w: %w", r.name, ErrNotSet, err)
	}
	if err != nil {
		return fmt.Errorf("%s: %w: %w", r.name, ErrUnconfirmed, err)
	}
	record, err = c.read(r)
	if err != nil {
		return err
	}
	if !sameSettings(recordType, changed, record) {
		return fmt.Errorf("%s: %w: it has other settings after the write", r.name, ErrNotSet)
	}
	return nil
}

// sameSettings compares the settings at the start of two input or output records.
// Current values follow.
func sameSettings(recordType byte, a, b []byte) bool {
	size := 12
	if recordType == outputRecord {
		size = 13
	}
	return bytes.Equal(a[:size], b[:size])
}

// decodeMode returns the mode of an input that is a switch, or of an output.
func decodeMode(operatingMode byte, manualValue, on int) Mode {
	switch {
	case operatingMode == 0:
		return Auto
	case operatingMode == 1 && manualValue == 0:
		return Off
	case operatingMode == 1 && manualValue == on:
		return On
	}
	return UnknownMode
}

// withMode returns a copy of an input or output record with the mode. All other
// settings stay the same. Auto also keeps the manual value, which then has no
// effect.
func withMode(recordType byte, record []byte, mode Mode) ([]byte, error) {
	const automatic, manual = 0, 1
	if record[0] != automatic && record[0] != manual {
		return nil, fmt.Errorf("%w: unknown operating mode %d", ErrNotSet, record[0])
	}
	if recordType == inputRecord && InputType(record[1]) != Switch {
		return nil, fmt.Errorf("%w: the input is not a switch", ErrNotSet)
	}
	changed := bytes.Clone(record)
	if mode == Auto {
		changed[0] = automatic
		return changed, nil
	}
	changed[0] = manual
	if recordType == inputRecord {
		var tenths uint16
		if mode == On {
			tenths = 1000
		}
		binary.BigEndian.PutUint16(changed[7:9], tenths)
		return changed, nil
	}
	var percent byte
	if mode == On {
		percent = record[4]
		if percent == 0 || percent > 100 {
			return nil, fmt.Errorf("%w: the maximum of the output is %d %%", ErrNotSet, percent)
		}
	}
	changed[5] = percent
	return changed, nil
}
