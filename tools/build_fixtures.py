#!/usr/bin/env python3
"""Build the ModDef compliance fixtures (P0.3) and the manifest.

This script is the source of record for the fixture corpus. Running it
(re)generates, under fixtures/:

  golden/<name>/<name>.moddef.{json,yaml,moddef}  - lossless round-trip triples
  invalid/<id>/doc.moddef.json                    - one document per failure case
  manifest.yaml                                   - the language-agnostic contract

Each golden document is validated against schema/moddef.schema.json and its
binary leg is produced (and round-trip-verified) by go/cmd/moddef-fixturegen.
Each invalid document asserts its expected schema outcome now; its linter
rule id is recorded in the manifest for the (future) linter to honor.

Usage:
  python tools/build_fixtures.py            # generate
  python tools/build_fixtures.py --check    # generate to a temp tree and diff
"""
import json
import subprocess
import sys
from pathlib import Path

import yaml
from jsonschema import Draft202012Validator

ROOT = Path(__file__).resolve().parent.parent
SCHEMA = json.loads((ROOT / "schema" / "moddef.schema.json").read_text())
VALIDATOR = Draft202012Validator(SCHEMA)
FIX = ROOT / "fixtures"

# --------------------------------------------------------------------------- #
# Golden documents — exercise the full v0.4 surface. Authored here; emitted as
# json + yaml + binary and asserted information-equivalent (§4.4).
# --------------------------------------------------------------------------- #

GOLDEN = {}

GOLDEN["energy-meter"] = {
    "doc_id": "example.energy-meter",
    "name": "Example Energy Meter",
    "version": "1.0.0",
    "imports": [{"uri": "moddef:stdlib:measurands:1.0.0", "alias": "meas"}],
    "enums": [{
        "type_id": "device_status",
        "name": "Device Status",
        "values": [
            {"value": 0, "name": "OK"},
            {"value": 1, "name": "WARNING"},
            {"value": 2, "name": "FAULT"},
        ],
    }],
    "devices": [{
        "device_id": "example-meter",
        "vendor": "Example Corp",
        "model": "EM-1000",
        "supported_transports": ["MODBUS_RTU", "MODBUS_TCP"],
        "blocks": [{
            "block_id": "electrical",
            "name": "Electrical Measurements",
            "space": "INPUT_REGISTER",
            "start_offset": 0,
            "length_words": 100,
            "points": [
                {
                    "point_id": "voltage_l1_n", "name": "Voltage L1-N",
                    "description": "Phase L1 to neutral voltage",
                    "access": "READ_ONLY", "storage_type": "IEEE754_F32",
                    "value_type": {"primitive": "FLOAT32"},
                    "mapping": {"space": "INPUT_REGISTER", "offset": 0, "length_words": 2,
                                "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN"},
                    "unit": "V",
                    "measurand": {"base_quantity": "voltage", "phase_ref": "L1_N"},
                },
                {
                    "point_id": "frequency", "name": "Frequency",
                    "description": "Grid frequency",
                    "access": "READ_ONLY", "storage_type": "U16",
                    "value_type": {"primitive": "DECIMAL"},
                    "mapping": {"space": "INPUT_REGISTER", "offset": 70, "length_words": 1},
                    "transform": {"scale": {"numerator": 1, "denominator": 100}},
                    "unit": "Hz",
                    "measurand": {"base_quantity": "frequency"},
                },
                {
                    "point_id": "energy_import", "name": "Active Energy Import",
                    "description": "Imported active energy register",
                    "access": "READ_ONLY", "storage_type": "U32",
                    "value_type": {"primitive": "DECIMAL"},
                    "mapping": {"space": "INPUT_REGISTER", "offset": 72, "length_words": 2,
                                "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN"},
                    "transform": {"scale": {"numerator": 1, "denominator": 1000}},
                    "unit": "kWh",
                    "measurand": {"base_quantity": "energy_active", "direction": "IMPORT",
                                  "accumulation": "REGISTER"},
                },
                {
                    "point_id": "status", "name": "Device Status",
                    "description": "Operating status",
                    "access": "READ_ONLY", "storage_type": "U16",
                    "value_type": {"enum_ref": {"type_id": "device_status"}},
                    "mapping": {"space": "INPUT_REGISTER", "offset": 80, "length_words": 1},
                    "measurand": {"base_quantity": "device_status"},
                },
            ],
        }],
    }],
}

GOLDEN["sunspec-inverter"] = {
    "doc_id": "example.sunspec-inverter",
    "name": "Example SunSpec Inverter",
    "version": "1.0.0",
    "devices": [{
        "device_id": "inv", "vendor": "Example", "model": "INV-5000",
        "supported_transports": ["MODBUS_TCP"],
        "blocks": [{
            "block_id": "sunspec-inverter", "name": "SunSpec Model 103",
            "space": "HOLDING_REGISTER", "start_offset": 40000, "length_words": 52,
            "discovery": {"kind": "SUNSPEC", "anchor_candidates": [0, 40000, 50000], "model_id": 103},
            "points": [
                {
                    "point_id": "ac_power_sf", "name": "AC Power Scale Factor",
                    "description": "Scale factor for ac_power (value = raw * 10^sf)",
                    "access": "READ_ONLY", "storage_type": "S16",
                    "value_type": {"primitive": "INT32"},
                    "mapping": {"space": "HOLDING_REGISTER", "model_relative_offset": 15},
                },
                {
                    "point_id": "ac_power", "name": "AC Power",
                    "description": "Total AC real power",
                    "access": "READ_ONLY", "storage_type": "S16",
                    "value_type": {"primitive": "DECIMAL"}, "unit": "W",
                    "mapping": {"space": "HOLDING_REGISTER", "model_relative_offset": 14},
                    "transform": {"scale_ref": {"point_id": "ac_power_sf", "mode": "POW10"}},
                    "measurand": {"base_quantity": "active_power", "aggregation": "TOTAL"},
                    "na_values": [{"raw": -32768, "meaning": "not_implemented"}],
                },
            ],
        }],
    }],
}

GOLDEN["battery-control"] = {
    "doc_id": "example.battery",
    "name": "Example Battery",
    "version": "1.0.0",
    "devices": [{
        "device_id": "batt", "vendor": "Example", "model": "BAT-10",
        "supported_transports": ["MODBUS_RTU"],
        "blocks": [{
            "block_id": "bms", "name": "BMS", "space": "HOLDING_REGISTER",
            "start_offset": 0, "length_words": 60,
            "points": [
                {
                    "point_id": "soc", "name": "State of Charge", "description": "Battery SoC",
                    "access": "READ_ONLY", "storage_type": "U16",
                    "value_type": {"primitive": "DECIMAL"},
                    "mapping": {"space": "HOLDING_REGISTER", "offset": 0, "length_words": 1},
                    "transform": {"scale": {"numerator": 1, "denominator": 10}}, "unit": "%",
                    "measurand": {"base_quantity": "state_of_charge"},
                },
                {
                    "point_id": "alarms", "name": "Alarm Flags", "description": "Active alarms",
                    "access": "READ_ONLY", "storage_type": "U32",
                    "value_type": {"flags": {"bits": {"0": "over_voltage", "1": "under_voltage",
                                                      "2": "over_temperature"}}},
                    "mapping": {"space": "HOLDING_REGISTER", "offset": 1, "length_words": 2,
                                "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN"},
                },
                {
                    "point_id": "rtc", "name": "Real-Time Clock", "description": "Device RTC",
                    "access": "READ_ONLY", "storage_type": "U32",
                    "value_type": {"primitive": "DATETIME"},
                    "mapping": {"space": "HOLDING_REGISTER", "offset": 3, "length_words": 2,
                                "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN"},
                    "datetime": {"encoding": "EPOCH_S", "width": "U32"},
                },
                {
                    "point_id": "firmware_version", "name": "Firmware Version",
                    "description": "Packed major.minor.patch",
                    "access": "READ_ONLY", "storage_type": "U32",
                    "value_type": {"primitive": "UINT32"},
                    "mapping": {"space": "HOLDING_REGISTER", "offset": 5, "length_words": 2,
                                "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN"},
                    "fields": [
                        {"field_id": "major", "name": "Major", "bit_offset": 24, "bit_length": 8,
                         "value_type": {"primitive": "UINT32"}},
                        {"field_id": "minor", "name": "Minor", "bit_offset": 16, "bit_length": 8,
                         "value_type": {"primitive": "UINT32"}},
                        {"field_id": "patch", "name": "Patch", "bit_offset": 0, "bit_length": 16,
                         "value_type": {"primitive": "UINT32"}},
                    ],
                },
                {
                    "point_id": "charge_power_limit", "name": "Charge Power Limit",
                    "description": "Max charge power setpoint",
                    "access": "READ_WRITE", "storage_type": "U16",
                    "value_type": {"primitive": "DECIMAL"},
                    "mapping": {"space": "HOLDING_REGISTER", "offset": 10, "length_words": 1},
                    "transform": {"scale": {"numerator": 10, "denominator": 1}}, "unit": "W",
                    "write": {"behavior": "DIRECT", "constraints": {
                        "min_value": {"numerator": 0, "denominator": 1},
                        "max_value": {"numerator": 10000, "denominator": 1},
                        "step": {"numerator": 10, "denominator": 1}}},
                },
                {
                    "point_id": "reset_alarms", "name": "Reset Alarms",
                    "description": "Write 1 to clear latched alarms",
                    "access": "COMMAND", "storage_type": "U16",
                    "value_type": {"primitive": "UINT32"},
                    "mapping": {"space": "HOLDING_REGISTER", "offset": 11, "length_words": 1},
                    "write": {"behavior": "COMMAND_TRIGGER", "constraints": {"allowed_values": [1]}},
                },
            ],
        }],
    }],
}


def _embedded_sub(storage, bit_offset, bit_length, words=2):
    """§14.2 bit-windowed composed sub-mapping over a shared word window."""
    return {"offset": 0, "length_words": words,
            "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN",
            "storage_type": storage, "bit_offset": bit_offset, "bit_length": bit_length}


GOLDEN["composed-meter"] = {
    "doc_id": "example.composed-meter",
    "name": "Example Composed-Value Meter",
    "version": "1.0.0",
    "devices": [{
        "device_id": "cmp-meter", "vendor": "Example", "model": "CM-100",
        "supported_transports": ["MODBUS_RTU"],
        "blocks": [{
            "block_id": "measurements", "name": "Measurements",
            "space": "INPUT_REGISTER", "start_offset": 0, "length_words": 120,
            "points": [
                # Iskra T5-style: unsigned 24-bit mantissa + signed 8-bit decade
                # exponent embedded in the same 32-bit word (§14.2).
                {
                    "point_id": "voltage_l1", "name": "Voltage L1",
                    "description": "Phase 1 voltage, embedded decade exponent (T5)",
                    "access": "READ_ONLY", "storage_type": "COMPOSED",
                    "value_type": {"primitive": "DECIMAL"},
                    "mapping": {"space": "INPUT_REGISTER", "offset": 0, "length_words": 2,
                                "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN",
                                "composed": {"kind": "MANTISSA_EXPONENT", "base": 10,
                                             "mantissa": _embedded_sub("U32", 0, 24),
                                             "exponent": _embedded_sub("S16", 24, 8)}},
                    "unit": "V",
                    "measurand": {"base_quantity": "voltage", "phase_ref": "L1_N"},
                },
                # Iskra T6-style: as T5 but the mantissa is signed.
                {
                    "point_id": "active_power_total", "name": "Active Power Total",
                    "description": "Total active power, embedded decade exponent (T6)",
                    "access": "READ_ONLY", "storage_type": "COMPOSED",
                    "value_type": {"primitive": "DECIMAL"},
                    "mapping": {"space": "INPUT_REGISTER", "offset": 40, "length_words": 2,
                                "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN",
                                "composed": {"kind": "MANTISSA_EXPONENT", "base": 10,
                                             "mantissa": _embedded_sub("S32", 0, 24),
                                             "exponent": _embedded_sub("S16", 24, 8)}},
                    "unit": "W",
                    "measurand": {"base_quantity": "active_power", "aggregation": "TOTAL"},
                },
                # Interleaved mantissa/exponent register pools (§14): two
                # composed points whose parent read windows overlap — exempt
                # from MDE301 with respect to each other. Exponents at words
                # 60..61, mantissas at 62..65.
                {
                    "point_id": "energy_import_total", "name": "Energy Import Total",
                    "description": "Import energy: pooled mantissa + exponent registers",
                    "access": "READ_ONLY", "storage_type": "COMPOSED",
                    "value_type": {"primitive": "DECIMAL"},
                    "mapping": {"space": "INPUT_REGISTER", "offset": 60, "length_words": 6,
                                "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN",
                                "composed": {"kind": "MANTISSA_EXPONENT", "base": 10,
                                             "exponent": {"offset": 0, "length_words": 1,
                                                          "storage_type": "S16"},
                                             "mantissa": {"offset": 2, "length_words": 2,
                                                          "byte_order": "BIG_ENDIAN",
                                                          "word_order": "WORD_BIG_ENDIAN",
                                                          "storage_type": "S32"}}},
                    "unit": "Wh",
                    "measurand": {"base_quantity": "energy_active", "direction": "IMPORT",
                                  "accumulation": "REGISTER"},
                },
                {
                    "point_id": "energy_export_total", "name": "Energy Export Total",
                    "description": "Export energy: pooled mantissa + exponent registers",
                    "access": "READ_ONLY", "storage_type": "COMPOSED",
                    "value_type": {"primitive": "DECIMAL"},
                    "mapping": {"space": "INPUT_REGISTER", "offset": 60, "length_words": 6,
                                "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN",
                                "composed": {"kind": "MANTISSA_EXPONENT", "base": 10,
                                             "exponent": {"offset": 1, "length_words": 1,
                                                          "storage_type": "S16"},
                                             "mantissa": {"offset": 4, "length_words": 2,
                                                          "byte_order": "BIG_ENDIAN",
                                                          "word_order": "WORD_BIG_ENDIAN",
                                                          "storage_type": "S32"}}},
                    "unit": "Wh",
                    "measurand": {"base_quantity": "energy_active", "direction": "EXPORT",
                                  "accumulation": "REGISTER"},
                },
                # Eaton PXM-style "GENERAL FORMAT": 8-bit exponent + 56-bit
                # mantissa across one 4-word window.
                {
                    "point_id": "energy_total_general", "name": "Energy Total (GENERAL FORMAT)",
                    "description": "56-bit mantissa with embedded 8-bit exponent",
                    "access": "READ_ONLY", "storage_type": "COMPOSED",
                    "value_type": {"primitive": "DECIMAL"},
                    "mapping": {"space": "INPUT_REGISTER", "offset": 100, "length_words": 4,
                                "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN",
                                "composed": {"kind": "MANTISSA_EXPONENT", "base": 10,
                                             "mantissa": _embedded_sub("U64", 0, 56, words=4),
                                             "exponent": _embedded_sub("S16", 56, 8, words=4)}},
                    "unit": "Wh",
                    "measurand": {"base_quantity": "energy_active", "direction": "IMPORT",
                                  "accumulation": "REGISTER"},
                },
            ],
        }],
    }],
}


GOLDEN["commands"] = {
    "doc_id": "example.commands",
    "name": "Example Command Device",
    "version": "1.0.0",
    "devices": [{
        "device_id": "cmd-device", "vendor": "Example", "model": "CMD-1",
        "supported_transports": ["MODBUS_TCP"],
        "blocks": [{
            "block_id": "job", "name": "Job Engine",
            "space": "HOLDING_REGISTER", "start_offset": 0, "length_words": 100,
            "points": [
                {
                    "point_id": "control", "name": "Control",
                    "description": "Job trigger register (write 1 to start)",
                    "access": "COMMAND", "storage_type": "U16",
                    "value_type": {"primitive": "UINT32"},
                    "mapping": {"space": "HOLDING_REGISTER", "offset": 10, "length_words": 1},
                    "write": {"behavior": "COMMAND_TRIGGER"},
                },
                {
                    "point_id": "status", "name": "Status",
                    "description": "Job status (0 = done/ok)",
                    "access": "READ_ONLY", "storage_type": "U16",
                    "value_type": {"primitive": "UINT32"},
                    "mapping": {"space": "HOLDING_REGISTER", "offset": 11, "length_words": 1},
                },
                {
                    "point_id": "busy_flags", "name": "Busy Flags",
                    "description": "Bit 0 set while the job engine is busy",
                    "access": "READ_ONLY", "storage_type": "U16",
                    "value_type": {"primitive": "UINT32"},
                    "mapping": {"space": "HOLDING_REGISTER", "offset": 12, "length_words": 1},
                },
                {
                    "point_id": "progress", "name": "Progress",
                    "description": "Completion progress, 100..200 = finished band",
                    "access": "READ_ONLY", "storage_type": "U16",
                    "value_type": {"primitive": "UINT32"},
                    "mapping": {"space": "HOLDING_REGISTER", "offset": 13, "length_words": 1},
                },
                {
                    "point_id": "result_length", "name": "Result Length",
                    "description": "Live word count of the result buffer",
                    "access": "READ_ONLY", "storage_type": "U16",
                    "value_type": {"primitive": "UINT32"},
                    "mapping": {"space": "HOLDING_REGISTER", "offset": 20, "length_words": 1},
                },
                {
                    "point_id": "result_data", "name": "Result Data",
                    "description": "Result buffer; effective read length from result_length (§11.7.1)",
                    "access": "READ_ONLY", "storage_type": "BYTES_RAW",
                    "value_type": {"primitive": "BYTES"},
                    "mapping": {"space": "HOLDING_REGISTER", "offset": 21, "length_words": 8,
                                "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN",
                                "length_ref": {"point_id": "result_length"}},
                },
            ],
        }],
        # §11.7 multi-step procedure: write inputs -> arm trigger -> poll
        # (MASK, RANGE, EQ) -> length_ref-sized read -> typed results.
        "commands": [{
            "command_id": "run_job",
            "name": "Run Job",
            "description": "Write inputs, arm the trigger, wait for completion, read the result",
            "params": [
                {"field": "payload", "storage_type": "BYTES_RAW",
                 "value_type": {"primitive": "BYTES"},
                 "mapping": {"space": "HOLDING_REGISTER", "offset": 0, "length_words": 4,
                             "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN"}},
                {"field": "mode", "storage_type": "U16",
                 "value_type": {"primitive": "UINT32"},
                 "mapping": {"space": "HOLDING_REGISTER", "offset": 5, "length_words": 1},
                 "required": True},
            ],
            "steps": [
                {"name": "write_payload", "write": {"param": "payload"}},
                {"name": "write_mode", "write": {"param": "mode"}},
                {"name": "arm", "write": {"trigger": {"point_id": "control", "value": 1}}},
                {"name": "wait_not_busy",
                 "poll": {"point_id": "busy_flags",
                          "until": {"op": "MASK", "mask": 1, "value": 0},
                          "interval_ms": 10, "timeout_ms": 1000}},
                {"name": "wait_progress",
                 "poll": {"point_id": "progress",
                          "until": {"op": "RANGE", "min": 100, "max": 200},
                          "interval_ms": 10, "timeout_ms": 1000}},
                {"name": "wait_done",
                 "poll": {"point_id": "status",
                          "until": {"op": "EQ", "value": 0},
                          "interval_ms": 10, "timeout_ms": 1000}},
                {"name": "fetch_length", "read": {"point_id": "result_length", "into": "length"}},
                {"name": "fetch_data", "read": {"point_id": "result_data", "into": "data"}},
            ],
            "results": [
                {"field": "data", "from": "data", "value_type": {"primitive": "BYTES"}},
                {"field": "length", "from": "length", "value_type": {"primitive": "UINT32"}},
            ],
        }],
    }],
}


# --------------------------------------------------------------------------- #
# Invalid corpus — one document per failure case.
#   schema_valid=False  -> rejected by the JSON Schema now (parse error, exit 2)
#   schema_valid=True   -> schema-valid but must fail the linter rule (exit 1/0)
# --------------------------------------------------------------------------- #

def _ok_point(**over):
    p = {"point_id": "p", "name": "P", "description": "d", "access": "READ_ONLY",
         "storage_type": "U16", "value_type": {"primitive": "DECIMAL"},
         "mapping": {"space": "HOLDING_REGISTER", "offset": 0, "length_words": 1},
         "unit": "V"}
    p.update(over)
    return {k: v for k, v in p.items() if v is not None}  # None => omit the key


def _base(points=None, **over):
    doc = {"doc_id": "x", "name": "X", "version": "1.0.0",
           "devices": [{"device_id": "d", "vendor": "V", "model": "M",
                        "blocks": [{"block_id": "b", "space": "HOLDING_REGISTER",
                                    "start_offset": 0, "length_words": 10,
                                    "points": points or [_ok_point()]}]}]}
    doc.update(over)
    return doc


INVALID = []


def inv(rule, severity, exit_code, schema_valid, description, doc):
    INVALID.append({"rule": rule, "severity": severity, "exit_code": exit_code,
                    "schema_valid": schema_valid, "description": description, "doc": doc})


# Parse / schema layer (runnable today).
inv("PARSE_ENUM", "error", 2, False, "Invalid enum value (access=READ)",
    _base([_ok_point(access="READ")]))
inv("PARSE_UNKNOWN_FIELD", "error", 2, False, "Unknown property (additionalProperties)",
    _base([_ok_point(bogus=1)]))
inv("PARSE_ONEOF", "error", 2, False, "ValueType with two oneof arms",
    _base([_ok_point(value_type={"primitive": "DECIMAL", "enum_ref": {"type_id": "x"}})]))

# Structural (§28.1).
d = _base(); del d["doc_id"]
inv("MDE001", "error", 1, True, "Document doc_id missing", d)
d = _base(); del d["version"]
inv("MDE002", "error", 1, True, "Document version missing", d)
d = _base()
d["devices"].append(dict(d["devices"][0]))
inv("MDE003", "error", 1, True, "Duplicate device profile id", d)
inv("MDE004", "error", 1, True, "Duplicate point id within a device profile",
    _base([_ok_point(), _ok_point(mapping={"space": "HOLDING_REGISTER", "offset": 1, "length_words": 1})]))

# Mapping (§28.3).
inv("MDE301", "error", 1, True, "Overlapping register mappings (not overlay)",
    _base([_ok_point(point_id="a"),
           _ok_point(point_id="b", mapping={"space": "HOLDING_REGISTER", "offset": 0, "length_words": 1})]))
inv("MDE302", "error", 1, True, "Point falls outside its register block range",
    _base([_ok_point(mapping={"space": "HOLDING_REGISTER", "offset": 50, "length_words": 1})]))
inv("MDE304", "error", 1, True, "length_words set on COIL mapping",
    {"doc_id": "x", "name": "X", "version": "1.0.0",
     "devices": [{"device_id": "d", "vendor": "V", "model": "M",
        "blocks": [{"block_id": "b", "space": "COIL", "start_offset": 0, "length_words": 10,
            "points": [_ok_point(storage_type="BIT", value_type={"primitive": "BOOL"},
                                 mapping={"space": "COIL", "offset": 0, "length_words": 1})]}]}]})

# Type (§28.4).
inv("MDE402", "error", 1, True, "Enum reference does not resolve",
    _base([_ok_point(value_type={"enum_ref": {"type_id": "missing"}})]))
inv("MDE405", "error", 1, True, "Scale denominator is zero",
    _base([_ok_point(transform={"scale": {"numerator": 1, "denominator": 0}})]))
inv("MDE406", "error", 1, True, "Composed mapping base is zero",
    _base([_ok_point(storage_type="COMPOSED",
                     mapping={"space": "HOLDING_REGISTER", "offset": 0, "length_words": 2,
                              "composed": {"base": 0,
                                           "mantissa": {"space": "HOLDING_REGISTER", "offset": 0},
                                           "exponent": {"space": "HOLDING_REGISTER", "offset": 1}}})]))
inv("MDE303", "error", 1, True, "Composed bit window exceeds its sub-mapping width",
    _base([_ok_point(storage_type="COMPOSED",
                     mapping={"space": "HOLDING_REGISTER", "offset": 0, "length_words": 2,
                              "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN",
                              "composed": {"base": 10, "kind": "MANTISSA_EXPONENT",
                                           "mantissa": _embedded_sub("S32", 0, 24),
                                           # [28,36) exceeds the 32-bit window
                                           "exponent": _embedded_sub("S16", 28, 8)}})]))
inv("MDE408", "error", 1, True, "Composed mantissa/exponent bit windows overlap",
    _base([_ok_point(storage_type="COMPOSED",
                     mapping={"space": "HOLDING_REGISTER", "offset": 0, "length_words": 2,
                              "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN",
                              "composed": {"base": 10, "kind": "MANTISSA_EXPONENT",
                                           "mantissa": _embedded_sub("S32", 0, 24),
                                           # [20,28) overlaps the mantissa window [0,24)
                                           "exponent": _embedded_sub("S16", 20, 8)}})]))

# Measurand (§25 / §28.6).
inv("MDE101", "error", 1, True, "Unknown measurand base_quantity",
    _base([_ok_point(measurand={"base_quantity": "not_a_quantity"})]))
inv("MDE102", "error", 1, True, "Point unit incompatible with measurand canonical unit",
    _base([_ok_point(unit="A", measurand={"base_quantity": "voltage", "phase_ref": "L1_N"})]))

# Warnings (§30.2) — exit 0 (warnings do not fail by default).
inv("MDW001", "warning", 0, True, "Multi-word value missing byte/word order",
    _base([_ok_point(storage_type="U32", value_type={"primitive": "UINT32"},
                     mapping={"space": "HOLDING_REGISTER", "offset": 0, "length_words": 2})]))
inv("MDW002", "warning", 0, True, "Missing description",
    _base([_ok_point(description=None)]))
inv("MDW101", "warning", 0, True, "Unknown unit string",
    _base([_ok_point(unit="blorp")]))

# Structural duplicates after resolution (§28.1).
_d = _base(); _d["enums"] = [{"type_id": "dup", "values": [{"value": 0, "name": "A"}]},
                             {"type_id": "dup", "values": [{"value": 1, "name": "B"}]}]
inv("MDE005", "error", 1, True, "Duplicate enum id", _d)
_d = _base(); _d["structs"] = [{"type_id": "dup"}, {"type_id": "dup"}]
inv("MDE006", "error", 1, True, "Duplicate struct id", _d)
_d = _base(); _d["measurands"] = [{"measurand_id": "dup"}, {"measurand_id": "dup"}]
inv("MDE007", "error", 1, True, "Duplicate measurand id", _d)

# Type (§28.4).
inv("MDE403", "error", 1, True, "Struct reference does not resolve",
    _base([_ok_point(value_type={"struct_ref": {"type_id": "missing"}})]))
inv("MDE404", "error", 1, True, "String storage missing length/encoding",
    _base([_ok_point(storage_type="STRING_ASCII", value_type={"primitive": "STRING"}, unit=None)]))

# Access (§28.5).
inv("MDE501", "error", 1, True, "Command point missing write semantics",
    _base([_ok_point(access="COMMAND", value_type={"primitive": "UINT32"})]))


# Commands (§11.7 / §28.9).
def _cmd_base(commands, points=None):
    d = _base(points)
    d["devices"][0]["commands"] = commands
    return d


_read_cmd = {"command_id": "c",
             "steps": [{"name": "s", "read": {"point_id": "p", "into": "v"}}],
             "results": [{"field": "v", "from": "v", "value_type": {"primitive": "UINT32"}}]}
inv("MDE502", "error", 1, True, "Duplicate command_id within a device profile",
    _cmd_base([_read_cmd, dict(_read_cmd)]))
inv("MDE503", "error", 1, True, "Command step reference does not resolve",
    _cmd_base([{"command_id": "c",
                "steps": [{"name": "s", "poll": {"point_id": "missing",
                                                 "until": {"op": "EQ", "value": 1},
                                                 "timeout_ms": 100}}],
                "results": [{"field": "v", "from": "p"}]}]))
inv("MDE504", "error", 1, True, "Required command param never written by a step",
    _cmd_base([{"command_id": "c",
                "params": [{"field": "x", "storage_type": "U16",
                            "value_type": {"primitive": "UINT32"},
                            "mapping": {"space": "HOLDING_REGISTER", "offset": 5, "length_words": 1},
                            "required": True}],
                "steps": [{"name": "s", "read": {"point_id": "p", "into": "v"}}],
                "results": [{"field": "v", "from": "v"}]}]))
inv("MDE505", "error", 1, True, "length_ref target does not decode to an integer",
    _base([_ok_point(point_id="len", storage_type="IEEE754_F32",
                     value_type={"primitive": "FLOAT32"},
                     mapping={"space": "HOLDING_REGISTER", "offset": 0, "length_words": 2,
                              "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN"}),
           _ok_point(point_id="data", storage_type="BYTES_RAW",
                     value_type={"primitive": "BYTES"}, unit=None,
                     mapping={"space": "HOLDING_REGISTER", "offset": 2, "length_words": 4,
                              "byte_order": "BIG_ENDIAN", "word_order": "WORD_BIG_ENDIAN",
                              "length_ref": {"point_id": "len"}})]))
inv("MDE506", "error", 1, True, "Cyclic length_ref between two points",
    _base([_ok_point(point_id="a", value_type={"primitive": "UINT32"},
                     mapping={"space": "HOLDING_REGISTER", "offset": 0, "length_words": 1,
                              "length_ref": {"point_id": "b"}}),
           _ok_point(point_id="b", value_type={"primitive": "UINT32"},
                     mapping={"space": "HOLDING_REGISTER", "offset": 1, "length_words": 1,
                              "length_ref": {"point_id": "a"}})]))
inv("MDE507", "error", 1, True, "Poll condition structurally invalid (RANGE min > max)",
    _cmd_base([{"command_id": "c",
                "steps": [{"name": "s", "poll": {"point_id": "p",
                                                 "until": {"op": "RANGE", "min": 5, "max": 1},
                                                 "timeout_ms": 100}}],
                "results": [{"field": "v", "from": "p"}]}]))
inv("MDE508", "error", 1, True, "Write step targets a READ_ONLY point",
    _cmd_base([{"command_id": "c",
                "steps": [{"name": "s", "write": {"trigger": {"point_id": "p", "value": 1}}}],
                "results": [{"field": "v", "from": "p"}]}]))
inv("MDW501", "warning", 0, True, "Command declares no results",
    _cmd_base([{"command_id": "c",
                "steps": [{"name": "s", "read": {"point_id": "p", "into": "v"}}]}]))

# Warnings (§30.2).
inv("MDW003", "warning", 0, True, "Duplicate human-readable names",
    _base([_ok_point(point_id="a", name="Dup"),
           _ok_point(point_id="b", name="Dup",
                     mapping={"space": "HOLDING_REGISTER", "offset": 1, "length_words": 1})]))
inv("MDW104", "warning", 0, True, "Phase reference used for frequency",
    _base([_ok_point(unit="Hz", measurand={"base_quantity": "frequency", "phase_ref": "L1"})]))
inv("MDW301", "warning", 0, True, "Suspicious 1-based Modicon address",
    {"doc_id": "x", "name": "X", "version": "1.0.0",
     "devices": [{"device_id": "d", "vendor": "V", "model": "M",
        "blocks": [{"block_id": "b", "space": "HOLDING_REGISTER", "start_offset": 30000, "length_words": 10,
            "points": [_ok_point(mapping={"space": "HOLDING_REGISTER", "offset": 30001, "length_words": 1})]}]}]})
_d = _base(); _d["enums"] = [{"type_id": "unused", "values": [{"value": 0, "name": "X"}]}]
inv("MDW402", "warning", 0, True, "Unused enum definition", _d)


def write_json(path: Path, data) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(data, indent=2, sort_keys=True) + "\n")


def run_go(pkg: str, *args: str) -> str:
    """Run a Go command; return "" on success or the stderr on failure."""
    r = subprocess.run(["go", "run", pkg, *args],
                       cwd=str(ROOT / "go"), capture_output=True, text=True)
    return "" if r.returncode == 0 else (r.stderr.strip() or f"exit {r.returncode}")


def main(check: bool) -> int:
    base = FIX
    if check:
        import tempfile
        base = Path(tempfile.mkdtemp(prefix="moddef-fix-"))

    manifest = {"golden": [], "invalid": []}
    problems = []

    # Golden
    for name, doc in GOLDEN.items():
        errs = sorted(VALIDATOR.iter_errors(doc), key=lambda e: list(e.path))
        if errs:
            problems.append(f"golden {name}: schema rejected a valid fixture: {errs[0].message}")
            continue
        d = base / "golden" / name
        jpath = d / f"{name}.moddef.json"
        ypath = d / f"{name}.moddef.yaml"
        bpath = d / f"{name}.moddef"
        write_json(jpath, doc)  # raw; canonicalized by the Go tool below
        # The Go formatter is the single source of canonical text form (ADR-0008):
        # canonicalize the JSON in place, then derive the YAML from it.
        if err := run_go("./cmd/moddef", "fmt", str(jpath)):
            problems.append(f"golden {name}: fmt failed: {err}")
        if err := run_go("./cmd/moddef", "convert", str(jpath), str(ypath)):
            problems.append(f"golden {name}: convert->yaml failed: {err}")
        # yaml<->json equivalence
        if yaml.safe_load(ypath.read_text()) != json.loads(jpath.read_text()):
            problems.append(f"golden {name}: yaml != json")
        # binary leg via Go (round-trip verified inside the tool)
        if err := run_go("./cmd/moddef-fixturegen", "-json", str(jpath), "-out", str(bpath)):
            problems.append(f"golden {name}: binary build failed: {err}")
        manifest["golden"].append({
            "name": name,
            "files": {"json": f"golden/{name}/{name}.moddef.json",
                      "yaml": f"golden/{name}/{name}.moddef.yaml",
                      "binary": f"golden/{name}/{name}.moddef"},
            "roundtrip": "lossless", "schema": "valid",
        })

    # Invalid
    for spec in INVALID:
        rid = spec["rule"]
        d = base / "invalid" / rid
        write_json(d / "doc.moddef.json", spec["doc"])
        valid = VALIDATOR.is_valid(spec["doc"])
        if valid != spec["schema_valid"]:
            problems.append(f"invalid {rid}: schema_valid expected {spec['schema_valid']}, got {valid}")
        manifest["invalid"].append({
            "rule": rid, "file": f"invalid/{rid}/doc.moddef.json",
            "severity": spec["severity"], "exit_code": spec["exit_code"],
            "schema_valid": spec["schema_valid"], "description": spec["description"],
        })

    (base / "manifest.yaml").write_text(
        "# Generated by tools/build_fixtures.py — do not edit by hand.\n"
        + yaml.safe_dump(manifest, sort_keys=False, default_flow_style=False))

    print(f"golden: {len(manifest['golden'])}  invalid: {len(manifest['invalid'])}")
    if problems:
        print("PROBLEMS:")
        for p in problems:
            print("  -", p)
        return 1
    if check:
        # Compare only generated artifacts; README.md is hand-authored.
        r = subprocess.run(["diff", "-ruN", "--exclude=README.md", str(FIX), str(base)],
                           capture_output=True, text=True)
        if r.stdout.strip():
            print("DRIFT: committed fixtures differ from regenerated:")
            print(r.stdout[:4000])
            return 1
        print("no drift.")
    print("OK")
    return 0


if __name__ == "__main__":
    sys.exit(main("--check" in sys.argv[1:]))
