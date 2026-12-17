"""CPS-013 offline qualification of audit-hash-vectors.json (synthetic events, no database).

Checks strict JSON, schema, negative schema controls, deterministic regeneration, a literal
byte-framing hand check, the real Go integrity.AuditHash via the adapter over fixed vectors and
seeded random events (including 0x1F, comma, NUL, NFC/NFD and astral text), documented
ambiguity pairs, chain linkage and the Python port of the checkAudit finding rules (not run
against Go: checkAudit is unexported). Usage: audit_qualification.py [path/to/audit_adapter]
"""
import copy
import json
import random
import subprocess
import sys
import tempfile
from pathlib import Path

from jsonschema import Draft202012Validator

import audit_reference as ref
from reference import strict_json

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
REPO = ROOT.parent.parent
SEED = 20261217
GENERATED = 1500


def build_adapter(tmp):
    out = str(Path(tmp) / "audit_adapter")
    subprocess.run(["go", "build", "-o", out, "docs/protocols/conformance/audit_adapter.go"], cwd=REPO, check=True)
    return out


def go_hashes(adapter, events):
    r = subprocess.run([adapter], input=json.dumps(events).encode(), capture_output=True, check=True)
    return [x["hash"] for x in json.loads(r.stdout)]


def random_event(rng):
    alpha = ["", "a", "b", "m1", ",", "\u001f", "\u0000", "\n", "\u00e9", "e\u0301", "\U0001F600", "x y"]
    s = lambda: "".join(rng.choice(alpha) for _ in range(rng.randint(0, 3)))
    ints = [0, 1, -1, 7, 2**31, 2**53, 2**62, 2**63 - 1, -2**63 + 1]
    e = ref.event(prev_hash=rng.choice(["", "f" * 64, s()]), id=s(), network_id=s(), seq=str(rng.choice(ints)),
                  occurred_at_unix_ms=str(rng.choice([0, -1, 1765929600123, 253402300799999, rng.randint(-10**9, 10**13)])),
                  actor_type=s(), actor_id=s(), action=s(), target_type=s(), target_id=s(), request_id=s(),
                  idem_ref=s(), summary_before=s(), summary_after=s(), reason=s(),
                  subject_ids=[s() for _ in range(rng.randint(0, 4))])
    return e


def main():
    raw = (ROOT / "audit-hash-vectors.json").read_bytes()
    data = strict_json(raw)
    schema = strict_json((ROOT / "audit-hash-vector.schema.json").read_bytes())
    Draft202012Validator.check_schema(schema)
    validator = Draft202012Validator(schema)
    validator.validate(data)

    rejected = 0
    def reject(name, fn):
        nonlocal rejected
        d = copy.deepcopy(data)
        fn(d)
        assert not validator.is_valid(d), "schema accepted mutation: " + name
        rejected += 1
    reject("seq as integer", lambda d: d["vectors"][0]["event"].update(seq=1))
    reject("seq leading zero", lambda d: d["vectors"][0]["event"].update(seq="01"))
    reject("extra event key", lambda d: d["vectors"][0]["event"].update(extra="x"))
    reject("missing event key", lambda d: d["vectors"][0]["event"].pop("reason"))
    reject("subjects as string", lambda d: d["vectors"][0]["event"].update(subject_ids="a"))
    reject("short hash", lambda d: d["vectors"][0]["expected"].update(hash="abc"))
    reject("uppercase hash", lambda d: d["vectors"][0]["expected"].update(hash="A" * 64))
    reject("odd hex preimage", lambda d: d["vectors"][0]["expected"].update(preimage_hex="abc"))
    reject("wrong protocol", lambda d: d.update(protocol="CPS-007"))
    reject("empty chain", lambda d: d["chains"][0].update(events=[]))
    for bad in (b'{"a":1,"a":2}',):
        try:
            strict_json(bad)
            raise AssertionError("duplicate key accepted")
        except AssertionError:
            raise
        except Exception:
            pass

    assert raw.decode("utf-8") == ref.render(), "audit-hash-vectors.json is not the deterministic render"

    minimal = next(v for v in data["vectors"] if v["id"] == "minimal-empty")
    assert bytes.fromhex(minimal["expected"]["preimage_hex"]) == \
        b"\x1f" * 3 + b"1" + b"\x1f" + b"0" + b"\x1f" * 11, "byte framing hand check"
    assert len(minimal["expected"]["preimage_hex"]) // 2 == 17

    by_id = {v["id"]: v for v in data["vectors"]}
    for v in data["vectors"]:
        pre = ref.preimage(v["event"])
        assert pre.hex() == v["expected"]["preimage_hex"], v["id"]
        assert ref.audit_hash(v["event"]) == v["expected"]["hash"], v["id"]
    for p in data["ambiguity_pairs"]:
        assert by_id[p["a"]]["event"] != by_id[p["b"]]["event"], p["id"]
        assert by_id[p["a"]]["expected"]["hash"] == by_id[p["b"]]["expected"]["hash"], p["id"]

    chain = data["chains"][0]
    prev = ""
    for e, h in zip(chain["events"], chain["expected_hashes"], strict=True):
        assert e["prev_hash"] == prev and ref.audit_hash(e) == h
        prev = h

    with tempfile.TemporaryDirectory() as tmp:
        adapter = sys.argv[1] if len(sys.argv) > 1 else build_adapter(tmp)
        got = go_hashes(adapter, [v["event"] for v in data["vectors"]])
        for v, h in zip(data["vectors"], got, strict=True):
            assert h == v["expected"]["hash"], "go disagrees on " + v["id"]
        assert go_hashes(adapter, chain["events"]) == chain["expected_hashes"], "go disagrees on chain"
        for p in data["ambiguity_pairs"]:
            ga, gb = go_hashes(adapter, [by_id[p["a"]]["event"], by_id[p["b"]]["event"]])
            assert ga == gb, "go does not reproduce ambiguity " + p["id"]
        rng = random.Random(SEED)
        gen = [random_event(rng) for _ in range(GENERATED)]
        for e, h in zip(gen, go_hashes(adapter, gen), strict=True):
            assert ref.audit_hash(e) == h, "differential mismatch %r" % (e,)

    evs = chain["events"]
    def with_hash(es):
        out = []
        for e, h in zip(es, chain["expected_hashes"]):
            out.append(dict(e, hash=h))
        return out
    full = with_hash(evs)
    head = (4, chain["expected_hashes"][3])
    controls = 0
    def check(name, events, want, head=head, legacy=False):
        nonlocal controls
        got = ref.verify_chain(events, head, legacy)
        assert got == want, (name, got)
        controls += 1
    check("intact", full, [])
    edited = copy.deepcopy(full); edited[1]["reason"] = "tampered"
    check("edit without rehash", edited, ["audit event 2 content does not match its hash"])
    rehash = copy.deepcopy(edited); rehash[1]["hash"] = ref.audit_hash(rehash[1])
    check("edit with own rehash only", rehash, ["audit event 3 breaks the hash chain"])
    check("delete middle", full[:1] + full[2:], ["audit sequence gap before 3"])
    check("delete newest", full[:3], ["audit chain ends at event 3 but the recorded head is 4: events were removed "
                                      "or the head was altered"])
    check("head missing", full, ["audit head record missing (chain ends at 4)"], head=None)
    check("legacy without head, newest deleted", full[:3], [], legacy=True)
    check("head invalid sequence", full, ["recorded audit head has invalid sequence 0"], head=(0, ""))
    check("swap order", [full[0], full[2], full[1], full[3]], ["audit sequence gap before 3", "audit sequence gap before 2",
          "audit sequence gap before 4"])
    rewritten, prev = [], ""
    for e in evs:
        e2 = dict(copy.deepcopy(e), reason="rewritten", prev_hash=prev)
        e2["hash"] = ref.audit_hash(e2)
        prev = e2["hash"]
        rewritten.append(e2)
    check("whole-chain rewrite with new head is undetected (unkeyed)", rewritten, [], head=(4, prev))

    print(json.dumps({"vectors": len(data["vectors"]), "schema_mutations_rejected": rejected,
                      "ambiguity_pairs": len(data["ambiguity_pairs"]), "chain_events": len(evs),
                      "generated": GENERATED, "seed": SEED, "verify_controls": controls}))


if __name__ == "__main__":
    main()
