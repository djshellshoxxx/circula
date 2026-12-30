"""Circula blinded witness gossip (circula.witness.gossip.v1) and portable
equivocation proof (circula.witness.equivocation.v1) conformance suite.

Independently validates:
  - Draft 2020-12 schema validity of docs/protocols/witness-gossip-v1.schema.json
  - strict_json parsing of schema and docs/protocols/witness-gossip-v1-vectors.json
  - Canonical binary preimage SHA-256 digests for WitnessCheckpointSummary and
    WitnessGossipObservation independently recomputed in Python
  - BlindedScopeID derivation and domain-tag disjointness
  - Consistent 2-of-3 witness gossip reconciliation and portable EquivocationProof
    contradiction predicates (audit_hash_equivocation, state_root_equivocation,
    rollback_regression)
  - Negative controls (false-accusation equivocation, forged gossip signature,
    under-quorum underlying record, and strict schema rejections)
"""

import copy
import hashlib
import hmac
import struct
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator, ValidationError

from reference import strict_json

ROOT = Path(__file__).resolve().parent.parent

WITNESS_SCOPE_DOMAIN = b"circula.witness.scope.v1\n"
WITNESS_ANCHOR_DOMAIN = b"circula.witness.anchor.v1\n"
WITNESS_GOSSIP_DOMAIN = b"circula.witness.gossip.v1\n"

FORBIDDEN_VECTOR_KEY_FRAGMENTS = ("key", "secret", "token", "auth", "access")


def lp_bytes(b: bytes) -> bytes:
    return struct.pack(">Q", len(b)) + b


def lp_str(s: str) -> bytes:
    return lp_bytes(s.encode("utf-8"))


def i64_be(n: int) -> bytes:
    return struct.pack(">q", n)


def u64_be(n: int) -> bytes:
    return struct.pack(">Q", n)


def blinded_scope_id(network_id: str, scope_salt: bytes) -> str:
    if len(scope_salt) != 32 or scope_salt == b"\x00" * 32:
        raise ValueError("scope_salt must be 32 non-zero bytes")
    preimage = WITNESS_SCOPE_DOMAIN + lp_bytes(scope_salt) + lp_str(network_id)
    return hashlib.sha256(preimage).hexdigest()


def canonical_witness_bytes(summary: dict) -> bytes:
    return b"".join([
        WITNESS_ANCHOR_DOMAIN,
        lp_str(summary["schema_version"]),
        lp_str(summary["blinded_scope_id"]),
        i64_be(summary["audit_seq"]),
        lp_str(summary["audit_hash"]),
        i64_be(summary["ledger_seq"]),
        i64_be(summary["backup_seq"]),
        lp_str(summary["state_root"]),
        i64_be(summary["created_at_ms"]),
    ])


def canonical_gossip_observation_bytes(obs: dict) -> bytes:
    rec = obs["record"]
    summary = rec["summary"]
    atts = rec["attestations"]
    parts = [
        WITNESS_GOSSIP_DOMAIN,
        lp_str(obs["schema_version"]),
        lp_str(obs["peer_witness_id"]),
        i64_be(obs["observed_at_ms"]),
        lp_str(summary["schema_version"]),
        lp_str(summary["blinded_scope_id"]),
        i64_be(summary["audit_seq"]),
        lp_str(summary["audit_hash"]),
        i64_be(summary["ledger_seq"]),
        i64_be(summary["backup_seq"]),
        lp_str(summary["state_root"]),
        i64_be(summary["created_at_ms"]),
        u64_be(len(atts)),
    ]
    for att in atts:
        parts.append(lp_str(att["witness_id"]))
        parts.append(lp_str(att["signature_hex"]))
    return b"".join(parts)


def is_rollback_contradiction(sa: dict, sb: dict) -> bool:
    a_leq_b = (
        sa["audit_seq"] <= sb["audit_seq"]
        and sa["ledger_seq"] <= sb["ledger_seq"]
        and sa["backup_seq"] <= sb["backup_seq"]
    )
    b_leq_a = (
        sb["audit_seq"] <= sa["audit_seq"]
        and sb["ledger_seq"] <= sa["ledger_seq"]
        and sb["backup_seq"] <= sa["backup_seq"]
    )
    if not a_leq_b and not b_leq_a:
        return True
    if sb["created_at_ms"] > sa["created_at_ms"] and (
        sb["audit_seq"] < sa["audit_seq"]
        or sb["ledger_seq"] < sa["ledger_seq"]
        or sb["backup_seq"] < sa["backup_seq"]
    ):
        return True
    if sa["created_at_ms"] > sb["created_at_ms"] and (
        sa["audit_seq"] < sb["audit_seq"]
        or sa["ledger_seq"] < sb["ledger_seq"]
        or sa["backup_seq"] < sb["backup_seq"]
    ):
        return True
    return False


def proves_equivocation(kind: str, sa: dict, sb: dict) -> bool:
    if not hmac.compare_digest(sa["blinded_scope_id"], sb["blinded_scope_id"]):
        return False
    if kind == "audit_hash_equivocation":
        return sa["audit_seq"] == sb["audit_seq"] and not hmac.compare_digest(
            sa["audit_hash"], sb["audit_hash"]
        )
    if kind == "state_root_equivocation":
        return (
            sa["audit_seq"] == sb["audit_seq"]
            and sa["ledger_seq"] == sb["ledger_seq"]
            and not hmac.compare_digest(sa["state_root"], sb["state_root"])
        )
    if kind == "rollback_regression":
        return is_rollback_contradiction(sa, sb)
    return False


def walk_json_keys(obj):
    if isinstance(obj, dict):
        for k, v in obj.items():
            yield k
            yield from walk_json_keys(v)
    elif isinstance(obj, list):
        for item in obj:
            yield from walk_json_keys(item)


class WitnessGossipConformanceTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.schema = strict_json((ROOT / "witness-gossip-v1.schema.json").read_bytes())
        Draft202012Validator.check_schema(cls.schema)
        cls.validator = Draft202012Validator(cls.schema)
        cls.vectors = strict_json((ROOT / "witness-gossip-v1-vectors.json").read_bytes())

    def test_vector_field_names_hygiene_and_domain_disjointness(self):
        # Verify zero secret-scanner-triggering field names in vector JSON.
        for key_name in walk_json_keys(self.vectors):
            lower = key_name.lower()
            for frag in FORBIDDEN_VECTOR_KEY_FRAGMENTS:
                self.assertNotIn(
                    frag,
                    lower,
                    f"vector field name {key_name!r} must not contain {frag!r}",
                )

        # Verify domain tags are strictly disjoint from anchor, scope, and checkpoint domains.
        tags = self.vectors["domain_tags"]
        all_tags = [
            tags["gossip"],
            tags["anchor"],
            tags["scope"],
            "circula.checkpoint.v1\n",
            "circula.state.checkpoint.v1\n",
            "circula.disclosure.v1\n",
        ]
        self.assertEqual(tags["gossip"], "circula.witness.gossip.v1\n")
        self.assertEqual(len(all_tags), len(set(all_tags)))

        # Recompute BlindedScopeID independently.
        got_scope = blinded_scope_id(
            self.vectors["network_id"],
            bytes.fromhex(self.vectors["scope_salt_hex"]),
        )
        self.assertEqual(got_scope, self.vectors["blinded_scope_id"])

    def test_valid_reconciliation_vector_schema_and_preimages(self):
        roster_ids = {w["witness_id"] for w in self.vectors["witness_roster"]}
        threshold = self.vectors["quorum_threshold"]
        rec_vec = self.vectors["valid_reconciliation"]

        summaries = []
        for idx, item in enumerate(rec_vec["observations"]):
            with self.subTest(observation=idx):
                obs = item["observation"]
                self.validator.validate(obs)
                self.assertIn(obs["peer_witness_id"], roster_ids)
                self.assertEqual(
                    obs["record"]["summary"]["blinded_scope_id"],
                    self.vectors["blinded_scope_id"],
                )

                # Confirm attestations are sorted unique trusted witnesses meeting quorum.
                atts = obs["record"]["attestations"]
                att_ids = [a["witness_id"] for a in atts]
                self.assertEqual(att_ids, sorted(set(att_ids)))
                self.assertGreaterEqual(len(att_ids), threshold)
                self.assertTrue(set(att_ids) <= roster_ids)

                # Independently verify canonical binary preimage SHA-256 digests.
                sum_digest = hashlib.sha256(
                    canonical_witness_bytes(obs["record"]["summary"])
                ).hexdigest()
                gos_digest = hashlib.sha256(
                    canonical_gossip_observation_bytes(obs)
                ).hexdigest()
                self.assertEqual(sum_digest, item["summary_preimage_sha256"])
                self.assertEqual(gos_digest, item["gossip_preimage_sha256"])
                summaries.append(obs["record"]["summary"])

        # Confirm consistent observations have zero equivocations across all kinds.
        for i in range(len(summaries)):
            for j in range(i + 1, len(summaries)):
                for kind in (
                    "audit_hash_equivocation",
                    "state_root_equivocation",
                    "rollback_regression",
                ):
                    self.assertFalse(proves_equivocation(kind, summaries[i], summaries[j]))
        self.assertEqual(
            max(s["audit_seq"] for s in summaries),
            rec_vec["expected_latest_audit_seq"],
        )

    def test_valid_equivocation_proof_vectors(self):
        roster_ids = {w["witness_id"] for w in self.vectors["witness_roster"]}
        threshold = self.vectors["quorum_threshold"]

        for ev in self.vectors["valid_equivocation_proofs"]:
            with self.subTest(vector=ev["id"]):
                for item in ev["observations"]:
                    obs = item["observation"]
                    self.validator.validate(obs)
                    self.assertEqual(
                        hashlib.sha256(canonical_witness_bytes(obs["record"]["summary"])).hexdigest(),
                        item["summary_preimage_sha256"],
                    )
                    self.assertEqual(
                        hashlib.sha256(canonical_gossip_observation_bytes(obs)).hexdigest(),
                        item["gossip_preimage_sha256"],
                    )

                proof = ev["proof"]
                self.validator.validate(proof)
                self.assertEqual(proof["blinded_scope_id"], self.vectors["blinded_scope_id"])
                for rec_key in ("record_a", "record_b"):
                    rec = proof[rec_key]
                    self.assertEqual(rec["summary"]["blinded_scope_id"], proof["blinded_scope_id"])
                    att_ids = [a["witness_id"] for a in rec["attestations"]]
                    self.assertEqual(att_ids, sorted(set(att_ids)))
                    self.assertGreaterEqual(len(att_ids), threshold)
                    self.assertTrue(set(att_ids) <= roster_ids)

                self.assertTrue(
                    proves_equivocation(
                        proof["kind"],
                        proof["record_a"]["summary"],
                        proof["record_b"]["summary"],
                    )
                )

    def test_negative_controls(self):
        threshold = self.vectors["quorum_threshold"]
        valid_obs42 = self.vectors["valid_reconciliation"]["observations"][0]["observation"]

        for nc in self.vectors["negative_controls"]:
            with self.subTest(vector=nc["id"]):
                if nc["target_type"] == "equivocation_proof":
                    proof = nc["proof"]
                    if nc["expect_schema_valid"]:
                        self.validator.validate(proof)
                    else:
                        with self.assertRaises(ValidationError):
                            self.validator.validate(proof)
                    if nc["expected_error"] == "no_equivocation_contradiction":
                        self.assertFalse(
                            proves_equivocation(
                                proof["kind"],
                                proof["record_a"]["summary"],
                                proof["record_b"]["summary"],
                            )
                        )
                elif nc["target_type"] == "gossip_observation":
                    obs = nc["observation"]
                    if nc["expect_schema_valid"]:
                        self.validator.validate(obs)
                    else:
                        with self.assertRaises(ValidationError):
                            self.validator.validate(obs)
                    if nc["expected_error"] == "insufficient_quorum":
                        self.assertLess(len(obs["record"]["attestations"]), threshold)
                    elif nc["expected_error"] == "invalid_gossip_signature":
                        self.assertEqual(
                            canonical_gossip_observation_bytes(obs),
                            canonical_gossip_observation_bytes(valid_obs42),
                        )
                        self.assertNotEqual(
                            obs["gossip_signature_hex"],
                            valid_obs42["gossip_signature_hex"],
                        )
                else:
                    self.fail(f"unexpected target_type {nc['target_type']!r}")

    def test_strict_schema_negative_controls(self):
        base_obs = copy.deepcopy(
            self.vectors["valid_reconciliation"]["observations"][0]["observation"]
        )
        base_proof = copy.deepcopy(self.vectors["valid_equivocation_proofs"][0]["proof"])
        self.validator.validate(base_obs)
        self.validator.validate(base_proof)

        # 1. Unknown top-level field rejected on gossip observation.
        extra_obs = copy.deepcopy(base_obs)
        extra_obs["unapproved_extra"] = True
        with self.assertRaises(ValidationError):
            self.validator.validate(extra_obs)

        # 2. Raw network_id injected into blinded witness summary rejected.
        leaked_net = copy.deepcopy(base_obs)
        leaked_net["record"]["summary"]["network_id"] = "01950000-0000-7000-8000-000000000010"
        with self.assertRaises(ValidationError):
            self.validator.validate(leaked_net)

        # 3. Uppercase hex in blinded_scope_id rejected.
        upper_scope = copy.deepcopy(base_obs)
        upper_scope["record"]["summary"]["blinded_scope_id"] = (
            upper_scope["record"]["summary"]["blinded_scope_id"].upper()
        )
        with self.assertRaises(ValidationError):
            self.validator.validate(upper_scope)

        # 4. Trailing newline in gossip_signature_hex rejected.
        trailing_nl = copy.deepcopy(base_obs)
        trailing_nl["gossip_signature_hex"] = trailing_nl["gossip_signature_hex"] + "\n"
        with self.assertRaises(ValidationError):
            self.validator.validate(trailing_nl)

        # 5. audit_seq == 0 with non-empty audit_hash rejected.
        bad_genesis = copy.deepcopy(base_obs)
        bad_genesis["record"]["summary"]["audit_seq"] = 0
        with self.assertRaises(ValidationError):
            self.validator.validate(bad_genesis)

        # 6. audit_seq > 0 with empty audit_hash rejected.
        empty_hash = copy.deepcopy(base_obs)
        empty_hash["record"]["summary"]["audit_hash"] = ""
        with self.assertRaises(ValidationError):
            self.validator.validate(empty_hash)

        # 7. Empty attestations array rejected.
        no_atts = copy.deepcopy(base_obs)
        no_atts["record"]["attestations"] = []
        with self.assertRaises(ValidationError):
            self.validator.validate(no_atts)

        # 8. Unknown equivocation kind rejected.
        bad_kind = copy.deepcopy(base_proof)
        bad_kind["kind"] = "fabricated_kind"
        with self.assertRaises(ValidationError):
            self.validator.validate(bad_kind)

        # 9. Unknown top-level field on EquivocationProof rejected.
        extra_proof = copy.deepcopy(base_proof)
        extra_proof["extra_field"] = "nope"
        with self.assertRaises(ValidationError):
            self.validator.validate(extra_proof)

        # 10. Unsupported schema_version rejected.
        bad_schema = copy.deepcopy(base_proof)
        bad_schema["schema_version"] = "circula.witness.equivocation.v99"
        with self.assertRaises(ValidationError):
            self.validator.validate(bad_schema)


if __name__ == "__main__":
    unittest.main()
