# SMA Data Manager — Register Snapshot

- Category: Gateway / controller
- Manufacturer: SMA
- Source: `evcc/templates/definition/meter/sma-datamanager.yaml`

| Register | Type | Decode | Scale | Parameter |
|---|---|---|---:|---|
| 30775 | holding | int32nan | 1 | Current PV active feed-in power |
| 30513 | holding | uint64nan | 0.001 | Total fed-in energy |
| 31249 | holding | int32nan | -1 | Grid power |
| 31535 / 31537 / 31539 | holding | int32nan | -0.001 | Grid current L1/L2/L3 |
| 31393 | holding | uint32nan | -1 | Instantaneous battery charge power |
| 31395 | holding | uint32nan | 1 | Instantaneous battery discharge power |
| 31401 | holding | uint64nan | 0.001 | Battery discharge energy |
| 30845 | holding | uint32nan | 1 | Battery SoC |
