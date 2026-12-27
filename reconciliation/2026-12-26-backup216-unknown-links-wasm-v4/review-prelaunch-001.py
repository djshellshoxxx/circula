"""Independent frozen V4 SDK readiness repair source review, zero children."""
import ast
import hashlib
import importlib.util
import json
from pathlib import Path
import sys
R=Path(__file__).resolve().parent;P=R/'profile';V3=R.parent/'circula-backup216-unknown-links-wasm-v3-20261226';OLD=V3/'profile/preparation-runs/003/inputs';checks=[];attempts=[];sys.dont_write_bytecode=True
def audit(event,args):
    if event in {'subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('V4 source review forbids real children')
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
ck(freeze['worker_finished'] is True and 'FROZEN_PREPARED_NOT_OPEN_V4' in freeze['status'],'V4 writer freeze prepared only')
ck(sha(P/'request.json')==sha(P/'prepared-request.json')==freeze['prepared_request_sha256'],'exact frozen prepared request')
ck(req['status']=='PREPARED_NOT_OPEN' and req['launch_authorized'] is False and req['independent_review_sha256']=='UNREVIEWED','review does not open or authorize V4')
ck(sha(P/'qualify.py')==freeze['controller_sha256'],'frozen controller hash exact')
ck(req['input_pins']==freeze['static_input_pins'] and len(req['input_pins'])==48,'exact48 static inputs')
for name,h in req['input_pins'].items():ck(sha(P/name)==h and (P/freeze['preparation_snapshot']/name).read_bytes()==(P/name).read_bytes(),'input and complete prepared snapshot exact '+name)
spec=importlib.util.spec_from_file_location('independent_v4_frozen',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
ck(q.validate_request(P,P/'workflow.yml',opened=False)==req and set(q.REQUIRED_INPUTS)==set(req['input_pins']),'prepared scope inputs extraction workflow ownership validate passively')
ck(set(req['input_pins'])-set(oldreq['input_pins'])=={'v4-sdk-readiness-repair.json','run_formatter_regression.py','reference/go-tool-primary.go','reference/test2json-main.go'} and not set(oldreq['input_pins'])-set(req['input_pins']),'only additive V4 readiness receipt/regression/two exact SDK primary sources')
for folder in ('module','source-inputs'):
    left={str(p.relative_to(P/folder)):sha(p) for p in (P/folder).rglob('*') if p.is_file()};right={str(p.relative_to(OLD/folder)):sha(p) for p in (OLD/folder).rglob('*') if p.is_file()}
    ck(left==right,'entire exact V3 '+folder+' unchanged')
    for name,h in right.items():ck(left[name]==h,'original source/module bytes unchanged '+folder+'/'+name)
ck(len(q.MODULE_FILES)==11 and len(q.ACTIVE_GO+q.ACTIVE_TEST+q.IGNORED)==10,'same11 module entries and10 Go files')
for name in ('runtime.py','native_controls.py','run_private_git_fixture.py','test_runtime.py','test_native_controls.py','preparation-correction.json','v2-controller-repair.json','v3-metadata-method-repair.json','extraction-proof.json'):
    ck((P/name).read_bytes()==(OLD/name).read_bytes(),'original process/resource/Git/license/extraction inputs unchanged '+name)
for name in ('Go-LICENSE','Ubuntu2404-Readme.md','fileident_other.go','go_js_wasm_exec','wasm_exec_node.js','zgoos_js.go'):ck((P/'reference'/name).read_bytes()==(OLD/'reference'/name).read_bytes(),'original exact reference unchanged '+name)
before,after=funcs(OLD/'qualify.py'),funcs(P/'qualify.py')
ck(set(after)-set(before)=={'validate_formatter_path','formatter_source_inventory','validate_formatter_readiness','formatter_integrity','formatter_phase_binding','prepare_formatter'} and not set(before)-set(after),'six new formatter readiness helpers only')
changed={n for n in before if before[n]!=after[n]};ck(changed=={'validate_request','execute'},'only existing request namespace/claim and execution functions change')
for name in set(before)-changed:ck(before[name]==after[name],'existing controller function AST unchanged '+name)
oldspec=importlib.util.spec_from_file_location('independent_v3_frozen',OLD/'qualify.py');oldq=importlib.util.module_from_spec(oldspec);oldspec.loader.exec_module(oldq)
for name in ('PACKAGE','ROOTS','SUBS','ACTIVE_GO','ACTIVE_TEST','IGNORED','MODULE_FILES','CLASSIFICATION','SOURCE_INPUTS'):ck(getattr(q,name)==getattr(oldq,name),'original selection/classification constant unchanged '+name)
ck(len(q.ROOTS)+len(q.SUBS)==7 and q.ROOTS[-1]=='TestQualificationEmbeddedBuildInfoWitness','same7 unique positive IDs; explicit metadata repeats same witness')
source=(P/'qualify.py').read_text();tree=ast.parse(source);execute=next(n for n in tree.body if isinstance(n,ast.FunctionDef) and n.name=='execute');prep=next(n for n in tree.body if isinstance(n,ast.FunctionDef) and n.name=='prepare_formatter')
for bad in ('-buildvcs=false',"'go','version','-m'","'cgo','test2json'") :ck(bad not in source,'unsupported or guessed SDK method absent '+bad)
ck("R.run('go','tool','-n','test2json')" in source,'SDK builtin tool loader is bounded discovery command')
ck("readiness_command = (str(formatter),'-p',PACKAGE+'.formatter-readiness','-t',sys.executable,'-I','-c','pass')" in source,'actual resolved formatter functional host child dispatch command exact')
ck("witness_command = (str(formatter),'-p',PACKAGE,'-t',wrapper,str(artifact)" in source,'exact resolved executable used for SDKNode retained-WASM formatter')
ck("'-h'" not in ast.get_source_segment(source,prep),'no native help attempt in readiness method')
ck(source.index('validate_sdk_license(sdk)')<source.index('formatter, formatter_manifest, formatter_sources = prepare_formatter(sdk)')<source.index("r.run(str(sdk/'bin/gofmt')"),'SDK license/base boundary and actual readiness precede formatting/compile/target')
ck(source.index('explicit_raw = r.run(*witness_command)')<source.index('raw = r.run(*test_args(ROOTS))'),'actual retained WASM metadata required before positive implicit Go binary')
for text,label in [("r.ENV['QUALIFICATION_EXPECTED_REVISION'] = binding['synthetic_module_head']",'independent expected original HEAD'),("r.ENV['QUALIFICATION_EXPECTED_REVISION'] = mutant_binding['head']",'independent mutant HEAD'),("validate_events(explicit_raw, (ROOTS[-1],), ())",'strict retained metadata test/package terminals'),("validate_buildinfo_marker(explicit_raw, binding['synthetic_module_head'])",'strict retained actual metadata'),("validate_buildinfo_marker(raw, binding['synthetic_module_head'])",'strict positive actual metadata'),("expected_failure(test_args((ROOTS[0],)))",'only unchanged admission assertion runs on mutants'),("'pass_ids':7",'same7 positive IDs'),("'zeroFile_mutant_executed':False",'no zeroFile mutant execution'),("'sdk_base10':tools",'SDKbase10 separated from cached formatter'),("'formatter_sources':formatter_sources",'small source inventory retained separately')]:ck(text in source,label)
toolassign=next(n for n in ast.walk(execute) if isinstance(n,ast.Assign) and any(isinstance(t,ast.Name) and t.id=='toolpaths' for t in n.targets))
ck("('go', 'gofmt')" in ast.unparse(toolassign) and "('compile', 'link', 'asm', 'cgo')" in ast.unparse(toolassign),'SDK host executable base is exactly6 tools')
ck("('go_js_wasm_exec','wasm_exec.js','wasm_exec_node.js')" in source and "toolpaths += [sdk/'LICENSE']" in source,'SDKbase10 includes3 WASM helpers and GoBSD license')
for name in ('module-before-tests.json','module-after-explicit-witness.json','module-after-positive.json','module-after-mutants.json','module-final.json'):
    line=next(x for x in source.splitlines() if "r.save('"+name+"'" in x);ck("'formatter_boundary':formatter_phase_binding(sdk,formatter,formatter_manifest,formatter_sources)" in line,'actual formatter/retained/source comparisons at '+name)
live=read(R/'review-live-primary-001.json');ck(read(P/'claim-state.json')==json.loads(live['state']['structuredContent']['content']),'prepared claim state equals independently read live V4 state')
for row,name in zip(live['primary'],('test2json-main.go','go-tool-primary.go')):ck((P/'reference'/name).read_bytes()==row['value']['structuredContent']['content'].encode(),'new exact primary reference independently fetched '+name)
ck(req['claim']=='94cfb2bcfb63455abbe11a098e006d0adb5a5293' and req['claim_sole_parent']=='3306b4f707d0caf90f3823e68d5369ee96346bdc','exact V3closure/V4claim ancestry binding')
repair=read(P/'v4-sdk-readiness-repair.json');ck(repair['local_go_node_sdk_browser_wrapper_probes'] is False and repair['reused_fixture']['new_Git_execution'] is False,'source repair claims no local native probes or fresh Git execution')
fixture=P/'reused-v3-git-fixture001';origin=V3/'profile/git-fixture-runs/001';git=read(fixture/'checks.json');receipts=read(fixture/'receipts.json')
ck(git['commands']==len(receipts)==8 and git['source_inventory']==q.inventory(P/'module'),'reused8-command Git fixture matches unchanged11-entry module')
for name,h in repair['reused_fixture']['archive_sha256'].items():ck(sha(fixture/name)==sha(origin/name)==h,'reused ordinary Git original receipt/RAW unchanged '+name)
ck(funcs(P/'qualify.py')['configure_runtime']==funcs(OLD/'qualify.py')['configure_runtime'],'same complete Git/environment/resource configuration justifies fixture reuse')
rawtree=b''
for name in sorted(q.MODULE_FILES):
    raw=(P/'module'/name).read_bytes();rawtree+=b'100644 '+name.encode()+b'\0'+hashlib.sha1(b'blob '+str(len(raw)).encode()+b'\0'+raw).digest()
ck(hashlib.sha1(b'tree '+str(len(rawtree)).encode()+b'\0'+rawtree).hexdigest()==git['binding']['synthetic_module_tree']=='270f8178097626449e17a3e48f46b88f3d7a8f2e','independent module Git tree reconstruction exact, separate source origin')
oldworkflow=(OLD/'workflow.yml').read_text().replace('-wasm-v3','-wasm-v4').replace('WASM V3','WASM V4');newworkflow=(P/'workflow.yml').read_text();formatterline='            ${{ runner.temp }}/backup216-unknown-links-wasm-v4-evidence/formatter.native\n'
ck(newworkflow.replace(formatterline,'')==oldworkflow,'workflow only V4 namespace/exactlaunch and retained formatter archive addition')
for name in ('review-guarded-suite-001.json','review-oracles-001.json','review-buildinfo-oracles-001.json','review-config-policy-001.json','review-formatter-oracles-001.json','review-primary-method-001.json'):
    item=read(R/name);ck(item['real_child_attempts']==[],'independent review zero children '+name)
suite=read(R/'review-guarded-suite-001.json');ck(suite['passed'] and suite['profile_unchanged'],'independent frozen guarded methods all pass')
for name in ('review-oracles-001.json','review-buildinfo-oracles-001.json','review-formatter-oracles-001.json'):ck(read(R/name)['controller_sha256']==sha(P/'qualify.py'),'strict independent oracle report binds frozen controller '+name)
ck(sha(V3/'review-failure-001.json')=='80f25d1b27a3e64640beff224e0a22a85a9c77f8c7e63be0a68b9a3b3acf054f','V3 SDKpath failure independent review preserved')
for name,h in initial.items():ck(sha(P/name)==h,'frozen profile unchanged during review '+name)
ck(not attempts,'zero child attempts in frozen final source review')
files=('review-live-primary-001.json','review-converter-primary-001.json','review-primary-method-001.py','review-primary-method-001.json','review-guarded-suite-001.py','review-guarded-suite-001.json','review-guarded-suite-001.stdout.raw','review-guarded-suite-001.stderr.raw','review-oracles-001.py','review-oracles-001.json','review-buildinfo-oracles-001.py','review-buildinfo-oracles-001.json','review-config-policy-001.py','review-config-policy-001.json','review-formatter-oracles-001.py','review-formatter-oracles-001.json','review-prelaunch-001.py')
report={'decision':'APPROVED_PRELAUNCH_SOURCE_ONLY','reviewer':'/root/wasm_v4_independent','classification':q.CLASSIFICATION,'prepared_request_sha256':sha(P/'prepared-request.json'),'controller_sha256':sha(P/'qualify.py'),'workflow_sha256':sha(P/'workflow.yml'),'static_input_pins':req['input_pins'],'static_inputs':len(req['input_pins']),'expected_archived_input_bindings':len(req['input_pins'])+3,'source_candidate_tree':'801bffd8d25ba35a7e30454c21bdae743f8e6476','source_candidate_paths':2714,'module_go_files':10,'module_entries':11,'expected_positive_test_subtest_ids':7,'explicit_retained_metadata_witness_PASS_ids':1,'explicit_retained_metadata_package_PASS':1,'expected_failure_controls':3,'SDKbase_components':10,'resolved_native_formatter_separate':True,'formatter_functional_readiness_Go_test_ids':0,'new_ordinary_Git_commands':0,'reused_V3_ordinary_Git_commands':8,'guarded_suite_methods':suite['tests'],'independent_event_checks':read(R/'review-oracles-001.json')['check_count'],'independent_metadata_checks':read(R/'review-buildinfo-oracles-001.json')['check_count'],'independent_formatter_oracle_checks':read(R/'review-formatter-oracles-001.json')['check_count'],'independent_config_checks':read(R/'review-config-policy-001.json')['check_count'],'independent_primary_method_checks':26,'check_count':len(checks),'checks':checks,'real_child_attempts':attempts,'Go_Node_SDK_browser_native_wrapper_executed':False,'review_files':{name:fp(R/name) for name in files},'limits':['Prepared source, exact upstream Go SDK source, guarded Python mocks and inert synthetic ELF/path fixtures only; target and actual native formatter execution unperformed.','Actual bounded SDK formatter discovery and host functional readiness must pass before compilation; no native -h probe occurred and no nonzero exit allowance was introduced.','Both retained explicit WASM metadata witness and implicit GoJSON7IDs+package must pass with strict Go1.26.12/target/VCS/clean metadata. Repeated metadata witness is one unique ID, not two.','All11 V3 module entries, exact source/extraction, original assertions, process/resource controls, environment/configuration and license remain unchanged. Reused ordinary Git8-command fixture is historical, not fresh execution.','SDK base10 plus separately resolved formatter, Node and bounded small source manifests are separate boundaries; no wholeSDK source proof follows.','V1/V2/V3 original failures remain failed, preserved and closed; no failed run relabeling, source adoption, integration transfer or Actions rerun.','WASM source slice is not full Circula/dependency/native unknown OS/browser/device/race/new support/formal/protection/main qualification.','Cooperative capacity/POSIX group bounds do not reserve resources, impose hard RSS/output caps or contain escaping descendants; SDK setup is outside continuous polling.','Root alone may bind this exact review and open three authorization fields after fresh guards; all SEC026/GOV021/reviewer recovery/privacy/177/15futuremodules/SDK-econ-gov-AG/CPS/practical mail/global ownership holds persist.']}
for name in ('review-prelaunch-001.json','prelaunch-review.json'):
    with (R/name).open('x') as out:json.dump(report,out,indent=2);out.write('\n')
print(json.dumps({'decision':report['decision'],'check_count':len(checks),'prelaunch_review_sha256':sha(R/'prelaunch-review.json'),'archived_input_bindings':len(req['input_pins'])+3}))
