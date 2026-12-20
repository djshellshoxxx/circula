"""CPS-014 authorization and data selection from trusted snapshot facts."""
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator

from reference import strict_json

ROOT = Path(__file__).resolve().parent.parent
SCOPES = {"mine", "members", "ledger", "audit", "full"}


def authorize(scope, facts):
    actor = facts["actor"]
    if actor != "system" and not facts["read"]:
        return "forbidden"
    if not facts["network_visible"] or actor == "nonmember":
        return "not-found"
    if actor == "anonymous":
        return "unauthenticated"
    if scope == "mine":
        if actor not in {"active", "suspended", "departed"} or facts["erased"]:
            return "forbidden"
    elif actor != "system":
        if actor != "active" or not facts["admin"] or facts["mfa_missing"]:
            return "forbidden"
        if scope in {"audit", "full"} and facts["report_conflict"]:
            return "forbidden"
    return "allowed"


def evaluate(request):
    scope = request["scope"]
    create = request["operation"] == "create"
    facts = request["facts"]
    result = dict(result="validation-failed", audited=False, projection="none")
    if scope not in SCOPES or (create and request["format"] not in {"csv", "json"}):
        return result
    result["result"] = authorize(scope, facts)
    if not create or result["result"] != "allowed":
        return result

    system = facts["actor"] == "system"
    limit = request.get("hour_limit", 0)
    if not system and limit and request.get("prior_exports", 0) >= limit:
        result["result"] = "rate-limited"
        return result
    result["audited"] = True
    snapshot = request.get("snapshot", facts)
    if system != (snapshot["actor"] == "system"):
        raise ValueError("a snapshot cannot change the principal")
    result["result"] = authorize(scope, snapshot)
    if result["result"] == "allowed":
        result["projection"] = {
            "mine": "mine",
            "full": "operator-full" if system else "exclude-viewer-signals",
        }.get(scope, "network")
    return result


class ExportTests(unittest.TestCase):
    def test_authorization(self):
        schema = strict_json((ROOT / "export-vector.schema.json").read_bytes())
        Draft202012Validator.check_schema(schema)
        data = strict_json((ROOT / "export-vectors.json").read_bytes())
        Draft202012Validator(schema).validate(data)
        cases = data["vectors"]
        self.assertEqual(len(cases), len({case["id"] for case in cases}))
        for case in cases:
            with self.subTest(case=case["id"]):
                self.assertEqual(evaluate(case["input"]), case["expected"])


if __name__ == "__main__":
    unittest.main()
