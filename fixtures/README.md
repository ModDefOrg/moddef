# ModDef compliance fixtures (P0.3)

The language-agnostic conformance contract. Every ModDef implementation, in any
language, must agree with these fixtures. Source of record:
[`../tools/build_fixtures.py`](../tools/build_fixtures.py); regenerate with
`make fixtures`. CI fails on drift.

## `golden/<name>/`
Information-equivalent **triples** proving the §4.4 lossless round-trips:

- `<name>.moddef.json` — canonical JSON (authored)
- `<name>.moddef.yaml` — equivalent YAML
- `<name>.moddef` — deterministic Protobuf binary

The binary is produced by [`../go/cmd/moddef-fixturegen`](../go/cmd/moddef-fixturegen),
which parses the JSON via `protojson` and asserts `json → proto → binary → proto`
is `proto.Equal` (the JSON↔binary legs). The YAML↔JSON leg is asserted by the
builder. All three are byte-stable across regeneration.

| Fixture | Exercises |
|---|---|
| `energy-meter` | floats, U16/U32, static rational scale, enum ref, measurands, multi-word endianness |
| `sunspec-inverter` | `discovery` (SunSpec model chain), `model_relative_offset`, `scale_ref`/`POW10`, `na_values` |
| `battery-control` | `flags`, `DATETIME`, register-field structs, write semantics + constraints, `COMMAND` |

## `invalid/<id>/doc.moddef.json`
One document per failure case. Two classes:

- `PARSE_*` — rejected by the **JSON Schema** today (`schema_valid: false`,
  exit code 2). Exercised now by `tools/validate_schema.py` and the builder.
- `MDExxx` / `MDWxxx` — **schema-valid but linter-invalid** (`schema_valid:
  true`). The expected rule id, severity, and exit code are recorded in
  `manifest.yaml` for the linter (P1.x) to honor. These document the
  schema-vs-lint boundary: the schema cannot catch overlaps, unresolved
  references, zero denominators, measurand mismatches, etc.

## `manifest.yaml`
Generated index mapping every fixture to its expected outcome (round-trip
result for golden; `rule` / `severity` / `exit_code` / `schema_valid` for
invalid). This is the file a conformance runner consumes.

## Coverage note
The invalid corpus currently covers the parse layer plus a representative set of
linter rules across all bands. Rules from the registry
([`../spec/clarifications.md` §7](../spec/clarifications.md)) without a fixture
yet (e.g. MDE005–007, MDE201–204, MDE403/404/501, MDW003/104/205/301/402) are
intentional follow-ups, to be added alongside the linter implementation.
