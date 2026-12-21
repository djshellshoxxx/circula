"""CPS-013 audit hash chain schema, oracle, and Go differential qualification."""
import copy
import hashlib
import json
import random
import subprocess
import sys
import tempfile
from pathlib import Path

from jsonschema import Draft202012Validator, ValidationError
from reference import strict_json

ROOT = Path(__file__).resolve().parents[1]
REPO_ROOT = ROOT.parents[1]


def git_blob_sha1(path: Path) -> str:
    raw = path.read_bytes()
    return hashlib.sha1(f"blob {len(raw)}\0".encode("ascii") + raw).hexdigest()


def oracle_audit_hash(ev: dict) -> str:
    subj = sorted(ev["subject_ids"], key=lambda s: s.encode("utf-8"))
    parts = [
        ev["prev_hash"],
        ev["id"],
        ev["network_id"],
        str(ev["seq"]),
        str(ev["occurred_at_unix_ms"]),
        ev["actor_type"],
        ev["actor_id"],
        ev["action"],
        ev["target_type"],
        ev["target_id"],
        ev["request_id"],
        ev["idem_ref"],
        ev["summary_before"],
        ev["summary_after"],
        ev["reason"],
        ",".join(subj),
    ]
    return hashlib.sha256("\x1f".join(parts).encode("utf-8")).hexdigest()


def oracle_check_chain(events: list, head: dict | None) -> tuple[bool, list[str]]:
    findings = []
    after = 0
    prev = ""
    for e in events:
        seq = e["seq"]
        if seq != after + 1:
            findings.append(f"audit sequence gap before {seq}")
        elif e["prev_hash"] != prev:
            findings.append(f"audit event {seq} breaks the hash chain")
        elif oracle_audit_hash(e) != e["hash"]:
            findings.append(f"audit event {seq} content does not match its hash")
        after = seq
        prev = e["hash"]
    if head is None:
        if after > 0:
            findings.append(f"audit head record missing (chain ends at {after})")
    else:
        hs = head["seq"]
        hh = head["hash"]
        if hs <= 0:
            findings.append(f"recorded audit head has invalid sequence {hs}")
        elif hs != after or hh != prev:
            findings.append(
                f"audit chain ends at event {after} but the recorded head is {hs}: "
                "events were removed or the head was altered"
            )
    return len(findings) == 0, findings


def generated_events(seed: int = 167013, count: int = 200):
    rng = random.Random(seed)
    actors = [
        "member",
        "network_administrator",
        "dispute_reviewer",
        "platform_operator",
        "system",
        "person",
    ]
    tokens = ["", "a", "mem-alice", "mem-bob", "e\u0301", "\u00e9", "\ue000", "\U00010000", "\U0001f600", "net-1"]
    prev = ""
    for seq in range(1, count + 1):
        ev = {
            "prev_hash": prev,
            "id": f"aud-gen-{seq}",
            "network_id": "" if seq % 11 == 0 else "net-1",
            "seq": seq,
            "occurred_at_unix_ms": rng.choice([-1000, 0, 1700000000000 + seq * 17]),
            "actor_type": rng.choice(actors),
            "actor_id": rng.choice(tokens),
            "action": "transaction.completed",
            "target_type": "transaction",
            "target_id": f"tx-{seq}",
            "request_id": f"req-{seq}",
            "idem_ref": "" if seq % 3 == 0 else f"idem-{seq}",
            "summary_before": "" if seq % 2 == 0 else '{"status":"proposed"}',
            "summary_after": '{"status":"completed"}',
            "reason": rng.choice(tokens),
            "subject_ids": [rng.choice(tokens) for _ in range(rng.randrange(5))],
        }
        prev = oracle_audit_hash(ev)
        yield ev


def run_go_adapter(binary: Path, events: list[dict]) -> list[dict]:
    results = []
    for start in range(0, len(events), 1024):
        batch = events[start : start + 1024]
        proc = subprocess.run(
            [str(binary)],
            input=json.dumps(batch, ensure_ascii=False).encode("utf-8"),
            capture_output=True,
            check=True,
            timeout=30,
        )
        decoded = strict_json(proc.stdout)
        if not isinstance(decoded, list) or len(decoded) != len(batch):
            raise AssertionError("Go audit adapter response count mismatch")
        results.extend(decoded)
    return results


def qualify(binary_arg: str | None = None) -> dict:
    model = strict_json((ROOT / "audit-chain-model.json").read_bytes())
    schema = strict_json((ROOT / "audit-chain-model.schema.json").read_bytes())
    vectors_doc = strict_json((ROOT / "audit-chain-vectors.json").read_bytes())

    Draft202012Validator.check_schema(schema)
    validator = Draft202012Validator(schema)
    validator.validate(model)
    validator.validate(vectors_doc)

    # Verify source blob pins against current workspace files.
    for rel, pinned in model["source_blobs"].items():
        actual = git_blob_sha1(REPO_ROOT / rel)
        if actual != pinned:
            raise AssertionError(f"source blob mismatch for {rel}: {actual} != {pinned}")

    # Verify model and vectors baseline match.
    if model["baseline"] != vectors_doc["baseline"]:
        raise AssertionError("baseline mismatch between model and vectors")

    # Verify fixed event vectors with Python oracle and input immutability.
    seen_ids = set()
    event_inputs = []
    event_expected = []
    for v in vectors_doc["vectors"]:
        if v["id"] in seen_ids:
            raise AssertionError(f"duplicate vector id: {v['id']}")
        seen_ids.add(v["id"])
        before_subjects = list(v["input"]["subject_ids"])
        got_hash = oracle_audit_hash(v["input"])
        if v["input"]["subject_ids"] != before_subjects:
            raise AssertionError("oracle mutated subject_ids")
        if got_hash != v["expected"]["hash"]:
            raise AssertionError(f"oracle hash mismatch on {v['id']}: {got_hash} != {v['expected']['hash']}")
        event_inputs.append(v["input"])
        event_expected.append(v["expected"]["hash"])

    # Verify chains and collect all chain events for Go differential hash check.
    chain_ids = set()
    chain_events = []
    chain_event_hashes = []
    for c in vectors_doc["chains"]:
        if c["id"] in chain_ids:
            raise AssertionError(f"duplicate chain id: {c['id']}")
        chain_ids.add(c["id"])
        ok, findings = oracle_check_chain(c["events"], c["head"])
        if ok != c["expected_ok"] or findings != c["expected_findings"]:
            raise AssertionError(
                f"chain {c['id']} mismatch: got ({ok}, {findings}), expected ({c['expected_ok']}, {c['expected_findings']})"
            )
        for ev in c["events"]:
            ev_input = {k: v for k, v in ev.items() if k != "hash"}
            chain_events.append(ev_input)
            chain_event_hashes.append(oracle_audit_hash(ev_input))

    # Generated chain events for differential verification.
    gen = list(generated_events())
    gen_hashes = [oracle_audit_hash(ev) for ev in gen]
    ok_gen, findings_gen = oracle_check_chain(
        [dict(ev, hash=h) for ev, h in zip(gen, gen_hashes)],
        {"seq": len(gen), "hash": gen_hashes[-1]},
    )
    if not ok_gen or findings_gen:
        raise AssertionError(f"generated chain failed: {findings_gen}")

    # Differential verification against real Go integrity.AuditHash.
    all_inputs = event_inputs + chain_events + gen
    all_expected = event_expected + chain_event_hashes + gen_hashes

    def verify_with_binary(bin_path: Path):
        go_out = run_go_adapter(bin_path, all_inputs)
        for idx, (want, got) in enumerate(zip(all_expected, go_out)):
            if got != {"hash": want}:
                raise AssertionError(f"Go differential mismatch at index {idx}: got {got}, want {want}")

    if binary_arg is not None:
        verify_with_binary(Path(binary_arg))
    else:
        with tempfile.TemporaryDirectory(prefix="cps-audit-") as tmp:
            bin_path = Path(tmp) / "audit_adapter"
            subprocess.run(
                ["go", "build", "-o", str(bin_path), str(ROOT / "conformance" / "audit_adapter.go")],
                cwd=str(REPO_ROOT),
                check=True,
                timeout=120,
            )
            verify_with_binary(bin_path)

    # Negative controls: schema, strict JSON, and oracle sensitivity.
    controls = 0
    for raw in (b'{"a":1,"a":2}', b'{"a":NaN}', b'{"a":1.0}', b'"\\ud800"', b'{} {}'):
        try:
            strict_json(raw)
        except ValueError:
            controls += 1
        else:
            raise AssertionError("bad JSON accepted")

    for mutate in (
        lambda d: d.update(baseline=d["baseline"] + "\n"),
        lambda d: d["vectors"][0]["input"].update(actor_type="invalid_actor"),
        lambda d: d["vectors"][0]["input"].update(extra=True),
        lambda d: d["vectors"][0]["expected"].update(hash="z" * 64),
        lambda d: d["chains"][0].update(expected_ok="yes"),
    ):
        bad = copy.deepcopy(vectors_doc)
        mutate(bad)
        try:
            validator.validate(bad)
        except ValidationError:
            controls += 1
        else:
            raise AssertionError("invalid schema mutation accepted")

    bad_model = copy.deepcopy(model)
    bad_model["hash_algorithm"]["field_separator"] = "|"
    try:
        validator.validate(bad_model)
    except ValidationError:
        controls += 1
    else:
        raise AssertionError("invalid model mutation accepted")

    # Tampered vector detection control.
    tampered = copy.deepcopy(event_inputs[0])
    tampered["reason"] += "x"
    if oracle_audit_hash(tampered) == event_expected[0]:
        raise AssertionError("tampered event hash collided")
    controls += 1

    # Subject order invariance check.
    reordered = copy.deepcopy(vectors_doc["vectors"][3]["input"])
    reordered["subject_ids"].reverse()
    if oracle_audit_hash(reordered) != vectors_doc["vectors"][3]["expected"]["hash"]:
        raise AssertionError("subject order affected hash")
    controls += 1

    return {
        "fixed_vectors": len(event_inputs),
        "chains": len(vectors_doc["chains"]),
        "generated_events": len(gen),
        "go_differential_matches": len(all_inputs),
        "negative_controls": controls,
    }


if __name__ == "__main__":
    print(json.dumps(qualify(sys.argv[1] if len(sys.argv) == 2 else None), sort_keys=True))
