"""Offline qualification of the recovered CPS-007 unique-hit cap table."""
import itertools
import operator
import random
import unittest
from copy import deepcopy
from pathlib import Path

from jsonschema import Draft202012Validator
from reference import MIN, MAX, reward, strict_json

ROOT = Path(__file__).resolve().parent.parent
NAMES = ('uncapped', 'member', 'category', 'budget')
OPS = {'lt': operator.lt, 'le': operator.le}


def evaluate(table, uncapped, member, category, budget):
    values = (uncapped, member, category, budget)
    if any(type(x) is not int or not MIN <= x <= MAX for x in values) or uncapped < 0:
        raise ValueError('amount domain')
    env = dict(zip(NAMES, (uncapped, *(max(0, x) for x in values[1:]))))
    hits = [row['binding'] for row in table['rows'] if all(
        OPS[op](env[a], env[b]) for a, op, b in row['when'])]
    if len(hits) != 1:
        raise ValueError('unique hit required')
    binding = hits[0]
    return {'uncapped': str(uncapped), 'amount': str(env[binding or 'uncapped']), 'binding': binding}


class Qualification(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.table = strict_json((ROOT / 'reward-binding.json').read_bytes())
        schema = strict_json((ROOT / 'reward-binding.schema.json').read_bytes())
        Draft202012Validator.check_schema(schema)
        cls.validator = Draft202012Validator(schema)
        cls.validator.validate(cls.table)

    def compare(self, u, m, c, b, table=None):
        # Identity multipliers give exactly u before cap application.
        args = dict(base=str(u), weight_bp=10000, privacy_bp=10000, quality_bp=10000,
                    member_remaining=str(m), category_remaining=str(c), budget_remaining=str(b))
        self.assertEqual(evaluate(self.table if table is None else table, u, m, c, b), reward(args))

    def test_order_types_and_boundaries(self):
        # Every weak ordering of four normalized nonnegative operands has a
        # representative on 0..3. Negative allowances normalize to zero.
        for u in (0, 1, 2, 3, MAX):
            for m, c, b in itertools.product((MIN, -1, 0, 1, 2, 3, MAX), repeat=3):
                self.compare(u, m, c, b)

    def test_random(self):
        rng = random.Random(167702)
        for _ in range(3000):
            self.compare(rng.randrange(MAX+1), *(rng.randrange(MIN, MAX+1) for _ in range(3)))

    def test_order_independence(self):
        for rows in itertools.permutations(self.table['rows']):
            table = dict(self.table, rows=list(rows))
            for args in ((0, 0, 0, 0), (5, 2, 2, 2), (5, 4, 1, 1), (5, 4, 3, 1)):
                self.compare(*args, table=table)

    def test_schema_negatives(self):
        for change in ('operator', 'operand', 'extra', 'missing_row'):
            table = deepcopy(self.table)
            if change == 'operator': table['rows'][0]['when'][0][1] = 'eval'
            if change == 'operand': table['rows'][0]['when'][0][0] = 'unknown'
            if change == 'extra': table['rows'][0]['extra'] = True
            if change == 'missing_row': table['rows'].pop()
            self.assertFalse(self.validator.is_valid(table))

    def test_mutations(self):
        # Syntactically valid mutations must still fail the semantic oracle.
        for idx, condition, op, args in ((0, 0, 'lt', (1, 1, 2, 2)),
                                          (2, 1, 'le', (5, 1, 1, 2)),
                                          (3, 2, 'le', (5, 4, 1, 1))):
            table = deepcopy(self.table)
            table['rows'][idx]['when'][condition][1] = op
            self.validator.validate(table)
            with self.assertRaises((ValueError, AssertionError)):
                self.compare(*args, table=table)

    def test_invalid_domain(self):
        for args in ((-1, 0, 0, 0), (MAX+1, 0, 0, 0), (1, MIN-1, 0, 0), (True, 0, 0, 0)):
            with self.assertRaises(ValueError): evaluate(self.table, *args)


if __name__ == '__main__':
    unittest.main()
