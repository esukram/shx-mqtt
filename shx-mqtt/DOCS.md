# SHX MQTT

## Requirements

- An SHX controller with firmware 1.30, connected to the Home Assistant machine
  through its RS232 port, for example with a USB adapter.
- No other program may use the serial port while the app runs.
- An MQTT broker app such as Mosquitto, and the MQTT integration. The app gets
  the broker credentials from Home Assistant; there is nothing to configure.

## Behavior

- The app only reads from the controller and never changes any settings.
  Nothing can be switched from Home Assistant.
- On startup, it opens the serial port, checks that the firmware is 1.30, reads
  the main screen and the inputs and outputs of the base board (and of the
  second board if there is one), and connects to the MQTT broker. Then, every 30
  seconds, it checks the firmware version again and reads the port values.
- Names, labels, and the port list and types are only read on startup; restart
  the app for changes to take effect.
- If the controller does not answer 3 attempts of a read, runs another firmware
  version (at startup or later, for example after an update), or no MQTT broker
  is available at startup, the app stops with an error and all entities become
  **unavailable**.
- Home Assistant restarts the app after an error only if **Watchdog** is
  enabled on the app page; it is off by default. Turn **Watchdog** on: without
  it, the app stays stopped until someone starts it. With it on, Home Assistant
  tries 5 times and then gives up, so after a longer outage a manual start is
  still needed.
- Entities turn **unavailable** if the app stops or loses the broker. Because
  the app exits when the SHX fails to answer, available entities mean the
  broker is connected and recent reads succeeded. If the app cannot start again
  after a power cut, old values can show for up to 2 minutes after each time
  Home Assistant connects to the broker or reloads MQTT.
- If the broker connection is lost later, the app reconnects by itself.
- Because the MQTT messages are retained, the **SHX** device stays in Home
  Assistant after you uninstall the app until you delete it there. When a port
  is no longer published (for example, after removing the label of a port with
  no name in the SHX, or removing the second board), its old entity also stays
  in Home Assistant as **unavailable** or **unknown** until you delete it.

## Entities

The device **SHX** (model = main screen line 1, plus the firmware version)
appears by itself in Home Assistant through MQTT discovery with:

- Diagnostic sensor **System name** (main screen line 2, exactly as on the
  screen).
- One entity for every input (`X`) and output (`Y`) of the existing boards that
  has a name in the SHX or a label in the options (two for a room dial):
  - **Temperature input:** sensor in °C; shows **unknown** if no sensor is
    connected.
  - **Switch or contact input:** binary sensor (on/off).
  - **Room dial:** two sensors — an enum sensor for the mode switch (**Auto**,
    **Day**, **Night**, **Off**; **unknown** for any other value) and a sensor
    in `K` for the setpoint knob, named like the port plus ` adjustment` (for
    example `Example (X1.1) adjustment`).
  - **Variable output** (minimum below maximum, for example a speed-controlled
    pump): sensor in `%` (`0` = off).
  - **Other outputs:** binary sensor (on/off).
  - Inputs of an unknown type are skipped with a warning in the app log.

### Names

- If a port has a `labels` entry, that label is used.
- Otherwise, if the SHX stores a custom name for the port, the entity name is
  the name plus the port, for example `Example (X0.7)`.
- Otherwise, the entity name is the port alone, for example `X0.1`. The SHX
  does not send its built-in names, so these ports show only the port until you
  set a label.
- Each port's unique ID (such as `shx-mqtt_x0_1` for `X0.1`) does not depend on
  its label, so changing a label keeps the same entity in Home Assistant.

## Options

### `device`

The serial port that the SHX is connected to.

### `baud_rate`

Serial baud rate: `9600`, `19200`, `38400`, `57600` (default), or `115200`.

### `parity`

Serial parity: `none` (default), `even`, or `odd`.

### `stop_bits`

Number of serial stop bits: `1` (default) or `2`.

The defaults (`57600`, `none`, `1`) match the SHX as documented by the vendor
(57600 8N1). Change them only if your controller is set up differently; with
wrong values the controller does not answer and the app stops with an error.
Existing installations need no change because Home Assistant fills in the
defaults.

### `labels`

Optional list of custom names for ports (default: empty). Existing
installations need no change. Each entry has:

- `port`: `X0.1` to `X0.16`, `X1.1` to `X1.16`, `Y0.1` to `Y0.8`, or `Y1.1` to
  `Y1.8`.
- `name`: non-empty name to show in Home Assistant.

A label also adds a port that has no name in the SHX. A label for a port that
does not exist, for example on a missing second board, writes a warning to the
app log.

```yaml
labels:
  - port: X0.1
    name: Outside temperature
  - port: Y0.1
    name: Circulation pump
```
