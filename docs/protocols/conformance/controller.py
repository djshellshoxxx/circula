"""CPS-006 draft replay of public Go source 29a2a271; not activation logic.
Portable fixture profile: uint64 version strings, other inputs safe JSON ints.
Full Go int64/architecture-specific int interchange is deliberately not claimed.
"""
import copy
import hashlib
import json
import re
from pathlib import Path
from reference import strict_json

SAFE = 2**53 - 1
TUNING = ('step_cap_bp', 'deadband_bp', 'alpha_num', 'alpha_den', 'min_windows', 'min_cohort')
CATEGORY = ('target_bp', 'direction', 'gain_bp', 'lower_bp', 'upper_bp')


def fields(x, keys):
    if type(x) is not dict or set(x) != set(keys):
        raise ValueError('fields')


def number(x, lo=-SAFE, hi=SAFE):
    if type(x) is not int or not lo <= x <= hi:
        raise ValueError('integer profile')
    return x


def version(x):
    if type(x) is not str or not re.fullmatch(r'0|[1-9][0-9]{0,19}', x) or int(x) >= 2**64:
        raise ValueError('version')
    return int(x)


def string(x):
    if type(x) is not str or not x:
        raise ValueError('string')
    try:
        return x.encode('utf-8')
    except UnicodeError as e:
        raise ValueError('unicode') from e


def flag(x):
    if type(x) is not bool:
        raise ValueError('boolean')
    return int(x)


def validate(p, s, i):
    fields(p, ('version', 'tuning', 'categories'))
    fields(s, ('policy_version', 'categories'))
    fields(i, ('window_end', 'paused', 'observed', 'breached'))
    if version(p['version']) != version(s['policy_version']):
        raise ValueError('stale policy')
    t = p['tuning']
    fields(t, TUNING)
    step, dead, a, d, warm, cohort = [number(t[k], 0) for k in TUNING]
    if step > 10000 or dead > 1000000 or not 1 <= a <= d <= 1000 or min(warm, cohort) < 1:
        raise ValueError('tuning')
    if type(p['categories']) is not list or not p['categories']:
        raise ValueError('categories')
    ids = []
    for c in p['categories']:
        fields(c, ('id', *CATEGORY, 'guardrails'))
        cid = string(c['id'])
        if len(cid) > 64 or (ids and cid <= ids[-1]):
            raise ValueError('category order')
        ids.append(cid)
        target, direction, gain, lower, upper = [number(c[k]) for k in CATEGORY]
        if not (0 <= target <= 1000000 and direction in (-1, 1) and 0 <= gain <= 50000 and 1 <= lower <= upper <= 50000):
            raise ValueError('category bounds')
        if step and lower < (10000 + step - 1) // step:
            raise ValueError('immovable lower bound')
        if type(c['guardrails']) is not list:
            raise ValueError('guardrails')
        for g in c['guardrails']:
            string(g)
    fields(s['categories'], [c['id'] for c in p['categories']])
    for c in p['categories']:
        m = s['categories'][c['id']]
        fields(m, ('weight_bp', 'prev_error_bp', 'has_prev', 'windows'))
        number(m['weight_bp'], c['lower_bp'], c['upper_bp'])
        number(m['prev_error_bp'])
        flag(m['has_prev'])
        number(m['windows'], 0)
    string(i['window_end'])
    flag(i['paused'])
    for k in ('observed', 'breached'):
        if type(i[k]) is not dict:
            raise ValueError('map')
    # Go allows empty observation/breach keys; preserve that behavior.
    for k, o in i['observed'].items():
        string(k or 'x') if type(k) is str else string(k)
        fields(o, ('value_bp', 'cohort'))
        number(o['value_bp'], 0, 1000000)
        number(o['cohort'], 0)
    for k, v in i['breached'].items():
        string(k or 'x') if type(k) is str else string(k)
        flag(v)


def input_hash(p, s, i):
    h = hashlib.sha256()
    def put(n):
        h.update((n % 2**64).to_bytes(8, 'big'))
    def put_string(x):
        b = x.encode('utf-8')
        put(len(b))
        h.update(b)
    put_string('econ.input.v2')
    put(version(p['version']))
    for k in TUNING:
        put(p['tuning'][k])
    put_string(i['window_end'])
    put(flag(i['paused']))
    for c in p['categories']:
        cid = c['id']
        put_string(cid)
        for k in CATEGORY:
            put(c[k])
        put(len(c['guardrails']))
        for g in c['guardrails']:
            put_string(g)
        m = s['categories'][cid]
        for k in ('weight_bp', 'prev_error_bp', 'has_prev', 'windows'):
            put(m[k])
        o = i['observed'].get(cid)
        put(o is not None)
        put(o['value_bp'] if o is not None else 0)
        put(o['cohort'] if o is not None else 0)
    names = sorted((k for k, v in i['breached'].items() if v), key=lambda k: k.encode('utf-8'))
    put(len(names))
    for k in names:
        put_string(k)
    return h.hexdigest()


def checked(n):
    if not -(2**63) <= n < 2**63:
        raise ValueError('overflow')
    return n


def trunc(n, d):
    return checked((abs(n) // d) * (-1 if n < 0 else 1))


def replay(p, s, i):
    validate(p, s, i)
    t = p['tuning']
    nxt = copy.deepcopy(s)
    changes = []
    for c in p['categories']:
        cid = c['id']
        m = nxt['categories'][cid]
        w = m['weight_bp']
        n, smooth, reason = w, 0, 'frozen_missing'
        o = i['observed'].get(cid)
        if o is not None and o['cohort'] < t['min_cohort']:
            reason = 'frozen_small_cohort'
        elif o is not None:
            smooth = c['direction'] * (c['target_bp'] - o['value_bp'])
            if m['has_prev']:
                a, d = t['alpha_num'], t['alpha_den']
                smooth = trunc(checked(checked(a*smooth) + checked((d-a)*m['prev_error_bp'])), d)
            m.update(prev_error_bp=smooth, has_prev=True, windows=m['windows'] + int(m['windows'] < 2**31-1))
            reason = 'frozen_warmup'
            if m['windows'] >= t['min_windows']:
                delta = trunc(c['gain_bp'] * smooth, 10000)
                cap = w*t['step_cap_bp']//10000
                delta = max(-cap, min(cap, delta))
                reason = 'moved'
                if abs(smooth) < t['deadband_bp']:
                    delta, reason = 0, 'held_at_target'
                if delta > 0 and (i['paused'] or any(i['breached'].get(g, False) for g in c['guardrails'])):
                    delta, reason = 0, 'increase_blocked'
                n = max(c['lower_bp'], min(c['upper_bp'], w+delta))
                if n != w+delta:
                    reason = 'bounded'
                elif n == w and reason == 'moved':
                    reason = 'held_at_target'
                m['weight_bp'] = n
        changes.append(dict(id=cid, prior_bp=w, next_bp=n, delta_bp=n-w, reason=reason, smoothed_error_bp=smooth))
    return dict(input_hash=input_hash(p, s, i), changes=changes, next=nxt)


def qualify(data):
    fields(data, ('protocol', 'version', 'policy', 'prior', 'vectors'))
    if data['protocol'] != 'CPS-006' or data['version'] != '0.1-draft' or type(data['vectors']) is not list or not data['vectors']:
        raise ValueError('fixture envelope')
    seen = set()
    for v in data['vectors']:
        fields(v, ('id', 'snapshot', 'expected'))
        vid = string(v['id'])
        if vid in seen:
            raise ValueError('duplicate vector id')
        seen.add(vid)
        got = replay(data['policy'], data['prior'], v['snapshot'])
        # Existing single-category fixture uses singular change, not changes.
        if len(got['changes']) != 1:
            raise ValueError('fixture requires one category')
        got['change'] = got.pop('changes')[0]
        if json.dumps(got, sort_keys=True) != json.dumps(v['expected'], sort_keys=True):
            raise ValueError('mismatch: '+v['id'])
    return len(seen)


if __name__ == '__main__':
    data = strict_json((Path(__file__).resolve().parents[1] / 'controller-vectors.json').read_bytes())
    print(json.dumps({'controller_vectors_passed': qualify(data), 'go_conformance': 'not_run'}))
