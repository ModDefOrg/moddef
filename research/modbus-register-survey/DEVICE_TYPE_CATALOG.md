# Modbus Device Type Catalog (Initial Survey)

Goal: cover a broad spectrum of Modbus-capable devices and collect register-level examples from multiple vendors.

## Device types and selected devices

### 1) Energy monitors / power meters
- Acrel ADW300
- Siemens 7KT1665
- B+G e-tech DS100

### 2) Solar / hybrid inverters
- Huawei SUN2000
- GoodWe ET/EH/BH/BT hybrid
- Sungrow SH series hybrid

### 3) Battery storage / backup systems
- Alpha ESS Storion SMILE
- Marstek Venus battery storage
- Victron Energy (GX-exposed battery registers)

### 4) EV chargers
- ABB Terra AC
- Alfen Eve (NG9xx family via Modbus TCP)
- eSystems ePro Wallbox

### 5) Heat pumps
- Daikin Altherma (EKRHH Modbus)
- NIBE S-series (SG Ready Modbus)
- LG Therma V R290 Monobloc (SG Ready Modbus)

### 6) HVAC / thermal controllers (SG-ready class)
- Weishaupt WPM
- Stiebel Eltron WPM
- Glen Dimplex WPM

### 7) Gateways / controllers (auxiliary class)
- Victron GX Modbus-TCP gateway
- SMA Data Manager

---

## Source strategy
- Primary source set for this pass: open Modbus definitions from evcc templates/drivers plus vendor/community docs.
- All device files include source links.
- This branch is a **survey branch** focused on breadth and a normalized markdown format for ModDef research.
