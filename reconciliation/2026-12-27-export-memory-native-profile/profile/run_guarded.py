"""Fresh immutable stdlib preparation attempt; blocks process/native-library creation."""
import sys
sys.dont_write_bytecode=True
if sys.version_info[:3]!=(3,12,16):raise RuntimeError("Python3.12.16 required for guarded preparation")
attempts=[]
def deny(event,args):
    if event.startswith(('subprocess.Popen','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn')) or event in ('os.kill','os.killpg','signal.pthread_kill','ctypes.dlopen') or event.startswith('socket.'):
        attempts.append(event);raise RuntimeError('forbidden process/native-library action: '+event)
sys.addaudithook(deny)
import contextlib
import hashlib
import json
import os
from pathlib import Path
import unittest
os.umask(0o077)
root=Path(__file__).resolve().parent
folder=root/'attempts'/sys.argv[1];folder.mkdir(parents=True,mode=0o700)
request=json.loads((root/'request.json').read_text());names=set(request['pins'])|{'request.json'};bindings={}
for name in sorted(names):
    data=(root/name).read_bytes();p=folder/'inputs'/name;p.parent.mkdir(parents=True,exist_ok=True)
    with p.open('xb') as f:f.write(data)
    bindings[name]=hashlib.sha256(data).hexdigest()
sys.path.insert(0,str(root))
with (folder/'stdout.raw').open('x') as out,(folder/'stderr.raw').open('x') as err,contextlib.redirect_stdout(out),contextlib.redirect_stderr(err):
    suite=unittest.defaultTestLoader.discover(str(root),pattern='test_controller.py');result=unittest.TextTestRunner(stream=err,verbosity=2).run(suite)
    report={'status':'PASS' if result.wasSuccessful() and not attempts else 'FAIL','python':sys.version,'unittest_methods':result.testsRun,'errors':len(result.errors),'failures':len(result.failures),'skipped':len(result.skipped),'forbidden_process_or_native_library_attempts':attempts,'input_sha256':bindings,'native_macos_go_tests_executed':0,'scope':'Guarded stdlib preparation and injected/extracted-function synthetic tests only; no native/process/SDK execution.'}
    print(json.dumps(report,sort_keys=True))
with (folder/'report.json').open('x') as f:f.write(json.dumps(report,indent=2)+'\n')
print(json.dumps({k:v for k,v in report.items() if k!='input_sha256'},sort_keys=True))
raise SystemExit(0 if report['status']=='PASS' else 1)
