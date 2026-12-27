"""Offline review; arguments are extracted folder, original ZIP and full UTF8 log."""
import ast,collections,hashlib,json,runpy,stat,sys,zipfile
sys.dont_write_bytecode=True
attempts=[]
def audit(event,args):
 if event in {"subprocess.Popen","os.system","os.fork","os.forkpty","os.posix_spawn","os.posix_spawnp","pty.spawn"} or event.startswith(("os.exec","os.spawn")):
  attempts.append(event);raise AssertionError("native review forbids children")
sys.addaudithook(audit)
from pathlib import Path
R=Path(__file__).resolve().parent;P=R/'profile';N=Path(sys.argv[1]);Z=Path(sys.argv[2]);L=Path(sys.argv[3]);read=lambda p:json.loads(p.read_text());sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest();checks=[]
def ck(x,s):
 if not x:raise AssertionError(s)
 checks.append(s)
def fp(p):return {'path':str(p),'bytes':p.stat().st_size,'sha256':sha(p)}
run=read(R/'native-run.json');jobs=read(R/'native-jobs.json');jobs2=read(R/'native-jobs-page2.json');arts=read(R/'native-artifacts.json');arts2=read(R/'native-artifacts-page2.json')
ck(run['id']==52061929691 and run['head_sha']=='a1424408b2eacee9dafe1a71a9144efd9a2ac819' and run['run_attempt']==1 and run['status']=='completed' and run['conclusion']=='success','actual terminal API exact run/head/attempt success')
ck(run['head_branch']=='automation/circula-coordinator' and run['path']=='.github/workflows/circula-backup216-unknown-links-macos.yml' and run['event']=='push' and run['display_title']=='Qualify isolated PR216 unknown-link repair macOS 20261226' and run['repository']['full_name']=='djshellshoxxx/circula','API exact branch/workflow/launchmessage/repository')
ck(run['head_commit']['tree_id']=='48a9257212527a28cfc99d8666f78c2d4cb777ef' and run['head_commit']['id']==run['head_sha'],'actual launchtree exact API')
ck(jobs['total_count']==jobs2['total_count']==1 and len(jobs['jobs'])==1 and jobs2['jobs']==[],'one job with empty second API page')
job=jobs['jobs'][0];ck(job['id']==160976741446 and job['run_id']==run['id'] and job['run_attempt']==1 and job['head_sha']==run['head_sha'] and job['status']=='completed' and job['conclusion']=='success' and job['labels']==['macos-15-intel'],'actual macOSIntel job exact run/head/attempt/terminal binding')
ck(all(x['status']=='completed' and x['conclusion']=='success' for x in job['steps']),'all native job steps terminal success')
ck(arts['total_count']==arts2['total_count']==1 and len(arts['artifacts'])==1 and arts2['artifacts']==[],'one artifact with empty second API page')
artifact=arts['artifacts'][0];ck(artifact['id']==17957067599 and artifact['name']=='backup216-unknown-links-macos-52061929691-1' and not artifact['expired'] and artifact['workflow_run']['id']==run['id'] and artifact['workflow_run']['head_sha']==run['head_sha'],'actual artifact ID/name/run/head notexpired')
ck(Z.stat().st_size==artifact['size_in_bytes']==2195932 and 'sha256:'+sha(Z)==artifact['digest']=='sha256:c92ba8664d915b03ad820ccbc628860e9df3d7d197be9b86e6b343922f09bea7','original ZIP independently hashes exact API digest/bytes')
ck(sha(R/'executed-request.json')=='ff4b545e185befe402d5fb0280d03499e50946a37c4bf295411e91609f55a625','executed OPEN request exact reviewed launch snapshot')
logtext=L.read_text(encoding='utf-8-sig');ck('##[group]Operating System' in logtext and 'macOS' in logtext and '15.8.3' in logtext and '24H241' in logtext and 'Image: macos-15' in logtext and 'Version: 20261215.0925.1' in logtext,'actual job metadata identifies macOS15.8.3/build24H241 image20261215.0925.1; no kernel inference')
with zipfile.ZipFile(Z) as z:
 infos=z.infolist();names=[i.filename for i in infos];ck(len(names)==len(set(names)),'unique ZIP names');ck(z.testzip() is None,'all ZIP CRCs valid')
 for i in infos:
  q=Path(i.filename);ck(not q.is_absolute() and '..' not in q.parts and not stat.S_ISLNK(i.external_attr>>16),'safe ZIP member: '+i.filename)
  if i.is_dir():continue
  p=N/q;ck(p.read_bytes()==z.read(i),'exact archive extraction bytes: '+i.filename);ck(stat.S_IMODE(p.stat().st_mode)==0o600,'private0600 file: '+i.filename)
manifest=read(N/'evidence-manifest.json');ck(set(manifest)=={str(p.relative_to(N)) for p in N.rglob('*') if p.is_file()}-{'evidence-manifest.json'},'native internal manifest covers exact archive files except self')
for name,v in manifest.items():
 p=N/name;ck(p.stat().st_size==v['bytes'] and sha(p)==v['sha256'],'native internal manifest exact '+name)
res=read(N/'result.json');ck(res['candidate_tree']=='801bffd8d25ba35a7e30454c21bdae743f8e6476','actual candidate801b');ck(res['baseline_head']=='6e7c999b7c02ff4f3f85256b68235c8f923a921f' and res['runner_local_only'] and not res['published'],'original source head/local-onlycandidate')
ck(res['native_go_test_commands_attempted']==3,'3go-test invocations includes1compile+2selections')
m=runpy.run_path(str(P/'qualify.py'),run_name='passive_review_only');rc=read(N/'receipts.json');ck(len(rc)==res['commands'],'receipt count agrees actual result');raw=0;stderr=0
for i,x in enumerate(rc):
 ck(x['group_empty_confirmed'] and not x['cleanup_errors'],'process cleanup success: '+str(i))
 for stream in ['stdout','stderr']:
  p=N/x[stream]['file'];ck(p.stat().st_size==x[stream]['bytes'] and sha(p)==x[stream]['sha256'],'complete RAW binding: '+str(i)+'/'+stream);raw+=p.stat().st_size
 stderr+=x['stderr']['bytes']
controls=read(N/'native-controls-summary.json');ck(controls['status']=='PASS_FOUR_NATIVE_PROCESS_GROUP_CONTROLS' and len(controls['controls'])==4,'4native process-group controls')
for c in controls['controls']:
 x=rc[c['receipt']];ck((x['exit'],x['ok'])==((0,True) if c['kind'] in ['positive','descendant'] else (-15,False)),'native control expected exit: '+c['kind']);ck(x['accepted_expected_control']==(c['kind'] in ['deadline','output']),'native expected abort label: '+c['kind'])
product=[x for x in rc if x['control'] is None];ck(len(product)==len(rc)-4 and all(x['exit']==0 and x['ok'] for x in product),'all product/controller commands exit0')
env=read(N/'environment.json');ck(env['CGO_ENABLED']=='1' and env['GOFLAGS']=='-buildvcs=true -mod=readonly -p=2','CGO1/module readonly/stamping flags');ck(env['GIT_DIR']==env['GIT_WORK_TREE']+'/.git' and env['GIT_INDEX_FILE']==env['GIT_DIR']+'/index','explicit actual Git checkout and index');ck(all(x['cwd']==env['GIT_WORK_TREE'] for x in rc),'all child cwd exactsource')
base=read(N/'baseline-before-manifest.json');cand=read(N/'candidate-before-manifest.json');ck(len(base)==2703 and len(cand)==2714,'actual2703to2714 source paths')
expected={k:v['sha256'] for k,v in base.items()}
for dest,name,key in m['PAYLOADS']:expected[dest]=sha(P/name)
ck(expected=={k:v['sha256'] for k,v in cand.items()},'all22payload/full2714source SHA composition')
for f in N.glob('candidate-*-manifest.json'):ck(read(f)==cand,'candidate snapshot stable: '+f.name)
final=read(N/'final-integrity.json');ck(not final['inputs_mismatches'] and not final['tools_mismatches'] and not final['source_mismatches'],'final integrity mismatch lists empty');ck(set(final['source'])==set(cand) and all(v['sha256']==cand[k]['sha256'] and v['bytes']==cand[k]['bytes'] and v['executable']==(cand[k]['git_mode']=='100755') for k,v in final['source'].items()),'final full source SHA-size-executable metadata stable across distinct schema')
inputs=list((N/'inputs').iterdir());ck(len(inputs)==39,'39archived binding files incl27inputs+actualworkflow+11preimages')
for f in inputs:
 target=P/'preimages'/f.name.removeprefix('baseline-') if f.name.startswith('baseline-') else R/'executed-request.json' if f.name=='request.json' else P/'workflow.yml' if f.name=='actual-workflow.yml' else P/f.name
 ck(f.read_bytes()==target.read_bytes(),'archived source/input/preimage exact: '+f.name)
ck(len(final['inputs'])==27 and len(final['tools'])==6,'stable27receiptinputs/SDK6')
for name,v in final['inputs'].items():ck(v['sha256']==sha(N/'inputs'/name),'final input hash: '+name)
a=read(N/'tools-before.json');b=read(N/'tools-after.json');ck(a['sdk']==b['sdk'] and a['goenv']==b['goenv'],'SDK6 andGoenv pre/post stable');ck(a['controller_sha256']==sha(P/'qualify.py'),'executed controller source-bound');ck(b['inputs']=={k:v['sha256'] for k,v in final['inputs'].items()},'afterinput map agrees final')
ck(a['goenv']['GOMOD']==env['GIT_WORK_TREE']+'/go.mod' and a['goenv']['GOVERSION']=='go1.26.12' and a['goenv']['GOOS']=='darwin' and a['goenv']['GOARCH']=='amd64','nativeSDK/source modulebinding')
ck(a['host_uname']['sysname']=='Darwin' and a['host_uname']['machine']=='x86_64' and a['machine']=='x86_64' and isinstance(a['python'],str),'explicit direct DarwinIntel kernel/Python metadata; no macOS patch inference')
ck('host_platform' not in a and 'mac_ver' not in a,'no implicit platform subprocess metadata archive fields')
observations=[json.loads(line) for line in (N/'capacity-observations.jsonl').read_text().splitlines()]
ck(len(observations)>=2,'bounded vm_stat admission/runtime observations retained')
for i,o in enumerate(observations):
 ck(o['command']==['/usr/bin/vm_stat'] and o['exit']==0 and not o['stderr'] and o['error'] is None and len(o['stdout'].encode('ascii'))<=65536,'bounded cooperative vm_stat observation valid '+str(i))
 parsed=m['parse_vm_stat'](o['stdout'].encode('ascii'));ck(parsed['memory']==(parsed['page_counts']['Pages free']+parsed['page_counts']['Pages inactive'])*parsed['page_size'],'native free+inactive heuristic exact '+str(i))
admission=read(N/'admission.json');ck(admission['disk']>=1<<30 and admission['memory']>=7<<29 and admission['memory_metric']=='free+inactive page-count heuristic; not MemAvailable, immediate availability, or reservation','admission threshold and heuristic label exact')
ck(not any(x['command']==['/usr/bin/vm_stat'] for x in rc),'capacity observation subprocess explicitly outside product process groups')
commit=read(N/'candidate-commit.json');ck(commit['head']==res['candidate_head'] and commit['parent']==res['baseline_head'] and commit['tree']==res['candidate_tree'] and commit['source_clean'] and commit['buildvcs'],'runner-local source parent/tree/clean/stamping')
required=set(m['SELECTED_TESTS'])|set(m['REQUIRED_SUBTESTS']);ck(len(required)==58,'frozen58required test/subidentities')
summ=[];tests=[x for x in product if x['command'][:2]==['go','test']];comp=[x for x in tests if '-c' in x['command']];sels=[x for x in tests if '-json' in x['command']];ck(len(tests)==3 and len(comp)==1 and len(sels)==2 and '-race' not in comp[0]['command'],'exact1compile+2JSON selections');ck(comp[0]['command'][comp[0]['command'].index('-o')+1]==env['GOCACHE']+'/qualified.test' and not env['GOCACHE'].startswith(env['GIT_WORK_TREE']+'/'),'compile output exactprivatecache outside sourcecheckout')
ck(comp[0]['command']==['go','test','-c','-o',env['GOCACHE']+'/qualified.test','./cmd/circula'],'compile exact private cache command')
for x in sels:
 pattern='^('+'|'.join(m['SELECTED_TESTS'])+')$';expected_cmd=['go','test']+(['-race'] if '-race' in x['command'] else [])+['-json','-count=1','-p=2','-parallel=2','-timeout=14m','-run',pattern,'./cmd/circula'];ck(x['command']==expected_cmd,'exact frozen selected command '+('race' if '-race' in x['command'] else 'normal'))
 events=[json.loads(l) for l in (N/x['stdout']['file']).read_text().splitlines()];passes=[e['Test'] for e in events if e['Action']=='pass' and e.get('Test')];ck(len(passes)==len(set(passes))==58 and set(passes)==required,'exact58unique PASS '+('race' if '-race' in x['command'] else 'normal'));ck(not any(e['Action'] in ['skip','fail'] for e in events),'no skip/fail');ck(sum(e['Action']=='pass' and not e.get('Test') for e in events)==1,'one package PASS');m['RECEIPTS'][:]=[x];validated=m['validate_pass_events']((N/x['stdout']['file']).read_text(),m['SELECTED_TESTS'],x['exit'],True);summary=read(N/('race-summary.json' if '-race' in x['command'] else 'normal-summary.json'));ck(summary['terminal_count_including_package']==59 and summary['top_level_tests']==27 and summary['subtests']==31,'mode summary27roots31subs59terminals');summ.append({'mode':'race' if '-race' in x['command'] else 'normal','GoJSONevents':len(events),'test_subPASS':58,'packagePASS':1,'terminal_events':59})
ck(sorted(s['mode'] for s in summ)==['normal','race'],'one actual normal/one race')
g=read(N/'native-go-list.json');m['validate_go_list'].__globals__['SOURCE']=Path(env['GIT_WORK_TREE']);m['validate_go_list'](g);ck(True,'actualGoList supportedhelper andDarwin sources/unknownWindows exclusions')
gofmt=[x for x in product if Path(x['command'][0]).name=='gofmt'];ck(len(gofmt)==1 and gofmt[0]['command'][1]=='-l' and len(gofmt[0]['command'][2:])==22 and gofmt[0]['stdout']['bytes']==gofmt[0]['stderr']['bytes']==0,'actual strict all22gofmt clean no diagnostic repair')
ck(any(x['command']==['go','build','-p=1','modernc.org/sqlite'] for x in product),'actual serial SQLite dependency warmup preserved')
ck(res['native_go_test_events_started'] and res['native_go_test_started_events']==116 and res['native_controller_executed'] and res['retention_tests_executed'] and not res['packaged_application_started'],'actual58identities executed eachmode;116 starts are not116independent tests')
ck(res['race_requested'] is True and not stderr,'race requested and every archived stderr stream empty')
ck(not attempts,'zero actual child attempts during offline artifact review')
# Printed receipts in the full job log are independently matched to archive records.
printed=[]
for line in L.read_text(encoding='utf-8-sig').splitlines():
 i=line.find('{')
 if i<0:continue
 try:v=json.loads(line[i:])
 except (ValueError,TypeError):continue
 if isinstance(v,dict) and all(k in v for k in ['command','stdout','stderr','group_empty_confirmed']):printed.append(v)
ck(printed==rc,'all printed native receipts match full archive order and values')
report={'decision':'APPROVED_SELECTED_NATIVE_MACOS_INTEL_NORMAL_RACE','formal_acceptance':False,'source_adopted':False,'candidate':res['candidate_tree'],'native_result':res,'native_summaries':summ,'receipts':len(rc),'product_exit0':len(product),'controls':4,'completeRAWfiles':len(rc)*2,'completeRAWbytes':raw,'stderr_bytes':stderr,'archive':fp(Z),'archive_members':len(infos),'own_script':fp(Path(__file__)),'API_files':{p.name:fp(p) for p in [R/'native-run.json',R/'native-jobs.json',R/'native-jobs-page2.json',R/'native-artifacts.json',R/'native-artifacts-page2.json']},'full_utf8_log':fp(L),'archived_bindings':39,'source_baseline_paths':2703,'source_candidate_paths':2714,'source_inputs':27,'sdk_components':6,'API':{'run':52061929691,'job':160976741446,'artifact':17957067599,'attempt':1,'launch':run['head_sha'],'digest':artifact['digest']},'host_metadata':{'Python':a['python'],'kernel_uname':a['host_uname'],'macOS_from_joblog':'15.8.3/build24H241','image_from_joblog':'macos-15/20261215.0925.1'},'capacity_observations':len(observations),'reviewer':'/root/current_macos_review','worker_finished':False,'real_child_attempts':attempts,'files':{str(p.relative_to(N)):fp(p) for p in N.rglob('*') if p.is_file()},'checks':checks,'check_count':len(checks),'limits':['ExactselectedmacOSIntelGo1.26.12CGO1normal/race only; actualunknownOSfallback andWindows/Linux/fullsuite/formal/protection/main/adoption notqualified.','Hostfullsource/SDK6boundaryhashes plus independentarchivedbytes/metadata/RAW, notlocalfullunarchivedsource/allSDKrehash orcontinuousmonitoring. Cachesexcluded; encodedtestbinarybuildinfo notseparatelyextracted.','OriginalPOSIXprocessgroup/cooperativecapacity-outputpolling bounds persist: noreservation/hardRSSoutputcap/wholehostaudit/universalescapecontainment.']}
# Do not duplicate full source hash maps into the independent report.
(R/(Path(__file__).stem+'.json')).write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({'decision':report['decision'],'checks':len(checks),'receipts':len(rc),'RAWbytes':raw,'stderr':stderr,'summaries':summ}))
