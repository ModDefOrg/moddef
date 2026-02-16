# Sungrow SG Series Inverter — Register Snapshot

- Category: Solar inverter
- Manufacturer: Sungrow
- Source: `evcc/templates/definition/meter/sungrow-inverter.yaml`

| Register | Type | Decode | Scale | Parameter |
|---|---|---|---:|---|
| 5030 | input | uint32s | 1 | Total active power (PV) |
| 5003 | input | uint32s | 1 | Total energy yield |
| 5082 | input | int32s | 1 | Meter power |
| 5098 | input | uint32s | 0.1 | Total import energy |

Notes:
- This definition is compact and commonly used for SG-series telemetry in EMS pipelines.
