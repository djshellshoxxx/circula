"""Independent V2 real-filesystem admission regression; no child processes."""
import hashlib
import importlib.util
import json
from pathlib import Path
import stat
import sys
from unittest import mock
R=Path(__file__).resolve().parent;P=R/'profile';OUT=R/'review-admission-regression-002';OUT.mkdir(mode=0o700)
sys.dont_write_bytecode=True;attempts=[];checks=[]
def audit(event,args):
    if event in {'subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('independent regression forbids children')
sys.addaudithook(audit)
def ck(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
def load(name,path):
    spec=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m
q=load('independent_v2_admission',P/'qualify.py');runtime=load('independent_v2_capacity',P/'runtime.py')
missing=OUT/'missing-helper-path'
try:runtime.sample_capacity(missing)
except RuntimeError as e:ck(str(e)=='native Linux capacity observation failed','unchanged sampler fails closed on absent disk path')
else:raise AssertionError('missing path accepted')
failed=json.loads((missing/'capacity-observations.jsonl').read_text())
ck(failed['disk'] is None and failed['error'].startswith('FileNotFoundError(') and failed['memory']['memory']>0,'unchanged missing-path reproduction records disk error with separately valid memory')
prepared_out=OUT/'prepared-must-not-exist'
with mock.patch.object(q,'load_runtime',side_effect=AssertionError('prepared request loaded runtime')):
    try:q.workflow_admission(P,prepared_out,P/'workflow.yml')
    except RuntimeError as e:ck('PREPARED_NOT_OPEN' in str(e),'real prepared request rejects before runtime and output creation')
    else:raise AssertionError('prepared request admitted')
ck(not prepared_out.exists(),'prepared admission leaves output directory absent')
fresh=OUT/'new'/'evidence';observed=[];original_sample=runtime.sample_capacity
def sample(path):
    ck(Path(path).is_dir() and stat.S_IMODE(Path(path).stat().st_mode)==0o700,'V2 creates private0700 output before real capacity sample')
    value=original_sample(path);observed.append(value);return {'disk':1<<30,'memory':7<<29,'memory_metric':'synthetic admitted values for private ordering fixture only'}
with mock.patch.object(q,'validate_request',return_value={'private_fixture':'validated synthetic request'}),mock.patch.object(q,'load_runtime',return_value=runtime),mock.patch.object(runtime,'sample_capacity',side_effect=sample):
    returned=q.workflow_admission(P,fresh,P/'workflow.yml')
ck(returned=={'private_fixture':'validated synthetic request'} and len(observed)==1,'V2 actual filesystem admission reaches one real valid sample')
valid=json.loads((fresh/'capacity-observations.jsonl').read_text());admitted=json.loads((fresh/'workflow-admission.json').read_text())
ck(valid['error'] is None and valid['disk']>0 and valid['memory']['memory']>0,'real local disk and memory sampled without admission threshold claims')
ck(admitted['status']=='OPEN_REQUEST_AND_CAPACITY_ADMITTED' and admitted['capacity']=={'disk':1<<30,'memory':7<<29,'memory_metric':'synthetic admitted values for private ordering fixture only'},'private ordering fixture admission record labels synthetic admitted values')
obstruction=OUT/'regular-file-obstruction';obstruction.write_text('private obstruction')
with mock.patch.object(q,'validate_request',return_value={}),mock.patch.object(q,'load_runtime',return_value=runtime),mock.patch.object(runtime,'sample_capacity',side_effect=AssertionError('obstruction reached sample')):
    try:q.workflow_admission(P,obstruction,P/'workflow.yml')
    except FileExistsError:checks.append('regular-file obstruction fails during mkdir before disk observation')
    else:raise AssertionError('obstructed path accepted')
ck(obstruction.read_text()=='private obstruction','obstruction preserved unchanged')
ck(not attempts,'zero child attempts under independent process audit guard')
report={'decision':'INDEPENDENT_V2_ADMISSION_FILESYSTEM_REGRESSION_PASS_ONLY','check_count':len(checks),'checks':checks,'real_child_attempts':attempts,'controller_sha256':hashlib.sha256((P/'qualify.py').read_bytes()).hexdigest(),'runtime_sha256':hashlib.sha256((P/'runtime.py').read_bytes()).hexdigest(),'Go_Node_SDK_browser_wrapper_native_tests_executed':False,'limits':'Only private Python files/directories and real disk/proc observations; request validation and admitted threshold values are synthetic ordering fixtures, not resource qualification or launch authorization.'}
with (R/'review-admission-regression-002.json').open('x') as out:json.dump(report,out,indent=2);out.write('\n')
print(json.dumps({'decision':report['decision'],'check_count':len(checks),'real_child_attempts':attempts}))
