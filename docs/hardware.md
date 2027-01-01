# Hardware

Boards, terminals, outputs with their manual switches, and communication ports
of the SHX. Back to [index.md](index.md).

Source: the vendor's board labels on one controller with two boards. Other
hardware versions can differ.

> **Danger:** there are 230 V inside the housing. Unplugging the controller can be
> not enough, because `Y8` can switch a circuit with its own supply. Disconnect
> all supplies and check that there is no voltage before you work inside.

## Boards and terminals

- The base board is board `0`. Each extension board has the next number.
  See [safety.md](safety.md#record-types-and-limits) for the number of boards
  that the firmware has records for. Only a controller with two boards was
  available for tests.
- Each board has 16 inputs (`X1` to `X16`) and 8 outputs (`Y1` to `Y8`). See
  [Terminals in records.md](records.md#terminals) for the names we use and the
  record indexes.

## Inputs

Each input accepts either a 0 to 10 V signal or a sensor. This is probably a
hardware setting on the board. The type in the input record
([records.md](records.md#input-skz--0x0a-decimal-10)) is a software setting.

## Outputs

| Terminal | Type | Limit |
| --- | --- | --- |
| `Y1` to `Y7` | 230 V AC, TRIAC, variable speed | 300 VA |
| `Y8` | Relay, can also be used as a potential-free contact | 2 A |

### Manual switches

Each output has a switch on the board for emergency operation. It bypasses the
controller:

| Position | Effect |
| --- | --- |
| Up | Automatic: the controller switches the output. |
| Middle | Always off. |
| Down | Always on. |

An output's LED shows what the controller requests, regardless of the switch. We
assume the same is true for the value in the output record, but we did not test
it. A published value is therefore what the controller wants, not proof that the
device is running.

## Communication ports

| Port | Connector | Use |
| --- | --- | --- |
| RS232 | SUB-D 9 | The app uses this port, see [serial-connection.md](serial-connection.md). |
| RS232/2 | Terminals `RXD`, `TXD`, `RTS`, `CTS`, `GND` | Not tested. |
| RS485 | Terminals, with jumpers for bus termination | We tried to read the controller over this port, but it did not work. |
| CAN | Terminals `H`, `L`, `GND`, with jumpers for bus termination | Not tested. |
