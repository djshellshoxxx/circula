"""Run only synthetic Python tests and preserve each attempt without overwrites."""
import sys
sys.dont_write_bytecode = True
attempts = []
def deny_processes(event, args):
    if event.startswith(('subprocess.Popen','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn')) or event == 'ctypes.dlopen':
        attempts.append(event)
        raise RuntimeError('forbidden process or native-library action: ' + event)
sys.addaudithook(deny_processes)
import hashlib
import json
import os
from pathlib import Path
import unittest

os.umask(0o077)
root=Path(__file__).resolve().parent
folder=root/'attempts'/sys.argv[1]
folder.mkdir(parents=True,mode=0o700)
inputs=folder/'inputs'
inputs.mkdir(mode=0o700)
files=['admission.py','test_admission.py','admission-contract.json','run_guarded.py']
bindings={}
for name in files:
    data=(root/name).read_bytes()
    with (inputs/name).open('xb') as f:f.write(data)
    bindings[name]=hashlib.sha256(data).hexdigest()
sys.path.insert(0,str(root))
suite=unittest.defaultTestLoader.discover(str(root),pattern='test_admission.py')
with (folder/'stdout.raw').open('x') as output, (folder/'stderr.raw').open('x') as errors:
    runner=unittest.TextTestRunner(stream=errors,verbosity=2)
    result=runner.run(suite)
    report={'status':'PASS' if result.wasSuccessful() and not attempts else 'FAIL','unittest_methods':result.testsRun,'failures':len(result.failures),'errors':len(result.errors),'skipped':len(result.skipped),'forbidden_process_or_native_library_attempts':attempts,'input_sha256':bindings,'native_Windows_Go_tests_executed':0,'scope':'Synthetic declaration-contract tests only; no actual evidence authenticity, source execution or platform readiness proven.'}
    output.write(json.dumps(report,sort_keys=True)+'\n')
with (folder/'report.json').open('x') as f:f.write(json.dumps(report,indent=2)+'\n')
print(json.dumps(report,sort_keys=True))
raise SystemExit(0 if report['status']=='PASS' else 1)
