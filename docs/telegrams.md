# Telegrams and reading

SHX telegram framing, reply rules, checksum checks, and how the app reads and
retries requests. Back to [index.md](index.md).

## Telegram format

All multi-byte integers are big-endian. Single hexadecimal values use a `0x`
prefix; complete telegrams are written as plain hexadecimal bytes. See
[records.md](records.md) for the requests and payloads used by the app.

| Offset | Size | Field | Meaning |
| --- | --- | --- | --- |
| `0..1` | 2 | `0x7F 0x7F` | Start marker. |
| `2..3` | 2 | `length` | Number of bytes after the length field, including the checksum (`data size + 6`). |
| `4` | 1 | `vkz` | Operation code (*Verarbeitungskennzeichen*): `0x4C` (`'L'`) reads a record from RAM. |
| `5` | 1 | `skz` | Record type (*Satzartkennzeichen*). |
| `6..7` | 2 | `vsi` | 0-based instance index of the record (`0x0000` for single-instance records). |
| `8` | 1 | `vsis` | Parameter sub-index (`0x00` when reading a full record). |
| `9..9+n-1` | `n` | `data` | Payload bytes (`0` bytes in a read request). |
| `9+n` | 1 | `checksum` | Low byte of `(sum of all preceding bytes, including 0x7F 0x7F) + 1`. |

## Replies

- **Read reply:** repeats `vkz` (`0x4C`), `skz`, `vsi`, and `vsis`, and puts
  the record bytes in `data` (`length = data size + 6`).
- **Refusal:** has `length` `0x0007`, `vkz` `0x00`, the same `skz`, `vsi`, and
  `vsis`, and one data byte `0xFF` (for example
  `7F 7F 00 07 00 10 00 00 00 FF 15`).
- **Checksum:** because the checksum is only one byte, a wrong telegram passes
  with a chance of 1 in 256, so the app also compares the complete header and
  length and skips a reply that contains a second reply header.
- **Unsolicited telegrams:** the controller can send telegrams without a
  request, such as log output with `vkz` `0x75` while it starts up. The app
  skips bytes until it finds a matching header with a valid checksum.
- **No request number:** telegrams carry no sequence ID, so a late reply to an
  earlier request cannot be told apart from a reply to a new one.

## How the app reads

Implemented in
[`shx-mqtt/internal/shx/client.go`](../shx-mqtt/internal/shx/client.go):

- Waits `20 ms` before each telegram, waits up to `1 s` for a reply, and makes
  up to `3` attempts.
- Only a missing valid reply (timeout, silence, truncated reply, or bad
  checksum) is retried.
- Errors that are **not** retried:
  - A failed or incomplete write: another telegram after a partial one could be
    misread by the controller.
  - A refusal (`vkz` `0x00`, data `0xFF`): the controller rejected the request.
  - A lost or broken connection: retrying on a closed or failed port cannot
    succeed.
  - An unsupported firmware version (see [safety.md](safety.md) for the
    reason).
- After one of these errors, or after the last attempt of a read, the connection
  ends. [recovery.md](recovery.md) describes what follows, and what the
  controller sees after an incomplete write.
- When the app is asked to stop during a read, it closes the port, which ends
  the read at once; this is a normal stop and not an error.
