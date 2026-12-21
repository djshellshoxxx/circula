"""CPS-011 SEC-011 threshold and rolling cap decision profile."""
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator

from reference import integer, strict_json

ROOT = Path(__file__).resolve().parent.parent


def money(raw, minimum=1):
    value = integer(raw)
    if not minimum <= value <= 1 << 50:
        raise ValueError("outside policy bounds")
    return value


def decide(facts):
    """Decide only the economic gate on schema-validated, trusted facts."""
    amount = money(facts["amount"])
    threshold = money(facts["threshold"], 0)
    admins = facts["active_admins"]
    command = facts["command"]
    eligible = []
    for row in facts["history"]:
        value = money(row["amount"])
        if (row.get("same_network", True) and row.get("same_admin", True)
                and row["age_ms"] < 86_400_000
                and row["kind"] in ("credit", "debit", "adjustment-reversal")):
            eligible.append(value)

    if not threshold:
        return "pass"
    if command == "raise":
        if admins >= 2 and not facts.get("operator", False) and amount > threshold:
            return "approval-required"
        return "pass"
    if command == "reverse" and admins < 2:
        return "pass"
    if amount <= threshold:
        if admins < 2:
            return "pass"
        total = sum(eligible)
        if total > (1 << 63) - 1:
            raise OverflowError("historical adjustment sum exceeds int64")
        if total <= threshold - amount:
            return "pass"
    if command == "request":
        return "pending" if admins >= 2 else "invalid-transaction-state"
    return "approval-required"


class DualControlTests(unittest.TestCase):
    def test_decisions(self):
        schema = strict_json((ROOT / "dual-control-vector.schema.json").read_bytes())
        Draft202012Validator.check_schema(schema)
        data = strict_json((ROOT / "dual-control-vectors.json").read_bytes())
        Draft202012Validator(schema).validate(data)
        cases = data["cases"]
        self.assertEqual(len(cases), len({case["id"] for case in cases}))
        for case in cases:
            with self.subTest(case=case["id"]):
                self.assertEqual(decide(case["input"]), case["expected"])

    def test_bounds_and_aggregation_failure(self):
        for raw in ("0", "-1", "01", "1.0", str((1 << 50) + 1)):
            with self.assertRaises(ValueError):
                money(raw)
        row = {"kind": "credit", "amount": str(1 << 50), "age_ms": 1}
        with self.assertRaises(OverflowError):
            decide({"command": "direct", "amount": "1", "threshold": "1",
                    "active_admins": 2, "history": [row] * 8192})


if __name__ == "__main__":
    unittest.main()
