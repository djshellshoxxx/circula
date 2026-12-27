"""Independent frozen V5 source-only qualification review. Never execute targets."""
import ast
import hashlib
import importlib.util
import json
from pathlib import Path
import sys
import zlib
R=Path(__file__).resolve().parent;P=R/'profile';V4=R.parent/'circula-backup216-unknown-links-wasm-v4-20261226';O=V4/'profile/preparation-runs/002/inputs'
checks=[];attempts=[];sys.dont_write_bytecode=True
def audit(event,args):
    if event in {'os.exec','subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('independent frozen source review forbids actual exec/children')
sys.addaudithook(audit)
def ck(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def read(p):return json.loads(p.read_text())
def fp(p):return {'bytes':p.stat().st_size,'sha256':sha(p)}
def functions(p):return {n.name:ast.dump(n,include_attributes=False) for n in ast.parse(p.read_text()).body if isinstance(n,ast.FunctionDef)}
initial={str(p.relative_to(P)):sha(p) for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
freeze=read(P/'writer-freeze.json');req=read(P/'request.json');oldreq=read(O/'request.json')
ck(sha(P/'writer-freeze.json')=='0f88a64bfd292cc2c3ff7240fbdcd867f8c28e3926de5aef1bedc7dafe76bb62','exact announced writer freeze')
ck(freeze['worker_finished'] is True and freeze['status']=='FROZEN_PREPARED_NOT_OPEN_V5_TARGET_ONLY_SINGLETHREAD_LAUNCHER','writer finished with prepared-only source freeze')
ck(sha(P/'request.json')==sha(P/'prepared-request.json')==freeze['prepared_request_sha256']=='158a6a301d904d03ea7fff0d20ebb649985fb9f349286289cb8e64a51332254d','exact immutable prepared request bytes')
for name,key in [('qualify.py','controller_sha256'),('target_exec.py','launcher_sha256'),('workflow.yml','workflow_sha256'),('runtime.py','runtime_sha256'),('extraction-proof.json','extraction_proof_sha256')]:ck(sha(P/name)==freeze[key],'exact frozen '+name)
ck(req['status']=='PREPARED_NOT_OPEN' and req['launch_authorized'] is False and req['independent_review_sha256']=='UNREVIEWED','review does not authorize or open launch')
ck(req['input_pins']==freeze['static_input_pins'] and len(req['input_pins'])==51,'exact51 static source pins')
ck(set(req['input_pins'])-set(oldreq['input_pins'])=={'target_exec.py','run_target_launcher_regression.py','v5-target-singlethread-repair.json'} and not set(oldreq['input_pins'])-set(req['input_pins']),'only3 new V5 static inputs')
snapshot=P/freeze['preparation_snapshot']
for name,h in req['input_pins'].items():
    ck(sha(P/name)==h,'exact pinned source '+name)
    ck((P/name).read_bytes()==(snapshot/name).read_bytes(),'exact complete prepared snapshot '+name)
spec=importlib.util.spec_from_file_location('independent_v5_frozen_review',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
ck(q.validate_request(P,P/'workflow.yml',opened=False)==req,'prepared request exact source/extraction/scope/owner/workflow validator passes passively')
ck(set(q.REQUIRED_INPUTS)==set(req['input_pins']),'required static input names exactly match request')
ck(req['target_GOMAXPROCS']=='1' and req['host_GOMAXPROCS']=='2','explicit requested host2 and target1 split')
for folder in ('module','source-inputs','reference'):
    a={str(p.relative_to(P/folder)):sha(p) for p in (P/folder).rglob('*') if p.is_file()};b={str(p.relative_to(O/folder)):sha(p) for p in (O/folder).rglob('*') if p.is_file()}
    ck(set(a)==set(b),'same exact '+folder+' names')
    if folder=='module':
        ck(len(a)==11,'same11 synthetic module entries')
        ck({n for n in a if a[n]!=b[n]}=={'zz_qualification_buildinfo_test.go'},'only qualification metadata Go source changes')
        a.pop('zz_qualification_buildinfo_test.go');b.pop('zz_qualification_buildinfo_test.go')
    ck(a==b,'all original '+folder+' entries exact')
    for name,h in b.items():ck(a[name]==h,'original bytes preserved '+folder+'/'+name)
for name in ('runtime.py','native_controls.py','run_private_git_fixture.py','test_runtime.py','test_native_controls.py','preparation-correction.json','v2-controller-repair.json','v3-metadata-method-repair.json','v4-sdk-readiness-repair.json'):
    ck((P/name).read_bytes()==(O/name).read_bytes(),'original process/resource/config/SDK provenance input exact '+name)
before=functions(O/'qualify.py');after=functions(P/'qualify.py')
ck(set(before)==set(after),'no controller function additions/removals')
ck({n for n in before if before[n]!=after[n]}=={'validate_request','validate_buildinfo_payload','execute'},'only request namespace/scope, target observation schema, and launcher routing functions change')
for name in before:
    if name not in ('validate_request','validate_buildinfo_payload','execute'):ck(before[name]==after[name],'existing controller function AST exact '+name)
spec=importlib.util.spec_from_file_location('independent_v4_compare',O/'qualify.py');oldq=importlib.util.module_from_spec(spec);spec.loader.exec_module(oldq)
for name in ('PACKAGE','ROOTS','SUBS','ACTIVE_GO','ACTIVE_TEST','IGNORED','MODULE_FILES','CLASSIFICATION','SOURCE_INPUTS','REFERENCES'):ck(getattr(q,name)==getattr(oldq,name),'original selection/classification unchanged '+name)
ck(len(q.ROOTS)+len(q.SUBS)==7 and q.ROOTS[-1]=='TestQualificationEmbeddedBuildInfoWitness','exact7 unique positive test/subtest IDs; retained metadata repeats1')
ck(len(q.ACTIVE_GO+q.ACTIVE_TEST+q.IGNORED)==10,'same10 target Go source/test/ignored entries')
source=(P/'qualify.py').read_text()
for value,label in [("R.run('go','tool','-n','test2json')",'actual bounded SDK builtin formatter discovery'),("readiness_command = (str(formatter),'-p',PACKAGE+'.formatter-readiness','-t',sys.executable,'-I','-c','pass')",'native formatter functional readiness with isolated empty Python'),("validate_events(explicit_raw, (ROOTS[-1],), ())",'strict retained metadata witness and package terminals'),("validate_buildinfo_marker(explicit_raw, binding['synthetic_module_head'])",'retained metadata independent actual revision gate'),("validate_buildinfo_marker(raw, binding['synthetic_module_head'])",'implicit metadata independent actual revision gate'),("r.ENV['QUALIFICATION_EXPECTED_REVISION'] = mutant_binding['head']",'mutant revision supplied from own observed commit'),("expected_failure(test_args((ROOTS[0],)))",'mutants execute only original admission root'),("'zeroFile_mutant_executed':False",'no zeroFile mutant execution'),("'pass_ids':7",'seven positive IDs'),("'sdk_base10':tools",'SDKbase10 separated from native formatter'),("'formatter_sources':formatter_sources",'bounded SDKsource inventory separately retained')]:ck(value in source,label)
ck(source.index('validate_sdk_license(sdk)')<source.index('prepare_formatter(sdk)',source.index('def execute'))<source.index("r.run(str(sdk/'bin/gofmt')"),'license then actual formatter discovery/readiness then formatting/compile')
ck(source.index('explicit_raw = r.run(*witness_command)')<source.index('raw = r.run(*test_args(ROOTS))')<source.index('for kind,old,new,message in mutations:'),'retained WASM witness precedes positive and3 mutants')
for name in ('module-before-tests.json','module-after-explicit-witness.json','module-after-positive.json','module-after-mutants.json','module-final.json'):
    line=next(x for x in source.splitlines() if "r.save('"+name+"'" in x)
    ck("'formatter_boundary':formatter_phase_binding(sdk,formatter,formatter_manifest,formatter_sources)" in line,'formatter binary/source boundary at '+name)
ck("validate_request(INPUT,actual)" in source and "'request_sha256':digest(INPUT/'request.json')" in source,'final exact input/workflow/open request revalidation')
ck((P/'workflow.yml').read_text()==(O/'workflow.yml').read_text().replace('-wasm-v4','-wasm-v5').replace('WASM V4','WASM V5'),'workflow changes only exact V5 namespace and launch message')
state=read(P/'claim-state.json');ck(state==read(R/'claim-state-root.json'),'claim snapshot matches independently retained root state')
ck(state['status']=='active' and state['owner']==state['integration_owner']=='codex-autonomous-01a2318d-20261201' and state['workers_finished'] is False,'global/source/integration owner stays active with unfinished global work')
task=next(t for t in state['tasks'] if t.get('id')=='CORE-backup216-unknown-links-wasm-20261226')
ck(task['status']=='active_v5_target_singlethread_qualification' and task['workers_finished'] is False,'existing WASM task extends V5 without ownership takeover')
ck(req['claim']=='58ac806075d5d7c246b479d00ebbeb26dae2a40c' and req['claim_sole_parent']=='9848ecab18c71b6414b7377be4c93fb3cfbdcd77','exact V5 claim sole-parent binding')
ck((P/'claim-PROTOCOL.md').read_bytes()==(R/'claim-PROTOCOL-root.md').read_bytes(),'exact cooperative owner protocol preserved')
for token in ('SEC026','GOV021','reviewer recovery','privacy','177','15 future modules','CPS','practical mail'):
    ck(token in req['holds'] and token in (P/'README.md').read_text(),'existing held scope documented '+token)
fixture=P/'git-fixture-runs/001';git=read(fixture/'checks.json');receipts=read(fixture/'receipts.json')
ck(git['commands']==len(receipts)==8 and git['source_inventory']==q.inventory(P/'module'),'fresh8-command normal-config fixture matches11-entry V5 module')
ck(sha(fixture/'checks.json')==freeze['fresh_ordinary_git_fixture_sha256'],'fresh fixture receipt bound in freeze')
for i,row in enumerate(receipts):
    ck(row['exit']==0 and row['command'][0]=='git','fresh private Git success command '+str(i))
    for kind in ('stdout','stderr'):ck(sha(fixture/(str(i).zfill(2)+'.'+kind+'.raw'))==row[kind+'_sha256'],'complete exact private Git RAW '+str(i)+' '+kind)
rawtree=b''
for name in sorted(q.MODULE_FILES):
    raw=(P/'module'/name).read_bytes();rawtree+=b'100644 '+name.encode()+b'\0'+hashlib.sha1(b'blob '+str(len(raw)).encode()+b'\0'+raw).digest()
tree=hashlib.sha1(b'tree '+str(len(rawtree)).encode()+b'\0'+rawtree).hexdigest()
ck(tree==git['binding']['synthetic_module_tree']==freeze['module_binding']['synthetic_module_tree']=='e29994e0c8e6540b9c0b9073811f223fadcdbcd0','independent direct Git tree reconstruction exact')
head=(fixture/'04.stdout.raw').read_text().strip();ck(head==git['binding']['synthetic_module_head']==freeze['module_binding']['synthetic_module_head']=='9891b1da5e07a4571654faee8d1a25e18863aabd','independent actual observed private fixture HEAD exact')
objpath=fixture/'module/.git/objects'/head[:2]/head[2:];obj=zlib.decompress(objpath.read_bytes())
ck(hashlib.sha1(obj).hexdigest()==head and obj.startswith(b'commit ') and obj.split(b'\0',1)[1].startswith(b'tree '+tree.encode()+b'\n'),'private fixture root commit object independently verifies HEAD and tree')
ck(b'\nparent ' not in obj,'private synthetic commit has no source ancestry')
repair=read(P/'v5-target-singlethread-repair.json');failure=read(V4/'review-failure-003.json');close=read(V4/'review-close-001.json')
ck(sha(V4/'review-failure-003.json')==repair['v4_failure_review_sha256'] and failure['check_count']==828,'authoritative V4 failed review preserved')
ck(close['check_count']==72 and close['decision']=='APPROVED_V4_FAILED_FINAL_DOC_AND_LOCAL_CLOSURE_SOURCE_ONLY','authoritative V4 failure closure preserved')
ck(sha(V4/'native-original.zip')==repair['v4_failure_zip_sha256'],'V4 failed original artifact ZIP preserved exact')
primary=read(V4/'review-wasm-fatal-primary-001.json');texts={x['value']['structuredContent']['display_title']:x['value']['structuredContent']['content'] for x in primary}
ck('return 1' in texts['os_wasm.go'] and 'throw("newosproc: not implemented")' in texts['os_wasm.go'],'exact Go1.26.12 primary wasm single CPU and unavailable newosproc explain failure')
for item in primary:ck(item['status']=='fulfilled' and '/go1.26.12/' in item['value']['structuredContent']['display_url'],'exact primary Go1.26.12 source '+item['value']['structuredContent']['display_title'])
results=('review-guarded-suite-001.json','review-oracles-001.json','review-buildinfo-oracles-001.json','review-config-policy-001.json','review-formatter-oracles-001.json','review-target-launcher-002.json')
for name in results:
    data=read(R/name);ck(data['real_child_attempts']==[],'zero actual exec/children in '+name)
    if 'controller_sha256' in data:ck(data['controller_sha256']==sha(P/'qualify.py'),'exact frozen controller oracle binding '+name)
suite=read(R/'review-guarded-suite-001.json');ck(suite['passed'] and suite['profile_unchanged'] and suite['tests']==32,'all32 independently guarded methods pass without profile changes')
delta=read(R/'review-delta-runs/001/checks.json');ck(delta['count']==46 and delta['real_child_attempts']==[],'independently relocated exact controller AST/witness delta46 checks')
ck(read(R/'review-target-launcher-001-harness-failure.json')['decision']=='REVIEW_HARNESS_FALSE_POSITIVE','review-only initial false positive preserved without source mutation')
for name,h in initial.items():ck(sha(P/name)==h,'frozen profile unchanged through review '+name)
ck(not attempts,'zero actual exec/child attempts in final source review')
reviewfiles=[p for p in R.iterdir() if p.is_file() and p.name.startswith('review-') and p.name!='review-prelaunch-002.json']
report={'decision':'APPROVED_PRELAUNCH_SOURCE_ONLY','reviewer':'/root/wasm_v5_review','classification':q.CLASSIFICATION,'prepared_request_sha256':sha(P/'prepared-request.json'),'writer_freeze_sha256':sha(P/'writer-freeze.json'),'controller_sha256':sha(P/'qualify.py'),'launcher_sha256':sha(P/'target_exec.py'),'workflow_sha256':sha(P/'workflow.yml'),'static_input_pins':req['input_pins'],'static_inputs':51,'expected_archived_input_bindings':54,'expected_positive_test_subtest_ids':7,'explicit_retained_metadata_witness_PASS_ids':1,'explicit_retained_metadata_package_PASS':1,'expected_failure_controls':3,'host_GOMAXPROCS':'2','target_GOMAXPROCS':'1','SDKbase_components':10,'resolved_native_formatter_separate':True,'fresh_ordinary_Git_commands':8,'independently_reexecuted_Git_commands':0,'synthetic_module_head':head,'synthetic_module_tree':tree,'guarded_suite_methods':suite['tests'],'independent_event_fault_checks':read(R/'review-oracles-001.json')['check_count'],'independent_metadata_checks':read(R/'review-buildinfo-oracles-001.json')['check_count'],'independent_formatter_checks':read(R/'review-formatter-oracles-001.json')['check_count'],'independent_config_checks':read(R/'review-config-policy-001.json')['check_count'],'independent_launcher_checks':read(R/'review-target-launcher-002.json')['check_count'],'independent_relocated_exact_delta_checks':delta['count'],'check_count':len(checks),'checks':checks,'real_child_attempts':attempts,'Go_Node_SDK_browser_native_wrapper_executed':False,'review_files':{p.name:fp(p) for p in sorted(reviewfiles)},'limits':['Prepared source, inert private filesystem fixtures, copied environments and guarded Python mocks only; no local Go/Node/SDK/formatter/wrapper/browser or target execution.','Exact root-only authorization changes remain status, launch_authorized and independent_review_sha256 after fresh remote guards. Review neither opens request nor publishes.','Both direct retained-WASM metadata witness and implicit GoJSON7IDs+package must actually pass Go1.26.12/jswasm/CGO0/git/independently observed revision/clean metadata and observed integer GOMAXPROCS1. The repeated witness is one unique ID.','Three separately committed mutants must cleanly fail the original admission root with all3 unchanged subtests and exact original assertions; resource/tool/panic/cleanup failures are never expected failures. No zeroFile mutant execution.','All ten original module entries, full candidate payloads, exact zeroFile body, original assertions, runtime, environment, ordinary Git config, process/resource gates, SDK readiness/source boundaries and GoBSD license stay unchanged. Only qualification metadata witness changes.','SDKbase10, native cached formatter/retained copy/bounded source map and Node boundaries remain distinct; no wholeSDK source proof follows.','V1/V2/V3/V4 failures remain preserved, failed and closed; V5 is a new targeted startup repair, not an Actions rerun or relabeling.','Source slice is not full Circula/SQLite/dependency/native unknown OS/browser/device/race/new support/source adoption/formal/protection/main qualification.','Cooperative capacity polling/POSIX process groups do not reserve resources, impose hard RSS/output caps or contain group-escaping descendants; SDK setup is outside continuous polling.','All SEC026/GOV021/reviewer recovery/privacy/177/15futuremodules/SDK-econ-gov-AG/CPS/practical mail/global ownership holds remain.']}
for name in ('review-prelaunch-002.json','prelaunch-review.json'):
    with (R/name).open('x') as f:json.dump(report,f,indent=2);f.write('\n')
print(json.dumps({'decision':report['decision'],'checks':len(checks),'review_sha256':sha(R/'prelaunch-review.json'),'archived_bindings':54}))
