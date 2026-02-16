# Glen Dimplex WPM (SG Ready) — Register Snapshot

- Category: HVAC / thermal controller
- Manufacturer: Glen Dimplex
- Source: `evcc/templates/definition/charger/glen-dimplex.yaml`

| Register | Access | Encoding | Parameter |
|---|---|---|---|
| 5167 | holding / writeholding | uint16 | Smart Grid mode (normal/boost/dim/etc.) |
| 5170 | input | uint16 | Electrical power |
| 5182 | writeholding | int16 | PV surplus / max power style input |
| 3 | input | int16 | Temperature |
| 5048 | input | int16 | Limit temperature |

Notes:
- Single central SG register (`5167`) controls operation state.
