# Victron Energy (via GX Modbus-TCP) — Register Snapshot

- Category: Battery storage / backup
- Manufacturer: Victron
- Source: `evcc/templates/definition/meter/victron-energy.yaml`, Victron GX Modbus-TCP manual

| Register (Unit-ID 100) | Type | Decode | Scale | Parameter |
|---|---|---|---:|---|
| 842 | input | int16 | -1 | Active DC battery power |
| 843 | input | uint16 | 1 | Battery SoC |
| 2901 | writesingle | uint16 | 10 | Limit SoC setpoint |
| 808..813 | input | uint16 | 1 | AC/DC PV power components |
| 820..822 | input | int16 | 1 | Grid power L1/L2/L3 |

Notes:
- Victron exposes multiple device classes behind a GX gateway; Unit-ID selects device/service.
