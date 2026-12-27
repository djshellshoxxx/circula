"""Independent frozen V2 minimal controller repair/source binding review."""
import ast
import copy
import hashlib
import importlib.util
import json
from pathlib import Path
import sys
R=Path(__file__).resolve().parent;P=R/'profile';V1=R.parent/'circula-backup216-unknown-links-wasm-20261226';OLD=V1/'profile/preparation-runs/005/inputs';checks=[];attempts=[]
sys.dont_write_bytecode=True
def audit(event,args):
    if event in {'subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('final V2 source review forbids children')
sys.addaudithook(audit)
def ck(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def read(p):return json.loads(p.read_text())
def fp(p):return {'bytes':p.stat().st_size,'sha256':sha(p)}
initial={str(p.relative_to(P)):sha(p) for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
freeze=read(P/'writer-freeze.json');request=read(P/'request.json');prior=read(V1/'prelaunch-review.json')
ck(freeze['status']=='FROZEN_PREPARED_NOT_OPEN_V2_CONTROLLER_ADMISSION_REPAIR_ONLY' and freeze['worker_finished'] is True,'V2 writer frozen as distinct prepared controller repair')
ck(sha(P/'request.json')==sha(P/'prepared-request.json')==freeze['prepared_request_sha256']=='f0fe9eb6e16e669805a1529b3875f998f787a49e7ce7b2219640a771be24c80b','exact frozen V2 prepared request')
ck(request['status']=='PREPARED_NOT_OPEN' and request['launch_authorized'] is False,'V2 has no launch authorization')
ck(sha(P/'qualify.py')==freeze['controller_sha256']=='708d8fa5b35bc6af66fe70fbfa48b0bf35eb18ca241e9420cc57cce7b1ba47b4','exact V2 frozen controller hash')
ck(request['input_pins']==freeze['static_input_pins'] and len(request['input_pins'])==43,'exact43 frozen V2 static inputs')
for name,h in request['input_pins'].items():
    ck(sha(P/name)==h,'V2 exact input pin '+name)
    ck((P/freeze['preparation_snapshot']/name).read_bytes()==(P/name).read_bytes(),'V2 complete preparation source snapshot '+name)
ck(sha(V1/'prelaunch-review.json')=='0efb4a8f24e1e6ba2d639441ef4dc424b998bd6d05f09b2e6a4692fe606b1fa0','preserved full source690-check review exact')
ck(sha(V1/'review-failure-001.json')=='2ad33bc913b059bb2dfc8fd0a13ae6278e65d137111a0d08a26c89ed7e872611','preserved independent V1 failed original artifact review exact')
oldpins=prior['static_input_pins'];newpins=request['input_pins'];extras={'run_admission_regression.py','run_delta_checks.py','v2-controller-repair.json','fixture-reuse-proof.json'}
ck(set(newpins)-set(oldpins)==extras and not set(oldpins)-set(newpins),'V2 adds exactly four regression/repair/reuse input bindings')
changed={n for n in oldpins if oldpins[n]!=newpins[n]}
ck(changed=={'README.md','claim-state.json','prepare_profile.py','qualify.py','test_profile.py','workflow.yml'},'existing input changes limited to namespace/claim/controller repair/documentation and source test reference')
for name in set(oldpins)-changed:ck(newpins[name]==oldpins[name] and (P/name).read_bytes()==(OLD/name).read_bytes(),'V1 approved source/runtime/fixture/environment input retained '+name)
spec=importlib.util.spec_from_file_location('independent_frozen_v2',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
ck(q.validate_request(P,P/'workflow.yml',opened=False)==request,'V2 prepared request source validation passes passively')
ck(set(q.REQUIRED_INPUTS)==set(newpins),'V2 required inputs have exact static coverage')
mapping={'backup216-unknown-links-wasm-v2':'backup216-unknown-links-wasm','Qualify isolated PR216 unknown fallback JS WASM V2 20261226':'Qualify isolated PR216 unknown fallback JS WASM 20261226','9d444871717588cc268c06bfee6bad2fc662f141':'3a249c13fb611a5762d81bf00dd7e69ae3400db7','198fed085e1b348ddb2c70d19a80b63f66e8813e':'960d0549cfc13576f4f35e2951b0880ffa262617','active_v2_controller_repair':'active_feasibility_and_profile_preparation'}
class Normalize(ast.NodeTransformer):
    def visit_Constant(self,node):
        if isinstance(node.value,str):
            value=node.value
            for a,b in mapping.items():value=value.replace(a,b)
            node=copy.copy(node);node.value=value
        return node
tree=Normalize().visit(ast.parse((P/'qualify.py').read_text()));oldtree=ast.parse((OLD/'qualify.py').read_text())
admission=next(n for n in tree.body if isinstance(n,ast.FunctionDef) and n.name=='workflow_admission');mkdir=ast.parse('out.mkdir(parents=True, exist_ok=True, mode=0o700)').body[0];indices=[i for i,n in enumerate(admission.body) if ast.dump(n)==ast.dump(mkdir)]
ck(len(indices)==1,'one exact mkdir with parents/exist_ok/private0700')
i=indices[0];ck(ast.dump(admission.body[i+1])==ast.dump(ast.parse('current = runtime.sample_capacity(out)').body[0]),'mkdir immediately precedes capacity call')
ck(any(isinstance(n,ast.Assign) and any(isinstance(t,ast.Name) and t.id=='request' for t in n.targets) for n in admission.body[:i]),'request validation precedes mkdir side effect')
admission.body.pop(i);removed=[]
for node in tree.body:
    if isinstance(node,ast.Assign) and any(isinstance(t,ast.Name) and t.id=='REQUIRED_INPUTS' for t in node.targets):
        for child in ast.walk(node.value):
            if isinstance(child,ast.Tuple):
                removed.extend(n.value for n in child.elts if isinstance(n,ast.Constant) and n.value in extras)
                child.elts=[n for n in child.elts if not isinstance(n,ast.Constant) or n.value not in extras]
ck(set(removed)==extras and len(removed)==4,'only four new regression input constants removed for comparison')
ck(ast.dump(tree)==ast.dump(oldtree),'entire V2 controller AST equals V1 after exact namespace/claim/status substitutions and one mkdir removal')
def normalized(text):
    for a,b in mapping.items():text=text.replace(a,b)
    return text
ck(normalized((P/'workflow.yml').read_text())==(OLD/'workflow.yml').read_text(),'entire workflow differs only exact V2 namespace/message')
ck(ast.dump(ast.parse(normalized((P/'prepare_profile.py').read_text())))==ast.dump(ast.parse((OLD/'prepare_profile.py').read_text())),'preparation source only changes current claim identities')
for folder in ('module','source-inputs','reference'):
    files={str(p.relative_to(P/folder)):sha(p) for p in (P/folder).rglob('*') if p.is_file()};oldfiles={str(p.relative_to(OLD/folder)):sha(p) for p in (OLD/folder).rglob('*') if p.is_file()}
    ck(files==oldfiles,'all '+folder+' bytes/inventory exact V1 approved source')
ck(len(q.MODULE_FILES)==10 and sum(n.endswith('.go') for n in q.MODULE_FILES)==9 and len(q.ROOTS)+len(q.SUBS)==6,'same stdlib module9Go/6positive test-subtest identities')
state=read(P/'claim-state.json');task=next(t for t in state['tasks'] if t['id']=='CORE-backup216-unknown-links-wasm-20261226')
ck(task['status']=='active_v2_controller_repair' and task['owner']=='circula-unknown-links-wasm-root-20261226' and task['workers_finished'] is False,'root owns active bounded V2 repair task')
ck(state['status']=='active' and state['owner']==state['integration_owner']=='codex-autonomous-01a2318d-20261201' and state['workers_finished'] is False,'global owner remains active and unreleased')
live=read(R/'review-live-claim-001.json');live_state=json.loads(live[1]['value']['structuredContent']['content']);ck(state==live_state,'profile claim snapshot agrees independently observed live extension state')
ck(request['claim']=='9d444871717588cc268c06bfee6bad2fc662f141' and request['claim_sole_parent']=='198fed085e1b348ddb2c70d19a80b63f66e8813e','V2 latest closure-extension claim and sole parent pinned')
reuse=read(P/'fixture-reuse-proof.json');origin=V1/'profile/git-fixture-runs/002'
ck(reuse['status']=='REUSED_VALID_V1_NORMAL_CONFIG_FIXTURE_NOT_NEW_EXECUTION' and reuse['new_Git_execution'] is False,'fixture002 reuse explicitly historical, no new Git acceptance claim')
ck(reuse['source_inventory']==q.inventory(P/'module')==read(origin/'checks.json')['source_inventory'],'same exact module inventory for valid normal-config fixture reuse')
for name,h in reuse['archive_sha256'].items():ck(sha(P/'reused-v1-git-fixture002'/name)==sha(origin/name)==h,'reused exact original fixture metadata/RAW '+name)
reg=read(R/'review-admission-regression-002.json');suite=read(R/'review-guarded-suite-001.json');oracle=read(R/'review-oracles-001.json');config=read(R/'review-config-policy-001.json')
ck(reg['check_count']==11 and reg['real_child_attempts']==[] and reg['controller_sha256']==sha(P/'qualify.py'),'independent11 real-filesystem/order regression checks pass with explicit synthetic admitted values')
ck(suite['passed'] and suite['tests']==28 and suite['profile_unchanged'] and suite['real_child_attempts']==[],'independent28 guarded source/process/resource methods pass')
ck(oracle['check_count']==42 and oracle['controller_sha256']==sha(P/'qualify.py') and oracle['real_child_attempts']==[],'independent42 strict positive/fault JSON and clean-failure models pass')
ck(config['check_count']==96 and config['real_child_attempts']==[] and not config['config_contents_read_or_printed'],'independent96 ordinary Git configuration checks pass without config reads')
for field,count in [('filesystem_regression',10),('minimal_AST_delta_proof',35)]:
    report=read(P/freeze[field]);ck(report.get('count')==count and all(c['ok'] for c in report['checks']),'writer preserved '+field+' '+str(count)+' checks pass')
for name,h in initial.items():ck(sha(P/name)==h,'V2 profile remains unchanged during independent review '+name)
ck(not attempts,'zero real children attempted in final V2 source review')
report={'decision':'APPROVED_PRELAUNCH_SOURCE_ONLY','reviewer':'/root/wasm_independent_review','classification':q.CLASSIFICATION,'prepared_request_sha256':sha(P/'prepared-request.json'),'controller_sha256':sha(P/'qualify.py'),'workflow_sha256':sha(P/'workflow.yml'),'static_input_pins':request['input_pins'],'static_inputs':43,'expected_archived_input_bindings':46,'source_candidate_tree':'801bffd8d25ba35a7e30454c21bdae743f8e6476','source_candidate_paths':2714,'module_go_files':9,'expected_positive_test_subtest_ids':6,'expected_positive_package_pass':1,'expected_failure_controls':3,'guarded_suite_methods':28,'additional_independent_oracle_checks':42,'additional_config_policy_checks':96,'independent_real_filesystem_checks':11,'writer_filesystem_checks':10,'writer_minimal_AST_checks':35,'check_count':len(checks),'checks':checks,'real_child_attempts':attempts,'Go_Node_SDK_browser_native_wrapper_executed':False,'prior_V1_failure_review_sha256':sha(V1/'review-failure-001.json'),'reused_normal_config_private_Git_fixture':'V1 fixture002; exact unchanged module/env/script; no new execution','review_files':{name:fp(R/name) for name in ('review-live-claim-001.json','review-oracles-001.py','review-oracles-001.json','review-config-policy-001.py','review-config-policy-001.json','review-guarded-suite-001.py','review-guarded-suite-001.json','review-guarded-suite-001.stdout.raw','review-guarded-suite-001.stderr.raw','review-admission-regression-001.py','review-admission-regression-001.stdout.raw','review-admission-regression-001.stderr.raw','review-admission-regression-002.py','review-admission-regression-002.json','review-admission-regression-002.stdout.raw','review-admission-regression-002.stderr.raw','review-prelaunch-001.py')},'limits':['Source/guarded Python/real private filesystem ordering review only, no Go/Node/SDK/target/native runtime executed.','First independent private regression reached unchanged local capacity threshold and was preserved; second fixture records real filesystem/proc observations but uses explicitly synthetic request/admitted values to isolate ordering. No production threshold or assertion waiver.','V1 original failed attempt and closed profile remain immutable; V2 is a distinct one-line controller repair plus namespace/claim bindings, not an unchanged rerun.','Target JS/WASM slice does not qualify native unknown OS/device/browser/full Circula/dependency portability/race/new OS support/formal/protection/main/source adoption.','Filesystem witness observes prerequisites plus unchanged original preservation assertions; no branch instrumentation, mutation race or whole-caller proof.','Synthetic module Git stamps/ancestry remain separate from full source801b provenance; retained explicit-c WASM and later implicit test binary byte identity is not claimed.','Original cooperative capacity/process group bounds remain; no resource reservation/hard RSS or output cap/group-escaping descendant containment.','Root alone may bind this review and open exact three-field authorization delta after fresh ownership/head/main/capacity guards; all SEC026/GOV021/reviewer recovery/privacy/177/15futuremodules/CPS/practical mail/global integration holds persist.']}
for filename in ('review-prelaunch-001.json','prelaunch-review.json'):
    with (R/filename).open('x') as out:json.dump(report,out,indent=2);out.write('\n')
print(json.dumps({'decision':report['decision'],'check_count':len(checks),'prelaunch_review_sha256':sha(R/'prelaunch-review.json'),'archived_input_bindings':46}))
