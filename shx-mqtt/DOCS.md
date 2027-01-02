# SHX MQTT

## Requirements

- An SHX controller with firmware 1.30, connected to the Home Assistant machine
  through its RS232 port, for example with a USB adapter.
- No other program may use the serial port while the app runs.
- An MQTT broker app such as Mosquitto, and the MQTT integration. The app gets
  the broker credentials from Home Assistant; there is nothing to configure.

## Behavior

- By default, the app only reads from the controller and never changes any
  settings. Only ports listed in [`controls`](#controls) can be switched from
  Home Assistant.
- On startup, it opens the serial port, checks that the firmware is 1.30, reads
  the main screen and the inputs and outputs of the base board (and of the
  second board if there is one), updates `labels` with the ports that have a
  name in the SHX, and connects to the MQTT broker. Then, every 30 seconds by
  default (see [`poll_interval`](#poll_interval)), it checks the firmware version
  again and reads the port values.
- Names, and the port list and types are only read on startup and after an
  outage of the SHX; that is also when the app updates `labels`. Restart the
  app for changes on the SHX to take effect at once. Changed options, such as
  `labels` and `controls`, always need a restart.
- If the SHX does not answer 3 attempts of a read, the serial port is missing or
  fails, or no MQTT broker is available at startup, all entities become
  **unavailable** and the app tries again by itself until it works. It waits 1
  second before the first new attempt, and longer after each further failure, up
  to 1 minute. The app log shows each failure with its reason and the delay.
- The app stops with an error if its options are not valid, or if the SHX runs
  another firmware version (at startup or later, for example after an update).
  Solve the problem and start the app again.
- You do not need **Watchdog** on the app page for outages of the SHX, the serial
  port, or the broker. It is still useful if the app itself crashes: Home
  Assistant then starts it again. It does not help if the app stops for one of
  the reasons above, because the app then stops again each time.
- Entities turn **unavailable** if the app stops or loses the SHX or the broker.
  So available entities mean the broker is connected and recent reads succeeded.
  There are two exceptions: if the SHX does not answer after a power cut, old
  values can show for up to 2 minutes after each time Home Assistant connects to
  the broker or reloads MQTT; and control select entities do not expire on their
  own, so after a power cut of both the app and the broker they can look
  available longer than the other entities.
- If the broker connection is lost later, the app reconnects by itself. If that
  fails, the app log shows the reason. If the broker login has changed, restart
  the app to load the current one.
- Because the MQTT messages are retained, the **SHX** device stays in Home
  Assistant after you uninstall the app until you delete it there. Before
  uninstalling the app, select **Auto** for all ports in `controls` (see
  [`controls`](#controls)). When a port is no longer published (for example,
  after removing the label of a port with no name in the SHX, or removing the
  second board), its old entity also stays in Home Assistant as **unavailable**
  or **unknown** until you delete it.

## Entities

The device **SHX** (model = main screen line 1, plus the firmware version)
appears by itself in Home Assistant through MQTT discovery with:

- Diagnostic sensor **System name** (main screen line 2, exactly as on the
  screen).
- One entity for every input (`X`) and output (`Y`) of the existing boards that
  has a name in the SHX, a `name` in `labels`, or is listed in `controls` (two
  for a room dial):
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
  - **Control** (one more entity for each port in `controls`): select entity
    (**Auto**, **On**, **Off**), named like the port plus ` control` (for
    example `Example (X0.7) control`). It shows the mode read from the SHX, not
    the requested one, and **unknown** if the SHX has another manual value.
  - Inputs of an unknown type are skipped with a warning in the app log.

An output entity shows what the SHX requests, not whether the device is running.
If someone sets the manual switch of an output on the SHX board to always on or
always off, it has priority over the controller and Home Assistant, and Home
Assistant probably does not show this (not tested).

### Names

- You can also rename a port that is already in Home Assistant in its entity
  settings there, without a restart. That name has priority over `labels`.
- Otherwise, if a port has a `labels` entry with `name` set, that name is used.
- Otherwise, if the SHX stores a custom name for the port, the entity name is
  the name plus the port, for example `Example (X0.7)`.
- Otherwise, the entity name is the port alone, for example `X0.1`. The SHX
  does not send its built-in names, so these ports show only the port until you
  set `name` in `labels` or rename the entity in Home Assistant.
- Each port's unique ID (such as `shx-mqtt_x0_1` for `X0.1`) does not depend on
  its label, so changing a label keeps the same entity in Home Assistant.

## Options

### `poll_interval`

Time in seconds between two reads of the port values: `15` or `30` (default).
With `15`, changes show up sooner, for example when a pump starts. But the app
then sends twice as many requests to the SHX, and values that change all the
time add more entries to the Home Assistant history. The long-term effect of
more requests on the SHX is not known. If it behaves differently with `15`, go
back to `30`.

The app log shows the interval at startup, and after each connection to the SHX
how long the first poll took (`finished the first poll`).

### `filter_temperatures`

Reduces how often temperatures flip between two neighboring values: `false`
(default) or `true`. The SHX seems to measure in steps of about 0.5 °C. If the
real temperature is between two steps, the value can flip between them at each
read, for example between 20.0 and 20.6 °C.

- With `false`, Home Assistant shows exactly what the SHX sends.
- With `true`, a change of less than 1 °C shows up only after 4 reads in a row
  differ from the shown value. This is at least 45 seconds later with a
  `poll_interval` of `15`, and 90 seconds with `30`. It takes longer while the
  value still flips, because each read of the shown value restarts the count.
  Until then, the shown value can be up to 0.9 °C off. Automations also see such a
  change later. A command to one of the [`controls`](#controls) can shorten the
  time, because the app then reads all values once more.
- Changes of 1 °C or more, a missing sensor, and the first value after a missing
  sensor, a start or an outage of the SHX always show up at once.
- A value that flips frequently can still change occasionally, though much less
  often.
- The option applies only to temperature inputs, not to the adjustment of a room
  dial or to outputs.

### `labels`

Optional list of ports and custom names (default: empty). Existing
installations need no change, and entity names, unique IDs, and MQTT topics
stay the same. Each entry has:

- `port`: dropdown with all port IDs (`X0.1` to `X0.16`, `X1.1` to `X1.16`,
  `Y0.1` to `Y0.8`, or `Y1.1` to `Y1.8`; searchable from Home Assistant
  2027.1). `X` is an input, `Y` is an output, and the first digit is the board
  (`0` = base board, `1` = second board).
- `shx_name`: name in the SHX, written by the app. The field looks editable,
  but the app overwrites it at startup and when it reconnects to the SHX after
  an outage.
- `name`: your own name to show in Home Assistant, replacing the name from the
  SHX. Leave it empty to keep the SHX name.

After each successful connection to the SHX, the app adds an entry for every
supported port that has a name in the SHX and is not listed yet, and keeps
`shx_name` current. It never changes `name`. The list stays empty until the
first successful connection, and you must reload the configuration page to see
it. Changes to `labels` take effect after an app restart.

- The SHX does not send its built-in names, so those entries show only `port`.
- If a port has no name in the SHX any more, the app clears `shx_name` and
  removes the entry if you have not set `name`. An entry for a port without a
  name in the SHX and without `name` also disappears.
- If you delete a detected entry, it comes back without `name` at the next
  start or when the app connects to the SHX again.
- To include a port that has no name in the SHX, add an entry with `port` and
  `name`. To find the port ID, check the app log for `port without a name`: on
  startup, the app logs every supported unnamed port with its kind and first
  value (for example `port=X0.9 kind=temperature value=23.4`). Inputs without a
  valid value (nothing connected) are not listed, while outputs are always
  listed because the SHX does not tell if something is connected to them.
  Restart the app to see the list with current values. A label for a port that
  does not exist, for example on a missing second board, writes a warning to the
  app log.
- If updating `labels` fails, for example because the Supervisor refuses the
  update, the app logs a warning and continues. It tries again only at the next
  start or when it connects to the SHX again, not when only the MQTT connection
  comes back.
- Before going back to an older version of the app without restoring a backup,
  stop the app and remove all entries that have no `port` or no `name`,
  because they are not valid in older versions.

```yaml
labels:
  - port: X0.1
    name: Outside temperature
  - port: Y0.1
    shx_name: Name A
    name: Circulation pump
  - port: X0.14
    shx_name: Name B
```

### `controls`

Optional list of ports (default: empty) that you can control from Home
Assistant: inputs that are a switch, and outputs. Nothing changes for existing
installations. A listed port is shown even without a name in the SHX or in
`labels`. A listed port that does not exist or is neither a switch input nor an
output gets a warning in the app log. Changes need an app restart.

Each listed port gets a select entity with **Auto**, **On**, and **Off**:

- **Auto:** the SHX decides.
- **On / Off for a switch input:** the SHX ignores the real switch and applies
  its own rules (times, temperatures) as if the switch had this position. The
  input's binary sensor shows this value, not the real switch.
- **On / Off for an output:** the SHX ignores its own rules for this output,
  including those that protect the heating (for example against frost or
  overheating). **On** sets the output to its maximum. There is no time limit.

> **Warning:** The SHX does not tell what an output drives. Do not list a port
> unless you know what is connected to it, and never list inputs that are
> safety, flow, or fault contacts.

- The manual switches inside the controller still have priority (see
  [Entities](#entities)).
- The app stores your choices in `/data/controls.json` and sets them again each
  time it starts or connects to the SHX again, because the SHX forgets them at a
  restart. Only the choice made in Home Assistant counts: a change made on the
  SHX itself stays and is shown by the select until the next start or reconnect,
  when the app replaces it. After a power cut, this needs the MQTT broker too:
  the app sets nothing until Home Assistant provides the broker. Known gap: a
  restart of the SHX that falls completely between two polls is not noticed, so
  the choice comes back only at the next connect.
- Before removing a port from `controls` or uninstalling the app, select
  **Auto**; otherwise the SHX stays in manual mode until it restarts. After
  removal, the app forgets the choice and logs a warning at each connect for any
  port in manual mode that is not listed.
- A command takes effect between two polls, so it can take some seconds. The
  state is published right after the write, and again after an extra poll.
- If the SHX refuses a choice, the app logs an error, keeps running, and does
  not repeat it until the next choice, start, or connect. If the SHX does not
  answer a write, the connection ends and is opened again; after two writes
  without an answer, the app stops setting that choice until you select an
  option again or restart the app.
- Commands are received only for listed ports. Anyone who can publish on the
  MQTT broker can send commands.

### `device`

The serial port that the SHX is connected to.

### `serial`

The collapsed section **Serial port settings**:

- `baud_rate`: serial baud rate: `9600`, `19200`, `38400`, `57600` (default), or
  `115200`.
- `parity`: serial parity: `none` (default), `even`, or `odd`.
- `stop_bits`: number of serial stop bits: `1` (default) or `2`.

The defaults match the SHX as documented by the vendor (57600 8N1). Change them
only if your controller is set up differently; with wrong values the controller
does not answer. The app then tries again and again, and its log asks you to
check these options. If the serial adapter does not support a value, the app also
tries again, and the log says that the driver did not apply it.

Before version 0.9.0, these three options were not in a group. The app ignores
the old values, so set them again in this section and restart the app if yours
are not the defaults.
