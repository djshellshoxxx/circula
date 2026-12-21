"""Offline exact CPS-007 budget table and native differential qualification."""
import copy
import itertools
import json
import random
import subprocess
import sys
from pathlib import Path
from jsonschema import Draft202012Validator
from reference import strict_json

ROOT = Path(__file__).resolve().parents[1]
MIN, MAX = -(1 << 63), (1 << 63) - 1
OPS = ('reserve', 'settle', 'release')


def valid(s):
    l, c, p = s
    return min(s) >= 0 and c + p <= l


def remaining(s):
    return s[0] - s[1] - s[2] if valid(s) else 0


def evaluate(model, op, s, n):
    if any(type(x) is not int or not MIN <= x <= MAX for x in (*s, n)):
        raise ValueError('int64 domain')
    l, c, p = s
    flags = {'invalid': not valid(s), 'nonpositive': n <= 0,
             'exceeds_remaining': n > remaining(s), 'exceeds_committed': n > c}
    for row in model['rules'][op]:
        if all(flags[k] for k in row['when']):
            dc, dp = row['delta']
            after = (l, c + dc*n, p + dp*n)
            if any(not MIN <= x <= MAX for x in after):
                raise ValueError('post-state overflow')
            return row['error'] or 'ok', after
    raise ValueError('missing decision')


def check(model, op, s, n):
    code, after = evaluate(model, op, s, n)
    if code != 'ok':
        assert after == s, 'error mutated state'
    else:
        assert n > 0 and after[0] == s[0], 'accepted invalid amount or limit change'
        assert after[2] >= s[2], 'spent decreased'
        if valid(s):
            assert valid(after), 'invariant lost'
            assert remaining(after) == remaining(s) + {'reserve':-n,'settle':0,'release':n}[op]
    return (code, *after, str(valid(after)).lower(), remaining(after))


def replay(binary, model, cases):
    raw = ''.join(' '.join(map(str, (op, *s, n)))+'\n' for op,s,n in cases)
    proc = subprocess.run([binary], input=raw, text=True, capture_output=True, check=True, timeout=60)
    lines = proc.stdout.splitlines()
    assert len(lines) == len(cases), 'native result count'
    for (op,s,n), line in zip(cases,lines):
        want = ' '.join(map(str,check(model,op,s,n)))
        assert line == want, (op,s,n,want,line)
    return len(cases)


def main(binary):
    model = strict_json((ROOT/'budget-model.json').read_bytes())
    schema = strict_json((ROOT/'budget-model.schema.json').read_bytes())
    Draft202012Validator.check_schema(schema)
    validator = Draft202012Validator(schema)
    validator.validate(model)
    domain = (-2,-1,0,1,2,3,4,5)
    small = [(op,s,n) for s in itertools.product(domain,repeat=3) for n in domain for op in OPS]
    edge = (MIN,MIN+1,-1,0,1,MAX//2,MAX-1,MAX)
    boundary = [(op,s,n) for s in itertools.product(edge,repeat=3) for n in edge for op in OPS]
    rng = random.Random(167711)
    generated = []
    for _ in range(2000):
        l = rng.randrange(MAX+1)
        c = rng.randrange(l+1)
        p = rng.randrange(l-c+1)
        n = rng.choice((0,1,c,l-c-p,rng.randrange(1,MAX+1)))
        generated.extend((op,(l,c,p),n) for op in OPS)
    cases = small+boundary+generated
    count = replay(binary,model,cases)
    # Invalid pre-state release is a recovered implementation behavior, not approval.
    assert check(model,'release',(0,1,0),1) == ('ok',0,0,0,'true',0)
    assert check(model,'release',(-1,1,0),1) == ('ok',-1,0,0,'false',0)
    mutations = 0
    for op,idx,field,value in [('reserve',0,'error','exhausted'),('reserve',2,'delta',[0,0]),
                               ('settle',0,'when',['nonpositive']),('settle',3,'delta',[-1,0]),
                               ('release',2,'delta',[0,0])]:
        bad = copy.deepcopy(model)
        bad['rules'][op][idx][field] = value
        validator.validate(bad)
        try:
            replay(binary,bad,small)
        except (AssertionError,ValueError):
            mutations += 1
        else:
            raise AssertionError('mutation survived')
    print(json.dumps(dict(small=len(small),boundary=len(boundary),generated=len(generated),
                          native_matches=count,mutations_detected=mutations)))


if __name__ == '__main__':
    main(sys.argv[1])
