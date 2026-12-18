"""Bounded CPS-006 replay qualification; existing candidate rules only."""
import copy
import random
import unittest
from pathlib import Path
from reference import strict_json
from controller import replay, qualify

DATA = strict_json((Path(__file__).resolve().parents[1] / 'controller-vectors.json').read_bytes())


class ControllerTests(unittest.TestCase):
    def setUp(self):
        self.p = copy.deepcopy(DATA['policy'])
        self.s = copy.deepcopy(DATA['prior'])
        self.i = copy.deepcopy(DATA['vectors'][0]['snapshot'])
        self.c = self.p['categories'][0]
        self.m = self.s['categories']['participation']
        self.o = self.i['observed']['participation']

    def run_step(self):
        return replay(self.p, self.s, self.i)

    def test_existing_vectors(self):
        self.assertEqual(qualify(DATA), 5)

    def test_negative_truncation(self):
        self.m.update(has_prev=True, prev_error_bp=-1)
        self.o['value_bp'] = 7001
        self.p['tuning']['alpha_num'] = 1
        self.p['tuning']['alpha_den'] = 3
        self.m['prev_error_bp'] = 0
        self.assertEqual(self.run_step()['changes'][0]['smoothed_error_bp'], 0)

    def test_warmup_and_saturation(self):
        self.p['tuning']['min_windows'] = 2
        self.assertEqual(self.run_step()['changes'][0]['reason'], 'frozen_warmup')
        self.m['windows'] = 2**31-1
        self.assertEqual(self.run_step()['next']['categories']['participation']['windows'], 2**31-1)

    def test_bounds_and_deadband(self):
        self.m['weight_bp'] = 19999
        self.assertEqual(self.run_step()['changes'][0]['reason'], 'bounded')
        self.assertEqual(self.run_step()['changes'][0]['next_bp'], 20000)
        self.o['value_bp'] = 6999
        self.assertEqual(self.run_step()['changes'][0]['reason'], 'held_at_target')

    def test_pause_allows_decrease(self):
        self.o['value_bp'] = 10000
        self.i['paused'] = True
        self.assertEqual(self.run_step()['changes'][0]['delta_bp'], -500)

    def test_effective_hash_semantics(self):
        original = self.run_step()
        self.i['breached']['unused'] = False
        self.i['observed']['unknown'] = {'value_bp': 0, 'cohort': 0}
        self.assertEqual(self.run_step(), original)
        self.i['breached']['unused'] = True
        self.assertNotEqual(self.run_step()['input_hash'], original['input_hash'])
        self.i['observed']['unknown']['value_bp'] = -1
        with self.assertRaises(ValueError):
            self.run_step()

    def test_order_version_presence(self):
        h = self.run_step()['input_hash']
        self.c['guardrails'].reverse()
        self.assertNotEqual(self.run_step()['input_hash'], h)
        self.p['version'] = self.s['policy_version'] = '18446744073709551615'
        h = self.run_step()['input_hash']
        self.i['observed'] = {}
        absent = self.run_step()['input_hash']
        self.i['observed'] = {'participation': {'value_bp': 0, 'cohort': 0}}
        self.assertNotEqual(self.run_step()['input_hash'], absent)
        self.assertNotEqual(h, absent)

    def test_invalid_profile(self):
        for target, key, values in [(self.p, 'version', ['01', '-1', '18446744073709551616', 1]),
                                    (self.c, 'direction', [True, 0, 2]),
                                    (self.m, 'windows', [-1, True, 2**53]),
                                    (self.i, 'paused', [1, None]),
                                    (self.o, 'cohort', [-1, True])]:
            original = target[key]
            for value in values:
                with self.subTest(key=key, value=value):
                    target[key] = value
                    with self.assertRaises(ValueError):
                        self.run_step()
            target[key] = original

    def test_large_exact_intermediate(self):
        self.m.update(has_prev=True, prev_error_bp=2**53-1)
        self.p['tuning'].update(alpha_num=1, alpha_den=1000)
        # Large exact intermediate remains within int64.
        self.c['gain_bp'] = 50000
        self.assertEqual(self.run_step()['changes'][0]['delta_bp'], 500)

    def test_fixture_mutations(self):
        for field in ('input_hash', 'change', 'next'):
            d = copy.deepcopy(DATA)
            d['vectors'][0]['expected'][field] = None
            with self.subTest(field=field), self.assertRaises(ValueError):
                qualify(d)
        d = copy.deepcopy(DATA)
        d['vectors'].append(copy.deepcopy(d['vectors'][0]))
        with self.assertRaises(ValueError):
            qualify(d)

    def test_seeded_invariants(self):
        rng = random.Random(606)
        for _ in range(5000):
            self.o.update(value_bp=rng.randrange(1000001), cohort=rng.randrange(100))
            self.i['paused'] = rng.choice([False, True])
            self.m.update(weight_bp=rng.randrange(5000, 20001), prev_error_bp=rng.randrange(-1000000, 1000001), has_prev=True)
            before = copy.deepcopy((self.p, self.s, self.i))
            result = self.run_step()
            ch = result['changes'][0]
            self.assertEqual(result, self.run_step())
            self.assertEqual(before, (self.p, self.s, self.i))
            self.assertTrue(5000 <= ch['next_bp'] <= 20000)
            self.assertLessEqual(abs(ch['delta_bp']), ch['prior_bp'] * 500 // 10000)
            if self.i['paused']:
                self.assertLessEqual(ch['delta_bp'], 0)
            if self.o['cohort'] < 20:
                self.assertEqual(result['next'], self.s)


if __name__ == '__main__':
    unittest.main()
