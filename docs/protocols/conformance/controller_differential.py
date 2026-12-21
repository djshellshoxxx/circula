"""Offline Go/Python comparison of the recovered CPS-006 candidate rules."""
import copy
import json
import random
import subprocess
import sys
from pathlib import Path

from controller import qualify, replay
from reference import strict_json

ROOT = Path(__file__).resolve().parents[1]


def request(p, s, i):
    return copy.deepcopy(dict(policy=p, prior=s, snapshot=i))


def evaluate(r):
    return replay(r['policy'], r['prior'], r['snapshot'])


def go_request(r):
    wire = copy.deepcopy(r)
    wire['policy']['version'] = int(wire['policy']['version'])
    wire['prior']['policy_version'] = int(wire['prior']['policy_version'])
    return wire


def compare(binary, cases):
    for start in range(0, len(cases), 128):
        batch = cases[start:start+128]
        payload = json.dumps([go_request(r) for _, r, _ in batch]).encode('utf-8')
        result = subprocess.run([binary], input=payload, capture_output=True, check=True, timeout=30)
        results = strict_json(result.stdout)
        if type(results) is not list or len(results) != len(batch):
            raise ValueError('response count')
        for (name, r, error), got in zip(batch, results):
            if error is not None:
                try:
                    evaluate(r)
                except ValueError:
                    pass
                else:
                    raise ValueError(name + ': Python accepted invalid state')
                if got != {'error': error}:
                    raise ValueError(name + ': Go rejection mismatch')
                continue
            expected = evaluate(r)
            expected.update(policy_version=int(r['policy']['version']), window_end=r['snapshot']['window_end'])
            expected['next']['policy_version'] = int(expected['next']['policy_version'])
            if json.dumps(got, sort_keys=True) != json.dumps({'candidate': expected}, sort_keys=True):
                raise ValueError(name + ': candidate mismatch')


def cases():
    data = strict_json((ROOT / 'controller-vectors.json').read_bytes())
    qualify(data)
    p, s = data['policy'], data['prior']
    out = [(v['id'], request(p, s, v['snapshot']), None) for v in data['vectors']]
    multi = request(p, s, data['vectors'][0]['snapshot'])
    p, s, i = (multi[k] for k in ('policy', 'prior', 'snapshot'))
    ids = ['a', 'e\u0301', '\u00e9', '\ue000', '\U00010000', '\U0001f600'*16]
    ids.sort(key=lambda x: x.encode('utf-8'))
    template = p['categories'][0]
    p['categories'] = [dict(template, id=k, direction=(-1 if n%2 else 1), guardrails=['\ue000', '\U00010000'] if n%2 else []) for n, k in enumerate(ids)]
    s['categories'] = {k: dict(weight_bp=10000, prev_error_bp=-1, has_prev=True, windows=1) for k in reversed(ids)}
    i.update(observed={k: dict(value_bp=4000, cohort=50) for k in reversed(ids[:-1])}, breached={'\U00010000': True, '\ue000': True, 'ignored': False})
    for v in (0, 2**63-1, 2**63, 2**64-1):
        p['version'] = s['policy_version'] = str(v)
        out.append(('unicode-version-'+str(v), copy.deepcopy(multi), None))
    perm = copy.deepcopy(multi)
    for k in ('observed', 'breached'):
        perm['snapshot'][k] = dict(reversed(list(perm['snapshot'][k].items())))
    perm['prior']['categories'] = dict(reversed(list(perm['prior']['categories'].items())))
    if evaluate(perm) != evaluate(multi):
        raise ValueError('map order changed replay')
    out.append(('map-order', perm, None))
    for name, alter, error in (
        ('category-order', lambda r: r['policy']['categories'].reverse(), 'econ: invalid policy'),
        ('duplicate-category', lambda r: r['policy']['categories'].append(r['policy']['categories'][-1]), 'econ: invalid policy'),
        ('65-plus-byte-id', lambda r: r['policy']['categories'][-1].update(id='\U0001f600'*17), 'econ: invalid policy'),
        ('stale', lambda r: r['prior'].update(policy_version='1'), 'econ: state belongs to another policy version'),
        ('missing-state', lambda r: r['prior']['categories'].pop(ids[0]), 'econ: invalid controller state'),
        ('invalid-observation', lambda r: r['snapshot']['observed'].update(unknown=dict(value_bp=-1, cohort=0)), 'econ: invalid snapshot'),
    ):
        r = copy.deepcopy(multi)
        alter(r)
        out.append((name, r, error))
    rng = random.Random(167006)
    for n in range(1000):
        r = copy.deepcopy(multi)
        p, s, i = (r[k] for k in ('policy', 'prior', 'snapshot'))
        p['version'] = s['policy_version'] = str(rng.randrange(2**64))
        den = rng.randint(1, 1000)
        p['tuning'].update(alpha_num=rng.randint(1, den), alpha_den=den, step_cap_bp=rng.randint(2, 10000), deadband_bp=rng.randint(0, 1000000), min_windows=rng.choice([1, 7, 2**31-1]), min_cohort=rng.randint(1, 100))
        i['paused'] = rng.choice([False, True])
        i['observed'] = {}
        i['breached'] = {k: rng.choice([False, True]) for k in ('\ue000', '\U00010000', '')}
        for c in p['categories']:
            k = c['id']
            c.update(target_bp=rng.randint(0, 1000000), gain_bp=rng.randint(0, 50000))
            s['categories'][k].update(weight_bp=rng.randint(5000, 20000), prev_error_bp=rng.choice([-((2**53)-1), (2**53)-1, rng.randint(-1000000, 1000000)]), has_prev=rng.choice([False, True]), windows=rng.choice([0, 1, 7, 2**31-1, 2**53-1]))
            if rng.choice([False, True]):
                i['observed'][k] = dict(value_bp=rng.randint(0, 1000000), cohort=rng.randint(0, 100))
        out.append(('generated-'+str(n), r, None))
    return out


if __name__ == '__main__':
    if len(sys.argv) != 2:
        raise SystemExit('usage: controller_differential.py /path/to/controller-adapter')
    samples = cases()
    compare(str(Path(sys.argv[1]).resolve()), samples)
    print(json.dumps(dict(accepted=sum(e is None for _, _, e in samples), rejected=sum(e is not None for _, _, e in samples), seed=167006, generated=1000)))
