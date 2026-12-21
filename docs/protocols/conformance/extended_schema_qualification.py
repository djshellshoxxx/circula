"""Explicit offline structural/registry checks; not economic activation."""
import copy
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator
from reference import strict_json

ROOT = Path(__file__).resolve().parents[1]


def load(name):
    return strict_json((ROOT / name).read_bytes())


def validator(name):
    schema = load(name)
    if schema.get('$schema') != 'https://json-schema.org/draft/2020-12/schema':
        raise ValueError('schema dialect')
    Draft202012Validator.check_schema(schema)
    return Draft202012Validator(schema)


def check_registry(data):
    ids = [v['id'] for v in data['volumes']]
    if sorted(ids) != [f'CPS-{i:03d}' for i in range(20)]:
        raise ValueError('volume identity coverage')


class ExtendedSchemas(unittest.TestCase):
    def setUp(self):
        self.controller = load('controller-vectors.json')
        self.registry = load('machine-readable-coverage.json')
        self.cv = validator('controller-vector.schema.json')
        self.rv = validator('machine-readable-coverage.schema.json')

    def test_existing(self):
        self.cv.validate(self.controller)
        self.rv.validate(self.registry)
        check_registry(self.registry)

    def test_version_boundary(self):
        for value in ('0', '1', '9999999999999999999', '18446744073709551615'):
            with self.subTest(valid=value):
                self.controller['policy']['version'] = value
                self.cv.validate(self.controller)
        for value in ('', '01', '-1', '+1', '1\n', '١', 1, '18446744073709551616', '99999999999999999999', '100000000000000000000'):
            with self.subTest(invalid=value):
                self.controller['policy']['version'] = value
                self.assertFalse(self.cv.is_valid(self.controller))

    def test_controller_structure(self):
        cases = [
            (('policy', 'tuning', 'step_cap_bp'), 10001),
            (('policy', 'tuning', 'min_cohort'), 0),
            (('policy', 'categories', 0, 'direction'), 0),
            (('policy', 'categories', 0, 'lower_bp'), 0),
            (('policy', 'categories', 0, 'guardrails'), ['']),
            (('prior', 'categories', 'participation', 'has_prev'), 0),
            (('prior', 'categories', 'participation', 'windows'), 2**53),
            (('vectors', 0, 'snapshot', 'paused'), 'false'),
            (('vectors', 0, 'snapshot', 'observed', 'participation', 'value_bp'), -1),
            (('vectors', 0, 'snapshot', 'breached'), {'budget': 1}),
            (('vectors', 0, 'expected', 'input_hash'), 'a'*64+'\n'),
            (('vectors', 0, 'expected', 'change', 'reason'), 'unknown'),
            (('vectors', 0, 'expected', 'change', 'next_bp'), 50001),
            (('vectors', 0, 'expected', 'next', 'policy_version'), '00'),
            (('vectors', 0, 'expected', 'change'), {}),
            (('vectors',), []),
        ]
        for path, value in cases:
            with self.subTest(path=path):
                data = copy.deepcopy(self.controller)
                target = data
                for part in path[:-1]:
                    target = target[part]
                target[path[-1]] = value
                self.assertFalse(self.cv.is_valid(data))
        self.controller['vectors'][0]['snapshot']['private_note'] = 'synthetic'
        self.assertFalse(self.cv.is_valid(self.controller))

    def test_registry_structure(self):
        for case in ('missing', 'baseline', 'bad_id', 'unknown_required', 'duplicate_required', 'traversal', 'duplicate_asset', 'status'):
            with self.subTest(case=case):
                data = copy.deepcopy(self.registry)
                row = data['volumes'][3]
                if case == 'missing':
                    data['volumes'].pop()
                elif case == 'baseline':
                    data['baseline'] += '\n'
                elif case == 'bad_id':
                    row['id'] = 'CPS-020'
                elif case == 'unknown_required':
                    row['required'][0] = 'unknown'
                elif case == 'duplicate_required':
                    row['required'][0] = row['required'][1]
                elif case == 'traversal':
                    row['available'][0] = '../private.json'
                elif case == 'duplicate_asset':
                    row['available'][0] = row['available'][1]
                else:
                    row['status'] = 'pending-complete-machine-model'
                self.assertFalse(self.rv.is_valid(data))

    def test_duplicate_volume_id(self):
        self.registry['volumes'][1]['id'] = 'CPS-000'
        self.rv.validate(self.registry)
        with self.assertRaises(ValueError):
            check_registry(self.registry)


if __name__ == '__main__':
    unittest.main()
