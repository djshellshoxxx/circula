"""Check the complete failure schedule used by the SQLite recovery adapter."""
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator
from reference import strict_json

ROOT = Path(__file__).resolve().parent.parent


class AtomicityTests(unittest.TestCase):
    def test_schedule(self):
        schema = strict_json((ROOT / "atomicity-vector.schema.json").read_bytes())
        data = strict_json((ROOT / "atomicity-vectors.json").read_bytes())
        Draft202012Validator.check_schema(schema)
        validator = Draft202012Validator(schema)
        validator.validate(data)
        self.assertFalse(validator.is_valid(dict(data, fail_commit=False)))
        self.assertFalse(validator.is_valid(dict(data, fail_after=data["fail_after"][1:])))
