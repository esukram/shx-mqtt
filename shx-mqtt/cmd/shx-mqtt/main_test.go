package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/serial"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/serial/serialtest"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx/shxtest"
)

func writeOptions(t *testing.T, content string) (path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "options.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func serialOptions(t *testing.T, device string) (path string) {
	t.Helper()
	return writeOptions(t, fmt.Sprintf(`{"device": %q, "baud_rate": "57600", "parity": "none", "stop_bits": "1"}`, device))
}

const firmware120 = "\x7f\x7f\x00\x08\x4c\x10\x00\x00\x00\x01\x14\x78"

type records = map[shxtest.Record][]string

// Each of these returns the record of a terminal: input(1, 4) is X1.4.
func input(board, number int) shxtest.Record {
	return shxtest.Record{Type: 0x0a, Index: board*16 + number - 1}
}
func output(board, number int) shxtest.Record {
	return shxtest.Record{Type: 0x09, Index: board*12 + number - 1}
}
func name(id int) shxtest.Record { return shxtest.Record{Type: 0x15, Index: id - 101} }

// The types of the inputs.
const (
	onOff       = 0
	temperature = 1
	roomDial    = 4
)

// system is what a controller with the supported firmware and this number of
// boards replies. All terminals that are not in used are without a name. The
// simulator fails the test if the app reads the terminals of a missing board.
func system(boards int, used records) shxtest.Replies {
	all := records{{Type: 0x0f, Index: 1}: {string([]byte{byte(boards - 1)}) + "xxxxxx"}}
	for board := range boards {
		for number := 1; number <= 16; number++ {
			all[input(board, number)] = []string{shxtest.Input(temperature, 0, 0, 0x7fff)}
		}
		for number := 1; number <= 8; number++ {
			all[output(board, number)] = []string{shxtest.Output(0, 100, 100, 0)}
		}
	}
	maps.Copy(all, used)
	return shxtest.Replies{
		Firmware:   []string{shxtest.Firmware130},
		Parameters: []string{shxtest.Parameters("SOLARier VULCANO SHX", "< System  Example  >")},
		Records:    all,
	}
}

// broker is an MQTT broker that accepts only the user "app" with the password "secret".
// It runs until the tests end: the app stays connected, and closing the broker
// would wait for it.
type broker struct {
	*mqtt.Server
	address  string
	messages chan string // "<topic> <payload>", in the order of arrival
}

func startBroker(t *testing.T) broker {
	t.Helper()
	b := broker{
		// Its own $SYS messages would mix with those of the app.
		Server: mqtt.New(&mqtt.Options{
			InlineClient: true, SysTopicResendInterval: 3600, Logger: slog.New(slog.DiscardHandler),
		}),
		messages: make(chan string, 100),
	}
	listener := listeners.NewTCP(listeners.Config{ID: "tcp", Address: "127.0.0.1:0"})
	rules := &auth.Options{Ledger: &auth.Ledger{Auth: auth.AuthRules{{Username: "app", Password: "secret", Allow: true}}}}
	for _, err := range []error{
		b.AddHook(new(auth.Hook), rules),
		b.AddListener(listener),
		b.Serve(),
		b.Subscribe("#", 1, func(_ *mqtt.Client, _ packets.Subscription, p packets.Packet) {
			b.messages <- p.TopicName + " " + string(p.Payload)
		}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	b.address = listener.Address()
	return b
}

// expect waits for the next messages and compares them with want. After a
// reconnection, a message can arrive twice, and the will at any time.
func (b broker) expect(t *testing.T, want ...string) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for i := 0; i < len(want); {
		select {
		case got := <-b.messages:
			if got == want[i] {
				i++
			} else if got != offlineMessage && !slices.Contains(want[:i], got) {
				t.Fatalf("got message:\n%s\nwant:\n%s", got, want[i])
			}
		case <-timeout:
			t.Fatalf("missing message: %s", want[i])
		}
	}
}

// drop closes the connection of the app without a message, as when the app exits.
func (b broker) drop(t *testing.T) {
	t.Helper()
	client, ok := b.Clients.Get("shx-mqtt")
	if !ok || client.Closed() {
		t.Fatal("the app is not connected as shx-mqtt")
	}
	_ = client.Net.Conn.Close()
}

// startSupervisor simulates the Supervisor API over TCP. It returns its URL.
func startSupervisor(t *testing.T, status int, reply string) (url string) {
	t.Helper()
	t.Setenv("SUPERVISOR_TOKEN", "token")
	t.Setenv("SUPERVISOR_SOCKET", filepath.Join(t.TempDir(), "missing.sock"))
	server := httptest.NewServer(supervisor(t, "Bearer token", status, reply))
	t.Cleanup(server.Close)
	return server.URL
}

// startSupervisorSocket simulates the Supervisor API on a Unix socket. It fails
// the test if the app sends a token.
func startSupervisorSocket(t *testing.T, reply string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "supervisor.sock")
	t.Setenv("SUPERVISOR_SOCKET", path)
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: supervisor(t, "", http.StatusOK, reply)}}
	server.Start()
	t.Cleanup(server.Close)
}

func supervisor(t *testing.T, authorization string, status int, reply string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/services/mqtt" || r.Header.Get("Authorization") != authorization {
			t.Errorf("unexpected request: %s %v", r.URL, r.Header)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}
}

// brokerReply is the reply of the Supervisor for a broker at address.
func brokerReply(address, password string) string {
	host, port, _ := strings.Cut(address, ":")
	return fmt.Sprintf(`{"result": "ok", "data": {"host": %q, "port": %s, "ssl": false, "username": "app", "password": %q, "protocol": "3.1.1", "addon": "core_mosquitto"}}`,
		host, port, password)
}

// logBuffer can be read while the app writes to it.
type logBuffer struct {
	mutex sync.Mutex
	text  strings.Builder
}

func (b *logBuffer) Write(line []byte) (int, error) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.text.Write(line)
}

func (b *logBuffer) String() string {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.text.String()
}

func (b *logBuffer) waitFor(t *testing.T, text string) {
	t.Helper()
	for start := time.Now(); !strings.Contains(b.String(), text); time.Sleep(time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatalf("%q is not in the log:\n%s", text, b)
		}
	}
}

// app is a running app with a simulated controller. Its log has no times, and
// PORT as the device.
type app struct {
	log  *logBuffer
	poll chan<- time.Time
	stop func() error
	done <-chan error
}

// startApp starts the app on a simulated serial port. It polls only when the
// test sends to poll. Labels are the option as JSON.
func startApp(t *testing.T, replies shxtest.Replies, supervisorURL, labels string) app {
	t.Helper()
	path, device := serialtest.NewPort(t)
	shxtest.Start(t, device, replies)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	log := new(logBuffer)
	handler := slog.NewTextHandler(log, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			switch a.Key {
			case slog.TimeKey:
				return slog.Attr{}
			case "device":
				return slog.String("device", "PORT")
			}
			return a
		},
	})
	done := make(chan error, 1)
	poll := make(chan time.Time)
	options := writeOptions(t, fmt.Sprintf(
		`{"device": %q, "baud_rate": "57600", "parity": "none", "stop_bits": "1", "labels": %s}`, path, labels))
	go func() { done <- run(ctx, slog.New(handler), options, supervisorURL, poll) }()
	return app{log: log, poll: poll, done: done, stop: func() error {
		cancel()
		return <-done
	}}
}

// discoveryMessage returns the discovery message with the components of ports.
func discoveryMessage(ports ...string) string {
	return `homeassistant/device/shx-mqtt/config {"availability_topic":"shx-mqtt/status",` +
		`"components":{"system_name":{"entity_category":"diagnostic","expire_after":120,"name":"System name","platform":"sensor",` +
		`"unique_id":"shx-mqtt_system_name","value_template":"{{ value_json.system_name }}"}` + strings.Join(append([]string{""}, ports...), ",") + `},` +
		`"device":{"identifiers":["shx-mqtt"],"manufacturer":"SOLARier","model":"SOLARier VULCANO SHX","name":"SHX","sw_version":"1.30"},` +
		`"origin":{"name":"SHX MQTT"},"state_topic":"shx-mqtt/state"}`
}

// stateMessage returns the state message with the values of ports.
func stateMessage(ports string) string {
	return `shx-mqtt/state {"system_name":"\u003c System  Example  \u003e"` + ports + `}`
}

const (
	onlineMessage  = "shx-mqtt/status online"
	offlineMessage = "shx-mqtt/status offline"
)

func onOffComponent(key, name string) string {
	return fmt.Sprintf(`"%[1]s":{"expire_after":120,"name":%[2]q,"platform":"binary_sensor","unique_id":"shx-mqtt_%[1]s","value_template":"{{ value_json.get('%[1]s') }}"}`, key, name)
}

func dialComponent(key, name string) string {
	return fmt.Sprintf(`"%[1]s":{"device_class":"enum","expire_after":120,"name":%[2]q,"options":["Auto","Day","Night","Off"],"platform":"sensor",`+
		`"unique_id":"shx-mqtt_%[1]s","value_template":"{{ value_json.get('%[1]s') }}"}`, key, name)
}

func sensorComponent(key, name, attributes, unit string) string {
	return fmt.Sprintf(`"%[1]s":{%[3]s"expire_after":120,"name":%[2]q,"platform":"sensor","state_class":"measurement","unique_id":"shx-mqtt_%[1]s",`+
		`"unit_of_measurement":%[4]q,"value_template":"{{ value_json.get('%[1]s') }}"}`, key, name, attributes, unit)
}

// The whole log and all messages are compared, because they must not contain
// other received data, such as the session code, or the password of the broker.
func TestAppPublishesPorts(t *testing.T) {
	broker := startBroker(t)
	app := startApp(t, system(2, records{
		input(0, 1):  {shxtest.Input(temperature, 76, 0, 16), shxtest.Input(temperature, 76, 0, -23)}, // a built-in name
		input(0, 7):  {shxtest.Input(temperature, 113, 0, 543), shxtest.Input(temperature, 113, 0, 0x7fff)},
		input(0, 8):  {shxtest.Input(99, 113, 0, 0)},
		input(0, 16): {shxtest.Input(temperature, 0, 0, 200)}, // only a label
		input(1, 1):  {shxtest.Input(roomDial, 123, 2, -1), shxtest.Input(roomDial, 123, 3, 22)},
		input(1, 2):  {shxtest.Input(roomDial, 0, 1, 0), shxtest.Input(roomDial, 0, 4, 0x7fff)}, // 4 does not exist
		input(1, 4):  {shxtest.Input(onOff, 125, 0, 1000), shxtest.Input(onOff, 125, 0, 0)},
		output(0, 1): {shxtest.Output(47, 45, 100, 0), shxtest.Output(47, 45, 100, 52)},
		output(1, 8): {shxtest.Output(125, 100, 100, 0), shxtest.Output(125, 100, 100, 100)},
		name(113):    {shxtest.Name("Puffer")},
		name(123):    {shxtest.Name("Raum")},
		name(125):    {shxtest.Name("Wand")},
	}), startSupervisor(t, http.StatusOK, brokerReply(broker.address, "secret")),
		`[{"port": "Y0.1", "name": "Solar"}, {"port": "X0.16", "name": "Keller"}, {"port": "Y0.2", "name": "Ventil"}, {"port": "X1.2", "name": "Bad"}]`)

	const celsius = `"device_class":"temperature",`
	broker.expect(t, discoveryMessage(
		sensorComponent("x0_1", "X0.1", celsius, "°C"),
		sensorComponent("x0_16", "Keller", celsius, "°C"),
		sensorComponent("x0_7", "Puffer (X0.7)", celsius, "°C"),
		dialComponent("x1_1", "Raum (X1.1)"),
		sensorComponent("x1_1_adjustment", "Raum (X1.1) adjustment", "", "K"),
		dialComponent("x1_2", "Bad"),
		sensorComponent("x1_2_adjustment", "Bad adjustment", "", "K"),
		onOffComponent("x1_4", "Wand (X1.4)"),
		sensorComponent("y0_1", "Solar", "", "%"),
		onOffComponent("y0_2", "Ventil"),
		onOffComponent("y1_8", "Wand (Y1.8)"),
	),
		stateMessage(`,"x0_1":1.6,"x0_16":20,"x0_7":54.3,"x1_1":"Night","x1_1_adjustment":-0.1,"x1_2":"Day","x1_2_adjustment":0,"x1_4":"ON","y0_1":0,"y0_2":"OFF","y1_8":"OFF"`),
		onlineMessage)
	app.log.waitFor(t, "published")
	app.poll <- time.Time{}
	broker.expect(t, stateMessage(`,"x0_1":-2.3,"x0_16":20,"x0_7":null,"x1_1":"Off","x1_1_adjustment":2.2,"x1_2":null,"x1_2_adjustment":null,"x1_4":"OFF","y0_1":52,"y0_2":"OFF","y1_8":"ON"`))
	if err := app.stop(); err != nil {
		t.Error(err)
	}
	want := `level=INFO msg="opening the serial port" device=PORT baud_rate=57600 parity=none stop_bits=1
level=INFO msg="connected to the SHX" firmware=1.30
level=INFO msg="main screen" line1="SOLARier VULCANO SHX" line2="< System  Example  >"
level=WARN msg="skipping an input of an unknown type" port=X0.8 type=99
level=INFO msg="found the ports" entities=11
level=INFO msg="published to Home Assistant"
`
	if log := app.log.String(); log != want {
		t.Errorf("got log:\n%s\nwant:\n%s", log, want)
	}
	broker.drop(t)
	broker.expect(t, offlineMessage)
	// Home Assistant gets the retained messages when it starts later.
	if n := len(broker.Topics.Messages("homeassistant/#")) + len(broker.Topics.Messages("shx-mqtt/#")); n != 3 {
		t.Errorf("got %d retained messages, want 3", n)
	}
}

// After a reconnection, the app publishes the last state and not the first one.
func TestAppPublishesLastStateAfterReconnect(t *testing.T) {
	broker := startBroker(t)
	app := startApp(t, system(1, records{
		output(0, 1): {shxtest.Output(47, 100, 100, 0), shxtest.Output(47, 100, 100, 100)},
	}), startSupervisor(t, http.StatusOK, brokerReply(broker.address, "secret")), `[{"port": "Y1.1", "name": "Missing"}]`)
	discovery := discoveryMessage(onOffComponent("y0_1", "Y0.1"))
	broker.expect(t, discovery, stateMessage(`,"y0_1":"OFF"`), onlineMessage)
	app.log.waitFor(t, "published")
	app.log.waitFor(t, `msg="no entity for the port of a label" port=Y1.1`)
	app.poll <- time.Time{}
	broker.expect(t, stateMessage(`,"y0_1":"ON"`))
	broker.drop(t)
	broker.expect(t, discovery, stateMessage(`,"y0_1":"ON"`), onlineMessage)
	if err := app.stop(); err != nil {
		t.Error(err)
	}
}

// The app ends when the controller does not answer any more, so that the values
// become unavailable in Home Assistant.
func TestAppFailsWhenControllerIsLost(t *testing.T) {
	broker := startBroker(t)
	app := startApp(t, system(1, records{
		output(0, 1): {shxtest.Output(47, 100, 100, 0), ""},
	}), startSupervisor(t, http.StatusOK, brokerReply(broker.address, "secret")), `[]`)
	broker.expect(t, discoveryMessage(onOffComponent("y0_1", "Y0.1")), stateMessage(`,"y0_1":"OFF"`), onlineMessage)
	app.poll <- time.Time{}
	if err := <-app.done; err == nil || !strings.Contains(err.Error(), "read output record 0: no valid reply") {
		t.Errorf("got %v, want no valid reply", err)
	}
	broker.drop(t)
	broker.expect(t, offlineMessage)
}

// The Supervisor gives no token to an app with "supervisor_api_tcp: false", and
// otherwise both a token and a socket.
func TestAppFindsBrokerOverSocket(t *testing.T) {
	for name, token := range map[string]string{"without token": "", "with token": "token"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("SUPERVISOR_TOKEN", token)
			broker := startBroker(t)
			startSupervisorSocket(t, brokerReply(broker.address, "secret"))
			app := startApp(t, system(1, nil), supervisorURL, `[]`)
			broker.expect(t, discoveryMessage(), stateMessage(""), onlineMessage)
			if err := app.stop(); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestAppFailsWithoutBroker(t *testing.T) {
	broker := startBroker(t)
	for name, test := range map[string]struct {
		status      int
		reply, want string
	}{
		"no broker app":  {http.StatusBadRequest, `{"result": "error", "message": "Service not enabled"}`, "Service not enabled"},
		"not JSON":       {http.StatusBadGateway, "x", "502 Bad Gateway"},
		"wrong password": {http.StatusOK, brokerReply(broker.address, "WRONG"), "connect to the MQTT broker"},
	} {
		t.Run(name, func(t *testing.T) {
			app := startApp(t, system(1, nil), startSupervisor(t, test.status, test.reply), `[]`)
			err := <-app.done
			if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "WRONG") {
				t.Errorf("got %v, want %s", err, test.want)
			}
		})
	}
}

// The controller does not answer, and the app is stopped after the first request.
func TestAppStopsDuringRead(t *testing.T) {
	path, device := serialtest.NewPort(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stopped time.Time
	more := make(chan int, 1)
	go func() {
		request := make([]byte, 10)
		_, _ = io.ReadFull(device, request)
		stopped = time.Now()
		cancel()
		n, _ := io.ReadFull(device, request) // ends when the app closes the port
		more <- n
	}()
	if err := run(ctx, slog.New(slog.DiscardHandler), serialOptions(t, path), "unused", nil); err != nil {
		t.Errorf("got %v, want no error", err)
	}
	if n := <-more; n > 0 {
		t.Errorf("the app sent %d bytes after the stop", n)
	}
	if elapsed := time.Since(stopped); elapsed > 500*time.Millisecond {
		t.Errorf("took %v, want an immediate stop", elapsed)
	}
}

// The simulator fails the test if the app sends a second request.
func TestAppStopsOnOtherFirmware(t *testing.T) {
	err := <-startApp(t, shxtest.Replies{Firmware: []string{firmware120}}, "unused", `[]`).done
	if err == nil || !strings.Contains(err.Error(), "1.20 is not supported") {
		t.Errorf("got %v, want unsupported firmware", err)
	}
}

func TestReadOptions(t *testing.T) {
	got, err := readOptions(writeOptions(t, `{"device": "/dev/ttyUSB0", "baud_rate": "9600", "parity": "even", "stop_bits": "2", "labels": [{"port": "X0.1", "name": "Solar"}]}`))
	if err != nil || got.Device != "/dev/ttyUSB0" || got.BaudRate != "9600" || got.Parity != "even" || got.StopBits != "2" ||
		len(got.Labels) != 1 || got.labels()["X0.1"] != "Solar" {
		t.Errorf("got %v, %v", got, err)
	}
	for _, content := range []string{`{"device": null}`, `{}`, `{`} {
		if _, err := readOptions(writeOptions(t, content)); err == nil {
			t.Errorf("%s: no error", content)
		}
	}
}

// Each invalid value must reach the serial port, which rejects it.
func TestAppUsesSerialOptions(t *testing.T) {
	for want, opts := range map[string]options{
		`baud rate "x"`: {Device: "/missing", BaudRate: "x", Parity: "none", StopBits: "1"},
		`parity "x"`:    {Device: "/missing", BaudRate: "57600", Parity: "x", StopBits: "1"},
		`"x" stop bits`: {Device: "/missing", BaudRate: "57600", Parity: "none", StopBits: "x"},
	} {
		if _, err := openPort(slog.New(slog.DiscardHandler), opts); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want error with %s", err, want)
		}
	}
}

// Home Assistant offers the values in config.yaml, so the app must accept them all.
func TestAppSupportsAllValuesInConfig(t *testing.T) {
	config, err := os.ReadFile("../../config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	find := func(pattern string) string {
		match := regexp.MustCompile("(?m)^  " + pattern + "$").FindSubmatch(config)
		if match == nil {
			t.Fatalf("config.yaml has no %s", pattern)
		}
		return string(match[1])
	}
	defaults := serial.Config{
		BaudRate: find(`baud_rate: "(.*)"`), Parity: find(`parity: (\w+)`), StopBits: find(`stop_bits: "(.*)"`),
	}
	if want := (serial.Config{BaudRate: "57600", Parity: "none", StopBits: "1"}); defaults != want {
		t.Errorf("got defaults %v, want %v", defaults, want)
	}
	for option, set := range map[string]func(*serial.Config, string){
		"baud_rate": func(c *serial.Config, v string) { c.BaudRate = v },
		"parity":    func(c *serial.Config, v string) { c.Parity = v },
		"stop_bits": func(c *serial.Config, v string) { c.StopBits = v },
	} {
		for value := range strings.SplitSeq(find(option+`: list\((.*)\)`), "|") {
			c := defaults
			set(&c, value)
			// The values are checked before the port is opened.
			if _, err := serial.Open("/missing", c); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s %s: %v", option, value, err)
			}
		}
	}
}
