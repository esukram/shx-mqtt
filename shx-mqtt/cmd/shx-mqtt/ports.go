package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/homeassistant"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx"
)

// port is an input or an output of the controller that Home Assistant shows.
type port struct {
	homeassistant.Entity
	read func() (value any, err error)
}

// finder collects the ports to show and their first values.
type finder struct {
	client *shx.Client
	log    *slog.Logger
	labels map[string]string // the names that the user has set, by port
	ports  []port
	state  homeassistant.State
}

// findPorts reads all inputs and outputs, and returns those that have a name in
// the controller or a label.
func findPorts(client *shx.Client, log *slog.Logger, labels map[string]string) ([]port, homeassistant.State, error) {
	f := finder{client: client, log: log, labels: labels, state: homeassistant.State{}}
	boards := 1
	second, err := client.HasSecondBoard()
	if err != nil {
		return nil, nil, err
	}
	if second {
		boards = 2
	}
	for board := range boards {
		for number := 1; number <= shx.InputsPerBoard; number++ {
			if err := f.input(board, number); err != nil {
				return nil, nil, err
			}
		}
		for number := 1; number <= shx.OutputsPerBoard; number++ {
			if err := f.output(board, number); err != nil {
				return nil, nil, err
			}
		}
	}
	for id := range labels {
		if _, found := f.state[id]; !found {
			log.Warn("no entity for the port of a label", "port", id)
		}
	}
	return f.ports, f.state, nil
}

func (f *finder) input(board, number int) error {
	id := fmt.Sprintf("X%d.%d", board, number)
	input, err := f.client.Input(board, number)
	if err != nil {
		return err
	}
	if input.NameID == 0 && f.labels[id] == "" {
		return nil
	}
	kind, known := inputKinds[input.Type]
	if !known {
		f.log.Warn("skipping an input of an unknown type", "port", id, "type", input.Type)
		return nil
	}
	return f.add(id, input.NameID, kind, inputValue(kind, input), func() (any, error) {
		input, err := f.client.Input(board, number)
		return inputValue(kind, input), err
	})
}

func (f *finder) output(board, number int) error {
	id := fmt.Sprintf("Y%d.%d", board, number)
	output, err := f.client.Output(board, number)
	if err != nil {
		return err
	}
	if output.NameID == 0 && f.labels[id] == "" {
		return nil
	}
	kind := homeassistant.OnOff
	if output.Min < output.Max {
		kind = homeassistant.Percentage
	}
	return f.add(id, output.NameID, kind, outputValue(kind, output), func() (any, error) {
		output, err := f.client.Output(board, number)
		return outputValue(kind, output), err
	})
}

func (f *finder) add(id string, nameID byte, kind homeassistant.Kind, value any, read func() (any, error)) error {
	name, err := f.name(id, nameID)
	if err != nil {
		return err
	}
	f.ports = append(f.ports, port{homeassistant.Entity{Port: id, Name: name, Kind: kind}, read})
	f.state[id] = value
	return nil
}

// name returns the label of the port, or else its name in the controller, or
// else the port itself.
func (f *finder) name(id string, nameID byte) (string, error) {
	if label := f.labels[id]; label != "" {
		return label, nil
	}
	name, err := f.client.CustomName(nameID)
	if err != nil || name == "" {
		return id, err
	}
	// With the port, because an input and an output often have the same name.
	return name + " (" + id + ")", nil
}

var inputKinds = map[shx.InputType]homeassistant.Kind{
	shx.Switch:      homeassistant.OnOff,
	shx.Temperature: homeassistant.Temperature,
	shx.RoomDial:    homeassistant.Position,
}

func inputValue(kind homeassistant.Kind, input shx.Input) any {
	switch {
	case kind == homeassistant.Position:
		return input.Position
	case input.Value == nil:
		return nil
	case kind == homeassistant.OnOff:
		return *input.Value > 0
	}
	return *input.Value
}

func outputValue(kind homeassistant.Kind, output shx.Output) any {
	if kind == homeassistant.OnOff {
		return output.Value > 0
	}
	return output.Value
}

// poll reads the ports at each tick until a read fails or ctx is done. States
// has room for one state: a new one replaces one that is not published yet, so
// that a slow broker does not delay the reads.
func poll(ctx context.Context, ports []port, ticks <-chan time.Time, states chan homeassistant.State) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticks:
		}
		state := homeassistant.State{}
		for _, p := range ports {
			value, err := p.read()
			if err != nil {
				return err
			}
			state[p.Port] = value
		}
		select {
		case <-states:
		default:
		}
		states <- state
	}
}
