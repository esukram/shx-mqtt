# Controller safety

Why some SHX reads corrupt controller memory, the rules that prevent it, allowed
reads and writes, and how to add a new read safely. Back to [index.md](index.md).

## Why reads can be dangerous

On firmware 1.30, reading heat meters (`wz`, `skz = 0x07`, decimal 7) or hour
counters (`bz`, `skz = 0x0E`, decimal 14) at an index that does not exist is
**not** refused by the controller. Instead, it can overwrite other settings in
the controller's RAM until the controller is restarted.

This happened once on a real controller, when a script increased the index of
each record type until the controller refused it:

- **Effect:** about 120 records had wrong settings: room controllers, inputs,
  time switches, watchers, boards and the general parameters. For example, a
  temperature input got an offset of +100 K and another input lost its type. The
  controller continued to control the heating with these values.
- **No error:** the controller answered these reads like all others, so the
  client could not notice the damage from the replies.
- **Probable cause:** the controller seems to update the calculated fields of a
  heat meter in RAM before it sends them. Beyond the last heat meter, this
  memory belongs to other records. The damage repeated every 135 bytes. This
  fits if a heat meter uses 135 bytes in RAM, more than the 80 bytes that the
  controller sends. The same session also read hour counters beyond their limit.
  We do not know if they caused damage too, so treat them as equally dangerous
  and do not test it.
- **Repair:** a power cycle. The controller then loads its settings from the
  EEPROM. The damage was gone, and the records that we could compare with
  earlier values were correct again. Hour counters and heat meters write their
  values to the EEPROM from time to time, so a wrong value could survive a
  restart. The hour counters showed no sign of this.

## Rules

- Never send a new telegram to a real controller without the owner's approval.
- Never scan record types or instance indexes against a controller to find
  unknown limits. Reading the allow-listed records below is an inventory of
  known records, not a scan.
- Only the two fixed, constant read telegrams and requests built by the
  unexported `readRecord` and `writeRecord` functions in
  [`shx-mqtt/internal/shx/request.go`](../shx-mqtt/internal/shx/request.go) are
  sent. `readRecord` allows only the records listed below and returns an error
  before anything is sent for any other record.
- Never write anything except the [Allowed writes](#allowed-writes). Writes to
  the EEPROM, resets, writes of single parameters and all other
  [operation codes](telegrams.md#operation-codes) stay forbidden.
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

All of the allowed records above were read on a real controller without changes
to its memory. That is one controller, so it is not a guarantee.

## Allowed writes

`Client.SetInput` and `Client.SetOutput` in
[`shx-mqtt/internal/shx/write.go`](../shx-mqtt/internal/shx/write.go) can set a
terminal to `Auto`, `On`, or `Off` using operation `0x53` (write record to RAM).
The app calls these methods only for ports listed in the `controls` option
(default empty, so by default the app only reads).

- **Scope:** only switch inputs (type `0`) and outputs in
  [Allow-listed reads](#allow-listed-reads). Of the settings, only the operating
  mode and the manual value change (see [records.md](records.md)).
- **Effect on the controller:** for an input in manual mode, the controller
  applies its own rules using the manual value instead of the real switch. An
  output in manual mode ignores the controller's rules, including those that
  protect the heating. The manual switches on the board still have priority
  (see [hardware.md](hardware.md#manual-switches)).
- **Simulator:** [`shx-mqtt/internal/shx/shxtest/simulator.go`](../shx-mqtt/internal/shx/shxtest/simulator.go)
  enforces its own, separately written rules for writes (`Record.writable`).
- **Tested on one real controller** (supervised by the owner, before this code
  existed): `On`, `Off`, and `Auto` for two switch inputs and one output, held
  for at most about 90 s. The output followed in about 1 s; a changed input took
  about 5 to 6 s to switch the output. Other settings that were compared did not
  change. **Not tested:** a longer manual mode, and a restart of the controller
  during manual mode (only the vendor says that a restart undoes RAM writes).
- **Open risk (must be solved before this is released):** if a write breaks
  off, the controller may still wait for the rest, and the next firmware requests
  (up to three, one per second) can complete it to a valid but wrong write of the
  same record (by calculation in about 1 of 265 cases for inputs, 1 of 390 for
  outputs). It is not known how long the controller waits. This must be measured
  with the owner's approval. The `quietTime` of the app (see
  [recovery.md](recovery.md#first-telegram-after-a-failure)) must be longer.
  `TestFirmwareRequestIsSafeAfterIncompleteRequest` (see
  [recovery.md](recovery.md#first-telegram-after-a-failure)) covers only reads.

## Record types and limits

This table is **not** a list of allowed reads. It contains what we know about
firmware 1.30 from one controller, so that nobody has to scan for it again. See
[records.md](records.md) and [modules.md](modules.md) for the layouts.

| `skz` | Vendor name | Record | Valid `vsi` | Beyond the limit |
| --- | --- | --- | --- | --- |
| `0x01` (1) | `df` | Difference controller | `0..47` | Refused |
| `0x03` (3) | `mi` | Mixer | `0..19` | Refused |
| `0x04` (4) | `rc` | Calculation module | `0..101` | Refused |
| `0x05` (5) | `rg` | PI controller | `0..19` | Refused |
| `0x06` (6) | `su` | Time switch | `0..31` | Refused |
| `0x07` (7) | `wz` | Heat meter | `0..3` | **Corrupts RAM** |
| `0x08` (8) | `dz` | Date and time | `0` | Not known |
| `0x09` (9) | `ay` | Output | `0..107` (9 boards with 12 records) | Refused |
| `0x0A` (10) | `fx` | Input | `0..143` (9 boards with 16 records) | Refused |
| `0x0B` (11) | `lg` | Logic module | `0..239` | Refused |
| `0x0C` (12) | `zt` | Timer | `0..101` | Refused |
| `0x0D` (13) | `ap` | General parameters | `0` | Not known |
| `0x0E` (14) | `bz` | Hour counter | `0..15` | **Not refused, can corrupt RAM** |
| `0x0F` (15) | `er` | Board | `0..8` | Starts again at index 0 |
| `0x10` (16) | | Firmware version | `0` | Not known |
| `0x11` (17) | `vg` | Comparator | `0..103` | Refused |
| `0x12` (18) | `an` | Demand | `0..17` | Refused |
| `0x13` (19) | `at` | Heating curve | `0..19` | Refused |
| `0x14` (20) | `rr` | Room controller | `0..79` | Refused |
| `0x15` (21) | `sn` | Custom name | `0..149` | Refused |
| `0x16` (22) | `tx` | Info text | `0..47` | Refused |
| `0x17` (23) | `sf` | System event | `0..5` | Refused |
| `0x1A` (26) | `wa` | Watcher | `0..19` | Refused |
| `0x1B` (27) | `el` | Express list | `0..83` | Refused |

- **Hour counters:** the indexes `16..47` look like empty records, but we do not
  know if they exist. Use only `0..15`.
- **All valid records** in this table (1,378) were read twice after the restart.
  The records that were compared after each record type did not change.
- **`skz = 0x02`:** never send it. The controller does not answer, and it ignores
  all telegrams for the next 3 to 4 s.
- **`skz = 0x18` (24) and `0x19` (25):** the controller answers with 26 and 145
  data bytes, but the vendor does not document these types. Do not read them.
- **`skz = 0x00` and `0x1C` to `0x28` (28 to 40):** no answer in a single
  attempt. They could also block the serial line. Do not send them.
- **All other types** were never sent. Do not send them.

## Adding a new read safely

1. Use a documented record type and verify its layout (see
   [records.md](records.md) and [modules.md](modules.md) for the layouts and
   [telegrams.md](telegrams.md) for framing).
2. Use only the indexes from [Record types and limits](#record-types-and-limits),
   and only those that the app needs.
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
7. Do this first run in the following order, with exclusive access to the serial
   port and without the automatic retries and attempts of the app:
   1. Read the firmware version. Continue only if it is `1.30`.
   2. Read allow-listed records whose settings do not change: the general
      parameters, board `1`, and the inputs `0..31`. Always read complete
      records. Keep the data only in memory, because it is sensitive.
   3. Send the new telegram once.
   4. Read the records from step 2 again, and compare each one before you read
      the next. For the inputs, compare only the bytes `0..11`, because the
      current values follow.

   Stop at the first failed write, refusal, missing or invalid reply, or changed
   byte, and send nothing more. If this happens from step 3 on, ask the owner to
   switch the controller off and on at once. If no byte changed, this does
   **not** prove that there is no damage: the check covers only a few records,
   and the scan described above mostly damaged other types.
