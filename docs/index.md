# Developer documentation

Protocol notes and safety rules for talking to a SOLARier SHX heating
controller.

> **Important:** never send a new telegram to a real controller without the
> owner's approval, because some reads corrupt its RAM. See
> [safety.md](safety.md).

| File | What is in it | Read it when |
| --- | --- | --- |
| [safety.md](safety.md) | Why reads can corrupt RAM, controller safety rules, allowed reads and writes, all record types with their index limits, and steps to add a new read. | Before adding a request or touching a real controller. |
| [hardware.md](hardware.md) | Boards, terminals, output types, manual switches, and communication ports. | Connecting a controller, or judging what an output value means. |
| [serial-connection.md](serial-connection.md) | RS232 line parameters, cable pinout, and port setup reasons. | Changing serial setup or debugging connection issues. |
| [telegrams.md](telegrams.md) | Telegram layout, operation codes, replies, checksum, and read/write/retry behavior. | Working on framing, parsing, or error handling. |
| [records.md](records.md) | Records read by the app, offsets, text encoding, sensitive fields, and which data from a real installation must stay private. | Decoding controller data, adding record fields, or writing examples and tests. |
| [modules.md](modules.md) | Layouts and codes of the records that the app does not read: control modules, clock, counters, texts, and system events. | Planning a feature that needs another record. |
| [recovery.md](recovery.md) | Attempts and their delay after a failure, and which errors end the app. | Changing error handling, or adding a new error. |
| [mqtt.md](mqtt.md) | Supervisor API (app options, broker lookup), MQTT topics and payloads, public interface, reconnect, and last will. | Changing MQTT publishing, discovery, or Supervisor calls. |

For how the test suite is organized and run, see
[Tests in DEVELOPMENT.md](../DEVELOPMENT.md#tests).
