"""Unique immutable RAW snapshots, stdlib mocks only, actual child audit guard."""
import contextlib
import importlib.util
import json
from pathlib import Path
import sys
import shutil
import hashlib
import unittest
P=Path(__file__).resolve().parent
run=P/'mock-runs'
run.mkdir(exist_ok=True)
number=1
while (run/('%03d'%number)).exists():number+=1
run=run/('%03d'%number);run.mkdir()
request=json.loads((P/'request.json').read_text())
for name in ('request.json',)+tuple(request['required_inputs']):
    target=run/'inputs'/name;target.parent.mkdir(parents=True,exist_ok=True);shutil.copyfile(P/name,target)
attempts=[]
def audit(event,args):
    if event in {'os.exec','subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('real child forbidden in mocks: '+event)
sys.addaudithook(audit)
for name in ('test_profile','test_runtime','test_native_controls'):
    spec=importlib.util.spec_from_file_location(name,P/(name+'.py'));m=importlib.util.module_from_spec(spec);sys.modules[name]=m;spec.loader.exec_module(m)
suite=unittest.defaultTestLoader.loadTestsFromNames(['test_profile','test_native_controls'])
# Keep inherited runtime resource/group tests; source/native product oracles are not applicable to this slice.
import test_runtime
runtime_names=('test_memavailable_estimate_and_bounded_read','test_meminfo_parse_rejects_malformed_controls','test_meminfo_read_error_preserves_observation',
 'test_linux_capacity_rejects_wrong_arch_before_read','test_low_capacity_child_abort_precedes_popen','test_fast_child_final_output_budget_rejected',
 'test_control_exception_requires_exact_pinned_command','test_reap_then_absent_group_skips_unnecessary_sigkill','test_remaining_group_requires_sigkill_after_reap_probe',
 'test_group_drains_during_grace_without_sigkill','test_group_drain_timeout_is_bounded_and_fails_closed','test_permission_error_at_each_cleanup_stage_remains_failure')
classes=[v for v in vars(test_runtime).values() if isinstance(v,type) and issubclass(v,unittest.TestCase)]
for name in runtime_names:
    cls=next(c for c in classes if hasattr(c,name));suite.addTest(cls(name))
with (run/'stderr.raw').open('w') as err, (run/'stdout.raw').open('w') as out:
    with contextlib.redirect_stdout(out):
        result=unittest.TextTestRunner(stream=err,verbosity=2).run(suite)
report={'scope':'stdlib source/request/strict JSON/resource/group mocks only','tests':result.testsRun,'errors':len(result.errors),'failures':len(result.failures),
 'skips':len(result.skipped),'real_process_attempts':attempts,'Go_Node_native_browser_wrapper_executed':False,'input_sha256':{n:hashlib.sha256((P/n).read_bytes()).hexdigest() for n in ('request.json',)+tuple(request['required_inputs'])}}
(run/'checks.json').write_text(json.dumps(report,indent=2)+'\n')
with (run/'stdout.raw').open('a') as stream:stream.write(json.dumps(report,indent=2)+'\n')
print(json.dumps({'run':str(run),'report':report}))
raise SystemExit(0 if result.wasSuccessful() and not attempts else 1)
