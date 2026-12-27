"""Independent final docs/local-closure review; no new native execution."""
from pathlib import Path
import hashlib,json
R=Path(__file__).resolve().parent;P=R/'profile';N=R/'native'
load=lambda p:json.loads(p.read_text());sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest()
checks=[]
def check(ok,label):
 assert ok,label;checks.append(label)
def pin(p):return {'path':str(p),'bytes':p.stat().st_size,'sha256':sha(p)}
e=load(R/'evidence.json');report=load(R/'review-native.json');root=load(R/'root-artifact-checks.json');res=load(N/'result.json');s=load(N/'normal-summary.json');a=load(R/'artifact-download.json')
check(report['decision']=='APPROVED_SELECTED_NATIVE_WINDOWS_NORMAL_ATTEMPT1' and load(R/'review-native-checks.json')['count']==1124,'frozen native review accepted1124 checks')
check((e['run'],e['job'],e['artifact'],e['attempt'])==(52059264725,160968238293,17955803001,1),'evidence exact run/job/artifact/attempt')
check(e['candidate']==report['candidate_tree']==res['candidate_tree']=='801bffd8d25ba35a7e30454c21bdae743f8e6476' and e['runner_local_commit']==res['runner_local_commit'],'source candidate/ephemeral runner identity')
check(e['ZIP']==a,'evidence originalZIP metadata exact')
check(e['private_full_UTF8_log']['bytes']==(R/'native-job.log').stat().st_size and e['private_full_UTF8_log']['sha256']==sha(R/'native-job.log') and e['private_full_UTF8_log']['lines']==len((R/'native-job.log').read_text().splitlines()),'evidence full private log exact bytes/hash/lines')
check(e['counts']==root and root['summary']==s,'root/evidence/native summary agreement')
check((s['applicable_top_pass'],s['subtest_pass'],s['pass_test_identities'],s['skip_test_identities'],s['package_pass'],s['terminal_events'])==(30,37,67,1,1,69),'exact67 testsubPASS plusoriginalskip+pkg69term')
check(e['archived_inputs']==31 and e['original_preimages']==11 and e['total_bindings']==42 and e['Go_payloads']==22 and e['modified']==e['added']==11,'evidence source/input accounting')
check(e['native_Go_test_compile_commands']==1 and e['native_JSON_normal_test_commands']==1 and e['GoJSONevents']==278,'compile and one normal JSON accounting')
check(e['host']==load(N/'host.json'),'explicit host Python/native Windows fields exact')
rs=load(N/'receipts.json');controls=load(N/'native-controls/controls.json');allrs=rs+list(controls.values());rawbytes=sum(x[k]['bytes'] for x in allrs for k in ['stdout','stderr'])
check(root['ordinary_commands_exit0']==29 and root['native_helpers']==4 and root['receipts']==33 and root['RAW_files']==66 and root['RAW_bytes']==rawbytes==491242,'all33receipt/66RAW byte accounting exact')
check(root['runtime_seconds']==res['seconds'],'runtime seconds bound to artifact')
check(root['resource_min_observations']['disk_bytes']==min(x['minima']['disk'] for x in allrs) and root['resource_min_observations']['memory_bytes']==min(x['minima']['memory'] for x in allrs),'resource minima observed not guessed')
check(root['stderr']==[{'receipt':'command-007/receipt.json','bytes':rs[7]['stderr']['bytes'],'lines':len((N/'command-007/stderr.raw').read_text().splitlines())}] and root['stderr'][0]['bytes']==2833 and root['stderr'][0]['lines']==22,'only22LFCRLFwarnings2833B source-mapped')
manifest=load(R/'native-evidence-manifest.json');check(len(manifest)==165,'complete165member root manifest')
for item in manifest:
 p=N/item['path'];check(p.is_file() and p.stat().st_size==item['bytes'] and sha(p)==item['sha256'],'root manifest member '+item['path'])
executed=load(R/'executed-request.json');prepared=load(P/'prepared-request.json');closed=load(P/'request.json')
check(executed==load(N/'inputs/request.json') and executed=={**prepared,'status':'OPEN','launch_authorized':True},'immutable executed OPEN matches archive only2authorized openingfields')
allowed={'closed_after_run','closed_after_attempt','closure_scope'}
check(set(closed)==set(executed)|allowed and {k:v for k,v in closed.items() if k not in allowed}=={**executed,'status':'CLOSED','launch_authorized':False},'latestCLOSED request permitted2statusfields+closure metadata only')
check(closed['closed_after_run']==52059264725 and closed['closed_after_attempt']==1,'closed after exact terminal attempt')
for name,h in executed['input_sha256'].items():check(sha(P/name)==h,'frozen current input '+name)
workflow=(P/'workflow.yml').read_bytes();closure=(R/'closure-workflow.yml').read_bytes();expected=workflow.replace(b'    if: github.event.head_commit.message ==',b"    if: github.sha == '7f008e5d863942fe9954eac690b337045182e759' && github.event.head_commit.message ==")
check(closure==expected and closure!=workflow,'closure template ONLY exactlaunchSHA prepend')
check(sha(R/'closure-workflow.yml')=='2409d3ac73654daff5f451616b8f2e7d04d7c525f5d94f192d7afcd702e37c33','exact reviewed closure template hash')
check(workflow==(N/'inputs/actual-workflow.yml').read_bytes(),'executed workflow immutable')
readme=(R/'README.md').read_text()
for text in ['UNADOPTED','NORMAL ONLY','67unique testsubPASS','NOT69passedtests','Originalskip remainsUNQUALIFIED','Notactualunknownfallback/Mac/race/fullsuite','2833Bstderr22','NOTallstderr0/printedlogreceiptequalityclaim','encodedtestbinarybuildinfoNOTseparatelyextracted','observationsNOTreservations','Popen→JobObjectassignmentwindowUNCONTAINED','actualmetadata-onlyzeroexecutionclosure verifiedseparatelyafterpublication','GuardsdoNOTauthorize/revokehistoricalmanualreruns','fullrequiredCI/native/formal/protection','protection403UNKNOWN','Reviewer\'sfirstsuccessful138checkreport/mocklog overwrittenNOTretained/reconstructed','003all29pins','all22Go+11preimages byteexactLinux']:
 check(text in readme,'README accurate required scope/bound marker '+text)
check('LatestownrequestCLOSED' in readme and 'latestrequestnowclosed' in readme,'latest local closure description consistent')
check('not source acceptance' not in readme,'no contradictory source status phrasing')
files=[R/'README.md',R/'evidence.json',R/'root-artifact-checks.json',R/'native-evidence-manifest.json',P/'request.json',R/'executed-request.json',P/'workflow.yml',R/'closure-workflow.yml',R/'review-native.json',R/'review-native-checks.json',R/'review-prelaunch.json',R/'review-writer-runs.json',P/'profile-notes.json']
x={'decision':'APPROVED_FINAL_DOC_AND_LOCAL_CLOSURE_SOURCE','native_decision':report['decision'],'worker_finished':True,'no_known_blockers':True,'formal_acceptance':False,'source_adopted':False,'checks':checks,'check_count':len(checks),'files':{str(p.relative_to(R)):pin(p) for p in files},'own_script':pin(Path(__file__)),'limits':['Offline finaldoc/localclosure source review only; no extra native/Go/SDK/runtime execution.','Actual guarded publication, fresh ownership/heads/whole-state preservation, readbacks and postpublication zero-execution workflow metadata remain root responsibilities; no independent publication or merge claim.','Native selected WindowsCGO0normal only; actual unknown fallback/Mac/race/fullsuite/formal/protection/main/adoption not qualified.','Reviewer firstsuccessful138checklog/report not retained/reconstructed; final334/35mock run002 retained. Writer3capturedRAW sets intact with smaller001/002snapshots andfull00329pins.']}
(R/'review-final.json').write_text(json.dumps(x,indent=2)+'\n');print(json.dumps({'decision':x['decision'],'checks':len(checks),'bytes':(R/'review-final.json').stat().st_size,'sha256':sha(R/'review-final.json')}))
