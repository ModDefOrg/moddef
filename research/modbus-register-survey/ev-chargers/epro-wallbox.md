# eSystems ePro Wallbox — Register Snapshot

- Category: EV charger
- Manufacturer: eSystems
- Source: `evcc/charger/eprowallbox.go`

| Register | Access | Encoding | Parameter |
|---|---|---|---|
| 40101 | R | uint16 | IEC 61851 status |
| 40406 | R/W | uint16 | Charger on/off state |
| 40407 | R/W | mA | Current limit |
| 40502 | W | uint16 | Watchdog reset |
| 40604 | R | float32 (x3 phases) | Voltages L1/L2/L3 |
| 40620 | R | float32 (x3 phases) | Currents L1/L2/L3 |
| 40636 | R | float32 (x3 phases) | Powers L1/L2/L3 |
| 40658 | R | float32 (x3 phases) | Active energy L1/L2/L3 |

Notes:
- Driver sends periodic watchdog writes to keep EMS session active.
