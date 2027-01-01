package main

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"time"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/homeassistant"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx"
)

// port is an input or an output that Home Assistant shows. A room dial has two
// entities.
type port struct {
	entities []homeassistant.Entity
	// read reads the port once and returns the values of all its entities.
	read func() (homeassistant.State, error)
}

// finder collects the ports to show and their first values.
type finder struct {
	client *shx.Client
	log    *slog.Logger
	labels map[string]string // the names that the user has set, by port
	named  []label           // the ports that have a name in the controller
	ports  []port
	state  homeassistant.State
}

// findPorts reads all inputs and outputs, and returns those that have a name in
// the controller or a label. Named are only those with a name in the controller.
func findPorts(client *shx.Client, log *slog.Logger, labels map[string]string) (ports []port, named []label, state homeassistant.State, err error) {
	f := finder{client: client, log: log, labels: labels, state: homeassistant.State{}}
	boards := 1
	second, err := client.HasSecondBoard()
	if err != nil {
		return nil, nil, nil, err
	}
	if second {
		boards = 2
	}
	for board := range boards {
		for number := 1; number <= shx.InputsPerBoard; number++ {
			if err := f.input(board, number); err != nil {
				return nil, nil, nil, err
			}
		}
		for number := 1; number <= shx.OutputsPerBoard; number++ {
			if err := f.output(board, number); err != nil {
				return nil, nil, nil, err
			}
		}
	}
	for id := range labels {
		if _, found := f.state[key(id)]; !found {
			log.Warn("no entity for the port of a label", "port", id)
		}
	}
	return f.ports, f.named, f.state, nil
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
	name, err := f.name(id, input.NameID)
	if err != nil {
		return err
	}
	entities := []homeassistant.Entity{{Key: key(id), Name: name, Kind: kind}}
	if kind == homeassistant.DialMode {
		entities = append(entities, homeassistant.Entity{
			Key: key(id) + "_adjustment", Name: name + " adjustment", Kind: homeassistant.Adjustment,
		})
	}
	values := func(input shx.Input) homeassistant.State {
		state := homeassistant.State{}
		for _, e := range entities {
			state[e.Key] = inputValue(e.Kind, input)
		}
		return state
	}
	f.add(entities, values(input), func() (homeassistant.State, error) {
		input, err := f.client.Input(board, number)
		return values(input), err
	})
	return nil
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
	name, err := f.name(id, output.NameID)
	if err != nil {
		return err
	}
	entity := homeassistant.Entity{Key: key(id), Name: name, Kind: kind}
	values := func(output shx.Output) homeassistant.State {
		return homeassistant.State{entity.Key: outputValue(kind, output)}
	}
	f.add([]homeassistant.Entity{entity}, values(output), func() (homeassistant.State, error) {
		output, err := f.client.Output(board, number)
		return values(output), err
	})
	return nil
}

func (f *finder) add(entities []homeassistant.Entity, values homeassistant.State, read func() (homeassistant.State, error)) {
	f.ports = append(f.ports, port{entities, read})
	maps.Copy(f.state, values)
}

// key returns the key of a port in the payloads: x0_1 for X0.1.
func key(id string) string {
	return strings.ToLower(strings.ReplaceAll(id, ".", "_"))
}

// name returns the label of the port, or else its name in the controller, or
// else the port itself.
func (f *finder) name(id string, nameID byte) (string, error) {
	name, err := f.client.CustomName(nameID)
	if err != nil {
		return "", err
	}
	if nameID != 0 {
		f.named = append(f.named, label{Port: id, SHXName: name})
	}
	switch {
	case f.labels[id] != "":
		return f.labels[id], nil
	case name == "":
		return id, nil
	}
	// With the port, because an input and an output often have the same name.
	return name + " (" + id + ")", nil
}

var inputKinds = map[shx.InputType]homeassistant.Kind{
	shx.Switch:      homeassistant.OnOff,
	shx.Temperature: homeassistant.Temperature,
	shx.RoomDial:    homeassistant.DialMode,
}

func inputValue(kind homeassistant.Kind, input shx.Input) any {
	switch {
	case kind == homeassistant.DialMode:
		if int(input.Position) < len(homeassistant.DialModes) {
			return homeassistant.DialModes[input.Position]
		}
		return nil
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

// stablePolls is the number of successful polls after which the connection
// counts as stable. One tick can already wait when the polling starts, and the
// next can follow at once. So only the third poll shows that the connection has
// worked for a poll interval, which is also longer than the broker connection
// may take.
const stablePolls = 3

// poll checks the firmware and then reads the ports at each tick, until one of
// them fails or ctx is done. States has room for one state: a new one replaces
// one that is not published yet, so that a slow broker does not delay the reads.
// It calls stable once, after stablePolls.
func poll(ctx context.Context, client *shx.Client, ports []port, ticks <-chan time.Time, states chan homeassistant.State, stable func()) error {
	for polls := 1; ; polls++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticks:
		}
		if err := client.CheckFirmware(); err != nil {
			return err
		}
		state := homeassistant.State{}
		for _, p := range ports {
			values, err := p.read()
			if err != nil {
				return err
			}
			maps.Copy(state, values)
		}
		select {
		case <-states:
		default:
		}
		states <- state
		if polls == stablePolls {
			stable()
		}
	}
}
