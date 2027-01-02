# Changelog

All notable changes to this app are in this file. The newest entry is at the top.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). The versions follow [Semantic Versioning](https://semver.org/).

## Unreleased

## 1.0.1

Released on 2027-01-02. Home Assistant no longer shows the "Experimental" badge for the app. The app works exactly as 1.0.0.

### Changed

- The app is now marked as stable, so Home Assistant no longer shows the "Experimental" badge. Existing installations need no change.

## 1.0.0

Released on 2027-01-02. The first stable version. The app works exactly as 0.9.0, so users of 0.9.0 do not need to change anything. **If you update from a version before 0.9.0 and changed `baud_rate`, `parity` or `stop_bits`, set them again in the section "Serial port settings"** (see the notes of 0.9.0). Long manual settings, and restoring them after a restart of the SHX, are still not tested on a real SHX. Home Assistant still shows the "Experimental" badge for this version; a later update removes it.

### Changed

- From now on, breaking changes to the app options, the MQTT topics or the Home Assistant entities come only with a new major version.
- The documentation now presents the app and shows an example dashboard.

## 0.9.0

Released on 2027-01-02. You can now control outputs, such as pumps, from Home Assistant, and the configuration page shows the most important options first. **If you changed `baud_rate`, `parity` or `stop_bits`, set them again after the update.** Long manual settings, and restoring them after a restart of the SHX, are not tested on a real SHX yet.

### Added

- New option `controls` (default empty): list outputs (`Y`) that you want to control from Home Assistant. Each listed output gets a select entity (`Auto`, `On`, `Off`) to switch between automatic and manual mode; existing installations need no change. With `On` and `Off`, the SHX ignores its own rules for this output, including those that protect the heating. The app stores your choices in `/data/controls.json` and sets them again after a restart or reconnect. See the app documentation before listing outputs.

### Changed

- (breaking) `baud_rate`, `parity` and `stop_bits` are now in the group `serial`, which the configuration page shows as the collapsed section "Serial port settings". If you use the defaults (`57600`, `none`, `1`), you do not need to change anything. Otherwise, set your values again in this section after the update and restart the app, because the old values are ignored and the SHX does not answer with wrong ones.
- The configuration page now shows `poll_interval`, `filter_temperatures`, `labels` and `controls` first, and `device` and the serial port settings last.
- Updated the AppArmor profile so the app can write `/data/controls.json` to store your control choices. Home Assistant's security rating for the app is expected to stay the same.
- The app now waits 10 seconds before it sends the first request to the SHX, at each start and after each lost connection. So the entities become available a little later. This prevents the SHX from combining an interrupted command with the next request.

## 0.8.0

Released on 2027-01-02. The new `filter_temperatures` option reduces flickering temperatures in Home Assistant.

### Added

- New option `filter_temperatures` (off by default): reduces how often temperatures flip between two neighboring values, such as 20.0 and 20.6 °C. When enabled, a change of less than 1 °C shows up only after 4 reads in a row differ from the shown value (at least 45 or 90 seconds later, depending on `poll_interval`). Changes of 1 °C or more still show up at once.

## 0.7.0

Released on 2027-01-01. The new `poll_interval` option lets you update the entities every 15 seconds instead of every 30, and the app log now helps you to find unnamed ports and the reasons for failed broker connections.

### Added

- New option `poll_interval`: choose whether the app reads the inputs and outputs every 30 seconds (default, as before) or every 15 seconds. With 15 seconds, changes show up sooner, but the app sends twice as many requests to the SHX. The app log now shows the interval and how long the first poll took. Existing installations need no change.
- Logs every supported port that has neither a name in the SHX nor a `name` in `labels` (with its port ID, kind, and first value) once per app run, so you can find unnamed ports to label. Inputs without a valid value are skipped, while outputs are always listed; options, MQTT topics, and entities do not change.
- App icon, shown in the app store, on the app page, and on the update entity.
- The app log now shows why the app cannot reconnect to the MQTT broker, for example because the broker login has changed. It shows each reason once instead of at every attempt. If the login has changed, restart the app to load the current one.

## 0.6.0

Released on 2027-01-01. The `labels` option now lists the ports that have a name in the SHX, and the app runs with its own AppArmor profile, raising its security rating to 8.

### Added

- Automatically lists every supported port that has a name in the SHX in the `labels` option after connecting to the controller, with its controller name in a new `shx_name` field (the controller does not send its built-in names, so those entries show only the port). The app keeps `shx_name` current and never changes `name`. Reload the configuration page after the first connection to see the list.
- Custom AppArmor profile instead of Docker's default: the app can no longer write files (including its options file) or start other programs. Home Assistant's security rating for the app goes from 7 to 8 after the app is installed or updated. You do not need to change anything, and the options, MQTT topics, and entities stay the same.

### Changed

- In `labels`, `port` is now a dropdown of all ports (searchable from Home Assistant 2027.1) instead of a text field, and `name` is optional so you can leave it empty to keep the SHX name. Existing installations need no change, and entity names, unique IDs, and MQTT topics stay the same. If you go back to an older version of the app without restoring a backup, stop the app and remove all `labels` entries that have no `port` or no `name` first.

## 0.5.0

Released on 2027-01-01. The app now looks up the MQTT broker over the Supervisor's Unix socket and is ready for the announced removal of the Supervisor's TCP access.

### Changed

- Looks up the MQTT broker from the Home Assistant Supervisor over its Unix socket when available, and still uses TCP on older Supervisor versions; the Supervisor has announced that TCP access will be removed. You do not need to change anything, and the options, MQTT topics, and entities stay the same.

## 0.4.0

Released on 2027-01-01. The app now recovers by itself when your SOLARier SHX heating controller, the serial port or the MQTT broker was not available, for example after a power cut.

### Changed

- The app no longer stops when the SHX does not answer, the serial port is missing or fails, or the MQTT broker is not available at startup. It tries again by itself, with a delay that grows from 1 second to 1 minute, and the app log shows the reason. Meanwhile, all entities are **unavailable**. After the outage, it reads the names and the list of ports again. **Watchdog** is no longer needed for such outages. Invalid options and another firmware than 1.30 still stop the app with an error.

### Fixed

- When a port is no longer published (for example, when a port without a name in the SHX loses its label or the second board is removed), its old entity now becomes **unknown** instead of keeping its last value.
- Entities now become **unavailable** after 2 minutes without a new state instead of staying on old values indefinitely if the app cannot start again after a power cut; an old retained state still shows for up to 2 minutes each time Home Assistant connects to the broker or reloads MQTT.
- The app now checks the firmware version of the SHX before every update of the port values, not only at startup. If the SHX runs another firmware than 1.30, for example after an update, the app stops with an error and all entities become **unavailable**.

## 0.3.0

Released on 2027-01-01. The inputs and outputs of your SOLARier SHX heating controller (temperatures, switches, pumps and valves, and the room dial) now appear in Home Assistant and update every 30 seconds.

### Added

- Publishes all named or labeled inputs (`X`) and outputs (`Y`) of the base board and optional second board as read-only entities of the **SHX** device in Home Assistant: temperature inputs (°C), switch/contact inputs (on/off), room dials (mode switch as Auto/Day/Night/Off and setpoint adjustment in K), variable-power outputs (%), and on/off outputs.
- Option `labels` to set custom names for ports and to include ports that have no name in the SHX; existing installations need no change.

### Changed

- Reads port values every 30 seconds instead of only once at startup (names, labels, and the list of ports are still read on startup).
- Stops with an error if the SHX does not answer 3 attempts of a read, so all entities become **unavailable** instead of keeping stale values; enable **Watchdog** on the app page for automatic restarts.

## 0.2.0

Released on 2027-01-01. The first version that connects your SOLARier SHX heating controller and shows it in Home Assistant.

### Added

- Reads the firmware version and the two main screen lines from the SHX controller on startup (read-only) and writes them to the app log.
- Checks for firmware 1.30 and stops with an error if the controller runs another firmware or does not answer.
- Options `baud_rate` (default `57600`), `parity` (default `none`), and `stop_bits` (default `1`) for controllers that do not use the standard 57600 8N1 serial settings.
- Publishes the **SHX** device (model and firmware version) with its diagnostic **System name** sensor to Home Assistant through MQTT discovery using the Supervisor's MQTT broker, and reconnects automatically if the broker connection is lost.

## 0.1.0

Released on 2026-12-30. The first version: a project scaffold, without any functionality yet.

### Added

- The app starts and stops in Home Assistant. It does not talk to the SHX controller or the MQTT broker yet.
- The option `device` selects the serial port that the SHX is connected to.
