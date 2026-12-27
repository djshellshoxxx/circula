"""Inventory regression controls. Only the private fixture runs real local Git."""
import copy
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest import mock

from test_controller import m, ROOT

GIT_EVIDENCE_ROOT = None
PRIOR_RAW_SHA256 = 'f4ae930734c0b9627fda8c3801e0840552c50ef5c2c6e124bf9ee41532f26316'


class ReachedTreeGate(Exception):
    pass


def baseline(directory):
    package = directory / 'cmd/circula'
    package.mkdir(parents=True)
    for _, filename, _ in m.PAYLOADS[:11]:
        (package / filename).write_bytes((ROOT / 'preimages' / filename).read_bytes())


def expected_staged():
    return sorted(['M\t' + name for name in m.REPAIR_PATHS] + ['A\t' + name for name in m.TEST_PATHS], key=lambda line: line[2:])


class CandidateInventory(unittest.TestCase):
    def exercise(self, source, status, staged=None, real_git=None):
        request = json.loads((ROOT / 'request.json').read_text())
        calls = []

        def git(*args):
            calls.append(args)
            if args == ('write-tree',):
                raise ReachedTreeGate()
            if real_git is not None:
                return real_git(*args)
            if args == ('status', '--porcelain=v1', '--untracked-files=all'):
                return status.rstrip('\n')
            if args == ('add', '--', *m.CANDIDATE_PATHS):
                return ''
            if args == ('diff', '--cached', '--name-status', m.HEAD):
                return '\n'.join(expected_staged() if staged is None else staged)
            raise AssertionError('unexpected mocked Git command: ' + repr(args))

        with mock.patch.object(m, 'SOURCE', source), mock.patch.object(m, 'INPUT', ROOT), \
                mock.patch.object(m, 'save_bytes'), mock.patch.object(m, 'save'), \
                mock.patch.object(m, 'git', side_effect=git), mock.patch.object(m, 'run', side_effect=AssertionError('controller run forbidden')):
            try:
                m.create_candidate(request, {})
            except BaseException as exc:
                return calls, exc
        raise AssertionError('expected stop at inventory refusal or pinned-tree gate')

    def retained(self):
        # Current22path synthetic tracked-then-untracked fixture, not historical native RAW.
        return '\n'.join(sorted(' M ' + p for p in m.REPAIR_PATHS) + sorted('?? ' + p for p in m.TEST_PATHS)) + '\n'

    def test_synthetic_current_inventory_reaches_staging_and_next_tree_gate(self):
        raw = self.retained()
        lines = raw.splitlines()
        self.assertEqual(len(lines), 22)
        self.assertEqual(sum(line.startswith(' M ') for line in lines), 11)
        self.assertEqual(sum(line.startswith('?? ') for line in lines), 11)
        self.assertNotEqual(lines, sorted(lines, key=lambda line: line[3:]))
        with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
            source = Path(tmp)
            baseline(source)
            calls, error = self.exercise(source, raw)
            self.assertIsInstance(error, ReachedTreeGate)
            self.assertEqual(calls[1], ('add', '--', *m.CANDIDATE_PATHS))
            self.assertEqual(calls[2], ('diff', '--cached', '--name-status', m.HEAD))
            self.assertEqual(calls[3], ('write-tree',))

    def test_historical_seventeen_path_inventory_is_preserved_and_rejected_for_new_scope(self):
        raw = (ROOT / 'prior-linux-v1-23.stdout.raw').read_bytes()
        self.assertEqual(hashlib.sha256(raw).hexdigest(), PRIOR_RAW_SHA256)
        with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
            source = Path(tmp)
            baseline(source)
            calls, error = self.exercise(source, raw.decode())
            self.assertIsInstance(error, RuntimeError)
            self.assertEqual(calls, [('status', '--porcelain=v1', '--untracked-files=all')])

    def test_duplicate_missing_wrong_status_and_rogue_path_refuse_before_staging(self):
        original = self.retained().splitlines()
        wrong = list(original)
        wrong[0] = 'M  ' + wrong[0][3:]
        rogue = list(original)
        rogue[0] = ' M cmd/circula/rogue.go'
        variants = [original + [original[0]], original[1:], wrong, rogue,
                    original + ['?? cmd/circula/rogue.go']]
        for index, lines in enumerate(variants):
            with self.subTest(index=index), tempfile.TemporaryDirectory(dir=ROOT) as tmp:
                source = Path(tmp)
                baseline(source)
                calls, error = self.exercise(source, '\n'.join(lines))
                self.assertIsInstance(error, RuntimeError)
                self.assertIn('scope mismatch before staging', str(error))
                self.assertEqual(calls, [('status', '--porcelain=v1', '--untracked-files=all')])

    def test_staged_status_path_multiplicity_and_order_remain_strict(self):
        original = expected_staged()
        wrong = list(original)
        wrong[0] = 'A\t' + wrong[0].split('\t', 1)[1]
        rogue = list(original)
        rogue[0] = 'M\tcmd/circula/rogue.go'
        variants = [original[1:], original + [original[0]], wrong, rogue, list(reversed(original))]
        for index, staged in enumerate(variants):
            with self.subTest(index=index), tempfile.TemporaryDirectory(dir=ROOT) as tmp:
                source = Path(tmp)
                baseline(source)
                calls, error = self.exercise(source, self.retained(), staged=staged)
                self.assertIsInstance(error, RuntimeError)
                self.assertIn('staged path/status scope mismatch', str(error))
                self.assertFalse(any(call == ('write-tree',) for call in calls))

    def test_private_real_git_tracked_then_untracked_interleaving_reaches_next_gate(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
            source = Path(tmp) / 'repo'
            source.mkdir()
            baseline(source)
            receipts = []
            env = {'PATH': os.environ['PATH'], 'GIT_CONFIG_GLOBAL': os.devnull,
                   'GIT_CONFIG_NOSYSTEM': '1', 'GIT_TERMINAL_PROMPT': '0'}

            def git(*args):
                command = ['git', '-c', 'core.autocrlf=false', *args]
                result = subprocess.run(command, cwd=source, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=False)
                entry = {'argv': command, 'exit': result.returncode,
                    'stdout_bytes': len(result.stdout), 'stdout_sha256': hashlib.sha256(result.stdout).hexdigest(),
                    'stderr_bytes': len(result.stderr), 'stderr_sha256': hashlib.sha256(result.stderr).hexdigest()}
                receipts.append(entry)
                if GIT_EVIDENCE_ROOT is not None:
                    GIT_EVIDENCE_ROOT.mkdir(parents=True, exist_ok=True)
                    number = len(receipts) - 1
                    (GIT_EVIDENCE_ROOT / ('%02d.stdout.raw' % number)).write_bytes(result.stdout)
                    (GIT_EVIDENCE_ROOT / ('%02d.stderr.raw' % number)).write_bytes(result.stderr)
                    (GIT_EVIDENCE_ROOT / 'receipts.json').write_text(json.dumps(receipts, indent=2) + '\n')
                self.assertEqual(result.returncode, 0, result.stderr.decode())
                self.assertEqual(result.stderr, b'')
                return result.stdout.decode('utf-8').rstrip('\n')

            git('init', '--initial-branch=fixture')
            git('add', '--', 'cmd/circula')
            git('-c', 'user.name=Private fixture', '-c', 'user.email=fixture@invalid', 'commit', '-m', 'Synthetic inventory baseline')
            fixture_head = git('rev-parse', 'HEAD')

            def controlled_git(*args):
                if args == ('diff', '--cached', '--name-status', m.HEAD):
                    return git('diff', '--cached', '--name-status', fixture_head)
                return git(*args)

            calls, error = self.exercise(source, '', real_git=controlled_git)
            self.assertIsInstance(error, ReachedTreeGate)
            self.assertEqual(calls[-1], ('write-tree',))
            status = next(entry for entry in receipts if '--porcelain=v1' in entry['argv'])
            self.assertEqual(status['stdout_sha256'], hashlib.sha256(self.retained().encode()).hexdigest())
            if GIT_EVIDENCE_ROOT is not None:
                (GIT_EVIDENCE_ROOT / 'scope.json').write_text(json.dumps({
                    'scope': 'Private local Git fixture; synthetic eleven-file baseline, exact twenty-two candidate payload copies. Stops at pinned-tree gate after strict staged inventory. Not actual source801b tree/native Go qualification.',
                    'fixture_head': fixture_head, 'synthetic_current_status_sha256': hashlib.sha256(self.retained().encode()).hexdigest(),
                    'actual_status_matches_synthetic_current_bytes': True, 'controller_runtime_called': False,
                    'controller_calls': [list(call) for call in calls]}, indent=2) + '\n')


if __name__ == '__main__':
    unittest.main()
