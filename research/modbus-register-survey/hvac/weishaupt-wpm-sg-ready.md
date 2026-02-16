# Weishaupt WPM (SG Ready) — Register Snapshot

- Category: HVAC / thermal controller
- Manufacturer: Weishaupt
- Source: `evcc/templates/definition/charger/weishaupt-wpm.yaml`

| Register | Access | Encoding | Parameter |
|---|---|---|---|
| 35101 | input | uint16 | SG1 input state |
| 35102 | input | uint16 | SG2 input state |
| 45101 | writesingle | uint16 | SG command bit 1 |
| 45102 | writesingle | uint16 | SG command bit 2 |
| 32102 / 33104 | input | int16 | Warmwater / flow temperature |

Notes:
- Control is implemented via SG1/SG2 bit combinations (normal/boost/dim/frost style modes).
