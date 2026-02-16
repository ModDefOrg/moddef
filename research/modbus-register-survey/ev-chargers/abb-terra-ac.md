# ABB Terra AC — Register Snapshot

- Category: EV charger
- Manufacturer: ABB
- Source: `evcc/charger/abb.go`

| Register (hex) | Access | Unit | Parameter |
|---|---|---|---|
| 0x4000 | R | uint | Serial number |
| 0x4004 | R | uint | Firmware version |
| 0x4006 | R | uint | Max rated current |
| 0x4008 | R | uint | Error code |
| 0x400A | R | uint | Socket lock state |
| 0x400C | R | uint | Charging state |
| 0x400E | R | 0.001 A | Current limit (readback) |
| 0x4010 | R | 0.001 A | Per-phase charging currents |
| 0x4016 | R | 0.1 V | Per-phase voltages |
| 0x401C | R | W | Active power |
| 0x401E | R | Wh | Session energy |
| 0x4100 | W | 0.001 A | Set charging current limit |
