# Huawei SUN2000 — Register Snapshot

- Category: Solar / hybrid inverter
- Manufacturer: Huawei
- Source: `evcc/templates/definition/meter/huawei-sun2000.yaml`

| Register | Type | Decode | Scale | Parameter |
|---|---|---|---:|---|
| 37113 | holding | int32nan | -1 | Grid import/export power |
| 37121 | holding | uint32nan | 0.01 | Active import energy from grid |
| 37107 | holding | int32nan | -0.01 | Grid current phase A |
| 37109 | holding | int32nan | -0.01 | Grid current phase B |
| 37111 | holding | int32nan | -0.01 | Grid current phase C |
| 32064 | holding | int32nan | 1 | Input DC power (PV) |
| 32106 | holding | uint32nan | 0.01 | Accumulated energy yield |
| 37001 / 37743 | holding | int32nan | -1 | Battery power (unit 1 / unit 2) |
| 37004 / 37738 | holding | uint16nan | 0.1 | Battery SoC (unit 1 / unit 2) |
| 47087 | writesingle | uint16 | 1 | Charge from grid enable |
| 47100 | writesingle | uint16 | 1 | Forcible charge/discharge mode |
| 47247 / 47249 | writemultiple | uint32 | 1 | Forcible charge/discharge power |
