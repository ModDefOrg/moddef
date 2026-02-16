# Siemens 7KT1665 — Register Snapshot

- Category: Energy monitor
- Manufacturer: Siemens
- Source: `evcc/templates/definition/meter/siemens-7kt1665.yaml`

| Register | Type | Decode | Scale | Parameter |
|---|---|---|---:|---|
| 7 | input | uint32 | 0.0001 | Current L1 |
| 9 | input | uint32 | 0.0001 | Current L2 |
| 11 | input | uint32 | 0.0001 | Current L3 |
| 57 | input | int32 | 0.01 | Total power |
| 6687 | input | uint32 | 0.001 | Energy |

Notes:
- This map is concise and practical for power + per-phase current monitoring.
