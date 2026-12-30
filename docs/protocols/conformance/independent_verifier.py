"""Language-independent executable Python reference verifier for Circula protocols.

Implements Circula's core integrity, commitment, Merkle proof, checkpoint,
multi-scope checkpoint bundle, ledger snapshot, and administrative governance
verification algorithms using ONLY the Python standard library plus ``jsonschema``
(zero Go, Rust, or external cryptographic library dependencies).

Covered specifications:
  - CPS-002 §9.1: Offline ledger snapshot reconciliation, exact arbitrary-precision
    conservation, reversal accounting, and historical credit-limit witness replay
  - CPS-011 / SEC-011: Dual-control adjustments, 24h rolling cap, 24h tenure
  - CPS-012 / AUD4-F02: Dispute reviewer independence, 72h recovery cooldown,
    bidirectional credential-resetter conflicts
  - CPS-013 §2-3: AuditHash v1 (0x1F framing), audit chain & audit_heads checks,
    and 0x1F/',' delimiter violation detection
  - CPS-013 §6.2-6.4: circula.checkpoint.v1 canonical binary framing, strict
    RFC 8032 Ed25519 signature + M-of-N quorum verification, and monotonic
    rollback/equivocation progression
  - CPS-013 §6.5: circula.checkpoint.bundle.v1 multi-scope binary framing,
    ComputeBundleHash, hash-chain continuity, tenant-deletion detection, and
    per-scope rollback/equivocation progression
  - State Commitment v1 (internal/statecommit): RFC 6962 SHA-256 Merkle trees,
    inclusion proofs, consistency proofs, canonical StateCommitment roots, and
    authenticated LedgerTransition chains
  - DOM-030 / DOM-031 / DEC-050 / SEC-013: Policy continuity/bounds & break-glass
"""

from __future__ import annotations

import hashlib
import hmac
import re
import struct
from pathlib import Path
from typing import Any, Mapping, Sequence

from jsonschema import Draft202012Validator

from reference import strict_json

PROTO_DIR = Path(__file__).resolve().parent.parent

# --- Protocol constants matching internal/domain, internal/statecommit, internal/verifyevidence ---

PROTOCOL_VERSION_V1 = "1.0.0"
EVIDENCE_SCHEMA_VERSION = "circula.verification.evidence.v1"
RESULT_SCHEMA_VERSION = "circula.verification.result.v1"

DOMAIN_CHECKPOINT_V1 = b"circula.checkpoint.v1\n"
DOMAIN_CHECKPOINT_BUNDLE_V1 = b"circula.checkpoint.bundle.v1\n"
DOMAIN_STATE_COMMITMENT_V1 = b"circula.state.commitment.v1\n"
DOMAIN_LEDGER_TRANSITION_V1 = b"circula.ledger.transition.v1\n"
DOMAIN_STATE_CHECKPOINT_V1 = b"circula.state.checkpoint.v1\n"

DOMAIN_MERKLE_LEAF_V1 = b"\x00"
DOMAIN_MERKLE_NODE_V1 = b"\x01"
MERKLE_DOMAIN_ACCOUNT_V1 = "circula.merkle.account.v1\n"
MERKLE_DOMAIN_ENTRY_V1 = "circula.merkle.entry.v1\n"
MERKLE_DOMAIN_AUDIT_V1 = "circula.merkle.audit.v1\n"
MERKLE_DOMAIN_EMPTY_V1 = "circula.merkle.empty.v1\n"

MAX_BALANCE = 1 << 62
MAX_POLICY_AMOUNT = 1 << 50
MAX_DECIMALS = 4
MAX_PROPOSAL_EXPIRY_DAYS = 365
MAX_DISPUTE_WINDOW_DAYS = 3650

ROLLING_CAP_WINDOW_MS = 24 * 60 * 60 * 1000
NEW_ADMIN_APPROVAL_DELAY_MS = 24 * 60 * 60 * 1000
BREAK_GLASS_MAX_DURATION_MS = 4 * 60 * 60 * 1000
CREDENTIAL_RECOVERY_COOLDOWN_MS = 72 * 60 * 60 * 1000

WARN_LOCAL_HASH_CHAIN_ONLY = (
    "local hash chain alone does not prevent a malicious operator with database "
    "write access from rewriting history; supply externally retained checkpoints "
    "for rollback and equivocation resistance"
)

_HEX16_RE = re.compile(r"^[0-9a-f]{16}$")
_HEX64_RE = re.compile(r"^[0-9a-f]{64}$")
_HEX128_RE = re.compile(r"^[0-9a-f]{128}$")

_VALID_PERSISTED_TX_STATUSES = frozenset(
    {"proposed", "completed", "declined", "cancelled", "expired", "disputed", "reversed"}
)
_POSTED_TX_STATUSES = frozenset({"completed", "disputed", "reversed"})
_VALID_TX_KINDS = frozenset({"trade", "reversal", "adjustment", "grant"})

_FORBIDDEN_BG_EXACT_ACTIONS = frozenset(
    {
        "member.erased",
        "member.anonymised",
        "account.limit_changed",
        "person.password_reset",
        "person.recovered",
    }
)
_FORBIDDEN_BG_PREFIXES = (
    "transaction.",
    "adjustment.",
    "reversal.",
    "policy.",
    "credit_limit.",
    "dual_control.",
)


class ProtocolError(Exception):
    """Structured fail-closed protocol verification error."""

    def __init__(self, code: str, message: str) -> None:
        super().__init__(f"{code}: {message}")
        self.code = code
        self.message = message


def is_lower_hex_16(value: Any) -> bool:
    return isinstance(value, str) and bool(_HEX16_RE.match(value))


def is_lower_hex_64(value: Any) -> bool:
    return isinstance(value, str) and bool(_HEX64_RE.match(value))


def is_lower_hex_128(value: Any) -> bool:
    return isinstance(value, str) and bool(_HEX128_RE.match(value))


def _ct_equal_str(a: str, b: str) -> bool:
    return hmac.compare_digest(a.encode("utf-8"), b.encode("utf-8"))


def _ct_equal_bytes(a: bytes, b: bytes) -> bool:
    return hmac.compare_digest(a, b)


def _pack_string(s: str) -> bytes:
    raw = s.encode("utf-8")
    return struct.pack(">Q", len(raw)) + raw


def _pack_bytes(b: bytes) -> bytes:
    return struct.pack(">Q", len(b)) + b


def _pack_i64(v: int) -> bytes:
    if isinstance(v, bool) or not isinstance(v, int):
        raise ProtocolError("ErrInputInvalid", f"expected int64, got {type(v).__name__}")
    return struct.pack(">q", v)


def _pack_u64(v: int) -> bytes:
    if isinstance(v, bool) or not isinstance(v, int) or v < 0:
        raise ProtocolError("ErrInputInvalid", f"expected uint64, got {v!r}")
    return struct.pack(">Q", v)


def _pack_bool(v: bool) -> bytes:
    return b"\x01" if v else b"\x00"


def _to_digest32(v: bytes | str, label: str = "digest") -> bytes:
    if isinstance(v, bytes):
        if len(v) != 32:
            raise ProtocolError("ErrInvalidMerkleProof", f"{label} must be 32 bytes")
        return v
    if isinstance(v, str) and is_lower_hex_64(v):
        return bytes.fromhex(v)
    raise ProtocolError("ErrInvalidMerkleProof", f"{label} must be 32 bytes or 64 lowercase hex")


# =============================================================================
# 1. Pure-Python Strict RFC 8032 Ed25519 Verification (Zero External Crypto Deps)
# =============================================================================

_ED_P = (1 << 255) - 19
_ED_L = (1 << 252) + 27742317777372353535851937790883648493
_ED_D = (-121665 * pow(121666, _ED_P - 2, _ED_P)) % _ED_P
_ED_I = pow(2, (_ED_P - 1) // 4, _ED_P)
_ED_K = (2 * _ED_D) % _ED_P


def _ed_recover_x(y: int, sign: int) -> int | None:
    if y >= _ED_P:
        return None
    y2 = (y * y) % _ED_P
    u = (y2 - 1) % _ED_P
    v = (_ED_D * y2 + 1) % _ED_P
    v3 = (v * v * v) % _ED_P
    v7 = (v3 * v3 * v) % _ED_P
    x = (u * v3 * pow((u * v7) % _ED_P, (_ED_P - 5) // 8, _ED_P)) % _ED_P
    vx2 = (v * x * x) % _ED_P
    if vx2 == u:
        pass
    elif vx2 == (-u) % _ED_P:
        x = (x * _ED_I) % _ED_P
    else:
        return None
    if x == 0 and sign == 1:
        return None
    if (x & 1) != sign:
        x = _ED_P - x
    return x


def _ed_point_add(
    p1: tuple[int, int, int, int], p2: tuple[int, int, int, int]
) -> tuple[int, int, int, int]:
    x1, y1, z1, t1 = p1
    x2, y2, z2, t2 = p2
    a = ((y1 - x1) * (y2 - x2)) % _ED_P
    b = ((y1 + x1) * (y2 + x2)) % _ED_P
    c = (t1 * _ED_K * t2) % _ED_P
    d = (2 * z1 * z2) % _ED_P
    e = (b - a) % _ED_P
    f = (d - c) % _ED_P
    g = (d + c) % _ED_P
    h = (b + a) % _ED_P
    return ((e * f) % _ED_P, (g * h) % _ED_P, (f * g) % _ED_P, (e * h) % _ED_P)


def _ed_point_double(p: tuple[int, int, int, int]) -> tuple[int, int, int, int]:
    x1, y1, z1, _ = p
    a = (x1 * x1) % _ED_P
    b = (y1 * y1) % _ED_P
    c = (2 * z1 * z1) % _ED_P
    h = (a + b) % _ED_P
    e = (h - ((x1 + y1) * (x1 + y1))) % _ED_P
    g = (a - b) % _ED_P
    f = (c + g) % _ED_P
    return ((e * f) % _ED_P, (g * h) % _ED_P, (f * g) % _ED_P, (e * h) % _ED_P)


def _ed_scalar_mul(p: tuple[int, int, int, int], s: int) -> tuple[int, int, int, int]:
    q = (0, 1, 1, 0)
    cur = p
    while s > 0:
        if s & 1:
            q = _ed_point_add(q, cur)
        cur = _ed_point_double(cur)
        s >>= 1
    return q


def _ed_points_equal(p1: tuple[int, int, int, int], p2: tuple[int, int, int, int]) -> bool:
    x1, y1, z1, _ = p1
    x2, y2, z2, _ = p2
    return ((x1 * z2 - x2 * z1) % _ED_P == 0) and ((y1 * z2 - y2 * z1) % _ED_P == 0)


def _ed_is_identity(p: tuple[int, int, int, int]) -> bool:
    x, y, z, _ = p
    return (x % _ED_P == 0) and ((y - z) % _ED_P == 0)


_ED_BY = (4 * pow(5, _ED_P - 2, _ED_P)) % _ED_P
_ED_BX = _ed_recover_x(_ED_BY, 0)
assert _ED_BX is not None
_ED_B = (_ED_BX, _ED_BY, 1, (_ED_BX * _ED_BY) % _ED_P)


def _ed_decode_point_strict(raw: bytes) -> tuple[int, int, int, int] | None:
    """Strictly decode a 32-byte compressed Edwards25519 point.

    Rejects non-canonical y >= 2^255 - 19, off-curve encodings, non-canonical
    x=0 with sign=1, and all 8 small-order torsion points (8*P == O).
    """
    if len(raw) != 32:
        return None
    y_bytes = bytearray(raw)
    sign = (y_bytes[31] >> 7) & 1
    y_bytes[31] &= 0x7F
    y = int.from_bytes(y_bytes, "little")
    x = _ed_recover_x(y, sign)
    if x is None:
        return None
    pt = (x, y, 1, (x * y) % _ED_P)
    # Reject all torsion points of order 1, 2, 4, or 8.
    eight_p = _ed_point_double(_ed_point_double(_ed_point_double(pt)))
    if _ed_is_identity(eight_p):
        return None
    return pt


def validate_ed25519_public_key(pub_bytes: bytes | str) -> bytes:
    """Validate a canonical, non-small-order Ed25519 public key."""
    if isinstance(pub_bytes, str):
        if len(pub_bytes) != 64:
            raise ProtocolError("InvalidPublicKey", "public key hex must be 64 characters")
        try:
            raw = bytes.fromhex(pub_bytes)
        except ValueError as exc:
            raise ProtocolError("InvalidPublicKey", "invalid hex encoding") from exc
    else:
        raw = pub_bytes
    if len(raw) != 32 or _ed_decode_point_strict(raw) is None:
        raise ProtocolError("InvalidPublicKey", "non-canonical, off-curve, or small-order public key")
    return raw


def verify_ed25519_strict(pub_bytes: bytes | str, message: bytes, sig_bytes: bytes | str) -> None:
    """Perform strict RFC 8032 Ed25519 verification matching Go statecommit.VerifyStrict."""
    pub = validate_ed25519_public_key(pub_bytes)
    if isinstance(sig_bytes, str):
        if len(sig_bytes) != 128:
            raise ProtocolError("InvalidSignatureEncoding", "signature hex must be 128 characters")
        try:
            sig = bytes.fromhex(sig_bytes)
        except ValueError as exc:
            raise ProtocolError("InvalidSignatureEncoding", "invalid signature hex") from exc
    else:
        sig = sig_bytes
    if len(sig) != 64:
        raise ProtocolError("InvalidSignatureEncoding", "signature must be 64 bytes")

    r_bytes = sig[:32]
    s_int = int.from_bytes(sig[32:], "little")
    if s_int >= _ED_L:
        raise ProtocolError("InvalidSignature", "non-canonical Ed25519 scalar S >= L")

    a_pt = _ed_decode_point_strict(pub)
    r_pt = _ed_decode_point_strict(r_bytes)
    if a_pt is None:
        raise ProtocolError("InvalidPublicKey", "invalid public key")
    if r_pt is None:
        raise ProtocolError("InvalidSignature", "non-canonical or small-order signature R component")

    k = int.from_bytes(hashlib.sha512(r_bytes + pub + message).digest(), "little") % _ED_L
    lhs = _ed_scalar_mul(_ED_B, s_int)
    rhs = _ed_point_add(r_pt, _ed_scalar_mul(a_pt, k))
    if not _ed_points_equal(lhs, rhs):
        raise ProtocolError("InvalidSignature", "Ed25519 signature verification failed")


# =============================================================================
# 2. VerificationResult Builder & Schema Validation
# =============================================================================

_RESULT_VALIDATOR_CACHE: Draft202012Validator | None = None


def get_verification_result_validator() -> Draft202012Validator:
    global _RESULT_VALIDATOR_CACHE
    if _RESULT_VALIDATOR_CACHE is None:
        schema = strict_json((PROTO_DIR / "verification-result.schema.json").read_bytes())
        Draft202012Validator.check_schema(schema)
        _RESULT_VALIDATOR_CACHE = Draft202012Validator(schema)
    return _RESULT_VALIDATOR_CACHE


def validate_verification_result(result: dict[str, Any]) -> None:
    """Validate a circula.verification.result.v1 dictionary against the canonical schema."""
    get_verification_result_validator().validate(result)


class _ResultBuilder:
    def __init__(self) -> None:
        self.ok = True
        self.guarantee_level = "self_consistent_only"
        self.failure_summary: dict[str, int] = {}
        self.failures: list[dict[str, Any]] = []
        self.checks_executed: list[str] = []
        self.trust_assumptions: list[str] = []
        self.residual_risks: list[str] = []
        self.account_digest: dict[str, Any] | None = None
        self.stats: dict[str, int] = {}
        self.historical_limit_coverage: dict[str, Any] | None = None

    def add_check(self, name: str) -> None:
        if name and name not in self.checks_executed:
            self.checks_executed.append(name)

    def add_trust_assumption(self, msg: str) -> None:
        if msg and msg not in self.trust_assumptions:
            self.trust_assumptions.append(msg)

    def add_residual_risk(self, msg: str) -> None:
        if msg and msg not in self.residual_risks:
            self.residual_risks.append(msg)

    def add_failure(
        self,
        code: str,
        category: str,
        severity: str,
        scope: str,
        entity_type: str,
        entity_id: str,
        invariant: str,
        message: str,
    ) -> None:
        self.ok = False
        self.guarantee_level = "failed"
        self.failure_summary[code] = self.failure_summary.get(code, 0) + 1
        self.failures.append(
            {
                "code": code,
                "category": category,
                "severity": severity,
                "scope": scope,
                "entity_type": entity_type,
                "entity_id": entity_id,
                "invariant": invariant,
                "message": message,
            }
        )

    def merge(self, other: dict[str, Any]) -> None:
        for c in other.get("checks_executed", []):
            self.add_check(c)
        for ta in other.get("trust_assumptions", []):
            self.add_trust_assumption(ta)
        for rr in other.get("residual_risks", []):
            self.add_residual_risk(rr)
        for f in other.get("failures", []):
            self.add_failure(
                f["code"],
                f["category"],
                f["severity"],
                f["scope"],
                f["entity_type"],
                f["entity_id"],
                f["invariant"],
                f["message"],
            )
        if other.get("account_digest") is not None and self.account_digest is None:
            self.account_digest = dict(other["account_digest"])
        if other.get("historical_limit_coverage") is not None:
            oc = other["historical_limit_coverage"]
            if self.historical_limit_coverage is None:
                self.historical_limit_coverage = dict(oc)
            else:
                for k in ("checked_debits", "system_debits", "legacy_unverified_debits", "unverifiable_debits"):
                    self.historical_limit_coverage[k] += oc[k]
                if (
                    self.historical_limit_coverage["legacy_unverified_debits"] > 0
                    or self.historical_limit_coverage["unverifiable_debits"] > 0
                ):
                    self.historical_limit_coverage["status"] = "partial"
        for k, v in other.get("stats", {}).items():
            self.stats[k] = self.stats.get(k, 0) + v

    def finalize(self, ok_level: str = "self_consistent_only") -> dict[str, Any]:
        if not self.checks_executed:
            self.add_check("verification.input_validation")
        if not self.trust_assumptions:
            self.add_trust_assumption(
                "offline verification evaluates only the supplied evidence artifacts under fail-closed protocol rules"
            )
        if self.failures or not self.ok:
            self.ok = False
            self.guarantee_level = "failed"
        else:
            self.ok = True
            self.guarantee_level = ok_level
        out: dict[str, Any] = {
            "schema_version": RESULT_SCHEMA_VERSION,
            "ok": self.ok,
            "guarantee_level": self.guarantee_level,
            "failure_summary": dict(self.failure_summary),
            "failures": list(self.failures),
            "checks_executed": list(self.checks_executed),
            "trust_assumptions": list(self.trust_assumptions),
            "residual_risks": list(self.residual_risks),
        }
        if self.account_digest is not None:
            out["account_digest"] = self.account_digest
        if self.stats:
            out["stats"] = dict(self.stats)
        if self.historical_limit_coverage is not None:
            out["historical_limit_coverage"] = self.historical_limit_coverage
        return out


def _scope_label(net_id: str) -> str:
    return "platform" if net_id == "" else net_id


# =============================================================================
# 3. CPS-013 §2-3 Audit Hash Chain & Delimiter Verification
# =============================================================================

_AUDIT_DELIM_FIELDS = (
    "prev_hash",
    "id",
    "network_id",
    "actor_type",
    "actor_id",
    "action",
    "target_type",
    "target_id",
    "request_id",
    "idem_ref",
    "summary_before",
    "summary_after",
    "reason",
)


def audit_hash_v1(event: Mapping[str, Any]) -> str:
    """Compute byte-exact CPS-013 §2.1 SHA-256 AuditHash over 16 0x1F-delimited fields.

    Does not mutate ``event`` or ``event['subject_ids']``.
    """
    subjects = sorted(event.get("subject_ids") or [], key=lambda s: s.encode("utf-8"))
    parts = [
        event.get("prev_hash", ""),
        event.get("id", ""),
        event.get("network_id", ""),
        str(event["seq"]),
        str(event["occurred_at_unix_ms"]),
        event.get("actor_type", ""),
        event.get("actor_id", ""),
        event.get("action", ""),
        event.get("target_type", ""),
        event.get("target_id", ""),
        event.get("request_id", ""),
        event.get("idem_ref", ""),
        event.get("summary_before", ""),
        event.get("summary_after", ""),
        event.get("reason", ""),
        ",".join(subjects),
    ]
    return hashlib.sha256("\x1f".join(parts).encode("utf-8")).hexdigest()


def find_audit_delimiter_violation(event: Mapping[str, Any]) -> str:
    """Return the first field containing forbidden 0x1F or ',' (in subject_ids), else ''."""
    for name in _AUDIT_DELIM_FIELDS:
        if "\x1f" in str(event.get(name, "")):
            return name
    for subj in event.get("subject_ids") or []:
        if "\x1f" in subj or "," in subj:
            return "subject_ids"
    return ""


def verify_audit_chain(
    events: Sequence[Mapping[str, Any]],
    head: Mapping[str, Any] | None = None,
    legacy_without_head: bool = False,
    scope_network_id: str | None = None,
) -> dict[str, Any]:
    """Verify an audit event chain, delimiters, and audit_heads record.

    Emits a schema-valid ``circula.verification.result.v1`` result dictionary.
    """
    res = _ResultBuilder()
    if scope_network_id is None:
        if events:
            scope_net_id = str(events[0].get("network_id", ""))
        elif head is not None and "network_id" in head:
            scope_net_id = str(head.get("network_id", ""))
        else:
            scope_net_id = ""
    else:
        scope_net_id = scope_network_id
    scope = _scope_label(scope_net_id)

    res.add_check("audit.hash_chain_and_delimiters")
    res.add_trust_assumption(WARN_LOCAL_HASH_CHAIN_ONLY)

    after = 0
    prev = ""
    for ev in events:
        entity_id = ev.get("id") or f"{scope}:{ev['seq']}"
        if ev.get("network_id", "") != scope_net_id:
            res.add_failure(
                "E_AUDIT_CHAIN_BROKEN",
                "audit",
                "critical",
                scope,
                "audit_event",
                entity_id,
                "CPS-013",
                f"audit event {entity_id} has network_id {ev.get('network_id')!r}, expected {scope_net_id!r}",
            )
        bad_field = find_audit_delimiter_violation(ev)
        if bad_field:
            res.add_failure(
                "E_AUDIT_DELIMITER_VIOLATION",
                "audit",
                "critical",
                scope,
                "audit_event",
                entity_id,
                "CPS-013§2.2",
                f"audit event {entity_id} contains forbidden framing delimiter in field {bad_field}",
            )
        if ev["seq"] != after + 1:
            res.add_failure(
                "E_AUDIT_SEQUENCE_GAP",
                "audit",
                "critical",
                scope,
                "audit_event",
                entity_id,
                "DAT-030",
                f"audit sequence gap: got seq {ev['seq']}, expected {after + 1}",
            )
        if not _ct_equal_str(ev.get("prev_hash", ""), prev):
            res.add_failure(
                "E_AUDIT_CHAIN_BROKEN",
                "audit",
                "critical",
                scope,
                "audit_event",
                entity_id,
                "DAT-030",
                f"audit event {ev['seq']} prev_hash does not match previous event hash",
            )
        want_hash = audit_hash_v1(ev)
        if not _ct_equal_str(want_hash, ev.get("hash", "")):
            res.add_failure(
                "E_AUDIT_HASH_MISMATCH",
                "audit",
                "critical",
                scope,
                "audit_event",
                entity_id,
                "DAT-030",
                f"audit event {ev['seq']} content hash mismatch",
            )
        after = ev["seq"]
        prev = ev.get("hash", "")

    if not legacy_without_head:
        res.add_check("audit.head_consistency")
        if head is None and after > 0:
            res.add_failure(
                "E_AUDIT_HEAD_MISMATCH",
                "audit",
                "critical",
                scope,
                "audit_head",
                scope,
                "SA-09",
                f"audit head missing while chain ends at seq {after}",
            )
        elif head is not None:
            head_net = head.get("network_id", "")
            if head_net != "" and head_net != scope_net_id:
                res.add_failure(
                    "E_AUDIT_HEAD_MISMATCH",
                    "audit",
                    "critical",
                    scope,
                    "audit_head",
                    scope,
                    "SA-09",
                    f"audit head network_id {head_net!r} does not match scope {scope_net_id!r}",
                )
            elif head["seq"] <= 0:
                res.add_failure(
                    "E_AUDIT_HEAD_MISMATCH",
                    "audit",
                    "critical",
                    scope,
                    "audit_head",
                    scope,
                    "SA-09",
                    f"audit head has invalid non-positive seq {head['seq']}",
                )
            elif head["seq"] != after or not _ct_equal_str(head.get("hash", ""), prev):
                res.add_failure(
                    "E_AUDIT_HEAD_MISMATCH",
                    "audit",
                    "critical",
                    scope,
                    "audit_head",
                    scope,
                    "SA-09",
                    f"audit chain ends at seq {after} but recorded head is seq {head['seq']} (or hash differs)",
                )

    res.stats["audit_events"] = len(events)
    return res.finalize("self_consistent_only")


# =============================================================================
# 4. CPS-013 §6.2-6.4 Single-Scope Checkpoint v1
# =============================================================================


def canonical_checkpoint_v1_bytes(payload: Mapping[str, Any]) -> bytes:
    """Encode CPS-013 §6.2 circula.checkpoint.v1 canonical signing preimage."""
    return b"".join(
        [
            DOMAIN_CHECKPOINT_V1,
            _pack_string(payload["network_id"]),
            _pack_i64(payload["audit_seq"]),
            _pack_string(payload["audit_hash"]),
            _pack_i64(payload["ledger_seq"]),
            _pack_i64(payload["backup_seq"]),
            _pack_i64(payload["created_at_ms"]),
        ]
    )


def validate_checkpoint_v1_payload(payload: Mapping[str, Any]) -> str | None:
    if payload["audit_seq"] < 0 or payload["ledger_seq"] < 0 or payload["backup_seq"] < 0:
        return "NegativeSequence"
    if (payload["audit_seq"] == 0) != (payload["audit_hash"] == ""):
        return "InvalidAuditHashState"
    return None


def verify_checkpoint_v1_progression(
    prev: Mapping[str, Any], cand: Mapping[str, Any]
) -> str | None:
    """Verify monotonic progression and constant-time non-equivocation for checkpoint.v1."""
    err = validate_checkpoint_v1_payload(prev)
    if err is not None:
        return err
    err = validate_checkpoint_v1_payload(cand)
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
    if cand["audit_seq"] == prev["audit_seq"] and not _ct_equal_str(
        cand["audit_hash"], prev["audit_hash"]
    ):
        return "AuditHashEquivocation"
    return None


def verify_signed_checkpoint_v1(
    checkpoint: Mapping[str, Any],
    trusted_signers: Mapping[str, bytes | str],
    single_expected_signer: str | None = None,
) -> None:
    """Cryptographically verify a CPS-013 §6.3 SignedCheckpoint using strict Ed25519."""
    signer_id = checkpoint["signer_id"]
    if single_expected_signer is not None and signer_id != single_expected_signer:
        raise ProtocolError("SignerIdMismatch", f"expected {single_expected_signer!r}, got {signer_id!r}")
    if signer_id not in trusted_signers:
        raise ProtocolError("UnknownSigner", f"untrusted signer {signer_id!r}")
    msg = canonical_checkpoint_v1_bytes(checkpoint["payload"])
    verify_ed25519_strict(trusted_signers[signer_id], msg, checkpoint["signature_hex"])


def verify_quorum_checkpoint_v1(
    checkpoint: Mapping[str, Any],
    trusted_signers: Mapping[str, bytes | str],
    threshold: int,
) -> list[str]:
    """Verify a CPS-013 §6.3 M-of-N QuorumCheckpoint strictly (no silent skipping)."""
    if threshold < 1 or threshold > len(trusted_signers):
        raise ProtocolError("InvalidThreshold", f"threshold {threshold} out of range 1..{len(trusted_signers)}")
    msg = canonical_checkpoint_v1_bytes(checkpoint["payload"])
    seen: set[str] = set()
    verified: list[str] = []
    for att in checkpoint["attestations"]:
        sid = att["signer_id"]
        if sid in seen:
            raise ProtocolError("DuplicateSigner", f"duplicate attestation from {sid!r}")
        if sid not in trusted_signers:
            raise ProtocolError("UnknownSigner", f"unknown signer {sid!r}")
        verify_ed25519_strict(trusted_signers[sid], msg, att["signature_hex"])
        seen.add(sid)
        verified.append(sid)
    if len(verified) < threshold:
        raise ProtocolError("InsufficientQuorum", f"verified {len(verified)} < threshold {threshold}")
    return verified


# =============================================================================
# 5. CPS-013 §6.5 Multi-Scope Checkpoint Bundle v1
# =============================================================================


def canonical_checkpoint_bundle_v1_bytes(payload: Mapping[str, Any]) -> bytes:
    """Encode CPS-013 §6.5 circula.checkpoint.bundle.v1 canonical signing preimage.

    Exact wire layout:
      "circula.checkpoint.bundle.v1\\n"
      || U64_BE(len(protocol_version)) || protocol_version
      || U64_BE(len(db_id)) || db_id
      || I64_BE(checkpoint_seq)
      || U64_BE(len(prev_bundle_hash)) || prev_bundle_hash
      || I64_BE(backup_seq)
      || I64_BE(created_at_ms)
      || U64_BE(len(scopes))
      || for each scope in scopes:
           U64_BE(len(scope_id)) || scope_id
           || I64_BE(audit_seq)
           || U64_BE(len(audit_hash)) || audit_hash
           || I64_BE(ledger_seq)
           || U64_BE(len(state_commitment_hash)) || state_commitment_hash
    """
    scopes = payload["scopes"]
    parts = [
        DOMAIN_CHECKPOINT_BUNDLE_V1,
        _pack_string(payload["protocol_version"]),
        _pack_string(payload["db_id"]),
        _pack_i64(payload["checkpoint_seq"]),
        _pack_string(payload["prev_bundle_hash"]),
        _pack_i64(payload["backup_seq"]),
        _pack_i64(payload["created_at_ms"]),
        _pack_u64(len(scopes)),
    ]
    for scope in scopes:
        parts.extend(
            [
                _pack_string(scope["scope_id"]),
                _pack_i64(scope["audit_seq"]),
                _pack_string(scope["audit_hash"]),
                _pack_i64(scope["ledger_seq"]),
                _pack_string(scope["state_commitment_hash"]),
            ]
        )
    return b"".join(parts)


def compute_bundle_hash(payload: Mapping[str, Any]) -> str:
    """Compute lowercase 64-hex SHA-256 hash over canonical_checkpoint_bundle_v1_bytes."""
    return hashlib.sha256(canonical_checkpoint_bundle_v1_bytes(payload)).hexdigest()


def validate_checkpoint_bundle_payload(payload: Mapping[str, Any]) -> str | None:
    """Validate structural invariants of a CheckpointBundlePayload."""
    if not payload.get("protocol_version"):
        return "InvalidDomainContext"
    if payload["checkpoint_seq"] < 1 or payload["backup_seq"] < 0:
        return "NegativeSequence"
    prev_hash = payload["prev_bundle_hash"]
    if payload["checkpoint_seq"] == 1:
        if prev_hash != "":
            return "InvalidPrevBundleHash"
    else:
        if not is_lower_hex_64(prev_hash):
            return "InvalidPrevBundleHash"

    all_scopes_empty = True
    prev_scope_bytes: bytes | None = None
    for sc in payload["scopes"]:
        sc_bytes = sc["scope_id"].encode("utf-8")
        if prev_scope_bytes is not None and sc_bytes <= prev_scope_bytes:
            return "UnsortedOrDuplicateScope"
        prev_scope_bytes = sc_bytes

        if sc["audit_seq"] < 0 or sc["ledger_seq"] < 0:
            return "NegativeSequence"
        if sc["scope_id"] == "" and sc["ledger_seq"] != 0:
            return "InvalidDomainContext"
        if (sc["audit_seq"] == 0) != (sc["audit_hash"] == ""):
            return "InvalidAuditHashState"
        if sc["audit_seq"] > 0 and not is_lower_hex_64(sc["audit_hash"]):
            return "InvalidAuditHashState"
        sch = sc["state_commitment_hash"]
        if sch != "" and not is_lower_hex_64(sch):
            return "InvalidStateCommitmentHash"
        if sc["audit_seq"] != 0 or sc["ledger_seq"] != 0:
            all_scopes_empty = False

    db_id = payload.get("db_id", "")
    if db_id == "":
        if payload["checkpoint_seq"] != 1 or not all_scopes_empty:
            return "InvalidDomainContext"
    elif not is_lower_hex_16(db_id):
        return "InvalidDomainContext"
    return None


def verify_bundle_progression(prev: Mapping[str, Any], cand: Mapping[str, Any]) -> str | None:
    """Verify multi-scope bundle continuity, tenant retention, monotonicity, and non-equivocation."""
    err = validate_checkpoint_bundle_payload(prev)
    if err is not None:
        return err
    err = validate_checkpoint_bundle_payload(cand)
    if err is not None:
        return err

    if prev["protocol_version"] != cand["protocol_version"]:
        return "ProtocolVersionMismatch"
    if prev["db_id"] != "" and not _ct_equal_str(prev["db_id"], cand["db_id"]):
        return "DBIDMismatch"
    if cand["checkpoint_seq"] < prev["checkpoint_seq"]:
        return "CheckpointSeqRollback"
    if cand["backup_seq"] < prev["backup_seq"]:
        return "BackupSeqRollback"

    prev_hash = compute_bundle_hash(prev)
    if cand["checkpoint_seq"] == prev["checkpoint_seq"]:
        if not _ct_equal_str(compute_bundle_hash(cand), prev_hash):
            return "BundleEquivocation"
        return None

    if cand["checkpoint_seq"] == prev["checkpoint_seq"] + 1:
        if not _ct_equal_str(cand["prev_bundle_hash"], prev_hash):
            return "PrevBundleHashMismatch"

    cand_by_scope = {s["scope_id"]: s for s in cand["scopes"]}
    for ps in prev["scopes"]:
        sid = ps["scope_id"]
        if sid not in cand_by_scope:
            return "TenantScopeDeleted"
        cs = cand_by_scope[sid]
        if cs["audit_seq"] < ps["audit_seq"]:
            return "AuditSeqRollback"
        if cs["ledger_seq"] < ps["ledger_seq"]:
            return "LedgerSeqRollback"
        if cs["audit_seq"] == ps["audit_seq"] and not _ct_equal_str(cs["audit_hash"], ps["audit_hash"]):
            return "AuditHashEquivocation"
        if cs["audit_seq"] == ps["audit_seq"] and cs["ledger_seq"] == ps["ledger_seq"]:
            p_comm = ps["state_commitment_hash"]
            c_comm = cs["state_commitment_hash"]
            if p_comm != "" and not _ct_equal_str(c_comm, p_comm):
                return "CommitmentEquivocation"
    return None


def verify_signed_bundle_v1(
    bundle: Mapping[str, Any],
    trusted_signers: Mapping[str, bytes | str],
    single_expected_signer: str | None = None,
) -> None:
    """Cryptographically verify a single-signer SignedCheckpointBundle strictly (auth-first)."""
    signer_id = bundle["signer_id"]
    if single_expected_signer is not None and signer_id != single_expected_signer:
        raise ProtocolError("SignerIdMismatch", f"expected {single_expected_signer!r}, got {signer_id!r}")
    if signer_id not in trusted_signers:
        raise ProtocolError("UnknownSigner", f"untrusted signer {signer_id!r}")
    msg = canonical_checkpoint_bundle_v1_bytes(bundle["payload"])
    verify_ed25519_strict(trusted_signers[signer_id], msg, bundle["signature_hex"])
    err = validate_checkpoint_bundle_payload(bundle["payload"])
    if err is not None:
        raise ProtocolError(err, f"invalid bundle payload: {err}")


def verify_quorum_bundle_v1(
    bundle: Mapping[str, Any],
    trusted_signers: Mapping[str, bytes | str],
    threshold: int,
) -> list[str]:
    """Verify an M-of-N QuorumCheckpointBundle strictly (auth-first)."""
    if threshold < 1 or threshold > len(trusted_signers):
        raise ProtocolError("InvalidThreshold", f"threshold {threshold} out of range 1..{len(trusted_signers)}")
    msg = canonical_checkpoint_bundle_v1_bytes(bundle["payload"])
    seen: set[str] = set()
    verified: list[str] = []
    for att in bundle["attestations"]:
        sid = att["signer_id"]
        if sid in seen:
            raise ProtocolError("DuplicateSigner", f"duplicate attestation from {sid!r}")
        if sid not in trusted_signers:
            raise ProtocolError("UnknownSigner", f"unknown signer {sid!r}")
        verify_ed25519_strict(trusted_signers[sid], msg, att["signature_hex"])
        seen.add(sid)
        verified.append(sid)
    if len(verified) < threshold:
        raise ProtocolError("InsufficientQuorum", f"verified {len(verified)} < threshold {threshold}")
    err = validate_checkpoint_bundle_payload(bundle["payload"])
    if err is not None:
        raise ProtocolError(err, f"invalid bundle payload: {err}")
    return verified


# =============================================================================
# 6. RFC 6962 SHA-256 Merkle Tree (matching internal/statecommit/merkle.go)
# =============================================================================


def empty_merkle_root() -> bytes:
    """Return SHA-256(0x00 || 'circula.merkle.empty.v1\\n')."""
    return hashlib.sha256(DOMAIN_MERKLE_LEAF_V1 + MERKLE_DOMAIN_EMPTY_V1.encode("utf-8")).digest()


def merkle_hash_leaf(domain: str | bytes, payload: bytes) -> bytes:
    """Compute SHA-256(0x00 || domain || payload)."""
    dom = domain.encode("utf-8") if isinstance(domain, str) else domain
    return hashlib.sha256(DOMAIN_MERKLE_LEAF_V1 + dom + payload).digest()


def merkle_hash_node(left: bytes, right: bytes) -> bytes:
    """Compute SHA-256(0x01 || left || right)."""
    if len(left) != 32 or len(right) != 32:
        raise ProtocolError("ErrInvalidMerkleProof", "Merkle node children must be 32 bytes")
    return hashlib.sha256(DOMAIN_MERKLE_NODE_V1 + left + right).digest()


def _largest_power_of_two_less_than(n: int) -> int:
    return 1 << ((n - 1).bit_length() - 1)


def _is_power_of_two(n: int) -> bool:
    return n > 0 and (n & (n - 1)) == 0


def merkle_root(leaves: Sequence[bytes]) -> bytes:
    """Compute RFC 6962 §2.1 Merkle Tree Hash over 32-byte leaf digests."""
    n = len(leaves)
    if n == 0:
        return empty_merkle_root()
    if n == 1:
        return _to_digest32(leaves[0], "leaf[0]")
    k = _largest_power_of_two_less_than(n)
    return merkle_hash_node(merkle_root(leaves[:k]), merkle_root(leaves[k:]))


def _build_audit_path(leaves: Sequence[bytes], idx: int, dst: list[bytes]) -> list[bytes]:
    n = len(leaves)
    if n <= 1:
        return dst
    k = _largest_power_of_two_less_than(n)
    if idx < k:
        dst = _build_audit_path(leaves[:k], idx, dst)
        dst.append(merkle_root(leaves[k:]))
        return dst
    dst = _build_audit_path(leaves[k:], idx - k, dst)
    dst.append(merkle_root(leaves[:k]))
    return dst


def compute_inclusion_proof(leaves: Sequence[bytes], leaf_index: int) -> dict[str, Any]:
    """Compute an RFC 6962 §2.1.1 inclusion proof for leaves[leaf_index]."""
    n = len(leaves)
    if n == 0 or leaf_index < 0 or leaf_index >= n:
        raise ProtocolError(
            "ErrInvalidMerkleProof", f"leaf_index {leaf_index} out of range for tree_size {n}"
        )
    path = _build_audit_path(leaves, leaf_index, []) if n > 1 else []
    return {
        "leaf_index": leaf_index,
        "tree_size": n,
        "leaf_hash": leaves[leaf_index].hex(),
        "audit_path": [h.hex() for h in path],
    }


def verify_inclusion_proof(
    proof: Mapping[str, Any] | None,
    expected_root: bytes | str,
    expected_tree_size: int | None = None,
) -> None:
    """Verify an RFC 6962 / RFC 9162 inclusion proof fail-closed."""
    if proof is None:
        raise ProtocolError("ErrInvalidMerkleProof", "nil inclusion proof")
    tree_size = proof["tree_size"]
    leaf_index = proof["leaf_index"]
    if expected_tree_size is not None and tree_size != expected_tree_size:
        raise ProtocolError(
            "ErrInvalidMerkleProof",
            f"proof tree_size {tree_size} does not match expected {expected_tree_size}",
        )
    if tree_size <= 0 or leaf_index < 0 or leaf_index >= tree_size:
        raise ProtocolError(
            "ErrInvalidMerkleProof", f"invalid leaf_index {leaf_index} for tree_size {tree_size}"
        )

    r = _to_digest32(proof["leaf_hash"], "leaf_hash")
    want_root = _to_digest32(expected_root, "expected_root")
    audit_path = [_to_digest32(p, "audit_path") for p in (proof.get("audit_path") or [])]

    fn = leaf_index
    sn = tree_size - 1
    for p in audit_path:
        if sn == 0:
            raise ProtocolError("ErrInvalidMerkleProof", "unexpected trailing audit path nodes")
        if (fn & 1) == 1 or fn == sn:
            r = merkle_hash_node(p, r)
            while (fn & 1) == 0 and fn != 0:
                fn >>= 1
                sn >>= 1
        else:
            r = merkle_hash_node(r, p)
        fn >>= 1
        sn >>= 1

    if sn != 0:
        raise ProtocolError("ErrInvalidMerkleProof", "incomplete audit path")
    if not _ct_equal_bytes(r, want_root):
        raise ProtocolError("ErrMerkleProofFailed", "computed root does not match expected root")


def _build_consistency_subproof(
    m: int, leaves: Sequence[bytes], complete: bool, dst: list[bytes]
) -> list[bytes]:
    n = len(leaves)
    if m == n:
        if complete:
            return dst
        dst.append(merkle_root(leaves))
        return dst
    k = _largest_power_of_two_less_than(n)
    if m <= k:
        dst = _build_consistency_subproof(m, leaves[:k], complete, dst)
        dst.append(merkle_root(leaves[k:]))
        return dst
    dst = _build_consistency_subproof(m - k, leaves[k:], False, dst)
    dst.append(merkle_root(leaves[:k]))
    return dst


def compute_consistency_proof(leaves: Sequence[bytes], old_size: int) -> dict[str, Any]:
    """Compute an RFC 6962 §2.1.2 consistency proof from old_size to len(leaves)."""
    new_size = len(leaves)
    if old_size < 0 or old_size > new_size:
        raise ProtocolError(
            "ErrInvalidMerkleProof", f"old_size {old_size} out of range for new_size {new_size}"
        )
    old_root = merkle_root(leaves[:old_size])
    new_root = merkle_root(leaves)
    path = _build_consistency_subproof(old_size, leaves, True, []) if 0 < old_size < new_size else []
    return {
        "old_size": old_size,
        "new_size": new_size,
        "old_root": old_root.hex(),
        "new_root": new_root.hex(),
        "proof_path": [h.hex() for h in path],
    }


def verify_consistency_proof(
    proof: Mapping[str, Any] | None,
    expected_old_size: int | None = None,
    expected_new_size: int | None = None,
    expected_old_root: bytes | str | None = None,
    expected_new_root: bytes | str | None = None,
) -> None:
    """Verify an RFC 6962 §2.1.2 / RFC 9162 §2.1.4.2 append-only consistency proof."""
    if proof is None:
        raise ProtocolError("ErrInvalidMerkleProof", "nil consistency proof")
    old_size = proof["old_size"]
    new_size = proof["new_size"]
    old_root = _to_digest32(proof["old_root"], "old_root")
    new_root = _to_digest32(proof["new_root"], "new_root")
    proof_path = [_to_digest32(p, "proof_path") for p in (proof.get("proof_path") or [])]

    if expected_old_size is not None and old_size != expected_old_size:
        raise ProtocolError("ErrInvalidMerkleProof", "proof old_size mismatch")
    if expected_new_size is not None and new_size != expected_new_size:
        raise ProtocolError("ErrInvalidMerkleProof", "proof new_size mismatch")
    if expected_old_root is not None:
        if not _ct_equal_bytes(old_root, _to_digest32(expected_old_root, "expected_old_root")):
            raise ProtocolError("ErrMerkleProofFailed", "proof old_root does not match pinned root")
    if expected_new_root is not None:
        if not _ct_equal_bytes(new_root, _to_digest32(expected_new_root, "expected_new_root")):
            raise ProtocolError("ErrMerkleProofFailed", "proof new_root does not match pinned root")

    if old_size < 0 or new_size < 0 or old_size > new_size:
        raise ProtocolError("ErrInvalidMerkleProof", f"invalid tree sizes {old_size} -> {new_size}")

    empty_root = empty_merkle_root()
    if old_size == 0:
        if proof_path:
            raise ProtocolError("ErrInvalidMerkleProof", "empty-tree consistency proof must have empty path")
        if not _ct_equal_bytes(old_root, empty_root):
            raise ProtocolError("ErrMerkleProofFailed", "old_size 0 root does not match empty tree root")
        if new_size == 0 and not _ct_equal_bytes(new_root, empty_root):
            raise ProtocolError("ErrMerkleProofFailed", "new_size 0 root does not match empty tree root")
        return

    if old_size == new_size:
        if proof_path:
            raise ProtocolError("ErrInvalidMerkleProof", "equal-size consistency proof must have empty path")
        if not _ct_equal_bytes(old_root, new_root):
            raise ProtocolError("ErrMerkleProofFailed", "equal-size roots diverge")
        return

    if not proof_path:
        raise ProtocolError("ErrInvalidMerkleProof", "missing consistency proof path")

    fn = old_size - 1
    sn = new_size - 1
    if _is_power_of_two(old_size):
        fr = old_root
        sr = old_root
        rest = proof_path
    else:
        fr = proof_path[0]
        sr = proof_path[0]
        rest = proof_path[1:]

    while (fn & 1) == 1:
        fn >>= 1
        sn >>= 1

    for c in rest:
        if sn == 0:
            raise ProtocolError("ErrInvalidMerkleProof", "unexpected trailing consistency path nodes")
        if (fn & 1) == 1 or fn == sn:
            fr = merkle_hash_node(c, fr)
            sr = merkle_hash_node(c, sr)
            while (fn & 1) == 0 and fn != 0:
                fn >>= 1
                sn >>= 1
        else:
            sr = merkle_hash_node(sr, c)
        fn >>= 1
        sn >>= 1

    if sn != 0:
        raise ProtocolError("ErrInvalidMerkleProof", "incomplete consistency path")
    old_ok = _ct_equal_bytes(fr, old_root)
    new_ok = _ct_equal_bytes(sr, new_root)
    if not old_ok or not new_ok:
        raise ProtocolError("ErrMerkleProofFailed", "consistency proof roots do not match")


# =============================================================================
# 7. State Commitment v1 & Authenticated LedgerTransition Chains
# =============================================================================


def _validate_domain_context(ctx: Mapping[str, Any]) -> None:
    if not ctx.get("protocol_version"):
        raise ProtocolError("ErrInvalidDomainContext", "protocol_version must not be empty")
    if not ctx.get("instance_id"):
        raise ProtocolError("ErrInvalidDomainContext", "instance_id must not be empty")


def hash_account_leaf(acct: Mapping[str, Any]) -> bytes:
    payload = _pack_string(acct["account_id"]) + _pack_bool(bool(acct["is_system"])) + _pack_i64(acct["balance"])
    return merkle_hash_leaf(MERKLE_DOMAIN_ACCOUNT_V1, payload)


def hash_entry_leaf(entry: Mapping[str, Any]) -> bytes:
    payload = (
        _pack_string(entry["entry_id"])
        + _pack_string(entry["tx_id"])
        + _pack_string(entry["account_id"])
        + _pack_i64(entry["ledger_seq"])
        + _pack_i64(entry["amount"])
        + _pack_i64(entry["posted_at_ms"])
    )
    return merkle_hash_leaf(MERKLE_DOMAIN_ENTRY_V1, payload)


def hash_audit_leaf(point: Mapping[str, Any]) -> bytes:
    payload = _pack_i64(point["seq"]) + _pack_string(point["hash"])
    return merkle_hash_leaf(MERKLE_DOMAIN_AUDIT_V1, payload)


def canonical_state_commitment_bytes(c: Mapping[str, Any]) -> bytes:
    """Encode StateCommitment fields (excluding commitment_hash) matching Go byte-for-byte."""
    return b"".join(
        [
            DOMAIN_STATE_COMMITMENT_V1,
            _pack_string(c["protocol_version"]),
            _pack_string(c["instance_id"]),
            _pack_string(c["network_id"]),
            _pack_i64(c["ledger_seq"]),
            _pack_i64(c["audit_seq"]),
            _pack_string(c["audit_hash"]),
            _pack_i64(c["account_count"]),
            _pack_i64(c["entry_count"]),
            _pack_string(c["accounts_root"]),
            _pack_string(c["entries_root"]),
            _pack_string(c["audit_root"]),
        ]
    )


def compute_commitment_hash(c: Mapping[str, Any]) -> str:
    return hashlib.sha256(canonical_state_commitment_bytes(c)).hexdigest()


def compute_state_commitment(snapshot_input: Mapping[str, Any]) -> dict[str, Any]:
    """Validate snapshot invariants and compute canonical StateCommitment matching Go."""
    ctx = snapshot_input["context"]
    _validate_domain_context(ctx)
    ledger_seq = snapshot_input["ledger_seq"]
    if ledger_seq < 0:
        raise ProtocolError("ErrSequenceViolation", f"negative ledger_seq {ledger_seq}")

    accounts = list(snapshot_input.get("accounts") or [])
    entries = list(snapshot_input.get("entries") or [])
    audit_points = list(snapshot_input.get("audit") or [])

    accounts_by_id: dict[str, Mapping[str, Any]] = {}
    system_count = 0
    accounts_total = 0
    for a in accounts:
        aid = a["account_id"]
        if not aid:
            raise ProtocolError("ErrInvalidAccount", "empty account_id")
        if aid in accounts_by_id:
            raise ProtocolError("ErrDuplicateAccount", f"duplicate account_id {aid!r}")
        bal = a["balance"]
        if bal > MAX_BALANCE or bal < -MAX_BALANCE:
            raise ProtocolError("ErrBalanceOutOfBounds", f"account {aid!r} balance {bal} exceeds ±2^62")
        if a["is_system"]:
            system_count += 1
        accounts_by_id[aid] = a
        accounts_total += bal

    if accounts and system_count != 1:
        raise ProtocolError("ErrInvalidSystemAccount", f"found {system_count} system accounts")

    seen_entry_ids: set[str] = set()
    acct_sums: dict[str, int] = {aid: 0 for aid in accounts_by_id}
    tx_groups: dict[str, dict[str, Any]] = {}
    entries_total = 0

    for e in entries:
        eid = e["entry_id"]
        tx_id = e["tx_id"]
        aid = e["account_id"]
        if not eid or not tx_id or not aid:
            raise ProtocolError("ErrEntryTampered", "empty entry_id, tx_id, or account_id")
        if eid in seen_entry_ids:
            raise ProtocolError("ErrEntryTampered", f"duplicate entry_id {eid!r}")
        seen_entry_ids.add(eid)
        if e["amount"] == 0:
            raise ProtocolError("ErrEntryTampered", f"entry {eid!r} has zero amount")
        if e["ledger_seq"] <= 0 or e["ledger_seq"] > ledger_seq:
            raise ProtocolError(
                "ErrSequenceViolation", f"entry {eid!r} ledger_seq {e['ledger_seq']} outside 1..{ledger_seq}"
            )
        if aid not in acct_sums:
            raise ProtocolError("ErrUnknownAccount", f"entry {eid!r} references unknown account {aid!r}")
        acct_sums[aid] += e["amount"]
        entries_total += e["amount"]

        g = tx_groups.get(tx_id)
        if g is None:
            tx_groups[tx_id] = {
                "count": 1,
                "ledger_seq": e["ledger_seq"],
                "first_acct": aid,
                "sum": e["amount"],
            }
        else:
            if e["ledger_seq"] != g["ledger_seq"]:
                raise ProtocolError(
                    "ErrSequenceViolation",
                    f"tx {tx_id!r} mismatched ledger_seq {g['ledger_seq']} vs {e['ledger_seq']}",
                )
            if aid == g["first_acct"]:
                raise ProtocolError(
                    "ErrEntryTampered", f"tx {tx_id!r} posts both entries to same account {aid!r}"
                )
            g["count"] += 1
            g["sum"] += e["amount"]

    seq_to_tx: dict[int, str] = {}
    for tx_id, g in tx_groups.items():
        if g["count"] != 2:
            raise ProtocolError("ErrEntryTampered", f"tx {tx_id!r} has {g['count']} entries (must be 2)")
        if g["sum"] != 0:
            raise ProtocolError("ErrEntryTampered", f"tx {tx_id!r} entries sum to {g['sum']} (must be 0)")
        if g["ledger_seq"] in seq_to_tx:
            raise ProtocolError("ErrSequenceViolation", f"duplicate ledger_seq {g['ledger_seq']}")
        seq_to_tx[g["ledger_seq"]] = tx_id
    if len(seq_to_tx) != ledger_seq:
        raise ProtocolError(
            "ErrSequenceViolation",
            f"expected {ledger_seq} contiguous ledger sequences (1..{ledger_seq}), found {len(seq_to_tx)}",
        )

    for a in accounts:
        want = acct_sums[a["account_id"]]
        if a["balance"] != want:
            raise ProtocolError(
                "ErrBalanceAdjustment",
                f"account {a['account_id']!r} cached={a['balance']} entries_sum={want}",
            )
    if accounts_total != 0:
        raise ProtocolError("ErrConservationViolation", f"accounts sum={accounts_total}")
    if entries_total != 0:
        raise ProtocolError("ErrConservationViolation", f"entries sum={entries_total}")

    audit_seq = 0
    audit_hash = ""
    for i, pt in enumerate(audit_points):
        want_seq = i + 1
        if pt["seq"] != want_seq:
            raise ProtocolError(
                "ErrSequenceViolation", f"audit[{i}].seq={pt['seq']}, want {want_seq}"
            )
        if not is_lower_hex_64(pt["hash"]):
            raise ProtocolError("ErrInvalidAuditHash", f"audit[{i}] invalid 64-hex hash")
        audit_seq = pt["seq"]
        audit_hash = pt["hash"]

    sorted_accounts = sorted(accounts, key=lambda a: a["account_id"].encode("utf-8"))
    accounts_root = merkle_root([hash_account_leaf(a) for a in sorted_accounts])

    sorted_entries = sorted(
        entries,
        key=lambda e: (e["ledger_seq"], e["tx_id"].encode("utf-8"), e["entry_id"].encode("utf-8")),
    )
    entries_root = merkle_root([hash_entry_leaf(e) for e in sorted_entries])
    audit_root = merkle_root([hash_audit_leaf(p) for p in audit_points])

    out: dict[str, Any] = {
        "protocol_version": ctx["protocol_version"],
        "instance_id": ctx["instance_id"],
        "network_id": ctx["network_id"],
        "ledger_seq": ledger_seq,
        "audit_seq": audit_seq,
        "audit_hash": audit_hash,
        "account_count": len(sorted_accounts),
        "entry_count": len(sorted_entries),
        "accounts_root": accounts_root.hex(),
        "entries_root": entries_root.hex(),
        "audit_root": audit_root.hex(),
    }
    out["commitment_hash"] = compute_commitment_hash(out)
    return out


def _validate_state_commitment_shape(c: Mapping[str, Any]) -> None:
    _validate_domain_context(c)
    if (
        c["ledger_seq"] < 0
        or c["audit_seq"] < 0
        or c["account_count"] < 0
        or c["entry_count"] < 0
    ):
        raise ProtocolError("ErrSequenceViolation", "negative sequence or count in commitment")
    if (c["audit_seq"] == 0) != (c["audit_hash"] == ""):
        raise ProtocolError("ErrInvalidAuditHash", "audit_hash must be empty iff audit_seq == 0")
    if c["audit_seq"] > 0 and not is_lower_hex_64(c["audit_hash"]):
        raise ProtocolError("ErrInvalidAuditHash", "non-hex audit_hash in commitment")
    for field in ("accounts_root", "entries_root", "audit_root", "commitment_hash"):
        if not is_lower_hex_64(c[field]):
            raise ProtocolError("ErrCommitmentMismatch", f"malformed 64-hex {field}")
    want_hash = compute_commitment_hash(c)
    if not _ct_equal_str(c["commitment_hash"], want_hash):
        raise ProtocolError("ErrCommitmentMismatch", "commitment_hash does not match commitment fields")


def verify_state_commitment(
    snapshot_input: Mapping[str, Any], expected: Mapping[str, Any] | None
) -> None:
    """Recompute StateCommitment from snapshot_input and compare against expected."""
    if expected is None:
        raise ProtocolError("ErrCommitmentMismatch", "expected commitment is nil")
    ctx = snapshot_input["context"]
    _validate_domain_context(ctx)
    if expected["protocol_version"] != ctx["protocol_version"]:
        raise ProtocolError("ErrProtocolVersionMismatch", "protocol_version mismatch")
    if expected["instance_id"] != ctx["instance_id"]:
        raise ProtocolError("ErrCrossInstanceReplay", "instance_id mismatch")
    if expected["network_id"] != ctx["network_id"]:
        raise ProtocolError("ErrCrossNetworkReplay", "network_id mismatch")
    _validate_state_commitment_shape(expected)

    actual = compute_state_commitment(snapshot_input)
    if (
        actual["ledger_seq"] != expected["ledger_seq"]
        or actual["audit_seq"] != expected["audit_seq"]
        or actual["account_count"] != expected["account_count"]
        or actual["entry_count"] != expected["entry_count"]
    ):
        raise ProtocolError("ErrCommitmentMismatch", "sequence or count mismatch")

    for field in ("audit_hash", "accounts_root", "entries_root", "audit_root", "commitment_hash"):
        if not _ct_equal_str(actual[field], expected[field]):
            raise ProtocolError("ErrCommitmentMismatch", f"{field} mismatch")


def canonical_transition_bytes(t: Mapping[str, Any]) -> bytes:
    """Encode LedgerTransition (excluding transition_hash) matching Go byte-for-byte."""
    ctx = t["context"]
    return b"".join(
        [
            DOMAIN_LEDGER_TRANSITION_V1,
            _pack_string(ctx["protocol_version"]),
            _pack_string(ctx["instance_id"]),
            _pack_string(ctx["network_id"]),
            _pack_string(t["prev_commitment_hash"]),
            _pack_string(t["next_commitment_hash"]),
            _pack_string(t["tx_id"]),
            _pack_string(t["tx_kind"]),
            _pack_i64(t["ledger_seq"]),
            _pack_string(t["payer_account_id"]),
            _pack_string(t["payee_account_id"]),
            _pack_i64(t["amount"]),
            _pack_string(t["entries_digest"]),
            _pack_i64(t["audit_seq"]),
            _pack_string(t["audit_hash"]),
        ]
    )


def compute_transition_hash(t: Mapping[str, Any]) -> str:
    return hashlib.sha256(canonical_transition_bytes(t)).hexdigest()


def compute_transition_entries_digest(e1: Mapping[str, Any], e2: Mapping[str, Any]) -> str:
    """Canonically digest a balanced transaction entry pair sorted by entry_id."""
    if not e1["entry_id"] or not e2["entry_id"] or e1["entry_id"] == e2["entry_id"]:
        raise ProtocolError("ErrEntryTampered", "transition entries must have distinct non-empty entry_ids")
    if not e1["tx_id"] or e1["tx_id"] != e2["tx_id"]:
        raise ProtocolError("ErrEntryTampered", "transition entries must share non-empty tx_id")
    if e1["ledger_seq"] <= 0 or e1["ledger_seq"] != e2["ledger_seq"]:
        raise ProtocolError("ErrSequenceViolation", "transition entries must share positive ledger_seq")
    if not e1["account_id"] or not e2["account_id"] or e1["account_id"] == e2["account_id"]:
        raise ProtocolError("ErrEntryTampered", "transition entries must target distinct accounts")
    if e1["amount"] == 0 or e2["amount"] == 0 or (e1["amount"] + e2["amount"]) != 0:
        raise ProtocolError("ErrEntryTampered", "transition entries must be non-zero and sum to zero")
    if e1["entry_id"].encode("utf-8") > e2["entry_id"].encode("utf-8"):
        e1, e2 = e2, e1
    return merkle_hash_node(hash_entry_leaf(e1), hash_entry_leaf(e2)).hex()


def verify_transition_chain(
    genesis_hash: str, ctx: Mapping[str, Any], transitions: Sequence[Mapping[str, Any]]
) -> None:
    """Verify an authenticated LedgerTransition chain matching Go statecommit.VerifyTransitionChain."""
    _validate_domain_context(ctx)
    if not is_lower_hex_64(genesis_hash):
        raise ProtocolError("ErrTransitionChainBroken", "genesis commitment hash must be 64 lowercase hex")

    expected_prev = genesis_hash
    prev_ledger_seq = 0
    prev_audit_seq = 0
    prev_audit_hash = ""
    seen_tx_ids: set[str] = set()
    seen_hashes: set[str] = set()

    for i, tr in enumerate(transitions):
        tctx = tr["context"]
        if tctx["protocol_version"] != ctx["protocol_version"]:
            raise ProtocolError("ErrProtocolVersionMismatch", f"transition[{i}] protocol_version mismatch")
        if tctx["instance_id"] != ctx["instance_id"]:
            raise ProtocolError("ErrCrossInstanceReplay", f"transition[{i}] instance_id mismatch")
        if tctx["network_id"] != ctx["network_id"]:
            raise ProtocolError("ErrCrossNetworkReplay", f"transition[{i}] network_id mismatch")

        if (
            not tr["tx_id"]
            or not tr["tx_kind"]
            or not tr["payer_account_id"]
            or not tr["payee_account_id"]
            or tr["payer_account_id"] == tr["payee_account_id"]
            or tr["amount"] <= 0
        ):
            raise ProtocolError("ErrTransitionInvalid", f"transition[{i}] has invalid tx fields")

        for hf in ("prev_commitment_hash", "next_commitment_hash", "entries_digest", "transition_hash"):
            if not is_lower_hex_64(tr[hf]):
                raise ProtocolError("ErrTransitionInvalid", f"transition[{i}] malformed 64-hex {hf}")

        if tr["audit_seq"] < 0:
            raise ProtocolError("ErrSequenceViolation", f"transition[{i}] negative audit_seq")
        if (tr["audit_seq"] == 0) != (tr["audit_hash"] == ""):
            raise ProtocolError("ErrInvalidAuditHash", f"transition[{i}] audit_hash/seq mismatch")
        if tr["audit_seq"] > 0 and not is_lower_hex_64(tr["audit_hash"]):
            raise ProtocolError("ErrInvalidAuditHash", f"transition[{i}] invalid 64-hex audit_hash")

        if tr["tx_id"] in seen_tx_ids:
            raise ProtocolError("ErrDuplicateTransition", f"transition[{i}] repeats tx_id")
        if tr["transition_hash"] in seen_hashes:
            raise ProtocolError("ErrDuplicateTransition", f"transition[{i}] repeats transition_hash")

        want_hash = compute_transition_hash(tr)
        if not _ct_equal_str(tr["transition_hash"], want_hash):
            raise ProtocolError("ErrTransitionHashMismatch", f"transition[{i}] hash mismatch")

        if not _ct_equal_str(tr["prev_commitment_hash"], expected_prev):
            raise ProtocolError("ErrTransitionChainBroken", f"transition[{i}] prev_commitment_hash mismatch")
        if _ct_equal_str(tr["prev_commitment_hash"], tr["next_commitment_hash"]):
            raise ProtocolError("ErrTransitionChainBroken", f"transition[{i}] did not advance commitment")

        if tr["ledger_seq"] <= prev_ledger_seq:
            raise ProtocolError("ErrSequenceViolation", f"transition[{i}] ledger_seq rollback or repeat")
        if tr["ledger_seq"] != prev_ledger_seq + 1:
            raise ProtocolError("ErrSequenceViolation", f"transition[{i}] ledger_seq gap")
        if tr["audit_seq"] < prev_audit_seq:
            raise ProtocolError("ErrSequenceViolation", f"transition[{i}] audit_seq rollback")
        if (
            tr["audit_seq"] == prev_audit_seq
            and prev_audit_seq > 0
            and not _ct_equal_str(tr["audit_hash"], prev_audit_hash)
        ):
            raise ProtocolError("ErrAuditHashEquivocation", f"transition[{i}] audit_hash equivocation")

        seen_tx_ids.add(tr["tx_id"])
        seen_hashes.add(tr["transition_hash"])
        expected_prev = tr["next_commitment_hash"]
        prev_ledger_seq = tr["ledger_seq"]
        prev_audit_seq = tr["audit_seq"]
        prev_audit_hash = tr["audit_hash"]


# =============================================================================
# 8. CPS-002 §9.1 Offline Ledger Snapshot Verification
# =============================================================================


def compute_account_digest(accounts: Sequence[Mapping[str, Any]]) -> dict[str, Any]:
    """Compute deterministic AccountDigest matching internal/verifyevidence.ComputeAccountDigest."""
    sorted_accounts = sorted(accounts, key=lambda a: a["id"].encode("utf-8"))
    h = hashlib.sha256()
    non_zero = 0
    for a in sorted_accounts:
        if a["balance"] != 0:
            non_zero += 1
            h.update(f"{a['id']},{a['balance']}\n".encode("utf-8"))
    return {"nonzero": non_zero, "sha256": h.hexdigest()}


def _verify_snapshot_credit_limits(
    snap: Mapping[str, Any],
    accounts_by_id: Mapping[str, Mapping[str, Any]],
    policies_by_version: Mapping[int, Mapping[str, Any]],
    entries_by_id: Mapping[str, Mapping[str, Any]],
    res: _ResultBuilder,
) -> None:
    net_id = snap.get("network_id", "")
    scope = _scope_label(net_id)
    res.add_check("snapshot.historical_credit_limits")

    witness_by_entry: dict[str, Mapping[str, Any]] = {}
    for w in snap.get("credit_witnesses") or []:
        eid = w.get("entry_id", "")
        if not eid:
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "credit_witness", "", "LED-5", "credit witness has empty entry_id")
            continue
        if eid in witness_by_entry:
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "credit_witness", eid, "LED-5", f"duplicate credit witness for entry {eid}")
            continue
        if w.get("network_id", "") != net_id:
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "credit_witness", eid, "LED-5", f"credit witness for entry {eid} belongs to wrong network")
        if eid not in entries_by_id:
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "credit_witness", eid, "LED-5", f"credit witness references missing entry {eid}")
        witness_by_entry[eid] = w

    sorted_entries = sorted(
        snap.get("entries") or [],
        key=lambda e: (e["account_id"].encode("utf-8"), e["ledger_seq"], e["id"].encode("utf-8")),
    )

    cur_acct: str | None = None
    balance = 0
    legacy_debits = 0
    checked_debits = 0
    system_debits = 0
    unverifiable_debits = 0

    for e in sorted_entries:
        if e["account_id"] != cur_acct:
            cur_acct = e["account_id"]
            balance = 0
        nxt = balance + e["amount"]
        if nxt > MAX_BALANCE or nxt < -MAX_BALANCE:
            res.add_failure(
                "E_BALANCE_BOUND_EXCEEDED",
                "ledger",
                "critical",
                scope,
                "account",
                e["account_id"],
                "A3-03",
                f"entry {e['id']} leaves account {e['account_id']} at {nxt} outside bound ±{MAX_BALANCE}",
            )

        w = witness_by_entry.get(e["id"])
        if e["amount"] >= 0:
            if w is not None:
                res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "entry", e["id"], "LED-5", f"non-debit entry {e['id']} must not carry credit witness")
            balance = nxt
            continue

        if w is None:
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "entry", e["id"], "LED-5", f"forward debit entry {e['id']} has no immutable credit witness")
            unverifiable_debits += 1
            balance = nxt
            continue

        if w.get("legacy_unverified", False):
            decision_keys = (
                "checked_at_unix_ms",
                "policy_version",
                "balance_before",
                "is_system",
                "limit_override",
                "limit_override_until_unix_ms",
                "effective_limit",
            )
            if any(w.get(k) is not None for k in decision_keys):
                res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "entry", e["id"], "LED-5", f"legacy unverified marker for entry {e['id']} contains invented decision inputs")
            legacy_debits += 1
            balance = nxt
            continue

        checked_at = w.get("checked_at_unix_ms")
        pol_ver = w.get("policy_version")
        bal_before = w.get("balance_before")
        is_sys = w.get("is_system")
        eff_limit = w.get("effective_limit")
        lim_override = w.get("limit_override")
        lim_until = w.get("limit_override_until_unix_ms")

        if any(x is None for x in (checked_at, pol_ver, bal_before, is_sys, eff_limit)):
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "entry", e["id"], "LED-5", f"credit witness for entry {e['id']} is missing required decision inputs")
            unverifiable_debits += 1
            balance = nxt
            continue

        if eff_limit < 0 or eff_limit > MAX_POLICY_AMOUNT:
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "entry", e["id"], "LED-5", f"credit witness for entry {e['id']} has out-of-range effective_limit {eff_limit}")
            unverifiable_debits += 1
            balance = nxt
            continue

        if lim_override is not None and (lim_override < 0 or lim_override > MAX_POLICY_AMOUNT):
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "entry", e["id"], "LED-5", f"credit witness for entry {e['id']} has out-of-range limit_override {lim_override}")
            unverifiable_debits += 1
            balance = nxt
            continue

        if lim_override is None and lim_until is not None:
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "entry", e["id"], "LED-5", f"credit witness for entry {e['id']} has limit_override_until without limit_override")
            unverifiable_debits += 1
            balance = nxt
            continue

        acct = accounts_by_id.get(e["account_id"])
        if acct is None or checked_at != e["posted_at_unix_ms"] or bool(is_sys) != bool(acct["is_system"]):
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "entry", e["id"], "LED-5", f"credit witness for entry {e['id']} does not match posting time or system flag")
            unverifiable_debits += 1
            balance = nxt
            continue

        pol = policies_by_version.get(pol_ver)
        if pol is None:
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "entry", e["id"], "LED-5", f"credit witness for entry {e['id']} references missing policy version {pol_ver}")
            unverifiable_debits += 1
            balance = nxt
            continue

        recomputed_limit = pol["default_credit_limit"]
        if lim_override is not None and (lim_until is None or lim_until > checked_at):
            recomputed_limit = lim_override

        if recomputed_limit < 0 or recomputed_limit != eff_limit:
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "entry", e["id"], "LED-5", f"credit witness for entry {e['id']} effective_limit {eff_limit} != recomputed {recomputed_limit}")
            unverifiable_debits += 1
            balance = nxt
            continue

        if balance != bal_before:
            res.add_failure("E_CREDIT_WITNESS_INVALID", "ledger", "critical", scope, "entry", e["id"], "LED-5", f"credit witness for entry {e['id']} balance_before {bal_before} != reconstructed {balance}")

        if is_sys:
            system_debits += 1
        else:
            checked_debits += 1
            if nxt < -recomputed_limit:
                res.add_failure("E_CREDIT_LIMIT_VIOLATION", "ledger", "critical", scope, "entry", e["id"], "LED-5", f"debit entry {e['id']} leaves account {e['account_id']} at {nxt} below effective limit {recomputed_limit}")
        balance = nxt

    res.stats["checked_debits"] = checked_debits
    res.stats["system_debits"] = system_debits
    res.stats["legacy_unverified_debits"] = legacy_debits
    res.stats["unverifiable_debits"] = unverifiable_debits
    cov_status = "partial" if (legacy_debits > 0 or unverifiable_debits > 0) else "complete"
    res.historical_limit_coverage = {
        "status": cov_status,
        "checked_debits": checked_debits,
        "system_debits": system_debits,
        "legacy_unverified_debits": legacy_debits,
        "unverifiable_debits": unverifiable_debits,
    }
    if legacy_debits > 0:
        res.add_residual_risk(
            f"{legacy_debits} historical debit(s) carry legacy_unverified markers; historical credit-limit coverage is partial"
        )


def verify_ledger_snapshot(snapshot: Mapping[str, Any]) -> dict[str, Any]:
    """Perform exact arbitrary-precision CPS-002 §9.1 offline ledger snapshot verification.

    Emits a schema-valid ``circula.verification.result.v1`` result dictionary.
    """
    res = _ResultBuilder()
    net_id = snapshot.get("network_id", "")
    scope = _scope_label(net_id)

    res.add_trust_assumption(WARN_LOCAL_HASH_CHAIN_ONLY)
    res.add_trust_assumption(
        "snapshot verification evaluates only the supplied offline data without external witness attestation"
    )
    res.add_residual_risk(
        "a malicious operator with database write access could rewrite all ledger rows, audit hashes, and audit_heads consistently"
    )

    res.add_check("snapshot.schema_and_bounds")
    schema_ver = snapshot.get("schema_version", "")
    if schema_ver and schema_ver != EVIDENCE_SCHEMA_VERSION:
        res.add_failure("E_SCHEMA_UNSUPPORTED", "input", "critical", scope, "snapshot", net_id, "CPS-017", f"unsupported snapshot schema_version {schema_ver!r}")
    if not net_id:
        res.add_failure("E_INPUT_INVALID", "input", "critical", "unknown", "network", "", "ARC-007", "snapshot network_id must be non-empty")
    net_seq = snapshot.get("network_ledger_seq", 0)
    if net_seq < 0:
        res.add_failure("E_LEDGER_SEQ_VIOLATION", "ledger", "critical", scope, "network", net_id, "DAT-016", f"network ledger_seq {net_seq} must be non-negative")
    pol_ver = snapshot.get("policy_version", 0)
    if pol_ver < 1:
        res.add_failure("E_ADMIN_POLICY_VIOLATION", "policy", "critical", scope, "network", net_id, "DOM-030", f"network policy_version {pol_ver} must be >= 1")

    policies_by_version: dict[int, Mapping[str, Any]] = {}
    policies = snapshot.get("policies") or []
    for p in policies:
        v = p["version"]
        pid = f"v{v}"
        if v < 1:
            res.add_failure("E_ADMIN_POLICY_VIOLATION", "policy", "critical", scope, "policy", pid, "DOM-030", f"policy version {v} must be >= 1")
            continue
        if v in policies_by_version:
            res.add_failure("E_ADMIN_POLICY_VIOLATION", "policy", "critical", scope, "policy", pid, "DOM-030", f"duplicate policy version {v}")
            continue
        if p["decimals"] < 0 or p["decimals"] > MAX_DECIMALS:
            res.add_failure("E_ADMIN_POLICY_VIOLATION", "policy", "critical", scope, "policy", pid, "DEC-050", f"policy v{v} decimals outside 0..{MAX_DECIMALS}")
        for field_name in ("default_credit_limit", "max_tx_amount", "signup_grant", "dual_control_threshold"):
            val = p.get(field_name, 0)
            if val < 0 or val > MAX_POLICY_AMOUNT:
                res.add_failure("E_ADMIN_POLICY_VIOLATION", "policy", "critical", scope, "policy", pid, "CPS-002", f"policy v{v} {field_name} outside 0..{MAX_POLICY_AMOUNT}")
        policies_by_version[v] = p

    if policies and pol_ver >= 1 and pol_ver not in policies_by_version:
        res.add_failure("E_ADMIN_POLICY_VIOLATION", "policy", "critical", scope, "network", net_id, "DOM-030", f"active policy_version {pol_ver} not present in snapshot policies")

    res.add_check("snapshot.accounts_and_system")
    accounts = snapshot.get("accounts") or []
    accounts_by_id: dict[str, Mapping[str, Any]] = {}
    system_accounts = 0
    total_balances = 0
    for a in accounts:
        aid = a.get("id", "")
        if not aid:
            res.add_failure("E_INPUT_INVALID", "ledger", "critical", scope, "account", "", "DAT-002", "account id must be non-empty")
            continue
        if aid in accounts_by_id:
            res.add_failure("E_INPUT_INVALID", "ledger", "critical", scope, "account", aid, "DAT-002", f"duplicate account id {aid}")
            continue
        if a.get("network_id", "") != net_id:
            res.add_failure("E_INPUT_INVALID", "ledger", "critical", scope, "account", aid, "ARC-007", f"account {aid} belongs to wrong network")
        if a.get("is_system", False):
            system_accounts += 1
            if a.get("member_id", ""):
                res.add_failure("E_SYSTEM_ACCOUNT_VIOLATION", "ledger", "critical", scope, "account", aid, "DOM-026", f"system account {aid} must not have member_id")
        elif not a.get("member_id", ""):
            res.add_failure("E_SYSTEM_ACCOUNT_VIOLATION", "ledger", "critical", scope, "account", aid, "DOM-004", f"non-system account {aid} must have member_id")
        bal = a["balance"]
        if bal > MAX_BALANCE or bal < -MAX_BALANCE:
            res.add_failure("E_BALANCE_BOUND_EXCEEDED", "ledger", "critical", scope, "account", aid, "A3-03", f"account {aid} cached balance {bal} exceeds ±{MAX_BALANCE}")
        lo = a.get("limit_override")
        lou = a.get("limit_override_until_unix_ms")
        if lo is not None and (lo < 0 or lo > MAX_POLICY_AMOUNT):
            res.add_failure("E_CREDIT_LIMIT_VIOLATION", "ledger", "critical", scope, "account", aid, "CPS-002", f"account {aid} limit_override {lo} outside 0..{MAX_POLICY_AMOUNT}")
        if lo is None and lou is not None:
            res.add_failure("E_CREDIT_LIMIT_VIOLATION", "ledger", "critical", scope, "account", aid, "CPS-002", f"account {aid} has limit_override_until without limit_override")
        accounts_by_id[aid] = a
        total_balances += bal

    if system_accounts != 1:
        res.add_failure("E_SYSTEM_ACCOUNT_VIOLATION", "ledger", "critical", scope, "network", net_id, "DOM-026", f"network must have exactly 1 system account, found {system_accounts}")

    res.add_check("snapshot.transactions_and_double_entry")
    txs = snapshot.get("transactions") or []
    txs_by_id: dict[str, Mapping[str, Any]] = {}
    for tx in txs:
        tid = tx.get("id", "")
        if not tid:
            res.add_failure("E_INPUT_INVALID", "ledger", "critical", scope, "transaction", "", "DAT-002", "transaction id must be non-empty")
            continue
        if tid in txs_by_id:
            res.add_failure("E_INPUT_INVALID", "ledger", "critical", scope, "transaction", tid, "DAT-002", f"duplicate transaction id {tid}")
            continue
        if tx.get("network_id", "") != net_id:
            res.add_failure("E_INPUT_INVALID", "ledger", "critical", scope, "transaction", tid, "ARC-007", f"transaction {tid} belongs to wrong network")
        status = tx.get("status", "")
        if status == "accepted":
            res.add_failure("E_DOUBLE_ENTRY_VIOLATION", "ledger", "critical", scope, "transaction", tid, "DEC-036", f"transaction {tid} has forbidden persisted status 'accepted'")
        elif status not in _VALID_PERSISTED_TX_STATUSES:
            res.add_failure("E_INPUT_INVALID", "ledger", "critical", scope, "transaction", tid, "DOM-010", f"transaction {tid} has unknown status {status!r}")
        kind = tx.get("kind", "")
        if kind not in _VALID_TX_KINDS:
            res.add_failure("E_INPUT_INVALID", "ledger", "critical", scope, "transaction", tid, "DOM-009", f"transaction {tid} has unknown kind {kind!r}")
        if tx["amount"] <= 0:
            res.add_failure("E_DOUBLE_ENTRY_VIOLATION", "ledger", "critical", scope, "transaction", tid, "LED-7", f"transaction {tid} amount must be strictly positive")
        if tx["payer_account_id"] == tx["payee_account_id"]:
            res.add_failure("E_DOUBLE_ENTRY_VIOLATION", "ledger", "critical", scope, "transaction", tid, "LED-1", f"transaction {tid} payer and payee account must differ")
        if tx["payer_account_id"] not in accounts_by_id:
            res.add_failure("E_DOUBLE_ENTRY_VIOLATION", "ledger", "critical", scope, "transaction", tid, "LED-1", f"transaction {tid} references unknown payer account")
        if tx["payee_account_id"] not in accounts_by_id:
            res.add_failure("E_DOUBLE_ENTRY_VIOLATION", "ledger", "critical", scope, "transaction", tid, "LED-1", f"transaction {tid} references unknown payee account")
        orig_id = tx.get("original_tx_id", "")
        if kind == "reversal" and not orig_id:
            res.add_failure("E_REVERSAL_MISMATCH", "ledger", "critical", scope, "transaction", tid, "DOM-019", f"reversal {tid} missing original_tx_id")
        if kind != "reversal" and orig_id:
            res.add_failure("E_REVERSAL_MISMATCH", "ledger", "critical", scope, "transaction", tid, "DOM-019", f"non-reversal {tid} must not carry original_tx_id")
        txs_by_id[tid] = tx

    entries = snapshot.get("entries") or []
    entries_by_id: dict[str, Mapping[str, Any]] = {}
    entries_by_tx: dict[str, list[Mapping[str, Any]]] = {}
    entry_sum_by_account: dict[str, int] = {}
    total_entries = 0
    max_entry_seq = 0
    for e in entries:
        eid = e.get("id", "")
        if not eid:
            res.add_failure("E_INPUT_INVALID", "ledger", "critical", scope, "entry", "", "DAT-002", "entry id must be non-empty")
            continue
        if eid in entries_by_id:
            res.add_failure("E_INPUT_INVALID", "ledger", "critical", scope, "entry", eid, "DAT-002", f"duplicate entry id {eid}")
            continue
        entries_by_id[eid] = e
        if e.get("network_id", "") != net_id:
            res.add_failure("E_INPUT_INVALID", "ledger", "critical", scope, "entry", eid, "ARC-007", f"entry {eid} belongs to wrong network")
        if e["amount"] == 0:
            res.add_failure("E_DOUBLE_ENTRY_VIOLATION", "ledger", "critical", scope, "entry", eid, "LED-7", f"entry {eid} amount must be non-zero")
        if e["ledger_seq"] <= 0:
            res.add_failure("E_LEDGER_SEQ_VIOLATION", "ledger", "critical", scope, "entry", eid, "DAT-016", f"entry {eid} ledger_seq must be positive")
        elif e["ledger_seq"] > max_entry_seq:
            max_entry_seq = e["ledger_seq"]
        if e["account_id"] not in accounts_by_id:
            res.add_failure("E_BALANCE_MISMATCH", "ledger", "critical", scope, "entry", eid, "LED-3", f"entry {eid} references unknown account")
        if e["tx_id"] not in txs_by_id:
            res.add_failure("E_DOUBLE_ENTRY_VIOLATION", "ledger", "critical", scope, "entry", eid, "LED-1", f"orphaned entry {eid} references missing transaction")
        entries_by_tx.setdefault(e["tx_id"], []).append(e)
        entry_sum_by_account[e["account_id"]] = entry_sum_by_account.get(e["account_id"], 0) + e["amount"]
        total_entries += e["amount"]

    if net_seq < max_entry_seq:
        res.add_failure("E_LEDGER_SEQ_VIOLATION", "ledger", "critical", scope, "network", net_id, "DAT-016", f"network ledger_seq {net_seq} behind max entry seq {max_entry_seq}")

    seen_tx_seq: dict[int, str] = {}
    for tx in txs:
        tid = tx.get("id", "")
        es = entries_by_tx.get(tid, [])
        posted = tx.get("status", "") in _POSTED_TX_STATUSES
        if not posted:
            if es:
                res.add_failure("E_DOUBLE_ENTRY_VIOLATION", "ledger", "critical", scope, "transaction", tid, "LED-1", f"unposted transaction {tid} must have 0 entries")
            if tx.get("ledger_seq", 0) != 0:
                res.add_failure("E_LEDGER_SEQ_VIOLATION", "ledger", "critical", scope, "transaction", tid, "DAT-016", f"unposted transaction {tid} must have ledger_seq 0")
            continue
        tseq = tx.get("ledger_seq", 0)
        if tseq <= 0:
            res.add_failure("E_LEDGER_SEQ_VIOLATION", "ledger", "critical", scope, "transaction", tid, "DAT-016", f"posted transaction {tid} must have positive ledger_seq")
        else:
            if tseq > net_seq:
                res.add_failure("E_LEDGER_SEQ_VIOLATION", "ledger", "critical", scope, "transaction", tid, "DAT-016", f"transaction {tid} ledger_seq exceeds network ledger_seq")
            if tseq in seen_tx_seq:
                res.add_failure("E_LEDGER_SEQ_VIOLATION", "ledger", "critical", scope, "transaction", tid, "DAT-016", f"duplicate posted ledger_seq {tseq}")
            else:
                seen_tx_seq[tseq] = tid

        tx_sum = sum(e["amount"] for e in es)
        if len(es) != 2 or tx_sum != 0:
            res.add_failure("E_DOUBLE_ENTRY_VIOLATION", "ledger", "critical", scope, "transaction", tid, "LED-1", f"posted transaction {tid} has {len(es)} entries summing to {tx_sum}")
            continue
        payer_leg = 0
        payee_leg = 0
        for e in es:
            if e["account_id"] == tx["payer_account_id"] and e["amount"] == -tx["amount"]:
                payer_leg += 1
            if e["account_id"] == tx["payee_account_id"] and e["amount"] == tx["amount"]:
                payee_leg += 1
            if tseq > 0 and e["ledger_seq"] != tseq:
                res.add_failure("E_LEDGER_SEQ_VIOLATION", "ledger", "critical", scope, "entry", e["id"], "DAT-016", f"entry {e['id']} ledger_seq does not match transaction {tid}")
        if payer_leg != 1 or payee_leg != 1:
            res.add_failure("E_DOUBLE_ENTRY_VIOLATION", "ledger", "critical", scope, "transaction", tid, "LED-1", f"posted transaction {tid} legs do not match payer/payee")

    res.add_check("snapshot.balance_derivability_and_conservation")
    for a in accounts:
        aid = a.get("id", "")
        if not aid:
            continue
        s = entry_sum_by_account.get(aid, 0)
        if a["balance"] != s:
            res.add_failure("E_BALANCE_MISMATCH", "ledger", "critical", scope, "account", aid, "LED-3", f"account {aid} cached balance {a['balance']} != entry sum {s}")
    if total_balances != 0 or total_entries != 0:
        res.add_failure("E_CONSERVATION_VIOLATION", "ledger", "critical", scope, "network", net_id, "LED-1", f"network totals not zero: balances={total_balances} entries={total_entries}")

    res.add_check("snapshot.reversals")
    rev_sum_by_orig: dict[str, int] = {}
    for tx in txs:
        if tx.get("kind") != "reversal":
            continue
        tid = tx["id"]
        orig_id = tx.get("original_tx_id", "")
        orig = txs_by_id.get(orig_id)
        if orig is None:
            res.add_failure("E_REVERSAL_MISMATCH", "ledger", "critical", scope, "transaction", tid, "DOM-019", f"reversal {tid} references missing original transaction {orig_id}")
            continue
        if orig.get("kind") == "reversal":
            res.add_failure("E_REVERSAL_MISMATCH", "ledger", "critical", scope, "transaction", tid, "DOM-019", f"reversal {tid} cannot reverse another reversal")
        if tx["payer_account_id"] != orig["payee_account_id"] or tx["payee_account_id"] != orig["payer_account_id"]:
            res.add_failure("E_REVERSAL_MISMATCH", "ledger", "critical", scope, "transaction", tid, "DOM-019", f"reversal {tid} accounts do not invert original")
        if tx.get("status") == "completed":
            rev_sum_by_orig[orig_id] = rev_sum_by_orig.get(orig_id, 0) + tx["amount"]

    for tx in txs:
        if tx.get("kind") == "reversal":
            continue
        tid = tx["id"]
        rev_sum = rev_sum_by_orig.get(tid, 0)
        rev_total = tx.get("reversed_total", 0)
        if rev_total != rev_sum:
            res.add_failure("E_REVERSAL_MISMATCH", "ledger", "critical", scope, "transaction", tid, "DOM-020", f"transaction {tid} reversed_total {rev_total} != sum {rev_sum}")
        if rev_total < 0 or rev_total > tx["amount"]:
            res.add_failure("E_REVERSAL_MISMATCH", "ledger", "critical", scope, "transaction", tid, "DEC-040", f"transaction {tid} reversed_total {rev_total} outside 0..{tx['amount']}")
        if tx["amount"] > 0:
            if tx.get("status") == "reversed" and rev_total != tx["amount"]:
                res.add_failure("E_REVERSAL_MISMATCH", "ledger", "critical", scope, "transaction", tid, "DEC-040", f"transaction {tid} status reversed but reversed_total != amount")
            if tx.get("status") != "reversed" and rev_total == tx["amount"]:
                res.add_failure("E_REVERSAL_MISMATCH", "ledger", "critical", scope, "transaction", tid, "DEC-040", f"transaction {tid} reversed_total == amount but status is {tx.get('status')}")
        if rev_total > 0 and tx.get("status") not in _POSTED_TX_STATUSES:
            res.add_failure("E_REVERSAL_MISMATCH", "ledger", "critical", scope, "transaction", tid, "DOM-020", f"unposted transaction {tid} has non-zero reversed_total")

    if not snapshot.get("legacy_credit_limits_without_witness", False):
        _verify_snapshot_credit_limits(snapshot, accounts_by_id, policies_by_version, entries_by_id, res)

    audit_res = verify_audit_chain(
        snapshot.get("audit_events") or [],
        head=snapshot.get("audit_head"),
        legacy_without_head=bool(snapshot.get("legacy_audit_without_head", False)),
        scope_network_id=net_id,
    )
    res.merge(audit_res)

    res.add_check("snapshot.account_digest")
    digest = compute_account_digest(accounts)
    res.account_digest = digest
    expected_digest = snapshot.get("expected_account_digest")
    if expected_digest is not None:
        if digest["nonzero"] != expected_digest["nonzero"] or not _ct_equal_str(
            digest["sha256"], expected_digest["sha256"]
        ):
            res.add_failure("E_BALANCE_MISMATCH", "ledger", "critical", scope, "network", net_id, "GOV-022", "computed account digest != expected account digest")

    res.stats["accounts"] = len(accounts)
    res.stats["transactions"] = len(txs)
    res.stats["entries"] = len(entries)
    res.stats["audit_events"] = len(snapshot.get("audit_events") or [])
    return res.finalize("self_consistent_only")


# =============================================================================
# 9. CPS-011 / SEC-013 / CPS-012 / DOM-030 Administrative Transition Verification
# =============================================================================


def _is_active_lasting_grant_at(grant: Mapping[str, Any], at_ms: int) -> bool:
    if grant.get("is_break_glass", False) or grant.get("is_temporary_recovery", False):
        return False
    member_active = grant.get("member_active")
    if member_active is not None and not member_active:
        return False
    if at_ms < grant["granted_at_unix_ms"]:
        return False
    revoked = grant.get("revoked_at_unix_ms")
    if revoked is not None and at_ms >= revoked:
        return False
    return True


def _has_lasting_admin_grant_at(grants: Sequence[Mapping[str, Any]], member_id: str, at_ms: int) -> bool:
    return any(g["member_id"] == member_id and _is_active_lasting_grant_at(g, at_ms) for g in grants)


def _is_break_glass_only_actor(ev: Mapping[str, Any], actor_id: str, at_ms: int) -> bool:
    if not actor_id:
        return False
    if _has_lasting_admin_grant_at(ev.get("admin_grants") or [], actor_id, at_ms):
        return False
    sessions_by_id: dict[str, Mapping[str, Any]] = {}
    for bg in ev.get("break_glass_sessions") or []:
        sessions_by_id[bg["id"]] = bg
        end_ms = bg["expires_at_unix_ms"]
        closed = bg.get("closed_at_unix_ms")
        if closed is not None and closed < end_ms:
            end_ms = closed
        if bg["opened_at_unix_ms"] <= at_ms <= end_ms:
            if actor_id in (bg.get("actor_ids") or []):
                return True
    for g in ev.get("break_glass_grants") or []:
        if g["member_id"] != actor_id:
            continue
        bg = sessions_by_id.get(g["session_id"])
        if bg is None:
            continue
        end_ms = bg["expires_at_unix_ms"]
        closed = bg.get("closed_at_unix_ms")
        if closed is not None and closed < end_ms:
            end_ms = closed
        start_ms = g["granted_at_unix_ms"] or bg["opened_at_unix_ms"]
        if start_ms <= at_ms <= end_ms:
            return True
    return False


def _is_forbidden_break_glass_action(action: str) -> bool:
    if action in _FORBIDDEN_BG_EXACT_ACTIONS:
        return True
    return any(action.startswith(p) for p in _FORBIDDEN_BG_PREFIXES)


def _resolve_dual_control_threshold(
    policies: Sequence[Mapping[str, Any]], adj: Mapping[str, Any]
) -> int:
    if adj.get("dual_control_threshold", 0) > 0:
        return adj["dual_control_threshold"]
    best: Mapping[str, Any] | None = None
    for p in policies:
        if p["effective_at_unix_ms"] <= adj["posted_at_unix_ms"]:
            if best is None or p["version"] > best["version"]:
                best = p
    if best is not None:
        return best.get("dual_control_threshold", 0)
    return 0


def _resolve_active_admin_count(ev: Mapping[str, Any], adj: Mapping[str, Any]) -> int:
    if adj.get("active_admin_count", 0) > 0:
        return adj["active_admin_count"]
    if ev.get("active_admin_count", 0) > 0:
        return ev["active_admin_count"]
    active = {
        g["member_id"]
        for g in (ev.get("admin_grants") or [])
        if _is_active_lasting_grant_at(g, adj["posted_at_unix_ms"])
    }
    return len(active)


def verify_admin_transitions(evidence: Mapping[str, Any]) -> dict[str, Any]:
    """Verify historical administrative transitions matching internal/verifyevidence.VerifyAdminTransitions.

    Emits a schema-valid ``circula.verification.result.v1`` result dictionary.
    """
    res = _ResultBuilder()
    net_id = evidence.get("network_id", "")
    scope = _scope_label(net_id)

    res.add_trust_assumption(
        "administrative transition verification assumes the supplied governance records reflect complete historical state; bind records to an externally checkpointed audit log to prevent omission by a malicious operator"
    )
    res.add_residual_risk(
        "without an externally signed checkpoint over the underlying audit trail, an operator could omit unauthorized administrative events from offline transition exports"
    )

    schema_ver = evidence.get("schema_version", "")
    if schema_ver and schema_ver != EVIDENCE_SCHEMA_VERSION:
        res.add_failure(
            "E_SCHEMA_UNSUPPORTED",
            "input",
            "critical",
            scope,
            "admin_evidence",
            net_id,
            "CPS-017",
            f"unsupported admin transition evidence schema_version {schema_ver!r}",
        )

    policies = evidence.get("policies") or []
    admin_grants = evidence.get("admin_grants") or []
    adjustments = evidence.get("adjustments") or []
    pending_adjustments = evidence.get("pending_adjustments") or []
    bg_sessions = evidence.get("break_glass_sessions") or []
    bg_grants = evidence.get("break_glass_grants") or []
    audit_events = evidence.get("audit_events") or []
    dispute_decisions = evidence.get("dispute_decisions") or []
    credential_resets = evidence.get("credential_resets") or []

    # 1. Policy version continuity & bounds (DOM-030 / DOM-031 / DEC-050)
    res.add_check("admin.policy_version_continuity")
    first_decimals: int | None = None
    for i, p in enumerate(policies):
        want_ver = i + 1
        pid = f"v{p['version']}"
        if p["version"] != want_ver:
            res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "DOM-030", f"policy version {p['version']} expected {want_ver}")
        if i > 0 and p["effective_at_unix_ms"] < policies[i - 1]["effective_at_unix_ms"]:
            res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "DOM-030", f"policy {pid} effective_at precedes previous version")
        dec = p.get("decimals")
        if dec is not None:
            if dec < 0 or dec > MAX_DECIMALS:
                res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "DEC-050", f"policy {pid} decimals {dec} outside 0..{MAX_DECIMALS}")
            if first_decimals is None:
                first_decimals = dec
            elif dec != first_decimals:
                res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "DOM-031", f"policy {pid} mutated immutable decimals from {first_decimals} to {dec}")
        if p["default_credit_limit"] < 0 or p["default_credit_limit"] > MAX_POLICY_AMOUNT:
            res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "DEC-050", f"policy {pid} default_credit_limit out of bounds")
        if p["max_tx_amount"] < 1 or p["max_tx_amount"] > MAX_POLICY_AMOUNT:
            res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "DEC-050", f"policy {pid} max_tx_amount out of bounds")
        if p["proposal_expiry_days"] < 1 or p["proposal_expiry_days"] > MAX_PROPOSAL_EXPIRY_DAYS:
            res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "DEC-050", f"policy {pid} proposal_expiry_days out of bounds")
        if p["dispute_window_days"] < 1 or p["dispute_window_days"] > MAX_DISPUTE_WINDOW_DAYS:
            res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "DEC-050", f"policy {pid} dispute_window_days out of bounds")
        sg = p.get("signup_grant", 0)
        if sg < 0 or sg > MAX_POLICY_AMOUNT:
            res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "DEC-050", f"policy {pid} signup_grant out of bounds")
        dct = p.get("dual_control_threshold", 0)
        if dct < 0 or dct > MAX_POLICY_AMOUNT:
            res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "DEC-050", f"policy {pid} dual_control_threshold out of bounds")
        changed_by = p.get("changed_by", "")
        if p.get("changed_by_break_glass", False) or _is_break_glass_only_actor(evidence, changed_by, p["effective_at_unix_ms"]):
            res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "SEC-013", f"policy {pid} changed by break-glass actor {changed_by!r}")
        if p["version"] > 1:
            if not changed_by.strip():
                res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "DOM-030", f"policy {pid} missing changed_by actor")
            elif admin_grants and changed_by not in ("system", "platform_operator"):
                if not _has_lasting_admin_grant_at(admin_grants, changed_by, p["effective_at_unix_ms"]):
                    res.add_failure("E_ADMIN_POLICY_VIOLATION", "admin", "critical", scope, "policy", pid, "DOM-030", f"policy {pid} actor {changed_by!r} lacked active lasting admin grant")

    # 2. Break-glass scope (SEC-013 / DEC-014 / A3-F02)
    res.add_check("admin.break_glass_scope")
    sessions_by_id: dict[str, Mapping[str, Any]] = {}
    for bg in bg_sessions:
        sessions_by_id[bg["id"]] = bg
        second_op = bg.get("second_operator", "").strip()
        primary_op = bg.get("operator_label", "").strip()
        if not second_op:
            res.add_failure("E_ADMIN_BREAK_GLASS_VIOLATION", "admin", "critical", scope, "break_glass_session", bg["id"], "SEC-013", f"break-glass session {bg['id']} missing second_operator")
        elif second_op.casefold() == primary_op.casefold():
            res.add_failure("E_ADMIN_BREAK_GLASS_VIOLATION", "admin", "critical", scope, "break_glass_session", bg["id"], "SEC-013", f"break-glass session {bg['id']} second_operator duplicates primary operator")
        dur = bg["expires_at_unix_ms"] - bg["opened_at_unix_ms"]
        if dur <= 0 or dur > BREAK_GLASS_MAX_DURATION_MS:
            res.add_failure("E_ADMIN_BREAK_GLASS_VIOLATION", "admin", "critical", scope, "break_glass_session", bg["id"], "DEC-014", f"break-glass session {bg['id']} duration {dur}ms exceeds 4h limit")
        closed = bg.get("closed_at_unix_ms")
        if closed is not None:
            actual_dur = closed - bg["opened_at_unix_ms"]
            if actual_dur < 0 or actual_dur > BREAK_GLASS_MAX_DURATION_MS:
                res.add_failure("E_ADMIN_BREAK_GLASS_VIOLATION", "admin", "critical", scope, "break_glass_session", bg["id"], "DEC-014", f"break-glass session {bg['id']} closed duration {actual_dur}ms exceeds 4h limit")

    windows: list[tuple[str, str, int, int]] = []
    for bg in bg_sessions:
        end_ms = bg["expires_at_unix_ms"]
        closed = bg.get("closed_at_unix_ms")
        if closed is not None and closed < end_ms:
            end_ms = closed
        for actor_id in bg.get("actor_ids") or []:
            if actor_id:
                windows.append((bg["id"], actor_id, bg["opened_at_unix_ms"], end_ms))
    for g in bg_grants:
        bg = sessions_by_id.get(g["session_id"])
        if bg is None:
            res.add_failure("E_ADMIN_BREAK_GLASS_VIOLATION", "admin", "critical", scope, "break_glass_grant", g["member_id"], "SEC-013", f"break-glass grant references unknown session {g['session_id']}")
            continue
        end_ms = bg["expires_at_unix_ms"]
        closed = bg.get("closed_at_unix_ms")
        if closed is not None and closed < end_ms:
            end_ms = closed
        start_ms = g["granted_at_unix_ms"] or bg["opened_at_unix_ms"]
        windows.append((bg["id"], g["member_id"], start_ms, end_ms))

    for aev in audit_events:
        if not _is_forbidden_break_glass_action(aev.get("action", "")):
            continue
        actor_under_bg = aev.get("actor_type") == "break_glass"
        matched_session = "actor_type:break_glass" if actor_under_bg else ""
        if not actor_under_bg:
            for sid, aid, start_ms, end_ms in windows:
                if aev.get("actor_id") == aid and start_ms <= aev["occurred_at_unix_ms"] <= end_ms:
                    if not _has_lasting_admin_grant_at(admin_grants, aid, aev["occurred_at_unix_ms"]):
                        actor_under_bg = True
                        matched_session = sid
                        break
        if actor_under_bg:
            res.add_failure("E_ADMIN_BREAK_GLASS_VIOLATION", "admin", "critical", scope, "audit_event", aev.get("id", ""), "A3-F02", f"forbidden action {aev.get('action')!r} performed by break-glass actor (session {matched_session})")

    # 3. Dual control adjustments (CPS-011 / SEC-011)
    res.add_check("admin.dual_control")
    if adjustments:
        pending_by_id = {pa["id"]: pa for pa in pending_adjustments}
        sorted_adjs = sorted(adjustments, key=lambda a: (a["posted_at_unix_ms"], a["tx_id"].encode("utf-8")))
        direct_history: dict[str, list[tuple[int, int]]] = {}

        for adj in sorted_adjs:
            kind = adj.get("kind", "")
            is_adj = kind == "" or kind == "adjustment"
            is_adj_rev = kind == "reversal" and adj.get("original_kind") == "adjustment"
            if not is_adj and not is_adj_rev:
                continue
            if adj["amount"] <= 0:
                res.add_failure("E_ADMIN_DUAL_CONTROL_VIOLATION", "admin", "critical", scope, "adjustment", adj["tx_id"], "LED-7", f"adjustment {adj['tx_id']} has non-positive amount")
                continue
            if adj.get("via_break_glass", False) or _is_break_glass_only_actor(evidence, adj["actor_id"], adj["posted_at_unix_ms"]):
                res.add_failure("E_ADMIN_BREAK_GLASS_VIOLATION", "admin", "critical", scope, "adjustment", adj["tx_id"], "A3-F02", f"adjustment {adj['tx_id']} executed under break-glass authority")

            threshold = _resolve_dual_control_threshold(policies, adj)
            active_admins = _resolve_active_admin_count(evidence, adj)
            cutoff_ms = adj["posted_at_unix_ms"] - ROLLING_CAP_WINDOW_MS
            rolling_prior = sum(
                amt for ts, amt in direct_history.get(adj["actor_id"], []) if cutoff_ms < ts <= adj["posted_at_unix_ms"]
            )

            pa_id = adj.get("pending_adjustment_id", "")
            needs_dc = False
            reason = ""
            if threshold > 0:
                if is_adj and adj["amount"] > threshold:
                    needs_dc = True
                    reason = f"amount {adj['amount']} exceeds dual_control_threshold {threshold}"
                elif is_adj_rev and active_admins >= 2 and adj["amount"] > threshold:
                    needs_dc = True
                    reason = f"adjustment reversal amount {adj['amount']} exceeds dual_control_threshold {threshold}"
                elif active_admins >= 2 and not pa_id:
                    if rolling_prior + adj["amount"] > threshold:
                        needs_dc = True
                        reason = f"rolling 24h direct total {rolling_prior + adj['amount']} exceeds dual_control_threshold {threshold}"

            if needs_dc or pa_id:
                if not pa_id:
                    res.add_failure("E_ADMIN_DUAL_CONTROL_VIOLATION", "admin", "critical", scope, "adjustment", adj["tx_id"], "CPS-011", f"adjustment {adj['tx_id']} bypassed dual control ({reason})")
                else:
                    pa = pending_by_id.get(pa_id)
                    if pa is None:
                        res.add_failure("E_ADMIN_DUAL_CONTROL_VIOLATION", "admin", "critical", scope, "adjustment", adj["tx_id"], "CPS-011", f"adjustment {adj['tx_id']} references missing pending_adjustment {pa_id!r}")
                    else:
                        if pa["status"] != "approved":
                            res.add_failure("E_ADMIN_DUAL_CONTROL_VIOLATION", "admin", "critical", scope, "pending_adjustment", pa["id"], "CPS-011", f"pending_adjustment {pa['id']} status {pa['status']!r} must be approved")
                        if pa["amount"] != adj["amount"]:
                            res.add_failure("E_ADMIN_DUAL_CONTROL_VIOLATION", "admin", "critical", scope, "pending_adjustment", pa["id"], "CPS-011", f"adjustment amount {adj['amount']} != pending_adjustment amount {pa['amount']}")
                        if not pa["proposer_id"] or not pa["approver_id"] or pa["approver_id"] == pa["proposer_id"]:
                            res.add_failure("E_ADMIN_DUAL_CONTROL_VIOLATION", "admin", "critical", scope, "pending_adjustment", pa["id"], "SEC-011", f"pending_adjustment {pa['id']} requires distinct non-empty proposer and approver")
                        if pa.get("proposer_break_glass", False) or _is_break_glass_only_actor(evidence, pa["proposer_id"], pa["proposed_at_unix_ms"]):
                            res.add_failure("E_ADMIN_DUAL_CONTROL_VIOLATION", "admin", "critical", scope, "pending_adjustment", pa["id"], "SEC-013", f"pending_adjustment {pa['id']} proposer acted under break-glass")
                        if pa.get("approver_break_glass", False) or _is_break_glass_only_actor(evidence, pa["approver_id"], pa["decided_at_unix_ms"]):
                            res.add_failure("E_ADMIN_DUAL_CONTROL_VIOLATION", "admin", "critical", scope, "pending_adjustment", pa["id"], "SEC-013", f"pending_adjustment {pa['id']} approver acted under break-glass")
                        if admin_grants:
                            active_lasting = False
                            ok_tenure = False
                            for g in admin_grants:
                                if g["member_id"] != pa["approver_id"] or not _is_active_lasting_grant_at(g, pa["decided_at_unix_ms"]):
                                    continue
                                active_lasting = True
                                if pa["decided_at_unix_ms"] - g["granted_at_unix_ms"] >= NEW_ADMIN_APPROVAL_DELAY_MS:
                                    ok_tenure = True
                                    break
                            if not active_lasting:
                                res.add_failure("E_ADMIN_DUAL_CONTROL_VIOLATION", "admin", "critical", scope, "pending_adjustment", pa["id"], "SEC-011", f"pending_adjustment {pa['id']} approver not an active lasting admin")
                            elif not ok_tenure:
                                res.add_failure("E_ADMIN_DUAL_CONTROL_VIOLATION", "admin", "critical", scope, "pending_adjustment", pa["id"], "SEC-011", f"pending_adjustment {pa['id']} approver lacked 24h admin tenure")

            if not pa_id or is_adj_rev:
                direct_history.setdefault(adj["actor_id"], []).append((adj["posted_at_unix_ms"], adj["amount"]))

    # 4. Dispute decision independence & AUD4-F02 cooldown / resetter conflicts (CPS-012)
    res.add_check("admin.dispute_independence")
    for d in dispute_decisions:
        did = d["dispute_id"]
        rev_id = d.get("reviewer_id", "")
        if not rev_id:
            res.add_failure("E_ADMIN_DISPUTE_CONFLICT", "admin", "critical", scope, "dispute", did, "CPS-012", f"dispute {did} has empty reviewer_id")
            continue
        if d.get("reviewer_break_glass", False) or _is_break_glass_only_actor(evidence, rev_id, d["decided_at_unix_ms"]):
            res.add_failure("E_ADMIN_DISPUTE_CONFLICT", "admin", "critical", scope, "dispute", did, "DEC-014", f"dispute {did} decided under break-glass authority")

        conflicts: dict[str, str] = {}

        def _add_conflict(mid: str | None, role: str) -> None:
            if mid and mid not in conflicts:
                conflicts[mid] = role

        _add_conflict(d.get("payer_id"), "payer")
        _add_conflict(d.get("payee_id"), "payee")
        _add_conflict(d.get("proposer_id"), "proposer")
        _add_conflict(d.get("acceptor_id"), "acceptor")
        _add_conflict(d.get("opener_id"), "opener")
        for pr in d.get("prior_reverser_ids") or []:
            _add_conflict(pr, "prior_reverser")
        if d.get("is_re_review", False):
            _add_conflict(d.get("original_reviewer_id"), "original_reviewer")

        if rev_id in conflicts:
            res.add_failure("E_ADMIN_DISPUTE_CONFLICT", "admin", "critical", scope, "dispute", did, "CPS-012", f"dispute {did} reviewer {rev_id!r} is conflicted ({conflicts[rev_id]})")

        last_rec = d.get("reviewer_last_recovered_at_unix_ms")
        if last_rec is not None and d["decided_at_unix_ms"] < last_rec + CREDENTIAL_RECOVERY_COOLDOWN_MS:
            res.add_failure("E_ADMIN_DISPUTE_CONFLICT", "admin", "critical", scope, "dispute", did, "AUD4-F02", f"dispute {did} reviewer {rev_id!r} within 72h recovery cooldown")

        rev_person_id = d.get("reviewer_person_id", "")
        for cr in credential_resets:
            if cr["occurred_at_unix_ms"] > d["decided_at_unix_ms"]:
                continue
            is_rev_target = (cr.get("target_member_id", "") == rev_id) or (
                bool(rev_person_id) and cr.get("target_person_id", "") == rev_person_id
            )
            if is_rev_target and d["decided_at_unix_ms"] < cr["occurred_at_unix_ms"] + CREDENTIAL_RECOVERY_COOLDOWN_MS:
                res.add_failure("E_ADMIN_DISPUTE_CONFLICT", "admin", "critical", scope, "dispute", did, "AUD4-F02", f"dispute {did} reviewer {rev_id!r} within 72h of credential reset")

        resetters: set[str] = {r for r in (d.get("resetter_member_ids") or []) if r}
        for cr in credential_resets:
            is_rev_target = (cr.get("target_member_id", "") == rev_id) or (
                bool(rev_person_id) and cr.get("target_person_id", "") == rev_person_id
            )
            if is_rev_target and cr.get("performed_by_member_id"):
                resetters.add(cr["performed_by_member_id"])
            rev_performed = (cr.get("performed_by_member_id", "") == rev_id) or (
                bool(rev_person_id) and cr.get("performed_by_person_id", "") == rev_person_id
            )
            if rev_performed and cr.get("target_member_id") and cr["target_member_id"] in conflicts:
                res.add_failure("E_ADMIN_DISPUTE_CONFLICT", "admin", "critical", scope, "dispute", did, "AUD4-F02", f"dispute {did} reviewer {rev_id!r} has resetter_conflict (reset {conflicts[cr['target_member_id']]})")

        for resetter_id in sorted(resetters):
            if resetter_id in conflicts:
                res.add_failure("E_ADMIN_DISPUTE_CONFLICT", "admin", "critical", scope, "dispute", did, "AUD4-F02", f"dispute {did} reviewer {rev_id!r} has resetter_conflict (resetter {resetter_id!r} is {conflicts[resetter_id]})")

    res.stats["policies"] = len(policies)
    res.stats["adjustments"] = len(adjustments)
    res.stats["break_glass_sessions"] = len(bg_sessions)
    res.stats["dispute_decisions"] = len(dispute_decisions)
    return res.finalize("self_consistent_only")
