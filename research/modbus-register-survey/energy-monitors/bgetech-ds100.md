# B+G e-tech DS100 — Register Snapshot

- Category: Energy monitor
- Manufacturer: B+G e-tech
- Source: `evcc/templates/definition/meter/bgetech-ds100.yaml`

| Register | Type | Decode | Scale | Parameter |
|---|---|---|---:|---|
| 0x0400 | holding | int32 | 0.001 | Voltage phase A |
| 0x0402 | holding | int32 | 0.001 | Voltage phase B |
| 0x0404 | holding | int32 | 0.001 | Voltage phase C |
| 0x0410 | holding | int32 | 0.001 | Current phase A |
| 0x0412 | holding | int32 | 0.001 | Current phase B |
| 0x0414 | holding | int32 | 0.001 | Current phase C |
| 0x041A | holding | int32 | 1 | Active power phase A |
| 0x041C | holding | int32 | 1 | Active power phase B |
| 0x041E | holding | int32 | 1 | Active power phase C |
| 0x0420 | holding | int32 | 1 | Total active power |
| 0x010E / 0x0118 | holding | int32 | 0.01 | Active energy consumption / feed-in |
