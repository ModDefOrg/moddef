# Stiebel Eltron WPM (SG Ready) — Register Snapshot

- Category: HVAC / thermal controller
- Manufacturer: Stiebel Eltron
- Source: `evcc/templates/definition/charger/stiebel-wpm.yaml`

| Register | Access | Encoding | Parameter |
|---|---|---|---|
| 5000 | input | uint16 | SG-ready reported mode |
| 4001 | writesingle | uint16 | SG command bit 1 |
| 4002 | writesingle | uint16 | SG command bit 2 |
| 521 / 517 | input | int16 | Warmwater / buffer temperature |

Notes:
- Similar SG control pattern to other WPM-class controllers with two writable control bits.
