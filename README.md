# SHX MQTT

A Home Assistant app (formerly "add-on") that connects a SOLARier SHX heating
controller to Home Assistant through MQTT.

> **Status:** project scaffold. The app starts and stops, but does not talk to
> the controller or the MQTT broker yet.

## Installation

[![Add repository to Home Assistant](https://my.home-assistant.io/badges/supervisor_add_addon_repository.svg)](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fesukram%2Fshx-mqtt)

Then install **SHX MQTT** from the app store. See the
[app documentation](shx-mqtt/DOCS.md) for requirements and options.

## Development

The app, including its Go module, lives in [`shx-mqtt/`](shx-mqtt), because
Home Assistant uses that folder as the container build context.

```sh
cd shx-mqtt
go run ./cmd/shx-mqtt
go test ./...
golangci-lint run
podman build -t shx-mqtt .
```

## License

[MIT](LICENSE)
