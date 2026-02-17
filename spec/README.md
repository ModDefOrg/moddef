# ModDef Specification

**Canonical spec:** [`moddef_spec_v0_4.md`](./moddef_spec_v0_4.md) — ModDef File Format Specification, v0.4 (Draft).

This is the single source of truth for the format. The Protobuf schema in
[`../proto/moddef/v1/`](../proto/moddef/v1/) is the canonical machine-readable
schema derived from §27 of the spec (extended to cover §8–§18 prose features);
everything else — JSON Schema, fixtures, generated code — is derived from the
proto.

## Layout
- `moddef_spec_v0_4.md` — the specification.
- `clarifications.md` — resolutions for points the spec leaves under-specified.
- `adr/` — Architecture Decision Records (decisions log).

> A stale `specification.md` skeleton previously lived here and at the repo
> root. It has been removed to avoid divergence. Do not reintroduce it.
