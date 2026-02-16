# Daikin Altherma (EKRHH Modbus) — Register Snapshot

- Category: Heat pump
- Manufacturer: Daikin
- Source: `gerione/daikin-ha-ekrhh-modbus` (`const.py`)

| Holding register | Type | Typical meaning |
|---|---|---|
| 1 | int16 | Leaving water heating setpoint |
| 2 | int16 | Leaving water cooling setpoint |
| 3 | int16 enum | Operation mode |
| 4 | int16 enum | Space heating/cooling on/off |
| 10 | int16 | DHW reheat setpoint |
| 12 / 13 | int16 enum | DHW reheat / booster on-off |
| 53 | int16 enum | Weather dependent mode (main) |
| 56 | int16 enum | Smart-grid mode |
| 58 | power16 | General power limit |
| 63 / 64 | int16 | Additional circuit heating/cooling setpoints |
| 66 / 67 | int16 | Additional circuit weather offsets |

Notes:
- The referenced project includes both Altherma 3 and Altherma 4 mapping groups.
