"""Guarded partial observation fixtures only: never native-success evidence."""
import sys,os,json,math,unittest,contextlib,importlib.util,tempfile,hashlib
from pathlib import Path
ROOT=Path(__file__).resolve().parent
sys.path.insert(0,str(ROOT.parent/'snapshot/native-review'))
import guard
selected=Path(sys.argv[1]);attempt=Path(sys.argv[2]);attempt.mkdir(exist_ok=False)
spec=importlib.util.spec_from_file_location('audited_verifier',selected);module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
class DurationChecks(unittest.TestCase):
 def check(self,value,missing=False):
  with tempfile.TemporaryDirectory(dir=attempt) as p:
   root=Path(p);(root/'observations').mkdir()
   raw=b'Mach Virtual Memory Statistics: (page size of 4096 bytes)\nPages free: 10.\nPages inactive: 20.\n'
   streams={}
   for s,b in [('stdout',raw),('stderr',b'')]:
    n='observations/000000.'+s+'.raw';(root/n).write_bytes(b);streams[s]=dict(file=n,bytes=len(b),sha256=module.sha(b))
   row=dict(observation_index=0,command=['/usr/bin/vm_stat'],classification='capacity_observation_child_NOT_product_test',exit=0,error=None,seconds=value,capacity=dict(module.parse_vm_stat(raw),disk=1<<40),**streams)
   if missing:del row['seconds']
   (root/'capacity-observations.jsonl').write_text(json.dumps(row)+'\n');(root/'result.json').write_text('{"capacity_observation_children":1}')
   v=module.Verifier(root,{},b'{}',{},[{}]*5,root/'missing.zip',root/'missing.log')
   return v.observations()
 def test_finite_nonnegative_including_postcapture_latency(self):
  for seconds in (0,0.01,2.5,900):self.assertEqual(self.check(seconds)['product_tests'],0)
 def test_nonfinite_rejected(self):
  for seconds in (float('nan'),float('inf'),float('-inf')):
   with self.subTest(value=str(seconds)),self.assertRaises(ValueError):self.check(seconds)
 def test_negative_rejected(self):
  with self.assertRaises(ValueError):self.check(-0.01)
 def test_booleans_rejected(self):
  for seconds in (True,False):
   with self.subTest(value=seconds),self.assertRaises(ValueError):self.check(seconds)
 def test_nonnumeric_rejected(self):
  for seconds in ('0.01',None,[],{}):
   with self.subTest(value=str(seconds)),self.assertRaises(ValueError):self.check(seconds)
 def test_missing_rejected(self):
  with self.assertRaises(ValueError):self.check(None,missing=True)
 def test_contract_still_unbound_and_no_native_imports(self):
  c=json.loads((ROOT.parent/'snapshot/native-review/frozen-contract.json').read_bytes())
  self.assertTrue(c['qualification_requires_authoritative_bindings'])
  for key in ('target_original_run','target_original_job','target_launch_head','target_OPEN_request_sha256','independent_prelaunch_review_sha256'):self.assertIsNone(c[key])
  self.assertFalse(any(n in sys.modules for n in ('runtime','qualify_macos','native_controls','formatter_fixture','macho_buildinfo')))
  self.assertEqual(guard.denied,[])
for name,path in {'check_duration.py':Path(__file__),'selected-verifier.py':selected,'guard.py':ROOT.parent/'snapshot/native-review/guard.py'}.items():(attempt/name).write_bytes(path.read_bytes())
with (attempt/'stdout.raw').open('x') as out,(attempt/'stderr.raw').open('x') as err,contextlib.redirect_stdout(out),contextlib.redirect_stderr(err):
 result=unittest.TextTestRunner(stream=err,verbosity=2).run(unittest.defaultTestLoader.loadTestsFromTestCase(DurationChecks))
report=dict(status='PASS' if result.wasSuccessful() and not guard.denied else 'FAIL',methods=result.testsRun,errors=len(result.errors),failures=len(result.failures),skips=len(result.skipped),forbidden_actions=guard.denied,partial_synthetic_only=True,native_evidence_verified=False,native_success_artifact_created=False,source_sha256=hashlib.sha256(selected.read_bytes()).hexdigest())
(attempt/'report.json').write_text(json.dumps(report,indent=2)+'\n')
print(json.dumps(report));raise SystemExit(0 if report['status']=='PASS' else 1)
