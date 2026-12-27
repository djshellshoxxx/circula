"""Independent passive controller tests; synthetic fields never attest native results."""
import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest

WRITER = Path(os.environ['CIRCULA_REVIEW_WRITER'])
sys.path.insert(0, str(WRITER))
spec = importlib.util.spec_from_file_location('reviewed_controller', WRITER / 'qualify_windows.py')
Q = importlib.util.module_from_spec(spec)
spec.loader.exec_module(Q)
CONTRACT = json.loads((WRITER / 'admission-contract.json').read_text())


def events():
    result = [{'Package': Q.PACKAGE, 'Action': 'start'}]
    identities = (set(CONTRACT['selected_roots']) - {Q.EXCLUDED}) | set(CONTRACT['required_subtests'])
    def walk(name):
        result.append({'Package': Q.PACKAGE, 'Action': 'run', 'Test': name})
        if name == Q.SKIP:
            result.append({'Package': Q.PACKAGE, 'Action': 'output', 'Test': name,
                           'Output': 'file.go:1: symlink privileges vary on Windows\n'})
        for child in sorted(n for n in identities if '/' in n and n.rsplit('/', 1)[0] == name):
            walk(child)
        result.append({'Package': Q.PACKAGE, 'Action': 'skip' if name == Q.SKIP else 'pass', 'Test': name})
    for root in CONTRACT['selected_roots']:
        if root != Q.EXCLUDED:
            walk(root)
    result.append({'Package': Q.PACKAGE, 'Action': 'pass'})
    return result


def buildinfo(head='a' * 40):
    lines = ['candidate.test.exe: go1.26.12', '\tpath\t' + Q.PACKAGE + '.test',
             '\tmod\tgithub.com/djshellshoxxx/circula\t(devel)']
    for key, value in {'GOOS': 'windows', 'GOARCH': 'amd64', 'CGO_ENABLED': '0',
                       'vcs': 'git', 'vcs.revision': head, 'vcs.modified': 'false'}.items():
        lines.append('\tbuild\t' + key + '=' + value)
    return '\n'.join(lines) + '\n'


class ControllerBoundaries(unittest.TestCase):
    def test_workflow_binds_repository_branch_receipt_and_source(self):
        text = (WRITER / 'workflow.yml').read_text()
        job_guard = text.split('  qualify:\n', 1)[1].split('    runs-on:', 1)[0]
        self.assertIn("github.repository == 'djshellshoxxx/circula'", job_guard)
        self.assertIn("github.ref == 'refs/heads/automation/circula-coordinator'", job_guard)
        self.assertIn("github.event.head_commit.message == '" + Q.MESSAGE + "'", job_guard)
        checkout = text.split('      - uses: actions/checkout@', 1)[1].split('      - name: Admit', 1)[0]
        self.assertIn('ref: ${{ github.sha }}', checkout)
        self.assertIn('ref: ' + Q.MAIN, text)
        self.assertIn('runs-on: windows-2022', text)
        self.assertIn("go-version: '1.26.12'", text)
        self.assertIn('timeout-minutes: 40', text)
        self.assertIn('if: always()', text)

    def test_prepared_request_and_complete_frozen_input_pins(self):
        request = json.loads((WRITER / 'request.json').read_text())
        self.assertEqual(request['status'], 'PREPARED_NOT_OPEN')
        self.assertIs(request['launch_authorized'], False)
        self.assertIsNone(request['independent_review_sha256'])
        self.assertEqual(set(request['pins']), Q.required_inputs())
        hashes = {name: hashlib.sha256((WRITER / name).read_bytes()).hexdigest()
                  for name in request['pins']}
        self.assertEqual(hashes, request['pins'])
        with self.assertRaisesRegex(RuntimeError, 'PREPARED_NOT_OPEN'):
            Q.admission_contract(request, hashes)
        opened = copy.deepcopy(request)
        opened.update(status='OPEN', launch_authorized=True, independent_review_sha256='a' * 64)
        # Only the pure validation function sees this invented opening; no file is changed.
        self.assertEqual(Q.admission_contract(opened, hashes)['selected_roots'], CONTRACT['selected_roots'])

    def test_complete_event_accounting(self):
        summary = Q.validate_events(events(), CONTRACT)
        self.assertEqual((summary['PASS_roots'], summary['PASS_subtests'], summary['PASS_identities'], summary['terminals']), (34, 37, 71, 73))

    def test_original_events_reject_malformed_identity_and_split_diagnostics(self):
        for value in (None, '', False, 0, [], {}):
            changed = events()
            changed[0]['Test'] = value
            with self.subTest(value=repr(value)), self.assertRaises(ValueError):
                Q.validate_events(changed, CONTRACT)
        for altered in ('missing_skip_reason', 'split_panic', 'missing_terminal', 'unexpected_skip', 'child_before_parent'):
            changed = events()
            if altered == 'missing_skip_reason':
                changed = [e for e in changed if e.get('Test') != Q.SKIP or e['Action'] != 'output']
            elif altered == 'split_panic':
                changed[1:1] = [{'Package': Q.PACKAGE, 'Action': 'output', 'Output': s} for s in ('pa', 'nic: failure\n')]
            elif altered == 'missing_terminal':
                changed.pop()
            elif altered == 'unexpected_skip':
                next(e for e in changed if e['Action'] == 'pass' and e.get('Test'))['Action'] = 'skip'
            else:
                child = next(e for e in changed if e['Action'] == 'run' and '/' in e.get('Test', ''))
                changed.remove(child)
                changed.insert(1, child)
            with self.subTest(case=altered), self.assertRaises(ValueError):
                Q.validate_events(changed, CONTRACT)

    def test_native_buildinfo_requires_target_clean_revision_and_no_race(self):
        baseline = buildinfo()
        self.assertEqual(Q.parse_buildinfo(baseline, 'a' * 40)['GOOS'], 'windows')
        for changed in (baseline.replace('CGO_ENABLED=0', 'CGO_ENABLED=1'),
                        baseline.replace('GOOS=windows', 'GOOS=linux'),
                        baseline.replace('vcs.modified=false', 'vcs.modified=true'),
                        baseline.replace('vcs.revision=' + 'a' * 40, 'vcs.revision=' + 'b' * 40),
                        baseline + '\tbuild\t-race=true\n', baseline + '\tbuild\tGOOS=windows\n',
                        baseline + '\t=>\treplacement\tv1.0.0\n'):
            with self.subTest(changed=changed[-100:]), self.assertRaises(RuntimeError):
                Q.parse_buildinfo(changed, 'a' * 40)

    def test_package_cwd_and_root_environment_restore_after_failure(self):
        saved_source, saved_env, saved_run = Q.R.SOURCE, Q.R.ENV, Q.R.run
        with tempfile.TemporaryDirectory(dir=os.environ['CIRCULA_REVIEW_TEMP']) as folder:
            root = Path(folder).resolve()
            package = root / 'cmd/circula'
            package.mkdir(parents=True)
            Q.R.SOURCE, Q.R.ENV = root, {'GOMOD': str(root / 'go.mod'), 'GIT_WORK_TREE': str(root)}
            expected = dict(Q.R.ENV)
            observed = []
            def fail(*argv):
                observed.append((Q.R.SOURCE, dict(Q.R.ENV)))
                raise RuntimeError('synthetic child failure')
            Q.R.run = fail
            try:
                with self.assertRaisesRegex(RuntimeError, 'synthetic child failure'):
                    Q.run_in_package('synthetic-not-an-executable')
                self.assertEqual(observed, [(package, expected)])
                self.assertEqual(Q.R.SOURCE, root)
                self.assertEqual(Q.R.ENV, expected)
            finally:
                Q.R.SOURCE, Q.R.ENV, Q.R.run = saved_source, saved_env, saved_run

    def test_retained_pe_integrity_detects_late_byte_change(self):
        saved_out, saved_snapshot = Q.R.OUT, Q.R.SNAPSHOT
        with tempfile.TemporaryDirectory(dir=os.environ['CIRCULA_REVIEW_TEMP']) as folder:
            output = Path(folder)
            binary = output / 'synthetic-never-executed.exe'
            binary.write_bytes(b'original synthetic data')
            Q.R.OUT = output
            Q.R.SNAPSHOT = {'binary': {str(binary): {'bytes': binary.stat().st_size,
                                                    'sha256': hashlib.sha256(binary.read_bytes()).hexdigest()}}}
            try:
                self.assertEqual(Q.final_integrity()['binary']['mismatches'], [])
                binary.write_bytes(b'changed synthetic data')
                self.assertEqual(Q.final_integrity()['binary']['mismatches'], [str(binary)])
            finally:
                Q.R.OUT, Q.R.SNAPSHOT = saved_out, saved_snapshot

    def test_rejected_request_raw_is_retained_before_parse_or_inventory_gate(self):
        saved_input, saved_out, saved_snapshot, saved_required = Q.INPUT, Q.R.OUT, Q.R.SNAPSHOT, Q.required_inputs
        try:
            for raw in (b'{malformed JSON', b'{"pins": {"unexpected": "bad"}}'):
                with self.subTest(raw=raw), tempfile.TemporaryDirectory(dir=os.environ['CIRCULA_REVIEW_TEMP']) as folder:
                    root = Path(folder)
                    Q.INPUT, Q.R.OUT, Q.R.SNAPSHOT = root, root / 'out', {}
                    Q.R.OUT.mkdir()
                    (root / 'request.json').write_bytes(raw)
                    Q.required_inputs = lambda: set()
                    with self.assertRaises((ValueError, RuntimeError)):
                        Q.archive_inputs()
                    self.assertEqual((Q.R.OUT / 'inputs/request.json').read_bytes(), raw)
                    self.assertEqual(json.loads((Q.R.OUT / 'request-observation.json').read_text())['sha256'], hashlib.sha256(raw).hexdigest())
        finally:
            Q.INPUT, Q.R.OUT, Q.R.SNAPSHOT, Q.required_inputs = saved_input, saved_out, saved_snapshot, saved_required

    def test_rejected_actual_workflow_raw_is_retained_before_hash_gate(self):
        saved_out, saved_snapshot, saved_path = Q.R.OUT, Q.R.SNAPSHOT, Q.workflow_path
        try:
            with tempfile.TemporaryDirectory(dir=os.environ['CIRCULA_REVIEW_TEMP']) as folder:
                root = Path(folder)
                actual = root / 'actual.yml'
                raw = b'name: synthetic mismatching workflow\n'
                actual.write_bytes(raw)
                Q.R.OUT, Q.R.SNAPSHOT = root / 'out', {}
                Q.R.OUT.mkdir()
                Q.workflow_path = lambda: actual
                with self.assertRaisesRegex(RuntimeError, 'actual workflow binding'):
                    Q.archive_workflow({'pins': {'workflow.yml': 'a' * 64}})
                self.assertEqual((Q.R.OUT / 'inputs/actual-workflow.yml').read_bytes(), raw)
                observed = json.loads((Q.R.OUT / 'workflow-observation.json').read_text())
                self.assertEqual(observed['status'], 'MISMATCH')
                self.assertEqual(observed['observed_sha256'], hashlib.sha256(raw).hexdigest())
        finally:
            Q.R.OUT, Q.R.SNAPSHOT, Q.workflow_path = saved_out, saved_snapshot, saved_path
