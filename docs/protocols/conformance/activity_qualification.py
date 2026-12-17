"""CPS-005 activity weighting schema, Python oracle, and Go differential qualification."""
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
MAX_POLICY_VALUE = (1 << 31) - 1
MAX_REPEATS_CAP = 1 << 20
MAX_LISTINGS_CAP = 1 << 20
INT64_MIN, INT64_MAX = -(1 << 63), (1 << 63) - 1


def git_blob_sha1(path: Path) -> str:
    raw = path.read_bytes()
    return hashlib.sha1(f"blob {len(raw)}\0".encode("ascii") + raw).hexdigest()


def trunc_div(a: int, b: int) -> int:
    q = abs(a) // abs(b)
    return -q if (a < 0) ^ (b < 0) else q


def add_checked(a: int, b: int) -> int:
    s = a + b
    if not INT64_MIN <= s <= INT64_MAX:
        raise OverflowError("overflow")
    return s


def oracle_score(req: dict) -> dict:
    p = req["policy"]
    member = req["member"]
    events = req["events"]

    def pe(field: str, reason: str) -> dict:
        return {"error": "policy", "field": field, "reason": reason}

    if p["version"] == "":
        return pe("Version", "is empty")
    if p["listing_weight"] < 0 or p["listing_weight"] > MAX_POLICY_VALUE:
        return pe("ListingWeight", "out of range")
    if p["trade_weight"] < 1 or p["trade_weight"] > MAX_POLICY_VALUE:
        return pe("TradeWeight", "out of range")
    if p["listing_weight"] >= p["trade_weight"]:
        return pe("ListingWeight", "must be below TradeWeight")
    if p["new_counterparty_bonus"] < 1 or p["new_counterparty_bonus"] > MAX_POLICY_VALUE:
        return pe("NewCounterpartyBonus", "must be in [1, bound]")
    if p["unique_item_bonus"] < 1 or p["unique_item_bonus"] > MAX_POLICY_VALUE:
        return pe("UniqueItemBonus", "must be in [1, bound]")
    if p["repeat_decay_den"] < 1 or p["repeat_decay_den"] > MAX_POLICY_VALUE:
        return pe("RepeatDecayDen", "out of range")
    if p["repeat_decay_num"] < 1 or p["repeat_decay_num"] >= p["repeat_decay_den"]:
        return pe("RepeatDecayNum", "must satisfy 0 < Num < Den")
    if p["max_repeats_counted"] < 0 or p["max_repeats_counted"] > MAX_REPEATS_CAP:
        return pe("MaxRepeatsCounted", "out of range")
    if p["max_listings_counted"] < 1 or p["max_listings_counted"] > MAX_LISTINGS_CAP:
        return pe("MaxListingsCounted", "must be in [1, cap]")

    if member == "":
        return {"error": "invalid_event"}
    for ev in events:
        if ev["member"] == "" or ev["item"] == "":
            return {"error": "invalid_event"}
        if ev["kind"] == "listing":
            if ev["counterparty"] != "":
                return {"error": "invalid_event"}
        elif ev["kind"] in ("purchase", "sale"):
            if ev["counterparty"] == "":
                return {"error": "invalid_event"}
        else:
            return {"error": "invalid_event"}

    b = {
        "policy_version": p["version"],
        "listings": 0,
        "capped_listings": 0,
        "listing_points": 0,
        "trades": 0,
        "trade_points": 0,
        "repeat_trades": 0,
        "capped_trades": 0,
        "decayed_points": 0,
        "unique_counterparties": 0,
        "counterparty_bonus": 0,
        "unique_items": 0,
        "item_bonus": 0,
        "self_trades_rejected": 0,
        "ignored_events": 0,
        "total": 0,
    }
    cps: dict[str, list[int]] = {}
    items: set[str] = set()
    try:
        for ev in events:
            if ev["member"] != member:
                b["ignored_events"] += 1
                continue
            if ev["kind"] == "listing":
                b["listings"] += 1
                if b["listings"] - b["capped_listings"] > p["max_listings_counted"]:
                    b["capped_listings"] += 1
                    continue
                b["listing_points"] = add_checked(b["listing_points"], p["listing_weight"])
            else:
                if ev["counterparty"] == member:
                    b["self_trades_rejected"] += 1
                    continue
                cp = ev["counterparty"]
                if cp not in cps:
                    cps[cp] = [0, 0]
                    b["unique_counterparties"] += 1
                    b["counterparty_bonus"] = add_checked(b["counterparty_bonus"], p["new_counterparty_bonus"])
                    eff = p["trade_weight"]
                else:
                    st = cps[cp]
                    if st[0] > p["max_repeats_counted"]:
                        b["capped_trades"] += 1
                        b["decayed_points"] = add_checked(b["decayed_points"], p["trade_weight"])
                        eff = 0
                    else:
                        b["repeat_trades"] += 1
                        eff = trunc_div(st[1] * p["repeat_decay_num"], p["repeat_decay_den"])
                        b["decayed_points"] = add_checked(b["decayed_points"], p["trade_weight"] - eff)
                cps[cp][0] += 1
                cps[cp][1] = eff
                b["trades"] += 1
                b["trade_points"] = add_checked(b["trade_points"], eff)
                if ev["item"] not in items:
                    items.add(ev["item"])
                    b["unique_items"] += 1
                    b["item_bonus"] = add_checked(b["item_bonus"], p["unique_item_bonus"])
        total = 0
        for part in (b["listing_points"], b["trade_points"], b["counterparty_bonus"], b["item_bonus"]):
            total = add_checked(total, part)
        b["total"] = total
    except OverflowError:
        return {"error": "overflow"}
    return {"breakdown": b}


def assert_breakdown_invariants(req: dict, res: dict):
    if "breakdown" not in res:
        return
    p = req["policy"]
    b = res["breakdown"]
    assert b["total"] == b["listing_points"] + b["trade_points"] + b["counterparty_bonus"] + b["item_bonus"]
    assert b["listing_points"] == (b["listings"] - b["capped_listings"]) * p["listing_weight"]
    assert b["listings"] - b["capped_listings"] <= p["max_listings_counted"]
    assert b["trade_points"] + b["decayed_points"] == b["trades"] * p["trade_weight"]
    assert b["trades"] == b["unique_counterparties"] + b["repeat_trades"] + b["capped_trades"]
    assert b["counterparty_bonus"] == b["unique_counterparties"] * p["new_counterparty_bonus"]
    assert b["item_bonus"] == b["unique_items"] * p["unique_item_bonus"]


def generated_cases(seed: int = 167005, count: int = 500):
    rng = random.Random(seed)
    members = ["mem-a", "mem-b", "mem-c", "mem-\u00e9"]
    items = ["item-1", "item-2", "item-3", "item-\U0001f600"]
    for i in range(count):
        lw = rng.choice([0, 1, 5, 50])
        tw = lw + rng.choice([1, 5, 25, 100])
        den = rng.choice([2, 3, 10, 100])
        num = rng.randint(1, den - 1)
        policy = {
            "version": f"gen-{i}",
            "listing_weight": lw,
            "trade_weight": tw,
            "new_counterparty_bonus": rng.choice([1, 5, 30]),
            "unique_item_bonus": rng.choice([1, 2, 20]),
            "repeat_decay_num": num,
            "repeat_decay_den": den,
            "max_repeats_counted": rng.choice([0, 1, 2, 5]),
            "max_listings_counted": rng.choice([1, 2, 5, 10]),
        }
        evs = []
        for _ in range(rng.randrange(18)):
            kind = rng.choice(["listing", "purchase", "sale"])
            m = rng.choice(members)
            cp = "" if kind == "listing" else rng.choice(members)
            evs.append({"kind": kind, "member": m, "counterparty": cp, "item": rng.choice(items)})
        yield {"policy": policy, "member": "mem-a", "events": evs}


def run_go_adapter(binary: Path, requests: list[dict]) -> list[dict]:
    results = []
    for start in range(0, len(requests), 512):
        batch = requests[start : start + 512]
        proc = subprocess.run(
            [str(binary)],
            input=json.dumps(batch, ensure_ascii=False).encode("utf-8"),
            capture_output=True,
            check=True,
            timeout=30,
        )
        decoded = strict_json(proc.stdout)
        if not isinstance(decoded, list) or len(decoded) != len(batch):
            raise AssertionError("Go activity adapter response count mismatch")
        results.extend(decoded)
    return results


def qualify(binary_arg: str | None = None) -> dict:
    model = strict_json((ROOT / "activity-model.json").read_bytes())
    schema = strict_json((ROOT / "activity-model.schema.json").read_bytes())
    vectors_doc = strict_json((ROOT / "activity-vectors.json").read_bytes())

    Draft202012Validator.check_schema(schema)
    validator = Draft202012Validator(schema)
    validator.validate(model)
    validator.validate(vectors_doc)

    for rel, pinned in model["source_blobs"].items():
        actual = git_blob_sha1(REPO_ROOT / rel)
        if actual != pinned:
            raise AssertionError(f"source blob mismatch for {rel}: {actual} != {pinned}")

    if model["baseline"] != vectors_doc["baseline"]:
        raise AssertionError("baseline mismatch between model and vectors")

    seen_ids = set()
    fixed_reqs = []
    fixed_expected = []
    for v in vectors_doc["vectors"]:
        if v["id"] in seen_ids:
            raise AssertionError(f"duplicate vector id: {v['id']}")
        seen_ids.add(v["id"])
        before = copy.deepcopy(v["input"])
        got = oracle_score(v["input"])
        if v["input"] != before:
            raise AssertionError(f"oracle mutated input on {v['id']}")
        if got != v["expected"]:
            raise AssertionError(f"oracle mismatch on {v['id']}: {got} != {v['expected']}")
        assert_breakdown_invariants(v["input"], got)
        fixed_reqs.append(v["input"])
        fixed_expected.append(v["expected"])

    gen_reqs = list(generated_cases())
    gen_expected = [oracle_score(r) for r in gen_reqs]
    for r, res in zip(gen_reqs, gen_expected):
        assert_breakdown_invariants(r, res)

    all_reqs = fixed_reqs + gen_reqs
    all_expected = fixed_expected + gen_expected

    def verify_with_binary(bin_path: Path):
        go_out = run_go_adapter(bin_path, all_reqs)
        for idx, (want, got) in enumerate(zip(all_expected, go_out)):
            if json.dumps(got, sort_keys=True) != json.dumps(want, sort_keys=True):
                raise AssertionError(f"Go differential mismatch at index {idx}: got {got}, want {want}")

    if binary_arg is not None:
        verify_with_binary(Path(binary_arg))
    else:
        with tempfile.TemporaryDirectory(prefix="cps-activity-") as tmp:
            bin_path = Path(tmp) / "activity_adapter"
            subprocess.run(
                ["go", "build", "-o", str(bin_path), str(ROOT / "conformance" / "activity_adapter.go")],
                cwd=str(REPO_ROOT),
                check=True,
                timeout=120,
            )
            verify_with_binary(bin_path)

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
        lambda d: d["vectors"][0]["input"].update(extra=True),
        lambda d: d["vectors"][0]["input"]["policy"].update(listing_weight="1"),
        lambda d: d["vectors"][0]["expected"]["breakdown"].update(total=-1),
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
    bad_model["scoring_rules"]["listings_earn_item_bonus"] = True
    try:
        validator.validate(bad_model)
    except ValidationError:
        controls += 1
    else:
        raise AssertionError("invalid model mutation accepted")

    # Wrong expected breakdown detection control.
    wrong = copy.deepcopy(fixed_expected[0])
    wrong["breakdown"]["total"] += 1
    if oracle_score(fixed_reqs[0]) == wrong:
        raise AssertionError("wrong breakdown accepted")
    controls += 1

    return {
        "fixed_vectors": len(fixed_reqs),
        "generated_cases": len(gen_reqs),
        "go_differential_matches": len(all_reqs),
        "negative_controls": controls,
    }


if __name__ == "__main__":
    print(json.dumps(qualify(sys.argv[1] if len(sys.argv) == 2 else None), sort_keys=True))
