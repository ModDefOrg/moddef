#!/usr/bin/env python3
"""Validate ModDef documents against the generated JSON Schema.

Validates every golden fixture (fixtures/golden/**/*.moddef.{json,yaml}) against
schema/moddef.schema.json. Exits non-zero on any validation failure. When no
fixtures exist yet (pre-P0.3) it is a no-op success.

Usage: python tools/validate_schema.py [extra .moddef.json/.yaml paths...]
"""
import glob
import json
import sys
from pathlib import Path

from jsonschema import Draft202012Validator

ROOT = Path(__file__).resolve().parent.parent
SCHEMA = ROOT / "schema" / "moddef.schema.json"


def load(path: Path):
    text = path.read_text()
    if path.name.endswith((".yaml", ".yml")):
        import yaml  # only needed for YAML fixtures
        return yaml.safe_load(text)
    return json.loads(text)


def main(argv):
    validator = Draft202012Validator(json.loads(SCHEMA.read_text()))
    validator.check_schema(validator.schema)  # schema is itself well-formed

    targets = list(argv) or glob.glob(
        str(ROOT / "fixtures" / "golden" / "**" / "*.moddef.*"), recursive=True
    )
    targets = [t for t in targets if str(t).endswith((".json", ".yaml", ".yml"))]

    if not targets:
        print("validate_schema: schema OK; no golden fixtures to validate yet.")
        return 0

    failures = 0
    for t in sorted(map(str, targets)):
        errs = sorted(validator.iter_errors(load(Path(t))), key=lambda e: list(e.path))
        if errs:
            failures += 1
            print(f"FAIL {t}")
            for e in errs[:10]:
                print(f"   /{'/'.join(map(str, e.path))}: {e.message}")
        else:
            print(f"ok   {t}")
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
