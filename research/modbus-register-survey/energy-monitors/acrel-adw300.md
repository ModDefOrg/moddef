# Acrel ADW300 — Register Snapshot

- Category: Energy monitor
- Manufacturer: Acrel
- Source: `evcc/templates/definition/meter/acrel-adw300.yaml`

| Register | Type | Decode | Scale | Parameter |
|---|---|---|---:|---|
| 20 | holding | uint16 | 0.1 | Voltage phase A |
| 21 | holding | uint16 | 0.1 | Voltage phase B |
| 22 | holding | uint16 | 0.1 | Voltage phase C |
| 26 | holding | uint16 | 0.01 | Current phase A |
| 27 | holding | uint16 | 0.01 | Current phase B |
| 28 | holding | uint16 | 0.01 | Current phase C |
| 30 | holding | int32 | 1 | Active power phase A |
| 32 | holding | int32 | 1 | Active power phase B |
| 34 | holding | int32 | 1 | Active power phase C |
| 36 | holding | int32 | 1 | Total active power |
| 62 / 64 | holding | int32 | 0.01 | Active energy (forward/reverse) |
