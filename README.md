# ModDef

ModDef is a file format for describing a Modbus device's register map as data
instead of code. One document says where each value lives, how to decode it
(storage type, byte and word order, scaling, sentinels), whether it can be
written, and what it means as a semantic measurand. Every ModDef runtime reads
the same document and decodes it the same way.

This repository holds the specification, the canonical Protobuf schema, the Go
reference implementation and command-line tool, the standard library packages,
and the conformance fixtures that keep the language runtimes in agreement.

## What's in this repo

- **`spec/`**: the normative specification ([`moddef_spec_v0_4.md`](spec/moddef_spec_v0_4.md)),
  clarifications, and architecture decision records.
- **`proto/moddef/v1/`**: the canonical Protobuf schema. Everything else (JSON
  Schema, generated stubs) derives from it.
- **`go/`**: the reference implementation. Document loading and conversion
  (`core`), the codec (`codec`), a device client over a pluggable transport
  (`client`), a Modbus RTU/TCP transport for it (`transport/modbus`), the
  validator (`linter`), packaging and lockfiles (`pkg`), the device registry
  index reader (`registry`), and the `moddef` CLI (`cmd/moddef`).
- **`stdlib/`**: reusable packages that documents import by URI. The measurand
  catalog, OCPP aliases, a starter SunSpec mapping, and a set of common enums.
- **`fixtures/`**: golden documents (valid, with the three encodings) and
  invalid documents keyed by the validation rule they trip. The shared
  conformance suite runs against these in every language.
- **`schema/moddef.schema.json`**: the JSON Schema, generated from the proto.

## The CLI

Install the reference tool with the Go toolchain:

```bash
go install github.com/ModDefOrg/moddef/go/cmd/moddef@latest
```

```bash
moddef convert growatt-sph.moddef.yaml growatt-sph.moddef  # between yaml/json/binary
moddef lint growatt-sph.moddef.yaml                        # validate (rules: spec §30)
moddef inspect growatt-sph.moddef.yaml                     # human-readable summary
moddef build growatt-sph.moddef.yaml                       # write the binary .moddef
moddef gen --lang go --package inverter --input growatt-sph.moddef.yaml
```

`convert`, `build`, `fmt`, `gen`, `pack`, and `lock` round out the tool; run
`moddef` with no arguments for the full list.

### Live dashboard in the terminal

`moddef tui` is the terminal counterpart of the
[live dashboard](https://moddef.org/tools/live-dashboard/). Pick a profile,
connect over Modbus RTU or TCP, and watch every readable point decode live,
grouped by register block, with a sparkline and its measurand. The Controls tab
writes points (enum and `allowed_values` inputs are pick lists, write
constraints are checked) and the Commands tab runs §11.7 commands with a form
for their params. Writes and commands always ask for confirmation.

```bash
moddef tui --registry ../devices                       # pick from a registry checkout
moddef tui sdm630.moddef.yaml --rtu /dev/ttyUSB0 --baud 9600 --unit 1
moddef tui fronius-gen24.moddef.yaml --tcp 192.168.1.50   # port defaults to 502
```

Without `--rtu`/`--tcp` the connection form opens, prefilled from the
profile's `supported_transports` and `default_unit_id` and the serial ports it
finds. `MODDEF_REGISTRY` can stand in for `--registry`; `moddef tui -h` lists
the rest of the flags (parity, stop bits, timeout, poll interval).

## Using the Go library

```bash
go get github.com/ModDefOrg/moddef/go@latest
```

```go
doc, _, err := core.Load("growatt-sph.moddef.yaml")
if err != nil {
    log.Fatal(err)
}

dev, err := client.New(doc, "growatt-sph", transport) // transport is your Modbus adapter
if err != nil {
    log.Fatal(err)
}

v, err := dev.ReadPoint(ctx, "pv1_voltage") // applies offset and scaling from the document
fmt.Println(v)                              // 230.5
```

`client.Transport` is an interface over your Modbus stack, and
`transport/modbus` implements it for RTU and TCP (`modbus.Open(modbus.Config{...})`).
The runtime reads the raw register, applies the point's transform, and returns
the engineering value, so the offset and the scale factor stay in the document
rather than in your code.

## Building and testing

The build uses [`buf`](https://buf.build) to generate code from the schema.
The Go stubs (`go/genpb`) are checked in so the Go module can be fetched with
`go get`; after changing the proto, run `make generate` and commit them. The
other languages' stubs (`gen/`) are not checked in.

```bash
make generate     # buf generate: Go, Python, TypeScript, C++, Rust stubs
make genpb-check  # regenerate and fail if the committed go/genpb is stale
make test         # Go build and the conformance suite
make schema       # regenerate schema/moddef.schema.json from the proto
make fixtures     # rebuild the conformance fixtures
make check        # lint, format check, schema and fixture drift
```

## The wider ecosystem

ModDef has six implementations that share this repo's conformance suite:

| Repository | Language | Focus |
| --- | --- | --- |
| this repo | Go | reference implementation and CLI |
| [moddef-ts](https://github.com/ModDefOrg/moddef-ts) | TypeScript | Node and browser |
| [moddef-rs](https://github.com/ModDefOrg/moddef-rs) | Rust | `no_std`, embedded to server |
| [moddef-py](https://github.com/ModDefOrg/moddef-py) | Python | asyncio, pymodbus |
| [moddef-c](https://github.com/ModDefOrg/moddef-c) | C | embedded, no allocation |
| [moddef-cpp](https://github.com/ModDefOrg/moddef-cpp) | C++ | C++23 wrapper over the C core |

Ready-made device definitions live in
[devices](https://github.com/ModDefOrg/devices), and the documentation site is
[docs.moddef.org](https://docs.moddef.org).

## Specification

The specification is versioned and normative; the Protobuf schema is canonical.
Start with the [guide](https://docs.moddef.org/guide/getting-started) for an
introduction, or read the [specification](spec/moddef_spec_v0_4.md) for the
format itself.

## License of generated output

Code generated by `moddef gen` is not a derivative work of the ModDef generator
or runtime. You may license the generated output under any terms you choose. The
runtime library it imports (`moddef-py`, `moddef-rs`, and so on) is Apache-2.0
licensed; see the LICENSE file of that library for its terms, which apply only
to the runtime, not to your generated code.

## License

ModDef uses a different license for each component: the specification (`spec/`)
is CC-BY-4.0, the standard library data (`stdlib/`) is CC0-1.0, and the code and
schema are Apache-2.0. See [`LICENSE`](LICENSE) for the breakdown and
[`CONTRIBUTING.md`](CONTRIBUTING.md) for the sign-off requirement.
