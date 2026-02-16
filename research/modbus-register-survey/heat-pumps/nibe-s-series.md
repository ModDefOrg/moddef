# NIBE S-Series (SG Ready) — Register Snapshot

- Category: Heat pump
- Manufacturer: NIBE
- Source: `evcc/templates/definition/charger/nibe-s-series.yaml`

| Register | Access | Encoding | Parameter |
|---|---|---|---|
| 1911 | input | uint16 | Current SG-ready operation mode |
| 2305 | input | uint16 | Power |
| 3823 | input | uint16 | Energy |
| 8 / 9 | input | uint16 | Temperature source (water top/mid) |
| 2741 | writeholding | int16 | External power limitation flag |
| 3032 | writeholding | uint8 | Modbus feature enable (initial setup) |
| 6007 | writeholding | int16 | Max power limit setpoint |
| 6008 | writeholding | int16 | SG-ready mode command |

Notes:
- Requires Modbus enablement in service menu and recent firmware.
