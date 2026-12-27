"""Guarded passive review entrypoint; preserves each verification attempt separately."""
import sys
sys.dont_write_bytecode = True
denied = []
def guard(event, args):
    if event.startswith(('subprocess.', 'os.exec', 'os.spawn', 'os.posix_spawn', 'os.fork', 'os.system', 'pty.spawn', 'socket.')) or event == 'ctypes.dlopen':
        denied.append(event)
        raise RuntimeError('forbidden passive review action: '+event)
sys.addaudithook(guard)
import argparse
import contextlib
import hashlib
import json
from pathlib import Path
from verify_native import Verifier

parser=argparse.ArgumentParser()
parser.add_argument('--evidence',required=True)
parser.add_argument('--run-api',required=True)
parser.add_argument('--jobs-api',required=True)
parser.add_argument('--expected-request',required=True)
parser.add_argument('--attempt',required=True)
args=parser.parse_args()
root=Path(__file__).resolve().parent
folder=root/'attempts'/args.attempt
folder.mkdir(parents=True,exist_ok=False)
inputs=folder/'inputs';inputs.mkdir()
bindings={}
for name,path in {'verify_native.py':root/'verify_native.py','run_review.py':Path(__file__),
                  'run.api.json':Path(args.run_api),'jobs.api.json':Path(args.jobs_api),
                  'expected-request.json':Path(args.expected_request)}.items():
    raw=path.read_bytes();(inputs/name).write_bytes(raw);bindings[name]=hashlib.sha256(raw).hexdigest()
with (folder/'stdout.raw').open('x') as out,(folder/'stderr.raw').open('x') as err:
    with contextlib.redirect_stdout(out),contextlib.redirect_stderr(err):
        verifier=Verifier(args.evidence,json.loads((inputs/'expected-request.json').read_bytes()),
                          json.loads((inputs/'run.api.json').read_bytes()),json.loads((inputs/'jobs.api.json').read_bytes()))
        report=verifier.verify()
        report.update(input_sha256=bindings,forbidden_native_process_network_attempts=denied,
                      evidence_read_from=str(Path(args.evidence).resolve()),native_code_executed_by_verifier=False)
        if denied:report['status']='NOT_QUALIFIED_FORBIDDEN_REVIEW_ACTION'
        print(json.dumps(report,sort_keys=True))
(folder/'report.json').write_text(json.dumps(report,indent=2)+'\n')
print(json.dumps({'status':report['status'],'checks':report['checks'],'report_sha256':hashlib.sha256((folder/'report.json').read_bytes()).hexdigest()}))
raise SystemExit(0 if report['status']=='PASS_INDEPENDENT_PASSIVE_SELECTED_NATIVE_EVIDENCE' else 1)
