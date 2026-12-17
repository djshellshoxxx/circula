"""Replay persistent CPS-006 multicategory vectors through the named Go adapter.
Offline synthetic fixtures only; not an activation tool or untrusted-input API.
"""
import copy
import itertools
import json
import subprocess
import sys
from pathlib import Path

from jsonschema import Draft202012Validator
from referencing import Registry, Resource
from reference import strict_json

ROOT = Path(__file__).resolve().parents[1]


def load(name):
    return strict_json((ROOT / name).read_bytes())


def preflight(data):
    base = load('controller-vector.schema.json')
    schema = load('controller-multicategory.schema.json')
    for item in (base, schema):
        Draft202012Validator.check_schema(item)
    registry = Registry().with_resource(
        'https://circula.invalid/cps/controller-vector.schema.json',
        Resource.from_contents(base))
    Draft202012Validator(schema, registry=registry).validate(data)
    if len(data['policy']['categories']) != 4 or len(data['prior']['categories']) != 4:
        raise ValueError('fixed four-category profile required')
    ids = [v['id'] for v in data['vectors']]
    if len(set(ids)) != len(ids):
        raise ValueError('duplicate vector id')


def samples(data):
    for v in data['vectors']:
        req = copy.deepcopy(dict(policy=data['policy'], prior=data['prior'], snapshot=v['snapshot']))
        req['policy']['version'] = int(req['policy']['version'])
        req['prior']['policy_version'] = int(req['prior']['policy_version'])
        expected = copy.deepcopy(v['expected'])
        expected.update(policy_version=req['policy']['version'], window_end=v['snapshot']['window_end'])
        expected['next']['policy_version'] = int(expected['next']['policy_version'])
        yield v['id'], req, {'candidate': expected}


def encode(x):
    return json.dumps(x, ensure_ascii=True, sort_keys=True, separators=(',', ':'))


def run(binary, cases):
    # Preserve input map ordering in the serialized requests; normalize only comparisons.
    for offset in range(0, len(cases), 32):
        batch = cases[offset:offset+32]
        raw = json.dumps([r for _, r, _ in batch], ensure_ascii=True).encode('ascii')
        result = subprocess.run([binary], input=raw, capture_output=True, check=True, timeout=30)
        got = strict_json(result.stdout)
        if type(got) is not list or len(got) != len(batch):
            raise ValueError('response count')
        for (name, _, expected), actual in zip(batch, got):
            if encode(expected) != encode(actual):
                raise ValueError(name + ': full candidate mismatch')


def qualify(binary, data):
    preflight(data)
    fixed = list(samples(data))
    run(binary, fixed)
    permuted = []
    # Exhaustively vary the prior map order and separately reverse snapshot maps.
    # Do not reorder policy categories: they are an ordered semantic input.
    for name, req, expected in fixed:
        for order in itertools.permutations(req['prior']['categories']):
            r = copy.deepcopy(req)
            r['prior']['categories'] = {k: r['prior']['categories'][k] for k in order}
            for k in ('observed', 'breached'):
                r['snapshot'][k] = dict(reversed(list(r['snapshot'][k].items())))
            permuted.append((name + ': map permutation', r, expected))
    run(binary, permuted)
    name, req, expected = fixed[0]
    controls = []
    for label, mutate, error in (
        ('stale', lambda r: r['prior'].update(policy_version=0), 'econ: state belongs to another policy version'),
        ('category order', lambda r: r['policy']['categories'].reverse(), 'econ: invalid policy'),
        ('missing memory', lambda r: r['prior']['categories'].pop(next(iter(r['prior']['categories']))), 'econ: invalid controller state'),
        ('invalid observation', lambda r: r['snapshot']['observed'].update(extra=dict(value_bp=-1, cohort=0)), 'econ: invalid snapshot'),
    ):
        r = copy.deepcopy(req)
        mutate(r)
        controls.append((label, r, {'error': error}))
    run(binary, controls)
    detected = 0
    for label, mutate in (
        ('wrong hash', lambda e: e['candidate'].update(input_hash='0'*64)),
        ('wrong delta', lambda e: e['candidate']['changes'][0].update(delta_bp=1)),
        ('wrong memory', lambda e: e['candidate']['next'].update(policy_version=0)),
        ('wrong order', lambda e: e['candidate']['changes'].reverse()),
    ):
        e = copy.deepcopy(expected)
        mutate(e)
        try:
            run(binary, [(label, req, e)])
        except ValueError as exc:
            if str(exc) != label + ': full candidate mismatch':
                raise
            detected += 1
        else:
            raise AssertionError(label + ': mutation survived')
    return dict(fixed=len(fixed), map_permutations=len(permuted),
                category_projections=sum(len(e['candidate']['changes']) for _, _, e in fixed + permuted),
                semantic_rejections=len(controls), expected_output_mutations_detected=detected)


if __name__ == '__main__':
    if len(sys.argv) != 2:
        raise SystemExit('usage: controller_fixed_go_qualification.py /path/to/controller-adapter')
    print(json.dumps(qualify(str(Path(sys.argv[1]).resolve()), load('controller-multicategory-vectors.json'))))
