# ADR-0008: Canonical text (JSON/YAML) form

- Status: Accepted
- Date: 2026-06-05

## Context

ADR-0006 defined the canonical *binary* form, but the canonical *text* form
(`.moddef.json` / `.moddef.yaml`) was never pinned, so two producers disagreed:
the reference formatter (`protojson`) emitted 64-bit integers as JSON **strings**
(`"numerator": "1"`), while the spec examples and hand-authored fixtures used
**numbers** (`"numerator": 1`). Both validate against the schema (which accepts
`integer`|`string` for 64-bit), but they are not the same bytes, so
`moddef fmt --check` could not gate drift.

## Decision

Define one canonical text form, produced by a single descriptor-driven
marshaller in `go/core` (`canonicalTree` + `canonicalJSON`):

- **Keys** are the proto field names (snake_case), sorted ascending at every
  level.
- **Defaults omitted** — only populated fields appear (mirrors ADR-0006 and
  proto3 JSON). Unset `oneof` arms are absent.
- **`oneof`** renders as a tagged object: the set arm appears as its field-name
  key (ADR-0001).
- **Enums** render as the bare value-name string (ADR-0002).
- **Integers — hybrid:** a number when the magnitude is ≤ 2^53 (exact in JSON),
  otherwise a quoted string. Readers MUST accept both (the schema does).
- **bytes** → base64 string. **float/double** → shortest round-trippable form.
- **Formatting:** 2-space indent, `": "` after keys, trailing newline.
- **YAML** is derived from the same value tree (block style, sorted keys);
  integers always render as YAML integers regardless of magnitude.

`core.Marshal`, `moddef fmt`, `moddef convert`, and the golden fixtures all use
this one marshaller, so the three encodings are byte-stably reconcilable. The
2^53 rule keeps documents human-friendly (numbers, not quoted strings) while
staying lossless for the rare large value (e.g. a 10^18 denominator).

## Consequences

- Golden fixtures are regenerated through the Go formatter; `make fmtcheck`
  (and CI) assert they stay canonical.
- `protojson` is still used to *parse* (it accepts both number and string for
  64-bit ints), but no longer to *format*.
- A future numeric field that legitimately exceeds 2^53 will serialize as a
  string in JSON and a number in YAML — semantically equal, textually distinct,
  which §4.4 (information-equivalence) permits.
