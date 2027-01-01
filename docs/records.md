# Records

The SHX records the client can read, their request and reply layouts, text
encoding, and sensitive fields. Back to [index.md](index.md).

Single hexadecimal values use a `0x` prefix (record types also list the decimal
number); complete telegrams are written as plain hexadecimal bytes. See
[telegrams.md](telegrams.md) for framing and [safety.md](safety.md) before
adding a record. Offsets below are 0-based within the `data` field of the
reply.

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

## Terminals

Each board has 16 inputs (`X`) and 8 outputs (`Y`). Terminal names have the
form `X<board>.<number>` (something the controller measures) and
`Y<board>.<number>` (something it switches), where board `0` is the base board
and board `1` is the second board.

The `vsi` field carries the 0-based record index:

- Input: `board * 16 + number - 1`
- Output: `board * 12 + number - 1` (12 records per board; the last 4 have no
  terminal)

## Input (`skz = 0x0A`, decimal 10)

- Example request for `X1.4` (`vsi = 0x0013`, 10 bytes):
  `7F 7F 00 06 4C 0A 00 13 00 6E`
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
- The vendor does not document the type codes; they are inferred from 21 inputs
  of one real system, so treat other codes as unknown.

## Output (`skz = 0x09`, decimal 9)

- Example request for `Y1.8` (`vsi = 0x0013`, 10 bytes):
  `7F 7F 00 06 4C 09 00 13 00 6D`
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

## Board (`skz = 0x0F`, decimal 15)

- Request for index `1` (`vsi = 0x0001`, 10 bytes):
  `7F 7F 00 06 4C 0F 00 01 00 61`
- Reply: 17 bytes total (`length = 0x000D`, 7 data bytes)
- Fields used:
  - Offset `0` (1 byte): `1` if the board exists.
- Only index `1` is read. This is needed because the controller also holds
  records, some with a name, for terminals of missing boards.

## Custom name (`skz = 0x15`, decimal 21)

- Example request for index `24` (`vsi = 0x0018`, 10 bytes):
  `7F 7F 00 06 4C 15 00 18 00 7E`
- Reply: 26 bytes total (`length = 0x0016`, 16 data bytes)
- Fields used:
  - Offset `0` (16 bytes, `0..15`): one text, using the same encoding as the
    main screen lines in General parameters above.
- Name IDs in input and output records:
  - `0`: no name (unused terminal).
  - `1..100`: names built into the controller, which it does not send.
  - `101..250`: custom name at index `ID - 101`.
