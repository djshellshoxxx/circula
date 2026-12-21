"""Bounded CPS-007 differential check; no runtime or activation authority."""
import json
import random
import subprocess
import sys
from pathlib import Path

from reference import MIN, MAX, reward, strict_json

KEYS = ("base", "weight_bp", "privacy_bp", "quality_bp", "member_remaining",
        "category_remaining", "budget_remaining")
GO = ("Base", "WeightBP", "PrivacyBP", "QualityBP", "MemberRemaining",
      "CategoryRemaining", "BudgetRemaining")
FACTORS = (1, 2, 3)


def case(name, values, expected=None):
    data = {key: v if i in FACTORS else str(v)
            for i, (key, v) in enumerate(zip(KEYS, values, strict=True))}
    return name, data, expected


def cases():
    root = Path(__file__).resolve().parent.parent
    for filename in ("reward-vectors.json", "reward-boundary-vectors.json"):
        for v in strict_json((root / filename).read_bytes())["vectors"]:
            yield v["id"], v["input"], v["expected"]
    for b in (MIN, MIN+1, -1, 0, 1, MAX-1, MAX):
        for c in (MIN, -1, 0, 1, MAX-1, MAX):
            yield case(f"base-cap-{b}-{c}", (b, 10000, 10000, 10000, c, c, c))
    for i in FACTORS:
        for f in (-50001, -1, 0, 1, 9999, 10000, 10001, 49999, 50000, 50001):
            values = [MAX, 10000, 10000, 10000, MAX, MAX, MAX]
            values[i] = f
            yield case(f"factor-{i}-{f}", values)
    for factors in ((50000, 50000, 50000), (10001, 10000, 10000),
                    (50000, 10000, 10000), (49999, 49999, 49999)):
        product = factors[0]*factors[1]*factors[2]
        boundary = ((MAX+1)*10**12-1)//product
        for b in range(boundary-2, boundary+3):
            yield case(f"overflow-{factors}-{b}", (b, *factors, 0, MAX, MAX))
    rng = random.Random(167007)
    for i in range(2000):
        b = rng.choice([rng.randrange(MAX+1), rng.randrange(100000), MAX, 0, -1])
        f = [rng.choice([rng.randrange(50001), 0, 10000, 50000, -1, 50001]) for _ in FACTORS]
        caps = [rng.choice([rng.randrange(MIN, MAX+1), 0, 1, MAX]) for _ in FACTORS]
        yield case(f"generated-{i}", (b, *f, *caps))


def main(binary):
    wire, expected = [], []
    ids = set()
    for name, data, fixture in cases():
        if name in ids:
            raise ValueError(f"duplicate case: {name}")
        ids.add(name)
        result = reward(data)
        if fixture is not None and result != fixture:
            raise ValueError(f"reference fixture mismatch: {name}")
        wire.append({g: int(data[k]) for k, g in zip(KEYS, GO, strict=True)})
        expected.append((name, result))
    portable_count = len(wire)
    # Wide invalid factors are outside the portable JSON profile. Test Go's
    # semantic rejection separately, without widening the Python contract.
    for i in FACTORS:
        for f in (MIN, MIN+1, -(2**53), 2**53, MAX-1, MAX):
            values = [1, 10000, 10000, 10000, MAX, MAX, MAX]
            values[i] = f
            wire.append(dict(zip(GO, values, strict=True)))
            expected.append((f"go-only-factor-{i}-{f}", {"error": "input"}))
    proc = subprocess.run([binary], input=json.dumps(wire).encode(),
                          capture_output=True, check=True, timeout=60)
    actual = strict_json(proc.stdout)
    if not isinstance(actual, list) or len(actual) != len(expected):
        raise ValueError("response count")
    for (name, want), got in zip(expected, actual, strict=True):
        if got != want:
            raise ValueError(f"{name}: expected {want}, got {got}")
    print(json.dumps({"portable_matches": portable_count,
                      "go_only_invalid_factors": len(wire)-portable_count}))


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: reward_differential.py ADAPTER")
    main(sys.argv[1])
