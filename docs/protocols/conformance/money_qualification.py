"""CPS-001 recovered money profile; synthetic offline inputs only."""
import copy
import json
import random
import re
import subprocess
import sys
from pathlib import Path

from jsonschema import Draft202012Validator, ValidationError

ROOT = Path(__file__).resolve().parents[1]
LO, HI, BOUND = -(1 << 63), (1 << 63) - 1, 1 << 62
# Go unicode.IsSpace / strings.TrimSpace, not Python's broader str.isspace.
SPACE = '\t\n\v\f\r \x85\xa0\u1680' + ''.join(map(chr, range(0x2000, 0x200b))) + '\u2028\u2029\u202f\u205f\u3000'


def strict(raw):
    def pairs(items):
        out = {}
        for k, v in items:
            if k in out:
                raise ValueError('duplicate key')
            out[k] = v
        return out
    def reject(_):
        raise ValueError('noninteger JSON number')
    obj = json.loads(raw.decode('utf-8'), object_pairs_hook=pairs, parse_constant=reject, parse_float=reject)
    # Reject unpaired surrogates in keys and values, including escaped forms.
    json.dumps(obj, ensure_ascii=False).encode('utf-8')
    return obj


def verify_native_output(raw, expected):
    actual = strict(raw)
    # Python equality treats bool as int; compare the JSON value types too.
    if json.dumps(actual, sort_keys=True) != json.dumps(expected, sort_keys=True):
        raise ValueError('native mismatch')


def integer(s):
    if not re.fullmatch(r'0|-?[1-9][0-9]{0,18}', s):
        raise ValueError('noncanonical integer')
    n = int(s)
    if not LO <= n <= HI:
        raise ValueError('int64 range')
    return n


def oracle(v):
    def error(field, detail):
        return {'code': 'validation-failed', 'field': field, 'detail': detail}
    op = v['op']
    if op == 'parse':
        d = v['decimals']
        if not 0 <= d <= 4:
            return error('decimals', 'out of range')
        s = v['text'].strip(SPACE)
        if not s:
            return error('amount', 'required')
        m = re.fullmatch(r'([0-9]+)(?:\.([0-9]+))?', s)
        if not m:
            return error('amount', 'not a number')
        w, f = m[1], m[2] or ''
        if len(f) > d:
            return error('amount', 'too many decimal places')
        digits = (w + f.ljust(d, '0')).lstrip('0') or '0'
        if len(digits) > 19 or int(digits) > HI:
            return error('amount', 'too large')
        return {'value': str(int(digits))}
    a = integer(v['a'])
    if op == 'format':
        d = v['decimals']
        q, r = divmod(abs(a), 10**d)
        return {'value': ('-' if a < 0 else '') + str(q) + (f'.{r:0{d}d}' if d else '')}
    if op not in ('checked', 'bounded'):
        raise ValueError('unknown op')
    n = a + integer(v['b'])
    ok = LO <= n <= HI and (op == 'checked' or -BOUND <= n <= BOUND)
    return {'value': str(n if ok else 0), 'ok': ok}


def generated():
    rng = random.Random(167001)
    edge = [LO, LO+1, -BOUND-1, -BOUND, -BOUND+1, -1, 0, 1, BOUND-1, BOUND, BOUND+1, HI-1, HI]
    for a in edge:
        for d in range(5):
            yield {'op':'format','a':str(a),'decimals':d}
        for b in edge:
            for op in ('checked','bounded'):
                yield {'op':op,'a':str(a),'b':str(b)}
    for _ in range(1000):
        a, b = (rng.randint(LO, HI) for _ in range(2))
        for op in ('checked','bounded'):
            yield {'op':op,'a':str(a),'b':str(b)}
        d = rng.randrange(5)
        yield {'op':'format','a':str(a),'decimals':d}
        positive = abs(a) % (HI+1)
        text = oracle({'op':'format','a':str(positive),'decimals':d})['value']
        yield {'op':'parse','text':'\u2003'+text+'\t','decimals':d}
    for s in ('+1','1e2','.1','1..2','1,2','1 2','１２','\x001','1\u200b','0'*5000+'1','9'*5000):
        for d in range(5):
            yield {'op':'parse','text':s,'decimals':d}


def qualify(binary=None):
    model = strict((ROOT/'money-model.json').read_bytes())
    schema = strict((ROOT/'money-model.schema.json').read_bytes())
    Draft202012Validator.check_schema(schema)
    validator = Draft202012Validator(schema)
    validator.validate(model)
    fixed = model['vectors']
    def verify(rows):
        for row in rows:
            if oracle(row['input']) != row['expected']:
                raise ValueError('oracle mismatch')
    verify(fixed)
    controls = 0
    for raw in (b'{"a":1,"a":2}', b'{"a":NaN}', b'{"a":1.0}', b'"\\ud800"', b'"\xff"'):
        try:
            strict(raw)
        except (ValueError, UnicodeError):
            controls += 1
        else:
            raise AssertionError('bad JSON accepted')
    for mutate in (lambda m: m['constants'].update(max_decimals=5), lambda m: m['vectors'][0]['input'].update(extra=True), lambda m: m['vectors'][-1]['expected'].update(ok=1)):
        bad = copy.deepcopy(model)
        mutate(bad)
        try:
            validator.validate(bad)
        except ValidationError:
            controls += 1
        else:
            raise AssertionError('bad schema accepted')
    for name in ('baseline', 'source_blobs'):
        bad_model = copy.deepcopy(model)
        if name == 'baseline':
            bad_model[name] += '\n'
        else:
            first = next(iter(bad_model[name]))
            bad_model[name][first] += '\n'
        try:
            validator.validate(bad_model)
        except ValidationError:
            controls += 1
        else:
            raise AssertionError('newline source binding accepted')
    bad = copy.deepcopy(fixed)
    bad[0]['expected']['value'] = '2551'
    validator.validate(dict(model, vectors=bad))
    try:
        verify(bad)
    except ValueError:
        controls += 1
    else:
        raise AssertionError('bad result accepted')
    for actual, expected in (
        ([{'value': '0', 'ok': 0}], [{'value': '0', 'ok': False}]),
        ([{'value': '0', 'ok': 1}], [{'value': '0', 'ok': True}]),
    ):
        try:
            verify_native_output(json.dumps(actual).encode(), expected)
        except ValueError:
            controls += 1
        else:
            raise AssertionError('numeric boolean result accepted')
    for ok in (False, True):
        verify_native_output(json.dumps([{'ok': ok, 'value': '0'}]).encode(),
                             [{'value': '0', 'ok': ok}])
    extra = [{'input':v,'expected':oracle(v)} for v in generated()]
    validator.validate(dict(model, vectors=extra))
    rows = fixed + extra
    if binary:
        raw = subprocess.run([binary], input=json.dumps([r['input'] for r in rows]).encode(), capture_output=True, check=True, timeout=30).stdout
        verify_native_output(raw, [r['expected'] for r in rows])
    return {'fixed':len(fixed),'generated':len(extra),'negative_controls':controls,'native':len(rows) if binary else 0}


if __name__ == '__main__':
    print(json.dumps(qualify(sys.argv[1] if len(sys.argv)==2 else None), sort_keys=True))
