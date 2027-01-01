# SHX MQTT

## Requirements

- An SHX controller with firmware 1.30, connected to the Home Assistant machine
  through its RS232 port, for example with a USB adapter.
- No other program may use the serial port while the app runs.
- An MQTT broker app such as Mosquitto, and the MQTT integration. The app gets
  the broker credentials from Home Assistant; there is nothing to configure.

## Behavior

- The app only reads from the controller and never changes any settings.
- On startup, it opens the serial port, checks that the firmware is 1.30, reads
  and logs the main screen once, connects to the MQTT broker, and stays
  connected until it is stopped.
- The device **SHX** (model = main screen line 1, plus the firmware version)
  and its diagnostic sensor **System name** (main screen line 2, exactly as on
  the screen) appear by themselves in Home Assistant through MQTT discovery.
- Values are read only when the app starts. Restart the app to refresh them.
- The sensor becomes **unavailable** when the app stops or loses the broker.
  Being available only means the app is connected to the broker, not that the
  SHX is reachable.
- If the controller does not answer, runs another firmware version, or no MQTT
  broker is available at startup, the app stops with an error. Make sure the
  controller is switched on before starting the app.
- If the broker connection is lost later, the app reconnects by itself.
- Because the MQTT messages are retained, the **SHX** device stays in Home
  Assistant after you uninstall the app until you delete it there.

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
