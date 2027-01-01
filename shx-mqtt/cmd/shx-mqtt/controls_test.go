package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/homeassistant"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx/shxtest"
)

// The records of a switch that is off and of an output, both without a name.
const (
	switchAuto = "\x00\x00\x00\x00\x00\x04\x00\x03\xe8\x00\x00\x00\x00\x00\x00"
	switchOn   = "\x01\x00\x00\x00\x00\x04\x00\x03\xe8\x00\x00\x00\x00\x03\xe8"
	outputAuto = "\x00\x00\x00\x64\x64\x64\x00\x00\x00\x02\x00\xef\x1e\x00\x00\x00\x00\x0c\x0f\x06\x14"
)

func controlComponent(key, name string) string {
	return fmt.Sprintf(`"%[1]s":{"command_topic":"shx-mqtt/%[1]s/set","name":%[2]q,"options":["Auto","On","Off"],"platform":"select",`+
		`"unique_id":"shx-mqtt_%[1]s","value_template":"{{ value_json.get('%[1]s') }}"}`, key, name)
}

// oneControl is a controller with one output, which the user can control.
func oneControl(writes []string, polls ...string) shxtest.Replies {
	replies := system(1, records{output(0, 5): {outputAuto}}, polls...)
	replies.Writes = writes
	return replies
}

const controlY05 = `[], "controls": ["Y0.5"]`

// selectOption does the same as Home Assistant when the user selects an option.
func (b broker) selectOption(t *testing.T, control, option string) {
	t.Helper()
	topic := "shx-mqtt/" + control + "/set"
	if err := b.Publish(topic, []byte(option), false, 0); err != nil {
		t.Fatal(err)
	}
	b.expect(t, topic+" "+option)
}

func stateY05(mode string) string {
	return stateMessage(fmt.Sprintf(`,"y0_5":"OFF","y0_5_control":%q`, mode))
}

// skipTo ignores all messages until want has arrived n times.
func (b broker) skipTo(t *testing.T, want string, n int) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for n > 0 {
		select {
		case got := <-b.messages:
			if got == want {
				n--
			}
		case <-timeout:
			t.Fatalf("missing message, %d times: %s", n, want)
		}
	}
}

func TestAppControlsPorts(t *testing.T) {
	const ok = shxtest.Firmware130
	broker := startBroker(t)
	replies := system(2, records{
		input(0, 14): {shxtest.Input(temperature, 12, 0, 215)},
		input(1, 10): {switchAuto},
		input(1, 11): {switchOn},
		output(1, 5): {outputAuto},
	}, ok, ok, ok, ok) // two for each command: before the write, and in the poll after it
	replies.Writes = []string{shxtest.Accept, shxtest.Accept}
	app := startApp(t, replies, startSupervisor(t, brokerReply(broker.address, "secret")),
		`[{"port": "Y1.5", "name": "Label"}], "controls": ["X1.10", "Y1.5", "X0.14", "Y0.9"]`)
	state := func(x, y string) string {
		return stateMessage(fmt.Sprintf(`,"x0_14":21.5,"x1_10":"OFF","x1_10_control":%q,"y1_5":"OFF","y1_5_control":%q`, x, y))
	}
	broker.expect(t, discoveryMessage(
		sensorComponent("x0_14", "X0.14", `"device_class":"temperature",`, "°C"),
		onOffComponent("x1_10", "X1.10"), controlComponent("x1_10_control", "X1.10 control"),
		onOffComponent("y1_5", "Label"), controlComponent("y1_5_control", "Label control"),
	), state("Auto", "Auto"), onlineMessage)
	for _, text := range []string{
		`msg="the port is in manual mode, but not in the option controls" port=X1.11 mode=On`,
		`is not a switch or an output" port=X0.14`, `is not a switch or an output" port=Y0.9`,
	} {
		app.log.waitFor(t, text)
	}

	broker.selectOption(t, "x1_10_control", "On")
	broker.expect(t, state("On", "Auto"), state("On", "Auto"))
	broker.selectOption(t, "y1_5_control", "toggle")
	app.log.waitFor(t, `msg="ignoring an unknown option" control=y1_5_control option=toggle`)
	broker.selectOption(t, "y1_5_control", "Off")
	broker.expect(t, state("On", "Off"), state("On", "Off"))

	if err := app.stop(); err != nil {
		t.Error(err)
	}
}

// Nobody selects an option at the moment when the app receives a retained one.
func TestAppIgnoresRetainedCommand(t *testing.T) {
	broker := startBroker(t)
	if err := broker.Publish("shx-mqtt/y0_5_control/set", []byte("On"), true, 1); err != nil {
		t.Fatal(err)
	}
	app := startApp(t, oneControl([]string{shxtest.Accept}, shxtest.Firmware130, shxtest.Firmware130),
		startSupervisor(t, brokerReply(broker.address, "secret")), controlY05)
	app.log.waitFor(t, "published")
	broker.selectY05(t, "Off")
	app.log.waitFor(t, `msg="set the port" control=y0_5_control option=Off`)
	app.log.waitFor(t, "finished the first poll")
}

// selectY05 selects an option of Y0.5 and ignores all messages.
func (b broker) selectY05(t *testing.T, option string) {
	t.Helper()
	if err := b.Publish("shx-mqtt/y0_5_control/set", []byte(option), false, 0); err != nil {
		t.Fatal(err)
	}
}

// Each of the three controllers starts in the mode Auto, as after a power
// failure, and must get the choice of the user.
func TestAppRestoresChoice(t *testing.T) {
	const ok = shxtest.Firmware130
	broker := startBroker(t)
	url := startSupervisor(t, brokerReply(broker.address, "secret"))
	port := newSerialPort(t)
	port.plugIn(t, oneControl([]string{shxtest.Accept}, ok, ok))
	app := startAppOn(t, port, url, controlY05)
	app.log.waitFor(t, "published")
	broker.selectY05(t, "On")
	app.log.waitFor(t, "finished the first poll")

	port.unplug(t)
	app.poll <- time.Time{}
	app.expectFailure(t, time.Second)
	port.plugIn(t, oneControl([]string{shxtest.Accept}, ok, ok))
	app.retry <- time.Time{}
	for start := time.Now(); strings.Count(app.log.String(), "finished the first poll") < 2; time.Sleep(time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatalf("the choice is not restored:\n%s", app.log)
		}
	}
	if err := app.stop(); err != nil {
		t.Error(err)
	}

	port.unplug(t)
	port.plugIn(t, oneControl([]string{shxtest.Accept}, ok, ok))
	app = startAppOn(t, port, url, controlY05)
	app.log.waitFor(t, "finished the first poll")
	if err := app.stop(); err != nil {
		t.Error(err)
	}
	if data, err := os.ReadFile(filepath.Join(filepath.Dir(port.path), "controls.json")); string(data) != `{"y0_5_control":"On"}` {
		t.Errorf("got stored choices %s, %v", data, err)
	}

	// Without the option, the app must not write, and must forget the choice.
	port.unplug(t)
	port.plugIn(t, oneControl(nil))
	app = startAppOn(t, port, url, "[]")
	app.log.waitFor(t, "published")
	if data, err := os.ReadFile(filepath.Join(filepath.Dir(port.path), "controls.json")); string(data) != `{}` {
		t.Errorf("got stored choices %s, %v", data, err)
	}
}

// A refusal must not make the other values unavailable.
func TestAppContinuesAfterRefusal(t *testing.T) {
	const ok = shxtest.Firmware130
	broker := startBroker(t)
	app := startApp(t, oneControl([]string{shxtest.Refuse}, ok, ok, ok),
		startSupervisor(t, brokerReply(broker.address, "secret")), controlY05)
	app.log.waitFor(t, "published")
	broker.selectY05(t, "On")
	app.log.waitFor(t, `msg="could not set the port" control=y0_5_control option=On error="output record 4: could not set the mode: the controller refused the request"`)
	app.log.waitFor(t, "finished the first poll")
	// The first one, one after the command, and one after the poll that follows.
	broker.skipTo(t, stateY05("Auto"), 3)
	app.poll <- time.Time{}
	broker.skipTo(t, stateY05("Auto"), 1)
	select {
	case <-app.delays:
		t.Errorf("the connection has ended:\n%s", app.log)
	default:
	}
}

// Otherwise one port could keep all values unavailable forever.
func TestAppGivesUpUnconfirmedChoice(t *testing.T) {
	const ok = shxtest.Firmware130
	broker := startBroker(t)
	port := newSerialPort(t)
	port.plugIn(t, oneControl([]string{""}, ok))
	app := startAppOn(t, port, startSupervisor(t, brokerReply(broker.address, "secret")), controlY05)
	app.log.waitFor(t, "published")
	broker.selectY05(t, "On")
	app.expectFailure(t, time.Second)
	port.unplug(t)
	port.plugIn(t, oneControl([]string{""}, ok))
	app.retry <- time.Time{}
	app.expectFailure(t, 2*time.Second)
	port.unplug(t)
	port.plugIn(t, oneControl([]string{shxtest.Accept}, ok, ok, ok))
	app.retry <- time.Time{}
	app.log.waitFor(t, "not setting the port again")
	app.log.waitFor(t, "finished the first poll")
	broker.selectY05(t, "On")
	broker.skipTo(t, stateY05("On"), 2)
}

func TestAppReceivesCommandsAfterReconnect(t *testing.T) {
	broker := startBroker(t)
	app := startApp(t, oneControl([]string{shxtest.Accept}, shxtest.Firmware130, shxtest.Firmware130),
		startSupervisor(t, brokerReply(broker.address, "secret")), controlY05)
	app.log.waitFor(t, "published")
	broker.drop(t)
	for start := time.Now(); strings.Count(app.log.String(), "published") < 2; time.Sleep(time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatalf("no reconnection:\n%s", app.log)
		}
	}
	broker.selectY05(t, "On")
	app.log.waitFor(t, `msg="set the port" control=y0_5_control option=On`)
	app.log.waitFor(t, "finished the first poll")
}

func TestAppNeedsCommands(t *testing.T) {
	broker := startBroker(t)
	broker.login.rejectCommands.Store(true)
	app := startApp(t, oneControl(nil), startSupervisor(t, brokerReply(broker.address, "secret")), controlY05)
	app.expectFailure(t, time.Second)
	app.log.waitFor(t, "the MQTT broker rejects the subscription to the commands")
}

// The library can return the valid part of a damaged file.
func TestDamagedChoicesAreIgnored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "controls.json")
	if err := os.WriteFile(path, []byte(`{"y0_5_control":"On","y0_6_control":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := newControls(slog.New(slog.DiscardHandler), path, []string{"Y0.5"}); len(c.chosen) > 0 {
		t.Errorf("got choices %v, want none", c.chosen)
	}
}

func TestChoiceIsStoredAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "controls.json")
	c := newControls(slog.New(slog.DiscardHandler), path, []string{"Y0.5"})
	c.choose("y0_5_control", "On")
	if data, err := os.ReadFile(path); string(data) != `{"y0_5_control":"On"}` {
		t.Errorf("got %s, %v", data, err)
	}
	// An older choice must not come back if the app cannot store the new one.
	if err := os.Mkdir(path+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	c.choose("y0_5_control", "Auto")
	if data, err := os.ReadFile(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("got %s, %v, want no file", data, err)
	}
}

// The user selects Auto for the second port while the app sets the first one.
func TestApplySetsOnlyTheLatestChoice(t *testing.T) {
	c := newControls(slog.New(slog.DiscardHandler), filepath.Join(t.TempDir(), "controls.json"), nil)
	c.choose("first", "On")
	c.choose("second", "On")
	var modes []shx.Mode
	read := func() (homeassistant.State, error) { return nil, nil }
	_, err := c.apply([]port{
		{control: "first", read: read, set: func(shx.Mode) error { c.choose("second", "Auto"); return nil }},
		{control: "second", read: read, set: func(mode shx.Mode) error { modes = append(modes, mode); return nil }},
	})
	if err != nil || !slices.Equal(modes, []shx.Mode{shx.Auto}) {
		t.Errorf("got modes %v, %v, want only Auto", modes, err)
	}
}
