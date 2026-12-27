"""Retain guarded synthetic preparation attempts; accepts no native evidence."""
import sys
sys.dont_write_bytecode = True
denied = []
def guard(event, args):
    if event.startswith(('subprocess.','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn','socket.')) or event in ('ctypes.dlopen','ctypes.dlsym') or event == 'import' and args[0] in ('qualify_windows','windows_runtime','runtime','native_controls','pe_buildinfo','formatter_fixture'):
        denied.append(event); raise RuntimeError('forbidden passive preparation action: '+event)
sys.addaudithook(guard)
import contextlib
import hashlib
import json
import os
from pathlib import Path
import traceback
import unittest


def main():
    os.umask(0o077)
    root = Path(__file__).resolve().parent
    attempt = sys.argv[1]
    if not attempt.isalnum(): raise ValueError('fresh alphanumeric preparation attempt required')
    folder = root/'preparation-attempts'/attempt; folder.mkdir(parents=True,exist_ok=False,mode=0o700)
    inputs = folder/'inputs'; inputs.mkdir(mode=0o700)
    bindings = {}
    for path in sorted(list(root.glob('*.py'))+[root/'frozen-contract.json']):
        raw = path.read_bytes(); (inputs/path.name).write_bytes(raw); bindings[path.name] = hashlib.sha256(raw).hexdigest()
    writer = root.parent/'writer'; contract = json.loads((root/'frozen-contract.json').read_bytes())
    original_writer_hashes = {name:hashlib.sha256((writer/name).read_bytes()).hexdigest() for name in contract['pins']}
    if original_writer_hashes != contract['pins']: raise ValueError('writer drift from exact final007 freeze')
    raw = (writer/'admission-contract.json').read_bytes(); (inputs/'product-contract.json').write_bytes(raw); bindings['product-contract.json'] = hashlib.sha256(raw).hexdigest()
    os.environ['NATIVE_REVIEW_TEST_CONTRACT'] = str(inputs/'product-contract.json')
    os.environ['NATIVE_REVIEW_FROZEN_CONTRACT'] = str(inputs/'frozen-contract.json')
    os.environ['NATIVE_REVIEW_TEST_TEMP'] = str(folder)
    report = {'status':'FAIL'}
    with (folder/'stdout.raw').open('x') as stdout, (folder/'stderr.raw').open('x') as stderr, contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
        try:
            suite = unittest.defaultTestLoader.discover(str(root),pattern='test_verifier.py')
            result = unittest.TextTestRunner(stream=stderr,verbosity=2).run(suite)
            report = {'status':'PASS' if result.wasSuccessful() and not denied else 'FAIL','unittest_methods':result.testsRun,'errors':len(result.errors),'failures':len(result.failures),'skips':len(result.skipped)}
        except BaseException as exc:
            traceback.print_exc(); report = {'status':'FAIL','error':type(exc).__name__+': '+str(exc)}
    final_writer_hashes = {name:hashlib.sha256((writer/name).read_bytes()).hexdigest() for name in contract['pins']}
    report.update(input_sha256=bindings,writer_pins_unchanged=original_writer_hashes == final_writer_hashes,forbidden_native_process_network_attempts=denied,native_evidence_verified=False,native_code_executed=False,synthetic_tests_only=True)
    if not report['writer_pins_unchanged']: report['status'] = 'FAIL_WRITER_DRIFT'
    (folder/'report.json').write_text(json.dumps(report,indent=2,sort_keys=True)+'\n')
    print(json.dumps(report,sort_keys=True))
    return 0 if report['status'] == 'PASS' else 1


if __name__ == '__main__': raise SystemExit(main())
