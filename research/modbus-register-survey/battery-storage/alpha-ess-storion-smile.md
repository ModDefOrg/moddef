# Alpha ESS Storion SMILE — Register Snapshot

- Category: Battery storage / backup
- Manufacturer: Alpha ESS
- Source: `evcc/templates/definition/meter/alpha-ess-smile.yaml`

| Register | Type | Decode | Scale | Parameter |
|---|---|---|---:|---|
| 258 | holding | uint16 | 0.1 | Battery SoC |
| 290 | holding | uint32 | 0.1 | Battery discharge energy |
| 294 | holding | int16 | 1 | Battery power |
| 2127 | writemultiple | uint16 | 1 | Time period control flag |
| 2133 | writemultiple | uint16 | 1 | Charge cutoff SoC |
| 1055 / 1059 / 1063 / 1067 / 1071 / 1075 | holding | uint32 | 1 | PV1..PV6 power |

Notes:
- This map supports both telemetry and active battery-mode control.
