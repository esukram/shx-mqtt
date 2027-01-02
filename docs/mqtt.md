# MQTT and Home Assistant

How the app talks to the Supervisor (app options and MQTT broker lookup),
publishes the SHX to Home Assistant, and handles reconnects and stops. Back to
[index.md](index.md).

## Supervisor API

Implemented in
[`shx-mqtt/internal/homeassistant/supervisor.go`](../shx-mqtt/internal/homeassistant/supervisor.go)
(transport and app options),
[`shx-mqtt/internal/homeassistant/broker.go`](../shx-mqtt/internal/homeassistant/broker.go)
(broker lookup), and
[`shx-mqtt/cmd/shx-mqtt/labels.go`](../shx-mqtt/cmd/shx-mqtt/labels.go)
(merging `labels`):

- **Transport (10 s timeout per request):**
  - If `SUPERVISOR_SOCKET` is set and that file exists (the Supervisor sets it
    to `/run/supervisor/api/supervisor.sock`), the app sends requests over that
    Unix socket without a token, because each app has its own socket that
    identifies it. If a request over the socket fails, it does not try TCP.
    Each request checks again whether the socket file exists.
  - Otherwise, the app calls `http://supervisor` over TCP with
    `Authorization: Bearer $SUPERVISOR_TOKEN`, so older Supervisor versions keep
    working.
  - `shx-mqtt/config.yaml` sets `supervisor_api_tcp: false`. From Supervisor
    2026.11.1 on (the first version with app sockets), the Supervisor then gives
    the app no token, so it can only use the socket; older versions ignore the
    option and still provide a token for TCP.
- **App options (`labels`):**
  - In each [attempt](recovery.md), the app requests `GET /addons/self/info` to
    read the stored options (`data.options`, with `!secret` references
    unresolved; `/data/options.json` is only the snapshot from app start).
  - It merges only `labels` with the ports that have a name in the SHX, keeping
    all other options unchanged, and sends `POST /addons/self/options` with
    `{"options": ...}` only when `labels` changed.
  - Both endpoints work for every app without `hassio_api`, because the
    Supervisor (`api/middleware/security.py`) bypasses role checks for
    `/addons/self/(?!security|update)[^/]+`.
  - See [recovery.md](recovery.md) for what happens when this update fails. If
    the user saves options between `GET` and `POST`, the `POST` overwrites that
    save.
- **Broker lookup:**
  - In each [attempt](recovery.md), the app requests `GET /services/mqtt` from
    the Supervisor to get the broker host, port, TLS flag (`ssl`), username,
    and password. `shx-mqtt/config.yaml` declares `mqtt:need` so the Supervisor
    provides this service.
  - A failure ends the attempt, and the app tries again after a delay (see
    [recovery.md](recovery.md)).

## Topics and payloads

Implemented in
[`shx-mqtt/internal/homeassistant/publish.go`](../shx-mqtt/internal/homeassistant/publish.go).
All messages are published with QoS `1` and `retained = true` (so Home
Assistant receives them even if it starts later). On connect and after every
reconnect, discovery, state, and status are published in this order; on each
poll, only `shx-mqtt/state` is published.

| Topic | Payload |
| --- | --- |
| `homeassistant/device/shx-mqtt/config` | [Device discovery](https://www.home-assistant.io/integrations/mqtt/#device-discovery-payload) announcing device `SHX` (model and firmware), the diagnostic sensor `System name`, one component per port (`sensor` for temperature in `°C` and variable output in `%`, `binary_sensor` for switch/contact inputs and on/off outputs), two `sensor` components per room dial (mode enum `"Auto"` / `"Day"` / `"Night"` / `"Off"`, plus setpoint adjustment in `K` named `<port name> adjustment`), and one `select` component per port in `controls` (`"Auto"` / `"On"` / `"Off"`, named `<port name> control`); see [`discovery()`](../shx-mqtt/internal/homeassistant/publish.go). |
| `shx-mqtt/state` | JSON object with `"system_name"` (main screen line 2), one key per port (`x0_1`, `y1_8`, ...), `<key>_adjustment` (such as `x1_1_adjustment`) for each room dial, and `<key>_control` (such as `y1_8_control`) for each port in `controls`: numbers for temperatures, percentages, and setpoint adjustments; `"Auto"` / `"Day"` / `"Night"` / `"Off"` for room dial modes (positions outside 0..3 as `null`); `"Auto"` / `"On"` / `"Off"` for control modes (other manual values as `null`); `"ON"` / `"OFF"` for binary sensors; `null` for unknown values. |
| `shx-mqtt/<key>_control/set` | Command topic for each port in `controls`, subscribed with QoS `1`. Accepts `"Auto"`, `"On"`, or `"Off"`. Messages that the broker has stored (retained) are ignored. |
| `shx-mqtt/status` | `online` when connected; `offline` from the broker as the MQTT last will. |

### Public interface

The topic names (including `shx-mqtt/<key>_control/set`), the device identifier
(`shx-mqtt`), the entity `unique_id`s (`shx-mqtt_system_name`, `shx-mqtt_<key>`
such as `shx-mqtt_x0_1` and `shx-mqtt_y1_8`, `shx-mqtt_<key>_adjustment` such as
`shx-mqtt_x1_1_adjustment` for room dials, and `shx-mqtt_<key>_control` such as
`shx-mqtt_y1_8_control` for controls, independent of any label), and the state
JSON keys (`system_name`, `x0_1`, `x1_1_adjustment`, `y1_8_control`, `y1_8`,
...) are a public interface. Port keys lower-case the port and replace `.` with
`_`. Home Assistant and user automations depend on them, so changing any of them
is a breaking change.

## Publishing, last will, reconnect, and limits

- **Single publish loop:** the connect handler runs in another goroutine and
  only signals a channel, so `Publish` handles all publishing and owns the last
  state.
- **Polling and state handoff:** at each tick of the app option `poll_interval`
  (`15` or `30` seconds, default `30`), the reader checks the firmware version
  (see [safety.md](safety.md)), reads all discovered ports, and hands a complete
  `State` over through a channel with room for one. A newer state replaces an
  unpublished older one, so a slow broker never delays serial reads. Every poll
  is published even if nothing changed, which also corrects an old state that
  the MQTT library sends again after a reconnect. Pending control commands take
  effect between two polls: the state is published right after the write, and
  again after an extra poll.
- **Temperature filter:** with the app option `filter_temperatures` (default
  `false`), the app holds back changes below `1 K` until `4` reads in a row differ
  from the published value, and then publishes the newest one. The reads do not
  need to be equal, so a slow rise cannot block the filter. It is a count of reads
  and not a time, because a flicker is a few wrong reads at any interval. Every
  poll still publishes a state. Each temperature input has its own filter
  ([`steady.go`](../shx-mqtt/cmd/shx-mqtt/steady.go)), which starts again in each
  [attempt](recovery.md), but not after a reconnect to the broker only. See
  [records.md](records.md#input-skz--0x0a-decimal-10) for the cause of the
  flicker.
- **Commands and subscriptions:** on connect and reconnect, before publishing
  `online`, the app subscribes (QoS `1`) to `shx-mqtt/<key>_control/set` for
  listed ports only. If the broker rejects the subscription, the
  [attempt](recovery.md) ends and the app tries again. A command that the
  broker had stored as retained before the subscription is ignored. Anyone who
  can publish on the broker can send commands.
- **Poll interval limits:** a poll interval must be longer than the `10 s`
  connect timeout of the broker. Otherwise three polls could succeed, and reset
  the delay after a failure (see [recovery.md](recovery.md)), before the broker
  connection has failed. It must also be longer than a poll, or the app reads
  without a break. One real controller needed `12 s` for 69 telegrams. So a poll
  of all 48 ports (49 telegrams) takes about `8.5 s` (estimated). The app logs
  the duration of the first poll after each connection to the SHX.
- **Publishing:** there is no publish timeout (`WriteTimeout` is `2 s` so a
  stop does not block on a broken socket). For each message, the app waits
  until the broker confirms, the client reconnects, or the app stops, because a
  slow broker can still confirm. If the connection is closed when a new state
  arrives, `Publish` stores it as the last state and waits for the next
  reconnect.
- **Expiry:** all components except `select` set `expire_after` to `120 s` (four
  polls, or eight with a `poll_interval` of `15`), so entities turn unavailable
  without new state. If the broker dies with the app (power cut), no last will
  is sent and a retained `online` and state would otherwise stay available. Home
  Assistant resets the timer on every received state, including a retained one
  on broker (re)connect or MQTT reload. Home Assistant does not support
  `expire_after` on `select`, so control entities can look available longer than
  the other entities after a power cut of the app and the broker.
- **Last will and stop:** the last will is `offline` on `shx-mqtt/status`
  (QoS `1`, retained). On stop, or when a poll fails, the app closes the
  connection without sending MQTT `DISCONNECT` — do not add a clean disconnect.
  The broker sees the closed connection and sends the last will, so `offline` is
  always the last status. An `offline` from the app could be overtaken by an old
  `online`: after a reconnect, the library reports unconfirmed messages as
  confirmed and sends them again in any order.
- **Closing without `DISCONNECT`:** the library has no function for this, and its
  `Disconnect` sends one. So the app opens the network connection itself
  (`dial`) and binds it to a context. When the context is done, the connection is
  closed, nothing more can be written to it, and no new one can be opened. Only
  then the app calls `Disconnect`, so that the library stops trying to connect.
  Its goroutines can run a little longer, but without a connection. So an old
  client cannot reconnect in the background and take the client ID from
  the client of the next attempt.
- **Known gap:** if the broker dies without sending the last will (power cut) and
  the SHX is not available afterwards, a retained `online` stays on the broker
  until the SHX answers again, and only the expiry above applies.
- **Connection and reconnect:** the protocol version is fixed to MQTT 3.1.1 (no
  3.1 fallback), so the `10 s` connect timeout applies to the whole first
  connection; its failure ends the [attempt](recovery.md). Later disconnects
  reconnect automatically (backoff capped at `30 s`, instead of the library's
  10-minute default) and publish discovery, the last state, and `online` in that
  order. A fixed client ID (`shx-mqtt`) makes a new connection replace a broken old one.
- **Failed reconnects:** the library retries with the login from the last broker
  lookup, so a changed login keeps failing until the next
  [attempt](recovery.md) or a restart of the app. The app logs a warning with the
  reason of a failed reconnect, and again in the same outage only when the reason
  changes. It removes the local address from network errors, because its port is
  different each time. A failure of the first connection is not logged here,
  because it ends the attempt.
- **Limits:** one controller per broker (fixed ID and topics); broker details,
  main screen, names, and the list of ports are read once in each
  [attempt](recovery.md), while port values are read at each poll, with one read
  per port (also for the two values of a room dial). When a port is
  no longer published (e.g., after a port without a name in the SHX loses its label, or the second
  board is gone), its old entity stays in Home Assistant until deleted. Port
  value templates use `value_json.get('<key>')` so a missing key renders `None`
  (unknown), whereas `value_json.<key>` renders an empty string that Home
  Assistant ignores, keeping the last value.

## Sensitive data

Never log or publish raw controller data (see [records.md](records.md)) or the
broker password. Integration tests check the full log, messages, and errors for
leaks.
