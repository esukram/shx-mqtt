# Developer documentation

Protocol notes and safety rules for talking to a SOLARier SHX heating
controller.

> **Important:** never send a new telegram to a real controller without the
> owner's approval, because some reads corrupt its RAM. See
> [safety.md](safety.md).

| File | What is in it | Read it when |
| --- | --- | --- |
| [safety.md](safety.md) | Why reads can corrupt RAM, controller safety rules, and steps to add a new read. | Before adding a request or touching a real controller. |
| [serial-connection.md](serial-connection.md) | RS232 line parameters, cable pinout, and port setup reasons. | Changing serial setup or debugging connection issues. |
| [telegrams.md](telegrams.md) | Telegram layout, replies, checksum, and read/retry behavior. | Working on framing, parsing, or error handling. |
| [records.md](records.md) | Records read by the app, offsets, text encoding, and sensitive fields. | Decoding controller data or adding record fields. |
| [recovery.md](recovery.md) | Attempts and their delay after a failure, and which errors end the app. | Changing error handling, or adding a new error. |
| [mqtt.md](mqtt.md) | Supervisor API (app options, broker lookup), MQTT topics and payloads, public interface, reconnect, and last will. | Changing MQTT publishing, discovery, or Supervisor calls. |

For how the test suite is organized and run, see
[Tests in DEVELOPMENT.md](../DEVELOPMENT.md#tests).
