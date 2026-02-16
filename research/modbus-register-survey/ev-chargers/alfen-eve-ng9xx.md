# Alfen Eve NG9xx — Register Snapshot

- Category: EV charger
- Manufacturer: Alfen
- Source: `ThaStealth/alfen_modbus` integration (`custom_components/alfen_modbus/__init__.py`)

| Register block | Addressing | Decode | Parameter examples |
|---|---|---|---|
| Station status | 1100 (len 6) | float32/uint16 | Actual max current, board temperature, backoffice connection, socket count |
| SCN status | 1400 (len 32) | string/uint16 | Smart Charging Network name, socket count |
| Socket energy/metering | 300 (len 125), unit=socket id | float32/float64 | V L1-N/L2-N/L3-N, I L1/L2/L3, P sum, frequency, delivered/consumed energy |
| Socket charger status | 1200 (len 16), unit=socket id | uint16/string/float32 | Availability, mode3 state, set/max current, validity time |

Key derived channel offsets in the 300-block:
- 6..16: voltages
- 20..26: phase currents + sum
- 28..44: active powers
- 62..88: real energy delivered/consumed

Notes:
- Single and dual-socket devices are addressed via different Modbus unit IDs.
