# Controller safety

Why some SHX reads corrupt controller memory, the rules that prevent it, and
how to add a new read safely. Back to [index.md](index.md).

## Why reads can be dangerous

On firmware 1.30, reading heat meters (`wz`, `skz = 0x07`, decimal 7) or hour
counters (`bz`, `skz = 0x0E`, decimal 14) at an index that does not exist is
**not** refused by the controller. Instead, it overwrites other settings in the
controller's RAM until the controller is restarted.

## Rules

- Never send a new telegram to a real controller without the owner's approval.
- Never scan record types or instance indexes against a controller to find
  unknown limits. Reading the allow-listed records below is an inventory of
  known records, not a scan.
- Only the two fixed, constant read telegrams and requests built by the
  unexported `readRecord` function in
  [`shx-mqtt/internal/shx/request.go`](../shx-mqtt/internal/shx/request.go) are
  sent. `readRecord` allows only the records listed below and returns an error
  before anything is sent for any other record.
- Writing is not implemented and cannot be triggered from the client.
- Any firmware version other than `1.30` is rejected: the app sends nothing more
  and stops with an error. The version is checked on each connect (at startup
  and after a [failure](recovery.md)) and at the start of each poll, before the
  first port read. Known gap: the version is not checked before each read. If
  the controller restarts with other firmware during the reads after a connect
  or during a poll, and answers again before the 3 attempts of the current read
  are used up, the remaining reads are still sent. Otherwise the connection ends
  and the next connect checks the version.

## Allow-listed reads

`readRecord` always uses opcode `vkz = 0x4C` (read from RAM) and sub-index
`vsis = 0x00`, and permits only these record types and instance indexes
(`vsi`):

| Record | `skz` | Allowed `vsi` |
| --- | --- | --- |
| Input | `0x0A` (decimal 10) | `0..31` |
| Output | `0x09` (decimal 9) | `0..7`, `12..19` |
| Board | `0x0F` (decimal 15) | `1` only |
| Custom name | `0x15` (decimal 21) | `0..149` |

On firmware 1.30, the controller holds 144 input, 108 output, and 150 custom
name records, and refuses higher indexes of these three types; board records
wrap around after 9. All of the allowed records above were read on a real
controller without changes to its memory. That is one controller, so it is not
a guarantee.

## Adding a new read safely

1. Use a documented record type and verify its layout (see
   [records.md](records.md) for existing records and
   [telegrams.md](telegrams.md) for framing).
2. Confirm a known, safe index limit for firmware 1.30.
3. In
   [`shx-mqtt/internal/shx/request.go`](../shx-mqtt/internal/shx/request.go),
   add a fixed constant for a single record, or extend `readRecord` with an
   explicit limit.
4. Update
   [`shx-mqtt/internal/shx/shxtest/simulator.go`](../shx-mqtt/internal/shx/shxtest/simulator.go)
   with its own separate copy of the telegrams and limits (do not share
   constants or limits from `shx`) so a mistake in `request.go` fails the
   tests.
5. Update `TestReadRecordAllowsOnlySafeRecords` in
   [`shx-mqtt/internal/shx/request_test.go`](../shx-mqtt/internal/shx/request_test.go)
   so it lists the allowed records separately, and add tests for valid replies,
   refusals, bad checksums, and decoding.
6. Get the owner's approval before running the new read on a real controller
   for the first time.
