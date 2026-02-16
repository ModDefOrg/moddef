# Victron GX Modbus-TCP Gateway — Register Snapshot

- Category: Gateway / controller
- Manufacturer: Victron
- Source: Victron GX Modbus-TCP manual (`ccgx:modbustcp_faq`)

Key addressing model:
- **Unit-ID** selects the internal device/service (`com.victronenergy.*`)
- **Register** selects the datapoint within that service
- Unit-ID `100` is system aggregate service (`com.victronenergy.system`)

Representative register ranges by service class:

| Service class | Register range |
|---|---|
| VE.Bus inverter/charger | 3..60 |
| Solar charger | 771..790 |
| PV inverter | 1026..1039 |
| Battery monitor/BMS | 259..319 (+ 1282..1301 for Lynx family) |
| Energy meter (grid) | 2600..2609 |
| Temperature sensors | 3300..3305 |

Example from manual:
- Unit-ID `246`, register `3` => AC input voltage (scaled by 10)

Notes:
- GX acts as protocol gateway, exposing many connected device types through one endpoint.
