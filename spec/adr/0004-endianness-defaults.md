# ADR-0004: Endianness defaults and warning policy

- Status: Accepted
- Date: 2026-06-04

## Context

§9 requires multi-word values to define byte and word order. §9.3 and §28.3 say
that *omitting* them is a **warning**, not an error (`MDW001`). The spec does
not say which default applies when they are omitted, which leaves room for
implementations to decode the same file differently. That is a silent interop
hazard.

## Decision

- Confirm: omission on a **multi-word** value is a warning (`MDW001`), not an
  error. Single-register (`U16`/`S16`/`BIT`/coil/discrete) values are not
  multi-word; omission there is not warned.
- **Applied defaults when omitted:**
  - `byte_order = BIG_ENDIAN`
  - `word_order = WORD_BIG_ENDIAN`
- These defaults are normative: every codec MUST decode an order-less
  multi-word value as big/word-big. `moddef fmt` MAY make the defaults explicit.

## Consequences

- One deterministic decode for order-less files across all languages.
- Matches the most common Modbus convention (high byte/high word first).
- The warning nudges authors to be explicit without breaking otherwise-valid
  documents.
