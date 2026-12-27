"""Independent frozen V3 runtime metadata method source review, zero children."""
import ast
import hashlib
import importlib.util
import json
from pathlib import Path
import sys
R=Path(__file__).resolve().parent;P=R/'profile';V2=R.parent/'circula-backup216-unknown-links-wasm-v2-20261226';OLD=V2/'profile/preparation-runs/001/inputs';checks=[];attempts=[];sys.dont_write_bytecode=True
def audit(event,args):
    if event in {'subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('V3 source review forbids real children')
sys.addaudithook(audit)
def ck(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def read(p):return json.loads(p.read_text())
def fp(p):return {'bytes':p.stat().st_size,'sha256':sha(p)}
def funcs(path):return {n.name:ast.dump(n,include_attributes=False) for n in ast.parse(path.read_text()).body if isinstance(n,ast.FunctionDef)}
initial={str(p.relative_to(P)):sha(p) for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
freeze=read(P/'writer-freeze.json');req=read(P/'request.json');oldreq=read(OLD/'request.json')
ck(freeze['status']=='FROZEN_PREPARED_NOT_OPEN_V3_RUNTIME_BUILDINFO_METHOD_ONLY' and freeze['worker_finished'] is True,'V3 distinct method freeze prepared only')
ck(sha(P/'request.json')==sha(P/'prepared-request.json')==freeze['prepared_request_sha256']=='6973e4194a3c52e50a7e39f12e24de164d929772076d22e57f6ce939c8bf5639','V3 exact frozen prepared request')
ck(req['status']=='PREPARED_NOT_OPEN' and req['launch_authorized'] is False,'no V3 target launch authorized by source preparation')
ck(sha(P/'qualify.py')==freeze['controller_sha256']=='cb829fa3280571997a83fdb3bf31d69f7ab5cdb53a15820a156bfa9c562ee776','V3 frozen controller exact')
ck(req['input_pins']==freeze['static_input_pins'] and len(req['input_pins'])==44,'V3 exact44 static inputs')
for name,h in req['input_pins'].items():ck(sha(P/name)==h and (P/freeze['preparation_snapshot']/name).read_bytes()==(P/name).read_bytes(),'V3 input and complete snapshot exact '+name)
spec=importlib.util.spec_from_file_location('independent_v3_frozen',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
ck(q.validate_request(P,P/'workflow.yml',opened=False)==req and set(q.REQUIRED_INPUTS)==set(req['input_pins']),'prepared request validates exact inputs/extraction/claim passively')
ck(set(req['input_pins'])-set(oldreq['input_pins'])=={'module/zz_qualification_buildinfo_test.go','v3-metadata-method-repair.json'} and set(oldreq['input_pins'])-set(req['input_pins'])=={'fixture-reuse-proof.json'},'only additive witness/method receipt and removed obsolete fixture-reuse input')
oldmodule={str(p.relative_to(OLD/'module')):p.read_bytes() for p in (OLD/'module').iterdir() if p.is_file()};newmodule={str(p.relative_to(P/'module')):p.read_bytes() for p in (P/'module').iterdir() if p.is_file()}
ck(set(newmodule)-set(oldmodule)=={'zz_qualification_buildinfo_test.go'} and len(newmodule)==11,'exact one additive qualification Go file, eleven module entries')
for name,raw in oldmodule.items():ck(newmodule[name]==raw,'all original ten module entries unchanged '+name)
for folder in ('source-inputs','reference'):
    ck({str(p.relative_to(P/folder)):sha(p) for p in (P/folder).rglob('*') if p.is_file()}=={str(p.relative_to(OLD/folder)):sha(p) for p in (OLD/folder).rglob('*') if p.is_file()},'all exact original '+folder+' bytes unchanged')
for name in ('runtime.py','native_controls.py','run_private_git_fixture.py','test_runtime.py','test_native_controls.py'):ck((P/name).read_bytes()==(OLD/name).read_bytes(),'original process/resource/ordinary-Git files unchanged '+name)
before,after=funcs(OLD/'qualify.py'),funcs(P/'qualify.py');ck(set(after)-set(before)=={'validate_buildinfo_payload','validate_buildinfo_marker'} and not set(before)-set(after),'only two new strict metadata validator functions')
changed={name for name in before if before[name]!=after[name]};ck(changed=={'validate_request','execute'},'only request namespace/claim and metadata execution existing functions changed')
for name in set(before)-changed:ck(before[name]==after[name],'existing controller function AST exact '+name)
oldglobals={n.targets[0].id:ast.literal_eval(n.value) for n in ast.parse((OLD/'qualify.py').read_text()).body if isinstance(n,ast.Assign) and len(n.targets)==1 and isinstance(n.targets[0],ast.Name) and n.targets[0].id in {'ROOTS','ACTIVE_GO','ACTIVE_TEST','IGNORED'}}
ck(q.ROOTS[:-1]==oldglobals['ROOTS'] and q.ROOTS[-1]=='TestQualificationEmbeddedBuildInfoWitness' and len(q.ROOTS)+len(q.SUBS)==7,'all original6 PASS identities unchanged plus one metadata witness')
ck(q.ACTIVE_GO==oldglobals['ACTIVE_GO'] and q.IGNORED==oldglobals['IGNORED'] and q.ACTIVE_TEST==oldglobals['ACTIVE_TEST']+('zz_qualification_buildinfo_test.go',),'GoList changes only additive qualification test file')
proof=read(P/'extraction-proof.json');oldproof=read(OLD/'extraction-proof.json')
for key in set(proof)-{'module_inputs'}:ck(proof[key]==oldproof[key],'source extraction/provenance proof unchanged '+key)
ck({k:v for k,v in proof['module_inputs'].items() if k!='zz_qualification_buildinfo_test.go'}==oldproof['module_inputs'],'all prior extracted/source module fingerprints unchanged')
source=(P/'qualify.py').read_text();witness=(P/'module/zz_qualification_buildinfo_test.go').read_text()
for label,text in {'unsupported reader removed':"r.run('go','version','-m'",'no stamping disable':'-buildvcs=false'}.items():ck(text not in source,label)
for label,text in {'independent original HEAD ENV':"r.ENV['QUALIFICATION_EXPECTED_REVISION'] = binding['synthetic_module_head']",'independent mutant HEAD ENV':"r.ENV['QUALIFICATION_EXPECTED_REVISION'] = mutant_binding['head']",'SDKtest2json hashed':"('compile','link','asm','cgo','test2json')",'explicit command exact':"('go','tool','test2json','-p',PACKAGE,'-t',wrapper,str(artifact),'-test.v=test2json','-test.run=^TestQualificationEmbeddedBuildInfoWitness$','-test.timeout=2m')",'explicit strict terminal oracle':"validate_events(explicit_raw, (ROOTS[-1],), ())",'explicit strict metadata oracle':"validate_buildinfo_marker(explicit_raw, binding['synthetic_module_head'])",'positive strict metadata oracle':"validate_buildinfo_marker(raw, binding['synthetic_module_head'])",'retained artifact final hash':"'retained explicit WASM changed at final boundary'",'original admission only mutants':"expected_failure(test_args((ROOTS[0],)))",'same7uniquepositiveidentities':"'pass_ids':7"}.items():ck(text in source,'reviewed metadata method property '+label)
ck(source.index('explicit_raw = r.run(*witness_command)')<source.index('raw = r.run(*test_args(ROOTS))'),'retained explicit WASM metadata witness executes before positive implicit binary suite')
ck(witness.count('os.Getenv(')==1 and 'os.Getenv("QUALIFICATION_EXPECTED_REVISION")' in witness and 'debug.ReadBuildInfo()' in witness and 'info.GoVersion != "go1.26.12"' in witness,'Go witness reads only independently expected revision and running binary metadata/GoVersion')
for token in ('"GOOS":','"GOARCH":','"CGO_ENABLED":','"vcs":','"vcs.revision":','"vcs.modified":','duplicate embedded build setting','if !ok || info == nil','QUALIFICATION_BUILDINFO_JSON '):ck(token in witness,'strict Go runtime witness condition '+token)
ck('Skip' not in witness and 'Settings: info.Settings' in witness,'no witness skip and emitted settings are actual running buildinfo')
fixture=P/'git-fixture-runs/001';git=read(fixture/'checks.json');receipts=read(fixture/'receipts.json');ck(git['commands']==len(receipts)==8 and git['module_is_original_source_ancestry'] is False,'fresh ordinary synthetic Git fixture eight commands for changed module')
ck(git['source_inventory']==q.inventory(P/'module') and git['binding']==freeze['module_binding'],'fresh Git fixture exact changed module and binding')
rawtree=b''
for name,raw in sorted(newmodule.items()):rawtree+=b'100644 '+name.encode()+b'\0'+hashlib.sha1(b'blob '+str(len(raw)).encode()+b'\0'+raw).digest()
ck(hashlib.sha1(b'tree '+str(len(rawtree)).encode()+b'\0'+rawtree).hexdigest()==git['binding']['synthetic_module_tree']=='270f8178097626449e17a3e48f46b88f3d7a8f2e','fresh synthetic tree independently reconstructs exact flat module bytes')
for i,receipt in enumerate(receipts):
    ck(receipt['command'][0]=='git' and receipt['exit']==0,'fresh ordinary Git-only receipt '+str(i))
    for stream in ('stdout','stderr'):ck(sha(fixture/('%02d.%s.raw'%(i,stream)))==receipt[stream+'_sha256'],'fresh Git fixture complete RAW '+str(i)+' '+stream)
primary=read(R/'review-test2json-primary-001.json');sources=[]
for i,row in enumerate(primary):
    ck(row['status']=='fulfilled','exact primary Go source available '+str(i));item=row['value']['structuredContent'];raw=item['content'].encode();ck(hashlib.sha1(b'blob '+str(len(raw)).encode()+b'\0'+raw).hexdigest()==item['sha'],'exact primary Go source Git blob '+str(i));sources.append(item['content'])
ck('exec.Command(args[0], args[1:]...)' in sources[0] and 'flag.String("p"' in sources[0] and 'flag.Bool("t"' in sources[0] and '-test.v=test2json' in sources[0],'exact primary Go test2json supports package/timestamps/runner command')
ck('case "true", "test2json":' in sources[2] and 'flag.Duration("test.timeout"' in sources[2] and 'flag.String("test.run"' in sources[2],'exact primary testing package accepts all explicit binary flags')
state=read(P/'claim-state.json');live=json.loads(read(R/'review-live-claim-001.json')[1]['value']['structuredContent']['content']);ck(state==live,'V3 claim state exact independently observed active extension')
task=next(t for t in state['tasks'] if t['id']=='CORE-backup216-unknown-links-wasm-20261226');ck(task['status']=='active_v3_metadata_method_repair' and task['owner']=='circula-unknown-links-wasm-root-20261226' and task['workers_finished'] is False and state['workers_finished'] is False,'same active root/global ownership, no integration transfer')
ck(req['claim']=='e8e57464dd0fcf20c220976e972358096f7cfd03' and req['claim_sole_parent']=='b353ed1c523779efecb46d9858deb26d539bf80d','latest V2 closure/V3 extension claim exact')
suite=read(R/'review-guarded-suite-001.json');events=read(R/'review-oracles-001.json');metadata=read(R/'review-buildinfo-oracles-001.json');config=read(R/'review-config-policy-001.json');fs=read(R/'review-admission-regression-001.json')
ck(suite['tests']==31 and suite['passed'] and suite['profile_unchanged'] and suite['real_child_attempts']==[],'independent31 guarded methods pass without child/profile mutation')
ck(events['check_count']==42 and events['controller_sha256']==sha(P/'qualify.py') and events['real_child_attempts']==[],'independent42 exact event/clean-fault oracle checks pass')
ck(metadata['check_count']==53 and metadata['controller_sha256']==sha(P/'qualify.py') and metadata['real_child_attempts']==[],'independent53 malformed/duplicate/missing/revision/marker metadata checks pass')
ck(config['check_count']==96 and config['real_child_attempts']==[] and fs['check_count']==11 and fs['real_child_attempts']==[],'ordinary config96 and private FS ordering11 checks pass; synthetic admission fixtures only')
ck(sha(V2/'review-failure-002.json')=='e5302f8f227cd5a5ec985f5798b6f64df1a3c3733f978bc827ee144d26660431','original734-check V2 failure review preserved exact')
for field,count in [('filesystem_regression',10),('source_control_delta_proof',36)]:
    item=read(P/freeze[field]);ck(item['count']==count and all(x['ok'] for x in item['checks']),'preserved writer '+field+' checks truthful')
for name,h in initial.items():ck(sha(P/name)==h,'V3 frozen profile unchanged during independent review '+name)
ck(not attempts,'zero child attempts in V3 final source review')
report={'decision':'APPROVED_PRELAUNCH_SOURCE_ONLY','reviewer':'/root/wasm_independent_review','classification':q.CLASSIFICATION,'prepared_request_sha256':sha(P/'prepared-request.json'),'controller_sha256':sha(P/'qualify.py'),'workflow_sha256':sha(P/'workflow.yml'),'static_input_pins':req['input_pins'],'static_inputs':44,'expected_archived_input_bindings':47,'source_candidate_tree':'801bffd8d25ba35a7e30454c21bdae743f8e6476','source_candidate_paths':2714,'module_go_files':10,'module_entries':11,'expected_positive_test_subtest_ids':7,'original_positive_test_subtest_ids_unchanged':6,'expected_positive_package_pass':1,'explicit_retained_metadata_witness_PASS_ids':1,'explicit_retained_metadata_package_PASS':1,'expected_failure_controls':3,'SDK_components_including_test2json_and_license':11,'guarded_suite_methods':31,'independent_event_checks':42,'independent_metadata_checks':53,'independent_config_checks':96,'independent_private_filesystem_checks':11,'writer_filesystem_checks':10,'writer_source_invariants':36,'fresh_ordinary_Git_commands':8,'check_count':len(checks),'checks':checks,'real_child_attempts':attempts,'Go_Node_SDK_browser_native_wrapper_executed':False,'prior_V2_failed_review_sha256':sha(V2/'review-failure-002.json'),'review_files':{name:fp(R/name) for name in ('review-live-claim-001.json','review-test2json-primary-001.json','review-guarded-suite-001.py','review-guarded-suite-001.json','review-guarded-suite-001.stdout.raw','review-guarded-suite-001.stderr.raw','review-oracles-001.py','review-oracles-001.json','review-buildinfo-oracles-001.py','review-buildinfo-oracles-001.json','review-config-policy-001.py','review-config-policy-001.json','review-admission-regression-001.py','review-admission-regression-001.json','review-admission-regression-001.stdout.raw','review-admission-regression-001.stderr.raw','review-prelaunch-001.py')},'limits':['Prepared source, primary Go source, guarded Python mocks and private filesystem/Git metadata only; target execution unperformed.','Go runtime/debug method and test2json command are source-feasible only. Both retained explicit WASM metadata witness and later implicit GoJSON7IDs+package must actually pass; strict VCS/target/clean conditions are preserved.','Metadata witness repeats across explicit and positive binary observations; it adds one unique positive test ID, not two. Retained/implicit binary byte identity is not claimed.','All ten old module entries/source/original assertions/identity witness/runtime/environment/resource thresholds/process controls remain unchanged; fresh synthetic Git root is distinct from source801b ancestry.','Private filesystem order fixtures use real paths/proc observations and explicitly synthetic request/admitted threshold values; no hosted resource qualification or waiver follows.','V1/V2 original failures remain failed and closed; no failed run reclassification, retry, assertion weakening, source adoption or integration authority transfer.','WASM slice is not native unknown OS/device/browser/full Circula/dependency portability/race/new OS support/formal/protection/main qualification.','Unchanged cooperative capacity/POSIX group bounds do not reserve resources, impose hard RSS/output caps or contain escaping descendants.','Root alone may bind this review and open exact authorization delta after fresh guards; SEC026/GOV021/reviewer recovery/privacy/177/15futuremodules/CPS/practical mail/global ownership holds persist.']}
for name in ('review-prelaunch-001.json','prelaunch-review.json'):
    with (R/name).open('x') as out:json.dump(report,out,indent=2);out.write('\n')
print(json.dumps({'decision':report['decision'],'check_count':len(checks),'prelaunch_review_sha256':sha(R/'prelaunch-review.json'),'archived_input_bindings':47}))
