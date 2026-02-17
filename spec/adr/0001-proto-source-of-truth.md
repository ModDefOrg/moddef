# ADR-0001: Protobuf is the source of truth; oneof shape is tagged-object

- Status: Accepted
- Date: 2026-06-04
- Deciders: ModDef maintainers

## Context

Spec §27 contains a Protobuf draft, but it is incomplete relative to the §8–§18
prose (no string encoding, write semantics, composed `kind`, function-code
constraints, block overlay flag, `firmware_versions`). We need one authoritative
machine schema that every encoding (`.moddef`, `.moddef.json`, `.moddef.yaml`),
the JSON Schema, the fixtures, and all generated clients derive from. We also
need to fix the on-the-wire shape of the `ValueType` `oneof`.

## Decision

1. **The Protobuf schema under `proto/moddef/v1/` is the single source of
   truth.** It is *extended beyond §27* to express every feature described in
   the spec prose. JSON Schema and generated code are derived from it; the spec
   text remains the human-normative reference and the proto must not contradict
   it.
2. **`ValueType.kind` (oneof) serializes as a tagged object** whose single key
   is the proto oneof field name (`primitive` | `enum_ref` | `struct_ref` |
   `array`), matching canonical proto3 JSON. Flat-key forms are rejected.

## Consequences

- Adding prose features means editing proto first, then regenerating
  schema/stubs — no hand-written drift.
- JSON ↔ proto is lossless with no oneof special-casing.
- Field numbers are "draft until v1.0" (ADR notes in each `.proto`); the
  `buf breaking` gate protects compatibility within a release line.
