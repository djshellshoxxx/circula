#!/usr/bin/env python3
"""Offline independent prelaunch review; no native child execution permitted."""
import ast, copy, hashlib, io, json, sys, unittest
from pathlib import Path
sys.dont_write_bytecode=True
R=Path(__file__).resolve().parent; P=R/'profile'
OLD=R.parent/'circula-backup216-windows-retention-links-20261226/native-profile'
LINUX=R.parent/'circula-backup216-unknown-links-linux-20261226/profile'
attempts=[];checks=[]
def audit(event,args):
    if event in {'subprocess.Popen','os.system','os.posix_spawn','pty.spawn','os.fork','os.forkpty'} or event.startswith(('os.exec','os.spawn')):
        attempts.append(event);raise AssertionError('native child forbidden: '+event)
sys.addaudithook(audit)
sys.path.insert(0,str(P))
import qualify_windows as q
from windows_results import validate,PACKAGE,EXCLUDED,SKIPPED,SKIP_REASON
from test_qualify_windows import package
load=lambda p:json.loads(p.read_text())
def pin(p):
    b=p.read_bytes();return {'path':str(p),'bytes':len(b),'sha256':hashlib.sha256(b).hexdigest()}
def check(ok,label):
    assert ok,label;checks.append(label)
def rejects(f,typ,label):
    try:f()
    except typ:checks.append(label);return
    raise AssertionError('negative accepted: '+label)
def funcs(p):
    s=p.read_text();return {x.name:ast.get_source_segment(s,x) for x in ast.parse(s).body if isinstance(x,ast.FunctionDef)}
req=load(P/'request.json');spec=load(P/'candidate.json');profile=load(P/'windows-profile.json');oldprofile=load(OLD/'windows-profile.json');linux=load(LINUX/'candidate.json')
check(req==load(P/'prepared-request.json'),'prepared snapshot exact')
check(req['status']=='PREPARED_NOT_OPEN' and req['launch_authorized'] is False,'prepared admission not authorized')
check(set(req['input_sha256'])==q.INPUTS and len(q.INPUTS)==29,'29 pinned inputs')
for name,h in req['input_sha256'].items():check(pin(P/name)['sha256']==h,'input pin '+name)
q.metadata_gate(spec,profile);checks.append('metadata gate accepts exact candidate')
rejects(lambda:q.input_gate(P),RuntimeError,'prepared request refused')
check((spec['candidate_tree'],spec['tracked_paths'],len(spec['payloads']),len(spec['modified']),len(spec['added']))==('801bffd8d25ba35a7e30454c21bdae743f8e6476',2714,22,11,11),'exact801b22payload11mod11add')
check(spec['baseline']=='6e7c999b7c02ff4f3f85256b68235c8f923a921f' and spec['baseline_tree']=='5ab754376332c0ca38c0925766450594730c73a0','original PR source/tree pin')
check(spec['modified']==linux['modified'] and spec['added']==linux['added'],'source mapping exact frozen Linux composition')
check(spec.get('additive_baseline_candidate_tree')=='5a955b8fd67ada5f69a5470e76da0b2cd6dbd0de' and spec.get('additive_baseline_tracked_paths')==2711,'advisory additive baseline normalized only in new Windows manifest')
for name,h in spec['payloads'].items():
    check((P/name).read_bytes()==(LINUX/name).read_bytes(),'immutable Go payload '+name)
    check(pin(P/name)['sha256']==h,'candidate payload pin '+name)
for name,h in spec['preimages'].items():
    check((P/'preimages'/name).read_bytes()==(LINUX/'preimages'/name).read_bytes(),'immutable original preimage '+name)
    check(pin(P/'preimages'/name)['sha256']==h,'preimage pin '+name)
check(len(spec['preimages'])==11,'11 original preimages')
for name in ['windows_runtime.py','native_controls.py','test_windows_runtime.py','test_native_controls.py','windows_results.py']:
    check((P/name).read_bytes()==(OLD/name).read_bytes(),'unchanged helper/oracle '+name)
a,b=funcs(OLD/'qualify_windows.py'),funcs(P/'qualify_windows.py')
check(a.keys()==b.keys(),'controller function set unchanged')
changed=sorted(n for n in a if a[n]!=b[n]);check(changed==['main','metadata_gate','validate_go_list'],'only three controller function deltas')
check(b['main']==a['main'].replace('tracked(2711)','tracked(2714)').replace('PASS_SELECTED_RETENTION_LINKS_WINDOWS_NATIVE_NORMAL','PASS_SELECTED_UNKNOWN_LINK_CALLERS_WINDOWS_NATIVE_NORMAL'),'main delta only counts/status')
check(b['metadata_gate']==a['metadata_gate'].replace("== 2711","== 2714").replace("== 18","== 22"),'metadata gate only exact counts changed')
check(profile['selected_roots']==oldprofile['selected_roots'] and profile['required_subtests']==oldprofile['required_subtests'],'all67 prior PASS identities retained')
check(profile['explicit_skip']==oldprofile['explicit_skip']==SKIPPED and profile['build_excluded']==oldprofile['build_excluded']==EXCLUDED,'original skip and Unix exclusion unchanged')
check('t.Skip("symlink privileges vary on Windows")' in (P/'backup_retention_test.go').read_text(),'original Windows skip source unchanged')
check('zz_singlelink_supported_test.go' in profile['native_go_list_required']['TestGoFiles_require'],'supported test helper required by profile')
# Synthetic GoList models validate build-tag gates, never native discovery.
s=Path('/synthetic/source');listing=package(s);q.validate_go_list(listing,s);checks.append('synthetic native GoList model admitted')
for field,name,action in [('TestGoFiles','zz_singlelink_supported_test.go','remove'),('GoFiles','fileident_link_unknown.go','append'),('TestGoFiles','zz_singlelink_unknown_test.go','append'),('GoFiles','fileident_link_other.go','append')]:
    bad=copy.deepcopy(listing);getattr(bad[field],action)(name);rejects(lambda:q.validate_go_list(bad,s),RuntimeError,'GoList negative '+field+':'+name)
def ev(action,test=None,**kw):return {'Package':PACKAGE,'Action':action,**({'Test':test} if test else {}),**kw}
events=[ev('start')]
def emit(name):
    events.append(ev('run',name))
    for child in profile['required_subtests']:
        if child.rsplit('/',1)[0]==name:emit(child)
    if name==SKIPPED:events.append(ev('output',name,Output=SKIP_REASON+'\n'))
    events.append(ev('skip' if name==SKIPPED else 'pass',name))
for name in profile['selected_roots']:
    if name!=EXCLUDED:emit(name)
events.append(ev('pass'));summary=validate(events,profile['selected_roots'],profile['required_subtests'])
check((summary['applicable_top_pass'],summary['subtest_pass'],summary['pass_test_identities'],summary['package_pass'],summary['skip_test_identities'],summary['terminal_events'])==(30,37,67,1,1,69),'oracle synthetic67PASS+pkg+originalskip69term')
for identity in ['TestRetentionRemovalCheckedHelper/true','TestZeroFileRefusesReplacedName','TestRetentionWindowsRefusesRealSymlinks/real_regular_target']:
    for mode in ['missing','skip','fail','duplicate']:
        bad=copy.deepcopy(events)
        if mode=='missing':bad=[x for x in bad if x.get('Test')!=identity]
        elif mode=='duplicate':bad.append(next(x.copy() for x in bad if x.get('Test')==identity and x['Action']=='pass'))
        else:next(x for x in bad if x.get('Test')==identity and x['Action']=='pass')['Action']=mode
        rejects(lambda:validate(bad,profile['selected_roots'],profile['required_subtests']),ValueError,'identity negative '+identity+':'+mode)
# Inspect writer's recorded native Git metadata without executing Git or rebuilding evidence.
wc=load(P/'writer-checks.json'); calls=wc['git_commands'];check(len(calls)==59,'59 recorded native Git metadata calls')
for i,c in enumerate(calls):
    check(c['exit']==0,'Git metadata exit0 '+str(i))
    for stream in ['stdout','stderr']:
        data=(P/'proof'/('%02d.'%i+stream)).read_bytes()
        check(hashlib.sha256(data).hexdigest()==c[stream+'_sha256'],'Git metadata complete RAW '+str(i)+':'+stream)
def leafmap(raw):return dict(line.split('\t',1)[::-1] for line in raw.splitlines())
ls=[i for i,c in enumerate(calls) if c['argv'][:2]==['ls-tree','-r']]
check(len(ls)==2,'baseline and candidate full recursive Git leaf maps')
base=leafmap((P/'proof'/('%02d.stdout'%ls[0])).read_text());candidate=leafmap((P/'proof'/('%02d.stdout'%ls[1])).read_text());check((len(base),len(candidate))==(2703,2714),'full2703 to2714 maps')
expected=base.copy();mapping={n:n for n in spec['modified']}|spec['added']
for name,dest in mapping.items():
    data=(P/name).read_bytes();blob=hashlib.sha1(b'blob '+str(len(data)).encode()+b'\0'+data).hexdigest();expected['cmd/circula/'+dest]='100644 blob '+blob
check(candidate==expected,'all2714 candidate leaf entries exact22payload overlay')
for name in spec['modified']:
    data=(P/'preimages'/name).read_bytes();blob=hashlib.sha1(b'blob '+str(len(data)).encode()+b'\0'+data).hexdigest();check(base['cmd/circula/'+name]=='100644 blob '+blob,'original native Git preimage blob '+name)
wt=[i for i,c in enumerate(calls) if c['argv'][0]=='write-tree'];check(len(wt)==1 and (P/'proof'/('%02d.stdout'%wt[0])).read_text().strip()==q.CANDIDATE,'native write-tree exact801b')
g=load(P/'guarded-mocks.json');check(g['tests']==35 and g['failures']==g['errors']==g['skipped']==0 and g['process_creation_attempts']==[],'writer guarded35 zerochild')
for name,x in g['raw'].items():check(pin(P/name)['sha256']==x['sha256'],'writer latest guarded RAW '+name)

log=io.StringIO();suite=unittest.TestLoader().loadTestsFromNames(['test_windows_runtime','test_native_controls','test_windows_results','test_qualify_windows']);res=unittest.TextTestRunner(stream=log,verbosity=2).run(suite)
(R/'review-prelaunch-mocks.txt').write_text(log.getvalue())
# A unique per-run snapshot prevents future review reruns from losing this run.
(R/('review-prelaunch-mocks-'+str(__import__('os').getpid())+'.txt')).write_text(log.getvalue())
check(res.wasSuccessful() and not res.skipped and res.testsRun>=35,'guarded stdlib mock suite passes with zero skips')
check(attempts==[],'zero actual child attempts')
report={'decision':'APPROVED_PRELAUNCH_SOURCE_ONLY','reviewer':'/root/current_windows_review','native_executed':False,'formal_acceptance':False,'source_adopted':False,'candidate_tree':q.CANDIDATE,'paths':2714,'payloads':22,'modified':11,'added':11,'input_pins':29,'original_preimages':11,'expected_archived_inputs':31,'expected_archived_preimages':11,'total_expected_bindings':42,'PASS_test_sub_identities':67,'original_SKIP':SKIPPED,'Unix_excluded':EXCLUDED,'package_PASS':1,'terminal_events':69,'guarded_methods':res.testsRun,'real_child_attempts':attempts,'changed_controller_functions':changed,'advisory_normalization':{'current':'5a955/2711','old_Linux_manifest':'942/2710 advisory only; historical bytes untouched','Go_payloads_changed':False,'prior_Linux_actual801b_acceptance_affected':False},'checks':checks,'check_count':len(checks),'files':{n:pin(P/n) for n in sorted(q.INPUTS|{'request.json','prepared-request.json','test_qualify_windows.py','test_windows_results.py'})},'own_script':pin(Path(__file__)),'own_mock_log':pin(R/'review-prelaunch-mocks.txt'),'limits':['Offline stdlib source and synthetic-model review only. No actual Go/SDK/browser/native controller or native Git subprocess executed.','Prepared WindowsCGO0 NORMAL selection only, not actual unknown-platform fallback, Linux/Mac/race/fullsuite/E2E/formal/protection/main/adoption.','JobObject Popen-to-assignment window and cooperative resource/output bounds remain; no hard caps/host reservation/universal containment.','Root must independently guard fresh ownership/main/PR heads and publish; agent review is not formal acceptance.']}
(R/'review-prelaunch.json').write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({'decision':report['decision'],'checks':len(checks),'mocks':res.testsRun,'report':pin(R/'review-prelaunch.json')}))
