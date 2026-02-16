# LG Therma V R290 Monobloc — Register Snapshot

- Category: Heat pump
- Manufacturer: LG
- Source: `evcc/templates/definition/charger/lg-therma.yaml`

| Register | Access | Encoding | Parameter |
|---|---|---|---|
| 9 | holding / writeholdings | uint16 | SG-ready / energy state mode |
| 2 / 5 | input | uint16 | Inlet / DHW tank temperature |
| 35 | input | uint16 | Internal power reading |

Mode mapping used in SG-ready workflows:
- 1 = forced off
- 2 = normal
- 3 = on recommendation
- 4 = forced on
- 6/7 = custom states (installer configurable)

Notes:
- Register addressing follows LG installer manual conventions (project already normalizes offsets).
