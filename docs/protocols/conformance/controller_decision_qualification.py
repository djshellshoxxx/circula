"""Offline CPS-006 decision projection; not an activation or policy engine."""
import copy
import itertools
import random
import unittest
from pathlib import Path
from jsonschema import Draft202012Validator, ValidationError
from reference import strict_json
from controller import validate, checked, trunc, input_hash, replay

ROOT = Path(__file__).resolve().parents[1]
PROFILE = {
    'observation': (('seen', 'cohort_sufficient'), ('frozen_missing', 'frozen_small_cohort', 'update_memory')),
    'smoothing': (('has_prev',), ('raw', 'ewma')),
    'window': (('below_counter_ceiling',), ('increment', 'retain')),
    'warmup': (('ready',), ('frozen_warmup', 'calculate_movement')),
    'movement': (('inside_deadband', 'positive_delta', 'suppressed'), ('held_at_target', 'increase_blocked', 'moved')),
    'final_reason': (('bounded', 'changed', 'moved'), ('bounded', 'held_at_target', 'retain')),
}


def load(name):
    return strict_json((ROOT / name).read_bytes())


def assignments(inputs):
    for bits in itertools.product((False, True), repeat=len(inputs)):
        yield dict(zip(inputs, bits))


def choose(table, flags):
    if set(flags) != set(table['inputs']) or any(type(v) is not bool for v in flags.values()):
        raise ValueError('decision inputs')
    hits = [r['result'] for r in table['rows'] if all(flags[k] is v for k, v in r['when'].items())]
    if len(hits) != 1:
        raise ValueError('decision must have exactly one hit')
    return hits[0]


def preflight(model):
    schema = load('controller-decisions.schema.json')
    Draft202012Validator.check_schema(schema)
    Draft202012Validator(schema).validate(model)
    if [t['name'] for t in model['tables']] != list(PROFILE):
        raise ValueError('table inventory/order')
    tables = {t['name']: t for t in model['tables']}
    for name, table in tables.items():
        inputs, outputs = PROFILE[name]
        if tuple(table['inputs']) != inputs:
            raise ValueError('input inventory')
        for row in table['rows']:
            if not set(row['when']) <= set(inputs) or row['result'] not in outputs:
                raise ValueError('row profile')
        for flags in assignments(inputs):
            choose(table, flags)
    return tables


def project(tables, p, prior, snapshot):
    # Reuse the reference validation, arithmetic primitives and hash. This
    # qualifies the decision composition, not independent arithmetic or hashing.
    validate(p, prior, snapshot)
    t = p['tuning']
    nxt = copy.deepcopy(prior)
    changes = []
    def decide(name, **flags):
        return choose(tables[name], flags)
    for c in p['categories']:
        cid = c['id']
        m = nxt['categories'][cid]
        w = n = m['weight_bp']
        smooth = 0
        o = snapshot['observed'].get(cid)
        reason = decide('observation', seen=o is not None, cohort_sufficient=o is not None and o['cohort'] >= t['min_cohort'])
        if reason == 'update_memory':
            smooth = c['direction'] * (c['target_bp'] - o['value_bp'])
            if decide('smoothing', has_prev=m['has_prev']) == 'ewma':
                a, d = t['alpha_num'], t['alpha_den']
                smooth = trunc(checked(checked(a*smooth) + checked((d-a)*m['prev_error_bp'])), d)
            if decide('window', below_counter_ceiling=m['windows'] < 2**31-1) == 'increment':
                m['windows'] += 1
            m.update(prev_error_bp=smooth, has_prev=True)
            reason = decide('warmup', ready=m['windows'] >= t['min_windows'])
            if reason == 'calculate_movement':
                raw = trunc(c['gain_bp'] * smooth, 10000)
                cap = w*t['step_cap_bp']//10000
                delta = max(-cap, min(cap, raw))
                reason = decide('movement', inside_deadband=abs(smooth) < t['deadband_bp'], positive_delta=delta > 0, suppressed=snapshot['paused'] or any(snapshot['breached'].get(g, False) for g in c['guardrails']))
                if reason != 'moved':
                    delta = 0
                target = checked(w+delta)
                n = max(c['lower_bp'], min(c['upper_bp'], target))
                final = decide('final_reason', bounded=n != target, changed=n != w, moved=reason == 'moved')
                if final != 'retain':
                    reason = final
                m['weight_bp'] = n
        changes.append(dict(id=cid, prior_bp=w, next_bp=n, delta_bp=n-w, reason=reason, smoothed_error_bp=smooth))
    return dict(input_hash=input_hash(p, prior, snapshot), changes=changes, next=nxt)


def oracle(name, f):
    # Separate source-derived Boolean oracle (including don't-care combinations).
    if name == 'observation':
        return 'frozen_missing' if not f['seen'] else 'update_memory' if f['cohort_sufficient'] else 'frozen_small_cohort'
    if name == 'smoothing':
        return 'ewma' if f['has_prev'] else 'raw'
    if name == 'window':
        return 'increment' if f['below_counter_ceiling'] else 'retain'
    if name == 'warmup':
        return 'calculate_movement' if f['ready'] else 'frozen_warmup'
    if name == 'movement':
        if f['inside_deadband']:
            return 'held_at_target'
        return 'increase_blocked' if f['positive_delta'] and f['suppressed'] else 'moved'
    if f['bounded']:
        return 'bounded'
    return 'held_at_target' if f['moved'] and not f['changed'] else 'retain'


class ControllerDecisions(unittest.TestCase):
    def setUp(self):
        self.model = load('controller-decisions.json')
        self.tables = preflight(self.model)

    def test_truth_domain_and_order(self):
        count = ordered = 0
        for name, table in self.tables.items():
            for flags in assignments(table['inputs']):
                self.assertEqual(choose(table, flags), oracle(name, flags))
                count += 1
                for rows in itertools.permutations(table['rows']):
                    self.assertEqual(choose(dict(table, rows=rows), flags), oracle(name, flags))
                    ordered += 1
        self.assertEqual((count, ordered), (26, 420))

    def test_generated_projection(self):
        rng = random.Random(167706)
        reasons = set()
        for j in range(1500):
            t = dict(step_cap_bp=rng.choice([0, 500, 10000]), deadband_bp=rng.choice([0, 1, 200, 1000000]), alpha_num=2, alpha_den=15, min_windows=rng.choice([1, 7, 2**31]), min_cohort=20)
            p = dict(version='18446744073709551615', tuning=t, categories=[])
            s = dict(policy_version=p['version'], categories={})
            i = dict(window_end='2026-12-14', paused=rng.choice([True, False]), observed={}, breached={'g': rng.choice([True, False]), 'other': True})
            for cid in ('a', 'b', 'é'):
                lo, hi = 100, rng.choice([100, 10000, 50000])
                c = dict(id=cid, target_bp=10000, direction=rng.choice([-1, 1]), gain_bp=rng.choice([0, 1, 10000, 50000]), lower_bp=lo, upper_bp=hi, guardrails=rng.choice([[], ['g']]))
                p['categories'].append(c)
                s['categories'][cid] = dict(weight_bp=rng.choice([lo, hi, (lo+hi)//2]), prev_error_bp=rng.choice([-200, -1, 0, 200]), has_prev=rng.choice([True, False]), windows=rng.choice([0, 6, 7, 2**31-2, 2**31-1, 2**31]))
                if rng.randrange(5):
                    i['observed'][cid] = dict(value_bp=rng.choice([0, 9800, 9999, 10000, 10001, 10200, 1000000]), cohort=rng.choice([19, 20, 21]))
            before = copy.deepcopy((p, s, i))
            got = project(self.tables, p, s, i)
            self.assertEqual(got, replay(p, s, i), j)
            self.assertEqual((p, s, i), before)
            reasons.update(c['reason'] for c in got['changes'])
        self.assertEqual(reasons, {'frozen_missing', 'frozen_small_cohort', 'frozen_warmup', 'held_at_target', 'increase_blocked', 'bounded', 'moved'})

    def test_negative_controls(self):
        for raw in (b'{"a":true,"a":false}', b'{"a":1.0}', b'{"a":NaN}', b'"\\ud800"'):
            with self.assertRaises(ValueError):
                strict_json(raw)
        for bad in (1, 'true', None):
            with self.assertRaises(ValueError):
                choose(self.tables['warmup'], {'ready': bad})
        for mutate in (lambda m: m['tables'][0]['rows'].pop(), lambda m: m['tables'][0]['rows'].append(m['tables'][0]['rows'][0]), lambda m: m['tables'][0]['rows'][0]['when'].update(unknown=True)):
            m = copy.deepcopy(self.model)
            mutate(m)
            with self.assertRaises(ValueError):
                preflight(m)
        m = copy.deepcopy(self.model)
        m['tables'][4]['rows'][0]['when']['inside_deadband'] = 1
        with self.assertRaises(ValidationError):
            preflight(m)
        # A structurally valid, complete, unique-hit but incorrect table is
        # detected by the source-derived oracle rather than by schema alone.
        m = copy.deepcopy(self.model)
        m['tables'][4]['rows'][1]['result'] = 'moved'
        bad = preflight(m)['movement']
        self.assertTrue(any(choose(bad, f) != oracle('movement', f) for f in assignments(bad['inputs'])))


if __name__ == '__main__':
    unittest.main()
