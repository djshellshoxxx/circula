"""Check the fixtures used by the SQLite settlement adapter."""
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

    def test_settlement_compatibility(self):
        schema = strict_json((ROOT / "settlement-compatibility-vector.schema.json").read_bytes())
        data = strict_json((ROOT / "settlement-compatibility-vectors.json").read_bytes())
        Draft202012Validator.check_schema(schema)
        validator = Draft202012Validator(schema)
        validator.validate(data)
        self.assertFalse(validator.is_valid(dict(data, source_schema=24)))
        self.assertFalse(validator.is_valid(dict(data, legacy_amount_minor="060")))
        self.assertFalse(validator.is_valid(dict(data, forward_amount_minor=40)))

        self.assertLessEqual(data["proposal_tick_ms"], data["legacy_accept_tick_ms"])
        self.assertLess(data["legacy_accept_tick_ms"], data["forward_accept_tick_ms"])
        self.assertLess(data["forward_accept_tick_ms"], data["proposal_expires_tick_ms"])
        self.assertLess(data["forward_accept_tick_ms"] - data["legacy_accept_tick_ms"],
                        data["retry_lifetime_ms"])
        legacy = int(data["legacy_amount_minor"])
        forward = int(data["forward_amount_minor"])
        self.assertLessEqual(legacy + forward, int(data["default_credit_limit_minor"]))

        # The pre-0024 debit survives without reconstructed evidence. The new
        # debit consumes the remaining reservation and has its own witness.
        for name, seq, paid, reserved in (("migrated", 1, legacy, forward),
                                          ("settled", 2, legacy + forward, 0)):
            with self.subTest(projection=name):
                self.assertEqual(data[name], {
                    "ledger_seq": seq,
                    "posted_status": "completed",
                    "payer_balance_minor": str(-paid),
                    "payee_balance_minor": str(paid),
                    "payer_reserved_minor": str(reserved),
                    "entries": 2 * seq,
                    "legacy_unverified_debits": 1,
                    "witnessed_debits": seq - 1,
                })
