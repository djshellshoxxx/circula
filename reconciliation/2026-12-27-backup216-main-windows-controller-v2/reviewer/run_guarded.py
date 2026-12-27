"""Retain fresh independent passive attempts and deny processes/native/network calls."""
import sys
sys.dont_write_bytecode = True
forbidden = []


def guard(event, args):
    if event.startswith(('subprocess.', 'os.exec', 'os.spawn', 'os.posix_spawn', 'os.fork',
                         'os.system', 'pty.spawn', 'socket.')) or event == 'ctypes.dlopen':
        forbidden.append(event)
        raise RuntimeError('forbidden passive-review action: ' + event)


sys.addaudithook(guard)
import contextlib
import hashlib
import json
import os
from pathlib import Path
import unittest

os.umask(0o077)
root = Path(__file__).resolve().parent
attempt = root / 'attempts' / sys.argv[1]
attempt.mkdir(parents=True, mode=0o700, exist_ok=False)
copies = attempt / 'inputs'
copies.mkdir(mode=0o700)
bindings = {}
for name in ['run_guarded.py'] + sorted(p.name for p in root.glob('test_*.py')):
    raw = (root / name).read_bytes()
    (copies / name).write_bytes(raw)
    bindings[name] = hashlib.sha256(raw).hexdigest()
reference = root.parents[1] / 'circula-backup216-evidence-recovery-20261227T1000Z/v2-native/inputs'
reference_copy = attempt / 'reference'
reference_copy.mkdir(mode=0o700)
reference_names = ['main-tree.json', 'path-matrix.json', 'union-proof.json', 'generated-TRACEABILITY.md']
reference_names += [str(p.relative_to(reference)) for folder in ('payloads', 'preimages')
                    for p in (reference / folder).rglob('*') if p.is_file()]
reference_bindings = {}
for name in sorted(reference_names):
    raw = (reference / name).read_bytes()
    destination = reference_copy / name
    destination.parent.mkdir(parents=True, exist_ok=True)
    destination.write_bytes(raw)
    reference_bindings[name] = hashlib.sha256(raw).hexdigest()
os.environ['CIRCULA_REVIEW_INPUTS'] = str(reference_copy)
writer = root.parent / 'writer'
writer_copy = attempt / 'writer'
writer_copy.mkdir(mode=0o700)
writer_bindings = {}
for source in sorted(writer.rglob('*')):
    relative = source.relative_to(writer)
    if source.is_file() and not any(p in ('attempts', 'inherited-attempts', '__pycache__') for p in relative.parts):
        raw = source.read_bytes()
        destination = writer_copy / relative
        destination.parent.mkdir(parents=True, exist_ok=True)
        destination.write_bytes(raw)
        writer_bindings[str(relative)] = hashlib.sha256(raw).hexdigest()
os.environ['CIRCULA_REVIEW_WRITER'] = str(writer_copy)
os.environ['CIRCULA_REVIEW_TEMP'] = str(attempt)
original = root.parents[1] / 'circula-backup216-windows-original-evidence-20261227'
original_copy = attempt / 'original'
original_names = ['closure-jobs.json', 'closed-request.json', 'original-native/result.json',
                  'original-native/receipts.json', 'original-native/baseline-before-manifest.json',
                  'original-native/final-integrity.json', 'original-native/native-controls/controls.json']
original_bindings = {}
for name in original_names:
    raw = (original / name).read_bytes()
    destination = original_copy / name
    destination.parent.mkdir(parents=True, exist_ok=True)
    destination.write_bytes(raw)
    original_bindings[name] = hashlib.sha256(raw).hexdigest()
os.environ['CIRCULA_REVIEW_ORIGINAL'] = str(original_copy)
with (attempt / 'stdout.raw').open('x') as output, (attempt / 'stderr.raw').open('x') as errors:
    with contextlib.redirect_stdout(output), contextlib.redirect_stderr(errors):
        suite = unittest.defaultTestLoader.discover(str(root), pattern='test_*.py')
        result = unittest.TextTestRunner(stream=errors, verbosity=2).run(suite)
    report = {'status': 'PASS' if result.wasSuccessful() and not forbidden else 'FAIL',
              'unittest_methods': result.testsRun, 'failures': len(result.failures),
              'errors': len(result.errors), 'skips': len(result.skipped),
              'forbidden_native_process_network_attempts': forbidden,
              'input_sha256': bindings, 'native_Windows_Go_tests_executed': 0,
              'reference_sha256': reference_bindings, 'original_sha256': original_bindings,
              'writer_sha256': writer_bindings,
              'scope': 'Independent passive source/controller review only; no native acceptance.'}
    output.write(json.dumps(report, sort_keys=True) + '\n')
(attempt / 'report.json').write_text(json.dumps(report, indent=2) + '\n')
print(json.dumps({k: report[k] for k in ('status', 'unittest_methods', 'failures', 'errors', 'skips',
                                       'forbidden_native_process_network_attempts', 'native_Windows_Go_tests_executed')}, sort_keys=True))
raise SystemExit(0 if report['status'] == 'PASS' else 1)
