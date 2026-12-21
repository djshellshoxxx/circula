"""CPS-002 sections 6 and 7.1, serialized service-layer acceptance traces."""
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator

from reference import strict_json

ROOT = Path(__file__).resolve().parent.parent
TTL_MS = 7 * 24 * 60 * 60 * 1000


def accept(case, step, posted, records):
    """Each committed trade represents both 60-unit legs and its coupled events."""
    actor, tx, key, now = (step[k] for k in ("actor", "tx", "key", "now_ms"))
    guard = step.get("guard")
    # Write authorization precedes even an exact service replay.
    if guard == "frozen":
        return "network-frozen"
    if guard == "inactive-actor":
        return "forbidden"
    if not key:
        return "idempotency-key-required"
    if len(key.encode("utf-8")) > 255:
        return "validation-failed"
    # Fixed network and operation. TxID is the only fingerprinted field of TxRef.
    scope = (actor, key)
    if scope in records:
        original, expiry = records[scope]
        if now < expiry:
            return "replayed" if original == tx else "idempotency-key-reused"

    if tx == "missing" or actor == "C":
        return "not-found"
    if actor == case["proposer"]:
        return "forbidden"
    if tx in posted or guard == "suspended" or now >= case["expires_ms"]:
        return "invalid-transaction-state"
    if guard == "inactive-counterparty":
        return "counterparty-not-active"
    if guard == "payer-blocked":
        return "forbidden"
    if 60 * (len(posted) + 1) > int(case["limit"]):
        return "insufficient-available-credit"
    if guard == "audit-failure":
        return "rolled-back"
    posted.append(tx)
    records[scope] = (tx, now + TTL_MS)
    return "posted"


class AcceptanceTests(unittest.TestCase):
    def test_traces(self):
        schema = strict_json((ROOT / "acceptance-vector.schema.json").read_bytes())
        Draft202012Validator.check_schema(schema)
        data = strict_json((ROOT / "acceptance-vectors.json").read_bytes())
        Draft202012Validator(schema).validate(data)
        cases = data["scenarios"]
        self.assertEqual(len(cases), len({case["id"] for case in cases}))
        for case in cases:
            with self.subTest(scenario=case["id"]):
                posted, records, now = [], {}, 0
                for i, step in enumerate(case["steps"]):
                    self.assertGreaterEqual(step["now_ms"], now)
                    now = step["now_ms"]
                    before = posted.copy(), records.copy()
                    result = accept(case, step, posted, records)
                    self.assertEqual(result, step["expected"], f"step {i}")
                    if result != "posted":
                        self.assertEqual((posted, records), before)
                self.assertEqual(posted, case["posted"])

    def test_key_length_is_utf8_bytes(self):
        case = {"proposer": "A", "limit": "120", "expires_ms": 100}
        step = {"actor": "B", "now_ms": 1, "tx": "T"}
        for n, expected in [(127, "posted"), (128, "validation-failed")]:
            step["key"] = "x" + "é" * n
            self.assertEqual(accept(case, step, [], {}), expected)


if __name__ == "__main__":
    unittest.main()
