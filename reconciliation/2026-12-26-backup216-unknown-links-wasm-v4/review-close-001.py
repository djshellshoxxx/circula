"""Passive V4 final failed documentation and local closure source review."""
import hashlib
import json
from pathlib import Path
import sys
R=Path(__file__).resolve().parent;checks=[];attempts=[]
def audit(event,args):
    if event in {'subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('closure source review forbids children')
sys.addaudithook(audit)
def ck(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def read(p):return json.loads(p.read_text())
def fp(p):return {'bytes':p.stat().st_size,'sha256':sha(p)}
doc=(R/'README.md').read_text();opened=read(R/'native/inputs/request.json');closed=read(R/'closed-request.json');review=read(R/'review-failure-003.json')
ck(sha(R/'review-failure-003.json')=='5b363314fda87156c69c3f89a0b352e6820429fc42f461230b87a8e08f0e13d7' and review['check_count']==828 and review['acceptance'] is False,'exact successful independent terminal failure review remains unchanged')
ck({k for k in set(opened)|set(closed) if opened.get(k)!=closed.get(k)}=={'status','launch_authorized'} and closed['status']=='CLOSED' and closed['launch_authorized'] is False,'closed request changes only status and launch authorization')
ck(sha(R/'profile/request.json')==sha(R/'native/inputs/request.json')=='eefa65bcc1c1834dd63079fa6336a5fa13e0918524575f94581657c0dd546ae2','original OPEN inputs preserved locally')
for name,h in opened['input_pins'].items():ck(sha(R/'profile'/name)==h,'all original static inputs remain immutable '+name)
old=(R/'native/inputs/actual-workflow.yml').read_text();new=(R/'closure-workflow.yml').read_text();guard="github.sha == '9848ecab18c71b6414b7377be4c93fb3cfbdcd77' && "
ck(new.replace(guard,'',1)==old and new.count(guard)==1,'closure workflow only exact original launch SHA guard added')
ck("github.event.head_commit.message == 'Qualify isolated PR216 unknown fallback JS WASM V4 20261226'" in new and "github.ref == 'refs/heads/automation/circula-coordinator'" in new,'exact launch message and coordinator ref guards preserved')
ck("github.repository == 'djshellshoxxx/circula'" in new and 'timeout-minutes: 40' in new and 'cancel-in-progress: false' in new,'repository and original workflow controls preserved')
for text,label in [('Run52071925391/job161008520734/art17961141538 attempt1 FAILED','original exact failed run metadata'),('fatal error: newosproc: not implemented','actual GoWASM runtime startup fatal'),('before any Test RUN/PASS or metadata witness','no test or metadata observation'),('not a product assertion failure or missing-stamp finding','failure classification bounded'),('GOMAXPROCS=2 causes unsupported startup','source-supported inherited startup environment cause'),('Source feasibility is not acceptance','next method remains source-only'),('24 actual receipts48 complete RAW87784B','correct actual receipts and RAW count'),('25 renderings,24 commands','traceback duplicate rendering not extra command'),('no final source/SDK/Node/WASM integrity claim','unreached final boundaries remain unclaimed'),('Two passive review harness assumptions corrected','preserved independent failed review attempts disclosed'),('Closure API zero execution is separately required, not a second qualification','post-publication closure remains separate'),('workers_finished=false/xSync unreconciled','foreign active ownership unchanged'),('801b full product source UNADOPTED','no full source adoption'),('SEC026/GOV021/reviewer recovery/audit conflict/177/fifteen future modules/SDK-econ-governance-AG/CPS/practical mail/privacy unchanged','all holds retained'),('SDK outside continuous polling','cooperative resource limits preserved')]:ck(text in doc,'final README truthful bound '+label)
ck('ff758ba97d878a70c9f0b261062d01c01adecf62f8f4910994857423510cb425' in doc and '1c424440dc16fd0d9e05ac682d175fb95943e8a4db48207e825cf75dafc417bb' in doc,'original ZIP and complete log exact commitments retained')
ck(read(R/'review-tool-pending-001.json')['session_id']==39713,'separate unrelated read-only tool-pending listing retained without termination claim')
ck(not attempts,'zero closure reviewer child attempts')
report={'decision':'APPROVED_V4_FAILED_FINAL_DOC_AND_LOCAL_CLOSURE_SOURCE_ONLY','reviewer':'/root/wasm_v4_independent','worker_finished':True,'check_count':len(checks),'files':{name:fp(R/name) for name in ('README.md','closed-request.json','closure-workflow.yml','review-failure-003.json','review-close-001.py')},'original_launch':'9848ecab18c71b6414b7377be4c93fb3cfbdcd77','original_run':52071925391,'original_job':161008520734,'original_artifact':17961141538,'V4_acceptance':False,'root_sole_publisher':True,'real_child_attempts':attempts,'unrelated_readonly_listing_tool_session':{'id':39713,'last_observed':'pending, no termination claimed; original read-only command and authorization retained in review-tool-pending-001.json'},'limits':['Local final documentation and closure source only. Root must publish by fresh exact-parent guarded fast-forward and independently verify closure API zero execution afterward.','V4 remains failed with no test identity or metadata acceptance. No V5 preparation/execution approval, source/global integration transfer, product source or policy hold change.','Reviewer V4 work is finished; all originals and unique passive review attempts remain preserved.']}
with (R/'review-close-001.json').open('x') as f:json.dump(report,f,indent=2);f.write('\n')
print(json.dumps({'decision':report['decision'],'check_count':len(checks),'sha256':sha(R/'review-close-001.json'),'worker_finished':True}))
