"""Freeze independent passive preparation review; grants no native acceptance."""
import sys
sys.dont_write_bytecode=True
forbidden=[]
def deny(event,args):
    if event.startswith(('subprocess.','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn','socket.')) or event=='ctypes.dlopen':
        forbidden.append(event);raise RuntimeError('forbidden final-review action: '+event)
sys.addaudithook(deny)
import hashlib
import json
from pathlib import Path

root=Path(__file__).resolve().parent
writer=root.parent/'writer'
attempt=root/'attempts'/sys.argv[1]
def sha(path):return hashlib.sha256(path.read_bytes()).hexdigest()
def load(path):return json.loads(path.read_text())
report=load(attempt/'report.json')
assert report['status']=='PASS' and report['unittest_methods']==26
assert not report['forbidden_native_process_network_attempts'] and report['native_Windows_Go_tests_executed']==0
current={str(p.relative_to(writer)):sha(p) for p in writer.rglob('*') if p.is_file() and not any(part in ('attempts','inherited-attempts','__pycache__') for part in p.relative_to(writer).parts)}
assert current==report['writer_sha256'],'writer changed since final reviewed snapshot'
request=load(writer/'request.json')
assert request['status']=='PREPARED_NOT_OPEN' and request['launch_authorized'] is False and request['independent_review_sha256'] is None
assert len(request['pins'])==85 and all(current[name]==value for name,value in request['pins'].items())
allowlist=load(writer/'public-files.json')
allfiles={str(p.relative_to(writer)):p for p in writer.rglob('*') if p.is_file()}
assert set(allowlist['files'])==set(allfiles)-{'public-files.json'} and len(allowlist['files'])==1206
for name,record in allowlist['files'].items():
    assert sha(allfiles[name])==record['sha256'] and allfiles[name].stat().st_size==record['bytes'],name
assert current['qualify_windows.py']=='2722d816a8cab1c0571e86230bc6ce620cc96f4310d2884800977d90a6fd4cda'
assert current['request.json']=='0414bca552032052d526f597881346a6a44464d174b5d9415000c5640e03a0d9'
assert current['workflow.yml']=='cabb3ec6a3338f6cd0f9a5eb6bdc6fa95d026d0666bb5fd2bebeecda5a629c20'
assert current['public-files.json']=='0ea43a4289d3b5e61a2636484e87382abd4ab7843e738f3470eb173cb778ca84'
attempts=[]
for folder in sorted((root/'attempts').iterdir()):
    value=load(folder/'report.json')
    attempts.append({k:value[k] for k in ('status','unittest_methods','failures','errors','skips')}|{'attempt':folder.name,'report_sha256':sha(folder/'report.json')})
findings={
 'status':'FINISHED_PREPARED_SOURCE_REVIEW_ONLY',
 'unresolved_source_blockers':[],
 'resolved_review_findings':[
  {'id':'V2-R1','observation':'Initial repair only rehashed formatter after discovery.','resolution':'Bound SDK go tool -n test2json now re-discovers exact cache origin before product runtime and finally; retained same-byte copy used for readiness/runtime.'},
  {'id':'V2-R2','observation':'Initial path/final checks omitted some parent reparse and same-byte alias cases.','resolution':'File/parent symlink/junction/reparse constraints enforced in formatter validation, phase helper and final mismatch accounting; fixed SDK files are regular and final aliases fail.'},
  {'id':'V2-R3','observation':'Initial readiness parsing allowed scalar failure modes and split diagnostics.','resolution':'Bounded16events/16KiB parser rejects scalar/malformed identities/lifecycle, split panic/fatal/race diagnostics, and labels product_tests=0.'},
  {'id':'V2-R4','observation':'Original one-buildinfo accounting conflicted with separate formatter metadata command.','resolution':'Final command accounting requires two buildinfo commands, three supported formatter discoveries, one separate readiness and exactly one product retained compile/runtime.'}
 ],
 'reviewer_fixture_history':[
  {'attempts':['001','002','003'],'failure':'Six fixed SDK executable expectation contradicted actual seven fixed files containing five executables.','resolution':'Root corrected inaccurate task wording: VERSION/go.env plus go/gofmt/compile/link/asm, with separately discovered formatter sixth executable overall. No invented SDK path.'},
  {'attempts':['004'],'failure':'Same-byte go.exe symlink was correctly rejected by earlier PATH binding before targeted regular-file gate.','resolution':'Synthetic alias fixture moved to asm.exe to exercise explicit regular gate. Final fixture preserves original expected rejection and adds final tools mismatch proof.'}
 ],
 'native_Windows_Go_tests_executed':0,
 'activation_authority':False,
 'final_attempt':attempt.name
}
with (root/'findings.json').open('x') as f:f.write(json.dumps(findings,indent=2)+'\n')
final={
 'status':'FINISHED_PREPARED_INDEPENDENT_SOURCE_REVIEW_NOT_NATIVE_ACCEPTANCE',
 'verdict':'No unresolved source blockers in the exact reviewed frozen V2 preparation snapshot.',
 'finalization_history':[{'attempt':'001','status':'BLOCKED_WRITER_DRIFT','final_files_written':False}],
 'final_attempt':attempt.name,'final_unittest_methods':report['unittest_methods'],'attempts':attempts,
 'writer_sha256':current,'public_allowlist_files':1206,'public_allowlist_sha256':current['public-files.json'],
 'final_report_sha256':sha(attempt/'report.json'),
 'request_pin_count':85,'request_status':'PREPARED_NOT_OPEN','launch_authorized':False,'independent_review_sha256_is_null':True,
 'native_Windows_Go_tests_executed':0,'native_or_process_or_network_actions':[],
 'source':{'main':'92e00eb4d805d62d62c84956b86c43b3b71a4350','main_tree':'4257381893b828d1a0e14989bb2c81bd3ca9cfcd','main_leaves':2711,'payloads':33,'preimages':15,'gofmt_payloads':32,'preserved_main_only':28,'pretrace_tree':'479486432b510561974c956a48d0ef79783bdd3a','final_tree':'711dadb7c09af8cb98a7990173c243b922cebc7c','final_leaves':2729,'trace_bytes':332920,'trace_sha256':'24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67','new_generation_commands':0,'freshness_commands':1},
 'original_failure':{'run':52104475708,'job':161112866171,'artifact':17975715245,'phase':'sdk_binding','candidate_assembled':False,'product_compilation_attempts':0,'product_runtime_attempts':0,'product_events':0,'four_original_native_controls_passed':True},
 'original_closure':{'head':'085cf9bc7c3a57c069a56940ccd5a3232e45eb6c','run':52110141070,'job':161130999938,'conclusion':'skipped','runner_id':None,'steps':[],'zero_execution':True},
 'formatter_review':{'fixed_SDK_files':7,'fixed_SDK_executables':5,'separate_derived_formatter_executables':1,'official_source_pins':5,'supported_discovery':'go tool -n test2json','discoveries_required':3,'private_retained_copy':True,'PE_SDK_passive_buildinfo_agreement_required':True,'original_cache_copy_source_phase_final_failure_hash_size_and_reparse_checks':True,'readiness_child_seconds':15,'readiness_event_max':16,'readiness_returned_output_max_bytes':16384,'readiness_product_tests':0},
 'selection_obligation':{'selected_roots':36,'actual_Windows_discovery':35,'PASS_roots':34,'PASS_subtests':37,'PASS_identities':71,'original_skip':1,'package_PASS':1,'terminal_events':73,'observed_native_V2_results':False},
 'preserved_pipeline':'Exact MAIN/source/index/Git/module bindings, normal config and buildvcs stamps, private sole-MAIN child commit, strict32gofmt/module/GoList, retained product PE metadata and passive decode/list/package-cwd runtime with unchanged root environment.',
 'limits':'Passive standard-library source/parser/injected boundary review only. No Go, SDK, Node, browser, wrapper, native DLL, controller entrypoint, retained artifact or workflow execution. Four original native JobObject controls do not prove new terminal-only branch coverage. Spawn-to-assignment window remains uncontained; cooperative capacity/output limits are not hard caps/reservations or hostile-host authentication.',
 'authority':'Root sole publisher/opener; only status/launch_authorized/independent_review_sha256 may change after exact freeze matching. This review grants no launch or formal approval.',
 'holds':'Global codex owner ACTIVE/workers_finished=false/xSyncUNRECONCILED and all SEC026/GOV021/177defaults/15future/SDKgov/CPS/mail/privacy and existing holds unchanged. No main adoption, integration, E2E, full-suite, race, other-platform, formal/protection or deployment acceptance.'
}
with (root/'independent-review.json').open('x') as f:f.write(json.dumps(final,indent=2)+'\n')
text='''FINISHED — independent V2 preparation source review complete with no unresolved source blockers in the frozen snapshot. Request remains PREPARED_NOT_OPEN/false/null. Root retains sole publication and opening authority.

Final guarded attempt006:26 Python methods, zero failures/errors/skips and zero attempted process/native-library/network actions. No Go/SDK/Node/browser/wrapper/native DLL/controller entrypoint/artifact/workflow execution occurred. All six independent attempts, including four failed fixture attempts, remain immutable with source snapshots, RAW and reports. Attempts001–003 exposed inaccurate six-fixed-executable task wording; root corrected the count to five fixed executables plus one separately derived formatter. Attempt004 correctly reached PATH alias rejection before its intended regular-file gate; the fixture moved to asm.exe without weakening rejection.

Independent Git-object reconstruction confirms MAIN425738/2711, preTRACE479486 and final711dad/2729 from33 payloads/15 preimages,28 preserved main-only paths and exact332920-byte TRACE. Product source remains byte-identical. New generation0/freshness1. Seven fixed SDK files consist of VERSION/go.env and go/gofmt/compile/link/asm; the sixth executable overall is the separately discovered, retained formatter. The final85 mandatory pins and full1206-file public allowlist were rehashed. A prior finalization refused writer drift from the root-authorized literal-command accounting correction; its script and receipt are retained in finalization-attempts/001.

The formatter repair uses supported bound-SDK go tool -n test2json, five official source pins and actual SDK-source comparison, original cache/private copy PE/hash/size binding, SDK/passive buildinfo agreement, strict local/nonreparse path checks, three actual discoveries and separate15s/16event/16KiB functional readiness with product_tests=0. Synthetic negatives cover malformed paths, aliases, bounds, wrong native metadata, source/copy changes, same-byte reparse final mismatches, rediscovery identity/root context and readiness exclusion from product failure accounting. Existing phase/final/failure integrity and complete original RAW/receipts remain required.

Original run52104475708/job161112866171/artifact17975715245 failed in SDK binding before candidate assembly or product work. Four original native controls passed; no product compilation/runtime/events occurred. Actual original closure085cf9bc/run52110141070/job161130999938 was skipped with null runner and zero steps before V2. Neither original controls nor local synthetic tests qualify V2 native product tests or new terminal-only runtime branches.

Native Windows2022/Go1.26.12/CGO0 normal qualification remains unexecuted:35 discovered roots,71 PASS identities, original skip and package PASS=73 terminals are obligations. Root module/Git/config/stamp/private child commit, strict32gofmt/module/GoList and retained product PE/list/package-cwd runtime gates remain. Assignment window remains uncontained; resource/output checks are cooperative. Global ownership, xSync and all existing policy/privacy/governance holds remain unchanged. No adoption, integration or formal/full-suite/native acceptance follows from this review.
'''
with (root/'independent-review.md').open('x') as f:f.write(text)
assert not forbidden
manifest={str(p.relative_to(root)):{'bytes':p.stat().st_size,'sha256':sha(p)} for p in root.rglob('*') if p.is_file() and p.name!='reviewer-manifest.json'}
with (root/'reviewer-manifest.json').open('x') as f:f.write(json.dumps(manifest,indent=2,sort_keys=True)+'\n')
print(json.dumps({'status':final['status'],'review_sha256':sha(root/'independent-review.json'),'reviewer_manifest_sha256':sha(root/'reviewer-manifest.json'),'final_report_sha256':final['final_report_sha256'],'request_sha256':current['request.json'],'controller_sha256':current['qualify_windows.py'],'workflow_sha256':current['workflow.yml'],'allowlist_sha256':current['public-files.json'],'attempts':len(attempts),'methods':26}))
