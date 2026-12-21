"""Offline CPS-007 composition replay; never activates reward policy."""
import itertools
import random
import unittest
from copy import deepcopy
from pathlib import Path

from jsonschema import Draft202012Validator
from binding_qualification import evaluate as bind
from exact_math import evaluate as math, validate_model
from reference import MIN, MAX, integer, reward, strict_json

ROOT = Path(__file__).resolve().parent.parent
FACTORS = ('weight_bp', 'privacy_bp', 'quality_bp')
CAPS = ('member_remaining', 'category_remaining', 'budget_remaining')
KEYS = {'base', *FACTORS, *CAPS}


def load(name):
    return strict_json((ROOT / name).read_bytes())


def validator(name):
    schema = load(name)
    Draft202012Validator.check_schema(schema)
    return Draft202012Validator(schema)


def replay(model, table, wire):
    # Models must have passed their schemas before use. Preserve the wire domain
    # rather than coercing strings, bools or oversized integers into factors.
    if type(wire) is not dict or set(wire) != KEYS:
        raise ValueError('input fields')
    values = {k: integer(wire[k]) for k in ('base', *CAPS)}
    for k in FACTORS:
        x = wire[k]
        if type(x) is not int or abs(x) > 2**53-1:
            raise ValueError('factor encoding')
        values[k] = x
    if any(model[k] != table[k] for k in ('protocol', 'version', 'status', 'baseline')):
        raise ValueError('model provenance mismatch')
    result = math(model, values)
    if result in ({'error': 'input'}, {'error': 'overflow'}):
        return result
    if set(result) != {'uncapped', 'amount'}:
        raise ValueError('math output fields')
    decision = bind(table, integer(result['uncapped']), *(values[k] for k in CAPS))
    if decision['amount'] != result['amount']:
        raise ValueError('math/table amount mismatch')
    return decision


def wire(base, factors, caps):
    return dict(zip(('base', *FACTORS, *CAPS), (str(base), *factors, *map(str, caps))))


class RewardComposition(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.model = load('reward-math.json')
        cls.table = load('reward-binding.json')
        cls.mv = validator('exact-math.schema.json')
        cls.tv = validator('reward-binding.schema.json')
        cls.vv = validator('reward-vector.schema.json')
        cls.mv.validate(cls.model)
        cls.tv.validate(cls.table)
        validate_model(cls.model)

    def compare(self, data, model=None, table=None):
        actual = replay(self.model if model is None else model,
                        self.table if table is None else table, data)
        self.assertEqual(actual, reward(data))
        return actual

    def test_fixed_vectors(self):
        ids = set()
        for name in ('reward-vectors.json', 'reward-boundary-vectors.json'):
            envelope = load(name)
            self.vv.validate(envelope)
            for v in envelope['vectors']:
                self.assertNotIn(v['id'], ids)
                ids.add(v['id'])
                self.assertEqual(self.compare(v['input']), v['expected'])
        self.assertGreaterEqual(len(ids), 11)

    def test_boundary_cartesian(self):
        for base, factors, caps in itertools.product(
            (MIN, -1, 0, 1, MAX//125, MAX//125+1, MAX),
            ((0, 50000, 50000), (9999, 10000, 10000), (10000,)*3,
             (50000,)*3, (50001, 1, 1), (-1, 1, 1)),
            itertools.product((MIN, -1, 0, 1, MAX), repeat=3),
        ):
            self.compare(wire(base, factors, caps))

    def test_random(self):
        rng = random.Random(167703)
        for _ in range(5000):
            self.compare(wire(rng.choice((0, 1, MAX, rng.randrange(MAX+1))),
                              tuple(rng.randrange(-1, 50002) for _ in FACTORS),
                              tuple(rng.choice((-1, 0, 1, MAX, rng.randrange(MIN, MAX+1))) for _ in CAPS)))

    def test_wire_rejections(self):
        good = wire(1, (10000,)*3, (1,)*3)
        for key, bad in (('base', '01'), ('base', 1), ('base', str(MAX+1)),
                         ('member_remaining', '-0'), ('budget_remaining', str(MIN-1)),
                         ('weight_bp', True), ('privacy_bp', '10000'),
                         ('quality_bp', 2**53), ('weight_bp', 1.0)):
            with self.assertRaises(ValueError):
                self.compare(dict(good, **{key: bad}))
        with self.assertRaises(ValueError):
            self.compare(dict(good, extra=0))
        with self.assertRaises(ValueError):
            self.compare({k: v for k, v in good.items() if k != 'base'})

    def test_inconsistent_models(self):
        data = wire(10, (10000,)*3, (4, 6, 8))
        model = deepcopy(self.model)
        model['baseline'] = '0'*40
        self.mv.validate(model)
        with self.assertRaisesRegex(ValueError, 'provenance'):
            replay(model, self.table, data)
        model = deepcopy(self.model)
        model['definitions'][1]['expression'] = {'op': 'var', 'name': 'uncapped'}
        self.mv.validate(model)
        with self.assertRaisesRegex(ValueError, 'amount mismatch'):
            replay(model, self.table, data)
        table = deepcopy(self.table)
        table['rows'][0]['when'][0][1] = 'lt'
        self.tv.validate(table)
        with self.assertRaisesRegex(ValueError, 'unique hit'):
            replay(self.model, table, wire(1, (10000,)*3, (1, 2, 2)))

    def test_coherent_mutation_detected_by_oracle(self):
        model = deepcopy(self.model)
        model['definitions'][0]['expression']['args'][1]['value'] = '100000000000'
        self.mv.validate(model)
        data = wire(1, (10000,)*3, (100,)*3)
        # Both components agree on the wrong amount; independent replay must fail.
        self.assertEqual(replay(model, self.table, data)['amount'], '10')
        with self.assertRaises(AssertionError):
            self.compare(data, model=model)

    def test_overflow_before_caps(self):
        self.assertEqual(self.compare(wire(MAX, (50000,)*3, (0,)*3)), {'error': 'overflow'})
        self.assertEqual(self.compare(wire(MAX, (0, 50000, 50000), (0,)*3)),
                         {'uncapped': '0', 'amount': '0', 'binding': ''})


if __name__ == '__main__':
    unittest.main()
