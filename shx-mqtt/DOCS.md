# SHX MQTT

## Requirements

- An SHX controller, connected to the Home Assistant machine through its RS232
  port, for example with a USB adapter.
- An MQTT broker app such as Mosquitto, and the MQTT integration. The app gets
  the broker credentials from Home Assistant; there is nothing to configure.

## Options

### `device`

The serial port that the SHX is connected to.
