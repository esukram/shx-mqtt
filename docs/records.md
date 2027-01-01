# Records

The SHX records the app reads, their request and reply layouts, text encoding,
and sensitive fields. Back to [index.md](index.md).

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
