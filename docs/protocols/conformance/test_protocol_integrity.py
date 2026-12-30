"""Executable protocol formalization and integrity conformance tests (Swarm C).

Auto-discovered by:
  python3 -B -m unittest discover -s docs/protocols/conformance -v

Verifies:
  - strict_json wire profile on all additive protocol schemas, models, vectors, and manifest
  - Draft 2020-12 meta-schema validity and instance validation for all new schemas
  - Positive and negative controls for verification-evidence.v1 and verification-result.v1
  - protocol-integrity-manifest.json SHA-256 pin verification, disjointness from the
    90 immutable interface-contract.json pins, coverage-registry completeness, and
    1-byte tamper rejection
  - Formal state-machine invariants (determinism, reachability, terminal exclusivity)
    on all 6 lifecycles + submachines in state-machines.json, plus negative controls
  - Domain separation tag uniqueness and exact UTF-8 hex encoding + idempotency JSON
    examples in canonical-serialization.json
  - Checkpoint v1 binary preimage encoding, Ed25519 canonical scalar/y-coordinate
    checks, ValidCheckpointPayload constraints, and quorum/progression rules
  - Extended mutual-credit vector invariants for proposal gates and snapshot witness
    tampering
  - CPS-011, CPS-012, CPS-014, CPS-015 rule-model schema and source/vector references
"""

import copy
import hashlib
import json
import struct
import tempfile
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator

from reference import integer as parse_minor_int
from reference import strict_json

PROTO = Path(__file__).resolve().parent.parent
ROOT = PROTO.parents[1]

# Ed25519 prime p = 2^255 - 19 and subgroup order L = 2^252 + 27742317777372353535851937790883648493.
ED25519_P = (1 << 255) - 19
ED25519_L = (1 << 252) + 27742317777372353535851937790883648493
MAX_POLICY_AMOUNT = 1 << 50

NEW_JSON_FILES = (
    "state-machines.json",
    "state-machines.schema.json",
    "canonical-serialization.json",
    "canonical-serialization.schema.json",
    "checkpoint-v1.schema.json",
    "checkpoint-v1-vectors.json",
    "state-commitment-v1.schema.json",
    "state-commitment-v1-vectors.json",
    "checkpoint-bundle-v1.schema.json",
    "checkpoint-bundle-v1-vectors.json",
    "admin-transitions-v1.schema.json",
    "admin-transitions-v1-vectors.json",
    "verification-evidence.schema.json",
    "verification-result.schema.json",
    "verification-flows.schema.json",
    "verification-flows.json",
    "protocol-models.schema.json",
    "CPS-011-dual-control-model.json",
    "CPS-012-dispute-model.json",
    "CPS-014-export-model.json",
    "CPS-015-network-scope-model.json",
    "CPS-016-atomicity-model.json",
    "CPS-017-interoperability-model.json",
    "mutual-credit-extended-vectors.json",
    "mutual-credit-extended-vectors.schema.json",
    "disclosure-bundle.schema.json",
    "disclosure-vectors.json",
    "witness-gossip-v1.schema.json",
    "witness-gossip-v1-vectors.json",
    "protocol-integrity-manifest.json",
    "protocol-integrity-manifest.schema.json",
    "machine-readable-coverage.json",
    "machine-readable-coverage.schema.json",
)

SCHEMA_PAIRS = (
    ("state-machines.schema.json", "state-machines.json"),
    ("canonical-serialization.schema.json", "canonical-serialization.json"),
    ("checkpoint-v1.schema.json", "checkpoint-v1-vectors.json"),
    ("state-commitment-v1.schema.json", "state-commitment-v1-vectors.json"),
    ("checkpoint-bundle-v1.schema.json", "checkpoint-bundle-v1-vectors.json"),
    ("admin-transitions-v1.schema.json", "admin-transitions-v1-vectors.json"),
    ("verification-flows.schema.json", "verification-flows.json"),
    ("protocol-models.schema.json", "CPS-011-dual-control-model.json"),
    ("protocol-models.schema.json", "CPS-012-dispute-model.json"),
    ("protocol-models.schema.json", "CPS-014-export-model.json"),
    ("protocol-models.schema.json", "CPS-015-network-scope-model.json"),
    ("protocol-models.schema.json", "CPS-016-atomicity-model.json"),
    ("protocol-models.schema.json", "CPS-017-interoperability-model.json"),
    ("mutual-credit-extended-vectors.schema.json", "mutual-credit-extended-vectors.json"),
    ("protocol-integrity-manifest.schema.json", "protocol-integrity-manifest.json"),
    ("machine-readable-coverage.schema.json", "machine-readable-coverage.json"),
)


def load_json(rel: str):
    return strict_json((PROTO / rel).read_bytes())


def make_validator(schema_rel: str) -> Draft202012Validator:
    schema = load_json(schema_rel)
    if schema.get("$schema") != "https://json-schema.org/draft/2020-12/schema":
        raise ValueError(f"{schema_rel}: unexpected $schema dialect")
    Draft202012Validator.check_schema(schema)
    return Draft202012Validator(schema)


def verify_state_machine(machine: dict) -> None:
    """Verify determinism, reachability, and terminal exclusivity of a state machine."""
    mid = machine["id"]
    states_list = machine["states"]
    states = set(states_list)
    if len(states) != len(states_list):
        raise ValueError(f"{mid}: duplicate states")
    initial = machine["initial"]
    if initial not in states:
        raise ValueError(f"{mid}: initial state {initial!r} not in states")
    terminal = set(machine["terminal"])
    if not terminal <= states:
        raise ValueError(f"{mid}: terminal states {sorted(terminal - states)} not in states")

    seen = set()
    for tr in machine["transitions"]:
        src = tr["from"]
        cmd = tr["command"]
        dst = tr["to"]
        if src not in states:
            raise ValueError(f"{mid}: transition source {src!r} not in states")
        if dst not in states:
            raise ValueError(f"{mid}: transition target {dst!r} not in states")
        if src in terminal:
            raise ValueError(f"{mid}: terminal state {src!r} has outgoing transition {cmd!r}")
        key = (src, cmd)
        if key in seen:
            raise ValueError(f"{mid}: non-deterministic transition ({src!r}, {cmd!r})")
        seen.add(key)

    reachable = {initial}
    for _ in range(len(states)):
        added = {tr["to"] for tr in machine["transitions"] if tr["from"] in reachable}
        if added <= reachable:
            break
        reachable |= added
    if reachable != states:
        raise ValueError(f"{mid}: unreachable states {sorted(states - reachable)}")


def verify_manifest_pins(manifest: dict, base_dir: Path) -> int:
    """Verify 1-to-1 pin consistency and SHA-256 digests under base_dir."""
    artifacts = manifest["artifacts"]
    pinned = manifest["pinned_sha256"]
    artifact_paths = [a["path"] for a in artifacts]
    if len(artifact_paths) != len(set(artifact_paths)):
        raise ValueError("duplicate artifact path in protocol-integrity-manifest.json")
    if set(artifact_paths) != set(pinned.keys()):
        raise ValueError("artifacts paths do not match pinned_sha256 keys 1-to-1")

    count = 0
    for art in artifacts:
        rel = art["path"]
        if rel.startswith("/") or ".." in Path(rel).parts:
            raise ValueError(f"invalid relative path: {rel}")
        if pinned[rel] != art["sha256"]:
            raise ValueError(f"sha256 mismatch between artifacts and pinned_sha256 for {rel}")
        target = base_dir / rel
        if not target.is_file():
            raise ValueError(f"missing pinned file: {rel}")
        actual = hashlib.sha256(target.read_bytes()).hexdigest()
        if actual != art["sha256"]:
            raise ValueError(f"SHA-256 mismatch for {rel}: got {actual}, want {art['sha256']}")
        count += 1
    return count


def canonical_checkpoint_bytes(payload: dict) -> bytes:
    """Encode CPS-013 §6.2 circula.checkpoint.v1 canonical signing preimage."""
    net = payload["network_id"].encode("utf-8")
    audit_hash = payload["audit_hash"].encode("utf-8")
    return b"".join(
        [
            b"circula.checkpoint.v1\n",
            struct.pack(">Q", len(net)),
            net,
            struct.pack(">q", payload["audit_seq"]),
            struct.pack(">Q", len(audit_hash)),
            audit_hash,
            struct.pack(">q", payload["ledger_seq"]),
            struct.pack(">q", payload["backup_seq"]),
            struct.pack(">q", payload["created_at_ms"]),
        ]
    )


def validate_checkpoint_payload(payload: dict):
    if payload["audit_seq"] < 0 or payload["ledger_seq"] < 0 or payload["backup_seq"] < 0:
        return "NegativeSequence"
    if (payload["audit_seq"] == 0) != (payload["audit_hash"] == ""):
        return "InvalidAuditHashState"
    return None


def verify_checkpoint_progression(prev: dict, cand: dict):
    err = validate_checkpoint_payload(prev)
    if err is not None:
        return err
    err = validate_checkpoint_payload(cand)
    if err is not None:
        return err
    if prev["network_id"] != cand["network_id"]:
        return "NetworkIdMismatch"
    if cand["audit_seq"] < prev["audit_seq"]:
        return "AuditSeqRollback"
    if cand["ledger_seq"] < prev["ledger_seq"]:
        return "LedgerSeqRollback"
    if cand["backup_seq"] < prev["backup_seq"]:
        return "BackupSeqRollback"
    if cand["audit_seq"] == prev["audit_seq"] and cand["audit_hash"] != prev["audit_hash"]:
        return "AuditHashEquivocation"
    return None


def evaluate_proposal_gate(case: dict) -> tuple[str, int]:
    """Independent reference evaluator for Go ProposeTransaction CPS-002 §5.3 gate order."""
    policy = case["policy"]
    setup = case["setup"]
    prop = case["proposal"]
    default_limit = parse_minor_int(policy["default_credit_limit"])
    prior_pay = setup["prior_open_pay_by_proposer"]
    prior_req = setup["prior_open_requests_same_pair"]
    prior_req_amt = parse_minor_int(setup["prior_open_request_amount_each"])
    amt = parse_minor_int(prop["amount"])

    payer = prop["proposer"] if prop["direction"] == "pay" else prop["counterparty"]
    reserved_before = prior_pay if prop["direction"] == "pay" else 0

    # Gate 1: published terms check precedes DefaultFlagBlocksPayer in Go ProposeTransaction.
    if policy["terms_published"] and not setup["proposer_accepted_terms"]:
        return ("terms-acceptance-required", reserved_before)

    # Gate 2: DefaultFlagBlocksPayer blocks payer on both pay and request proposals.
    if policy["default_flag_blocks_payer"] and payer in setup["default_flagged_members"]:
        return ("forbidden", reserved_before)

    # Gate 3: MaxOpenProposalsPerMember (default 200) counts live open proposals created by proposer.
    open_by_proposer = prior_pay + prior_req
    if open_by_proposer >= policy["max_open_proposals_per_member"]:
        return ("rate-limited", reserved_before)

    # Gate 4: MaxOpenRequestsPerPair (default 5) counts live open requests between proposer and counterparty.
    if prop["direction"] == "request" and prior_req >= policy["max_open_requests_per_pair"]:
        return ("rate-limited", reserved_before)

    # Gate 5: coversProposal checks payer's available credit (balance 0 + default_limit - reserved_before)
    # against amt (for pay) or prior_req*prior_req_amt + amt (for request).
    available = default_limit - reserved_before
    required = amt if prop["direction"] == "pay" else (prior_req * prior_req_amt + amt)
    if required > available:
        return ("insufficient-available-credit", reserved_before)

    reserved_after = reserved_before + amt if prop["direction"] == "pay" else reserved_before
    return ("proposed", reserved_after)


def evaluate_witness_case(case: dict) -> tuple[bool, str | None, dict]:
    """Independent reference evaluator for CPS-002 §9.1(5) / internal/integrity credit witness checks."""
    policy_limit = parse_minor_int(case["policy_default_limit"])
    posted_at = case["posted_at_ms"]
    debit_amt = parse_minor_int(case["debit_amount"])
    witness = case["witness"]

    if witness is None:
        return (
            False,
            "CREDIT_WITNESS_MISSING",
            {"status": "partial", "checked_debits": 0, "unverifiable_debits": 1},
        )

    if witness["target_leg"] == "credit":
        # Debit entry still has its valid witness, while credit leg carries a spurious witness.
        return (
            False,
            "CREDIT_WITNESS_NON_DEBIT_ATTACHMENT",
            {"status": "complete", "checked_debits": 1, "unverifiable_debits": 0},
        )

    # Witness input validity (override range > 2^50 fails closed during scan).
    override = None if witness["limit_override"] is None else parse_minor_int(witness["limit_override"])
    if override is not None and (override < 0 or override > MAX_POLICY_AMOUNT):
        return (
            False,
            "CREDIT_WITNESS_INVALID",
            {"status": "partial", "checked_debits": 0, "unverifiable_debits": 1},
        )

    # Binding check: checked_at == posted_at and is_system == false for member account.
    if witness["checked_at_ms"] != posted_at or witness["is_system"]:
        return (
            False,
            "CREDIT_WITNESS_INVALID",
            {"status": "partial", "checked_debits": 0, "unverifiable_debits": 1},
        )

    # Policy version existence (only policy_version == 1 exists in test snapshot).
    if witness["policy_version"] != 1:
        return (
            False,
            "CREDIT_WITNESS_POLICY_MISSING",
            {"status": "partial", "checked_debits": 0, "unverifiable_debits": 1},
        )

    # Recompute effective limit: active iff limit_override != nil and (until == nil or until > checked_at).
    until = witness["limit_override_until_ms"]
    expected_effective = policy_limit
    if override is not None and (until is None or until > witness["checked_at_ms"]):
        expected_effective = override

    recorded_effective = parse_minor_int(witness["effective_limit"])
    if recorded_effective != expected_effective:
        return (
            False,
            "CREDIT_WITNESS_EFFECTIVE_LIMIT_MISMATCH",
            {"status": "partial", "checked_debits": 0, "unverifiable_debits": 1},
        )

    # Reconstructed prior balance is 0 for the single forward debit.
    recorded_before = parse_minor_int(witness["balance_before"])
    if recorded_before != 0:
        return (
            False,
            "CREDIT_WITNESS_BALANCE_BEFORE_MISMATCH",
            {"status": "complete", "checked_debits": 1, "unverifiable_debits": 0},
        )

    # LED-5 balance check: balance_after = 0 - debit_amt >= -expected_effective.
    if -debit_amt < -expected_effective:
        return (
            False,
            "CREDIT_LIMIT_EXCEEDED",
            {"status": "complete", "checked_debits": 1, "unverifiable_debits": 0},
        )

    return (
        True,
        None,
        {"status": "complete", "checked_debits": 1, "unverifiable_debits": 0},
    )


class ProtocolIntegrityTests(unittest.TestCase):
    def test_strict_json_on_all_additive_files(self):
        for rel in NEW_JSON_FILES:
            with self.subTest(file=rel):
                path = PROTO / rel
                self.assertTrue(path.is_file(), f"missing {rel}")
                parsed = strict_json(path.read_bytes())
                self.assertIsInstance(parsed, dict)

    def test_draft202012_schemas_and_documents(self):
        for schema_rel, doc_rel in SCHEMA_PAIRS:
            with self.subTest(schema=schema_rel, doc=doc_rel):
                validator = make_validator(schema_rel)
                validator.validate(load_json(doc_rel))
        # Standalone evidence/result/disclosure/gossip schemas must also meta-validate cleanly.
        for schema_rel in (
            "verification-evidence.schema.json",
            "verification-result.schema.json",
            "disclosure-bundle.schema.json",
            "witness-gossip-v1.schema.json",
        ):
            with self.subTest(meta_schema=schema_rel):
                make_validator(schema_rel)

    def test_verification_evidence_and_result_controls(self):
        ev_val = make_validator("verification-evidence.schema.json")
        res_val = make_validator("verification-result.schema.json")

        valid_evidence = {
            "schema_version": "circula.verification.evidence.v1",
            "snapshot": {
                "schema_version": "circula.verification.evidence.v1",
                "network_id": "01950000-0000-7000-8000-000000000010",
                "network_ledger_seq": 1,
                "policy_version": 1,
                "policies": [
                    {
                        "version": 1,
                        "decimals": 2,
                        "default_credit_limit": 500,
                        "max_tx_amount": 10000,
                    }
                ],
                "accounts": [
                    {
                        "id": "acct-sys",
                        "network_id": "01950000-0000-7000-8000-000000000010",
                        "is_system": True,
                        "balance": 0,
                    },
                    {
                        "id": "acct-1",
                        "network_id": "01950000-0000-7000-8000-000000000010",
                        "member_id": "mem-1",
                        "is_system": False,
                        "balance": -100,
                    },
                    {
                        "id": "acct-2",
                        "network_id": "01950000-0000-7000-8000-000000000010",
                        "member_id": "mem-2",
                        "is_system": False,
                        "balance": 100,
                    },
                ],
                "transactions": [
                    {
                        "id": "tx-1",
                        "network_id": "01950000-0000-7000-8000-000000000010",
                        "kind": "trade",
                        "status": "completed",
                        "payer_account_id": "acct-1",
                        "payee_account_id": "acct-2",
                        "amount": 100,
                        "reversed_total": 0,
                        "ledger_seq": 1,
                    }
                ],
                "entries": [
                    {
                        "id": "ent-1",
                        "network_id": "01950000-0000-7000-8000-000000000010",
                        "tx_id": "tx-1",
                        "account_id": "acct-1",
                        "amount": -100,
                        "ledger_seq": 1,
                        "posted_at_unix_ms": 1765886400000,
                    },
                    {
                        "id": "ent-2",
                        "network_id": "01950000-0000-7000-8000-000000000010",
                        "tx_id": "tx-1",
                        "account_id": "acct-2",
                        "amount": 100,
                        "ledger_seq": 1,
                        "posted_at_unix_ms": 1765886400000,
                    },
                ],
            },
            "external_checkpoints": [
                {
                    "source": "witness-quorum",
                    "observed_at_ms": 1765886401000,
                    "payload": {
                        "network_id": "01950000-0000-7000-8000-000000000010",
                        "audit_seq": 1,
                        "audit_hash": "a" * 64,
                        "ledger_seq": 1,
                        "backup_seq": 1,
                        "created_at_ms": 1765886400000,
                    },
                    "attestations": [
                        {"signer_id": "witness-01", "signature_hex": "1" * 128},
                        {"signer_id": "witness-02", "signature_hex": "2" * 128},
                    ],
                }
            ],
        }
        ev_val.validate(valid_evidence)

        # Negative controls on evidence bundle.
        bad_empty_bundle = {"schema_version": "circula.verification.evidence.v1"}
        self.assertFalse(ev_val.is_valid(bad_empty_bundle))

        bad_empty_checkpoints = {
            "schema_version": "circula.verification.evidence.v1",
            "external_checkpoints": [],
        }
        self.assertFalse(ev_val.is_valid(bad_empty_checkpoints))

        bad_unknown_field = copy.deepcopy(valid_evidence)
        bad_unknown_field["hmac_secret"] = "forbidden"
        self.assertFalse(ev_val.is_valid(bad_unknown_field))

        bad_tx_status = copy.deepcopy(valid_evidence)
        bad_tx_status["snapshot"]["transactions"][0]["status"] = "accepted"
        self.assertFalse(ev_val.is_valid(bad_tx_status))

        valid_pass_result = {
            "schema_version": "circula.verification.result.v1",
            "ok": True,
            "guarantee_level": "quorum_attested",
            "failure_summary": {},
            "failures": [],
            "checks_executed": [
                "snapshot.schema_and_bounds",
                "history.checkpoint_signatures",
            ],
            "trust_assumptions": [
                "quorum checkpoint attestations were verified via the supplied CheckpointSignatureVerifier; security assumes fewer than M witnesses collude with the operator"
            ],
            "residual_risks": [],
            "account_digest": {
                "nonzero": 2,
                "sha256": "b" * 64,
            },
            "stats": {
                "accounts": 3,
                "entries": 2,
            },
            "historical_limit_coverage": {
                "status": "complete",
                "checked_debits": 1,
                "system_debits": 0,
                "legacy_unverified_debits": 0,
                "unverifiable_debits": 0,
            },
        }
        res_val.validate(valid_pass_result)

        valid_fail_result = copy.deepcopy(valid_pass_result)
        valid_fail_result["ok"] = False
        valid_fail_result["guarantee_level"] = "failed"
        valid_fail_result["failure_summary"] = {"E_EQUIVOCATION_DETECTED": 1}
        valid_fail_result["failures"] = [
            {
                "code": "E_EQUIVOCATION_DETECTED",
                "category": "history",
                "severity": "critical",
                "scope": "01950000-0000-7000-8000-000000000010",
                "entity_type": "checkpoint",
                "entity_id": "witness-02#1",
                "invariant": "CPS-013§6.4",
                "message": "split-view equivocation at audit_seq=42",
            }
        ]
        res_val.validate(valid_fail_result)

        # Negative controls on result: ok=false requires guarantee_level='failed' and >=1 failure;
        # ok=true requires guarantee_level!='failed' and 0 failures; trust_assumptions/checks_executed >= 1.
        bad_fail_level = copy.deepcopy(valid_fail_result)
        bad_fail_level["guarantee_level"] = "self_consistent_only"
        self.assertFalse(res_val.is_valid(bad_fail_level))

        bad_fail_no_failures = copy.deepcopy(valid_fail_result)
        bad_fail_no_failures["failures"] = []
        self.assertFalse(res_val.is_valid(bad_fail_no_failures))

        bad_pass_failed_level = copy.deepcopy(valid_pass_result)
        bad_pass_failed_level["guarantee_level"] = "failed"
        self.assertFalse(res_val.is_valid(bad_pass_failed_level))

        bad_pass_with_failures = copy.deepcopy(valid_pass_result)
        bad_pass_with_failures["failures"] = valid_fail_result["failures"]
        self.assertFalse(res_val.is_valid(bad_pass_with_failures))

        bad_empty_trust = copy.deepcopy(valid_pass_result)
        bad_empty_trust["trust_assumptions"] = []
        self.assertFalse(res_val.is_valid(bad_empty_trust))

        bad_empty_checks = copy.deepcopy(valid_pass_result)
        bad_empty_checks["checks_executed"] = []
        self.assertFalse(res_val.is_valid(bad_empty_checks))

        bad_unknown_code = copy.deepcopy(valid_fail_result)
        bad_unknown_code["failures"][0]["code"] = "E_NOT_A_REAL_CODE"
        self.assertFalse(res_val.is_valid(bad_unknown_code))

    def test_protocol_integrity_manifest_pins_and_tamper_control(self):
        manifest = load_json("protocol-integrity-manifest.json")
        contract = load_json("interface-contract.json")
        coverage = load_json("machine-readable-coverage.json")

        # Verify interface-contract.json still has exactly 90 immutable pins and zero overlap.
        ic_pins = set()
        ic_total = 0
        for mod in contract["modules"]:
            ic_total += len(mod["pinned_sha256"])
            ic_pins.update(mod["pinned_sha256"].keys())
        self.assertEqual(ic_total, 90, "interface-contract.json must retain exactly 90 pins")
        self.assertEqual(
            ic_pins & set(manifest["pinned_sha256"].keys()),
            set(),
            "protocol-integrity-manifest.json must be strictly additive to interface-contract.json",
        )

        verified = verify_manifest_pins(manifest, PROTO)
        self.assertEqual(verified, 35)
        for required_pin in (
            "conformance/test_protocol_integrity.py",
            "conformance/test_disclosure.py",
            "conformance/independent_verifier.py",
            "conformance/test_independent_verifier.py",
            "conformance/test_witness_gossip.py",
            "disclosure-bundle.schema.json",
            "disclosure-vectors.json",
            "state-commitment-v1.schema.json",
            "state-commitment-v1-vectors.json",
            "checkpoint-bundle-v1.schema.json",
            "checkpoint-bundle-v1-vectors.json",
            "admin-transitions-v1.schema.json",
            "admin-transitions-v1-vectors.json",
            "witness-gossip-v1.schema.json",
            "witness-gossip-v1-vectors.json",
            "CPS-016-atomicity-model.json",
            "CPS-017-interoperability-model.json",
            "verification-flows.schema.json",
            "verification-flows.json",
        ):
            self.assertIn(required_pin, manifest["pinned_sha256"])

        # Every JSON model/schema/vector/flow in the manifest must appear in machine-readable-coverage.json.
        cov_by_vol = {v["id"]: set(v["available"]) for v in coverage["volumes"]}
        for art in manifest["artifacts"]:
            if art["kind"] in ("model", "schema", "vectors", "flow"):
                for vol in art["cps_volumes"]:
                    self.assertIn(
                        art["path"],
                        cov_by_vol[vol],
                        f"{art['path']} missing from {vol} in machine-readable-coverage.json",
                    )

        # Negative control: flipping 1 byte of any pinned file in a temp copy must fail closed.
        with tempfile.TemporaryDirectory() as tmp:
            tmp_dir = Path(tmp)
            sample = manifest["artifacts"][0]
            sample_dst = tmp_dir / sample["path"]
            sample_dst.parent.mkdir(parents=True, exist_ok=True)
            raw = bytearray((PROTO / sample["path"]).read_bytes())
            raw[0] ^= 0x01
            sample_dst.write_bytes(bytes(raw))
            tampered_manifest = copy.deepcopy(manifest)
            tampered_manifest["artifacts"] = [sample]
            tampered_manifest["pinned_sha256"] = {sample["path"]: sample["sha256"]}
            with self.assertRaisesRegex(ValueError, "SHA-256 mismatch"):
                verify_manifest_pins(tampered_manifest, tmp_dir)

    def test_state_machines_determinism_reachability_and_controls(self):
        doc = load_json("state-machines.json")
        ids = [m["id"] for m in doc["machines"]]
        self.assertEqual(
            set(ids),
            {
                "member_lifecycle",
                "dispute_lifecycle",
                "pending_adjustment_lifecycle",
                "break_glass_lifecycle",
                "network_lifecycle",
                "erasure_deferral_lifecycle",
            },
        )
        self.assertEqual(len(ids), len(set(ids)))

        for machine in doc["machines"]:
            with self.subTest(machine=machine["id"]):
                verify_state_machine(machine)
                for src in machine["source_refs"]:
                    self.assertTrue((ROOT / src["file"]).is_file(), f"missing source {src['file']}")
                for sub in machine.get("submachines", []):
                    with self.subTest(submachine=sub["id"]):
                        verify_state_machine(sub)

        # Negative controls on verify_state_machine.
        base = copy.deepcopy(doc["machines"][0])

        bad_unreachable = copy.deepcopy(base)
        bad_unreachable["states"].append("orphan")
        with self.assertRaisesRegex(ValueError, "unreachable"):
            verify_state_machine(bad_unreachable)

        bad_nondet = copy.deepcopy(base)
        bad_nondet["transitions"].append(copy.deepcopy(bad_nondet["transitions"][0]))
        with self.assertRaisesRegex(ValueError, "non-deterministic"):
            verify_state_machine(bad_nondet)

        bad_terminal_exit = copy.deepcopy(base)
        term_state = bad_terminal_exit["terminal"][0]
        bad_terminal_exit["transitions"].append(
            {
                "from": term_state,
                "command": "resurrect",
                "to": bad_terminal_exit["initial"],
                "guards": [],
                "effect": "invalid",
                "audit_action": "",
            }
        )
        with self.assertRaisesRegex(ValueError, "terminal state"):
            verify_state_machine(bad_terminal_exit)

    def test_canonical_serialization_tags_and_idempotency_examples(self):
        doc = load_json("canonical-serialization.json")

        seen_tags = set()
        for entry in doc["domain_separation_tags"]:
            tag = entry["tag"]
            self.assertNotIn(tag, seen_tags, f"duplicate domain separation tag {tag!r}")
            seen_tags.add(tag)
            raw = tag.encode("utf-8")
            self.assertEqual(entry["byte_length"], len(raw), f"byte_length mismatch for {tag!r}")
            self.assertEqual(entry["tag_hex"], raw.hex(), f"tag_hex mismatch for {tag!r}")

        for enc in doc["encodings"]:
            prefix = enc.get("domain_prefix")
            prefix_hex = enc.get("domain_prefix_hex")
            if prefix is None:
                self.assertIsNone(prefix_hex)
            else:
                self.assertEqual(prefix_hex, prefix.encode("utf-8").hex(), f"prefix hex mismatch in {enc['id']}")

        seen_ops = set()
        for op in doc["service_idempotency_payloads"]["operations"]:
            name = op["operation"]
            self.assertNotIn(name, seen_ops, f"duplicate idempotency operation {name}")
            seen_ops.add(name)
            self.assertTrue((ROOT / op["source_file"]).is_file(), f"missing {op['source_file']}")
            parsed = strict_json(op["example_canonical_json"].encode("utf-8"))
            self.assertIsInstance(parsed, dict)
            required_keys = [f["json_key"] for f in op["json_fields_in_order"] if not f["omitempty"]]
            all_keys = [f["json_key"] for f in op["json_fields_in_order"]]
            for rk in required_keys:
                self.assertIn(rk, parsed, f"{name}: required key {rk} missing in example")
            self.assertTrue(set(parsed.keys()) <= set(all_keys), f"{name}: extra key in example")
            # Key order in the example JSON string must match Go struct declaration order.
            ordered_present = [k for k in all_keys if k in parsed]
            self.assertEqual(list(parsed.keys()), ordered_present, f"{name}: JSON key order mismatch")
            if "example_sha256" in op:
                want = hashlib.sha256(op["example_canonical_json"].encode("utf-8")).hexdigest()
                self.assertEqual(op["example_sha256"], want, f"{name}: example_sha256 mismatch")

    def test_checkpoint_v1_preimages_encodings_and_rules(self):
        schema = load_json("checkpoint-v1.schema.json")
        doc = load_json("checkpoint-v1-vectors.json")

        self.assertEqual(doc["domain_prefix"].encode("utf-8").hex(), doc["domain_prefix_hex"])

        # Preimage vectors + tamper control.
        valid_payload_schema = {
            "$schema": "https://json-schema.org/draft/2020-12/schema",
            "$defs": schema["$defs"],
            "$ref": "#/$defs/ValidCheckpointPayload",
        }
        payload_validator = Draft202012Validator(valid_payload_schema)

        for vec in doc["preimage_vectors"]:
            with self.subTest(preimage=vec["id"]):
                payload_validator.validate(vec["payload"])
                got = canonical_checkpoint_bytes(vec["payload"]).hex()
                self.assertEqual(got, vec["canonical_preimage_hex"])
                # Negative control: mutating audit_seq changes preimage.
                mutated = dict(vec["payload"], audit_seq=vec["payload"]["audit_seq"] + 1)
                self.assertNotEqual(canonical_checkpoint_bytes(mutated).hex(), vec["canonical_preimage_hex"])

        # Public key canonical y < 2^255 - 19 check.
        for vec in doc["public_key_vectors"]:
            with self.subTest(pubkey=vec["id"]):
                raw = bytes.fromhex(vec["public_key_hex"])
                self.assertEqual(len(raw), 32)
                y_bytes = bytearray(raw)
                y_bytes[31] &= 0x7F
                y_int = int.from_bytes(y_bytes, "little")
                if vec["id"] == "pubkey-reject-noncanonical-y-ge-p":
                    self.assertGreaterEqual(y_int, ED25519_P)
                elif vec["expected_valid"]:
                    self.assertLess(y_int, ED25519_P)

        # Single-signer scalar S < L malleability check.
        for vec in doc["single_signer_vectors"]:
            with self.subTest(single=vec["id"]):
                sig = bytes.fromhex(vec["checkpoint"]["signature_hex"])
                self.assertEqual(len(sig), 64)
                s_int = int.from_bytes(sig[32:], "little")
                if vec["id"] == "single-reject-malleable-s-plus-l":
                    self.assertGreaterEqual(s_int, ED25519_L)
                elif vec["expected_valid"]:
                    self.assertLess(s_int, ED25519_L)
                    self.assertIn(vec["checkpoint"]["signer_id"], vec["trusted_signers"])

        # Quorum structural checks (duplicate / unknown / threshold).
        for vec in doc["quorum_vectors"]:
            with self.subTest(quorum=vec["id"]):
                trusted = set(vec["trusted_signers"])
                attestations = vec["checkpoint"]["attestations"]
                signer_ids = [a["signer_id"] for a in attestations]
                if vec["expected_error"] == "DuplicateSigner":
                    self.assertLess(len(set(signer_ids)), len(signer_ids))
                elif vec["expected_error"] == "UnknownSigner":
                    self.assertTrue(any(s not in trusted for s in signer_ids))
                elif vec["expected_error"] == "InsufficientQuorum":
                    self.assertLess(len(set(signer_ids) & trusted), vec["threshold"])
                elif vec["expected_valid"]:
                    self.assertEqual(len(set(signer_ids)), len(signer_ids))
                    self.assertTrue(set(signer_ids) <= trusted)
                    self.assertGreaterEqual(len(signer_ids), vec["threshold"])

        # Progression rules (rollback / equivocation / network mismatch / invalid payload).
        for vec in doc["progression_vectors"]:
            with self.subTest(progression=vec["id"]):
                got_err = verify_checkpoint_progression(
                    vec["previous"]["payload"], vec["candidate"]["payload"]
                )
                if vec["expected_valid"]:
                    self.assertIsNone(got_err)
                    payload_validator.validate(vec["previous"]["payload"])
                    payload_validator.validate(vec["candidate"]["payload"])
                else:
                    self.assertEqual(got_err, vec["expected_error"])
                    if vec["expected_error"] in ("NegativeSequence", "InvalidAuditHashState"):
                        self.assertFalse(payload_validator.is_valid(vec["candidate"]["payload"]))

    def test_mutual_credit_extended_vectors_reference_rules(self):
        doc = load_json("mutual-credit-extended-vectors.json")
        all_ids = []

        for case in doc["proposal_gates"]:
            all_ids.append(case["id"])
            with self.subTest(gate=case["id"]):
                got_outcome, got_reserved = evaluate_proposal_gate(case)
                self.assertEqual(got_outcome, case["expected"]["outcome"])
                if "payer_reserved_after" in case["expected"]:
                    self.assertEqual(got_reserved, parse_minor_int(case["expected"]["payer_reserved_after"]))

        for sc in doc["decline_cancel_replay"]:
            all_ids.append(sc["id"])
            prop_names = {p["name"] for p in sc["proposals"]}
            for step in sc["steps"]:
                self.assertIn(step["tx"], prop_names)

        for sc in doc["reversal_guards"]:
            all_ids.append(sc["id"])
            self.assertGreater(parse_minor_int(sc["trade_amount"]), 0)

        for case in doc["snapshot_witness_tampering"]:
            all_ids.append(case["id"])
            with self.subTest(witness=case["id"]):
                got_ok, got_code, got_cov = evaluate_witness_case(case)
                self.assertEqual(got_ok, case["expected_ok"])
                self.assertEqual(got_code, case["expected_failure_code"])
                self.assertEqual(got_cov, case["expected_coverage"])

        self.assertEqual(len(all_ids), len(set(all_ids)), "duplicate vector ID across sections")

    def test_protocol_volume_models_cross_references(self):
        models = (
            ("CPS-011", "CPS-011-dual-control-model.json"),
            ("CPS-012", "CPS-012-dispute-model.json"),
            ("CPS-014", "CPS-014-export-model.json"),
            ("CPS-015", "CPS-015-network-scope-model.json"),
            ("CPS-016", "CPS-016-atomicity-model.json"),
            ("CPS-017", "CPS-017-interoperability-model.json"),
        )
        for want_vol, rel in models:
            with self.subTest(model=rel):
                doc = load_json(rel)
                self.assertEqual(doc["volume"], want_vol)
                for src in doc["source_refs"]:
                    self.assertTrue((ROOT / src["file"]).is_file(), f"missing source {src['file']}")
                for vec in doc["related_vectors"]:
                    self.assertTrue((PROTO / vec).is_file(), f"missing related vector {vec}")
                steps = [d["step"] for d in doc["decision_precedence"]]
                self.assertEqual(steps, list(range(1, len(steps) + 1)))
                prec_ids = [d["id"] for d in doc["decision_precedence"]]
                self.assertEqual(len(prec_ids), len(set(prec_ids)))
                rule_ids = [r["id"] for r in doc["rules"]]
                self.assertEqual(len(rule_ids), len(set(rule_ids)))


if __name__ == "__main__":
    unittest.main()
