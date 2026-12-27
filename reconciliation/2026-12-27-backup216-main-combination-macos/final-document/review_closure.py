"""Passively verify frozen closure inputs; no native/controller execution."""
import guard
import contextlib
import hashlib
import json
import sys
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
LAUNCH = '04bb6b7c53bfd95ab5a45faa6a5db2dd3e698e95'

def sha(raw):
    return hashlib.sha256(raw).hexdigest()

class ClosureReview(unittest.TestCase):
    def test_exact_request_delta(self):
        opened = json.loads(SNAPSHOTS['executed-request.json'])
        closed = json.loads(SNAPSHOTS['closed-request.json'])
        self.assertEqual(set(opened), set(closed))
        delta = {k: [opened[k], closed[k]] for k in opened if opened[k] != closed[k]}
        self.assertEqual(delta, {'status': ['OPEN', 'CLOSED'], 'launch_authorized': [True, False]})
        self.assertEqual(len(opened['pins']), 92)
        self.assertEqual(opened['pins'], closed['pins'])
        self.assertEqual(opened['global_owner_state'], 'ACTIVE')
        self.assertEqual(closed['global_owner_state'], 'ACTIVE')
        self.assertEqual(closed['xSync'], 'UNRECONCILED')
        self.assertFalse(closed['workers_finished'])

    def test_all_frozen_pins_match(self):
        pins = json.loads(SNAPSHOTS['executed-request.json'])['pins']
        self.assertEqual(PINS_BEFORE, pins)
        self.assertEqual(PINS_AFTER, pins)
        frozen = json.loads(SNAPSHOTS['frozen-contract.json'])
        self.assertEqual(frozen['pins'], pins)

    def test_only_workflow_change_is_exact_sha_guard(self):
        original = SNAPSHOTS['original-workflow.yml'].decode()
        closure = SNAPSHOTS['closure-workflow.yml'].decode()
        old = "github.ref == 'refs/heads/automation/circula-coordinator' && github.event.head_commit.message"
        new = "github.ref == 'refs/heads/automation/circula-coordinator' && github.sha == '" + LAUNCH + "' && github.event.head_commit.message"
        self.assertEqual(original.count(old), 1)
        self.assertEqual(closure, original.replace(old, new, 1))
        self.assertEqual(closure.count("github.sha == '" + LAUNCH + "'"), 1)
        self.assertNotIn('workflow_dispatch:', closure)

    def test_different_closure_sha_cannot_satisfy_guard(self):
        closure = SNAPSHOTS['closure-workflow.yml'].decode()
        line = next(line.strip() for line in closure.splitlines() if line.startswith('    if:'))
        expected = "if: github.repository == 'djshellshoxxx/circula' && github.ref == 'refs/heads/automation/circula-coordinator' && github.sha == '" + LAUNCH + "' && github.event.head_commit.message == 'Qualify actual-main PR216 Mac retained combination 20261227'"
        self.assertEqual(line, expected)
        # The SHA equality is a necessary conjunct. This is a passive comparison,
        # not a historical workflow evaluation or a manual-rerun authorization.
        for closure_sha in ['0' * 40, 'f' * 40, '04bb6b7c53bfd95ab5a45faa6a5db2dd3e698e96']:
            self.assertNotEqual(closure_sha, LAUNCH)

if __name__ == '__main__':
    attempt = sys.argv[1]
    if not attempt.isalnum():
        raise ValueError('fresh alphanumeric attempt required')
    folder = HERE / 'attempts' / attempt
    folder.mkdir(parents=True, exist_ok=False)
    inputs = folder / 'inputs'
    inputs.mkdir()
    sources = {
        'executed-request.json': ROOT / 'executed-request.json',
        'closed-request.json': ROOT / 'closure-preparation/closed-request.json',
        'original-workflow.yml': ROOT / 'writer/workflow.yml',
        'closure-workflow.yml': ROOT / 'closure-preparation/closure-workflow.yml',
        'frozen-contract.json': ROOT / 'native-review/frozen-contract.json',
        'native-review-README.md': ROOT / 'native-review/README.md',
        'guard.py': HERE / 'guard.py',
        'review_closure.py': Path(__file__),
    }
    SNAPSHOTS = {n: p.read_bytes() for n, p in sources.items()}
    for name, raw in SNAPSHOTS.items():
        (inputs / name).write_bytes(raw)
    pins = json.loads(SNAPSHOTS['executed-request.json'])['pins']
    PINS_BEFORE = {name: sha((ROOT / 'writer' / name).read_bytes()) for name in pins}
    PINS_AFTER = {name: sha((ROOT / 'writer' / name).read_bytes()) for name in pins}
    with (folder / 'stdout.raw').open('x') as out, (folder / 'stderr.raw').open('x') as err, contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
        result = unittest.TextTestRunner(stream=err, verbosity=2).run(unittest.defaultTestLoader.loadTestsFromTestCase(ClosureReview))
    post = {name: sha((ROOT / 'writer' / name).read_bytes()) for name in pins}
    report = {
        'status': 'PASS' if result.wasSuccessful() and not guard.denied and post == PINS_BEFORE else 'FAIL',
        'unittest_methods': result.testsRun, 'errors': len(result.errors),
        'failures': len(result.failures), 'skips': len(result.skipped),
        'forbidden_actions': guard.denied, 'pins_count': len(pins),
        'pins_unchanged': PINS_BEFORE == PINS_AFTER == post,
        'input_sha256': {n: sha(raw) for n, raw in SNAPSHOTS.items()},
        'native_code_executed': False, 'remote_mutations': False,
        'closure_review_only': True, 'final_document_review': 'OUTSTANDING',
        'historical_manual_rerun_authority_claimed': False,
    }
    (folder / 'report.json').write_text(json.dumps(report, indent=2, sort_keys=True) + '\n')
    print(json.dumps(report, sort_keys=True))
    raise SystemExit(0 if report['status'] == 'PASS' else 1)
