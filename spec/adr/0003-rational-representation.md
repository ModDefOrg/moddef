# ADR-0003: Rational scale/offset representation

- Status: Accepted
- Date: 2026-06-04

## Context

§10.1 mandates rational (not floating-point) scale/offset to avoid
cross-language drift, and shows only the structured form
`{ numerator, denominator }`. A common convenience in other formats is a string
shorthand like `"1/100"`. We must pick the canonical representation across all
three encodings.

## Decision

- **v0.x canonical form: structured `{ numerator, denominator }`, both
  `int64`.** No string shorthand.
- Constraint: `denominator != 0` (linter `MDE405`). Zero is `{0, 1}`.
- A string shorthand (`"-?\d+(/\d+)?"`, denominator ≠ 0, sign on numerator) MAY
  be added later as an **input-only** convenience that formatters expand to the
  structured form. Explicitly deferred; not part of v0.x.

## Consequences

- Matches the spec and leaves no ambiguity; the structure is identical in
  YAML/JSON/binary.
- `Transform.scale` and `Transform.offset` are `Rational` messages in the proto;
  the JSON Schema models them as objects with integer `numerator`/`denominator`.
- If shorthand is added later it is reader-only and does not change canonical
  output, so it is not a breaking change.
