"""CPS-006 pinned offline schema/linkage gate; not a production validator.

Run without arguments for preflight, or --run-node to gate the existing
composition runner. Requires jsonschema 4.x and referencing; no new app deps.
Semantic qualification delegates to the existing portable Python replay;
this does not broaden the profile to arbitrary Go inputs.
"""
import argparse
import copy
import hashlib
import json
import subprocess
import unittest
from pathlib import Path
from unittest.mock import patch

from jsonschema import Draft202012Validator, ValidationError
from referencing import Registry, Resource
from reference import strict_json
from controller import replay

ROOT = Path(__file__).resolve().parents[1]
PINS = {
    'controller-math.json': '34975284c7e8caaa05528e807351b4d7875d2e00',
    'controller-decisions.json': '7e40343d6739d0aba9a8a88f838ac933d73c02ec',
    'controller-vectors.json': '625a4b2adc6ec19b46e7a581f76cafd883b6024a',
    'controller-multicategory-vectors.json': '398c61c4442743c8591e283bb76ff75c27bc9ae8',
    'controller-math.schema.json': '904b674710e3cc5d64a2746174b7ccb91c14408b',
    'controller-decisions.schema.json': 'f49ee127649aee1f6c6a786b44571b72c26c5ed8',
    'controller-vector.schema.json': '12df268ad7e43cdbe209ef5a3ffa0b0c005ca0ba',
    'controller-multicategory.schema.json': '70458957ebf3e9137eb2b1853c297e76b1ae0425',
}
PAIRS = {
    'controller-math.json': 'controller-math.schema.json',
    'controller-decisions.json': 'controller-decisions.schema.json',
    'controller-vectors.json': 'controller-vector.schema.json',
    'controller-multicategory-vectors.json': 'controller-multicategory.schema.json',
}
DIALECT = 'https://json-schema.org/draft/2020-12/schema'
BASE_ID = 'https://circula.invalid/cps/controller-vector.schema.json'


def decode_pinned(name, raw):
    digest = hashlib.sha1(f'blob {len(raw)}\0'.encode() + raw).hexdigest()
    if digest != PINS[name]:
        raise ValueError('unqualified input blob ' + name)
    return strict_json(raw)


def load(root=ROOT):
    return {name: decode_pinned(name, (root / name).read_bytes()) for name in PINS}


def schema_check(data):
    for name in PAIRS.values():
        schema = data[name]
        if schema.get('$schema') != DIALECT:
            raise ValueError('schema dialect ' + name)
        Draft202012Validator.check_schema(schema)
    # Registry has no remote retrieval callback; only the existing local base
    # schema is registered for the multicategory external-reference URI.
    registry = Registry().with_resource(BASE_ID, Resource.from_contents(data[PAIRS['controller-vectors.json']]))
    for name, schema in PAIRS.items():
        Draft202012Validator(data[schema], registry=registry).validate(data[name])


def linkage_check(data):
    math, decisions = (data[n] for n in ('controller-math.json', 'controller-decisions.json'))
    if any(math[k] != decisions[k] for k in ('protocol', 'version', 'status', 'baseline')) or math['source_blobs']['controller'] != decisions['source_blob']:
        raise ValueError('model source/profile mismatch')
    counts = []
    for name in ('controller-vectors.json', 'controller-multicategory-vectors.json'):
        f = data[name]
        ids = [c['id'] for c in f['policy']['categories']]
        version = f['policy']['version']
        if len(ids) != len(set(ids)) or set(ids) != set(f['prior']['categories']) or f['prior']['policy_version'] != version:
            raise ValueError('policy/prior linkage')
        seen = set()
        for v in f['vectors']:
            if v['id'] in seen:
                raise ValueError('duplicate vector id')
            seen.add(v['id'])
            e = v['expected']
            changes = [e['change']] if name == 'controller-vectors.json' else e['changes']
            if [c['id'] for c in changes] != ids or set(e['next']['categories']) != set(ids) or e['next']['policy_version'] != version:
                raise ValueError('expected candidate linkage')
        counts.append(len(seen))
    return counts


def semantic_check(data):
    """Check all fixed inputs and expected projections against the Python oracle."""
    count = 0
    for name in ('controller-vectors.json', 'controller-multicategory-vectors.json'):
        f = data[name]
        for v in f['vectors']:
            got = replay(f['policy'], f['prior'], v['snapshot'])
            if name == 'controller-vectors.json':
                if len(got['changes']) != 1:
                    raise ValueError('single-category projection')
                got['change'] = got.pop('changes')[0]
            if json.dumps(got, sort_keys=True) != json.dumps(v['expected'], sort_keys=True):
                raise ValueError('semantic mismatch ' + v['id'])
            count += 1
    return count


def preflight(root=ROOT):
    data = load(root)
    schema_check(data)
    counts = linkage_check(data)
    return {'pinned_assets': len(PINS), 'schemas': len(PAIRS), 'instances': len(PAIRS),
            'fixed_vectors': sum(counts), 'semantic_vectors': semantic_check(data)}


def qualify(root=ROOT, run_node=False):
    report = preflight(root)
    if run_node:
        # The existing JS runner independently re-pins its four data assets.
        # Trusted checkout only; this is not hostile concurrent-file isolation.
        result = subprocess.run(['node', str(root / 'conformance/controller_composed_qualification.mjs')], check=True, capture_output=True, timeout=120)
        composition = strict_json(result.stdout)
        expected = {'fixed': 8, 'projections': 17, 'generated': 2000, 'categories': 6000,
                    'reasons': ['bounded', 'frozen_missing', 'frozen_small_cohort', 'frozen_warmup',
                                'held_at_target', 'increase_blocked', 'moved'],
                    'seed': 167708, 'rejected': 6, 'detected': 5, 'hashDetected': 1, 'envelopeDetected': 4}
        if json.dumps(composition, sort_keys=True) != json.dumps(expected, sort_keys=True):
            raise ValueError('unexpected composition result')
        report['composition'] = composition
    return report


class PreflightTests(unittest.TestCase):
    def setUp(self):
        self.data = load()

    def test_exact_assets(self):
        self.assertEqual(preflight(), {'pinned_assets': 8, 'schemas': 4, 'instances': 4, 'fixed_vectors': 8, 'semantic_vectors': 8})

    def test_pin_controls(self):
        for name in PINS:
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, 'unqualified input blob'):
                decode_pinned(name, (ROOT / name).read_bytes() + b' ')

    def test_schema_controls(self):
        for name, mutate in (
            ('controller-math.json', lambda d: d.update(stages=[])),
            ('controller-decisions.json', lambda d: d['tables'][0]['rows'][0]['when'].update(seen=1)),
            ('controller-vectors.json', lambda d: d['vectors'][0]['expected'].update(input_hash='0')),
            ('controller-multicategory-vectors.json', lambda d: d['vectors'][0]['snapshot'].update(paused='false')),
        ):
            with self.subTest(name=name), self.assertRaises(ValidationError):
                data = copy.deepcopy(self.data)
                mutate(data[name])
                schema_check(data)

    def test_linkage_controls(self):
        for name, mutate in (
            ('controller-decisions.json', lambda d: d.update(baseline='0'*40)),
            ('controller-decisions.json', lambda d: d.update(source_blob='0'*40)),
            ('controller-vectors.json', lambda d: d['prior'].update(policy_version='0')),
            ('controller-vectors.json', lambda d: d['vectors'].append(copy.deepcopy(d['vectors'][0]))),
            ('controller-vectors.json', lambda d: d['vectors'][0]['expected']['change'].update(id='wrong')),
            ('controller-multicategory-vectors.json', lambda d: d['vectors'][0]['expected']['changes'].reverse()),
            ('controller-multicategory-vectors.json', lambda d: d['vectors'][0]['expected']['next'].update(policy_version='0')),
        ):
            with self.subTest(name=name):
                data = copy.deepcopy(self.data)
                mutate(data[name])
                schema_check(data)
                with self.assertRaises(ValueError):
                    linkage_check(data)

    def test_semantic_controls(self):
        name = 'controller-vectors.json'
        for label, mutate, error in (
            ('alpha', lambda f: f['policy']['tuning'].update(alpha_num=16), 'tuning'),
            ('bounds', lambda f: f['policy']['categories'][0].update(lower_bp=21000), 'category bounds'),
            ('immovable', lambda f: f['policy']['categories'][0].update(lower_bp=1), 'immovable lower bound'),
            ('prior weight', lambda f: f['prior']['categories']['participation'].update(weight_bp=1), 'integer profile'),
            ('hash', lambda f: f['vectors'][0]['expected'].update(input_hash='0'*64), 'semantic mismatch normal'),
            ('delta', lambda f: f['vectors'][0]['expected']['change'].update(delta_bp=1), 'semantic mismatch normal'),
            ('memory', lambda f: f['vectors'][0]['expected']['next']['categories']['participation'].update(windows=2), 'semantic mismatch normal'),
        ):
            with self.subTest(label=label):
                data = copy.deepcopy(self.data)
                mutate(data[name])
                schema_check(data)
                linkage_check(data)
                with self.assertRaisesRegex(ValueError, error):
                    semantic_check(data)

    def test_semantic_failure_never_launches_node(self):
        with patch(__name__ + '.semantic_check', side_effect=ValueError('semantic rejected')), patch('subprocess.run') as child:
            with self.assertRaisesRegex(ValueError, 'semantic rejected'):
                qualify(run_node=True)
            child.assert_not_called()

    def test_failed_preflight_never_launches_node(self):
        with patch(__name__ + '.preflight', side_effect=ValueError('preflight rejected')), patch('subprocess.run') as child:
            with self.assertRaisesRegex(ValueError, 'preflight rejected'):
                qualify(run_node=True)
            child.assert_not_called()

    def test_success_dispatch_and_failure_propagation(self):
        with patch('subprocess.run') as child:
            good = {'fixed': 8, 'projections': 17, 'generated': 2000, 'categories': 6000,
                    'reasons': ['bounded', 'frozen_missing', 'frozen_small_cohort', 'frozen_warmup',
                                'held_at_target', 'increase_blocked', 'moved'],
                    'seed': 167708, 'rejected': 6, 'detected': 5, 'hashDetected': 1, 'envelopeDetected': 4}
            child.return_value.stdout = json.dumps(good).encode()
            self.assertEqual(qualify(run_node=True)['composition'], good)
            child.assert_called_once_with(['node', str(ROOT / 'conformance/controller_composed_qualification.mjs')], check=True, capture_output=True, timeout=120)
            for bad in (b'{"fixed":8}', b'{"fixed":8,"fixed":8}', b'null'):
                child.return_value.stdout = bad
                with self.assertRaises(ValueError):
                    qualify(run_node=True)
            child.side_effect = subprocess.CalledProcessError(1, 'node')
            with self.assertRaises(subprocess.CalledProcessError):
                qualify(run_node=True)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument('--run-node', action='store_true')
    mode.add_argument('--self-test', action='store_true')
    args = parser.parse_args()
    if args.self_test:
        unittest.main(argv=[__file__])
    else:
        print(json.dumps(qualify(run_node=args.run_node), sort_keys=True))
