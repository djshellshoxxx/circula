"""Snapshot every stdlib mock attempt first; reject all real child creation."""
import contextlib
import hashlib
import io
import json
from pathlib import Path
import platform
import shutil
import sys
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parent
RUNS = ROOT / 'preparation-runs'
RUNS.mkdir(exist_ok=True)
number = 1
while (RUNS / ('%03d' % number)).exists():
    number += 1
OUT = RUNS / ('%03d' % number)
OUT.mkdir()
for path in ROOT.iterdir():
    if path.is_file():
        shutil.copyfile(path, OUT / path.name)
shutil.copytree(ROOT / 'preimages', OUT / 'preimages')
attempts = []
BLOCKED = {'subprocess.Popen', 'os.system', 'os.fork', 'os.forkpty',
           'os.posix_spawn', 'os.posix_spawnp', 'pty.spawn'}
def guard(event, args):
    if event in BLOCKED or event.startswith(('os.exec', 'os.spawn')):
        attempts.append(event)
        raise RuntimeError('real child forbidden in guarded mocks: ' + event)
sys.addaudithook(guard)
stdout, stderr = io.StringIO(), io.StringIO()
with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr), \
        mock.patch.object(platform, 'platform', return_value='synthetic guarded macOS host'), \
        mock.patch.object(platform, 'mac_ver', return_value=('synthetic', ('', '', ''), 'x86_64')), \
        mock.patch.object(platform, 'system', return_value='Darwin'):
    import test_controller, test_native_controls, test_profile_bindings, test_candidate_inventory
    suite = unittest.defaultTestLoader.loadTestsFromNames(['test_controller', 'test_native_controls', 'test_profile_bindings'])
    for name in unittest.defaultTestLoader.getTestCaseNames(test_candidate_inventory.CandidateInventory):
        if name != 'test_private_real_git_tracked_then_untracked_interleaving_reaches_next_gate':
            suite.addTest(test_candidate_inventory.CandidateInventory(name))
    result = unittest.TextTestRunner(stream=stderr, verbosity=2).run(suite)
(OUT / 'writer-unittest.stdout.raw').write_text(stdout.getvalue())
(OUT / 'writer-unittest.stderr.raw').write_text(stderr.getvalue())
proof = {'status': 'PASS_GUARDED_STDLIB_MOCKS' if result.wasSuccessful() and not attempts else 'FAIL',
    'python': sys.version, 'methods': result.testsRun, 'errors': len(result.errors),
    'failures': len(result.failures), 'skipped': len(result.skipped),
    'real_process_attempts': attempts, 'native_or_Go_executed': False,
    'platform_metadata': 'platform/platform.mac_ver/platform.system mocked; no native observation subprocess',
    'raw': {p.name: {'bytes': p.stat().st_size, 'sha256': hashlib.sha256(p.read_bytes()).hexdigest()}
            for p in OUT.glob('*.raw')}}
(OUT / 'guarded-mocks.json').write_text(json.dumps(proof, indent=2)+'\n')
print(json.dumps({'run': str(OUT.relative_to(ROOT)), **proof}, indent=2))
raise SystemExit(0 if proof['status'] == 'PASS_GUARDED_STDLIB_MOCKS' else 1)
