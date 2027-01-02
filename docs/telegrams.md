# Telegrams, reading and writing

SHX telegram framing, reply rules, checksum checks, and how the client reads,
retries and writes. Back to [index.md](index.md).

## Telegram format

All multi-byte integers are big-endian. Single hexadecimal values use a `0x`
prefix; complete telegrams are written as plain hexadecimal bytes. See
[records.md](records.md) for the requests and payloads used by the app.

| Offset | Size | Field | Meaning |
| --- | --- | --- | --- |
| `0..1` | 2 | `0x7F 0x7F` | Start marker. |
| `2..3` | 2 | `length` | Number of bytes after the length field, including the checksum (`data size + 6`). |
| `4` | 1 | `vkz` | Operation code (*Verarbeitungskennzeichen*), see [Operation codes](#operation-codes). |
| `5` | 1 | `skz` | Record type (*Satzartkennzeichen*). |
| `6..7` | 2 | `vsi` | 0-based instance index of the record (`0x0000` for single-instance records). It counts across all boards. The vendor describes the high byte as the board number for inputs and outputs, but firmware 1.30 refuses `0x0100` for both. |
| `8` | 1 | `vsis` | Parameter sub-index (`0x00` when reading a full record). |
| `9..9+n-1` | `n` | `data` | Payload bytes (`0` bytes in a read request). |
| `9+n` | 1 | `checksum` | Low byte of `(sum of all preceding bytes, including 0x7F 0x7F) + 1`. |

## Operation codes

From the vendor description. This list is for reading traces and recognizing
dangerous telegrams. **Only `0x4C` is allowed, and `0x53` for a few records**;
see [safety.md](safety.md).

| `vkz` | Meaning |
| --- | --- |
| `0x4C` (`'L'`) | Read a record from RAM. |
| `0x6C` (`'l'`) | Read a record from RAM. The difference from `0x4C` is not known. |
| `0x53` (`'S'`) | **Write** a record to RAM. The change is lost at a restart. |
| `0x73` (`'s'`) | **Write** one parameter, selected with `vsis`, to RAM. |
| `0x45` (`'E'`) | **Write** a record to EEPROM. RAM stays unchanged, so a restart may be needed. |
| `0x65` (`'e'`) | **Write** one parameter, selected with `vsis`, to EEPROM. |
| `0x43` (`'C'`) | **Write** a record to RAM and EEPROM. Only in a vendor example. |
| `0x52` (`'R'`) | **Reset** the CPU: `skz` `0x7E` is a warm start, `skz` `0x7F` uses the watchdog. |
| `0x55` (`'U'`) | **Development functions** that read and write (error memory, EEPROM, log level, simulation, tests). |
| `0x75` (`'u'`) | Only from the controller: log output. `skz` is `'E'` (error), `'L'` (log), `'U'` (update) or `'B'` (memory dump). |
| `0x00` | Only from the controller: answer to a write, or refusal. |

## Replies

- **Read reply:** repeats `vkz` (`0x4C`), `skz`, `vsi`, and `vsis`, and puts
  the record bytes in `data` (`length = data size + 6`).
- **Refusal:** has `length` `0x0007`, `vkz` `0x00`, the same `skz`, `vsi`, and
  `vsis`, and one data byte `0xFF` (for example
  `7F 7F 00 07 00 10 00 00 00 FF 15`).
- **Answer to a write:** same layout as a refusal, with the data byte `0x01` for
  success and `0xFF` for an error.
- **No answer:** the controller sends nothing for most record types that it does
  not know, instead of a refusal. See
  [safety.md](safety.md#record-types-and-limits) for what we know about them.
- **Time:** a read with a 30-byte record took 0.10 to 0.18 s until the last byte
  of the reply, and about 2,200 reads in a row took 0.18 s each on average.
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

## How the client writes

Implemented in
[`shx-mqtt/internal/shx/write.go`](../shx-mqtt/internal/shx/write.go)
(`Client.SetInput` and `Client.SetOutput`):

- Checks the firmware version.
- Reads the record twice and compares the settings, which are the offsets `0..11`
  of an input and `0..12` of an output (the checksum is one byte, and a write
  replaces the whole record).
- Writes nothing if the record already has the requested mode and manual value.
- Sends the write telegram once, waits for the answer `0x01`, then reads the
  record again and compares the settings.
- Sends the current values, and the last activity of an output, back as they were
  read. So they can be out of date for a moment.
- `ErrNotSet` means that the mode could not be set or confirmed, but the
  connection can still be used (not eligible, different reads, refused, or other
  settings after the write). In the last case, the mode can have changed.
- `ErrUnconfirmed` means the controller did not answer the write. The client
  never repeats it, but the app can set the choice again after it has connected
  again. `ErrUnconfirmed` and all other errors
  besides `ErrNotSet` end the connection (see [recovery.md](recovery.md)).
