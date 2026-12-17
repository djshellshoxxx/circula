"""CPS-005 offline qualification of activity-vectors.json.

Draft recovery of internal/econ/activity.go; fixtures are not policy and no weight is
approved. Checks: strict JSON, schema, negative schema controls, deterministic regeneration,
independent Python evaluator, a literal hand check of the Go worked example, the Go adapter
over every fixed vector, a seeded Go/Python differential, and expected-output mutations.
Usage: python3 activity_qualification.py [path/to/activity_adapter]  (built on demand).
"""
import copy
import json
import random
import subprocess
import sys
import tempfile
from pathlib import Path

from jsonschema import Draft202012Validator

import activity_reference as ref
from reference import strict_json

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
REPO = ROOT.parent.parent
SEED = 20261217
GENERATED = 3000


def build_adapter(tmp):
    out = str(Path(tmp) / "activity_adapter")
    subprocess.run(["go", "build", "-o", out, "docs/protocols/conformance/activity_adapter.go"],
                   cwd=REPO, check=True)
    return out


def go_run(adapter, cases):
    wire = [{k: c[k] for k in ("op", "policy", "member", "events") if k in c} for c in cases]
    r = subprocess.run([adapter], input=json.dumps(wire).encode(), capture_output=True, check=True)
    return json.loads(r.stdout)


def mutate_schema_controls(data):
    def first(op):
        return next(i for i, v in enumerate(data["vectors"]) if v["op"] == op)
    s, v = first("score"), first("validate")
    muts = []

    def m(name, fn):
        d = copy.deepcopy(data)
        fn(d)
        muts.append((name, d))
    m("extra vector key", lambda d: d["vectors"][s].update(extra=1))
    m("missing expected", lambda d: d["vectors"][s].pop("expected"))
    m("score without member", lambda d: d["vectors"][s].pop("member"))
    m("validate with member", lambda d: d["vectors"][v].update(member="a"))
    m("ok true without aggregate flag", lambda d: d["vectors"][v]["expected"].pop("aggregate_listing_cap_rule_holds"))
    m("score ok true without breakdown", lambda d: d["vectors"][s]["expected"].pop("breakdown"))
    m("policy field missing", lambda d: d["vectors"][s]["policy"].pop("trade_weight"))
    m("policy int as string", lambda d: d["vectors"][s]["policy"].update(trade_weight="10"))
    m("policy int as float", lambda d: d["vectors"][s]["policy"].update(trade_weight=10.5))
    m("wrong protocol", lambda d: d.update(protocol="CPS-007"))
    m("short origin sha", lambda d: d["source"].update(origin_main="abc"))
    m("negative breakdown count", lambda d: d["vectors"][s]["expected"]["breakdown"].update(total=-1))
    bad = next(i for i, x in enumerate(data["vectors"]) if x["expected"].get("error") == "policy")
    m("policy error without field", lambda d: d["vectors"][bad]["expected"].pop("field"))
    m("unknown expected error", lambda d: d["vectors"][bad]["expected"].update(error="boom"))
    return muts


def random_case(rng):
    def policy():
        lw = rng.randint(0, 6)
        den = rng.randint(2, 12)
        p = dict(version="g", listing_weight=lw, trade_weight=lw + 1 + rng.randint(0, 12),
                 new_counterparty_bonus=rng.randint(1, 9), unique_item_bonus=rng.randint(1, 9),
                 repeat_decay_num=rng.randint(1, den - 1), repeat_decay_den=den,
                 max_repeats_counted=rng.randint(0, 4), max_listings_counted=rng.randint(1, 6))
        if rng.random() < 0.25:
            f = rng.choice(list(p))
            p[f] = "" if f == "version" else rng.choice([-1, 0, 1, 2, 2**20, 2**20 + 1, 2**31 - 1, 2**31])
        return p
    members, cps, items = ["a", "b", "c"], ["a", "b", "c", "d", "\u00e9", "e\u0301"], ["x", "y", "z", "w"]
    events = []
    for _ in range(rng.randint(0, 25)):
        kind = rng.choice(["listing", "listing", "purchase", "sale", "sale"])
        cp = "" if kind == "listing" else rng.choice(cps)
        e = ref.ev(kind, rng.choice(members), cp, rng.choice(items))
        if rng.random() < 0.01:
            e[rng.choice(["kind", "member", "counterparty", "item"])] = rng.choice(["", "refund"])
        events.append(e)
    return {"op": rng.choice(["score", "score", "score", "validate"]), "policy": policy(),
            "member": "" if rng.random() < 0.01 else "a", "events": events}


def main():
    raw = (ROOT / "activity-vectors.json").read_bytes()
    data = strict_json(raw)
    schema = strict_json((ROOT / "activity-vector.schema.json").read_bytes())
    Draft202012Validator.check_schema(schema)
    validator = Draft202012Validator(schema)
    validator.validate(data)

    dup_rejected = 0
    for bad in (b'{"a":1,"a":2}', b'{"vectors":[{"id":"x","id":"y"}]}'):
        try:
            strict_json(bad)
        except Exception:
            dup_rejected += 1
    assert dup_rejected == 2, "strict loader accepted duplicate keys"

    rejected = 0
    for name, mutated in mutate_schema_controls(data):
        assert not validator.is_valid(mutated), "schema accepted mutation: " + name
        rejected += 1

    assert raw.decode("utf-8") == ref.render(), "activity-vectors.json is not the deterministic render"

    for v in data["vectors"]:
        assert ref.evaluate(v) == v["expected"], "python evaluator disagrees on " + v["id"]

    worked = next(v for v in data["vectors"] if v["id"] == "score-worked-example")["expected"]["breakdown"]
    hand = dict(policy_version="fixture", listings=1, capped_listings=0, listing_points=1, trades=3,
                trade_points=25, repeat_trades=1, capped_trades=0, decayed_points=5, unique_counterparties=2,
                counterparty_bonus=10, unique_items=2, item_bonus=4, self_trades_rejected=1,
                ignored_events=1, total=40)  # literal copy of TestScoreWorkedExample
    assert worked == hand, "worked example differs from the Go test literal"

    with tempfile.TemporaryDirectory() as tmp:
        adapter = sys.argv[1] if len(sys.argv) > 1 else build_adapter(tmp)
        fixed = go_run(adapter, data["vectors"])
        for v, got in zip(data["vectors"], fixed, strict=True):
            assert got == v["expected"], "go adapter disagrees on %s: %r" % (v["id"], got)
        rng = random.Random(SEED)
        gen = [random_case(rng) for _ in range(GENERATED)]
        got = go_run(adapter, gen)
        kinds = {"ok": 0, "policy": 0, "invalid_event": 0}
        for c, g in zip(gen, got, strict=True):
            want = ref.evaluate(c)
            assert want == g, "differential mismatch %r: py=%r go=%r" % (c, want, g)
            kinds["ok" if want["ok"] else want["error"]] += 1
        assert all(kinds.values()), "generator missed a class: %r" % kinds

    detected = 0
    for v in data["vectors"]:
        if v["op"] == "score" and v["expected"]["ok"]:
            wrong = copy.deepcopy(v)
            wrong["expected"]["breakdown"]["total"] += 1
            assert ref.evaluate(v) != wrong["expected"]
            detected += 1
    print(json.dumps({"vectors": len(data["vectors"]), "schema_mutations_rejected": rejected,
                      "duplicate_key_rejections": dup_rejected, "generated": GENERATED, "seed": SEED,
                      "generated_classes": kinds, "go_matches_fixed": len(fixed),
                      "expected_mutations_detected": detected}))


if __name__ == "__main__":
    main()
