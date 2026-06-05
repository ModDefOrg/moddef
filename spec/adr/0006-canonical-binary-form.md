# ADR-0006: Canonical binary form for `.moddef`

- Status: Accepted
- Date: 2026-06-04

## Context

§4.1 defines `.moddef` as "Protobuf binary encoding of `ModDefDocument`", §4.4
requires lossless round-trips, and `Import.checksum_sha256` requires a
*reproducible* hash. Default protobuf serialization is **not** canonical.
Field emission order, default-value emission, and map iteration order can vary
across libraries and runs, so the same document could hash differently.

## Decision

Canonical `.moddef` encoding rules:
- Serialize fields in **ascending field-number order**.
- **Omit** fields equal to their proto3 default/zero value (including unset
  `oneof` arms and `*_UNSPECIFIED` enums).
- Emit **no unknown fields**.
- Preserve the document order of `repeated` fields (it is semantic; the linter
  does not reorder).
- There are no `map<>` fields in the v1 schema; if introduced later they MUST
  serialize with keys in sorted order.

The hash basis for `.moddef` and for `Import.checksum_sha256`/`moddef.lock`
integrity is `sha256` over these canonical bytes.

A wrapper header (magic bytes, schema version, optional compression/signature)
is reserved for a future revision per §4.1. The first stable release ships
uncompressed canonical protobuf to keep embedded readers simple.

## Consequences

- Deterministic, reproducible hashes; golden binary fixtures are stable.
- `moddef build`/`convert` MUST emit canonical bytes; a conformance test
  asserts `decode(canonical) == decode(naive)` and `canonical == recanonicalize(canonical)`.
- Implementations need a canonical serializer (most proto libraries offer a
  deterministic-marshal option; field-order + default-omission must still be
  verified per language).
