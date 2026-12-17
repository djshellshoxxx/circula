"""CPS-013 recovered audit hash-chain encoding: independent Python evaluator.

Draft recovery of internal/integrity/check.go AuditHash and the checkAudit loop at
origin/main 41bee415. The hash is unkeyed and detects silent edits only; it is not
tamper-proofing (owner decision DEC-044, spec DAT-030). Fixtures are synthetic.
Run with --write PATH to regenerate audit-hash-vectors.json deterministically.
"""
import hashlib
import json
import sys

SOURCE_SHA = "41bee41549c3e4c70c66cb2b31e860d5ec72e07f"
SEP = "\x1f"
INT64_MIN, INT64_MAX = -2**63, 2**63 - 1
FIELDS = ("prev_hash", "id", "network_id", "seq", "occurred_at_unix_ms", "actor_type", "actor_id", "action",
          "target_type", "target_id", "request_id", "idem_ref", "summary_before", "summary_after", "reason")


def preimage(e):
    """Exact bytes hashed: 16 UTF-8 fields joined by 0x1F, no prefix, suffix or escaping."""
    seq, ms = int(e["seq"]), int(e["occurred_at_unix_ms"])
    if not (INT64_MIN <= seq <= INT64_MAX and INT64_MIN <= ms <= INT64_MAX):
        raise ValueError("int64 range")
    subjects = sorted(e["subject_ids"], key=lambda s: s.encode("utf-8"))  # bytewise, no dedupe
    parts = [e[f] if f not in ("seq", "occurred_at_unix_ms") else str(int(e[f])) for f in FIELDS]
    parts.append(",".join(subjects))
    return SEP.join(parts).encode("utf-8")


def audit_hash(e):
    return hashlib.sha256(preimage(e)).hexdigest()


def verify_chain(events, head=None, legacy_without_head=False):
    """Port of the checkAudit finding rules. head is (seq, hash) or None when absent."""
    findings, after, prev = [], 0, ""
    for e in events:
        seq = int(e["seq"])
        if seq != after + 1:
            findings.append("audit sequence gap before %d" % seq)
        elif e["prev_hash"] != prev:
            findings.append("audit event %d breaks the hash chain" % seq)
        elif audit_hash(e) != e["hash"]:
            findings.append("audit event %d content does not match its hash" % seq)
        after, prev = seq, e["hash"]
    if legacy_without_head:
        return findings
    if head is None:
        if after > 0:
            findings.append("audit head record missing (chain ends at %d)" % after)
    elif head[0] <= 0:
        findings.append("recorded audit head has invalid sequence %d" % head[0])
    elif head[0] != after or head[1] != prev:
        findings.append("audit chain ends at event %d but the recorded head is %d: events were removed "
                        "or the head was altered" % (after, head[0]))
    return findings


def event(**kw):
    e = dict(prev_hash="", id="", network_id="", seq="1", occurred_at_unix_ms="0", actor_type="", actor_id="",
             action="", target_type="", target_id="", request_id="", idem_ref="", summary_before="",
             summary_after="", reason="", subject_ids=[])
    e.update(kw)
    return e


def vector_defs():
    typ = dict(id="0195f3a0-0000-7000-8000-000000000001", network_id="0195f3a0-0000-7000-8000-0000000000aa",
               seq="1", occurred_at_unix_ms="1765929600123", actor_type="member",
               actor_id="0195f3a0-0000-7000-8000-0000000000b1", action="trade.accepted", target_type="trade",
               target_id="0195f3a0-0000-7000-8000-0000000000c1", request_id="req-1", idem_ref="",
               summary_before='{"status":"proposed"}', summary_after='{"status":"accepted"}',
               reason="", subject_ids=["m-b", "m-a"])
    return [
        ("minimal-empty", "all text fields empty: preimage is fifteen 0x1F bytes around seq and ms digits", event()),
        ("typical-genesis", "typical first event of a network chain, subjects sorted before hashing", dict(typ)),
        ("typical-linked", "second event linked to a previous hash", dict(typ, seq="2", prev_hash="a" * 64)),
        ("subjects-sorted-not-deduped", "subject order is bytewise sorted; duplicates are kept",
         dict(typ, subject_ids=["m2", "m1", "m1"])),
        ("subjects-empty-list", "no subjects: last field is the empty string", dict(typ, subject_ids=[])),
        ("subjects-single-empty-string", "[''] joins to the same last field as []", dict(typ, subject_ids=[""])),
        ("subjects-one-with-comma", "['a,b'] joins to the same last field as ['a','b']", dict(typ, subject_ids=["a,b"])),
        ("subjects-two-split", "['a','b'] joins to 'a,b'", dict(typ, subject_ids=["a", "b"])),
        ("sep-injection-a", "id contains 0x1F: boundary shift between id and network_id",
         dict(typ, id="a\u001fb", network_id="c")),
        ("sep-injection-b", "same preimage as sep-injection-a with a different field split",
         dict(typ, id="a", network_id="b\u001fc")),
        ("platform-scope", "platform-level event has an empty network id", dict(typ, network_id="", actor_type="person")),
        ("time-epoch", "occurred_at 0", dict(typ, occurred_at_unix_ms="0")),
        ("time-pre-epoch", "occurred_at -1 ms (floor of the millisecond)", dict(typ, occurred_at_unix_ms="-1")),
        ("time-far-future", "occurred_at year 9999-12-31T23:59:59.999Z", dict(typ, occurred_at_unix_ms="253402300799999")),
        ("seq-max-int64", "largest int64 sequence number", dict(typ, seq="9223372036854775807")),
        ("unicode-fields", "UTF-8 bytes of e-acute, NFD e plus combining acute and an astral emoji",
         dict(typ, actor_id="\u00e9", reason="e\u0301 \U0001F600", summary_after="{\"n\":\"\\u003c\"}")),
        ("control-chars-reason", "newline, tab and NUL are hashed as raw bytes", dict(typ, reason="a\nb\tc\u0000d")),
    ]


def chain_defs():
    base = dict(network_id="0195f3a0-0000-7000-8000-0000000000aa", actor_type="member", actor_id="m1")
    evs = [
        event(id="id-1", seq="1", occurred_at_unix_ms="1000", action="member.created", target_type="member",
              target_id="m1", **base),
        event(id="id-2", seq="2", occurred_at_unix_ms="2000", action="trade.proposed", target_type="trade",
              target_id="t1", summary_after='{"amount":"100.00"}', subject_ids=["m2", "m1"], **base),
        event(id="id-3", seq="3", occurred_at_unix_ms="3000", action="trade.accepted", target_type="trade",
              target_id="t1", summary_before='{"status":"proposed"}', summary_after='{"status":"accepted"}',
              subject_ids=["m1", "m2"], **base),
        event(id="id-4", seq="4", occurred_at_unix_ms="4000", action="ledger.verified", target_type="network",
              target_id="n1", reason="scheduled", **base),
    ]
    prev, hashes = "", []
    for e in evs:
        e["prev_hash"] = prev
        prev = audit_hash(e)
        hashes.append(prev)
    return [{"id": "chain-4", "note": "four linked events; event[i].prev_hash is the previous hash, genesis is empty",
             "events": evs, "expected_hashes": hashes}]


def build():
    vectors = []
    for id_, note, e in vector_defs():
        e = event(**e)
        pre = preimage(e)
        vectors.append({"id": id_, "note": note, "event": e,
                        "expected": {"preimage_hex": pre.hex(), "hash": hashlib.sha256(pre).hexdigest()}})
    pairs = [
        {"id": "pair-subjects-comma", "a": "subjects-one-with-comma", "b": "subjects-two-split",
         "note": "different subject lists, identical hash"},
        {"id": "pair-subjects-empty", "a": "subjects-empty-list", "b": "subjects-single-empty-string",
         "note": "no subjects and one empty subject, identical hash"},
        {"id": "pair-separator", "a": "sep-injection-a", "b": "sep-injection-b",
         "note": "0x1F inside a field shifts the boundary, identical hash"},
    ]
    return {
        "protocol": "CPS-013", "version": "0.1-draft",
        "status": "recovered draft; synthetic events; hash is unkeyed and not tamper-proofing; not normative",
        "source": {"files": ["internal/integrity/check.go", "internal/service/audit.go", "internal/domain/audit.go"],
                   "origin_main": SOURCE_SHA},
        "vectors": vectors, "ambiguity_pairs": pairs, "chains": chain_defs(),
    }


def render():
    return json.dumps(build(), indent=2, ensure_ascii=True) + "\n"


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "--write":
        with open(sys.argv[2], "w", encoding="utf-8", newline="\n") as f:
            f.write(render())
    else:
        print(__doc__)
