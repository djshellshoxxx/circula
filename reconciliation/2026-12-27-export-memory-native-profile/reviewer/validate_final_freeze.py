"""Independent passive review guard installed before review imports."""
import sys, os, signal
DENIED = []
def refuse(*args, **kwargs):
    DENIED.append('direct process/signal action')
    raise RuntimeError('passive review forbids process/signal action')
def audit(event, args):
    if event.startswith(('subprocess.', 'socket.', 'os.exec', 'os.spawn', 'os.posix_spawn', 'os.fork', 'os.system', 'pty.spawn', 'os.kill', 'signal.pthread_kill')) or event in ('ctypes.dlopen', 'ctypes.dlsym'):
        DENIED.append(event)
        raise RuntimeError('passive review forbids ' + event)
sys.addaudithook(audit)
for name in ('kill', 'killpg', 'system', 'fork', 'forkpty', 'posix_spawn', 'posix_spawnp'):
    if hasattr(os, name): setattr(os, name, refuse)
for name in ('pthread_kill', 'raise_signal', 'signal', 'alarm', 'setitimer'):
    if hasattr(signal, name): setattr(signal, name, refuse)
sys.dont_write_bytecode = True
from pathlib import Path
import hashlib,json
R=Path(__file__).resolve().parent
W=R.parent/'writer';S=R/'snapshots/freeze-002'
f=W/'writer-freeze-002.json';raw=f.read_bytes();assert hashlib.sha256(raw).hexdigest()=='1ef23d16a7e590dca7e3cca9bd300fc275da8433581c737ed7d821ea142f7e43'
m=json.loads(raw);checks=[]
for name,spec in m['files'].items():
 live=(W/name).read_bytes();snap=(S/name).read_bytes()
 assert live==snap and len(live)==spec['bytes'] and hashlib.sha256(live).hexdigest()==spec['sha256'],name
 checks.append(name)
assert {str(p.relative_to(W)) for p in W.rglob('*') if p.is_file()}==set(m['files'])|{'writer-freeze-002.json'},'unfrozen writer files'
req=json.loads((W/'request.json').read_bytes());assert hashlib.sha256((W/'request.json').read_bytes()).hexdigest()=='84fd286faf82ac572ee9b580465c11414a15aa94afb5be12348a180c52b1fec4'
assert (req['status'],req['launch_authorized'],req['independent_review_sha256'])==('PREPARED_NOT_OPEN',False,None)
assert len(req['pins'])==124
for name,digest in req['pins'].items():assert hashlib.sha256((W/name).read_bytes()).hexdigest()==digest
claim=(R/'baseline/claim-record.json').read_bytes();assert (W/'claim-record.json').read_bytes()==claim and hashlib.sha256(claim).hexdigest()=='79e927fb562a843e803e63b41177262d67a0d0cc0912624d37c535c51667af31'
final=json.loads((R/'attempts/008-independent-freeze-002/report.json').read_text());assert final['unittest_methods']==34 and final['failures']==final['errors']==final['skips']==0 and final['forbidden_events']==[]
assert hashlib.sha256((R/'REPORT.md').read_bytes()).hexdigest()=='7f0bde1ed5cd6514920fc89e136de5e2344365a4e964ab728cc7ca951423d802'
result={'status':'FINISHED_SOURCE_REVIEW_ONLY','live_and_snapshot_files_verified':len(checks),'mandatory_pins':124,'prepared_request_sha256':hashlib.sha256((W/'request.json').read_bytes()).hexdigest(),'writer_freeze_sha256':hashlib.sha256(raw).hexdigest(),'independent_report_sha256':hashlib.sha256((R/'REPORT.md').read_bytes()).hexdigest(),'unresolved_preparation_blockers':[],'native_execution':'UNEXECUTED','OPEN_or_launch_performed':False,'formal_approval':False,'guard_denials':DENIED}
(R/'results/final-freeze.json').write_text(json.dumps(result,indent=2)+'\n');print(json.dumps(result,indent=2))
