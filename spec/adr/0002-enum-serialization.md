# ADR-0002: Enum serialization and buf lint relaxation

- Status: Accepted
- Date: 2026-06-04

## Context

Spec examples render enum constants as bare `UPPER_SNAKE` strings
(`READ_ONLY`, `BIG_ENDIAN`, `L1_N`, `DECIMAL`). The §27 proto declares values
inconsistently: some bare (`IMPORT`, `INSTANTANEOUS`), some prefixed
(`DIRECTION_NONE`, `ACCUMULATION_INSTANTANEOUS`, every `*_UNSPECIFIED`).
`buf`'s default `ENUM_VALUE_PREFIX` rule requires *all* values to carry the
enum-type prefix. That would force awkward wire strings like
`PRIMITIVE_TYPE_DECIMAL` and break both the spec's published examples and any
hand-written YAML.

## Decision

- **Canonical serialization = the bare proto value name string**, exactly as
  declared, lowercase-insensitive on read, always UPPER_SNAKE on write.
- **Keep the spec's bare names.** Add a prefix only where it is *required*:
  the `0`/`*_UNSPECIFIED` value (for `ENUM_ZERO_VALUE_SUFFIX`) and any value
  that would otherwise collide with another enum's value name in the same proto
  package.
- **Disable `buf` lint rule `ENUM_VALUE_PREFIX`.** Keep
  `ENUM_VALUE_UPPER_SNAKE_CASE` and `ENUM_ZERO_VALUE_SUFFIX` enabled.

## Consequences

- Wire strings match the spec and stay human-friendly.
- A documented exception in `buf.yaml` (`lint.except`) records why.
- The `*_UNSPECIFIED` zero value is treated as "unset" and is invalid for
  required fields in a canonical document (structural lint error).
