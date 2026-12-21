"""Offline CPS-006 multicategory fixture qualification (no activation)."""
import copy
import json
import unittest
from pathlib import Path
from jsonschema import Draft202012Validator, ValidationError
from referencing import Registry, Resource
from controller import replay
from reference import strict_json

ROOT = Path(__file__).resolve().parents[1]


def load(name):
    return strict_json((ROOT / name).read_bytes())


def validator():
    base = load('controller-vector.schema.json')
    schema = load('controller-multicategory.schema.json')
    for model in (base, schema):
        Draft202012Validator.check_schema(model)
    registry = Registry().with_resource(
        'https://circula.invalid/cps/controller-vector.schema.json',
        Resource.from_contents(base))
    return Draft202012Validator(schema, registry=registry)


def qualify(data):
    validator().validate(data)
    seen = set()
    for v in data['vectors']:
        if v['id'] in seen:
            raise ValueError('duplicate vector id')
        seen.add(v['id'])
        got = replay(data['policy'], data['prior'], v['snapshot'])
        if json.dumps(got, sort_keys=True) != json.dumps(v['expected'], sort_keys=True):
            raise ValueError('mismatch: ' + v['id'])
    return len(seen)


class MultiCategory(unittest.TestCase):
    def setUp(self):
        self.data = load('controller-multicategory-vectors.json')

    def test_vectors(self):
        self.assertEqual(qualify(self.data), 3)

    def test_map_order(self):
        for v in self.data['vectors']:
            for k in ('observed', 'breached'):
                v['snapshot'][k] = dict(reversed(list(v['snapshot'][k].items())))
        self.data['prior']['categories'] = dict(reversed(list(self.data['prior']['categories'].items())))
        self.assertEqual(qualify(self.data), 3)

    def test_structural_negative(self):
        for name, mutate in (
            ('one category', lambda d: d['policy'].update(categories=d['policy']['categories'][:1])),
            ('bad version', lambda d: d['policy'].update(version='18446744073709551616')),
            ('unknown field', lambda d: d['vectors'][0]['expected'].update(extra=1)),
            ('hash newline', lambda d: d['vectors'][0]['expected'].update(input_hash='a'*64+'\n')),
            ('one change', lambda d: d['vectors'][0]['expected'].update(changes=d['vectors'][0]['expected']['changes'][:1])),
        ):
            with self.subTest(name=name):
                d = copy.deepcopy(self.data)
                mutate(d)
                with self.assertRaises(ValidationError):
                    qualify(d)

    def test_semantic_negative(self):
        for name, mutate in (
            ('category order', lambda d: d['policy']['categories'].reverse()),
            ('duplicate category', lambda d: d['policy']['categories'].insert(0,d['policy']['categories'][0])),
            ('duplicate vector', lambda d: d['vectors'].append(d['vectors'][0])),
            ('stale', lambda d: d['prior'].update(policy_version='0')),
            ('missing memory', lambda d: d['prior']['categories'].pop(next(iter(d['prior']['categories'])))),
            ('wrong hash', lambda d: d['vectors'][0]['expected'].update(input_hash='0'*64)),
            ('reordered changes', lambda d: d['vectors'][0]['expected']['changes'].reverse()),
            ('wrong arithmetic', lambda d: d['vectors'][0]['expected']['changes'][0].update(next_bp=10001)),
            ('wrong next state', lambda d: d['vectors'][0]['expected']['next'].update(policy_version='0')),
        ):
            with self.subTest(name=name):
                d = copy.deepcopy(self.data)
                mutate(d)
                validator().validate(d)
                with self.assertRaises(ValueError):
                    qualify(d)

    def test_strict_decode(self):
        for raw in (b'{"a":1,"a":2}', b'{"a":1.0}', b'{"a":NaN}', b'{"a":"\\ud800"}'):
            with self.subTest(raw=raw), self.assertRaises(ValueError):
                strict_json(raw)


if __name__ == '__main__':
    unittest.main()
