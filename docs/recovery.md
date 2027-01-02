# Recovery after failures

What the app does when the SHX, the serial port, or the MQTT broker fails. Back
to [index.md](index.md).

Implemented in `run`, `connect`, and `controls` in
[`shx-mqtt/cmd/shx-mqtt/main.go`](../shx-mqtt/cmd/shx-mqtt/main.go) and
[`shx-mqtt/cmd/shx-mqtt/controls.go`](../shx-mqtt/cmd/shx-mqtt/controls.go).

## Attempts

- An attempt opens the serial port, checks the firmware, reads the main screen,
  the ports and the names, updates `labels` in the Supervisor (see
  [mqtt.md](mqtt.md)), looks up the broker, connects to it, and polls until
  something fails. Nothing is kept from the attempt before, because the SHX can
  come back with other settings. There are two exceptions: the control choices
  (see below), and which ports without a name are already in the log, so that an
  outage does not repeat them. The app
  reads the options it uses (`/data/options.json`) only once at startup.
- Updating `labels` does not end the attempt when it fails: the app logs a
  warning and continues, because only the configuration page needs the detected
  names. If the update fails, the app tries it again only at its next start or
  in a later attempt (when it connects to the SHX again), not when only the
  MQTT connection comes back. For the same reason, the app can also overwrite
  `shx_name` when a new attempt connects to the SHX after an outage, not only
  at app start.
- The end of an attempt closes the serial port and the broker connection. The
  broker then publishes `offline` (see [mqtt.md](mqtt.md)).
- The number of attempts is not limited. The delay before the next one is `1 s`
  and doubles up to `60 s`. It starts at `1 s` again after three successful polls
  in one attempt. Fewer are not enough: one tick can already wait when the
  polling starts, and the next can follow at once. An SHX that always fails soon
  after the start would then get an attempt every second.
- **Control choices:** the app stores each choice made in Home Assistant at once
  in `/data/controls.json` (atomic replace, synced; if this fails, it tries to
  delete the file, so that an older choice does not come back) and sets them
  again at each start or reconnect to the SHX, because the SHX forgets them at a
  restart. Only the choice made in Home Assistant counts, so a change made on the
  SHX itself is replaced at the next start or reconnect. The app sets them only
  after the Supervisor has returned a broker. Known gap: a restart of the SHX that
  falls completely between two polls is not noticed, so the choice comes back only
  at the next connect. After a port is removed from `controls`, the
  app forgets its choice and logs a warning at each connect if it is still in
  manual mode.
- **Write errors:** if the SHX refuses a choice (`ErrNotSet`), the app logs an
  error, keeps running, and does not repeat it until the next choice, start, or
  connect. If the SHX does not answer a write (`ErrUnconfirmed`), the attempt
  ends and the connection is opened again; after two writes without an answer,
  the app stops setting that choice until the user selects an option again or
  the app restarts.
- [mqtt.md](mqtt.md) describes which broker failures end an attempt.

## Temporary and permanent errors

Only these errors end the app, because another attempt cannot help or is not
safe:

| Permanent error | Reason |
| --- | --- |
| Invalid app options | They change only with a restart of the app. |
| Unsupported firmware | The reads are not known to be safe (see [safety.md](safety.md)). |

All other errors are temporary. Some of them are not obvious:

| Temporary error | Reason |
| --- | --- |
| The SHX refuses a request | All requests are known to work on this firmware, and we have observed only one boot of the SHX. |
| The broker rejects the credentials | They come from the Supervisor and not from the user. Each attempt asks for them again, and the broker can reject them while its user database is not ready. |
| The Supervisor knows no broker | The broker app can start later. |
| The serial port is in use | The other program can end. |
| The serial driver does not apply the line parameters | The adapter may not support them, but a temporary USB error can look the same: after one, the Linux driver `ch341` keeps the old parameters without reporting an error. The app sends nothing to the SHX in this case. |

## First telegram after a failure

A telegram that was sent incompletely is not repeated at once (see
[telegrams.md](telegrams.md)), but the next connection also sends a telegram. It
is always the firmware request, and the app is silent for the `quietTime` of
`10 s` before it, also when the app starts. When the app closes the port, it waits
until the last telegram has left the adapter (`connection.go`).

If the controller still waits for the rest of the old request, it sees a
combination of both. For a write, this can be another valid write, see
[Allowed writes in safety.md](safety.md#allowed-writes). For a read, it is safe:
after at least 4 bytes of the old request, so with its length, the combination
is either the old allowed request or has a wrong checksum
(`TestFirmwareRequestIsSafeAfterIncompleteRequest`). After fewer bytes, it has a
length that no request of the app has. We do not know how the controller handles
such a telegram.

**How long the controller waits:** measured on one real controller with firmware
1.30, by sending telegrams in two parts with a pause:

| Telegram | Parts (bytes) | Answered up to | No answer from |
| --- | --- | --- | --- |
| Firmware request | 5 + 5 | `3.38 s` | `3.38 s` |
| Write of an input | 12 + 13 | `0.05 s` | `3.5 s` |
| Write of an output | 12 + 19 | `0.05 s` | `3.5 s` |

For the writes, no pause between these two was tried.

So it waits about `3.4 s`. This varies a little: of two firmware requests with a
pause of `3.376 s`, only one had an answer. After this time, the controller
discards the first part, ignores the second one without a refusal, and answers
the next complete telegram. Pauses of `10.5 s` also had no answer. The writes
contained the record as it was, and no setting changed.

## What the SHX does after a restart

Observed once, with one controller that was switched off for 2 to 3 s (estimated)
and polled during its whole boot. So this is an example and not a guarantee:

- It needed about 20 s from power-on to its first valid reply.
- Before that, it sent about 1,500 bytes that were not valid replies. They
  started roughly 6 to 11 s after power-on. The app skips them (see
  [telegrams.md](telegrams.md)).
- It came back with the same firmware version and configuration.
- The inputs were plausible in the first complete read. So the app has no
  settling delay.
- Two outputs had other values until about 28 s after the first valid reply, and
  then their values from before the restart. This fits a start sequence of the
  heating, but nobody checked the devices. So the app publishes the first values
  of the outputs as they are.
