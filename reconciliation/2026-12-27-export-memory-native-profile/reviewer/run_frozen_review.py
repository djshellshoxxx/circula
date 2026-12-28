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
import ast,contextlib,hashlib,importlib,json,tempfile,traceback,unittest
RROOT=Path(__file__).resolve().parent
SNAPSHOT=RROOT/'snapshots'/sys.argv[1]
ATTEMPT=RROOT/'attempts'/sys.argv[2]
ATTEMPT.mkdir(parents=True,exist_ok=False)
(ATTEMPT/'tmp').mkdir()
tempfile.tempdir=str(ATTEMPT/'tmp')
(ATTEMPT/'validate.py').write_bytes(Path(__file__).read_bytes())
with (ATTEMPT/'stdout.raw').open('w') as out,(ATTEMPT/'stderr.raw').open('w') as err,contextlib.redirect_stdout(out),contextlib.redirect_stderr(err):
 try:
  frozen=json.loads((SNAPSHOT/'writer-freeze.json').read_text())
  for name,spec in frozen['files'].items():
   b=(SNAPSHOT/name).read_bytes()
   assert len(b)==spec['bytes'] and hashlib.sha256(b).hexdigest()==spec['sha256'],name
  sys.path.insert(0,str(SNAPSHOT))
  Q=importlib.import_module('qualify_macos')
  def no_child(*args,**kwargs):raise AssertionError('unmocked child/native action')
  Q.R.run=no_child
  W=importlib.import_module('test_controller')
  suite=unittest.defaultTestLoader.loadTestsFromModule(W)
  result=unittest.TextTestRunner(stream=err,verbosity=2).run(suite)
  for name,spec in frozen['files'].items():
   assert hashlib.sha256((SNAPSHOT/name).read_bytes()).hexdigest()==spec['sha256'],name
  report={'status':'PASS_GUARDED_WRITER_REGRESSION' if result.wasSuccessful() and not DENIED else 'FAIL','snapshot':str(SNAPSHOT),'frozen_files_verified':len(frozen['files']),'unittest_methods':result.testsRun,'failures':len(result.failures),'errors':len(result.errors),'skips':len(result.skipped),'forbidden_events':DENIED,'native_execution':'UNEXECUTED','application_child_runner_replaced':True}
  (ATTEMPT/'report.json').write_text(json.dumps(report,indent=2)+'\n')
  print(json.dumps(report,indent=2))
  if report['status']=='FAIL':raise AssertionError('guarded regression failed')
 except BaseException:traceback.print_exc();raise
