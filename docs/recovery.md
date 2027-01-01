# Recovery after failures

What the app does when the SHX, the serial port, or the MQTT broker fails. Back
to [index.md](index.md).

Implemented in `run` and `connect` in
[`shx-mqtt/cmd/shx-mqtt/main.go`](../shx-mqtt/cmd/shx-mqtt/main.go).

## Attempts

- An attempt opens the serial port, checks the firmware, reads the main screen,
  the ports and the names, looks up the broker, connects to it, and polls until
  something fails. Nothing is kept from the attempt before, because the SHX can
  come back with other settings. Only the app options are read once.
- The end of an attempt closes the serial port and the broker connection. The
  broker then publishes `offline` (see [mqtt.md](mqtt.md)).
- The number of attempts is not limited. The delay before the next one is `1 s`
  and doubles up to `60 s`. It starts at `1 s` again after two successful polls
  in one attempt. One poll is not enough, because the first tick can already
  wait when the polling starts: an SHX that always fails soon after the start
  would then get an attempt every second.
- A lost broker connection does not end an attempt: the MQTT library reconnects
  by itself. Only the first connection of an attempt can fail it.

## Temporary and permanent errors

Only these errors end the app, because another attempt cannot help or is not
safe:

| Permanent error | Reason |
| --- | --- |
| Invalid app options | They change only with a restart of the app. |
| The serial driver does not apply the line parameters | The adapter does not support the options, so this is the same as an invalid option. |
| Unsupported firmware | The reads are not known to be safe (see [safety.md](safety.md)). |

All other errors are temporary. Some of them are not obvious:

| Temporary error | Reason |
| --- | --- |
| The SHX refuses a request | All requests are known to work on this firmware, and we do not know how the SHX behaves while it boots. |
| The broker rejects the credentials | They come from the Supervisor and not from the user. Each attempt asks for them again, and the broker can reject them while its user database is not ready. |
| The Supervisor knows no broker | The broker app can start later. |
| The serial port is in use | The other program can end. |

## First telegram after a failure

An incomplete write is not repeated at once (see [telegrams.md](telegrams.md)),
but the next attempt also sends a telegram, at least `1 s` later. It is always
the firmware request. If the controller still waits for the rest of the old
request, it sees a combination of both. After at least 4 bytes of the old
request, so with its length, the combination is either the old allowed request
or has a wrong checksum
(`TestFirmwareRequestIsSafeAfterIncompleteRequest`). After fewer bytes, it has a
length that no request of the app has. We do not know how the controller handles
such a telegram, or when it gives up waiting for the rest. This was the same
when the app ended and was started again.

## Open point

We do not know how long the SHX takes to boot, what it sends meanwhile, or if its
first values after a boot are valid. So the app has no settling delay: it
publishes the first values that it can read.
