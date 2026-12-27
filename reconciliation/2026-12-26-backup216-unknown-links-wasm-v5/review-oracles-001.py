"""Independent guarded stdlib mocks. Only run after writer freeze."""
import copy
import hashlib
import importlib.util
import json
from pathlib import Path
import sys
import tempfile
from types import SimpleNamespace
from unittest import mock

ROOT = Path(__file__).resolve().parent
PROFILE = ROOT / 'profile'
checks, attempts = [], []

def audit(event, args):
    if event in {'os.exec','subprocess.Popen', 'os.system', 'os.fork', 'os.posix_spawn', 'os.posix_spawnp', 'pty.spawn'}:
        attempts.append(event)
        raise RuntimeError('independent review forbids real children')

sys.addaudithook(audit)
sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location('independent_wasm_oracles', PROFILE/'qualify.py')
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)

def check(value, label):
    if not value:
        raise AssertionError(label)
    checks.append(label)

def reject(call, label):
    try:
        call()
    except (RuntimeError, ValueError, KeyError, TypeError):
        checks.append('rejected: ' + label)
    else:
        raise AssertionError('unexpected acceptance: ' + label)

def model(roots, subs, failure=None):
    events = [{'Action':'start', 'Package':module.PACKAGE}]
    for root in roots:
        events.append({'Action':'run', 'Package':module.PACKAGE, 'Test':root})
        for sub in subs:
            if sub.startswith(root + '/'):
                events.append({'Action':'run', 'Package':module.PACKAGE, 'Test':sub})
                if failure:
                    events.append({'Action':'output', 'Package':module.PACKAGE, 'Test':sub,
                                   'Output':'    zz_singlelink_unknown_test.go:58: ' + failure + '\n'})
                events.append({'Action':'fail' if failure else 'pass', 'Package':module.PACKAGE, 'Test':sub})
        events.append({'Action':'fail' if failure else 'pass', 'Package':module.PACKAGE, 'Test':root})
    events.append({'Action':'fail' if failure else 'pass', 'Package':module.PACKAGE})
    return events

def raw(events):
    return '\n'.join(json.dumps(e) for e in events) + '\n'

positive = model(module.ROOTS, module.SUBS)
check(set(module.validate_events(raw(positive))) == set(module.ROOTS) | set(module.SUBS) | {''}, 'positive exact seven test/subtest identities and package accepted')
for label, change in [
    ('skip', lambda e: e[2].update(Action='skip')),
    ('wrong package', lambda e: e[0].update(Package='other')),
    ('no package start', lambda e: e.pop(0)),
    ('missing package terminal', lambda e: e.pop()),
    ('duplicate package start', lambda e: e.insert(1, e[0].copy())),
    ('duplicate identity start', lambda e: e.insert(2, e[1].copy())),
    ('missing subtest', lambda e: e.__delitem__(slice(2,4))),
    ('unknown identity', lambda e: e[2].update(Test='Unknown')),
    ('failing positive', lambda e: e[-1].update(Action='fail')),
    ('panic output', lambda e: e.insert(2, {'Action':'output','Package':module.PACKAGE,'Test':module.ROOTS[0],'Output':'panic: fixture'})),
    ('build output', lambda e: e.insert(2, {'Action':'output','Package':module.PACKAGE,'Output':'[build failed]'})),
    ('late output', lambda e: e.append({'Action':'output','Package':module.PACKAGE,'Output':'late'})),
    ('early package terminal', lambda e: e.insert(2, {'Action':'pass','Package':module.PACKAGE})),
    ('early parent terminal', lambda e: e.insert(2, {'Action':'pass','Package':module.PACKAGE,'Test':module.ROOTS[0]})),
]:
    variant = copy.deepcopy(positive)
    change(variant)
    reject(lambda v=variant: module.validate_events(raw(v)), label)

messages = ('path predicate admitted overwrite without a supported link-count check',
            'open-file predicate admitted overwrite without a supported link-count check',
            'nil-file predicate admitted overwrite')
for message in messages:
    events = model((module.ROOTS[0],), module.SUBS, message)
    check(set(module.validate_events(raw(events), (module.ROOTS[0],), module.SUBS, message)) == set(module.SUBS) | {module.ROOTS[0], ''}, 'strict expected-failure identities accepted: ' + message)
    variant = copy.deepcopy(events)
    variant[3]['Output'] = '    zz_singlelink_unknown_test.go:58: unrelated failure\n'
    reject(lambda: module.validate_events(raw(variant), (module.ROOTS[0],), module.SUBS, message), 'different fatal assertion: ' + message)
    variant = copy.deepcopy(events)
    variant[3]['Output'] = 'panic: ' + message
    reject(lambda: module.validate_events(raw(variant), (module.ROOTS[0],), module.SUBS, message), 'panic instead of assertion: ' + message)
    variant = copy.deepcopy(events)
    variant[4]['Action'] = 'pass'
    reject(lambda: module.validate_events(raw(variant), (module.ROOTS[0],), module.SUBS, message), 'one mutant subtest unexpectedly passes: ' + message)

with tempfile.TemporaryDirectory(prefix='review-oracles-001-', dir=ROOT) as folder:
    out = Path(folder)
    (out/'stdout.raw').write_text('synthetic stdout')
    base = {'exit':1, 'error':None, 'reason':None, 'group_empty_confirmed':True,
            'cleanup_errors':[], 'stderr':{'bytes':0}, 'ok':False, 'stdout':{'file':'stdout.raw'}}
    def fake_runtime(record, raises=True, appends=True):
        runtime = SimpleNamespace(OUT=out, RECEIPTS=[])
        def run(*args):
            if appends:
                runtime.RECEIPTS.append(copy.deepcopy(record))
            if raises:
                raise RuntimeError('synthetic run rejection')
            return 'synthetic stdout'
        runtime.run = run
        return runtime
    with mock.patch.object(module, 'R', fake_runtime(base)):
        check(module.expected_failure(('synthetic',)) == 'synthetic stdout', 'clean exit1 failure receipt accepted')
    for key, value in [('exit',0),('exit',2),('exit',-15),('error','tool error'),('reason','deadline_abort'),('reason','capacity_abort'),('reason','output_budget_abort'),('group_empty_confirmed',False),('cleanup_errors',['EPERM']),('stderr',{'bytes':1}),('ok',True)]:
        variant = copy.deepcopy(base); variant[key] = value
        with mock.patch.object(module, 'R', fake_runtime(variant)):
            reject(lambda: module.expected_failure(('synthetic',)), 'failure receipt ' + key + '=' + repr(value))
    for label, runtime in [('no receipt',fake_runtime(base,appends=False)),('no run rejection',fake_runtime(base,raises=False))]:
        with mock.patch.object(module, 'R', runtime):
            reject(lambda: module.expected_failure(('synthetic',)), label)

check(not attempts, 'zero child process attempts under audit hook')
report = {'decision':'GUARDED_ORACLE_MOCKS_PASS_ONLY', 'check_count':len(checks), 'checks':checks,
          'real_child_attempts':attempts, 'target_executed':False,
          'controller_sha256':hashlib.sha256((PROFILE/'qualify.py').read_bytes()).hexdigest(),
          'limits':'Synthetic positive/negative JSON and clean expected-failure receipt models only; no real Go/Node/Git/SDK/target execution.'}
with (ROOT/'review-oracles-001.json').open('x') as stream:
    json.dump(report, stream, indent=2); stream.write('\n')
print(json.dumps({'decision':report['decision'], 'check_count':len(checks), 'real_child_attempts':attempts}))
