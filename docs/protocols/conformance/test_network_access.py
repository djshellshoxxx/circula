"""CPS-015 network access preflight."""
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator
from reference import strict_json

ROOT = Path(__file__).resolve().parent.parent


def decision(case):
    if case["action"] == "write" and case["reset"]:
        return "password-change-required"
    if case["action"] not in case["scopes"]:
        return "forbidden"
    if case["member"] and case["binding"] in ("any", "same"):
        return "continue"
    return "not-found"


class NetworkAccessTests(unittest.TestCase):
    def test_preflight(self):
        schema = strict_json((ROOT / "network-access-vector.schema.json").read_bytes())
        data = strict_json((ROOT / "network-access-vectors.json").read_bytes())
        Draft202012Validator.check_schema(schema)
        Draft202012Validator(schema).validate(data)
        inputs = set()
        for case in data["cases"]:
            inputs.add((case["action"], frozenset(case["scopes"]), case["reset"],
                        case["binding"], case["member"]))
            self.assertEqual(decision(case), case["expected"], case)
        self.assertEqual(len(inputs), 2 * 4 * 2 * 3 * 2)
