# ModDef File Format Specification

## 1. Scope and Goals

ModDef is a portable way to describe Modbus device data points
(registers and bit fields) in a machine-readable, tool-friendly, and
human-editable form.

### Design Goals

-   One canonical schema for all encodings.
-   Three equivalent encodings:
    -   `.moddef` as compact binary for embedded and fast loading.
    -   `.moddef.json` as JSON for tooling integration.
    -   `.moddef.yaml` as YAML for humans.
-   Strong validation and predictable semantics.
-   Define semantic device capabilities beyond raw register mappings
-   Support reuse via imports and packaged libraries of definitions.
-   Support common Modbus patterns: 16-bit words, multi-word values, bit
    fields, scaling, units, access rights, and device variants.

### Non-goals

-   ModDef does not define Modbus transport configuration or discovery.
-   ModDef does not standardize vendor models, it standardizes how to
    describe them.

------------------------------------------------------------------------

## 2. File Types and Equivalence

-   `.moddef`
    -   Binary representation of a ModDef Document.
    -   Canonical for hashing and embedded deployment.
-   `.moddef.json`
    -   JSON representation.
-   `.moddef.yaml`
    -   YAML representation.

All three must be information-equivalent and lossless when converted.

------------------------------------------------------------------------

## 3. Document Model

A ModDef document contains:

-   Document metadata (id, name, version).
-   Optional imports.
-   Type library (enums and structured types).
-   One or more device profiles.
-   Optional measurand definitions.

------------------------------------------------------------------------

## 4. Address Spaces

ModDef explicitly models Modbus address spaces:

-   COIL
-   DISCRETE_INPUT
-   INPUT_REGISTER
-   HOLDING_REGISTER

All addresses are stored as 0-based offsets.

### 4.1 Address Normalization (Normative)

Vendor documentation often uses 1-based notation or prefixed forms such as
`40001`, `30001`, etc. ModDef storage is always canonicalized to **0-based
address offsets** in the corresponding address space.

Normalization rules:

-   Holding register `40001` → `HOLDING_REGISTER` offset `0`
-   Input register `30001` → `INPUT_REGISTER` offset `0`
-   Coil `00001` → `COIL` offset `0`
-   Discrete input `10001` → `DISCRETE_INPUT` offset `0`

Tooling should provide lint warnings for inconsistent address notation in source
material and conversion hints during import.

------------------------------------------------------------------------

## 5. Data Representation and Typing

### Logical Types

-   boolean
-   int32, uint32, int64, uint64
-   float32, float64
-   decimal
-   string
-   bytes
-   enum
-   struct
-   array

### Storage Types

-   bit
-   u16, s16
-   u32, s32
-   u64, s64
-   ieee754_f32, ieee754_f64
-   string_ascii, string_utf8
-   bytes_raw
-   bcd

Both logical and storage types must be defined.

------------------------------------------------------------------------

## 6. Endianness

Multi-word values must define:

-   `word_order`: big or little
-   `byte_order`: big or little

------------------------------------------------------------------------

## 7. Scaling and Units

Scaling is defined using rational numbers:

-   `scale_numerator`
-   `scale_denominator`
-   `offset_numerator`
-   `offset_denominator`

Units are defined as strings, preferably UCUM compliant.

### 7.1 Sign and Direction Conventions

Devices frequently differ in sign conventions (for example import positive vs
export positive). Definitions may include optional normalization hints:

-   `direction_convention` (`import_positive` | `export_positive`)
-   `normalize_sign` (boolean)

This enables semantic consistency across heterogeneous vendor maps.

------------------------------------------------------------------------

## 8. Access and Semantics

Access modes:

-   read_only
-   write_only
-   read_write
-   command

Optional write constraints may be defined.

### 8.1 Command and Write Safety

For write-capable points (especially `command`), definitions should support
safety metadata to avoid unintended device-side behavior.

Recommended fields:

-   `allowed_values` (range or enum constraints)
-   `requires_enable_point` (optional guard point)
-   `write_timeout_ms`
-   `idempotent` (boolean)
-   `side_effect_level` (`low` | `medium` | `high`)

Validation should ensure command payload types and allowed values are
compatible with underlying storage encoding.

------------------------------------------------------------------------

## 9. Core Measurands System

ModDef defines a reusable semantic layer of measurands.

Measurands are **domain-level identifiers** representing physical or
logical quantities such as active power import, voltage per phase, or
state of charge.

### 9.1 Core Measurand Library

Standard library package:

`moddef:stdlib:measurands:1.0.0`

Categories include:

Power:
-   active_power_import
-   active_power_export
-   active_power_total
-   reactive_power_import
-   reactive_power_export

Energy:
-   energy_active_import_register
-   energy_active_export_register
-   energy_reactive_import_register
-   energy_reactive_export_register

Electrical:
-   voltage (V)
-   current (A)
-   frequency (Hz)
-   resistance (Ohm)
-   capacity (uF)

Storage:
-   state_of_charge (%)
-   state_of_health (%)

Thermal:
-   temperature (C)
-   temperature_internal (C)
-   temperature_external (C)

Status:
-   device_status
-   alarm_status

Additional commonly useful measurands for cross-vendor interoperability:
-   current_total
-   active_power_phase
-   energy_session
-   charge_limit_current
-   reservation_status
-   sg_ready_mode

### 9.2 Measurand Definition Structure

Each measurand definition contains:

-   measurand_id (stable identifier)
-   name
-   description
-   canonical_unit
-   expected_type

### 9.3 Measurand Context

A single measurand can be used in different contexts (i.e. voltage for L1 or L2).

For this purpose, a measurand context can be defined, to specify it.

The `moddef:stdlib:contexts:1.0.0` defines the following contexts:

- L1
- L2
- L3
- N
- GND
- L1_N
- L2_N
- L3_N
- L1_L2
- L2_L3
- L3_L1

### 9.4 Measurand Usage

Each Point may optionally reference a measurand with an optional context:

-   measurand_ref
-   context_ref

Validation rules:

-   Only one point per measurand per context per device profile unless explicitly
    allowed.
-   Unit must match measurand canonical unit.
-   Value type must be compatible.

### 9.5 Common Multi-Phase Pattern Support

Three-phase and multi-context values are common (for example voltage/current/
power per L1, L2, L3 plus totals). ModDef should support concise pattern
definitions that expand into concrete points.

Recommended pattern fields:

-   `repeat_by_context` (for example `[L1, L2, L3]`)
-   `address_stride`
-   `context_ref_template`

This keeps definitions compact while preserving explicit, expanded point
semantics in generated output.

------------------------------------------------------------------------

## 10. Device Profiles and Variants

Each document may define multiple device profiles with:

-   Vendor
-   Model
-   Register blocks
-   Optional variants extending base profiles

### 10.1 Register Block Model

Many production maps are read in contiguous blocks for performance and then
sliced into individual points. ModDef should model this explicitly.

Recommended register block fields:

-   `block_id`
-   `address_space`
-   `start_address`
-   `length`
-   `poll_interval_ms`

Points may optionally reference:

-   `block_ref`
-   `offset_in_block`

This allows deterministic polling plans and avoids duplicated transport-level
metadata per point.

### 10.2 Fragmented Report Support

Some devices publish report data in fragments (sequence number + continuation
flag). ModDef may model this using optional fields:

-   `fragment_key`
-   `sequence_number_field`
-   `more_fragments_field`
-   `assembly_policy` (for example `replace`, `append`, `windowed`)

This enables robust reconstruction of multi-frame report payloads.

------------------------------------------------------------------------

## 11. Imports and Standard Libraries

Imports allow reuse of external ModDef documents:

-   Local file paths
-   Package URIs such as `moddef:stdlib:sunspec:1.0.0`

------------------------------------------------------------------------

## 12. Tooling

### moddef CLI

Commands:

-   `moddef build`
-   `moddef lint`
-   `moddef convert`
-   `moddef pack`
-   `moddef gen`

### Linter

Validates:

-   Import resolution
-   Address overlaps
-   Measurand uniqueness
-   Type compatibility
-   Scaling validity

### Code Generators

Supported targets:

-   Python
-   Go
-   TypeScript
-   C/C++
-   Rust

### Client Libraries

Layered design:

-   Core model
-   Codec
-   Transport adapter
-   Device facade

Generated clients expose measurand-based APIs with unit normalization:

Examples:

Python:
device.get_active_power_import().in_w()
device.get_voltage_for(measurand_context.L1).in_kv()

Go:
device.ActivePowerImport(ctx).InW()
device.GetVoltageFor(MeasurandContext.L1).InKv()

If a measurand is not supported, the client raises a defined error.

------------------------------------------------------------------------

## 13. Standard Library Packages

-   `moddef:stdlib:core`
-   `moddef:stdlib:measurands`
-   `moddef:stdlib:contexts`
-   `moddef:stdlib:sunspec:<version>`

------------------------------------------------------------------------

## 14. Testing and Compliance

-   Golden file tests
-   Validation fixtures
-   Interoperability tests
-   Optional hardware tests
