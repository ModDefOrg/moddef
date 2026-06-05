# ModDef Specification

**Spec:** [`moddef_spec_v0_4.md`](./moddef_spec_v0_4.md), the ModDef File Format Specification, v0.4 (Draft).

The spec defines the format. The Protobuf schema in
[`../proto/moddef/v1/`](../proto/moddef/v1/) is the machine-readable
version, derived from §27 (extended to cover the §8–§18 prose features).
Everything else (JSON Schema, fixtures, generated code) is derived from the
proto.

## Layout
- `moddef_spec_v0_4.md` — the specification.
- `clarifications.md` — resolutions for points the spec leaves under-specified.
- `adr/` — Architecture Decision Records (decisions log).

> A stale `specification.md` skeleton used to live here and at the repo
> root. We removed it to avoid divergence. Don't reintroduce it.
