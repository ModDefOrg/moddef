# Cross-Device Comparison — Common Fields, Measurands and Data Properties

Scope: comparison across collected device files in this survey branch.

## 1) Most common measurands

### Electrical core (most frequent)
- Active power (total and per-phase)
- Energy counters (import/export/charge/discharge)
- Voltage (L1/L2/L3 or line-line)
- Current (L1/L2/L3)
- Frequency
- Power factor (less frequent but common in meters/chargers)

### Storage and flexibility
- State of charge (SoC)
- Charge/discharge power
- Battery mode / forced charge-discharge control
- Reservation state (EV charging reservation workflows)

### Thermal / HVAC
- Water or buffer temperature
- SG-ready mode state (normal / dim / boost)
- Power limit setpoints

### Device/service status
- Operational mode/state machine value
- Error/fault code
- Availability / connectivity

---

## 2) Common register/data patterns

### Address spaces
- **Holding registers** dominate for both read and write control points.
- **Input registers** commonly used for read-only telemetry in meters and thermal controllers.
- Coils/discrete inputs are much less used in this set.

### Value encodings
- `uint16`, `int16` for mode/status/setpoints
- `int32`/`uint32` for power and energy snapshots
- `uint64` for cumulative energies
- `float32`/`float64` often used in EV charger and meter implementations for phase measurements

### Scaling conventions
- Fixed decimal scaling factors are ubiquitous:
  - voltage: ×0.1 or ×0.001
  - current: ×0.01 / ×0.1 / ×0.001
  - energy: ×0.01 / ×0.001 / ×0.1
- Sign inversion (`scale: -1`) is common to normalize import/export direction.

### Multi-phase structure
- Repeated triplets for L1/L2/L3 are one of the strongest recurring patterns.
- Many devices expose both total and per-phase values.

---

## 3) Common writable control properties

- Mode/setpoint writes via `writesingle` and occasionally `writemultiple`
- Typical control fields:
  - current limit (EV chargers)
  - battery charge/discharge mode + power limit
  - SG-ready mode selection (heat pumps/HVAC)
  - feature toggles / watchdog / control-enable flags

Design implication for ModDef:
- Need strong support for **command semantics**, not just telemetry mapping.
- Write constraints and allowed enums are important for safety.

---

## 4) Structural normalization candidates for ModDef

Recommended canonical measurands/contexts to prioritize:
- `active_power_total`, `active_power_import`, `active_power_export`
- `voltage` / `current` with contexts `L1`, `L2`, `L3`, `L1_L2`, etc.
- `energy_active_import_register`, `energy_active_export_register`
- `state_of_charge`
- `temperature` (`water_top`, `water_mid`, `buffer` as context candidates)
- `device_status`, `alarm_status`

Cross-device property schema needs:
- address space + offset
- decode type (and bit width)
- signedness
- scale + offset
- read/write access and command safety constraints

---

## 5) Practical conclusion

Across energy, inverter, battery, EVSE, and thermal devices, the measurable overlap is high enough to justify a shared semantic core. The primary variability is:
1. register address layouts,
2. scaling/sign conventions,
3. writable control workflows.

This strongly supports ModDef’s model of stable measurands + device-specific register bindings.
