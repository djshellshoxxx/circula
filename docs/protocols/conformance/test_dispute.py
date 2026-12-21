"""CPS-012 decision guard evaluator. Inputs are trusted facts from one snapshot."""
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator

from reference import integer, strict_json

ROOT = Path(__file__).resolve().parent.parent
# Unicode White_Space, excluding additional control characters stripped by Python.
SPACE = ("\t\n\v\f\r \u0085\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005"
         "\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000")


def decide(facts):
    amount, remaining = integer(facts["amount"]), integer(facts["remaining"])
    rereview = facts["command"] == "rereview"
    # Schema excludes conflict types that cannot apply to this command.
    if (facts.get("inactive") or facts.get("mfa_missing")
            or not {"admin", "reviewer"}.intersection(facts["roles"])
            or ("recovery_age_ms" in facts and facts["recovery_age_ms"] < 72 * 3600000)
            or facts.get("conflicts") or facts.get("resetter_conflicts")):
        return {"result": "forbidden"}

    rationale = facts.get("rationale", "ok")
    if not rationale.strip(SPACE) or len(rationale) > 2000:
        return {"result": "validation-failed"}
    waived = facts.get("response_due_ms", 0) > 0 and not facts.get("responded", False)
    if waived:
        if "waive_reason" not in facts:
            return {"result": "invalid-transaction-state"}
        if not 1 <= len(facts["waive_reason"].strip(SPACE)) <= 500:
            return {"result": "validation-failed"}

    outcome = facts["outcome"]
    if outcome == ("confirmed" if rereview else "dismissed") and amount == 0:
        reversal = 0
    elif outcome == "upheld" and amount in (0, remaining):
        if remaining == 0:
            return {"result": "invalid-transaction-state"}
        reversal = remaining
    elif outcome == "partially_upheld" and 0 < amount <= remaining:
        reversal = amount
    else:
        return {"result": "validation-failed"}
    if reversal and rereview and (facts.get("network_inactive") or facts.get("competing_dispute")):
        return {"result": "invalid-transaction-state"}
    return {"result": "allowed", "reversal": str(reversal), "waived": waived}


class DisputeTests(unittest.TestCase):
    def test_decisions(self):
        schema = strict_json((ROOT / "dispute-vector.schema.json").read_bytes())
        Draft202012Validator.check_schema(schema)
        data = strict_json((ROOT / "dispute-vectors.json").read_bytes())
        Draft202012Validator(schema).validate(data)
        cases = data["vectors"]
        self.assertEqual(len(cases), len({v["id"] for v in cases}))
        for case in cases:
            with self.subTest(case=case["id"]):
                self.assertEqual(decide(case["input"]), case["expected"])

    def test_scalar_limits(self):
        base = dict(command="resolve", roles=["reviewer"], amount="0", remaining="1",
                    outcome="dismissed", response_due_ms=1, waive_reason="  " + "é" * 500)
        self.assertEqual(decide(dict(base, rationale="\U0001f7e6" * 2000))["result"], "allowed")
        self.assertEqual(decide(dict(base, rationale=" " + "é" * 2000))["result"], "validation-failed")
        self.assertEqual(decide(dict(base, waive_reason="é" * 501))["result"], "validation-failed")


if __name__ == "__main__":
    unittest.main()
