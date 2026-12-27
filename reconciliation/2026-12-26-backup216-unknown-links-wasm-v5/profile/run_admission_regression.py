"""Real private filesystem capacity helper regression; zero child execution."""
import ast
import importlib.util
import json
import os
from pathlib import Path
import sys
from unittest import mock
P=Path(__file__).resolve().parent
OUT=P/'admission-regression-runs';OUT.mkdir(exist_ok=True)
n=1
while (OUT/('%03d'%n)).exists():n+=1
OUT=OUT/('%03d'%n);OUT.mkdir(mode=0o700)
attempts=[]
def audit(event,args):
    if event in {'os.exec','subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('child forbidden in filesystem regression: '+event)
sys.addaudithook(audit)
spec=importlib.util.spec_from_file_location('v2_admission',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
runtime=q.load_runtime()
checks=[]
def require(value,label):
    checks.append({'check':label,'ok':bool(value)})
    if not value:raise RuntimeError(label)
missing=OUT/'helper-missing'
require(not missing.exists(),'helper precondition output absent')
try:runtime.sample_capacity(missing)
except RuntimeError as exc:missing_error=repr(exc)
else:raise RuntimeError('unchanged helper unexpectedly accepted missing output')
observations=[json.loads(x) for x in (missing/'capacity-observations.jsonl').read_text().splitlines()]
require(len(observations)==1 and observations[0]['memory'] is not None and observations[0]['disk'] is None and 'FileNotFoundError' in observations[0]['error'],'missing directory rejects despite valid MemAvailable; not resource shortage')
created=OUT/'helper-created';created.mkdir(mode=0o700)
capacity=runtime.sample_capacity(created)
require(capacity['disk']>0 and capacity['memory']>0,'created directory permits real disk_usage and MemAvailable sampling')
prepared=OUT/'prepared-must-stay-absent'
with mock.patch.object(q,'load_runtime',side_effect=AssertionError('prepared request reached runtime')):
    try:q.workflow_admission(P,prepared,P/'workflow.yml')
    except RuntimeError as exc:require('PREPARED_NOT_OPEN' in str(exc),'prepared request blocked before admission side effects')
    else:raise RuntimeError('prepared request accepted')
require(not prepared.exists(),'prepared request creates no evidence directory')
fixed=OUT/'new-parent'/'fixed-output';calls=[]
def observed_sample(path):
    require(path.is_dir() and path.stat().st_mode&0o777==0o700,'V2 creates private0700 output before capacity call')
    actual=runtime.sample_capacity(path);calls.append(actual)
    # Synthetic admitted values isolate order, leaving production thresholds unchanged.
    return {'disk':1<<30,'memory':7<<29}
with mock.patch.object(q,'validate_request',return_value={'synthetic_admission_regression':True}),mock.patch.object(q,'load_runtime',return_value=type('Capacity',(),{'sample_capacity':staticmethod(observed_sample)})()):
    q.workflow_admission(P,fixed,P/'workflow.yml')
require(len(calls)==1 and (fixed/'workflow-admission.json').is_file(),'one real capacity helper reached after mkdir; admission receipt retained')
obstruction=OUT/'regular-file-obstruction';obstruction.write_bytes(b'private obstruction')
with mock.patch.object(q,'validate_request',return_value={}),mock.patch.object(q,'load_runtime') as loader:
    try:q.workflow_admission(P,obstruction,P/'workflow.yml')
    except FileExistsError:pass
    else:raise RuntimeError('regular file obstruction accepted')
    require(not loader.return_value.sample_capacity.called,'obstruction fails before capacity helper')
require(obstruction.read_bytes()==b'private obstruction','obstruction bytes untouched')
require(attempts==[],'zero actual child attempts')
report={'status':'PASS_V2_REAL_PRIVATE_FILESYSTEM_ADMISSION_REGRESSION','checks':checks,'count':len(checks),'missing_error':missing_error,'created_capacity':capacity,'fixed_order_actual_capacity':calls,'real_process_attempts':attempts,'Go_Node_native_browser_wrapper_executed':False,'scope':'private filesystem helper/order only; synthetic reviewed-request return and admitted threshold values in order fixture; production predicates and thresholds unchanged'}
for name in ('checks.json','stdout.raw'):(OUT/name).write_text(json.dumps(report,sort_keys=True,indent=2)+'\n')
(OUT/'stderr.raw').write_bytes(b'')
print(json.dumps({'run':str(OUT),'status':report['status'],'checks':len(checks),'children':len(attempts)}))
