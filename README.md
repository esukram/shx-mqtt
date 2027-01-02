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

## Example dashboard

Built with the entities of the app, using custom German names. The app itself
does not create a dashboard.

![Home Assistant overview dashboard showing temperatures, pump outputs in percent, switch and output states, room dial mode and adjustment, Auto/On/Off control selectors, and a 24-hour buffer tank temperature chart](https://github.com/user-attachments/assets/066aed2e-24b1-444c-98a6-063808c74227)

![Home Assistant dashboard with 3-day charts of buffer tank, solar, stove and heating temperatures and of pump outputs in percent, and a 24-hour timeline of on/off output states](https://github.com/user-attachments/assets/e96adb64-eff1-4fb1-b4e8-c0e211df8297)

## Installation

[![Add repository to Home Assistant](https://my.home-assistant.io/badges/supervisor_add_addon_repository.svg)](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fesukram%2Fshx-mqtt)

Then install **SHX MQTT** from the app store. See the
[app documentation](shx-mqtt/DOCS.md) for requirements and options, and the
[changelog](shx-mqtt/CHANGELOG.md) for release notes.

## Contributing

See [DEVELOPMENT.md](DEVELOPMENT.md) for build, test, and release instructions.

## License

[MIT](LICENSE)
