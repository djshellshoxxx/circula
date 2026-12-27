"""Preserve exact guarded synthetic preparation attempts; no original acceptance."""
import guard
import contextlib,json,os,sys,unittest
from pathlib import Path
from source_helpers import sha
root=Path(__file__).resolve().parent;name=sys.argv[1]
if not name.isalnum():raise ValueError('fresh alphanumeric attempt')
os.umask(0o077);folder=root/'preparation-attempts'/name;folder.mkdir(parents=True,exist_ok=False);inputs=folder/'inputs';inputs.mkdir();bindings={}
for p in list(root.glob('*.py'))+[root/'frozen-contract.json']:
    raw=p.read_bytes();(inputs/p.name).write_bytes(raw);bindings[p.name]=sha(raw)
frozen=json.loads((root/'frozen-contract.json').read_bytes());writer=root.parent/'writer'
before={n:sha((writer/n).read_bytes()) for n in frozen['pins']}
if before!=frozen['pins']:raise ValueError('writer freeze drift')
raw=(writer/'admission-contract.json').read_bytes();(inputs/'product-contract.json').write_bytes(raw);bindings['product-contract.json']=sha(raw)
os.environ['MAC_REVIEW_CONTRACT']=str(inputs/'product-contract.json');os.environ['MAC_REVIEW_TEMP']=str(folder)
with (folder/'stdout.raw').open('x') as out,(folder/'stderr.raw').open('x') as err,contextlib.redirect_stdout(out),contextlib.redirect_stderr(err):
    result=unittest.TextTestRunner(stream=err,verbosity=2).run(unittest.defaultTestLoader.discover(str(root),pattern='test_verifier.py'))
after={n:sha((writer/n).read_bytes()) for n in frozen['pins']}
report=dict(status='PASS' if result.wasSuccessful() and not guard.denied and after==before else 'FAIL',unittest_methods=result.testsRun,errors=len(result.errors),failures=len(result.failures),skips=len(result.skipped),forbidden_actions=guard.denied,writer_pins_unchanged=before==after,input_sha256=bindings,native_evidence_verified=False,native_code_executed=False,synthetic_only=True)
(folder/'report.json').write_text(json.dumps(report,indent=2,sort_keys=True)+'\n');print(json.dumps(report,sort_keys=True));raise SystemExit(0 if report['status']=='PASS' else 1)
