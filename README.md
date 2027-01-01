# SHX MQTT

A Home Assistant app (formerly "add-on") that connects a SOLARier SHX heating
controller to Home Assistant through MQTT.

> **Status:** early development. On startup, the app reads the firmware version
> and the two main screen lines from the controller once and publishes the
> **SHX** device with its **System name** sensor to Home Assistant through MQTT.

## Installation

[![Add repository to Home Assistant](https://my.home-assistant.io/badges/supervisor_add_addon_repository.svg)](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fesukram%2Fshx-mqtt)

Then install **SHX MQTT** from the app store. See the
[app documentation](shx-mqtt/DOCS.md) for requirements and options, and the
[changelog](shx-mqtt/CHANGELOG.md) for release notes.

## Contributing

See [DEVELOPMENT.md](DEVELOPMENT.md) for build, test, and release instructions.

## License

[MIT](LICENSE)
