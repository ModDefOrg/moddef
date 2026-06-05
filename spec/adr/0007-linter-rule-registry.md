# ADR-0007: Unified linter rule registry

- Status: Accepted
- Date: 2026-06-04

## Context

Rule identifiers are scattered through the spec: `MDW001` (§9.3),
`MDE101`–`MDE103` and `MDW104` (§25), and prose-only rule lists in §28 and §30
with no IDs. Fixtures (P0.3) need one stable ID per rule so the invalid-document
corpus can assert *which* rule fired, and `.moddeflintrc.yaml` (§30.3) keys
severities by that ID.

## Decision

- Maintain a single registry in
  [`../clarifications.md` §7](../clarifications.md#7-linter-rule-registry).
- Convention: `MDE` = error, `MDW` = warning. The hundreds digit is a topic
  band: `0xx` structural, `1xx` measurand & units, `2xx` imports, `3xx`
  mapping/address, `4xx` types, `5xx` access/write.
- **Grandfather** the two spec-published warning IDs at their existing numbers:
  `MDW001` (missing endianness) and `MDW104` (phase ref on non-phase quantity),
  even though their numbers predate the banding.
- Every rule in §28 and §30 maps to exactly one ID. Codegen-time guarantees
  from §28.5 (read-only/write-only method generation) are **not** lint rules and
  live with the generators (P1.x).

## Consequences

- P0.3 builds `fixtures/invalid/<rule-id>/` directly from this list.
- New rules append within their band; IDs are stable once published.
- Severity is configurable per ID via `.moddeflintrc.yaml`; defaults are the
  E/W class shown in the registry.
