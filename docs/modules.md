# Control modules

Layouts of the SHX records that the app does not read: the control modules, the
clock, texts and system events. Back to [index.md](index.md).

> **The app does not read these records.** Having their layouts is not
> permission to send a telegram. Follow [Adding a new read safely](safety.md#adding-a-new-read-safely)
> first, and see [Record types and limits](safety.md#record-types-and-limits) for
> the indexes that exist. Wrong indexes of heat meters and hour counters
> can corrupt the controller.

The layouts have the same source as those in [records.md](records.md). The
vendor does not document the codes in the fields or how the modules work: we
inferred this from the field names and from the configuration and values of one
controller. This page says where we are not sure.

## Overview

The controller calculates its outputs with a network of modules. Most modules
read inputs or other modules through references, calculate a current value, and
can switch outputs directly.

- A module with the name ID `0` is not in use. In the express list, the field
  "Active" shows this instead. See
  [Custom name in records.md](records.md#custom-name-skz--0x15-decimal-21) for
  the name IDs. The name ID is at offset `1` or `2`, depending on the record.
- Gaps in the tables are bytes that are always `0`.

## Values

- Multi-byte numbers are big-endian. Values in tenths are signed. Times, delays
  and counters are unsigned. For the other fields, the sign is not verified.
- 2-byte values, limits, setpoints and the proportional part are in tenths:
  `215` is `21.5`. This is also true for percentages in modules (`1000` is
  `100.0` %), but not for the output record, which uses whole percent. Times in
  seconds or hours are whole numbers.
- 1-byte current values are `0` (off) or `100` (on).
- The scales of damping, the speed factor, the correction weight and all fields
  of a heat meter are not known. The scales of a PI controller are not verified.
- Texts use the encoding described in
  [records.md](records.md#general-parameters-skz--0x0d-decimal-13).

## References

A reference has 3 bytes: a type (1 byte) and an index or a value (2 bytes). The
meaning of the type depends on the field. The tables below call the two kinds
"value ref" and "condition ref":

| Type | Value ref | Condition ref |
| --- | --- | --- |
| `0` | Input (`fx`) | Time switch (`su`) |
| `1` | Constant: the 2 bytes are a signed number in tenths | Input (`fx`) |
| `2` | Not seen | Logic module (`lg`) |
| `3` | Difference controller (`df`) | Difference controller (`df`) |
| `4` | Calculation module (`rc`) | Seen once, not known |
| `5` | Heating curve (`at`) | Timer (`zt`) |
| `6` | Room controller (`rr`) | Output (`ay`) |
| `8` | Not seen | Comparator (`vg`) |
| `9` | Not seen | Demand (`an`), only in a vendor example |
| `13` | Not seen | Seen once in the express list, not known |

- The index is the `vsi` of the record.
- The triggers of a watcher and the express list use a condition ref without an
  operator. The types that we saw there fit this table, except type `13`.
- `02 00 EF` (logic module 239) as condition ref means "no module".
- **Output fields are different:** "Output 1" and similar fields contain the
  `vsi` of the output **plus 1**, and `0` means no output.

Examples:

| Bytes | As value ref | As condition ref |
| --- | --- | --- |
| `00 00 1D` | Value of input `X1.14` | Time switch 29 |
| `01 00 D7` | Constant `21.5` | Input 215 (does not exist) |
| `02 00 EF` | Not seen | No module |

## Conditions

A condition is an operator (1 byte) and a condition ref:

| Operator | Meaning |
| --- | --- |
| `0` | No condition |
| `1` | True if the module is on |
| `2` | True if the module is off |
| `3` | Not known, probably "never". It is the default of unused reset, lowering and raising conditions. |

"Condition" without another name enables the whole module. If it is false, a
calculation module returns its substitute value.

## Codes

| Field | Codes |
| --- | --- |
| Logic in a logic module | `0` = AND, `1` = OR. Unused conditions are ignored. |
| Operation of a calculation module | `1` = add, `2` = subtract, `4` = divide. `3`, `6` and `7` are not known. The result is limited to the minimum and maximum. |
| Operation of a comparator | `1` = A is greater than B, `3` = A is less than B |

The codes of all other fields are not known, for example operating mode, status,
function, units, internal state, event codes, and the behavior of a mixer that
is off or of a watcher.

## Dates and times

- **Time stamp (6 bytes):** second, minute, hour, day, month, year minus 2000.
  The 1st of January at 00:00:00 in 2000 or 2010 means "never".
- **Clock (7 bytes):** the same, and one more byte that is probably the weekday
  (`0` = Monday to `6` = Sunday).
- **Date (3 bytes):** day, month, year minus 2000. `06 07 0A` is the default and
  means "never".
- **Time of a time switch (2 bytes):** minutes since midnight. The switch-off
  time comes **before** the switch-on time. If both are `0`, the period is not
  in use.
- **Weekday mask (1 byte):** 7 bits. The order is not verified, but probably bit
  0 is Monday and bit 6 is Sunday.

## System events

The `vsi` selects the event. The controller sends these texts:

| `vsi` | Text | Meaning |
| --- | --- | --- |
| `0` | `Neustart` | Restart. The counter and the time change at each restart. |
| `1` | `UhrenIC` | Clock chip |
| `2` | `Checksum Seriell` | Serial checksum |
| `3` | `Checksum Flash` | Flash checksum |
| `4` | `Checksum EEPROM` | EEPROM checksum |
| `5` | `Traps` | CPU traps |

The meaning of the first event is verified. The meaning of the others comes from
their texts.

## Layouts

### Date and time (`skz = 0x08`, decimal 8)

Vendor name `dz`, 7 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 7 | Clock: second, minute, hour, day, month, year, and probably the weekday (see [Dates and times](#dates-and-times)) |

### Difference controller (`skz = 0x01`, decimal 1)

Vendor name `df`, 48 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Status |
| `2` | 1 | Name ID |
| `3` | 3 | Source (value ref) |
| `6` | 3 | Consumer (value ref) |
| `10` | 1 | Output 1 |
| `12` | 1 | Output 2 |
| `14` | 1 | Output 3 |
| `16` | 1 | Output 4 |
| `18` | 1 | Output 5 |
| `19` | 2 | Speed factor (scale not known) |
| `21` | 2 | Minimum |
| `23` | 2 | Maximum |
| `25` | 3 | Difference (value ref) |
| `28` | 3 | Hysteresis (value ref) |
| `31` | 3 | Upper limit (value ref) |
| `34` | 3 | Lower limit (value ref) |
| `37` | 3 | Safety limit (value ref) |
| `40` | 2 | Manual value |
| `42` | 1 | Condition operator |
| `43` | 3 | Condition (condition ref) |
| `46` | 2 | Current value |

### Mixer (`skz = 0x03`, decimal 3)

Vendor name `mi`, 30 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Status |
| `2` | 1 | Name ID |
| `3` | 1 | Behavior when off |
| `4` | 3 | Setpoint (value ref) |
| `7` | 3 | Actual value (value ref) |
| `11` | 1 | Output for opening |
| `13` | 1 | Output for closing |
| `15` | 1 | Output for continuous control |
| `16` | 2 | Travel time in seconds |
| `18` | 2 | Proportional part |
| `20` | 2 | Pause in seconds |
| `22` | 2 | Run time when off, in seconds |
| `24` | 1 | Condition operator |
| `25` | 3 | Condition (condition ref) |
| `28` | 2 | Current value |

### Calculation module (`skz = 0x04`, decimal 4)

Vendor name `rc`, 28 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Name ID |
| `2` | 1 | Operation |
| `3` | 3 | Value 1 (value ref) |
| `6` | 3 | Value 2 (value ref) |
| `9` | 3 | Substitute value (value ref) |
| `12` | 2 | Minimum |
| `14` | 2 | Maximum |
| `16` | 2 | Manual value |
| `18` | 1 | Condition operator |
| `19` | 3 | Condition (condition ref) |
| `23` | 1 | Output 1 |
| `25` | 1 | Output 2 |
| `26` | 2 | Current value |

### PI controller (`skz = 0x05`, decimal 5)

Vendor name `rg`, 31 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Status |
| `2` | 1 | Name ID |
| `3` | 3 | Setpoint (value ref) |
| `6` | 3 | Actual value (value ref) |
| `10` | 1 | Output 1 |
| `12` | 1 | Output 2 |
| `13` | 2 | Minimum |
| `15` | 2 | Maximum |
| `17` | 2 | Proportional part |
| `19` | 2 | Integral part |
| `21` | 2 | Reset time in seconds |
| `23` | 2 | Manual value |
| `25` | 1 | Condition operator |
| `26` | 3 | Condition (condition ref) |
| `29` | 2 | Current value |

### Time switch (`skz = 0x06`, decimal 6)

Vendor name `su`, 47 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Name ID |
| `2 + 5 * n` | 2 | Switch-off time of period `n` (`0..7`) |
| `4 + 5 * n` | 2 | Switch-on time of period `n` |
| `6 + 5 * n` | 1 | Weekday mask of period `n` |
| `43` | 1 | Output 1 |
| `45` | 1 | Output 2 |
| `46` | 1 | Current value |

### Heat meter (`skz = 0x07`, decimal 7)

Vendor name `wz`, 80 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Name ID |
| `2` | 1 | Status |
| `3` | 3 | Flow temperature input (value ref) |
| `6` | 3 | Return temperature input (value ref) |
| `9` | 3 | Flow rate input (value ref) |
| `12` | 2 | Flow rate scale, slope |
| `14` | 2 | Flow rate scale, offset |
| `16` | 1 | Flow rate unit |
| `17` | 2 | Correction factor at 20 °C |
| `19` | 2 | Correction factor at 90 °C |
| `21` | 2 | Heat capacity at 20 °C |
| `23` | 2 | Heat capacity at 90 °C |
| `25` | 1 | Heat capacity unit |
| `26` | 1 | Condition operator |
| `27` | 3 | Condition (condition ref) |
| `30` | 2 | Manual power value |
| `32` | 1 | Power unit |
| `33` | 1 | Reset condition operator |
| `34` | 3 | Reset condition (condition ref) |
| `37` | 3 | Total: start date |
| `40` | 4 | Total: volume |
| `44` | 4 | Total: energy |
| `48` | 3 | Interval: date of the last reset |
| `51` | 4 | Interval: volume |
| `55` | 4 | Interval: energy |
| `59` | 4 | EEPROM write cycles |
| `63` | 1 | Internal state |
| `64` | 2 | Flow rate |
| `66` | 2 | Power |
| `68` | 2 | Flow temperature |
| `70` | 2 | Return temperature |
| `72` | 2 | Mean temperature |
| `74` | 2 | Temperature difference |
| `76` | 2 | Heat capacity in use |
| `78` | 2 | Correction factor in use |

### Logic module (`skz = 0x0B`, decimal 11)

Vendor name `lg`, 26 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Name ID |
| `2` | 1 | Condition 1 operator |
| `3` | 3 | Condition 1 (condition ref) |
| `6` | 1 | Condition 2 operator |
| `7` | 3 | Condition 2 (condition ref) |
| `10` | 1 | Condition 3 operator |
| `11` | 3 | Condition 3 (condition ref) |
| `14` | 1 | Condition 4 operator |
| `15` | 3 | Condition 4 (condition ref) |
| `18` | 1 | Logic between conditions 1 and 2 |
| `19` | 1 | Logic between conditions 3 and 4 |
| `20` | 1 | Logic between both pairs |
| `22` | 1 | Output 1 |
| `24` | 1 | Output 2 |
| `25` | 1 | Current value |

### Timer (`skz = 0x0C`, decimal 12)

Vendor name `zt`, 26 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Name ID |
| `2` | 2 | Switch-on delay, hours |
| `4` | 2 | Switch-on delay, seconds |
| `6` | 2 | Switch-off delay, hours |
| `8` | 2 | Switch-off delay, seconds |
| `11` | 1 | Output 1 |
| `13` | 1 | Output 2 |
| `15` | 1 | Output 3 |
| `16` | 1 | Condition operator |
| `17` | 3 | Condition (condition ref) |
| `20` | 1 | Reset condition operator |
| `21` | 3 | Reset condition (condition ref) |
| `24` | 1 | Input state |
| `25` | 1 | Output state (the current value) |

### Hour counter (`skz = 0x0E`, decimal 14)

Vendor name `bz`, 40 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Name ID |
| `2` | 1 | Function |
| `3` | 1 | Condition operator |
| `4` | 3 | Condition (condition ref) |
| `7` | 1 | Reset condition operator |
| `8` | 3 | Reset condition (condition ref) |
| `11` | 4 | Alarm limit, hours |
| `15` | 4 | Alarm limit, switching cycles |
| `20` | 1 | Alarm output 1 |
| `22` | 1 | Alarm output 2 |
| `23` | 2 | Operating time, seconds part |
| `25` | 4 | Operating time, hours |
| `29` | 4 | Switching cycles |
| `33` | 3 | Date of the last reset |
| `36` | 2 | EEPROM write cycles |
| `38` | 1 | Internal state |
| `39` | 1 | Current value |

### Comparator (`skz = 0x11`, decimal 17)

Vendor name `vg`, 23 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Name ID |
| `2` | 1 | Operation |
| `3` | 3 | Value A (value ref) |
| `6` | 3 | Value B (value ref) |
| `9` | 3 | Hysteresis (value ref) |
| `12` | 2 | Manual value |
| `14` | 1 | Condition operator |
| `15` | 3 | Condition (condition ref) |
| `19` | 1 | Output 1 |
| `21` | 1 | Output 2 |
| `22` | 1 | Current value |

### Demand (`skz = 0x12`, decimal 18)

Vendor name `an`, 28 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Name ID |
| `2` | 1 | Status |
| `3` | 3 | Setpoint for on (value ref) |
| `6` | 3 | Actual value for on (value ref) |
| `9` | 3 | Setpoint for off (value ref) |
| `12` | 3 | Actual value for off (value ref) |
| `15` | 3 | Upper safety limit (value ref) |
| `19` | 1 | Output 1 |
| `21` | 1 | Output 2 |
| `22` | 1 | Manual value |
| `23` | 1 | Condition operator |
| `24` | 3 | Condition (condition ref) |
| `27` | 1 | Current value |

### Heating curve (`skz = 0x13`, decimal 19)

Vendor name `at`, 55 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Name ID |
| `2` | 1 | Active |
| `3` | 2 | Setpoint at -25 °C outside |
| `5` | 2 | Setpoint at -15 °C outside |
| `7` | 2 | Setpoint at -5 °C outside |
| `9` | 2 | Setpoint at +5 °C outside |
| `11` | 2 | Setpoint at +15 °C outside |
| `13` | 2 | Setpoint at +25 °C outside |
| `15` | 3 | Outside sensor (value ref) |
| `18` | 2 | Minimum |
| `20` | 2 | Maximum |
| `22` | 2 | Manual value |
| `24` | 3 | Lowering amount (value ref) |
| `27` | 1 | Lowering condition operator |
| `28` | 3 | Lowering condition (condition ref) |
| `31` | 3 | Raising amount (value ref) |
| `34` | 1 | Raising condition operator |
| `35` | 3 | Raising condition (condition ref) |
| `38` | 2 | Damping |
| `40` | 3 | Correction (value ref) |
| `43` | 2 | Correction weight (scale not known) |
| `45` | 1 | Condition operator |
| `46` | 3 | Condition (condition ref) |
| `50` | 1 | Output 1 |
| `52` | 1 | Output 2 |
| `53` | 2 | Current value |

### Room controller (`skz = 0x14`, decimal 20)

Vendor name `rr`, 57 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Operating mode |
| `1` | 1 | Name ID |
| `2` | 1 | Status |
| `3` | 2 | Manual value |
| `5` | 3 | Room sensor (value ref) |
| `8` | 3 | Setpoint adjuster (value ref) |
| `11` | 3 | Lowering amount (value ref) |
| `14` | 1 | Lowering condition operator |
| `15` | 3 | Lowering condition (condition ref) |
| `18` | 3 | Raising amount (value ref) |
| `21` | 1 | Raising condition operator |
| `22` | 3 | Raising condition (condition ref) |
| `25` | 3 | Target (value ref) |
| `28` | 3 | Hysteresis for off (value ref) |
| `31` | 3 | Room factor (value ref) |
| `34` | 3 | Frost protection limit (value ref) |
| `37` | 3 | Temperature drop, on (value ref) |
| `40` | 3 | Temperature drop, off (value ref) |
| `43` | 2 | Damping, short |
| `45` | 2 | Damping, long |
| `48` | 1 | Output 1 |
| `50` | 1 | Output 2 |
| `51` | 1 | Condition operator |
| `52` | 3 | Condition (condition ref) |
| `55` | 2 | Current value |

### Info text (`skz = 0x16`, decimal 22)

Vendor name `tx`, 20 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 20 | Text |

### System event (`skz = 0x17`, decimal 23)

Vendor name `sf`, 36 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 2 | Number of events |
| `2` | 1 | Event code, high byte |
| `3` | 1 | Event code, low byte |
| `4` | 6 | Time of the last event |
| `10` | 6 | Time of the event before |
| `16` | 20 | Event text |

### Watcher (`skz = 0x1A`, decimal 26)

Vendor name `wa`, 108 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Function |
| `1` | 1 | Name ID |
| `2` | 1 | Display behavior |
| `3` | 3 | Trigger (condition ref) |
| `7` | 1 | Output 1 |
| `9` | 1 | Output 2 |
| `10` | 1 | Acknowledge behavior |
| `11 + 19 * n` | 3 | Trigger of event `n` (`0..4`) (condition ref) |
| `14 + 19 * n` | 2 | Value when event `n` started (scale depends on the trigger: tenths for a difference controller, but `1` was seen for a comparator) |
| `16 + 19 * n` | 6 | Start time of event `n` |
| `22 + 19 * n` | 6 | Acknowledge time of event `n` |
| `28 + 19 * n` | 1 | Event `n` is acknowledged |
| `29 + 19 * n` | 1 | Event `n` is visible now |
| `106` | 2 | Current value |

### Express list (`skz = 0x1B`, decimal 27)

Vendor name `el`, 5 data bytes.

| Offset | Size | Field |
| --- | --- | --- |
| `0` | 1 | Active |
| `1` | 1 | Name ID |
| `2` | 3 | Module that is probably calculated ahead of the normal cycle (condition ref) |
