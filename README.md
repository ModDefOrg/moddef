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
  (`client`), the validator (`linter`), packaging and lockfiles (`pkg`), and
  the `moddef` CLI (`cmd/moddef`).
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

## Using the Go library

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

`client.Transport` is an interface you implement over your Modbus stack. The
runtime reads the raw register, applies the point's transform, and returns the
engineering value, so the offset and the scale factor stay in the document
rather than in your code.

## Building and testing

The build uses [`buf`](https://buf.build) to generate code from the schema.
Generated output (`go/genpb`, `gen/`) is not checked in.

```bash
make generate   # buf generate: Go, Python, TypeScript, C++ stubs
make test       # Go build and the conformance suite
make schema     # regenerate schema/moddef.schema.json from the proto
make fixtures   # rebuild the conformance fixtures
make check      # lint, format check, schema and fixture drift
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

## License

Apache-2.0. See [LICENSE](LICENSE).
