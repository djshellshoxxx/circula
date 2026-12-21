"""CPS-017 §2.1. Check the decoded string against exact decimal re-encoding."""
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator

from reference import strict_json

ROOT = Path(__file__).resolve().parent.parent


def signed_value(value):
    if not isinstance(value, str) or not 1 <= len(value) <= 20:
        return None
    try:
        number = int(value, 10)
    except ValueError:
        return None
    # Round trip rejects signs on zero, padding, whitespace and Unicode digits
    # even when the host's integer parser accepts them.
    if str(number) == value and -(1 << 63) <= number < (1 << 63):
        return number
    return None


class MinorUnitTests(unittest.TestCase):
    def test_wire_cases(self):
        schema = strict_json((ROOT / "minor-unit-vector.schema.json").read_bytes())
        Draft202012Validator.check_schema(schema)
        data = strict_json((ROOT / "minor-unit-vectors.json").read_bytes())
        Draft202012Validator(schema).validate(data)
        cases = data["cases"]
        self.assertEqual(len(cases), len({case["id"] for case in cases}))
        for case in cases:
            with self.subTest(case=case["id"]):
                value = signed_value(strict_json(case["json"].encode("utf-8")))
                self.assertEqual(value is not None, case["signed"])
                self.assertEqual(value is not None and value >= 0, case["nonnegative"])
                self.assertEqual(value is not None and value > 0, case["positive"])


if __name__ == "__main__":
    unittest.main()
