"""Retain guarded stdlib verifier preparation attempts; no native evidence accepted here."""
import sys
sys.dont_write_bytecode=True
denied=[]
def guard(event,args):
    if event.startswith(('subprocess.','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn','socket.')) or event=='ctypes.dlopen':
        denied.append(event);raise RuntimeError('forbidden passive verifier action: '+event)
sys.addaudithook(guard)
import contextlib
import hashlib
import json
import os
from pathlib import Path
import unittest
root=Path(__file__).resolve().parent
folder=root/'preparation-attempts'/sys.argv[1];folder.mkdir(parents=True,exist_ok=False)
inputs=folder/'inputs';inputs.mkdir()
bindings={}
for path in sorted(root.glob('*.py')):
    raw=path.read_bytes();(inputs/path.name).write_bytes(raw);bindings[path.name]=hashlib.sha256(raw).hexdigest()
raw=(root.parent/'writer/admission-contract.json').read_bytes();(inputs/'contract.json').write_bytes(raw)
bindings['contract.json']=hashlib.sha256(raw).hexdigest()
os.environ['NATIVE_REVIEW_TEST_CONTRACT']=str(inputs/'contract.json');os.environ['NATIVE_REVIEW_TEST_TEMP']=str(folder)
with (folder/'stdout.raw').open('x') as out,(folder/'stderr.raw').open('x') as err,contextlib.redirect_stdout(out),contextlib.redirect_stderr(err):
    suite=unittest.defaultTestLoader.discover(str(root),pattern='test_verifier.py');result=unittest.TextTestRunner(stream=err,verbosity=2).run(suite)
report={'status':'PASS' if result.wasSuccessful() and not denied else 'FAIL','unittest_methods':result.testsRun,'failures':len(result.failures),
        'errors':len(result.errors),'skips':len(result.skipped),'forbidden_native_process_network_attempts':denied,'input_sha256':bindings,
        'native_evidence_verified':False,'native_code_executed':False}
(folder/'report.json').write_text(json.dumps(report,indent=2)+'\n');print(json.dumps(report,sort_keys=True))
raise SystemExit(0 if report['status']=='PASS' else 1)
