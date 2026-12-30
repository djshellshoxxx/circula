"""Auto-discovered conformance tests for the language-independent Python verifier.

Auto-discovered by:
  python3 -B -m unittest discover -s docs/protocols/conformance -v

Cross-verifies:
  - strict_json and Draft 2020-12 schema compliance for all Round 2 artifacts
  - All 23 audit hashes + 10 audit chains in audit-chain-vectors.json (plus 0x1F/','
    delimiter violation and legacy_without_head controls)
  - All 28 vectors in checkpoint-v1-vectors.json using pure-Python strict Ed25519
  - All 34 vectors in state-commitment-v1-vectors.json (snapshots, Merkle inclusion,
    Merkle consistency, and authenticated transition chains)
  - All 30 vectors in checkpoint-bundle-v1-vectors.json (preimages, payload checks,
    single-signer + cross-domain rejection, 2-of-3 quorum, and 12 progressions)
  - All 28 vectors in admin-transitions-v1-vectors.json across all 4 governance domains
  - CPS-002 §9.1 offline ledger snapshot verification (valid + tamper controls)
  - CPS-016 and CPS-017 protocol model structural compliance & source/vector checks
  - verification-flows.json directed graph determinism, reachability, and negative controls
  - Every emitted circula.verification.result.v1 validated against verification-result.schema.json
"""

import copy
import hashlib
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator, ValidationError

import independent_verifier as iv
from reference import strict_json

PROTO = Path(__file__).resolve().parent.parent
ROOT = PROTO.parents[1]

ROUND2_JSON_FILES = (
    "state-commitment-v1.schema.json",
    "state-commitment-v1-vectors.json",
    "checkpoint-bundle-v1.schema.json",
    "checkpoint-bundle-v1-vectors.json",
    "admin-transitions-v1.schema.json",
    "admin-transitions-v1-vectors.json",
    "CPS-016-atomicity-model.json",
    "CPS-017-interoperability-model.json",
    "verification-flows.schema.json",
    "verification-flows.json",
)

ROUND2_SCHEMA_PAIRS = (
    ("state-commitment-v1.schema.json", "state-commitment-v1-vectors.json"),
    ("checkpoint-bundle-v1.schema.json", "checkpoint-bundle-v1-vectors.json"),
    ("admin-transitions-v1.schema.json", "admin-transitions-v1-vectors.json"),
    ("verification-flows.schema.json", "verification-flows.json"),
)


def load_json(rel: str):
    return strict_json((PROTO / rel).read_bytes())


def make_validator(schema_rel: str) -> Draft202012Validator:
    schema = load_json(schema_rel)
    if schema.get("$schema") != "https://json-schema.org/draft/2020-12/schema":
        raise ValueError(f"{schema_rel}: unexpected $schema dialect")
    Draft202012Validator.check_schema(schema)
    return Draft202012Validator(schema)


def verify_flow_graph(flow: dict) -> None:
    """Verify determinism, reachability, no dangling edges, and terminal exclusivity."""
    fid = flow["id"]
    node_ids = [n["id"] for n in flow["nodes"]]
    nodes = set(node_ids)
    if len(nodes) != len(node_ids):
        raise ValueError(f"{fid}: duplicate node id")
    entry = flow["entry_node"]
    if entry not in nodes:
        raise ValueError(f"{fid}: entry_node {entry!r} not in nodes")
    terminals = set(flow["terminal_nodes"])
    if not terminals <= nodes:
        raise ValueError(f"{fid}: terminal_nodes {sorted(terminals - nodes)} not in nodes")

    seen_det = set()
    adj: dict[str, list[str]] = {nid: [] for nid in nodes}
    for edge in flow["edges"]:
        src = edge["from"]
        dst = edge["to"]
        cond = edge["condition"]
        if src not in nodes:
            raise ValueError(f"{fid}: dangling edge source {src!r}")
        if dst not in nodes:
            raise ValueError(f"{fid}: dangling edge target {dst!r}")
        if src in terminals:
            raise ValueError(f"{fid}: terminal node {src!r} has outgoing edge")
        key = (src, cond)
        if key in seen_det:
            raise ValueError(f"{fid}: non-deterministic edge ({src!r}, {cond!r})")
        seen_det.add(key)
        adj[src].append(dst)

    reachable = {entry}
    stack = [entry]
    while stack:
        cur = stack.pop()
        for nxt in adj[cur]:
            if nxt not in reachable:
                reachable.add(nxt)
                stack.append(nxt)
    if reachable != nodes:
        raise ValueError(f"{fid}: unreachable nodes {sorted(nodes - reachable)}")


def build_valid_ledger_snapshot() -> dict:
    net_id = "01950000-0000-7000-8000-000000000010"
    t0 = 1765886400000
    ev1 = {
        "id": "aud-snap-1",
        "network_id": net_id,
        "seq": 1,
        "occurred_at_unix_ms": t0,
        "actor_type": "member",
        "actor_id": "mem-alice",
        "action": "transaction.completed",
        "target_type": "transaction",
        "target_id": "tx-1",
        "request_id": "req-1",
        "idem_ref": "c684dd39a241cdbb",
        "summary_before": '{"status":"proposed"}',
        "summary_after": '{"amount":150,"ledger_seq":1,"status":"completed"}',
        "reason": "",
        "subject_ids": ["mem-bob", "mem-alice"],
        "prev_hash": "",
    }
    ev1["hash"] = iv.audit_hash_v1(ev1)

    accounts = [
        {"id": "acct-sys", "network_id": net_id, "is_system": True, "balance": 0},
        {"id": "acct-alice", "network_id": net_id, "member_id": "mem-alice", "is_system": False, "balance": -150},
        {"id": "acct-bob", "network_id": net_id, "member_id": "mem-bob", "is_system": False, "balance": 150},
    ]
    return {
        "schema_version": iv.EVIDENCE_SCHEMA_VERSION,
        "network_id": net_id,
        "network_ledger_seq": 1,
        "policy_version": 1,
        "policies": [
            {
                "version": 1,
                "decimals": 2,
                "default_credit_limit": 500,
                "max_tx_amount": 10000,
                "signup_grant": 0,
                "dual_control_threshold": 1000,
            }
        ],
        "accounts": accounts,
        "transactions": [
            {
                "id": "tx-1",
                "network_id": net_id,
                "kind": "trade",
                "status": "completed",
                "payer_account_id": "acct-alice",
                "payee_account_id": "acct-bob",
                "amount": 150,
                "reversed_total": 0,
                "ledger_seq": 1,
                "completed_at_unix_ms": t0,
            }
        ],
        "entries": [
            {
                "id": "ent-1d",
                "network_id": net_id,
                "tx_id": "tx-1",
                "account_id": "acct-alice",
                "amount": -150,
                "ledger_seq": 1,
                "posted_at_unix_ms": t0,
            },
            {
                "id": "ent-1c",
                "network_id": net_id,
                "tx_id": "tx-1",
                "account_id": "acct-bob",
                "amount": 150,
                "ledger_seq": 1,
                "posted_at_unix_ms": t0,
            },
        ],
        "credit_witnesses": [
            {
                "entry_id": "ent-1d",
                "network_id": net_id,
                "checked_at_unix_ms": t0,
                "policy_version": 1,
                "balance_before": 0,
                "is_system": False,
                "effective_limit": 500,
            }
        ],
        "audit_events": [ev1],
        "audit_head": {"network_id": net_id, "seq": 1, "hash": ev1["hash"]},
        "expected_account_digest": iv.compute_account_digest(accounts),
    }


class IndependentVerifierTests(unittest.TestCase):
    def test_round2_strict_json_and_draft202012_schemas(self):
        for rel in ROUND2_JSON_FILES:
            with self.subTest(strict_json_file=rel):
                raw = (PROTO / rel).read_bytes()
                parsed = strict_json(raw)
                self.assertIsInstance(parsed, dict)

        for schema_rel, doc_rel in ROUND2_SCHEMA_PAIRS:
            with self.subTest(schema=schema_rel, doc=doc_rel):
                val = make_validator(schema_rel)
                doc = load_json(doc_rel)
                val.validate(doc)
                # Negative control: additionalProperties: false must reject unknown top-level key.
                bad = copy.deepcopy(doc)
                bad["unexpected_round2_field"] = True
                with self.assertRaises(ValidationError):
                    val.validate(bad)

    def test_cps016_and_cps017_protocol_models(self):
        base_schema = load_json("protocol-models.schema.json")
        Draft202012Validator.check_schema(base_schema)
        untouched_validator = Draft202012Validator(base_schema)

        extended_schema = copy.deepcopy(base_schema)
        extended_schema["properties"]["volume"]["enum"] = list(
            extended_schema["properties"]["volume"]["enum"]
        ) + ["CPS-016", "CPS-017"]
        Draft202012Validator.check_schema(extended_schema)
        extended_validator = Draft202012Validator(extended_schema)

        for want_vol, rel in (
            ("CPS-016", "CPS-016-atomicity-model.json"),
            ("CPS-017", "CPS-017-interoperability-model.json"),
        ):
            with self.subTest(model=rel):
                doc = load_json(rel)
                self.assertEqual(doc["volume"], want_vol)
                self.assertEqual(doc["status"], "recovered-not-approved")
                extended_validator.validate(doc)
                # Prove 100% structural fidelity against untouched pinned protocol-models.schema.json
                # (only volume enum extension is deferred to Consolidation).
                projected = copy.deepcopy(doc)
                projected["volume"] = "CPS-011"
                untouched_validator.validate(projected)

                for src in doc["source_refs"]:
                    self.assertTrue((ROOT / src["file"]).is_file(), f"missing source {src['file']}")
                for vec in doc["related_vectors"]:
                    self.assertTrue((PROTO / vec).is_file(), f"missing related vector {vec}")
                steps = [d["step"] for d in doc["decision_precedence"]]
                self.assertEqual(steps, list(range(1, len(steps) + 1)))
                self.assertEqual(len({d["id"] for d in doc["decision_precedence"]}), len(steps))
                self.assertEqual(len({r["id"] for r in doc["rules"]}), len(doc["rules"]))

        # Verify CPS-017 explicitly preserves D4 and D5 as owner-decision-pending.
        cps017 = load_json("CPS-017-interoperability-model.json")
        pending_ids = {d["id"]: d["status"] for d in cps017["open_owner_decisions"]}
        self.assertEqual(pending_ids.get("D4"), "owner-decision-pending")
        self.assertEqual(pending_ids.get("D5"), "owner-decision-pending")

    def test_existing_audit_chain_vectors_and_delimiter_controls(self):
        doc = load_json("audit-chain-vectors.json")
        self.assertEqual(len(doc["vectors"]), 23)
        self.assertEqual(len(doc["chains"]), 10)

        for v in doc["vectors"]:
            with self.subTest(audit_hash=v["id"]):
                before = list(v["input"]["subject_ids"])
                got = iv.audit_hash_v1(v["input"])
                self.assertEqual(v["input"]["subject_ids"], before, "audit_hash_v1 mutated subject_ids")
                self.assertEqual(got, v["expected"]["hash"])

        for c in doc["chains"]:
            with self.subTest(audit_chain=c["id"]):
                res = iv.verify_audit_chain(c["events"], head=c["head"])
                iv.validate_verification_result(res)
                self.assertEqual(res["ok"], c["expected_ok"])
                if c["expected_ok"]:
                    self.assertEqual(res["guarantee_level"], "self_consistent_only")
                    self.assertEqual(res["failures"], [])
                else:
                    self.assertEqual(res["guarantee_level"], "failed")
                    self.assertGreaterEqual(len(res["failures"]), 1)

        # legacy_without_head=True accepts a valid chain with head=None.
        missing_head_chain = next(c for c in doc["chains"] if c["id"] == "negative-missing-head")
        legacy_res = iv.verify_audit_chain(missing_head_chain["events"], head=None, legacy_without_head=True)
        iv.validate_verification_result(legacy_res)
        self.assertTrue(legacy_res["ok"])

        # Explicit 0x1F and ',' delimiter violation controls.
        ev_0x1f = copy.deepcopy(doc["chains"][1]["events"][0])
        ev_0x1f["reason"] = "bad\x1fdelim"
        ev_0x1f["hash"] = iv.audit_hash_v1(ev_0x1f)
        res_0x1f = iv.verify_audit_chain([ev_0x1f], head={"seq": 1, "hash": ev_0x1f["hash"]})
        iv.validate_verification_result(res_0x1f)
        self.assertFalse(res_0x1f["ok"])
        self.assertIn("E_AUDIT_DELIMITER_VIOLATION", res_0x1f["failure_summary"])

        ev_comma = copy.deepcopy(doc["chains"][1]["events"][0])
        ev_comma["subject_ids"] = ["mem-a,mem-b"]
        ev_comma["hash"] = iv.audit_hash_v1(ev_comma)
        res_comma = iv.verify_audit_chain([ev_comma], head={"seq": 1, "hash": ev_comma["hash"]})
        iv.validate_verification_result(res_comma)
        self.assertFalse(res_comma["ok"])
        self.assertIn("E_AUDIT_DELIMITER_VIOLATION", res_comma["failure_summary"])

    def test_existing_checkpoint_v1_all_28_vectors(self):
        doc = load_json("checkpoint-v1-vectors.json")
        signers = {s["signer_id"]: s["public_key_hex"] for s in doc["signers"]}

        total = (
            len(doc["preimage_vectors"])
            + len(doc["public_key_vectors"])
            + len(doc["single_signer_vectors"])
            + len(doc["quorum_vectors"])
            + len(doc["progression_vectors"])
        )
        self.assertEqual(total, 28)

        for v in doc["preimage_vectors"]:
            with self.subTest(cp_preimage=v["id"]):
                self.assertEqual(iv.canonical_checkpoint_v1_bytes(v["payload"]).hex(), v["canonical_preimage_hex"])

        for v in doc["public_key_vectors"]:
            with self.subTest(cp_pubkey=v["id"]):
                if v["expected_valid"]:
                    iv.validate_ed25519_public_key(v["public_key_hex"])
                else:
                    with self.assertRaises(iv.ProtocolError) as ctx:
                        iv.validate_ed25519_public_key(v["public_key_hex"])
                    self.assertEqual(ctx.exception.code, v["expected_error"])

        for v in doc["single_signer_vectors"]:
            with self.subTest(cp_single=v["id"]):
                trusted = {sid: signers[sid] for sid in v["trusted_signers"]}
                single_id = v["trusted_signers"][0] if len(v["trusted_signers"]) == 1 else None
                if v["expected_valid"]:
                    iv.verify_signed_checkpoint_v1(v["checkpoint"], trusted, single_expected_signer=single_id)
                else:
                    with self.assertRaises(iv.ProtocolError) as ctx:
                        iv.verify_signed_checkpoint_v1(v["checkpoint"], trusted, single_expected_signer=single_id)
                    self.assertEqual(ctx.exception.code, v["expected_error"])

        for v in doc["quorum_vectors"]:
            with self.subTest(cp_quorum=v["id"]):
                trusted = {sid: signers[sid] for sid in v["trusted_signers"]}
                if v["expected_valid"]:
                    got = iv.verify_quorum_checkpoint_v1(v["checkpoint"], trusted, v["threshold"])
                    self.assertEqual(got, v["expected_verified_signers"])
                else:
                    with self.assertRaises(iv.ProtocolError) as ctx:
                        iv.verify_quorum_checkpoint_v1(v["checkpoint"], trusted, v["threshold"])
                    self.assertEqual(ctx.exception.code, v["expected_error"])

        for v in doc["progression_vectors"]:
            with self.subTest(cp_prog=v["id"]):
                trusted = {sid: signers[sid] for sid in v["trusted_signers"]}
                single_id = v["trusted_signers"][0] if len(v["trusted_signers"]) == 1 else None
                iv.verify_signed_checkpoint_v1(v["previous"], trusted, single_expected_signer=single_id)
                iv.verify_signed_checkpoint_v1(v["candidate"], trusted, single_expected_signer=single_id)
                got_err = iv.verify_checkpoint_v1_progression(v["previous"]["payload"], v["candidate"]["payload"])
                if v["expected_valid"]:
                    self.assertIsNone(got_err)
                else:
                    self.assertEqual(got_err, v["expected_error"])

    def test_state_commitment_v1_all_vectors(self):
        doc = load_json("state-commitment-v1-vectors.json")
        self.assertEqual(iv.empty_merkle_root().hex(), doc["empty_merkle_root_hex"])

        for v in doc["snapshot_commitment_vectors"]:
            with self.subTest(snapshot=v["id"]):
                snap_copy = copy.deepcopy(v["snapshot"])
                if v["operation"] == "build":
                    if v["expected_valid"]:
                        got = iv.compute_state_commitment(snap_copy)
                        self.assertEqual(got, v["expected_commitment"])
                        if "canonical_commitment_preimage_hex" in v:
                            self.assertEqual(
                                iv.canonical_state_commitment_bytes(got).hex(),
                                v["canonical_commitment_preimage_hex"],
                            )
                        self.assertEqual(snap_copy, v["snapshot"], "compute_state_commitment mutated input")
                    else:
                        with self.assertRaises(iv.ProtocolError) as ctx:
                            iv.compute_state_commitment(snap_copy)
                        self.assertEqual(ctx.exception.code, v["expected_error"])
                else:
                    if v["expected_valid"]:
                        iv.verify_state_commitment(snap_copy, v["expected_commitment"])
                    else:
                        with self.assertRaises(iv.ProtocolError) as ctx:
                            iv.verify_state_commitment(snap_copy, v["expected_commitment"])
                        self.assertEqual(ctx.exception.code, v["expected_error"])

        for v in doc["merkle_inclusion_vectors"]:
            with self.subTest(inclusion=v["id"]):
                leaves = [bytes.fromhex(h) for h in v["leaves_hex"]]
                self.assertEqual(iv.merkle_root(leaves).hex(), v["expected_root_hex"])
                if v["expected_valid"]:
                    iv.verify_inclusion_proof(
                        v["proof"], v["expected_root_hex"], expected_tree_size=v["expected_tree_size"]
                    )
                    recomputed = iv.compute_inclusion_proof(leaves, v["proof"]["leaf_index"])
                    self.assertEqual(recomputed, v["proof"])
                else:
                    with self.assertRaises(iv.ProtocolError) as ctx:
                        iv.verify_inclusion_proof(
                            v["proof"], v["expected_root_hex"], expected_tree_size=v["expected_tree_size"]
                        )
                    self.assertEqual(ctx.exception.code, v["expected_error"])

        for v in doc["merkle_consistency_vectors"]:
            with self.subTest(consistency=v["id"]):
                leaves = [bytes.fromhex(h) for h in v["leaves_hex"]]
                if v["expected_valid"]:
                    iv.verify_consistency_proof(v["proof"])
                    recomputed = iv.compute_consistency_proof(leaves, v["proof"]["old_size"])
                    self.assertEqual(recomputed, v["proof"])
                else:
                    with self.assertRaises(iv.ProtocolError) as ctx:
                        iv.verify_consistency_proof(v["proof"])
                    self.assertEqual(ctx.exception.code, v["expected_error"])

        for v in doc["transition_chain_vectors"]:
            with self.subTest(transition_chain=v["id"]):
                if v["expected_valid"]:
                    iv.verify_transition_chain(
                        v["genesis_commitment_hash"], v["context"], v["transitions"]
                    )
                    if "canonical_transition_preimages_hex" in v:
                        got_preimages = [
                            iv.canonical_transition_bytes(tr).hex() for tr in v["transitions"]
                        ]
                        self.assertEqual(got_preimages, v["canonical_transition_preimages_hex"])
                else:
                    with self.assertRaises(iv.ProtocolError) as ctx:
                        iv.verify_transition_chain(
                            v["genesis_commitment_hash"], v["context"], v["transitions"]
                        )
                    self.assertEqual(ctx.exception.code, v["expected_error"])

    def test_checkpoint_bundle_v1_all_vectors(self):
        doc = load_json("checkpoint-bundle-v1-vectors.json")
        self.assertEqual(doc["domain_prefix"].encode("utf-8").hex(), doc["domain_prefix_hex"])
        signers = {s["signer_id"]: s["public_hex"] for s in doc["signers"]}

        for v in doc["preimage_vectors"]:
            with self.subTest(bundle_preimage=v["id"]):
                raw = iv.canonical_checkpoint_bundle_v1_bytes(v["payload"])
                self.assertEqual(raw.hex(), v["canonical_preimage_hex"])
                self.assertEqual(iv.compute_bundle_hash(v["payload"]), v["bundle_hash"])
                self.assertEqual(hashlib.sha256(raw).hexdigest(), v["bundle_hash"])

        for v in doc["payload_validation_vectors"]:
            with self.subTest(bundle_payload=v["id"]):
                got = iv.validate_checkpoint_bundle_payload(v["payload"])
                if v["expected_valid"]:
                    self.assertIsNone(got)
                else:
                    self.assertEqual(got, v["expected_error"])

        for v in doc["single_signer_vectors"]:
            with self.subTest(bundle_single=v["id"]):
                trusted = {sid: signers[sid] for sid in v["trusted_signers"]}
                single_id = v["trusted_signers"][0] if len(v["trusted_signers"]) == 1 else None
                if v["expected_valid"]:
                    iv.verify_signed_bundle_v1(v["bundle"], trusted, single_expected_signer=single_id)
                else:
                    with self.assertRaises(iv.ProtocolError) as ctx:
                        iv.verify_signed_bundle_v1(v["bundle"], trusted, single_expected_signer=single_id)
                    self.assertEqual(ctx.exception.code, v["expected_error"])

        for v in doc["quorum_vectors"]:
            with self.subTest(bundle_quorum=v["id"]):
                trusted = {sid: signers[sid] for sid in v["trusted_signers"]}
                if v["expected_valid"]:
                    got = iv.verify_quorum_bundle_v1(v["bundle"], trusted, v["threshold"])
                    self.assertEqual(got, v["expected_verified_signers"])
                else:
                    with self.assertRaises(iv.ProtocolError) as ctx:
                        iv.verify_quorum_bundle_v1(v["bundle"], trusted, v["threshold"])
                    self.assertEqual(ctx.exception.code, v["expected_error"])

        for v in doc["progression_vectors"]:
            with self.subTest(bundle_prog=v["id"]):
                trusted = {sid: signers[sid] for sid in v["trusted_signers"]}
                # Verify Ed25519 signatures on BOTH previous and candidate unconditionally!
                iv.verify_ed25519_strict(
                    trusted[v["previous"]["signer_id"]],
                    iv.canonical_checkpoint_bundle_v1_bytes(v["previous"]["payload"]),
                    v["previous"]["signature_hex"],
                )
                iv.verify_ed25519_strict(
                    trusted[v["candidate"]["signer_id"]],
                    iv.canonical_checkpoint_bundle_v1_bytes(v["candidate"]["payload"]),
                    v["candidate"]["signature_hex"],
                )
                got_err = iv.verify_bundle_progression(v["previous"]["payload"], v["candidate"]["payload"])
                if v["expected_valid"]:
                    self.assertIsNone(got_err)
                else:
                    self.assertEqual(got_err, v["expected_error"])

    def test_admin_transitions_v1_all_vectors_and_result_schema(self):
        doc = load_json("admin-transitions-v1-vectors.json")
        self.assertGreaterEqual(len(doc["vectors"]), 20)
        seen_ids = set()

        for v in doc["vectors"]:
            self.assertNotIn(v["id"], seen_ids)
            seen_ids.add(v["id"])
            with self.subTest(admin_vector=v["id"]):
                res = iv.verify_admin_transitions(v["evidence"])
                iv.validate_verification_result(res)
                self.assertEqual(res["ok"], v["expected_ok"])
                self.assertEqual(res["guarantee_level"], v["expected_guarantee_level"])
                self.assertEqual(sorted(res["failure_summary"].keys()), sorted(v["expected_failure_codes"]))

    def test_ledger_snapshot_verification_and_result_schema(self):
        # 1. Valid snapshot with credit witnesses, audit chain, and account digest.
        valid_snap = build_valid_ledger_snapshot()
        res = iv.verify_ledger_snapshot(valid_snap)
        iv.validate_verification_result(res)
        self.assertTrue(res["ok"])
        self.assertEqual(res["guarantee_level"], "self_consistent_only")
        self.assertEqual(res["historical_limit_coverage"]["status"], "complete")
        self.assertEqual(res["historical_limit_coverage"]["checked_debits"], 1)

        # 2. Tamper controls emitting real verification.result.v1 JSON.
        controls = [
            ("balance_mismatch_and_conservation", lambda s: s["accounts"][1].update(balance=-149), {"E_BALANCE_MISMATCH", "E_CONSERVATION_VIOLATION"}),
            ("balance_overflow_2pow62", lambda s: s["accounts"][1].update(balance=iv.MAX_BALANCE + 1), {"E_BALANCE_BOUND_EXCEEDED"}),
            ("forbidden_accepted_status", lambda s: s["transactions"][0].update(status="accepted"), {"E_DOUBLE_ENTRY_VIOLATION"}),
            ("missing_credit_witness", lambda s: s["credit_witnesses"].clear(), {"E_CREDIT_WITNESS_INVALID"}),
            ("credit_limit_breached", lambda s: (s["policies"][0].update(default_credit_limit=100), s["credit_witnesses"][0].update(effective_limit=100)), {"E_CREDIT_LIMIT_VIOLATION"}),
            ("audit_delimiter_violation", lambda s: (s["audit_events"][0].update(reason="bad\x1fsep"), s["audit_events"][0].update(hash=iv.audit_hash_v1(s["audit_events"][0])), s["audit_head"].update(hash=s["audit_events"][0]["hash"])), {"E_AUDIT_DELIMITER_VIOLATION"}),
        ]
        for name, mutate, want_codes in controls:
            with self.subTest(snapshot_control=name):
                bad = copy.deepcopy(valid_snap)
                mutate(bad)
                bad_res = iv.verify_ledger_snapshot(bad)
                iv.validate_verification_result(bad_res)
                self.assertFalse(bad_res["ok"])
                self.assertEqual(bad_res["guarantee_level"], "failed")
                self.assertTrue(want_codes <= set(bad_res["failure_summary"].keys()), (name, bad_res["failure_summary"]))

    def test_verification_flows_graph_invariants_and_controls(self):
        doc = load_json("verification-flows.json")
        res_schema = load_json("verification-result.schema.json")
        valid_codes = set(res_schema["$defs"]["FailureCode"]["enum"])

        ids = [f["id"] for f in doc["flows"]]
        self.assertEqual(len(ids), len(set(ids)))
        self.assertEqual(
            set(ids),
            {
                "offline_snapshot_verification",
                "external_checkpoint_anchoring",
                "equivocation_detection",
                "selective_disclosure_verification",
                "admin_transition_audit",
            },
        )
        for flow in doc["flows"]:
            with self.subTest(flow=flow["id"]):
                verify_flow_graph(flow)
                self.assertTrue(set(flow["failure_codes"]) <= valid_codes)

        # Negative controls on verify_flow_graph.
        base = copy.deepcopy(doc["flows"][0])

        bad_unreachable = copy.deepcopy(base)
        bad_unreachable["nodes"].append({"id": "orphan_node", "label": "Orphan", "kind": "check"})
        with self.assertRaisesRegex(ValueError, "unreachable"):
            verify_flow_graph(bad_unreachable)

        bad_dangling = copy.deepcopy(base)
        bad_dangling["edges"][0]["to"] = "nonexistent_node"
        with self.assertRaisesRegex(ValueError, "dangling"):
            verify_flow_graph(bad_dangling)

        bad_nondet = copy.deepcopy(base)
        bad_nondet["edges"].append(copy.deepcopy(bad_nondet["edges"][0]))
        with self.assertRaisesRegex(ValueError, "non-deterministic"):
            verify_flow_graph(bad_nondet)

        bad_term_exit = copy.deepcopy(base)
        term = bad_term_exit["terminal_nodes"][0]
        bad_term_exit["edges"].append(
            {"from": term, "to": bad_term_exit["entry_node"], "condition": "loop", "outcome": "proceed"}
        )
        with self.assertRaisesRegex(ValueError, "terminal node"):
            verify_flow_graph(bad_term_exit)


if __name__ == "__main__":
    unittest.main()
