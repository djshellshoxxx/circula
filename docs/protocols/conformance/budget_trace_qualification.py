"""Fixed serial CPS-007 traces; trusted synthetic adapter, no runtime wiring."""
import copy
import json
import subprocess
import sys
from pathlib import Path
from jsonschema import Draft202012Validator, ValidationError

ROOT = Path(__file__).resolve().parents[1]
MIN, MAX = -(1 << 63), (1 << 63) - 1


def load(raw):
    if len(raw) > 1024 * 1024:
        raise ValueError('size')
    def pairs(items):
        out = {}
        for k, v in items:
            if k in out:
                raise ValueError('duplicate key')
            out[k] = v
        return out
    def bad(_):
        raise ValueError('nonfinite')
    try:
        return json.loads(raw.decode('utf-8'), object_pairs_hook=pairs, parse_constant=bad)
    except (RecursionError, UnicodeError) as exc:
        raise ValueError('invalid JSON') from exc


def number(s):
    n = int(s)
    if not MIN <= n <= MAX or str(n) != s:
        raise ValueError('int64')
    return n


def validate(data, validator):
    validator.validate(data)
    ids = set()
    for trace in data['traces']:
        if trace['id'] in ids:
            raise ValueError('duplicate trace id')
        ids.add(trace['id'])
        for x in trace['initial']:
            number(x)
        for _, n, _, state, _, remaining in trace['steps']:
            for x in [n, *state, remaining]:
                number(x)


def replay(binary, data, validator):
    validate(data, validator)
    count = 0
    for trace in data['traces']:
        state = trace['initial']
        for op, n, code, after, valid, remaining in trace['steps']:
            raw = ' '.join([op, *state, n]) + '\n'
            proc = subprocess.run([binary], input=raw, text=True, capture_output=True,
                                  check=True, timeout=10)
            actual = proc.stdout.split()
            want = [code, *after, str(valid).lower(), remaining]
            if actual != want:
                raise ValueError((trace['id'], count, want, actual))
            state = actual[1:4]
            count += 1
    return count


def main(binary):
    schema = load((ROOT / 'budget-traces.schema.json').read_bytes())
    Draft202012Validator.check_schema(schema)
    validator = Draft202012Validator(schema)
    raw = (ROOT / 'budget-traces.json').read_bytes()
    data = load(raw)
    count = replay(binary, data, validator)
    controls = []
    for change in ('duplicate-id', 'overflow', 'negative-zero', 'number', 'unknown-op', 'wrong-result'):
        bad = copy.deepcopy(data)
        trace = bad['traces'][0]
        if change == 'duplicate-id':
            bad['traces'].append(copy.deepcopy(trace))
        elif change == 'overflow':
            trace['initial'][0] = str(MAX + 1)
        elif change == 'negative-zero':
            trace['initial'][1] = '-0'
        elif change == 'number':
            trace['initial'][1] = 0
        elif change == 'unknown-op':
            trace['steps'][0][0] = 'refund'
        else:
            trace['steps'][0][5] = '4'
        try:
            replay(binary, bad, validator)
        except (ValueError, ValidationError):
            controls.append(change)
        else:
            raise RuntimeError('undetected: ' + change)
    for malformed in (b'{"a":1,"a":2}', b'{"a":NaN}', b'\xff', b'{}{}'):
        try:
            load(malformed)
        except ValueError:
            controls.append('malformed')
        else:
            raise RuntimeError('malformed accepted')
    print(json.dumps({'traces': len(data['traces']), 'steps': count, 'negative_controls': len(controls)}))


if __name__ == '__main__':
    main(sys.argv[1])
