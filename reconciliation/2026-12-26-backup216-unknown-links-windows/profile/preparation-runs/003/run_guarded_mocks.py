"""Run stdlib mock tests with process-creation audit events rejected."""
import contextlib
import hashlib
import io
import json
from pathlib import Path
import sys
import unittest

ROOT = Path(__file__).resolve().parent
BLOCKED = {'subprocess.Popen', 'os.system', 'os.posix_spawn', 'os.fork',
           'os.forkpty', 'os.exec', 'os.spawn'}
attempted = []


def guard(event, args):
    if event in BLOCKED or event.startswith('os.exec') or event.startswith('os.spawn'):
        attempted.append(event)
        raise RuntimeError('guarded mock process creation rejected: ' + event)


sys.addaudithook(guard)
RUNS = ROOT / 'preparation-runs'
RUNS.mkdir(exist_ok=True)
number = 1
while (RUNS / ('%03d' % number)).exists():
    number += 1
OUT = RUNS / ('%03d' % number)
OUT.mkdir()
stdout, stderr = io.StringIO(), io.StringIO()
with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
    suite = unittest.defaultTestLoader.loadTestsFromNames([
        'test_windows_runtime', 'test_native_controls', 'test_windows_results',
        'test_qualify_windows'])
    result = unittest.TextTestRunner(stream=stderr, verbosity=2).run(suite)
(OUT / 'writer-unittest.stdout.txt').write_text(stdout.getvalue())
(OUT / 'writer-unittest.stderr.txt').write_text(stderr.getvalue())
proof = {'status': 'PASS_GUARDED_STDLIB_MOCKS' if result.wasSuccessful() and not attempted else 'FAIL',
         'python': sys.version, 'tests': result.testsRun, 'failures': len(result.failures),
         'errors': len(result.errors), 'skipped': len(result.skipped),
         'process_creation_attempts': attempted, 'blocked_audit_events': sorted(BLOCKED),
         'platform_metadata': 'MockNativeController.execute patches platform.platform to synthetic-Windows-host',
         'native_windows_executed': False, 'go_sdk_executed': False,
         'test_qualify_windows_sha256': hashlib.sha256((ROOT / 'test_qualify_windows.py').read_bytes()).hexdigest(),
         'raw': {name: {'bytes': (OUT / name).stat().st_size,
                       'sha256': hashlib.sha256((OUT / name).read_bytes()).hexdigest()}
                 for name in ['writer-unittest.stdout.txt', 'writer-unittest.stderr.txt']}}
(OUT / 'guarded-mocks.json').write_text(json.dumps(proof, indent=2) + '\n')
import shutil
import qualify_windows as q
for name in sorted(q.INPUTS | {'request.json', 'prepared-request.json', 'test_qualify_windows.py', 'run_guarded_mocks.py'}):
    shutil.copyfile(ROOT / name, OUT / name)
print(json.dumps({'run': str(OUT.relative_to(ROOT)), **proof}, indent=2))
raise SystemExit(0 if proof['status'] == 'PASS_GUARDED_STDLIB_MOCKS' and result.testsRun == 35 else 1)
