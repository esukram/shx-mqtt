# SHX MQTT

A Home Assistant app (formerly "add-on") that connects a SOLARier SHX heating
controller to Home Assistant through MQTT.

- Works with SHX controllers running firmware 1.30, connected over RS232.
- Adds the **SHX** device with its entities to Home Assistant through MQTT
  discovery, and updates the values every 30 seconds (or 15).
- Supports temperatures, switches/contacts, room dials (mode and adjustment),
  variable outputs in percent, and on/off outputs.
- Only reads from the controller by default; outputs listed in the
  [`controls`](shx-mqtt/DOCS.md#controls) option can be switched (Auto/On/Off)
  from Home Assistant.
- Uses custom port names from the SHX and lets you set your own names with the
  `labels` option.
- Recovers by itself after outages of the SHX, the serial port, or the MQTT
  broker.

## Installation

[![Add repository to Home Assistant](https://my.home-assistant.io/badges/supervisor_add_addon_repository.svg)](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fesukram%2Fshx-mqtt)

Then install **SHX MQTT** from the app store. See the
[app documentation](shx-mqtt/DOCS.md) for requirements and options, and the
[changelog](shx-mqtt/CHANGELOG.md) for release notes.

## Contributing

See [DEVELOPMENT.md](DEVELOPMENT.md) for build, test, and release instructions.

## License

[MIT](LICENSE)
