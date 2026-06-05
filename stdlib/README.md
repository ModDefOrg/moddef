# ModDef Standard Library

Official, versioned ModDef packages (spec §13, §20). Each one lives at
`stdlib/<name>/<version>/` with a `moddef.pkg.yaml` manifest plus its document,
and resolves through the URI `moddef:stdlib:<name>:<version>` (the resolver's
`PackageRoots` is `stdlib/`).

| Package | URI | Contents |
|---|---|---|
| core | `moddef:stdlib:core:1.0.0` | Common reusable enums (on/off, operating state, connection/health status). |
| measurands | `moddef:stdlib:measurands:1.0.0` | The core measurand catalog (§23): base quantities + canonical units. |
| ocpp-aliases | `moddef:stdlib:ocpp-aliases:1.0.0` | OCPP 1.6 measurand names mapped onto ModDef tuples (§24). |
| sunspec | `moddef:stdlib:sunspec:1.0.0` | Starter SunSpec mapping: Common (model 1) and single-phase inverter (model 103). Shows discovery and scale_ref. More models are future work. |

## Working with packages

```sh
moddef lint stdlib/measurands/1.0.0/measurands.moddef.yaml   # validate
moddef pack stdlib/measurands/1.0.0                          # build .zip + integrity
moddef lock device.moddef.yaml                               # pin imports (moddef.lock)
```

Built `.zip` archives are artifacts and are gitignored. Every package is
lint-clean, and the Go conformance tests round-trip and decode each one
(`go/conformance/stdlib_test.go`).
