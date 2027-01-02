# Records

The SHX records the client can read, their request and reply layouts, text
encoding, and sensitive fields. [modules.md](modules.md) describes the records
that the app does not read. Back to [index.md](index.md).

Single hexadecimal values use a `0x` prefix (record types also list the decimal
number); complete telegrams are written as plain hexadecimal bytes. See
[telegrams.md](telegrams.md) for framing and [safety.md](safety.md) before
adding a record. Offsets below are 0-based within the `data` field of the
reply. The layouts come from the vendor description for firmware 1.20. The
record sizes are the same on firmware 1.30. "Other fields" are not used by the
app, and their values are not verified, unless the text says so.

## Firmware version (`skz = 0x10`, decimal 16)

- Request (10 bytes): `7F 7F 00 06 4C 10 00 00 00 61`
- Reply: 12 bytes total (`length = 0x0008`, 2 data bytes)
- Fields:
  - Offset `0` (1 byte): major version.
  - Offset `1` (1 byte): minor version (displayed with two digits).
- Example reply for firmware 1.30 (`0x01` = 1, `0x1E` = 30):
  `7F 7F 00 08 4C 10 00 00 00 01 1E 82`

## General parameters (`skz = 0x0D`, decimal 13)

- Request (10 bytes): `7F 7F 00 06 4C 0D 00 00 00 5E`
- Reply: 212 bytes total (`length = 0x00D0`, 202 data bytes)
- Fields used:
  - Offset `116` (20 bytes, `116..135`): main screen line 1.
  - Offset `136` (20 bytes, `136..155`): main screen line 2, for example
    `"< System  Example  >"`.
- Text encoding: Windows-1252. A text shorter than 20 bytes either ends at the
  first NUL (`0x00`) byte (anything after NUL is ignored) or is padded with
  trailing spaces (which are trimmed).
- **Sensitive data:** this record also contains the session code (offset `4`,
  2 bytes) and the controller serial number (offset `156`, 6 bytes). Raw
  received bytes must never be written to logs or included in error messages.
  See [Data of a real installation](#data-of-a-real-installation) for more.
- Other fields:

  | Offset | Size | Field |
  | --- | --- | --- |
  | `0` | 1 | Display type |
  | `1` | 1 | Session startup |
  | `2` | 2 | Session timeout in minutes |
  | `6` | 2 | Waiting time of the blocking protection in minutes |
  | `8` | 1 | Automatic daylight saving time |
  | `9` | 1 | Baud rate for the boot log (code not known) |
  | `10` | 1 | Baud rate for import and export (code not known) |
  | `11` | 1 | Baud rate for the modem (code not known) |
  | `12` | 1 | Modem initialization mode |
  | `13` | 100 | Modem initialization text |
  | `113` | 1 | Bus address |
  | `114` | 1 | Bus mask |
  | `115` | 1 | Port usage (code not known) |
  | `162` | 20 | Startup screen line 1 |
  | `182` | 20 | Startup screen line 2 |

## Terminals

Terminal names have the form `X<board>.<number>` for an input (something the
controller measures) and `Y<board>.<number>` for an output (something it
switches). See [hardware.md](hardware.md#boards-and-terminals) for the numbers of
the boards and their terminals.

The `vsi` field carries the 0-based record index:

- Input: `board * 16 + number - 1`
- Output: `board * 12 + number - 1` (12 records per board; the last 4 have no
  terminal)

## Input (`skz = 0x0A`, decimal 10)

- Example request for `X1.14` (`vsi = 0x001D`, 10 bytes):
  `7F 7F 00 06 4C 0A 00 1D 00 78`
- Reply: 25 bytes total (`length = 0x0015`, 15 data bytes)
- Fields used:
  - Offset `1` (1 byte): input type:
    - `0`: switch or contact (value `0` or `1000`, that is `0.0` or `100.0`).
    - `1`: temperature in °C.
    - `4`: room dial, a wall unit with two knobs: a setpoint adjustment
      (minus, 0, plus) and a mode switch (moon, Auto, sun, off).
  - Offset `2` (1 byte): name ID (see Custom name below).
  - Offset `12` (1 byte): mode switch position (only for room dials), tested on
    one real unit by setting each position by hand: `0` = Auto, `1` = sun
    (day), `2` = moon (night), `3` = off ("Aus").
  - Offset `13` (2 bytes, `13..14`): signed 16-bit value in tenths. Both
    `0x7FFF` and `0x8000` mean there is no valid value: `0x7FFF` is what open
    (unconnected) inputs report; `0x8000` was seen once on an unused input, and
    its exact cause is not known. For a room dial, this is the setpoint knob
    (full minus `-2.9`, middle `-0.1` to `0.0`, full plus `2.2`, so most likely
    kelvin added to the room setpoint; not documented by the vendor). The value
    moves by a few tenths while the mode switch is turned.
- Temperatures seem to have a resolution of only about 0.5 to 0.6 K, although the
  value is in tenths: on one real unit, two inputs flipped between two neighboring
  values for minutes, without values in between. We assume that these are steps of
  the analog-to-digital converter. See the temperature filter in
  [mqtt.md](mqtt.md#publishing-last-will-reconnect-and-limits).
- The vendor does not document the type codes; they are inferred
  from the inputs of one real system, so treat other codes as unknown.
- Other fields:

  | Offset | Size | Field |
  | --- | --- | --- |
  | `0` | 1 | Operating mode (`0` = automatic, `1` = manual) |
  | `3` | 1 | Unit |
  | `4` | 2 | Damping (scale not known) |
  | `6` | 1 | Manual position of the mode switch (only for room dials) |
  | `7` | 2 | Manual value in tenths (not for room dials; for switches, `1000` = on, `0` = off) |
  | `9` | 2 | Sensor offset, signed, in tenths. The value at offset `13` already includes it (verified). |
  | `11` | 1 | Always `0` |

- While a switch input is in manual mode, the value at offset `13` is the manual
  value; the position of the real switch is not visible. The controller then
  applies its own rules to this value (tested on one real controller). The app
  never writes to inputs, see
  [Allowed writes in safety.md](safety.md#allowed-writes).

## Output (`skz = 0x09`, decimal 9)

- Example request for `Y1.5` (`vsi = 0x0010`, 10 bytes):
  `7F 7F 00 06 4C 09 00 10 00 6A`
- Reply: 31 bytes total (`length = 0x001B`, 21 data bytes)
- Fields used:
  - Offset `2` (1 byte): name ID (see Custom name below).
  - Offset `3` (1 byte): minimum in percent.
  - Offset `4` (1 byte): maximum in percent. A minimum below the maximum means
    the controller can vary the output, for example the speed of a pump.
  - Offset `13` (2 bytes, `13..14`): signed 16-bit value in percent (not in
    tenths); `0` means off.
- The record does not say whether the output is a pump, valve, mixer, or
  heater.
- Other fields:

  | Offset | Size | Field |
  | --- | --- | --- |
  | `0` | 1 | Operating mode (`0` = automatic, `1` = manual) |
  | `1` | 1 | Always `0` |
  | `5` | 1 | Manual value in percent (`On` = maximum at offset `4`, `Off` = `0`) |
  | `6` | 2 | Damping (scale not known) |
  | `8` | 1 | Override condition: operator, see [modules.md](modules.md#conditions) |
  | `9` | 3 | Override condition: condition ref, see [modules.md](modules.md#references) |
  | `12` | 1 | Run time of the blocking protection in seconds |
  | `15` | 6 | Time of the last activity, see [modules.md](modules.md#dates-and-times). Lost at a restart. |

- Setting an output (`Client.SetOutput`, see
  [Allowed writes in safety.md](safety.md#allowed-writes)) changes only offset
  `0` and (for `On`/`Off`) offset `5`. `Auto` keeps the manual value, which then
  has no effect (so after `Off` and then `Auto`, it stays `0`).

## Board (`skz = 0x0F`, decimal 15)

- Request for index `1` (`vsi = 0x0001`, 10 bytes):
  `7F 7F 00 06 4C 0F 00 01 00 61`
- Reply: 17 bytes total (`length = 0x000D`, 7 data bytes)
- Fields used:
  - Offset `0` (1 byte): `1` if the board exists.
- Only index `1` is read. This is needed because the controller also holds
  records, some with a name, for terminals of missing boards.
- Other fields:

  | Offset | Size | Field |
  | --- | --- | --- |
  | `1` | 1 | Name ID |
  | `2` | 1 | Board type |
  | `3` | 1 | Display |
  | `4` | 1 | Major version (only the base board reported one; the other board reported `0`) |
  | `5` | 1 | Minor version |
  | `6` | 1 | State of the CAN bus |

## Custom name (`skz = 0x15`, decimal 21)

- Example request for index `0` (`vsi = 0x0000`, 10 bytes):
  `7F 7F 00 06 4C 15 00 00 00 66`
- Reply: 26 bytes total (`length = 0x0016`, 16 data bytes)
- Fields used:
  - Offset `0` (16 bytes, `0..15`): one text, using the same encoding as the
    main screen lines in General parameters above.
- Name IDs in input and output records:
  - `0`: no name (unused terminal).
  - `1..100`: names built into the controller, which it does not send.
  - `101..250`: custom name at index `ID - 101`.

## Data of a real installation

This repository is public. Never put data from a real installation into code,
tests, documentation, issues, or pull requests. A controller holds such data
here:

| Record | Data |
| --- | --- |
| General parameters | Session code, serial number, main screen line 2 (can contain the owner's name), startup screen, modem text |
| Custom name | Sensor and device names |
| Info text | Free text entered by the installer |
| Date and time, system events, hour counters, heat meters, watchers, last activity of an output | When and how much the heating was used |
| Input, output | Current values, offsets and limits |
| Time switches | Daily routine of the residents |
| All control modules | How the heating is built and configured |

The app passes some of this data on. Remove it before you share any of these:

- **Log:** the main screen texts, the first value of ports without a name, and
  the path of the serial port, which can contain the serial number of the
  adapter (`/dev/serial/by-id/...`).
- **App options** and screenshots of them: custom names (`labels`) and the path of
  the serial port (`device`).
- **MQTT messages** and Home Assistant: custom names, main screen texts and all
  values.

Use invented names and values in examples, such as `Example` and
`< System  Example  >`.

**Exception:** the repository owner can approve a screenshot of Home Assistant
for the user documentation, even if it shows real port names, values and running
times. It must never show anything that identifies a person or the site, such as
a personal name, an address, the main screen texts, a code or a serial number.
Name the approval in the pull request.
