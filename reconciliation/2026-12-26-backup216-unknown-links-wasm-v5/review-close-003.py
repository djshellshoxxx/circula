"""Independent final V5 documentation and prepared closure review; no publication."""
import hashlib
import importlib.util
import json
from pathlib import Path
import sys
R=Path(__file__).resolve().parent;N=R/'native';P=R/'profile';checks=[];attempts=[];sys.dont_write_bytecode=True
def audit(event,args):
    if event in {'os.exec','subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('final documentation review forbids exec/children')
sys.addaudithook(audit)
def ck(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def read(p):return json.loads(p.read_text())
def fp(p):return {'bytes':p.stat().st_size,'sha256':sha(p)}
expected={'README.md':'0cb512b3fe8fa9bcda777427dfec1f50ded9337632ac932db88841b98406041c','evidence.json':'fdf1762d025e72be3d556c925f7a21cd7d84df153c804bfb5e5f7fe7fd28a923','closed-request.json':'033acdf29aa720d20960e238f9af07d8096b5970b1f41d739342e18b9158d43f','closure-workflow.yml':'de48b1c37358aeb9d6c1df3ffe29f8edb04504d0f8b48227c29507568c3b1cde'}
expected['root-document-snapshot-limit.json']='03bc44f86777088276259204dcba3a6d8d17fd73da109a688be6a04081c196dd'
for name,h in expected.items():ck(sha(R/name)==h,'exact final root source '+name)
native=read(R/'review-native-002.json');e=read(R/'evidence.json');rc=read(N/'receipts.json');closed=read(R/'closed-request.json');opened=read(R/'executed-request.json');text=(R/'README.md').read_text()
ck(sha(R/'review-native-002.json')=='993fd40ffe7ceafa496867c3475d7a76f0b6093c1685c5a912ed3a4d71e2d4a1' and native['decision']=='APPROVED_V5_SOURCE_SLICE_JS_WASM_RUNTIME_ONLY' and native['check_count']==1893,'exact1893check independent hosted acceptance within source-slice scope')
ck(sha(R/'prelaunch-review.json')=='5021b71f581cac6ec43950330a17af999d38db08e906b42c3a58eb1b75e9dafd','exact frozen independent prelaunch review preserved')
ck(e['status']=='INDEPENDENTLY_ACCEPTED_SOURCE_SLICE_JS_WASM_RUNTIME_ONLY' and e['classification']=='SOURCE_SLICE_JS_WASM_RUNTIME_ONLY','final root evidence acceptance classification exact')
ck(e['independent_review']==dict(fp(R/'review-native-002.json'),checks=1893,path='review-native-002.json'),'final evidence binds exact native review bytes/hash/checks')
for key,want in {'run':52074249665,'job':161015847328,'artifact':17961282998,'attempt':1,'launch':'314ef392bf2bf0e7260fc3dbbf9140a6ff1b8692','launch_tree':'4f1eec1d41608c953b5c0444d6ad8ae998288487','target':'js/wasm CGO0'}.items():ck(e[key]==want,'final evidence exact '+key)
for key,name in [('positive','positive-summary.json'),('retained_witness','explicit-wasm-runtime-summary.json'),('final','final-integrity.json')]:ck(e[key]==read(N/name),'final evidence equals full original actual '+key)
ck(e['goenv']==read(N/'tools-before.json')['goenv'] and e['host']['Node']==read(N/'node-before.json') and e['host']['python']==read(N/'tools-before.json')['python'],'final evidence host/goenv/Node/Python exact original')
for name,value in e['files'].items():ck(value==fp(R/name),'final evidence exact original binary/archive/log '+name)
faults=read(N/'expected-failure-summary.json');ck(e['faults']==[{k:v for k,v in x.items() if k!='source_inventory'} for x in faults],'final fault summary preserves exact original observations')
journal=[item for row in rc for item in row['cleanup_journal']];events=lambda i:[json.loads(x) for x in (N/rc[i]['stdout']['file']).read_text().splitlines()]
actual={'receipts':len(rc),'RAW_files':2*len(rc),'RAW_bytes':sum(row[s]['bytes'] for row in rc for s in ('stdout','stderr')),'stderr_bytes':sum(row['stderr']['bytes'] for row in rc),'cleanup_entries':len(journal),'cleanup_errors':sum(len(row['cleanup_errors']) for row in rc),'skipKILL':sum(item.get('result')=='skip_sigkill_group_demonstrably_absent' for item in journal),'SIGKILL':sum(item.get('stage')=='send_sigkill' for item in journal),'archived_input_bindings':len([p for p in (N/'inputs').rglob('*') if p.is_file()]),'static_inputs':len(opened['input_pins']),'explicit_witness_JSON_events':len(events(23)),'positive_JSON_events':len(events(29)),'positive_package_terminal':1,'unique_positive_test_sub_ids':7,'original_test_sub_ids':5,'qualification_witness_ids':2,'native_helpers':4,'ordinary_exit0':sum(row['exit']==0 and row['control'] is None for row in rc),'expected_fault_exit1':sum(row['exit']==1 for row in rc),'fault_JSON_events_each':len(events(42)),'fault_terminal_each':len(faults[0]['terminal']),'explicit_witness_repeats_one_identity':True,'exit_distribution':{str(code):sum(row['exit']==code for row in rc) for code in (-15,0,1)}}
ck(set(actual)==set(e['counts']),'final evidence counter names are exact accounted set')
for name,want in actual.items():ck(e['counts'][name]==want,'final evidence independently counted '+name)
for idx in (42,51,60):ck(len(events(idx))==e['counts']['fault_JSON_events_each'],'exact actual fault event count '+str(idx))
ck(sum(row['stderr']['bytes']>0 for row in rc)==4 and all(row['stderr']['bytes']==586 and row['command']==['git','init'] for row in rc if row['stderr']['bytes']),'stderr is only four observed ordinary Git-init advisories')
ck({k for k in set(opened)|set(closed) if opened.get(k)!=closed.get(k)}=={'status','launch_authorized'} and closed['status']=='CLOSED' and closed['launch_authorized'] is False,'prepared closure changes only own latest status and launch authorization')
ck(closed['independent_review_sha256']==opened['independent_review_sha256'] and closed['input_pins']==opened['input_pins'],'prepared closure preserves historical review and all51 static pins')
guard="github.sha == '314ef392bf2bf0e7260fc3dbbf9140a6ff1b8692' && "
workflow=(R/'closure-workflow.yml').read_text();original=(N/'inputs/actual-workflow.yml').read_text()
ck(workflow.count(guard)==1 and workflow.replace(guard,'')==original,'closure workflow adds only exact historical launch SHA job guard')
ck("github.event.head_commit.message == 'Qualify isolated PR216 unknown fallback JS WASM V5 20261226'" in workflow,'closure retains exact original message guard')
ck((P/'request.json').read_bytes()==(R/'executed-request.json').read_bytes()==(N/'inputs/request.json').read_bytes(),'local executed OPEN and original artifact request remain immutable')
ck((P/'workflow.yml').read_bytes()==(N/'inputs/workflow.yml').read_bytes()==(N/'inputs/actual-workflow.yml').read_bytes(),'local executed workflow and original artifact workflow remain immutable')
for name,h in opened['input_pins'].items():ck(sha(P/name)==h and (P/name).read_bytes()==(N/'inputs'/name).read_bytes(),'frozen original source/input immutable '+name)
for name in ('review-target-launcher-001-harness-failure.json','review-prelaunch-001-harness-failure.json','review-native-001-harness-failure.json'):
    ck((R/name).is_file() and 'REVIEW_HARNESS' in read(R/name)['decision'],'review-only failed harness attempt preserved '+name)
ck('1024B' in text and 'no native/product failure/assertion waiver' in text and '1024B' in e['review_harness_limits'],'corrected reviewer assumptions explicitly distinguished from product failures')
for token,label in [('HostGOMAXPROCS2 is bound by frozen controller source; target1 is observed','host2 source binding versus actual target1 observation'),('All146RAW file hashes','146 complete RAW file hashes'),('1893checks','exact native review count'),('7unique test/subPASS+package8terminals','positive7 IDs plus package'),('1repeatedID+package2terminals','retained repeated witness identity'),('no zeroFile mutant execution','fault scope'),('Implicitbinarybytes not retained or claimed identical','implicit binary boundary'),('SDKbase10+formatter6sources+Node','separate SDK formatter Node boundaries'),('not KILL/EPERMacceptance','unexercised native escalation paths'),('No reservations/hardRSS-output caps','cooperative resource boundaries'),('SDKsetup outside continuous polling','SDK setup polling boundary'),('not formal approval','agent review versus formal approval'),('Production/source801b remains UNADOPTED','no source adoption'),('ACTIVE/workers_finished=false','global owner stays active'),('Release publication and subsequent zeroexecution closure API verification remain root tasks','closure not yet published or verified'),('Guards do not authorize/revoke historical manual reruns','historical manual rerun limitation'),('broadercoverage incomplete/29historicaldispositions uncertain','census semantic limitations'),('prior403protectionUNKNOWN not retried','protection unknown retained')]:ck(token in text,'final README correctly states '+label)
for token in ('SEC026','GOV021','reviewerrecovery','auditconflict','177','fifteenfuturemodules','SDK-econ-gov-AG','CPS','practicalmail','privacy'):ck(token in text,'final README retains held scope '+token)
ck('PENDING' not in text and 'independent full review remains pending' not in text,'final README no longer claims pending completed review')
for token in ('not whole','not completeSDK','implicit binarybytes not retained','notallstderrzero','doesnotqualify KILLorEPERM','not lostRAW reconstruction','ownerACTIVE'):
    ck(any(token.lower() in value.lower() for value in e['limits']),'final evidence bound limitation '+token)
inventory=read(R/'inventory.json');delta=read(R/'head-delta.json')
ck(len(inventory['branches'])==264 and len(inventory['pr_heads_bases'])==33 and inventory['branch_pages']==[100,100,64,0] and inventory['PR_pages']==[33,0],'root incremental census exact264 branches33PR and complete empty continuations')
ck(inventory['main']=='92e00eb4d805d62d62c84956b86c43b3b71a4350' and inventory['source']=='6e7c999b7c02ff4f3f85256b68235c8f923a921f' and inventory['base']=='3ad8ff2db73f197b8e7e474d9a00635d1dd10e34','root census exact unchanged main/source/base observations')
ck(delta['added']==delta['removed']==[] and len(delta['changed'])==1 and delta['changed'][0]['name']=='automation/circula-coordinator' and delta['pr_heads_bases_unchanged'] is True,'root census reports coordinator-only change without product branch movement')
ck('not all-branch semantic review' in inventory['coverage'] and '29 inherited historical dispositions uncertain' in inventory['coverage'] and inventory['protection']=='Prior403UNKNOWN/not retried','root metadata census not overstated as fresh semantic or protection proof')
disclosure=read(R/'root-document-snapshot-limit.json')
ck(disclosure['classification']=='UNEXECUTED_ROOT_DOCUMENT_SNAPSHOT_LIMIT_ONLY' and 'overwritten' in disclosure['limit'] and 'not an executed input' in disclosure['limit'],'explicit unretained interim root-document limit remains accurately disclosed')
ck(disclosure['readme_before_limit_append_metadata_only']=={'bytes':9519,'sha256':'7be39dc5e5f7420551c19d766e8445c0376e44caa939abf71044277e08573fa6'},'prior root-document metadata is not presented as retained original bytes')
ck((R/'README.pre-native.md').is_file() and 'No original interim-root-document-byte retention or lostRAW reconstruction claim' in text,'available pre-native root document and current disclosure are preserved without reconstructing missing interim bytes')
ck((R/'review-close-001-input-moved.json').is_file(),'root document move during review preserves unique initial attempt')
ck(not attempts,'zero actual reviewer exec/children in final documentation review')
report={'decision':'APPROVED_V5_FINAL_DOCS_AND_PREPARED_OWN_CLOSURE_SOURCE_ONLY','reviewer':'/root/wasm_v5_review','worker_finished':True,'check_count':len(checks),'checks':checks,'native_review':dict(fp(R/'review-native-002.json'),path='review-native-002.json',checks=1893),'prelaunch_review':dict(fp(R/'prelaunch-review.json'),checks=516),'final_documents':{name:fp(R/name) for name in expected},'executed_OPEN_request_sha256':sha(R/'executed-request.json'),'prepared_CLOSED_request_sha256':sha(R/'closed-request.json'),'closure_workflow_sha256':sha(R/'closure-workflow.yml'),'real_child_attempts':attempts,'Go_Node_SDK_formatter_wrapper_browser_executed':False,'limits':['Final root documentation and prepared latest own request/workflow closure only; root remains sole publisher and must separately perform fresh remote guarded release and independently observe actual skipped zero-execution closure API.','Source-slice hosted native evidence accepted only within exact review-native-002.json bounds; no source adoption/full product/native unknown OS/SQLite/browser/race/formal/protection/main/global completion result.','The immutable prepared freeze, original executed OPEN request/workflow, all51 static sources, original ZIP/log/RAW/binaries and prior V1-V4 failed evidence remain preserved.','Root census metadata and historical policy/ownership statements are matched to retained root reports, not independently repeated full remote all-branch semantics or protection queries. Global owner ACTIVE/workers unfinished and all policy/privacy/future holds persist.','No review edit, publication, takeover, Actions rerun/cancel, local binary execution or native probe was performed.']}
with (R/'review-close-003.json').open('x') as f:json.dump(report,f,indent=2);f.write('\n')
print(json.dumps({'decision':report['decision'],'checks':len(checks),'sha256':sha(R/'review-close-003.json'),'worker_finished':True}))
