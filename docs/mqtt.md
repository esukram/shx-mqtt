# MQTT and Home Assistant

How the app finds the MQTT broker, publishes the SHX to Home Assistant, and
handles reconnects and stops. Back to [index.md](index.md).

## Broker lookup

Implemented in
[`shx-mqtt/internal/homeassistant/broker.go`](../shx-mqtt/internal/homeassistant/broker.go):

- At startup, the app calls `GET http://supervisor/services/mqtt` with
  `Authorization: Bearer $SUPERVISOR_TOKEN` (10 s timeout) to get the broker
  host, port, TLS flag (`ssl`), username, and password.
- `shx-mqtt/config.yaml` declares `mqtt:need` so the Supervisor provides this
  service.
- The Supervisor has announced that TCP access (`http://supervisor`) will be
  removed in favour of a Unix socket. The app does not use the Unix socket yet.

## Topics and payloads

Implemented in
[`shx-mqtt/internal/homeassistant/publish.go`](../shx-mqtt/internal/homeassistant/publish.go).
All three messages are published in this order with QoS `1` and
`retained = true` (so Home Assistant receives them even if it starts later):

| Topic | Payload |
| --- | --- |
| `homeassistant/device/shx-mqtt/config` | [Device discovery](https://www.home-assistant.io/integrations/mqtt/#device-discovery-payload) announcing device `SHX` (model and firmware) and one diagnostic sensor `System name`; see [`messages()`](../shx-mqtt/internal/homeassistant/publish.go). |
| `shx-mqtt/state` | JSON `{"system_name": "<main screen line 2>"}`. |
| `shx-mqtt/status` | `online` when connected; `offline` from the broker as the MQTT last will. |

### Public interface

The three topic names, the device identifier (`shx-mqtt`), the sensor
`unique_id` (`shx-mqtt_system_name`), and the state JSON key (`system_name`)
are a public interface. Home Assistant and user automations depend on them, so
changing any of them is a breaking change.

## Publishing, last will, reconnect, and limits

- **Single publish loop:** the connect handler runs in another goroutine and
  only signals a channel, so `Publish` handles all publishing.
- **Publishing:** there is no publish timeout. For each message, the app waits
  until the broker confirms, the client reconnects, or the app stops, because a
  slow broker can still confirm.
- **Last will and stop:** the last will is `offline` on `shx-mqtt/status`
  (QoS `1`, retained). On stop, the app just exits without sending MQTT
  `DISCONNECT` — do not add a clean disconnect. The broker sees the closed
  connection and sends the last will, so `offline` is always the last status.
  An `offline` from the app could be overtaken by an old `online`: after a
  reconnect, the library reports unconfirmed messages as confirmed and sends
  them again in any order.
- **Connection and reconnect:** the protocol version is fixed to MQTT 3.1.1 (no
  3.1 fallback), so the `10 s` connect timeout applies to the whole first
  connection; failure stops the app with an error. Later disconnects reconnect
  automatically (backoff capped at `30 s`, instead of the library's 10-minute
  default) and republish the startup messages. A fixed client ID (`shx-mqtt`)
  makes a new connection replace a broken old one.
- **Limits:** one controller per broker (fixed ID and topics); controller data
  and broker details are read once at startup and republished unchanged on
  reconnect.

## Sensitive data

Never log or publish raw controller data (see [records.md](records.md)) or the
broker password. Integration tests check the full log, messages, and errors for
leaks.
