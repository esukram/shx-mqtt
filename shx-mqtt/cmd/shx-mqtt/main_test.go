package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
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
	"sync/atomic"
	"testing"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/serial"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/serial/serialtest"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx"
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
	return writeOptions(t, fmt.Sprintf(`{"device": %q, "serial": {"baud_rate": "57600", "parity": "none", "stop_bits": "1"}, "poll_interval": "30"}`, device))
}

// bootNoise is not a reply. The real controller also sends other data while it
// boots, but its content is not known.
const bootNoise = "\x00\x7f\x7f\x7f\x00\x08\x75\x4c\x00\x00\x00ok\xa2"

const firmware120 = "\x7f\x7f\x00\x08\x4c\x10\x00\x00\x00\x01\x14\x78"

type records = map[shxtest.Record][]string

// Each of these returns the record of a terminal: input(1, 9) is X1.9.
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
// Polls are the replies to the firmware requests after the one at the start.
func system(boards int, used records, polls ...string) shxtest.Replies {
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
		Firmware:   append([]string{shxtest.Firmware130}, polls...),
		Parameters: []string{shxtest.Parameters("SOLARier VULCANO SHX", "< System  Example  >")},
		Records:    all,
	}
}

// broker is an MQTT broker that accepts only the user "app" with the password "secret".
// It runs until the tests end, because closing it would wait for the app.
type broker struct {
	*mqtt.Server
	address  string
	messages chan string // "<topic> <payload>", in the order of arrival
	login    *loginHook
}

// loginHook checks the login, and rejects each one while reject is set.
type loginHook struct {
	auth.Hook
	reject   atomic.Bool
	rejected atomic.Int32 // number of logins rejected because of reject

	rejectCommands atomic.Bool // rejects subscriptions to the topics of commands
}

func (h *loginHook) OnConnectAuthenticate(client *mqtt.Client, packet packets.Packet) bool {
	if h.reject.Load() {
		h.rejected.Add(1)
		return false
	}
	return h.Hook.OnConnectAuthenticate(client, packet)
}

func (h *loginHook) OnACLCheck(client *mqtt.Client, topic string, write bool) bool {
	if h.rejectCommands.Load() && !write && strings.HasSuffix(topic, "/set") {
		return false
	}
	return h.Hook.OnACLCheck(client, topic, write)
}

func startBroker(t *testing.T) broker {
	t.Helper()
	b := broker{
		// Its own $SYS messages would mix with those of the app.
		Server: mqtt.New(&mqtt.Options{
			InlineClient: true, SysTopicResendInterval: 3600, Logger: slog.New(slog.DiscardHandler),
		}),
		messages: make(chan string, 100),
		login:    new(loginHook),
	}
	listener := listeners.NewTCP(listeners.Config{ID: "tcp", Address: "127.0.0.1:0"})
	rules := &auth.Options{Ledger: &auth.Ledger{Auth: auth.AuthRules{{Username: "app", Password: "secret", Allow: true}}}}
	for _, err := range []error{
		b.AddHook(b.login, rules),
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

// expect waits for the next messages, which must be exactly want.
func (b broker) expect(t *testing.T, want ...string) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for _, want := range want {
		select {
		case got := <-b.messages:
			if got != want {
				t.Fatalf("got message:\n%s\nwant:\n%s", got, want)
			}
		case <-timeout:
			t.Fatalf("missing message: %s", want)
		}
	}
}

// expectAfterReconnect is like expect after the library has connected again by
// itself: a message can then arrive twice, and the will at any time.
func (b broker) expectAfterReconnect(t *testing.T, want ...string) {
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

// drop breaks the connection of the app.
func (b broker) drop(t *testing.T) {
	t.Helper()
	client, ok := b.Clients.Get("shx-mqtt")
	if !ok || client.Closed() {
		t.Fatal("the app is not connected as shx-mqtt")
	}
	_ = client.Net.Conn.Close()
}

// reply is a reply of the Supervisor.
type reply struct {
	status int
	body   string
}

// startSupervisor simulates the Supervisor API over TCP. Each request gets the
// next reply, and then always the last one. It returns its URL.
func startSupervisor(t *testing.T, replies ...reply) (url string) {
	t.Helper()
	t.Setenv("SUPERVISOR_TOKEN", "token")
	t.Setenv("SUPERVISOR_SOCKET", filepath.Join(t.TempDir(), "missing.sock"))
	server := httptest.NewServer(supervisor(t, "Bearer token", replies...))
	t.Cleanup(server.Close)
	return server.URL
}

// startSupervisorSocket simulates the Supervisor API on a Unix socket. It fails
// the test if the app sends a token.
func startSupervisorSocket(t *testing.T, replies ...reply) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "supervisor.sock")
	t.Setenv("SUPERVISOR_SOCKET", path)
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: supervisor(t, "", replies...)}}
	server.Start()
	t.Cleanup(server.Close)
}

func supervisor(t *testing.T, authorization string, replies ...reply) http.HandlerFunc {
	var mutex sync.Mutex
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != authorization {
			t.Errorf("unexpected authorization: %s %v", r.URL, r.Header)
		}
		mutex.Lock()
		defer mutex.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /addons/self/info":
			_, _ = io.WriteString(w, `{"result": "ok", "data": {"options": {}}}`)
			return
		case "POST /addons/self/options":
			_, _ = io.WriteString(w, `{"result": "ok", "data": {}}`)
			return
		case "GET /services/mqtt":
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		w.WriteHeader(replies[0].status)
		_, _ = io.WriteString(w, replies[0].body)
		if len(replies) > 1 {
			replies = replies[1:]
		}
	}
}

// brokerReply is the reply of the Supervisor for a broker at address.
func brokerReply(address, password string) reply {
	host, port, _ := strings.Cut(address, ":")
	return reply{http.StatusOK, fmt.Sprintf(`{"result": "ok", "data": {"host": %q, "port": %s, "ssl": false, "username": "app", "password": %q, "protocol": "3.1.1", "addon": "core_mosquitto"}}`,
		host, port, password)}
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

// serialPort is a serial port that the controller can appear on and disappear
// from, as with a USB adapter.
type serialPort struct {
	path   string
	device *os.File
}

func newSerialPort(t *testing.T) *serialPort {
	t.Helper()
	return &serialPort{path: filepath.Join(t.TempDir(), "port")}
}

func (p *serialPort) plugIn(t *testing.T, replies shxtest.Replies) {
	t.Helper()
	path, device := serialtest.NewPort(t)
	shxtest.Start(t, device, replies)
	p.device = device
	if err := os.Symlink(path, p.path); err != nil {
		t.Fatal(err)
	}
}

func (p *serialPort) unplug(t *testing.T) {
	t.Helper()
	if err := os.Remove(p.path); err != nil {
		t.Fatal(err)
	}
	_ = p.device.Close()
}

// app is a running app with a simulated controller. Its log has no times,
// PORT as the device, and DURATION as each duration.
type app struct {
	port   *serialPort
	log    *logBuffer
	poll   chan<- time.Time
	delays <-chan time.Duration
	retry  chan<- time.Time
	stop   func() error
	done   <-chan error
}

// startApp starts the app on a simulated serial port. It polls only when the
// test sends to poll. After a failure, it sends the delay to delays and waits
// until the test sends to retry. Labels are the option as JSON. Other options can
// follow it. The data of the app is next to the port.
func startApp(t *testing.T, replies shxtest.Replies, supervisorURL, labels string) app {
	t.Helper()
	port := newSerialPort(t)
	port.plugIn(t, replies)
	return startAppOn(t, port, supervisorURL, labels)
}

func startAppOn(t *testing.T, port *serialPort, supervisorURL, labels string) app {
	t.Helper()
	options := filepath.Join(filepath.Dir(port.path), "options.json")
	if err := os.WriteFile(options, fmt.Appendf(nil,
		`{"device": %q, "serial": {"baud_rate": "57600", "parity": "none", "stop_bits": "1"}, "poll_interval": "30", "labels": %s}`, port.path, labels), 0o600); err != nil {
		t.Fatal(err)
	}
	return startAppWith(t, port, supervisorURL, options)
}

// startAppWith is like startAppOn, but with the path of all options. The data of
// the app is next to them.
func startAppWith(t *testing.T, port *serialPort, supervisorURL, options string) app {
	t.Helper()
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
			case "duration":
				return slog.String("duration", "DURATION")
			}
			return a
		},
	})
	done := make(chan error, 1)
	poll := make(chan time.Time)
	delays := make(chan time.Duration, 100)
	retry := make(chan time.Time)
	after := func(d time.Duration) <-chan time.Time {
		if d == quietTime { // none of the delays has this length
			return time.After(0)
		}
		delays <- d
		return retry
	}
	tick := func(time.Duration) <-chan time.Time { return poll }
	go func() { done <- run(ctx, slog.New(handler), options, supervisorURL, tick, after) }()
	return app{port: port, log: log, poll: poll, delays: delays, retry: retry, done: done, stop: func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(time.Second):
			return errors.New("the app does not stop")
		}
	}}
}

// expectFailure waits until the app has failed and waits for want before it
// tries again.
func (a app) expectFailure(t *testing.T, want time.Duration) {
	t.Helper()
	select {
	case got := <-a.delays:
		if got != want {
			t.Fatalf("got delay %v, want %v", got, want)
		}
	case err := <-a.done:
		t.Fatalf("the app ended: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatalf("no failure, log:\n%s", a.log)
	}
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
		input(0, 1):  {shxtest.Input(temperature, 12, 0, 215), shxtest.Input(temperature, 12, 0, -50)}, // a built-in name
		input(0, 8):  {shxtest.Input(99, 140, 0, 0)},
		input(0, 9):  {shxtest.Input(temperature, 0, 0, 234)},
		input(0, 10): {shxtest.Input(99, 0, 0, 234)},
		input(0, 11): {shxtest.Input(roomDial, 0, 1, -1)},
		input(0, 14): {shxtest.Input(temperature, 140, 0, 300), shxtest.Input(temperature, 140, 0, 0x7fff)},
		input(0, 16): {shxtest.Input(temperature, 0, 0, 200)}, // only a label
		// A poll must read a room dial only once for both of its entities.
		input(1, 5):  {shxtest.Input(roomDial, 141, 2, -1), shxtest.Input(roomDial, 141, 3, 20), shxtest.Unexpected},
		input(1, 6):  {shxtest.Input(roomDial, 0, 1, 0), shxtest.Input(roomDial, 0, 4, 0x7fff), shxtest.Unexpected}, // 4 does not exist
		input(1, 9):  {shxtest.Input(onOff, 142, 0, 1000), shxtest.Input(onOff, 142, 0, 0)},
		output(0, 1): {shxtest.Output(20, 30, 100, 0), shxtest.Output(20, 30, 100, 52)},
		output(0, 3): {shxtest.Output(0, 30, 100, 52)},
		output(1, 5): {shxtest.Output(142, 100, 100, 0), shxtest.Output(142, 100, 100, 100)},
		name(140):    {shxtest.Name("Name A")},
		name(141):    {shxtest.Name("Name B")},
		name(142):    {shxtest.Name("Name C")},
	}, shxtest.Firmware130), startSupervisor(t, brokerReply(broker.address, "secret")),
		`[{"port": "Y0.1", "name": "Label A"}, {"port": "X0.16", "name": "Label B"}, {"port": "Y0.2", "name": "Label C"}, {"port": "X1.6", "name": "Label D"}]`)

	const celsius = `"device_class":"temperature",`
	broker.expect(t, discoveryMessage(
		sensorComponent("x0_1", "X0.1", celsius, "°C"),
		sensorComponent("x0_14", "Name A (X0.14)", celsius, "°C"),
		sensorComponent("x0_16", "Label B", celsius, "°C"),
		dialComponent("x1_5", "Name B (X1.5)"),
		sensorComponent("x1_5_adjustment", "Name B (X1.5) adjustment", "", "K"),
		dialComponent("x1_6", "Label D"),
		sensorComponent("x1_6_adjustment", "Label D adjustment", "", "K"),
		onOffComponent("x1_9", "Name C (X1.9)"),
		sensorComponent("y0_1", "Label A", "", "%"),
		onOffComponent("y0_2", "Label C"),
		onOffComponent("y1_5", "Name C (Y1.5)"),
	),
		stateMessage(`,"x0_1":21.5,"x0_14":30,"x0_16":20,"x1_5":"Night","x1_5_adjustment":-0.1,"x1_6":"Day","x1_6_adjustment":0,"x1_9":"ON","y0_1":0,"y0_2":"OFF","y1_5":"OFF"`),
		onlineMessage)
	app.log.waitFor(t, "published")
	app.poll <- time.Time{}
	broker.expect(t, stateMessage(`,"x0_1":-5,"x0_14":null,"x0_16":20,"x1_5":"Off","x1_5_adjustment":2,"x1_6":null,"x1_6_adjustment":null,"x1_9":"OFF","y0_1":52,"y0_2":"OFF","y1_5":"ON"`))
	if err := app.stop(); err != nil {
		t.Error(err)
	}
	want := `level=INFO msg="read the options" poll_interval=30s filter_temperatures=false
level=INFO msg="opening the serial port" device=PORT baud_rate=57600 parity=none stop_bits=1
level=INFO msg="connected to the SHX" firmware=1.30
level=INFO msg="main screen" line1="SOLARier VULCANO SHX" line2="< System  Example  >"
level=WARN msg="skipping an input of an unknown type" port=X0.8 type=99
level=INFO msg="port without a name" port=X0.9 kind=temperature value=23.4
level=INFO msg="port without a name" port=X0.11 kind="room dial" value=Day
level=INFO msg="port without a name" port=Y0.3 kind=percentage value=52
level=INFO msg="port without a name" port=Y0.4 kind=on/off value=false
level=INFO msg="port without a name" port=Y0.5 kind=on/off value=false
level=INFO msg="port without a name" port=Y0.6 kind=on/off value=false
level=INFO msg="port without a name" port=Y0.7 kind=on/off value=false
level=INFO msg="port without a name" port=Y0.8 kind=on/off value=false
level=INFO msg="port without a name" port=Y1.1 kind=on/off value=false
level=INFO msg="port without a name" port=Y1.2 kind=on/off value=false
level=INFO msg="port without a name" port=Y1.3 kind=on/off value=false
level=INFO msg="port without a name" port=Y1.4 kind=on/off value=false
level=INFO msg="port without a name" port=Y1.6 kind=on/off value=false
level=INFO msg="port without a name" port=Y1.7 kind=on/off value=false
level=INFO msg="port without a name" port=Y1.8 kind=on/off value=false
level=INFO msg="found the ports" entities=11
level=INFO msg="updated the labels in the app options"
level=INFO msg="published to Home Assistant"
level=INFO msg="finished the first poll" duration=DURATION
`
	if log := app.log.String(); log != want {
		t.Errorf("got log:\n%s\nwant:\n%s", log, want)
	}
	broker.expect(t, offlineMessage)
	// Home Assistant gets the retained messages when it starts later.
	if n := len(broker.Topics.Messages("homeassistant/#")) + len(broker.Topics.Messages("shx-mqtt/#")); n != 3 {
		t.Errorf("got %d retained messages, want 3", n)
	}
}

// Without the option, the app must publish what the controller sends. The option
// must not delay the adjustment of a room dial, or mix the values of two inputs.
func TestAppFiltersTemperatures(t *testing.T) {
	for option, want := range map[string][]string{
		"false": {"20", "20.6", "20.6", "20.6", "20.6"},
		"true":  {"20", "20", "20", "20", "20.6"},
	} {
		t.Run(option, func(t *testing.T) {
			broker := startBroker(t)
			port := newSerialPort(t)
			port.plugIn(t, system(1, records{
				input(0, 1): {shxtest.Input(temperature, 12, 0, 200), shxtest.Input(temperature, 12, 0, 206)},
				input(0, 2): {shxtest.Input(roomDial, 12, 0, 0), shxtest.Input(roomDial, 12, 0, 5)},
				input(0, 3): {shxtest.Input(temperature, 12, 0, 205)},
			}, shxtest.Firmware130, shxtest.Firmware130, shxtest.Firmware130, shxtest.Firmware130))
			app := startAppWith(t, port, startSupervisor(t, brokerReply(broker.address, "secret")), writeOptions(t, fmt.Sprintf(
				`{"device": %q, "serial": {"baud_rate": "57600", "parity": "none", "stop_bits": "1"}, "poll_interval": "30", "filter_temperatures": %s}`, port.path, option)))
			state := func(temperature, adjustment string) string {
				return stateMessage(fmt.Sprintf(`,"x0_1":%s,"x0_2":"Auto","x0_2_adjustment":%s,"x0_3":20.5`, temperature, adjustment))
			}
			broker.expect(t, discoveryMessage(
				sensorComponent("x0_1", "X0.1", `"device_class":"temperature",`, "°C"),
				dialComponent("x0_2", "X0.2"),
				sensorComponent("x0_2_adjustment", "X0.2 adjustment", "", "K"),
				sensorComponent("x0_3", "X0.3", `"device_class":"temperature",`, "°C"),
			), state(want[0], "0"), onlineMessage)
			for _, temperature := range want[1:] {
				app.poll <- time.Time{}
				broker.expect(t, state(temperature, "0.5"))
			}
			if err := app.stop(); err != nil {
				t.Error(err)
			}
		})
	}
}

// The stored options are newer than those that the app has read at its start, and
// have a secret. The app must change only the labels, and write only a change.
func TestAppFillsLabels(t *testing.T) {
	const filled = `{"options":{"device":"!secret port","labels":[` +
		`{"port":"Y0.1","shx_name":"Name D","name":"Label A"},{"port":"X0.1"}]}}`
	for name, test := range map[string]struct {
		labels string // at the start of the app
		output string // the name of Y0.1 in Home Assistant
		stored string
		status int
		want   []string // the bodies of the writes
		log    string
	}{
		"new":        {`[{"port": "Y0.1", "name": "Label A"}]`, "Label A", `{"device": "!secret port", "labels": [{"port": "Y0.1", "name": "Label A"}]}`, http.StatusOK, []string{filled}, "updated the labels"},
		"unchanged":  {`[]`, "Name D (Y0.1)", `{"labels": [{"port": "Y0.1", "shx_name": "Name D"}, {"port": "X0.1"}]}`, http.StatusOK, nil, "published"},
		"refused":    {`[]`, "Name D (Y0.1)", `{"device": "!secret port", "labels": [{"port": "Y0.1", "name": "Label A"}]}`, http.StatusBadRequest, []string{filled}, "could not add the names"},
		"no options": {`[]`, "Name D (Y0.1)", `null`, http.StatusOK, nil, "the reply has no options"},
	} {
		t.Run(name, func(t *testing.T) {
			broker := startBroker(t)
			writes := make(chan string, 10)
			others := supervisor(t, "Bearer token", brokerReply(broker.address, "secret"))
			mux := http.NewServeMux()
			mux.Handle("/", others)
			mux.HandleFunc("GET /addons/self/info", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"result": "ok", "data": {"options": `+test.stored+`}}`)
			})
			mux.HandleFunc("POST /addons/self/options", func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				writes <- string(body)
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"result": "ok", "data": {}}`)
			})
			server := httptest.NewServer(mux)
			t.Cleanup(server.Close)
			t.Setenv("SUPERVISOR_TOKEN", "token")
			t.Setenv("SUPERVISOR_SOCKET", "/missing")

			controller := oneOutput(140, []int16{0})
			controller.Records[input(0, 1)] = []string{shxtest.Input(temperature, 12, 0, 200)} // a built-in name
			app := startApp(t, controller, server.URL, test.labels)
			broker.expect(t, discoveryMessage(
				sensorComponent("x0_1", "X0.1", `"device_class":"temperature",`, "°C"),
				onOffComponent("y0_1", test.output),
			), stateMessage(`,"x0_1":20,"y0_1":"OFF"`), onlineMessage)
			app.log.waitFor(t, test.log)
			if err := app.stop(); err != nil {
				t.Error(err)
			}
			close(writes)
			var got []string
			for body := range writes {
				got = append(got, body)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("got writes %q, want %q", got, test.want)
			}
		})
	}
}

func TestMergeLabels(t *testing.T) {
	named := []label{{Port: "X0.1"}, {Port: "X0.14", SHXName: "Name A"}, {Port: "Y0.1", SHXName: "Name D"}}
	got := mergeLabels([]label{
		{Port: "Y0.1", SHXName: "Old", Name: "Label A"},
		{Port: "X0.16", Name: "Label B"},                 // only a label
		{Port: "Y1.1", SHXName: "Gone", Name: "Label C"}, // the second board is gone
		{Port: "Y1.2", SHXName: "Gone"},
		{Name: "No port"},
		{Port: "Y0.1", Name: "Twice"},
	}, named)
	want := []label{
		{Port: "Y0.1", SHXName: "Name D", Name: "Label A"},
		{Port: "X0.16", Name: "Label B"},
		{Port: "Y1.1", Name: "Label C"},
		{Name: "No port"},
		{Port: "Y0.1", SHXName: "Name D", Name: "Twice"},
		{Port: "X0.1"},
		{Port: "X0.14", SHXName: "Name A"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if again := mergeLabels(got, named); !slices.Equal(again, got) {
		t.Errorf("the second merge changes the labels: %v", again)
	}
}

// After a reconnection, the app publishes the last state and not the first one.
func TestAppPublishesLastStateAfterReconnect(t *testing.T) {
	broker := startBroker(t)
	app := startApp(t, system(1, records{
		output(0, 1): {shxtest.Output(20, 100, 100, 0), shxtest.Output(20, 100, 100, 100)},
	}, shxtest.Firmware130), startSupervisor(t, brokerReply(broker.address, "secret")), `[{"port": "Y1.1", "name": "Missing"}]`)
	discovery := discoveryMessage(onOffComponent("y0_1", "Y0.1"))
	broker.expect(t, discovery, stateMessage(`,"y0_1":"OFF"`), onlineMessage)
	app.log.waitFor(t, "published")
	app.log.waitFor(t, `msg="no entity for the port of a label" port=Y1.1`)
	app.poll <- time.Time{}
	broker.expect(t, stateMessage(`,"y0_1":"ON"`))
	broker.drop(t)
	broker.expectAfterReconnect(t, discovery, stateMessage(`,"y0_1":"ON"`), onlineMessage)
	if err := app.stop(); err != nil {
		t.Error(err)
	}
}

// The broker login can change while the app runs. The log must say so once, and
// not in each attempt.
func TestAppLogsRejectedReconnect(t *testing.T) {
	broker := startBroker(t)
	app := startApp(t, oneOutput(20, []int16{0}), startSupervisor(t, brokerReply(broker.address, "secret")), `[]`)
	broker.expect(t, outputMessages...)
	app.log.waitFor(t, "published")
	broker.login.reject.Store(true)
	broker.drop(t)
	for start := time.Now(); broker.login.rejected.Load() < 2; time.Sleep(time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatalf("the app does not try again, log:\n%s", app.log)
		}
	}
	broker.login.reject.Store(false)
	broker.expectAfterReconnect(t, outputMessages...)
	if err := app.stop(); err != nil {
		t.Error(err)
	}
	log := app.log.String()
	const want = `restart the app to load the current one" error="not Authorized"`
	if strings.Count(log, want) != 1 || strings.Count(log, "cannot reconnect") != 1 || strings.Contains(log, "secret") {
		t.Errorf("want %s once and no password in the log:\n%s", want, log)
	}
}

// oneOutput is a controller with only the port Y0.1, which has the name ID
// nameID and these values in percent at the reads. Polls are as in system.
func oneOutput(nameID byte, values []int16, polls ...string) shxtest.Replies {
	var entries []string
	for _, value := range values {
		entries = append(entries, shxtest.Output(nameID, 100, 100, value))
	}
	return system(1, records{output(0, 1): entries, name(140): {shxtest.Name("Name D")}}, polls...)
}

var (
	outputMessages = []string{discoveryMessage(onOffComponent("y0_1", "Y0.1")), stateMessage(`,"y0_1":"OFF"`), onlineMessage}
	// The same controller after the owner has set a name.
	renamedMessages = []string{discoveryMessage(onOffComponent("y0_1", "Name D (Y0.1)")), stateMessage(`,"y0_1":"ON"`), onlineMessage}
)

// When the controller does not answer any more, the values become unavailable.
// They come back with fresh values, and with what has changed in the meantime.
func TestAppRecoversWhenControllerIsSilent(t *testing.T) {
	lostDuringPoll := oneOutput(20, []int16{0}, shxtest.Firmware130)
	lostDuringPoll.Records[output(0, 1)] = append(lostDuringPoll.Records[output(0, 1)], "")
	for name, test := range map[string]struct {
		controller shxtest.Replies
		want       string
	}{
		"before a poll": {oneOutput(20, []int16{0}, "", bootNoise, bootNoise), "read firmware version: no valid reply"},
		"during a poll": {lostDuringPoll, "read output record 0: no valid reply"},
	} {
		t.Run(name, func(t *testing.T) {
			broker := startBroker(t)
			app := startApp(t, test.controller, startSupervisor(t, brokerReply(broker.address, "secret")), `[]`)
			broker.expect(t, outputMessages...)
			app.poll <- time.Time{}
			app.expectFailure(t, time.Second)
			for _, want := range []string{test.want, "delay=1s", "baud_rate, parity and stop_bits"} {
				app.log.waitFor(t, want)
			}
			broker.expect(t, offlineMessage)

			app.port.unplug(t)
			rebooted := oneOutput(140, []int16{100})
			rebooted.Firmware[0] = bootNoise + rebooted.Firmware[0]
			app.port.plugIn(t, rebooted)
			app.retry <- time.Time{}
			broker.expect(t, renamedMessages...)
			if err := app.stop(); err != nil {
				t.Error(err)
			}
			broker.expect(t, offlineMessage)
		})
	}
}

// The first attempt fails before it has read all ports. The next one logs only the
// ports that are not in the log yet.
func TestAppLogsUnnamedPortsOnce(t *testing.T) {
	broker := startBroker(t)
	lostDuringStart := system(1, records{
		input(0, 1): {shxtest.Input(temperature, 0, 0, 200)},
		input(0, 2): {""},
	})
	app := startApp(t, lostDuringStart, startSupervisor(t, brokerReply(broker.address, "secret")), `[]`)
	app.expectFailure(t, time.Second)
	app.port.unplug(t)
	app.port.plugIn(t, system(1, records{
		input(0, 1): {shxtest.Input(temperature, 0, 0, 210)},
		input(0, 2): {shxtest.Input(onOff, 0, 0, 1000)},
	}))
	app.retry <- time.Time{}
	app.log.waitFor(t, "published")
	if err := app.stop(); err != nil {
		t.Error(err)
	}
	var got []string
	for line := range strings.Lines(app.log.String()) {
		if input, found := strings.CutPrefix(line, `level=INFO msg="port without a name" port=X`); found {
			got = append(got, input)
		}
	}
	if want := []string{"0.1 kind=temperature value=20\n", "0.2 kind=on/off value=true\n"}; !slices.Equal(got, want) {
		t.Errorf("got inputs %q, want %q", got, want)
	}
}

// The reads are only known to be safe for the supported firmware. The simulator
// fails the test if the app reads anything else.
func TestAppFailsWhenFirmwareChanges(t *testing.T) {
	broker := startBroker(t)
	controller := oneOutput(20, []int16{0}, firmware120)
	controller.Records[output(0, 1)] = append(controller.Records[output(0, 1)], shxtest.Unexpected)
	app := startApp(t, controller, startSupervisor(t, brokerReply(broker.address, "secret")), `[]`)
	broker.expect(t, outputMessages...)
	app.poll <- time.Time{}
	expectOtherFirmware(t, app)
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
			app := startApp(t, oneOutput(20, []int16{0}), supervisorURL, `[]`)
			broker.expect(t, outputMessages...)
			if err := app.stop(); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestAppFailsWhenControllerReturnsWithOtherFirmware(t *testing.T) {
	broker := startBroker(t)
	app := startApp(t, oneOutput(20, []int16{0}), startSupervisor(t, brokerReply(broker.address, "secret")), `[]`)
	broker.expect(t, outputMessages...)
	app.port.unplug(t)
	app.poll <- time.Time{}
	app.expectFailure(t, time.Second)
	app.port.plugIn(t, shxtest.Replies{Firmware: []string{firmware120}})
	app.retry <- time.Time{}
	expectOtherFirmware(t, app)
	broker.expect(t, offlineMessage)
}

// The simulator fails the test if the app sends a second request.
func TestAppFailsOnOtherFirmware(t *testing.T) {
	expectOtherFirmware(t, startApp(t, shxtest.Replies{Firmware: []string{firmware120}}, "unused", `[]`))
}

func expectOtherFirmware(t *testing.T, app app) {
	t.Helper()
	select {
	case err := <-app.done:
		if err == nil || !strings.Contains(err.Error(), "firmware version 1.20 is not supported, only 1.30") {
			t.Errorf("got %v, want unsupported firmware", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the app did not end, log:\n%s", app.log)
	}
}

func TestAppFailsOnInvalidOptions(t *testing.T) {
	for name, options := range map[string]string{
		"not JSON":      `{`,
		"no device":     `{"device": null}`,
		"baud rate":     `{"device": "/missing", "serial": {"baud_rate": "1", "parity": "none", "stop_bits": "1"}, "poll_interval": "30"}`,
		"poll interval": `{"device": "/missing", "serial": {"baud_rate": "57600", "parity": "none", "stop_bits": "1"}, "poll_interval": "10"}`,
	} {
		t.Run(name, func(t *testing.T) {
			after := func(time.Duration) <-chan time.Time {
				t.Error("the app tries again")
				return time.After(0)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if err := run(ctx, slog.New(slog.DiscardHandler), writeOptions(t, options), "unused", time.Tick, after); err == nil {
				t.Error("no error")
			}
		})
	}
}

// Some drivers keep the old parameters after a temporary USB error, without an
// error from the system call. A pseudo terminal does the same with a parity.
func TestAppTriesAgainWhenDriverIgnoresOptions(t *testing.T) {
	path, _ := serialtest.NewPort(t)
	options := writeOptions(t, fmt.Sprintf(`{"device": %q, "serial": {"baud_rate": "57600", "parity": "even", "stop_bits": "1"}, "poll_interval": "30"}`, path))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	log := new(logBuffer)
	after := func(time.Duration) <-chan time.Time {
		cancel()
		return nil
	}
	if err := run(ctx, slog.New(slog.NewTextHandler(log, nil)), options, "unused", time.Tick, after); err != nil {
		t.Errorf("the app ended: %v", err)
	}
	if want := "did not apply the baud rate, parity or stop bits"; !strings.Contains(log.String(), want) {
		t.Errorf("%q is not in the log:\n%s", want, log)
	}
}

// After a power cut, the app can start before the broker.
func TestAppWaitsForBroker(t *testing.T) {
	broker := startBroker(t)
	web := httptest.NewUnstartedServer(nil)
	web.Config.ErrorLog = log.New(io.Discard, "", 0)
	web.StartTLS()
	t.Cleanup(web.Close)
	tls := brokerReply(web.Listener.Addr().String(), "secret")
	tls.body = strings.Replace(tls.body, `"ssl": false`, `"ssl": true`, 1)
	for name, test := range map[string]struct {
		first reply
		want  string
	}{
		"no broker app":       {reply{http.StatusBadRequest, `{"result": "error", "message": "Service not enabled"}`}, "Service not enabled"},
		"not JSON":            {reply{http.StatusBadGateway, "x"}, "502 Bad Gateway"},
		"wrong password":      {brokerReply(broker.address, "WRONG"), "connect to the MQTT broker"},
		"nothing listens":     {brokerReply("127.0.0.1:1", "secret"), "connection refused"},
		"unknown certificate": {tls, "certificate"},
	} {
		t.Run(name, func(t *testing.T) {
			app := startApp(t, oneOutput(20, []int16{0}), startSupervisor(t, test.first, brokerReply(broker.address, "secret")), `[]`)
			app.expectFailure(t, time.Second)
			app.port.unplug(t)
			app.port.plugIn(t, oneOutput(20, []int16{0}))
			app.retry <- time.Time{}
			broker.expect(t, outputMessages...)
			if err := app.stop(); err != nil {
				t.Error(err)
			}
			broker.expect(t, offlineMessage)
			if log := app.log.String(); !strings.Contains(log, test.want) || strings.Contains(log, "WRONG") {
				t.Errorf("want %s in the log:\n%s", test.want, log)
			}
		})
	}
}

// The delay starts again only after the app has worked for a while. Otherwise a
// controller that always fails soon after the start would get a retry each second.
func TestAppDelaysRetries(t *testing.T) {
	broker := startBroker(t)
	app := startAppOn(t, newSerialPort(t), startSupervisor(t, brokerReply(broker.address, "secret")), `[]`)
	for _, seconds := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		app.expectFailure(t, seconds*time.Second)
		app.retry <- time.Time{}
	}
	app.expectFailure(t, time.Minute)

	next := stateMessage(`,"y0_1":"ON"`)
	for _, test := range []struct {
		polls int
		want  time.Duration
	}{{2, time.Minute}, {3, time.Second}} {
		app.port.plugIn(t, oneOutput(20, []int16{0, 100}, slices.Repeat([]string{shxtest.Firmware130}, test.polls)...))
		app.retry <- time.Time{}
		broker.expect(t, outputMessages...)
		for range test.polls {
			app.poll <- time.Time{}
			broker.expect(t, next)
		}
		app.port.unplug(t)
		app.poll <- time.Time{}
		app.expectFailure(t, test.want)
		if got, want := strings.Contains(app.log.String(), "stable again"), test.polls == 3; got != want {
			t.Errorf("after %d polls: recovery in the log: %v, want %v", test.polls, got, want)
		}
		broker.expect(t, offlineMessage)
	}
	if err := app.stop(); err != nil {
		t.Errorf("stop during a wait: %v", err)
	}
}

// The controller is lost while the library tries to connect to the broker again.
// This must not bring back the old values.
func TestAppStaysOfflineWhenBrokerReturns(t *testing.T) {
	broker := startBroker(t)
	app := startApp(t, oneOutput(20, []int16{0}), startSupervisor(t, brokerReply(broker.address, "secret")), `[]`)
	broker.expect(t, outputMessages...)
	app.log.waitFor(t, "published")
	broker.login.reject.Store(true)
	broker.drop(t)
	broker.expect(t, offlineMessage)
	app.log.waitFor(t, "lost the connection to the MQTT broker")
	app.port.unplug(t)
	app.poll <- time.Time{}
	app.expectFailure(t, time.Second)
	broker.login.reject.Store(false)
	// The library would connect again after 1 second.
	select {
	case got := <-broker.messages:
		t.Fatalf("got message during the outage: %s", got)
	case <-time.After(1500 * time.Millisecond):
	}

	app.port.plugIn(t, oneOutput(140, []int16{100}))
	app.retry <- time.Time{}
	broker.expect(t, renamedMessages...)
	if err := app.stop(); err != nil {
		t.Error(err)
	}
	broker.expect(t, offlineMessage)
}

// The broker accepts the connection but does not answer. The app must close it
// at once: the broker could still accept it later, with the client ID of the app.
func TestAppStopsDuringBrokerConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	app := startApp(t, oneOutput(20, []int16{0}), startSupervisor(t, brokerReply(listener.Addr().String(), "secret")), `[]`)
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	if err := app.stop(); err != nil {
		t.Error(err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, conn); errors.Is(err, os.ErrDeadlineExceeded) {
		t.Error("the connection is still open")
	}
}

// The controller does not answer, and the app is stopped after the first request.
func TestAppStopsDuringRead(t *testing.T) {
	path, device := serialtest.NewPort(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var quiet, stopped time.Time // the start of the quiet time, and the first request
	const short = 200 * time.Millisecond
	after := func(d time.Duration) <-chan time.Time {
		if d != quietTime {
			t.Errorf("got a delay of %v, want only the quiet time", d)
		}
		quiet = time.Now()
		return time.After(short)
	}
	more := make(chan int, 1)
	go func() {
		request := make([]byte, 10)
		_, _ = io.ReadFull(device, request)
		stopped = time.Now()
		cancel()
		n, _ := io.ReadFull(device, request) // ends when the app closes the port
		more <- n
	}()
	if err := run(ctx, slog.New(slog.DiscardHandler), serialOptions(t, path), "unused", time.Tick, after); err != nil {
		t.Errorf("got %v, want no error", err)
	}
	if quiet.IsZero() || stopped.Sub(quiet) < short {
		t.Error("the app did not wait for the quiet time before the first telegram")
	}
	if n := <-more; n > 0 {
		t.Errorf("the app sent %d bytes after the stop", n)
	}
	if elapsed := time.Since(stopped); elapsed > 500*time.Millisecond {
		t.Errorf("took %v, want an immediate stop", elapsed)
	}
}

func TestReadOptions(t *testing.T) {
	got, err := readOptions(writeOptions(t, `{"device": "/dev/ttyUSB0", "serial": {"baud_rate": "9600", "parity": "even", "stop_bits": "2"}, "labels": [{"port": "X0.1", "name": "Label A"}, {"port": "X0.1", "shx_name": "Name A"}]}`))
	if err != nil || got.Device != "/dev/ttyUSB0" || got.Serial != (serialSettings{BaudRate: "9600", Parity: "even", StopBits: "2"}) ||
		len(got.labels()) != 1 || got.labels()["X0.1"] != "Label A" {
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
		`baud rate "x"`: {Device: "/missing", Serial: serialSettings{BaudRate: "x", Parity: "none", StopBits: "1"}},
		`parity "x"`:    {Device: "/missing", Serial: serialSettings{BaudRate: "57600", Parity: "x", StopBits: "1"}},
		`"x" stop bits`: {Device: "/missing", Serial: serialSettings{BaudRate: "57600", Parity: "none", StopBits: "x"}},
	} {
		if _, err := openPort(slog.New(slog.DiscardHandler), opts); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want error with %s", err, want)
		}
	}
}

func TestAppUsesPollInterval(t *testing.T) {
	for option, want := range map[string]time.Duration{"15": 15 * time.Second, "30": 30 * time.Second} {
		ctx, cancel := context.WithCancel(t.Context())
		var got time.Duration
		tick := func(d time.Duration) <-chan time.Time {
			got = d
			cancel()
			return nil
		}
		options := writeOptions(t, fmt.Sprintf(
			`{"device": "/missing", "serial": {"baud_rate": "57600", "parity": "none", "stop_bits": "1"}, "poll_interval": %q}`, option))
		if err := run(ctx, slog.New(slog.DiscardHandler), options, "unused", tick, time.After); err != nil || got != want {
			t.Errorf("%s: got %v, %v, want %v", option, got, err, want)
		}
		cancel()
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
	var ports []string
	for board := range 2 {
		for number := 1; number <= shx.InputsPerBoard; number++ {
			ports = append(ports, fmt.Sprintf("X%d.%d", board, number))
		}
		for number := 1; number <= shx.OutputsPerBoard; number++ {
			ports = append(ports, fmt.Sprintf("Y%d.%d", board, number))
		}
	}
	if got := find(`  - port: list\((.*)\)\?`); got != strings.Join(ports, "|") {
		t.Errorf("got ports %s, want %v", got, ports)
	}
	if got := find(`poll_interval: "(.*)"`); got != "30" {
		t.Errorf("got default poll interval %s, want 30", got)
	}
	if got := find(`poll_interval: list\((.*)\)`); got != "15|30" { // see TestAppUsesPollInterval
		t.Errorf("got poll intervals %s, want 15|30", got)
	}
	if got := find(`filter_temperatures: (.*)`); got != "false" {
		t.Errorf("got default %s for the filter, want false", got)
	}
	const group = `serial:\n(?:    .*\n)*    `
	defaults := serial.Config{
		BaudRate: find(group + `baud_rate: "(.*)"`), Parity: find(group + `parity: (\w+)`), StopBits: find(group + `stop_bits: "(.*)"`),
	}
	if want := (serial.Config{BaudRate: "57600", Parity: "none", StopBits: "1"}); defaults != want {
		t.Errorf("got defaults %v, want %v", defaults, want)
	}
	for option, set := range map[string]func(*serial.Config, string){
		"baud_rate": func(c *serial.Config, v string) { c.BaudRate = v },
		"parity":    func(c *serial.Config, v string) { c.Parity = v },
		"stop_bits": func(c *serial.Config, v string) { c.StopBits = v },
	} {
		for value := range strings.SplitSeq(find(group+option+`: list\((.*)\)`), "|") {
			c := defaults
			set(&c, value)
			// The values are checked before the port is opened.
			if _, err := serial.Open("/missing", c); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s %s: %v", option, value, err)
			}
		}
	}
}
