package shx

import (
	"encoding/binary"
	"math"
)

// InputType tells what is connected to an input. The vendor does not document
// the values: they are inferred from a real controller, see docs/records.md.
// There can be others.
type InputType byte

// The known input types.
const (
	Switch      InputType = 0
	Temperature InputType = 1
	RoomDial    InputType = 4
)

// Input is the state of an input of the controller, such as X0.1.
type Input struct {
	// NameID is for CustomName. An input without a name has 0.
	NameID byte
	Type   InputType
	// Value is the temperature in °C, or 100 if a switch is on and 0 if it is
	// off. For a room dial, it is the adjustment of the setpoint, about -3 to
	// 3. It is nil if there is no valid value, for example without a sensor.
	Value *float64
	// Mode tells who controls a switch. Otherwise, it has no meaning.
	Mode Mode
	// Position is the mode switch of a room dial: 0 is Auto, 1 is the sun, 2 is
	// the moon and 3 is off.
	Position byte
}

// Output is the state of an output of the controller, such as Y0.1.
type Output struct {
	// NameID is for CustomName. An output without a name has 0.
	NameID byte
	// Min and Max are the limits of Value while the output is on. They differ
	// if the controller can change the speed.
	Min, Max byte
	// Value is the power in percent. It is 0 if the output is off.
	Value int
	// Mode tells who controls the output. It is unknown if the user has set the
	// output to another power than Max.
	Mode Mode
}

// Input reads an input: board 1 and number 4 is X1.4.
func (c *Client) Input(board, number int) (Input, error) {
	data, err := c.readRecord(inputRecord, recordIndex(board, number, InputsPerBoard, InputsPerBoard))
	if err != nil {
		return Input{}, err
	}
	return decodeInput(data), nil
}

// Output reads an output: board 1 and number 8 is Y1.8.
func (c *Client) Output(board, number int) (Output, error) {
	data, err := c.readRecord(outputRecord, recordIndex(board, number, OutputsPerBoard, outputRecords))
	if err != nil {
		return Output{}, err
	}
	return decodeOutput(data), nil
}

// HasSecondBoard reads whether the controller has the board 1. The controller
// also has records for the terminals of missing boards, some even with a name.
func (c *Client) HasSecondBoard() (bool, error) {
	data, err := c.readRecord(boardRecord, 1)
	if err != nil {
		return false, err
	}
	return data[0] == 1, nil
}

// CustomName reads the name that belongs to a name ID. It is empty for the names
// that are built into the controller, because the controller does not send them.
func (c *Client) CustomName(id byte) (string, error) {
	const first = 101
	if id < first || id >= first+customNames {
		return "", nil
	}
	data, err := c.readRecord(nameRecord, int(id)-first)
	if err != nil {
		return "", err
	}
	return decodeText(data), nil
}

func (c *Client) readRecord(recordType byte, index int) ([]byte, error) {
	r, err := readRecord(recordType, index)
	if err != nil {
		return nil, err
	}
	return c.read(r)
}

// recordIndex returns the index of the record of a terminal. It is negative if
// there is no such terminal: the index could belong to another one.
func recordIndex(board, number, terminals, records int) int {
	if board < 0 || board >= boards || number < 1 || number > terminals {
		return -1
	}
	return board*records + number - 1
}

func decodeInput(data []byte) Input {
	// The controller reports one of the limits if it cannot measure a value.
	input := Input{
		Type: InputType(data[1]), NameID: data[2], Position: data[12],
		Mode: decodeMode(data[0], int(decodeInt16(data[7:9])), 1000),
	}
	if tenths := decodeInt16(data[13:15]); tenths != math.MaxInt16 && tenths != math.MinInt16 {
		value := float64(tenths) / 10
		input.Value = &value
	}
	return input
}

func decodeOutput(data []byte) Output {
	return Output{
		NameID: data[2], Min: data[3], Max: data[4], Value: int(decodeInt16(data[13:15])),
		Mode: decodeMode(data[0], int(data[5]), int(data[4])),
	}
}

func decodeInt16(data []byte) int16 {
	return int16(binary.BigEndian.Uint16(data)) //nolint:gosec // the controller sends signed values
}
