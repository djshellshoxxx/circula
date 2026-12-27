"""Passive final document/local closure review; no source runtime import or children."""
import ast,hashlib,json,sys
from pathlib import Path
R=Path(__file__).resolve().parent;P=R/'profile';N=R/'native';checks=[];attempts=[]
read=lambda p:json.loads(p.read_text());sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest()
def fp(p):return {'path':str(p),'bytes':p.stat().st_size,'sha256':sha(p)}
def ck(ok,label):
 if not ok:raise AssertionError(label)
 checks.append(label)
def audit(event,args):
 if event in {'subprocess.Popen','os.system','os.fork','os.forkpty','os.posix_spawn','os.posix_spawnp','pty.spawn'} or event.startswith(('os.exec','os.spawn')):
  attempts.append(event);raise AssertionError('final review forbids child creation')
sys.addaudithook(audit)
e=read(R/'evidence.json');nativepath=R/'review-native-20261226T2116Z.json';n=read(nativepath);r=read(R/'root-artifact-checks.json');doc=(R/'README.md').read_text();mode=read(R/'source-mode-map.json')
ck(n['decision']=='APPROVED_SELECTED_NATIVE_MACOS_INTEL_NORMAL_RACE','independent selected native macOS result accepted')
for k,v in {'run':52061929691,'job':160976741446,'attempt':1,'candidate':'801bffd8d25ba35a7e30454c21bdae743f8e6476','compile_commands':1,'JSON_test_selections':2,'go_test_invocations_including_compile':3,'normal_race_same_test_sub_PASS_identities':58,'terminal_each_mode_including_package':59,'skips_failures':0,'payloads':22,'archived_input_bindings':39,'original_preimages':11,'SDK_components_stable':6,'encoded_testbinary_buildinfo_separately_extracted':False}.items():ck(e[k]==v,'final evidence exact '+k)
ck(e['ZIP']['sha256']==n['archive']['sha256'] and e['ZIP']['bytes']==n['archive']['bytes'] and e['ZIP']['members']==n['archive_members'],'evidence original ZIP binds native review')
ck(e['private_full_UTF8_log']['sha256']==n['full_utf8_log']['sha256'] and e['private_full_UTF8_log']['bytes']==n['full_utf8_log']['bytes'],'fullUTF8log exact summary')
ck(e['counts']==r and r['receipts']==n['receipts'] and r['RAW_bytes']==n['completeRAWbytes'] and r['ordinary_commands_exit0']==n['product_exit0'] and r['RAW_streams']==n['completeRAWfiles'] and not r['stderr'],'root/native RAW and receipt counts agree')
manifest=read(R/'native-evidence-manifest.json');ck(len(manifest)==n['archive_members'],'root native manifest archive count agrees')
for v in manifest:
 p=N/v['path'];ck(p.stat().st_size==v['bytes'] and sha(p)==v['sha256'],'root independent archived member exact '+v['path'])
opened=read(R/'executed-request.json');closed=read(P/'request.json');prepared=read(P/'prepared-request.json')
ck(sha(R/'executed-request.json')=='ff4b545e185befe402d5fb0280d03499e50946a37c4bf295411e91609f55a625','immutable executed OPENff4b preserved')
ck(sha(P/'prepared-request.json')=='20b1ecd2aed29b2e2228c6013718571c949716a04c50088122562bb60ba2fda7' and prepared['status']=='PREPARED_NOT_OPEN' and not prepared['launch_authorized'],'original prepared snapshot20b1 preserved')
ck(opened==dict(prepared,status='OPEN',launch_authorized=True),'OPEN differs prepared only two authorized admission fields')
expected=dict(opened,status='CLOSED',launch_authorized=False,closed_after_run=52061929691,closed_after_attempt=1,closure_scope=closed['closure_scope']);ck(closed==expected,'latest request only authorized closed delta')
pins=[('qualify.py','controller_sha256'),('workflow.yml','workflow_sha256'),('native_controls.py','native_controls_sha256'),('candidate.json','candidate_sha256')]
spec=read(P/'candidate.json')
for name,h in spec['payloads'].items():ck(sha(P/name)==h,'frozen source payload still exact '+name)
for name,key in pins:ck(sha(P/name)==opened[key]==closed[key],'frozen control input still exact '+name)
ck(len(spec['payloads'])==22 and len(spec['preimages'])==11,'all22Go11originalpreimages remain')
for name,h in spec['preimages'].items():ck(sha(P/'preimages'/name)==h,'frozen original preimage still exact '+name)
a=(P/'workflow.yml').read_text();b=(R/'closure-workflow.yml').read_text();needle="    if: github.repository == 'djshellshoxxx/circula'";ck(b==a.replace(needle,"    if: github.sha == 'a1424408b2eacee9dafe1a71a9144efd9a2ac819' && github.repository == 'djshellshoxxx/circula'"),'closure exact one-line launchSHA guard only')
ck(mode['candidate_tree']==e['candidate'] and mode['paths']==2714 and not mode['source_adopted'] and not mode['full_PR_qualified'] and not mode['main_qualified'],'source-mode map precise unadopted801b2714 scope')
linux,windows,mac=mode['modes'];ck(linux['normal']==linux['race']=='SELECTED_PASS' and linux['unique_test_sub_ids_per_mode']==58 and linux['run']==52053202063 and linux['job']==160948863057 and linux['artifact']==17953123164,'priorLinux58permode remains precisely bound')
ck(windows['normal']=='SELECTED_PASS' and windows['race']=='UNEXECUTED' and windows['unique_test_sub_PASS_ids']==67 and windows['original_skip']==windows['Unix_build_exclusion']==1 and windows['run']==52059264725 and windows['job']==160968238293 and windows['artifact']==17955803001,'priorWindows67+originalskip/Unixexclusion scope exact')
ck(mac['normal']==mac['race']=='SELECTED_PASS' and mac['CGO']==1 and mac['run']==52061929691 and mac['job']==160976741446 and mac['unique_test_sub_ids_per_mode']==58 and mac['artifact']==e['artifact'],'newmacOS58permode exactnative run/artifact')
ck(len(mode['unqualified'])==5 and 'Actual !unix && !windows fallback runtime' in mode['unqualified'] and 'Windows race' in mode['unqualified'] and 'Full required intended PR combination' in mode['unqualified'] and 'Formal review/protection/main integration' in mode['unqualified'],'unqualified fallback/fullsuite/composition/main distinctions retained')
for marker in ['UNADOPTED','free+inactive','HEURISTIC','escapingdescendantsUNCONTAINED','nohardRSS','hostreservation','NOTcontinuous','nottransfer','currentmain','encodedtestbinarybuildinfoNOTseparatelyextracted','Actualownerretainsadoption']:
 ck(marker.lower() in doc.lower(),'README scope/capacity/ownership marker '+marker)
ck('Only this genuinely new reviewed profile was opened; latest request is now closed' in doc,'README latest closure tense accurate')
ck(not attempts,'zero child attempts in passive final review')
files=[R/'README.md',R/'evidence.json',nativepath,R/'root-artifact-checks.json',R/'native-evidence-manifest.json',R/'executed-request.json',P/'prepared-request.json',P/'request.json',P/'workflow.yml',R/'closure-workflow.yml',R/'source-mode-map.json']
report={'decision':'APPROVED_FINAL_DOC_AND_LOCAL_CLOSURE_SOURCE','native_decision':n['decision'],'worker_finished':True,'no_known_blockers':True,'formal_acceptance':False,'source_adopted':False,'reviewer':'/root/current_macos_review','check_count':len(checks),'checks':checks,'real_child_attempts':attempts,'own_script':fp(Path(__file__)),'files':{str(p.relative_to(R)):fp(p) for p in files},'limits':['Agent review not formal/protection/adoption/main approval. Native acceptance exact selectedmacOSIntelCGO1normal/race801b58identities each only.','Other source-mode entries represent their earlier independent precise archived selections; no combined aggregate/formal/fullsuite/actualunknownfallback qualification.','Local closure source reviewed. Root retains fresh ownership/whole state/main/PR headbase/protection and guarded publication/postreadback duties. Actual metadata-only closure zeroexecution must be verified separately after publication, not second nativequalification.']}
p=R/(Path(__file__).stem+'.json');p.write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({'decision':report['decision'],'checks':len(checks),'report':fp(p)}))
