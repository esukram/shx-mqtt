# Serial connection

RS232 line parameters, cable wiring, and why the app configures the serial port
the way it does. Back to [index.md](index.md).

## Line and cable

- Interface: RS232, default `57600` baud, `8` data bits, `none` parity, `1`
  stop bit (57600 8N1, matching the vendor default), no flow control.
- App options in the group `serial` (logged at startup together with the device):
  - `baud_rate`: `9600`, `19200`, `38400`, `57600` (default), `115200`. `9600`
    is the lowest choice because the longest reply (212 bytes, see
    [records.md](records.md)) takes about a quarter of a second there, fitting
    within the `1 s` timeout ([telegrams.md](telegrams.md)); slower rates would
    not fit safely.
  - `parity`: `none` (default), `even`, `odd`.
  - `stop_bits`: `1` (default), `2`.
- Fixed (not configurable):
  - `8` data bits: telegrams are binary and use all 8 bits.
  - No flow control: the 3-wire cable has no lines for hardware flow control,
    and software flow control would swallow data bytes.
- Cable: 3-wire null-modem cable on SUB-D 9 connectors (pin 2 to pin 3, pin 3
  to pin 2, pin 5 to pin 5).

## Port setup

Implemented in
[`shx-mqtt/internal/serial/serial.go`](../shx-mqtt/internal/serial/serial.go):

- **Non-blocking, raw mode:** the 3-wire cable has no carrier signal, Go needs
  non-blocking mode for deadlines, and raw mode passes binary telegrams
  unchanged without echo, flow control, or byte translation.
- **Settings check:** the app compares the line settings the driver reports
  with the requested ones. If they differ, it sends nothing and
  [tries again](recovery.md).
- **`VMIN = 1`:** makes reads wait for at least one byte until the deadline
  instead of returning `io.EOF` when no data is buffered.
- **Exclusive access:** `flock` and `TIOCEXCL` stop programs that try to open
  the port later. A program that already has the port open and does not use
  `flock` can keep using it, taking replies or mixing telegrams, so stop all
  other programs using the port before the app starts.
- **Flush on open:** discards leftover bytes from earlier communication.
