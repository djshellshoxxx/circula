"""CPS-004 portable arithmetic profile; no service authorization claim."""
import copy
import json
import random
import re
import sys
from pathlib import Path

from jsonschema import Draft202012Validator, ValidationError

B, P, LO, HI = 2**62, 2**50, -(2**63), 2**63-1


def strict(raw):
    def pairs(items):
        result = {}
        for k, v in items:
            if k in result:
                raise ValueError("duplicate key")
            result[k] = v
        return result
    def reject(_):
        raise ValueError("JSON number forbidden in decimal-string profile")
    return json.loads(raw.decode("utf-8", "strict"), object_pairs_hook=pairs,
                      parse_int=reject, parse_float=reject, parse_constant=reject)


def integer(v, low=LO, high=HI):
    if type(v) is not str or not re.fullmatch(r"0|-?[1-9][0-9]{0,18}", v):
        raise ValueError("noncanonical integer")
    n = int(v)
    if not low <= n <= high:
        raise ValueError("out of profile")
    return n


def evaluate(v):
    b, q, d = integer(v[0], -B, B), integer(v[1], -B, B), integer(v[2], 0, P)
    o = None if v[3] is None else integer(v[3], 0, P)
    e = None if v[4] is None else integer(v[4])
    now, r, x, s = integer(v[5]), integer(v[6], 0), integer(v[7], 1, P), integer(v[8], 0)
    if v[9] not in ("pay", "request") or type(v[10]) is not bool:
        raise ValueError("direction/system")
    limit = o if o is not None and (e is None or now < e) else d
    available = b + limit - r
    need = x + (s if v[9] == "request" else 0)
    if not LO <= available <= HI or not LO <= need <= HI:
        raise ValueError("unrepresentable arithmetic: outside portable profile")
    posting = ("payer-bound" if not -B <= b-x <= B else
               "payee-bound" if not -B <= q+x <= B else
               "credit" if not v[10] and b-x < -limit else "allow")
    return [str(limit), str(available), str(need), available >= need, posting]


def compare(v, expected):
    got = evaluate(v)
    if json.dumps(got) != json.dumps(expected):
        raise ValueError("vector mismatch")


def refuse(fn):
    try:
        fn()
    except (ValueError, ValidationError):
        return
    raise AssertionError("negative control accepted")


def run(root):
    model = strict((root / "capacity-model.json").read_bytes())
    # Schema uses integer-valued minItems, so normal decoding is intentional here.
    schema = json.loads((root / "capacity-model.schema.json").read_text())
    Draft202012Validator.check_schema(schema)
    validator = Draft202012Validator(schema)
    validator.validate(model)
    ids = set()
    for vector in model["vectors"]:
        if vector["id"] in ids:
            raise ValueError("duplicate vector ID")
        ids.add(vector["id"])
        compare(vector["input"], vector["expected"])
    rng = random.Random(167004)
    for _ in range(2000):
        b, q = rng.randrange(-B, B+1), rng.randrange(-B, B+1)
        d, o = rng.randrange(P+1), rng.choice([None, rng.randrange(P+1)])
        e, t = rng.choice([None, -1, 0, 1]), 0
        r, x, s = rng.randrange(P+1), rng.randrange(1, P+1), rng.randrange(P+1)
        direction, system = rng.choice(["pay", "request"]), rng.choice([False, True])
        v = [None if n is None else str(n) for n in [b,q,d,o,e,t,r,x,s]] + [direction,system]
        out = evaluate(v)
        lim = d if o is None or (e is not None and e <= t) else o
        # Algebraically rearranged predicates, not a separate implementation/runtime.
        assert out[0] == str(lim) and int(out[1])+r == b+lim
        assert out[3] == (b+lim >= r+x+(s if direction == "request" else 0))
        assert (out[4] == "allow") == (x <= b+B and x <= B-q and (system or x <= b+lim))
    for raw in [b'{"x":null,"x":null}', b'{"x":1}', b'{"x":1.0}', b'{"x":NaN}', b'"\xff"']:
        refuse(lambda: strict(raw))
    for idx, value in [(0,"01"),(0,"1\n"),(10,1),(9,"other")]:
        altered = copy.deepcopy(model)
        altered["vectors"][0]["input"][idx] = value
        refuse(lambda: validator.validate(altered))
    for idx, value in [(0,str(-B-1)),(2,str(P+1)),(7,"0"),(6,str(HI))]:
        v = model["vectors"][0]["input"].copy()
        v[idx] = value
        if idx == 6:
            v[0] = str(-B)
        refuse(lambda: evaluate(v))
    expected = model["vectors"][0]["expected"].copy()
    expected[3] = 1
    refuse(lambda: compare(model["vectors"][0]["input"], expected))
    print(f"fixed={len(ids)} generated_invariants=2000 negative=14")


if __name__ == "__main__":
    run(Path(sys.argv[1]) if len(sys.argv) == 2 else Path(__file__).resolve().parents[1])
