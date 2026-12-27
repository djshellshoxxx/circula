"""Final frozen source review. No Go, Node, Git, browser, or real children."""
import ast
import hashlib
import importlib.util
import json
from pathlib import Path
import sys

R=Path(__file__).resolve().parent;P=R/'profile'
L=R.parent/'circula-backup216-unknown-links-linux-20261226'
M=R.parent/'circula-backup216-unknown-links-macos-20261226/profile'
checks=[];attempts=[];sys.dont_write_bytecode=True
def audit(event,args):
    if event in {'subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('independent final review forbids child')
sys.addaudithook(audit)
def check(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def blob(p):
    raw=p.read_bytes();return hashlib.sha1(b'blob '+str(len(raw)).encode()+b'\0'+raw).hexdigest()
def read(p):return json.loads(p.read_text())
def fp(p):return {'bytes':p.stat().st_size,'sha256':sha(p)}
initial={str(p.relative_to(P)):sha(p) for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
freeze=read(P/'writer-freeze.json');request=read(P/'request.json')
check(freeze['status']=='FROZEN_PREPARED_NOT_OPEN_SOURCE_ONLY_CONFIG_CORRECTED_GO_LICENSE_RETAINED' and freeze['worker_finished'] is True,'writer declares prepared source freeze')
check(sha(P/'request.json')==sha(P/'prepared-request.json')==freeze['request_sha256']==freeze['prepared_request_sha256']=='69e4c0dd680db50a5c5997c2403fac43d8fb156d0d928b2ab7b170882d66072e','prepared request exact freeze and snapshot hash')
check(request['status']=='PREPARED_NOT_OPEN' and request['launch_authorized'] is False and request['independent_review_sha256']=='UNREVIEWED','review has no launch authorization')
check(request['input_pins']==freeze['static_input_pins'],'all frozen static pins match request')
spec=importlib.util.spec_from_file_location('independent_frozen_source_review',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
check(q.validate_request(P,P/'workflow.yml',opened=False)==request,'prepared source/request independently admitted without capacity or children')
check(len(q.MODULE_FILES)==10 and sum(n.endswith('.go') for n in q.MODULE_FILES)==9,'private module contains go.mod and nine exact selected-or-ignored Go files')
check(len(q.ACTIVE_GO)==3 and len(q.ACTIVE_TEST)==2 and len(q.IGNORED)==4,'three target production files plus two tests and four excluded files')
for name,h in request['input_pins'].items():
    check(sha(P/name)==h,'exact frozen static input: '+name)
    check((P/freeze['preparation_snapshot']/'inputs'/name).read_bytes()==(P/name).read_bytes(),'complete final preparation snapshot: '+name)
check((P/'runtime.py').read_bytes()==(L/'profile/qualify.py').read_bytes(),'full Linux runtime byte exact and unchanged')
check((P/'native_controls.py').read_bytes()==(L/'profile/native_controls.py').read_bytes(),'full process-control fixture byte exact and unchanged')
for name in ('qualify.py','runtime.py','native_controls.py','prepare_profile.py','test_profile.py','test_runtime.py','test_native_controls.py','run_guarded_mocks.py','run_private_git_fixture.py'):
    ast.parse((P/name).read_text());check(True,'Python source parses: '+name)
candidate=read(P/'source-inputs/candidate.json');proof=read(L/'root-composition-proof.json')
check(candidate['candidate_tree']==proof['candidate']==q.validate_sources(P)['source_candidate_tree']=='801bffd8d25ba35a7e30454c21bdae743f8e6476','full source-origin 801b candidate separate from synthetic module tree')
def leafmap(path):return {line.split('\t',1)[1]:line.split('\t',1)[0] for line in path.read_text().splitlines()}
base=leafmap(L/'composition-00.stdout');last=next(i for i,x in enumerate(proof['commands']) if x['argv']==['ls-tree','-r',candidate['candidate_tree']]);full=leafmap(L/('composition-%02d.stdout'%last));expected=base.copy()
for name in candidate['modified']:
    check(sha(M/name)==candidate['payloads'][name],'full source modified-payload provenance: '+name)
    check(sha(M/'preimages'/name)==candidate['preimages'][name],'full source original preimage hash: '+name)
    check(base['cmd/circula/'+name]=='100644 blob '+blob(M/'preimages'/name),'original preimage bound baseline leaf: '+name)
    expected['cmd/circula/'+name]='100644 blob '+blob(M/name)
for name,dest in candidate['added'].items():
    check(sha(M/name)==candidate['payloads'][name],'full source additive-payload provenance: '+name)
    expected['cmd/circula/'+dest]='100644 blob '+blob(M/name)
check(len(base)==2703 and len(full)==2714 and expected==full,'full source leafmap exact baseline plus 22 payloads and 11 original preimages')
check(base['cmd/circula/fileident_other.go']=='100644 blob '+blob(P/'reference/fileident_other.go'),'unchanged non-Unix helper bound original baseline tree')
for path in sorted((P/'source-inputs').glob('*.go')):
    check(path.read_bytes()==(M/path.name).read_bytes(),'source-slice full input exact preserved original: '+path.name)
extract=read(P/'extraction-proof.json');raw=(P/'source-inputs/backupcrypt.go').read_bytes();start=raw.index(b'func zeroFile(');end=raw.index(b'\n}\n',start)+3;block=raw[start:end]
check((start,end,len(block))==(14054,14701,647),'independent original function extraction byte range and length')
check(hashlib.sha256(block).hexdigest()=='bfbb14e115a6c71a867c4c3811006c56c2ad26262995e396e0def0429d8453fd','exact source function slice hash')
check((P/'module/zero_file_slice.go').read_bytes()==b'package main\n\nimport "os"\n\n'+block,'only package/import scaffold added to exact original function')
check((P/'module/zz_singlelink_unknown_test.go').read_bytes()==(M/'zz_singlelink_unknown_test.go').read_bytes(),'all original admission and preservation assertions unchanged')
witness=(P/'module/zz_qualification_identity_test.go').read_text()
for token in ('os.Lstat(path)','os.OpenFile(path, os.O_RDWR, 0)','f.Stat()','!after.Mode().IsRegular() || !os.SameFile(before, after)','t.Fatal('):check(token in witness,'identity prerequisite witness source: '+token)
check('Skip' not in witness and 'confirmedSingleLink' not in witness,'witness has strict independent filesystem prerequisites and no predicate-derived expected capability')
for row in read(R/'feasibility.json')['refs']:
    check(blob(P/'reference'/row['name'])==row['blob'],'exact official/baseline reference Git blob: '+row['name'])
source=(P/'qualify.py').read_text();workflow=(P/'workflow.yml').read_text()
for label,text in {
 'explicit unknown target and fixed Go flags':"GOFLAGS='-buildvcs=true -mod=readonly -p=2'",
 'no module downloads':"GOPROXY='off', GOSUMDB='off'",
 'explicit private Git directory':"GIT_DIR=str(R.SOURCE / '.git')",
 'private module GOMOD':"GOMOD=str(R.SOURCE / 'go.mod')",
 'exact native process exits':'[0, 0, -signal.SIGTERM, -signal.SIGTERM]',
 'actual host SDK version':"go version go1.26.12 linux/amd64",
 'exact actual GoList selection':"sorted(package['IgnoredGoFiles']) == sorted(IGNORED)",
 'standard library dependency check':"require(deps == PACKAGE, 'third-party dependency present')",
 'WASM v1 magic':"magic == b'\\x00asm\\x01\\x00\\x00\\x00'",
 'compile target and synthetic VCS stamping':"'vcs.revision='+binding['synthetic_module_head'],'vcs.modified=false'",
 'actual SDK runner execute mode':"('go','test','-exec',wrapper,'-json'",
 'strict positive empty stderr':"'positive target stderr not empty'",
 'mutants admission only':"expected_failure(test_args((ROOTS[0],)))",
 'fixed mutant receipt index':"'receipt':mutant_receipt",
 'unchanged mutant original assertions':"'original assertion test changed in control'",
 'final Node PATH integrity':"'final SDK runner Node PATH resolution changed'",
 'retained review input':"('request.json', 'prelaunch-review.json')",
 'original-source phase stability':"git_binding(binding)",
}.items():check(text in source,'reviewed orchestrator property: '+label)
for name in ('module-before-tests.json','module-after-positive.json','module-after-mutants.json','module-final.json','node-before.json','tools-before.json','compiled-wasm.json','positive-summary.json','expected-failure-summary.json','RAW-manifest.json'):check(name in source,'retained source/runtime evidence: '+name)
check(source.index("node_before =")<source.index("'-l',")<source.index("'go','test','-c'")<source.index('raw = r.run(*test_args(ROOTS))'),'installed Node observation precedes formatting, compile and target test execution')
check(workflow.index('workflow_admission')<workflow.index('actions/setup-go@'),'OPEN request hash and capacity admission before SDK setup')
check(workflow.count('actions/checkout@')==1 and 'ref: ${{ github.sha }}' in workflow and 'persist-credentials: false' in workflow,'only triggering receipt revision checkout and no persisted credentials')
check(q.MESSAGE in workflow and q.WORKFLOW in workflow and q.PREFIX in workflow,'workflow exact prefix/path/launch-message guards')
check('runs-on: ubuntu-24.04' in workflow and 'go-version: \'1.26.12\'' in workflow and 'cache: false' in workflow,'Ubuntu24.04 exact host SDK and cache disabled')
for token in ('if: always()','/qualified.test.wasm','/*.stdout','/*.stderr','/inputs','contents: read','cancel-in-progress: false'):check(token in workflow,'workflow bounded evidence retention/authority: '+token)
suite=read(R/'review-guarded-suite-003.json');oracles=read(R/'review-oracles-003.json');baseline=read(R/'review-baseline-001.json')
check(suite['passed'] and suite['tests']==28 and suite['real_child_attempts']==[] and suite['profile_unchanged'],'independent 28 guarded source/resource/process methods pass without children or profile change')
check(oracles['check_count']==42 and oracles['real_child_attempts']==[] and oracles['controller_sha256']==sha(P/'qualify.py'),'independent 42 strict event/receipt oracle models pass against frozen controller')
fixture=P/'git-fixture-runs/002';gitreport=read(fixture/'checks.json');receipts=read(fixture/'receipts.json')
check(gitreport['commands']==len(receipts)==8 and gitreport['module_is_original_source_ancestry'] is False,'existing ordinary private Git fixture eight commands only')
for i,item in enumerate(receipts):
    check(item['command'][0]=='git' and item['exit']==0,'ordinary Git-only metadata receipt: '+str(i))
    for stream in ('stdout','stderr'):check(sha(fixture/('%02d.%s.raw'%(i,stream)))==item[stream+'_sha256'],'ordinary Git fixture RAW hash: '+str(i)+' '+stream)
check(gitreport['source_inventory']==q.inventory(P/'module'),'ordinary Git fixture exact module source inventory')
config=read(R/'review-config-policy-004.json')
check(config['status']=='PASS_UNSUPPRESSED_ORDINARY_GIT_CONFIG_SOURCE_AND_MOCKS' and config['real_child_attempts']==[] and config['config_contents_read_or_printed'] is False,'93 explicit config source/mock checks pass without config reads or child attempts')
check(config['check_count']==93,'config policy exact reviewed checks')
check(read(R/'review-supersession-001.json')['status']=='SUPERSEDED_NOT_AUTHORIZED_FOR_LAUNCH','prior config-suppressing draft remains explicitly superseded')
check('ordinary global/system config retained' in gitreport['config_policy'],'fresh unsuppressed ordinary Git fixture receipt')
license_review=read(R/'review-license-delta-001.json')
check(license_review['decision']=='LICENSE_ONLY_PACKAGING_DELTA_SOURCE_PASS' and license_review['check_count']==110 and license_review['real_child_attempts']==[],'110 independent license-only static/mocked checks pass')
check(license_review['request_sha256']==sha(P/'request.json') and license_review['controller_sha256']==sha(P/'qualify.py'),'license delta review binds final current request and controller')
check(read(R/'review-supersession-002.json')['status']=='SUPERSEDED_PACKAGING_UPDATE_PENDING','previous approved freeze preserved for packaging update')
primary=read(R/'review-go-buildinfo-primary-001.json')
check('wantVCS = true // Include VCS metadata even for tests if requested explicitly' in primary['pkg']['structuredContent']['content'],'Go1.26.12 primary source explicitly stamps tests with buildvcs=true')
for name,result in primary.items():
    content=result['structuredContent']['content'].encode();h=hashlib.sha1(b'blob '+str(len(content)).encode()+b'\0'+content).hexdigest()
    check(h==result['structuredContent']['sha'],'retained official Go primary source blob: '+name)
for name,h in initial.items():check(sha(P/name)==h,'frozen profile file unchanged during independent review: '+name)
check(not attempts,'zero real children attempted during final static review')
report={'decision':'APPROVED_PRELAUNCH_SOURCE_ONLY','reviewer':'/root/wasm_independent_review','classification':q.CLASSIFICATION,
 'prepared_request_sha256':sha(P/'prepared-request.json'),'controller_sha256':sha(P/'qualify.py'),'workflow_sha256':sha(P/'workflow.yml'),
 'static_input_pins':request['input_pins'],'source_candidate_tree':candidate['candidate_tree'],'source_candidate_paths':2714,
 'module_go_files':9,'target_active_go_files':list(q.ACTIVE_GO),'target_active_tests':list(q.ACTIVE_TEST),'target_ignored_files':list(q.IGNORED),
 'expected_positive_test_subtest_ids':6,'expected_positive_package_pass':1,'expected_failure_controls':3,
 'guarded_suite_methods':28,'additional_independent_oracle_checks':42,'baseline_checks':baseline['check_count'],'additional_config_policy_checks':config['check_count'],'superseded_historical_receipts':['prelaunch-review-superseded-001.json','prelaunch-review-superseded-002.json'],'additional_license_delta_checks':license_review['check_count'],'Go_license_sha256':license_review['license_sha256'],
 'check_count':len(checks),'checks':checks,'real_child_attempts':attempts,'Go_Node_SDK_browser_native_wrapper_executed':False,
 'review_files':{name:fp(R/name) for name in ('review-baseline-001.py','review-baseline-001.json','review-oracles-003.py','review-oracles-003.json','review-guarded-suite-003.py','review-guarded-suite-003.json','review-guarded-suite-003.stdout.raw','review-guarded-suite-003.stderr.raw','review-go-buildinfo-primary-001.json','review-prelaunch-003.py','review-config-policy-004.py','review-config-policy-004.json','review-supersession-001.json','review-supersession-002.json','review-license-delta-001.py','review-license-delta-001.json','review-go-license-primary-001.json')},
 'limits':['Source, guarded Python mocks and preserved ordinary Git metadata review only; actual target execution is unperformed.',
 'Filesystem witness observes prerequisites; original zeroFile preservation assertions remain unchanged. No per-assertion branch instrumentation, mutation race or whole-caller proof.',
 'WASM target execution is not native unknown OS, device/browser, full Circula package, dependency portability, new OS support, race, formal approval, protection/main qualification or source adoption.',
 'Explicit compiled WASM artifact and later implicit Go JSON test binary are separate; byte identity is not claimed.',
 'Synthetic module Git ancestry/stamps are distinct from full 801b source-origin provenance.',
 'Unchanged POSIX process-group and cooperative resource limits remain; group-escaping descendants are not contained and no hard RSS/output cap or reservation is claimed.',
 'Root alone may copy this receipt and authorize precisely status/launch_authorized/independent_review_sha256 OPEN delta after fresh ownership, source/head/main/capacity guards; global holds and source/integration ownership remain unchanged.']}
for filename in ('review-prelaunch-003.json','prelaunch-review.json'):
    with (R/filename).open('x') as out:json.dump(report,out,indent=2);out.write('\n')
print(json.dumps({'decision':report['decision'],'check_count':len(checks),'guarded_suite_methods':28,'independent_oracles':42,'prelaunch_review_sha256':sha(R/'prelaunch-review.json')}))
