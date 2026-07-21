# ModDef Spec Clarifications

Status: Draft (tracks spec v0.4)

This document resolves points the [specification](./moddef_spec_v0_4.md) leaves
under-specified, so the Protobuf schema, JSON Schema, fixtures, and the
language implementations all agree. Each clarification has a backing ADR in
[`adr/`](./adr/). Where the spec already answers a question, this document
*confirms and formalizes* it instead of inventing new behavior.

| # | Topic | Status | ADR |
|---|---|---|---|
| 1 | `ValueType` oneof JSON/YAML shape | Confirmed from spec | [0001](./adr/0001-proto-source-of-truth.md) |
| 2 | Enum constant serialization | Formalized | [0002](./adr/0002-enum-serialization.md) |
| 3 | `Rational` representation | Decided (structured-only) | [0003](./adr/0003-rational-representation.md) |
| 4 | Endianness defaults | Confirmed + default set | [0004](./adr/0004-endianness-defaults.md) |
| 5 | Package resolution, registry, lockfile | Designed | [0005](./adr/0005-package-resolution.md) |
| 6 | Canonical binary form | Designed | [0006](./adr/0006-canonical-binary-form.md) |
| 7 | Linter rule registry | Defined (below) | [0007](./adr/0007-linter-rule-registry.md) |
| 8 | Canonical text (JSON/YAML) form | Decided (hybrid ints) | [0008](./adr/0008-canonical-text-form.md) |

---

## 1. `ValueType` oneof — JSON/YAML shape

The spec already shows the shape (§6, §8.3, §12): a **tagged object whose single
key is the proto `oneof` field name**.

```yaml
value_type:
  primitive: DECIMAL
value_type:
  enum_ref:
    type_id: operating_state
```

**Rule:** the key MUST be exactly one of `primitive` | `enum_ref` | `struct_ref`
| `array` (the `ValueType.kind` oneof field names). Flat keys (e.g.
`value_type: DECIMAL`) are invalid. This matches the standard proto3 JSON
mapping, so JSON ↔ proto round-trips losslessly without special-casing. See ADR-0001.

## 2. Enum constant serialization

Spec examples render enum constants as **bare `UPPER_SNAKE_CASE` strings**
(`HOLDING_REGISTER`, `READ_ONLY`, `BIG_ENDIAN`, `DECIMAL`, `IMPORT`, `L1_N`).

**Rules:**
- **Canonical (write):** the bare proto enum *value* name, exactly as declared
  in the proto (no enum-type prefix, no numeric form).
- **Reader leniency:** parsers SHOULD accept case-insensitive input and MAY
  accept the integer value; canonical formatters always emit the UPPER_SNAKE
  string.
- **Normalization:** the proto declares values inconsistently. Some are bare
  (`INSTANTANEOUS`, `IMPORT`), some are prefixed (`DIRECTION_NONE`,
  `ACCUMULATION_INSTANTANEOUS`, `*_UNSPECIFIED`). The prefix is required only
  to (a) satisfy `ENUM_ZERO_VALUE_SUFFIX` for the `0` value and (b) avoid
  cross-enum value-name collisions in the same proto package. We keep the
  spec's bare names wherever a collision does not force a prefix, and accept
  the prefixed forms where the language scoping requires them. That is why `buf`'s
  `ENUM_VALUE_PREFIX` rule is disabled (ADR-0002).

The `0` value of every enum is `*_UNSPECIFIED`. It signals "unset", so it is
**invalid in a canonical document** for required fields; the linter treats it as
a structural error where the field is mandatory.

## 3. `Rational` representation

The spec shows only the structured form:

```yaml
scale:
  numerator: 1
  denominator: 100
```

**Decision (v0.x):** structured form only, `{ numerator, denominator }`, both
`int64`. No `"1/100"` string shorthand. It follows the spec, it's unambiguous,
and it round-trips losslessly across all three encodings. A string shorthand MAY be added
later as an *input-only* convenience (grammar `^-?\d+(/\d+)?$`, denominator
≠ 0, sign on numerator only) that formatters expand back to structured form.
That is deferred for now. See ADR-0003.

Constraints (enforced by linter `MDE405`): `denominator != 0`. A `Rational`
with `denominator: 0` is invalid. Zero is `{0, 1}`.

## 4. Endianness defaults

Spec §9.3 and §28.3 state that omitting byte/word order on a **multi-word**
value is a **warning, not an error**. Confirmed.

**Applied defaults when omitted (multi-word values):**
- `byte_order = BIG_ENDIAN`
- `word_order = WORD_BIG_ENDIAN`

(This is the most common Modbus convention: high byte and high word first.) Single-register and
bit values are not multi-word, so omission there is **not** warned. The warning is
`MDW001`. See ADR-0004.

## 5. Package resolution, registry, lockfile

Spec §19 defines URIs (`moddef:stdlib:measurands:1.0.0`), aliases, and a package
manifest (§19.4), plus `Import.checksum_sha256`. It does not define resolution
order, a registry protocol, cache layout, or a lockfile. Designed in ADR-0005:

- **URI:** `<scope-chain>:<name>:<version>`. Official packages use
  `moddef:stdlib:<name>:<semver>`; vendors use `vendor:<org>:<name>:<version>`. Local
  imports use relative paths (`./x.moddef.yaml`).
- **Resolution order:** local path → lockfile-pinned cache → registry.
- **Cache:** content-addressed at `~/.moddef/cache/<sha256>/`, indexed by
  `scope/name/version`.
- **Registry:** static HTTPS, Go-module-proxy style:
  `GET /<scope>/<name>/@v/list`, `/@v/<version>.info`, `/@v/<version>.zip`.
  No database required to stand one up.
- **`moddef.lock`:** deterministic and sorted, with one entry per *transitive* import
  pinning `version` and `integrity` (the `sha256:` of the canonical `.moddef` binary,
  see §6). Format: YAML, stable key order.

## 6. Canonical binary form

Spec §4.1 says `.moddef` is "Protobuf binary encoding of `ModDefDocument`",
§4.4 requires lossless round-trips, and `Import.checksum_sha256` requires a
*reproducible* hash. Raw protobuf wire output is **not** canonical: field order,
default emission, and map ordering all vary. ADR-0006 defines the canonical encoding:

- Serialize fields in **ascending field-number order**.
- **Omit** fields equal to their default/zero value (proto3 default behavior),
  including unset `oneof`s.
- **No unknown fields** in canonical output.
- `repeated` fields keep document order (semantic); the linter does not reorder
  them.
- The `.moddef` hash basis is `sha256` over these canonical bytes.

Tools MUST emit canonical bytes from `moddef build` and `convert`. `moddef fmt`
canonicalizes text encodings.

## 7. Linter rule registry

The spec scatters rule IDs (`MDW001` in §9.3; `MDE101`–`MDE103` and `MDW104` in §25) and
lists other rules without IDs in §28 and §30. This registry gives every rule a
**stable ID**. Convention: `MDE` = error, `MDW` = warning. For errors, the hundreds
digit is a **topic band**. Two warning IDs are grandfathered from the
spec (`MDW001`, `MDW104`). The linter config file (`.moddeflintrc.yaml`, §30.3)
keys severities by these IDs.

Bands: `0xx` structural, `1xx` measurand & units, `2xx` imports,
`3xx` mapping/address, `4xx` types, `5xx` access/write.

### Errors

| ID | Rule | Spec |
|---|---|---|
| MDE001 | Document `doc_id` missing | §28.1 |
| MDE002 | Document `version` missing | §28.1 |
| MDE003 | Duplicate device profile id | §28.1 |
| MDE004 | Duplicate point id within a device profile | §28.1 |
| MDE005 | Duplicate enum id (after import resolution) | §28.1 |
| MDE006 | Duplicate struct id (after import resolution) | §28.1 |
| MDE007 | Duplicate measurand id (after import resolution) | §28.1 |
| MDE101 | Unknown measurand `base_quantity` | §25, §30.1 |
| MDE102 | Point unit incompatible with measurand canonical unit | §25, §28.6, §30.1 |
| MDE103 | Duplicate semantic measurand in device profile (unqualified) | §25, §28.6 |
| MDE104 | Unknown measurand reference (`measurand_id` unresolved) | §28.6, §30.1 |
| MDE105 | Phase reference incompatible with base quantity | §25, §28.6, §30.1 |
| MDE201 | Import does not resolve | §28.2 |
| MDE202 | Import checksum mismatch | §28.2 |
| MDE203 | Import cycle detected | §28.2 |
| MDE204 | Imported identifier collision without alias | §19.3, §28.2 |
| MDE301 | Overlapping register mappings (not declared overlay; composed↔composed exempt) | §14, §28.3, §30.1 |
| MDE302 | Point falls outside its register block range | §28.3 |
| MDE303 | Bit index or bit window invalid for the mapped width | §14.2, §28.3, §28.8 |
| MDE304 | `length_words` set on COIL/DISCRETE_INPUT mapping | §28.3 |
| MDE401 | Incompatible `storage_type` / `value_type` combination | §28.4, §30.1 |
| MDE402 | Enum reference does not resolve | §28.4, §30.1 |
| MDE403 | Struct reference does not resolve | §28.4 |
| MDE404 | String storage missing length or encoding | §15, §28.4 |
| MDE405 | Scale/offset denominator is zero | §28.4, §30.1 |
| MDE406 | Composed mapping `base` is zero | §14 |
| MDE407 | `scale_ref`/`selector_ref`/`available_if`/`count_ref`/`length_ref` target must resolve to a point in the same device profile | §28.7 |
| MDE408 | Composed sub-mapping invalid (no parent window, outside parent window, or mantissa/exponent overlap) | §14, §14.2, §28.8 |
| MDE501 | Command point missing write semantics | §11.2, §28.5 |
| MDE502 | Duplicate `command_id` within a device profile | §11.7, §28.9 |
| MDE503 | Command step/result reference (`WriteStep.param`, `PollStep.point_id`, `ReadStep.point_id`, `TriggerWrite.point_id`, `CommandResult.from`) does not resolve | §11.7, §28.9 |
| MDE504 | A `required` `CommandParam` has no `WriteStep` that writes it | §11.7, §28.9 |
| MDE505 | `length_ref` target does not decode to an integer primitive | §11.7.1, §28.9 |
| MDE506 | Cyclic `length_ref` (including self-reference) | §11.7.1, §28.9 |
| MDE507 | `PollStep.until` condition structurally invalid (unset op, `RANGE` min>max, `MASK` mask==0) | §11.7, §28.9 |
| MDE508 | `WriteStep` targets a `READ_ONLY` point | §11.7, §28.9 |

### Warnings

| ID | Rule | Spec |
|---|---|---|
| MDW001 | Multi-word value missing `byte_order`/`word_order` *(grandfathered)* | §9.3, §28.3, §30.2 |
| MDW002 | Missing description | §30.2 |
| MDW003 | Duplicate human-readable names | §30.2 |
| MDW101 | Unknown / non-UCUM unit string | §10.3, §30.2 |
| MDW104 | Phase reference used for a non-phase quantity (e.g. frequency) *(grandfathered)* | §25, §30.2 |
| MDW205 | Unused import | §30.2 |
| MDW402 | Unused enum definition | §12, §30.2 |
| MDW301 | Suspicious 1-based address (likely should be 0-based) | §7.1, §30.2 |
| MDW501 | Command declares no `results` | §11.7, §28.9 |

### Generator invariants (not lint rules)
§28.5's "read-only points must not be generated with write methods" and its
write-only counterpart are **code-generator guarantees**, enforced at `gen`
time rather than as document-lint rules. They are tracked with the generators (P1.x), not
in this registry.
