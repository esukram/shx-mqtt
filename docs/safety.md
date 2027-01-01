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
- Never scan record types or instance indexes against a controller.
- Only the fixed, constant read telegrams in
  [`shx-mqtt/internal/shx/request.go`](../shx-mqtt/internal/shx/request.go) are
  sent; nothing builds telegrams at run time.
- Writing is not implemented and cannot be triggered from the client.
- Any firmware version other than `1.30` is rejected on connect.

## Adding a new read safely

1. Use a documented record type and verify its layout (see
   [records.md](records.md) for existing records and
   [telegrams.md](telegrams.md) for framing).
2. Confirm a known, safe index limit for firmware 1.30.
3. Add the complete read telegram as a fixed constant in
   [`shx-mqtt/internal/shx/request.go`](../shx-mqtt/internal/shx/request.go).
4. Write the exact same telegram out separately in
   [`shx-mqtt/internal/shx/shxtest/simulator.go`](../shx-mqtt/internal/shx/shxtest/simulator.go)
   (do not share the constant from `shx`) so a mistake in `request.go` fails
   the tests.
5. Add tests for valid replies, refusals, bad checksums, and decoding.
