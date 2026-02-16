# Modbus Register Specification Survey

This branch contains a broad survey of Modbus device register specifications across multiple device classes.

## Contents

- `DEVICE_TYPE_CATALOG.md` — selected device classes and models
- `COMMON_FIELDS_ANALYSIS.md` — cross-device comparison and common measurands/properties

### Device files

#### Energy monitors
- `energy-monitors/acrel-adw300.md`
- `energy-monitors/siemens-7kt1665.md`
- `energy-monitors/bgetech-ds100.md`

#### Inverters
- `inverters/huawei-sun2000.md`
- `inverters/goodwe-et-eh-bh-bt-hybrid.md`
- `inverters/sungrow-sg-series.md`

#### Battery storage
- `battery-storage/alpha-ess-storion-smile.md`
- `battery-storage/marstek-venus.md`
- `battery-storage/victron-energy-via-gx.md`

#### EV chargers
- `ev-chargers/abb-terra-ac.md`
- `ev-chargers/alfen-eve-ng9xx.md`
- `ev-chargers/epro-wallbox.md`

#### Heat pumps
- `heat-pumps/daikin-altherma-ekrhh.md`
- `heat-pumps/nibe-s-series.md`
- `heat-pumps/lg-therma-v-r290.md`

#### HVAC / thermal controllers
- `hvac/weishaupt-wpm-sg-ready.md`
- `hvac/stiebel-eltron-wpm-sg-ready.md`
- `hvac/glen-dimplex-wpm-sg-ready.md`

#### Gateways / controllers (auxiliary)
- `gateways/victron-gx-modbus-tcp.md`
- `gateways/sma-data-manager.md`

## Notes
- This is an initial survey focused on breadth and normalized markdown structure.
- Sources are noted in each file.
- Addressing conventions vary by vendor (0/1-based offsets and function-code-specific addressing); verify against the latest vendor manual before implementation in production.
