# GoodWe ET/EH/BH/BT Hybrid — Register Snapshot

- Category: Solar / hybrid inverter
- Manufacturer: GoodWe
- Source: `evcc/templates/definition/meter/goodwe-hybrid.yaml`

| Register | Type | Decode | Scale | Parameter |
|---|---|---|---:|---|
| 36025 | holding | int32 | -1 | Meter total active power |
| 36017 | holding | float32 | 0.001 | Grid import energy |
| 36019 / 36021 / 36023 | holding | int32 | -1 | Active power phases R/S/T |
| 36055 / 36056 / 36057 | holding | uint16 | 0.1 | Meter current phases R/S/T |
| 35105 / 35109 / 35113 / 35117 | holding | uint32nan | 1 | PV1..PV4 power |
| 35191 | holding | uint32 | 0.1 | Total PV energy |
| 35182 / 35264 | holding | int32 | 1 | Battery power (battery 1 / 2) |
| 37007 / 39005 | holding | uint16 | 1 | Battery SoC (battery 1 / 2) |
| 35209 | holding | uint32 | 0.1 | Battery discharge energy |
| 47511 | writesingle | uint16 | 1 | EMS power mode |
| 47512 | writemultiple | uint16 | 1 | EMS power setpoint |
