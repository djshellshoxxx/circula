"""CPS-010 SEC-026 decision checks on synthetic activity projections."""
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator

from reference import strict_json

ROOT = Path(__file__).resolve().parent.parent


def evaluate(facts):
    """Compute diagnostics even when production would skip the check."""
    window = facts["window_ms"]
    period = facts["now_ms"] // window * window
    kind = facts["kind"]
    member, other = facts["member"], facts["other"]
    rows = [r for r in facts["history"]
            if r["network"] == "N" and r["kind"] == "trade"
            and 0 <= r["age_ms"] < window]
    if kind == "velocity":
        observed = sum(r["creator"] == member for r in rows)
        eligible = True
    else:
        member, other = sorted((member, other))
        pairs = [(r["payer"], r["payee"]) for r in rows if r["completed"]]
        ab, ba = pairs.count((member, other)), pairs.count((other, member))
        observed = ab + ba
        eligible = ab > 0 and ba > 0
    key = dict(network="N", kind=kind, member=member, other=other,
               period_start_ms=period)
    raised = (facts["enabled"] and eligible and observed > facts["threshold"]
              and key not in facts["prior"])
    return dict(observed=observed, period_start_ms=period,
                member=member, other=other, raised=raised)


class SignalTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        schema = strict_json((ROOT / "signal-vector.schema.json").read_bytes())
        Draft202012Validator.check_schema(schema)
        cls.validator = Draft202012Validator(schema)
        cls.suite = strict_json((ROOT / "signal-vectors.json").read_bytes())
        cls.validator.validate(cls.suite)

    def test_signal_decisions(self):
        cases = self.suite["cases"]
        self.assertEqual(len(cases), len({case["id"] for case in cases}))
        for case in cases:
            with self.subTest(case=case["id"]):
                self.assertEqual(evaluate(case["input"]), case["expected"])

    def test_invalid_policy_or_pair(self):
        for kind, changes in (
            ("velocity", {"threshold": 0}), ("velocity", {"threshold": 1001}),
            ("velocity", {"window_ms": 60001}), ("velocity", {"window_ms": 604860000}),
            ("reciprocal", {"window_ms": 60000}), ("reciprocal", {"window_ms": 366 * 86400000}),
            ("reciprocal", {"member": "A", "other": "A"}),
        ):
            case = next(c for c in self.suite["cases"] if c["input"]["kind"] == kind)
            bad = dict(case, input={**case["input"], **changes})
            with self.subTest(kind=kind, changes=changes):
                self.assertFalse(self.validator.is_valid(dict(self.suite, cases=[bad])))


if __name__ == "__main__":
    unittest.main()
