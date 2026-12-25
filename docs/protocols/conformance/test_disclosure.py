"""Circula selective disclosure (circula.disclosure.v1) and blinded witness conformance suite.

Independently validates docs/protocols/disclosure-bundle.schema.json (Draft 2020-12),
strict JSON parsing of docs/protocols/disclosure-vectors.json, salted field commitments,
RFC 6962-style SHA-256 Merkle roots and inclusion proofs, audience-scoped pairwise
pseudonyms, blinded witness scope IDs, canonical binary signing preimages, fail-closed
authorization policy decisions, and negative controls.
"""

import copy
import hashlib
import hmac
import re
import struct
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator, ValidationError

from reference import strict_json

ROOT = Path(__file__).resolve().parent.parent

PROTOCOL_V1 = "circula.disclosure.v1"
FIELD_COMMIT_DOMAIN = b"circula.field.commit.v1\n"
LEAF_DOMAIN = b"circula.disclosure.leaf.v1\n"
PSEUDONYM_DOMAIN = b"circula.pseudonym.v1\n"
BUNDLE_DOMAIN = b"circula.disclosure.v1\n"
WITNESS_SCOPE_DOMAIN = b"circula.witness.scope.v1\n"
WITNESS_ANCHOR_DOMAIN = b"circula.witness.anchor.v1\n"

FORBIDDEN_FIELDS = frozenset({
    "password_hash",
    "mfa_secret",
    "recovery_code",
    "session_token",
    "api_token",
    "email",
    "phone",
    "ip_address",
    "request_id",
    "idem_ref",
    "activity_signals",
    "raw_person_id",
})

PURPOSE_ALLOWLISTS = {
    "balance_attestation": frozenset({
        "pseudonym", "balance", "effective_limit", "ledger_seq", "as_of_ms",
    }),
    "single_trade_proof": frozenset({
        "trade_ref", "pseudonym", "counterparty_pseudonym", "amount",
        "unit_code", "status", "ledger_seq", "completed_at_ms",
    }),
    "audit_inclusion_proof": frozenset({
        "audit_seq", "audit_hash", "prev_hash", "action",
        "target_type", "occurred_at_ms", "subject_pseudonym",
    }),
    "conservation_proof": frozenset({
        "network_commitment_id", "ledger_seq", "account_count", "entry_count",
        "net_sum_zero", "limits_verified", "audit_chain_verified", "as_of_ms",
    }),
    "authorized_compliance_minimal": frozenset({
        "pseudonym", "trade_ref", "amount", "unit_code", "status",
        "ledger_seq", "completed_at_ms", "audit_seq", "audit_hash",
        "action", "occurred_at_ms", "balance", "effective_limit",
    }),
}

NONCE_RE = re.compile(r"^[A-Za-z0-9._~+/-]{16,128}$(?![\s\S])")
FIELD_NAME_RE = re.compile(r"^[a-z][a-z0-9_]{0,63}$(?![\s\S])")


def lp_bytes(b: bytes) -> bytes:
    return struct.pack(">Q", len(b)) + b


def lp_str(s: str) -> bytes:
    return lp_bytes(s.encode("utf-8"))


def i64_be(n: int) -> bytes:
    return struct.pack(">q", n)


def has_control_chars(s: str) -> bool:
    return any(ord(c) < 0x20 or ord(c) == 0x7F for c in s)


def commit_field(field_name: str, value: str, salt: bytes) -> bytes:
    if len(salt) != 32 or salt == b"\x00" * 32:
        raise ValueError("salt must be 32 non-zero bytes")
    preimage = FIELD_COMMIT_DOMAIN + lp_str(field_name) + lp_str(value) + lp_bytes(salt)
    return hashlib.sha256(preimage).digest()


def derive_scoped_pseudonym(scope_key: bytes, network_id: str, audience: str, subject_id: str) -> str:
    if len(scope_key) < 32 or scope_key == b"\x00" * len(scope_key):
        raise ValueError("invalid scope_key")
    msg = PSEUDONYM_DOMAIN + lp_str(network_id) + lp_str(audience) + lp_str(subject_id)
    return hmac.new(scope_key, msg, hashlib.sha256).hexdigest()


def blinded_scope_id(network_id: str, scope_salt: bytes) -> str:
    if len(scope_salt) != 32 or scope_salt == b"\x00" * 32:
        raise ValueError("invalid scope_salt")
    preimage = WITNESS_SCOPE_DOMAIN + lp_bytes(scope_salt) + lp_str(network_id)
    return hashlib.sha256(preimage).hexdigest()


def merkle_leaf_hash(commit_bytes: bytes) -> bytes:
    return hashlib.sha256(b"\x00" + LEAF_DOMAIN + commit_bytes).digest()


def merkle_node_hash(left: bytes, right: bytes) -> bytes:
    return hashlib.sha256(b"\x01" + left + right).digest()


def largest_pow2_lt(n: int) -> int:
    return 1 << ((n - 1).bit_length() - 1)


def merkle_tree_hash(leaf_hashes: list[bytes]) -> bytes:
    n = len(leaf_hashes)
    if n == 1:
        return leaf_hashes[0]
    k = largest_pow2_lt(n)
    return merkle_node_hash(merkle_tree_hash(leaf_hashes[:k]), merkle_tree_hash(leaf_hashes[k:]))


def verify_merkle_path(leaf_hash: bytes, m: int, n: int, path: list[bytes]) -> bytes:
    if n == 1:
        if m != 0 or path:
            raise ValueError("unexpected audit_path length")
        return leaf_hash
    if not path:
        raise ValueError("truncated audit_path")
    k = largest_pow2_lt(n)
    sibling = path[-1]
    rest = path[:-1]
    if m < k:
        left = verify_merkle_path(leaf_hash, m, k, rest)
        return merkle_node_hash(left, sibling)
    right = verify_merkle_path(leaf_hash, m - k, n - k, rest)
    return merkle_node_hash(sibling, right)


def canonical_bundle_signing_bytes(bundle: dict) -> bytes:
    ctx = bundle["public_context"]
    parts = [
        BUNDLE_DOMAIN,
        lp_str(bundle["protocol_version"]),
        lp_str(bundle["network_commitment_id"]),
        lp_str(bundle["purpose"]),
        lp_str(bundle["audience"]),
        i64_be(bundle["issued_at_ms"]),
        i64_be(bundle["expires_at_ms"]),
        lp_str(bundle["nonce"]),
        lp_str(ctx["protocol_version"]),
        lp_str(ctx["network_commitment_id"]),
        i64_be(ctx["ledger_seq"]),
        i64_be(ctx["audit_seq"]),
        lp_str(ctx["audit_hash"]),
        lp_str(ctx["state_root"]),
        b"\x01" if ctx["conservation_verified"] else b"\x00",
        lp_str(bundle["fields_root"]),
        struct.pack(">Q", len(bundle["disclosed_fields"])),
    ]
    for f in bundle["disclosed_fields"]:
        parts.append(lp_str(f["name"]))
        parts.append(lp_str(f["commitment"]))
    return b"".join(parts)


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


def verify_bundle_semantics(bundle: dict, expected_audience: str, expected_net_commit: str, now_ms: int) -> str | None:
    """Return None if bundle passes non-Ed25519 semantic & Merkle checks, else an error tag."""
    if bundle["network_commitment_id"] != expected_net_commit:
        return "network_commitment_mismatch"
    if bundle["public_context"]["network_commitment_id"] != bundle["network_commitment_id"]:
        return "network_commitment_mismatch"
    if bundle["audience"] != expected_audience:
        return "audience_mismatch"
    if now_ms < bundle["issued_at_ms"]:
        return "bundle_not_yet_valid"
    if now_ms > bundle["expires_at_ms"]:
        return "bundle_expired"

    purpose = bundle["purpose"]
    allow = PURPOSE_ALLOWLISTS.get(purpose)
    if allow is None:
        return "invalid_purpose"

    fields = bundle["disclosed_fields"]
    names = [f["name"] for f in fields]
    if names != sorted(set(names)):
        return "unsorted_or_duplicate_fields"

    expected_total = fields[0]["proof"]["total_leaves"]
    prev_leaf_idx = -1
    root_bytes = bytes.fromhex(bundle["fields_root"])
    for f in fields:
        name = f["name"]
        if name.strip().lower() in FORBIDDEN_FIELDS:
            return "forbidden_field"
        if name not in allow:
            return "field_not_allowlisted"
        salt = bytes.fromhex(f["salt_hex"])
        recomputed = commit_field(name, f["value"], salt)
        commit_bytes = bytes.fromhex(f["commitment"])
        if not hmac.compare_digest(recomputed, commit_bytes):
            return "commitment_mismatch"
        proof = f["proof"]
        if proof["total_leaves"] != expected_total or proof["leaf_index"] <= prev_leaf_idx:
            return "invalid_inclusion_proof"
        prev_leaf_idx = proof["leaf_index"]
        path_bytes = [bytes.fromhex(h) for h in proof["audit_path"]]
        computed_root = verify_merkle_path(
            merkle_leaf_hash(commit_bytes),
            proof["leaf_index"],
            proof["total_leaves"],
            path_bytes,
        )
        if not hmac.compare_digest(computed_root, root_bytes):
            return "invalid_inclusion_proof"
    return None


def authorize_disclosure(req: dict) -> dict:
    """Independent Python reference evaluator for AuthorizeDisclosure."""
    purpose = req["purpose"]

    def deny(code: str) -> dict:
        return {
            "allowed": False,
            "denial_code": code,
            "purpose": purpose,
            "dual_control_met": False,
        }

    if not req["authenticated"] or req["actor_role"] in ("", "anonymous"):
        return deny("denied_unauthenticated")
    if req["actor_is_break_glass"]:
        return deny("denied_break_glass")
    if purpose not in PURPOSE_ALLOWLISTS:
        return deny("denied_purpose_mismatch")
    if not req["network_id"] or has_control_chars(req["network_id"]):
        return deny("denied_unauthorized_scope")
    if not req["audience"] or len(req["audience"]) > 256 or has_control_chars(req["audience"]):
        return deny("denied_unauthorized_scope")
    if not req["actor_network_id"] or not hmac.compare_digest(req["actor_network_id"], req["network_id"]):
        return deny("denied_unauthorized_scope")
    if req["actor_must_change_password"]:
        return deny("denied_unauthorized_scope")

    issued, expires, now = req["issued_at_ms"], req["expires_at_ms"], req["now_ms"]
    if issued <= 0 or expires <= issued or now <= 0 or now < issued or now > expires:
        return deny("denied_invalid_window")
    if not NONCE_RE.fullmatch(req["nonce"]):
        return deny("denied_invalid_window")
    if req["actor_status"] not in ("active", "departed"):
        return deny("denied_unauthorized_scope")

    member_roles = {"member", "network_administrator", "dispute_reviewer"}
    dual_control_met = False

    if purpose in ("balance_attestation", "single_trade_proof", "audit_inclusion_proof"):
        if req["actor_role"] not in member_roles:
            return deny("denied_unauthorized_scope")
        if not req["actor_member_id"] or not req["subject_member_id"]:
            return deny("denied_unauthorized_scope")
        if not hmac.compare_digest(req["actor_member_id"], req["subject_member_id"]):
            return deny("denied_unauthorized_scope")
        if not req["subject_consent"]:
            return deny("denied_consent_required")
    elif purpose == "conservation_proof":
        if req["actor_role"] not in member_roles or req["actor_status"] != "active" or not req["actor_member_id"]:
            return deny("denied_unauthorized_scope")
    elif purpose == "authorized_compliance_minimal":
        if req["actor_role"] != "network_administrator" or req["actor_status"] != "active" or not req["actor_member_id"]:
            return deny("denied_unauthorized_scope")
        if not req["mfa_compliant"]:
            return deny("denied_mfa_required")
        if req["conflict_with_subject"]:
            return deny("denied_conflict_of_interest")
        if req["subject_member_id"] and hmac.compare_digest(req["actor_member_id"], req["subject_member_id"]):
            return deny("denied_conflict_of_interest")
        reason = req["reason"].strip()
        if not reason or len(reason) > 500 or has_control_chars(req["reason"]):
            return deny("denied_unauthorized_scope")
        if req["multi_admin_network"]:
            sec = req["secondary_approver_id"]
            if (
                not sec
                or has_control_chars(sec)
                or hmac.compare_digest(sec, req["actor_member_id"])
                or (req["subject_member_id"] and hmac.compare_digest(sec, req["subject_member_id"]))
                or not req["secondary_approver_tenured"]
            ):
                return deny("denied_dual_approval_required")
            dual_control_met = True

    requested = req["requested_fields"]
    if not requested or len(requested) > 1024:
        return deny("denied_purpose_mismatch")
    allow = PURPOSE_ALLOWLISTS[purpose]
    allowed_fields = set()
    for field in requested:
        if field.strip().lower() in FORBIDDEN_FIELDS:
            return deny("denied_forbidden_field")
        if not FIELD_NAME_RE.fullmatch(field) or field not in allow:
            return deny("denied_purpose_mismatch")
        allowed_fields.add(field)

    return {
        "allowed": True,
        "purpose": purpose,
        "allowed_fields": sorted(allowed_fields),
        "dual_control_met": dual_control_met,
    }


class DisclosureConformanceTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.schema = strict_json((ROOT / "disclosure-bundle.schema.json").read_bytes())
        Draft202012Validator.check_schema(cls.schema)
        cls.validator = Draft202012Validator(cls.schema)
        cls.vectors = strict_json((ROOT / "disclosure-vectors.json").read_bytes())

    def test_schema_strict_negative_controls(self):
        base = copy.deepcopy(self.vectors["valid_bundles"][0]["bundle"])
        self.validator.validate(base)

        # Unknown top-level property rejected (additionalProperties: false).
        extra = copy.deepcopy(base)
        extra["extra_unapproved_field"] = "nope"
        with self.assertRaises(ValidationError):
            self.validator.validate(extra)

        # Uppercase hex digest rejected.
        upper = copy.deepcopy(base)
        upper["fields_root"] = upper["fields_root"].upper()
        with self.assertRaises(ValidationError):
            self.validator.validate(upper)

        # Trailing newline in digest rejected by $(?![\s\S]).
        trailing_nl = copy.deepcopy(base)
        trailing_nl["fields_root"] = trailing_nl["fields_root"] + "\n"
        with self.assertRaises(ValidationError):
            self.validator.validate(trailing_nl)

        # Short nonce (< 16 chars) rejected.
        short_nonce = copy.deepcopy(base)
        short_nonce["nonce"] = "too-short-12345"
        with self.assertRaises(ValidationError):
            self.validator.validate(short_nonce)

        # audit_seq == 0 with non-empty audit_hash rejected.
        bad_genesis = copy.deepcopy(base)
        bad_genesis["public_context"]["audit_seq"] = 0
        with self.assertRaises(ValidationError):
            self.validator.validate(bad_genesis)

        # audit_seq > 0 with empty audit_hash rejected.
        empty_hash = copy.deepcopy(base)
        empty_hash["public_context"]["audit_hash"] = ""
        with self.assertRaises(ValidationError):
            self.validator.validate(empty_hash)

    def test_network_commitment_and_pseudonym_unlinkability(self):
        net_id = self.vectors["network_id"]
        witness_salt = bytes.fromhex(self.vectors["witness_scope_salt_hex"])
        self.assertEqual(
            blinded_scope_id(net_id, witness_salt),
            self.vectors["network_commitment_id"],
        )

        scope_key = bytes.fromhex(self.vectors["pseudonym_scope_seed_hex"])
        for pv in self.vectors["pseudonym_unlinkability_vectors"]:
            with self.subTest(vector=pv["id"]):
                got_a = derive_scoped_pseudonym(scope_key, net_id, pv["audience_a"], pv["subject_id"])
                got_b = derive_scoped_pseudonym(scope_key, net_id, pv["audience_b"], pv["subject_id"])
                self.assertEqual(got_a, pv["pseudonym_a"])
                self.assertEqual(got_b, pv["pseudonym_b"])
                self.assertNotEqual(got_a, got_b)

    def test_valid_bundles_schema_commitments_merkle_and_preimage(self):
        net_commit = self.vectors["network_commitment_id"]
        for vb in self.vectors["valid_bundles"]:
            with self.subTest(vector=vb["id"]):
                bundle = vb["bundle"]
                self.validator.validate(bundle)

                # Independently recompute all committed fields & RFC 6962 FieldsRoot in Python.
                committed = sorted(vb["all_committed_fields"], key=lambda x: x["name"])
                leaf_hashes = []
                for cf in committed:
                    c_bytes = commit_field(cf["name"], cf["value"], bytes.fromhex(cf["salt_hex"]))
                    self.assertEqual(c_bytes.hex(), cf["commitment"])
                    leaf_hashes.append(merkle_leaf_hash(c_bytes))
                expected_root = merkle_tree_hash(leaf_hashes).hex()
                self.assertEqual(bundle["fields_root"], expected_root)

                # Confirm omitted fields do not appear in disclosed_fields.
                disclosed_names = {f["name"] for f in bundle["disclosed_fields"]}
                for omitted in vb["omitted_fields"]:
                    self.assertNotIn(omitted, disclosed_names)

                # Independently verify commitments, Merkle inclusion proofs, audience, window.
                err = verify_bundle_semantics(bundle, bundle["audience"], net_commit, vb["now_ms"])
                self.assertIsNone(err)

                # Independently verify canonical binary signing preimage SHA-256 matches Go.
                preimage = canonical_bundle_signing_bytes(bundle)
                self.assertEqual(hashlib.sha256(preimage).hexdigest(), vb["signing_preimage_sha256"])

    def test_negative_bundle_controls(self):
        net_commit = self.vectors["network_commitment_id"]
        for nc in self.vectors["negative_bundle_controls"]:
            with self.subTest(vector=nc["id"]):
                bundle = nc["bundle"]
                if nc["expect_schema_valid"]:
                    self.validator.validate(bundle)
                else:
                    with self.assertRaises(ValidationError):
                        self.validator.validate(bundle)

                err = verify_bundle_semantics(bundle, nc["expected_audience"], net_commit, nc["now_ms"])
                self.assertEqual(err, nc["expected_error"])

    def test_authorization_vectors(self):
        seen_ids = set()
        for av in self.vectors["authz_vectors"]:
            with self.subTest(vector=av["id"]):
                self.assertNotIn(av["id"], seen_ids)
                seen_ids.add(av["id"])
                got = authorize_disclosure(av["input"])
                expected = dict(av["expected"])
                # Normalize Go omitempty fields for exact dict equality.
                expected.setdefault("denial_code", "")
                got.setdefault("denial_code", "")
                if expected["allowed"]:
                    expected.setdefault("allowed_fields", [])
                    got.setdefault("allowed_fields", [])
                else:
                    expected.pop("allowed_fields", None)
                    got.pop("allowed_fields", None)
                self.assertEqual(got, expected)

    def test_witness_vectors(self):
        for wv in self.vectors["witness_vectors"]:
            with self.subTest(vector=wv["id"]):
                got_scope = blinded_scope_id(wv["network_id"], bytes.fromhex(wv["scope_salt_hex"]))
                self.assertEqual(got_scope, wv["blinded_scope_id"])
                self.assertEqual(wv["summary"]["blinded_scope_id"], wv["blinded_scope_id"])
                preimage = canonical_witness_bytes(wv["summary"])
                self.assertEqual(hashlib.sha256(preimage).hexdigest(), wv["canonical_preimage_sha256"])
                self.assertGreaterEqual(len(wv["attestations"]), wv["threshold"])
                self.assertEqual(
                    len(wv["attestations"]),
                    len({a["witness_id"] for a in wv["attestations"]}),
                )


if __name__ == "__main__":
    unittest.main()
