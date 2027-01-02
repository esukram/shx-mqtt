package homeassistant

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"regexp"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// The ID, the topics and the names in the payloads are a public interface: Home
// Assistant and its users depend on them. There is one controller per broker.
const (
	id             = "shx-mqtt"
	discoveryTopic = "homeassistant/device/" + id + "/config"
	stateTopic     = id + "/state"
	statusTopic    = id + "/status"

	online  = "online"
	offline = "offline"
)

const (
	qos          = 1                // the broker confirms each message
	maxReconnect = 30 * time.Second // the library would wait up to 10 minutes

	// Seconds without a state update before entities become unavailable.
	// Guards against a retained "online" and state left after a power cut.
	expireAfter = 120
)

// System is what the app knows about the controller.
type System struct {
	Model    string
	Firmware string
	Name     string
	Entities []Entity
}

// Entity shows a value of the controller.
type Entity struct {
	Key  string // in the payloads and the unique ID, such as x0_1
	Name string
	Kind Kind
}

// Kind is what the value of an entity means, and its type in a State.
type Kind int

// The kinds of entities.
const (
	OnOff       Kind = iota // bool
	Temperature             // float64, in °C
	Percentage              // int
	DialMode                // string, one of DialModes
	Adjustment              // float64, in K
	Control                 // string, one of ControlModes; the user can change it
)

// DialModes are the positions of the mode switch of a room dial.
var DialModes = []string{"Auto", "Day", "Night", "Off"}

// ControlModes are the options of a control.
var ControlModes = []string{"Auto", "On", "Off"}

// State has the values of all entities by key. A value is nil if it is not known.
type State map[string]any

type message struct {
	topic   string
	payload string
}

// Publish connects to the broker and publishes system and each state from states
// until ctx is done. After each reconnection, it publishes system and the last
// state again. It fails only if the first connection fails or if the broker does
// not allow the app to receive commands. States must already
// have the first state. It calls command, which must not block, for each option
// that the user selects for a control.
//
// At the end, it closes the connection without an MQTT DISCONNECT, see dial. The
// broker then sends the will, so that "offline" is always the last status. An
// "offline" from the app could be overtaken by an "online" that the library
// sends again after a reconnection.
func Publish(ctx context.Context, log *slog.Logger, broker Broker, system System, states <-chan State, command func(key, option string)) error {
	ctx, cancel := context.WithCancel(ctx)
	// The handler only signals, so that all publishing happens in the loop below.
	connected := make(chan struct{}, 1)
	client := mqtt.NewClient(mqtt.NewClientOptions().
		AddBroker(broker.url()).
		SetUsername(broker.Username).
		SetPassword(broker.Password).
		// With a fixed ID, a new connection replaces an old one that is broken.
		SetClientID(id).
		SetWill(statusTopic, offline, qos, true).
		SetProtocolVersion(4). // 3.1.1, without a second attempt with 3.1
		SetConnectTimeout(10 * time.Second).
		// Otherwise a stop can wait 30 s if the connection breaks at that moment.
		SetWriteTimeout(2 * time.Second).
		SetMaxReconnectInterval(maxReconnect).
		SetCustomOpenConnectionFn(func(url *url.URL, options mqtt.ClientOptions) (net.Conn, error) {
			return dial(ctx, url, options.ConnectTimeout)
		}).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) {
			log.Warn("lost the connection to the MQTT broker", "error", err)
		}).
		SetConnectionNotificationHandler(logFailedReconnects(ctx, log)).
		SetOnConnectHandler(func(mqtt.Client) {
			select {
			case connected <- struct{}{}:
			default:
			}
		}))

	defer client.Disconnect(0) // only ends the goroutines, because ctx is done
	defer cancel()

	if err := wait(ctx, client.Connect()); err != nil {
		return fmt.Errorf("connect to the MQTT broker: %w", err)
	}
	state := <-states
	for {
		var messages []message
		var done string
		select {
		case state = <-states:
			if !client.IsConnectionOpen() {
				continue // the next connection publishes it
			}
			messages = []message{system.state(state)}
		case <-connected:
			// Before "online", so that no command is lost.
			if err := subscribe(ctx, client, system, command); errors.Is(err, errSubscription) {
				return err
			} else if err != nil {
				if ctx.Err() == nil {
					log.Warn("could not subscribe to the commands", "error", err)
				}
				continue // the connection is broken, and the next one subscribes again
			}
			messages = []message{system.discovery(), system.state(state), {statusTopic, online}}
			done = "published to Home Assistant"
		case <-ctx.Done():
			return nil
		}
		// There is no timeout, because a slow broker can still confirm. After a
		// failure the connection is broken, and the next one publishes again.
		if err := publish(ctx, client, messages...); err != nil && ctx.Err() == nil {
			log.Warn("could not publish to Home Assistant", "error", err)
		} else if err == nil && done != "" {
			log.Info(done)
		}
	}
}

// localAddress is the part of a network error that is different in each attempt,
// such as "192.0.2.1:54321->" in "read tcp 192.0.2.1:54321->192.0.2.2:1883: ...".
var localAddress = regexp.MustCompile(`\S+->`)

// logFailedReconnects returns a handler that logs why the library cannot connect
// again. In each outage, it logs a reason only if it differs from the last one.
// Publish returns the error of the first connection, so it is not logged here.
func logFailedReconnects(ctx context.Context, log *slog.Logger) mqtt.ConnectionNotificationHandler {
	// The library makes one attempt at a time and waits for the handler in it.
	var reconnecting bool
	var last string
	return func(_ mqtt.Client, notification mqtt.ConnectionNotification) {
		switch n := notification.(type) {
		case mqtt.ConnectionNotificationConnecting:
			reconnecting = n.IsReconnect
			if n.Attempt == 0 {
				last = ""
			}
		case mqtt.ConnectionNotificationFailed:
			reason := localAddress.ReplaceAllString(n.Reason.Error(), "")
			if !reconnecting || reason == last || ctx.Err() != nil {
				return
			}
			last = reason
			log.Warn("cannot reconnect to the MQTT broker, trying again; if its login has changed, restart the app to load the current one", "error", reason)
		}
	}
}

// connection is a connection to the broker that exists only until ctx is done.
type connection struct {
	net.Conn
	ctx    context.Context
	forget func() bool // the connection is closed, so ctx does not need to close it
}

// dial connects to the broker until ctx is done. Then it closes the connection,
// and the library cannot open a new one or send anything more. So the library
// cannot send a DISCONNECT, after which the broker would not send the will, and
// an old client cannot take the client ID from a new one.
func dial(ctx context.Context, url *url.URL, timeout time.Duration) (net.Conn, error) {
	var dialer interface {
		DialContext(ctx context.Context, network, address string) (net.Conn, error)
	} = &net.Dialer{Timeout: timeout}
	if url.Scheme == "ssl" {
		dialer = &tls.Dialer{NetDialer: &net.Dialer{Timeout: timeout}}
	}
	conn, err := dialer.DialContext(ctx, "tcp", url.Host)
	if err != nil {
		return nil, err
	}
	return connection{conn, ctx, context.AfterFunc(ctx, func() { _ = conn.Close() })}, nil
}

func (c connection) Write(data []byte) (int, error) {
	// The library can write before AfterFunc has closed the connection.
	if c.ctx.Err() != nil {
		return 0, net.ErrClosed
	}
	return c.Conn.Write(data)
}

func (c connection) Close() error {
	c.forget()
	return c.Conn.Close()
}

var errSubscription = errors.New("the MQTT broker rejects the subscription to the commands")

// subscribe receives the commands for the controls in system. Home Assistant
// does not send them as retained messages, so a retained one is not from a user
// who selects an option now.
func subscribe(ctx context.Context, client mqtt.Client, system System, command func(key, option string)) error {
	topics := map[string]byte{}
	keys := map[string]string{}
	for _, e := range system.Entities {
		if e.Kind == Control {
			topics[e.commandTopic()] = qos
			keys[e.commandTopic()] = e.Key
		}
	}
	if len(topics) == 0 {
		return nil
	}
	token := client.SubscribeMultiple(topics, func(_ mqtt.Client, m mqtt.Message) {
		if !m.Retained() {
			command(keys[m.Topic()], string(m.Payload()))
		}
	})
	if err := wait(ctx, token); err != nil {
		return err
	}
	// The library does not report a rejected topic as an error.
	for _, granted := range token.(*mqtt.SubscribeToken).Result() {
		if granted > 2 {
			return errSubscription
		}
	}
	return nil
}

func publish(ctx context.Context, client mqtt.Client, messages ...message) error {
	for _, m := range messages {
		// Retained, so that Home Assistant gets them after its own restart.
		if err := wait(ctx, client.Publish(m.topic, qos, true, m.payload)); err != nil {
			return fmt.Errorf("publish %s: %w", m.topic, err)
		}
	}
	return nil
}

func wait(ctx context.Context, token mqtt.Token) error {
	select {
	case <-token.Done():
		return token.Error()
	case <-ctx.Done():
		return ctx.Err()
	}
}

type object = map[string]any

// discovery describes the device and its entities.
// See https://www.home-assistant.io/integrations/mqtt/#device-discovery-payload
func (s System) discovery() message {
	components := object{
		"system_name": object{
			"platform":        "sensor",
			"unique_id":       id + "_system_name",
			"name":            "System name",
			"entity_category": "diagnostic",
			"expire_after":    expireAfter,
			"value_template":  "{{ value_json.system_name }}",
		},
	}
	for _, e := range s.Entities {
		components[e.Key] = e.component()
	}
	return message{discoveryTopic, toJSON(object{
		"device": object{
			"identifiers":  []string{id},
			"name":         "SHX",
			"manufacturer": "SOLARier",
			"model":        s.Model,
			"sw_version":   s.Firmware,
		},
		"origin":             object{"name": "SHX MQTT"},
		"availability_topic": statusTopic,
		"state_topic":        stateTopic,
		"components":         components,
	})}
}

func (e Entity) commandTopic() string {
	return id + "/" + e.Key + "/set"
}

func (e Entity) component() object {
	c := object{
		"platform":     "sensor",
		"unique_id":    id + "_" + e.Key,
		"name":         e.Name,
		"expire_after": expireAfter,
		// get() renders "None" (unknown) when a port is no longer published;
		// dot access renders "" and Home Assistant keeps the last value.
		"value_template": "{{ value_json.get('" + e.Key + "') }}",
	}
	switch e.Kind {
	case OnOff:
		c["platform"] = "binary_sensor"
	case Temperature:
		c["device_class"] = "temperature"
		c["unit_of_measurement"] = "°C"
		c["state_class"] = "measurement"
	case Percentage:
		c["unit_of_measurement"] = "%"
		c["state_class"] = "measurement"
	case DialMode:
		c["device_class"] = "enum"
		c["options"] = DialModes
	case Control:
		c["platform"] = "select"
		c["options"] = ControlModes
		c["command_topic"] = e.commandTopic()
		delete(c, "expire_after") // a select does not have it
	case Adjustment:
		c["unit_of_measurement"] = "K"
		c["state_class"] = "measurement"
	}
	return c
}

func (s System) state(state State) message {
	values := object{"system_name": s.Name}
	for key, value := range state {
		switch value {
		case true:
			value = "ON"
		case false:
			value = "OFF"
		}
		values[key] = value
	}
	return message{stateTopic, toJSON(values)}
}

// toJSON encodes a payload. It consists of texts and numbers, which cannot fail.
func toJSON(payload object) string {
	data, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	return string(data)
}
