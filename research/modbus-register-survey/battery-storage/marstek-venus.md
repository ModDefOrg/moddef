# Marstek Venus Battery Storage — Register Snapshot

- Category: Battery storage / backup
- Manufacturer: Marstek
- Source: `evcc/templates/definition/meter/marstek-venus.yaml`

| Register | Type | Decode/Encoding | Scale | Parameter |
|---|---|---|---:|---|
| 32104 | holding | uint16 | 1 | Battery SoC (%) |
| 32202 | holding | int32 | 1 | AC power (W) |
| 42000 | writesingle | uint16 | 1 | RS485 control mode enable/disable |
| 42010 | writesingle | uint16 | 1 | Force charge/discharge mode |
| 42020 | writesingle | uint16 | 1 | Forced charge power |
| 43000 | writesingle | uint16 | 1 | User work mode |

Notes:
- Supports explicit mode switching (normal/hold/charge) through writable control registers.
