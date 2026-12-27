import ast,contextlib,copy,hashlib,importlib.util,io,json,platform,sys,unittest
from pathlib import Path
from unittest import mock
R=Path(__file__).resolve().parent; P=R/'profile'; B=R.parent/'circula-backup216-singlelink-repair-20261226/linux-profile-v2'; W=R.parent/'circula-backup216-windows-retention-links-20261226/native-profile'; U=R.parent/'circula-backup216-unknown-platform-links-20261226/source'
sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest(); read=lambda p:json.loads(p.read_text()); checks=[]
def check(x,s):
 if not x: raise AssertionError(s)
 checks.append(s)
def fp(p): return {'path':str(p),'bytes':p.stat().st_size,'sha256':sha(p)}
initial={str(p):sha(p) for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
attempts=[]
def audit(event,args):
 if event in {'subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
  attempts.append(event);raise RuntimeError('review forbids real child: '+event)
sys.addaudithook(audit)
sys.path.insert(0,str(P))
stdout,stderr=io.StringIO(),io.StringIO()
with mock.patch.object(platform,'platform',return_value='synthetic reviewer mock host'),contextlib.redirect_stdout(stdout),contextlib.redirect_stderr(stderr):
 import test_controller,test_native_controls,test_profile_bindings,test_candidate_inventory
 m=test_controller.m
 suite=unittest.defaultTestLoader.loadTestsFromNames(['test_controller','test_native_controls','test_profile_bindings'])
 for name in unittest.defaultTestLoader.getTestCaseNames(test_candidate_inventory.CandidateInventory):
  if name!='test_private_real_git_tracked_then_untracked_interleaving_reaches_next_gate':suite.addTest(test_candidate_inventory.CandidateInventory(name))
 result=unittest.TextTestRunner(verbosity=2).run(suite)
(R/'review-prelaunch-mocks.stdout').write_text(stdout.getvalue());(R/'review-prelaunch-mocks.stderr').write_text(stderr.getvalue())
check(result.testsRun==36 and not result.failures and not result.errors and not result.skipped and not attempts,'36 guarded stdlib methods pass, zero actual process attempts; private Git fixture explicitly excluded')
request=read(P/'request.json'); spec=read(P/'candidate.json')
check(request['status']=='PREPARED_NOT_OPEN' and request['launch_authorized'] is False,'request remains prepared/not authorized')
check(request==read(P/'prepared-request.json'),'prepared snapshot matches request')
check(m.CANDIDATE==spec['candidate_tree']==request['candidate_tree']=='801bffd8d25ba35a7e30454c21bdae743f8e6476','801b exact candidate pin')
check(len(m.PAYLOADS)==22 and len(m.REPAIR_PATHS)==11 and len(m.TEST_PATHS)==11,'exact22 payload partition11modified11added')
check(len(m.INPUT_PINS)==26 and len(m.REQUIRED_INPUTS)==27,'26pins and27executedreceiptinputs')
for name,key in m.INPUT_PINS:check(sha(P/name)==request[key],'exact input pin: '+name)
for path,name,key in m.PAYLOADS:
 expected=U/name if (U/name).exists() else W/name
 check((P/name).read_bytes()==expected.read_bytes(),'payload exact frozen composition: '+name)
 check(sha(P/name)==spec['payloads'][name],'candidate manifest payload SHA: '+name)
for name in spec['modified']:
 check(sha(P/'preimages'/name)==spec['preimages'][name]==request[name.removesuffix('.go')+'_preimage_sha256'],'original preimage pin: '+name)
check(len(list((P/'preimages').glob('*.go')))==11,'exact11 original preimages')
baseast=ast.parse((B/'qualify.py').read_text()); newast=ast.parse((P/'qualify.py').read_text())
functions=lambda a:{n.name:ast.dump(n,include_attributes=False) for n in a.body if isinstance(n,(ast.FunctionDef,ast.ClassDef))}
f0,f1=functions(baseast),functions(newast);changed=[k for k in f0 if f0[k]!=f1.get(k)];added=sorted(set(f1)-set(f0))
check(changed==['create_candidate','workflow_admission','validate_go_list','main'],'only four expected existing controller functions changed')
check(added==['compile_candidate','validate_test_command_accounting'],'only two explicit compile/accounting helpers added')
for name in ['native_controls.py','test_native_controls.py']:check((P/name).read_bytes()==(B/name).read_bytes(),'native process helper byte exact: '+name)
check(tuple(request['selected_tests'])==m.SELECTED_TESTS and tuple(request['required_subtests'])==m.REQUIRED_SUBTESTS,'request exact selected roots/subtests')
oldreq=read(B/'prepared-request.json');check(request['selected_tests']==oldreq['selected_tests'] and request['required_subtests']==oldreq['required_subtests'],'old27root31sub58identities unchanged')
# Independent source-binding negatives and strict command-mode negatives.
m.SOURCE=R/'review-synthetic-source'
pkg={'ImportPath':m.PACKAGE,'Dir':str(m.SOURCE/'cmd/circula'),'GoFiles':['lock_unix.go','backupcrypt.go','fileident_unix.go','fileident_link_other.go'],'TestGoFiles':['lock_symlink_unix_test.go','backup_path_hardening_test.go','backup_retention_test.go','backup_test.go','backup_rollback_test.go','zz_backup216_safety_regression_test.go','zz_retention_current_keeper_test.go','zz_retention_remove_errors_test.go','zz_singlelink_supported_test.go'],'IgnoredGoFiles':['lock_windows.go','lock_other.go','fileident_other.go','fileident_link_windows.go','zz_probe_windows_controls_test.go','zz_singlelink_windows_test.go','zz_retention_windows_links_test.go','fileident_link_unknown.go','zz_singlelink_unknown_test.go']}
m.validate_go_list(pkg);check(True,'independent native GoList positive model')
variants=[]
v=copy.deepcopy(pkg);v['TestGoFiles'].remove('zz_singlelink_supported_test.go');variants.append(('missing supported capability helper',v))
for name,key in [('fileident_link_unknown.go','GoFiles'),('zz_singlelink_unknown_test.go','TestGoFiles'),('zz_retention_windows_links_test.go','TestGoFiles')]:
 v=copy.deepcopy(pkg);v[key].append(name);variants.append(('forbidden Linux source inclusion: '+name,v))
for label,v in variants:
 try:m.validate_go_list(v)
 except RuntimeError:check(True,'negative rejected: '+label)
 else:raise AssertionError(label)
normal=('go','test','-json','./cmd/circula');race=('go','test','-race','-json','./cmd/circula');comp=('go','test','-c','-o','private-cache/test','./cmd/circula')
for label,commands in [('duplicate normal',[comp,normal,normal]),('duplicate race',[comp,race,race]),('race compile',[comp+('-race',),normal,race]),('missing compile',[normal,race]),('extra compile',[comp,comp,normal,race])]:
 with mock.patch.object(m,'RECEIPTS',[{'command':x} for x in commands]):
  try:m.validate_test_command_accounting()
  except RuntimeError:check(True,'accounting negative rejected: '+label)
  else:raise AssertionError(label)
# Composition proof and complete metadata RAW, inspected offline without Git execution.
proof=read(R/'root-composition-proof.json');check(proof['candidate']==m.CANDIDATE and proof['paths']==[2703,2714] and proof['baseline_tree']==m.TREE,'root original-source composition801b2703to2714')
for i,d in enumerate(proof['commands']):
 check(d['exit']==0,'composition command exit0: '+str(i))
 for stream in ['stdout','stderr']:
  p=R/('composition-%02d.%s'%(i,stream));check(sha(p)==d[stream+'_sha256'],'root composition RAW exact: '+p.name)
leaf=lambda p:dict(line.split('\t',1)[::-1] for line in p.read_text().splitlines())
base=leaf(R/'composition-00.stdout'); last=next(i for i,d in enumerate(proof['commands']) if d['argv']==['ls-tree','-r',m.CANDIDATE]); cand=leaf(R/('composition-%02d.stdout'%last)); expected=base.copy()
check(len(base)==2703 and len(cand)==2714,'full baseline/candidate leafmap counts')
blob=lambda p:hashlib.sha1(b'blob '+str(p.stat().st_size).encode()+b'\0'+p.read_bytes()).hexdigest()
for path,name,key in m.PAYLOADS: expected[path]='100644 blob '+blob(P/name)
check(expected==cand,'full exact801b leafmap equals originalbaseline plus22verbatimpayloads')
for path,name,key in m.PAYLOADS[:11]:check(base[path]=='100644 blob '+blob(P/'preimages'/name),'originalpreimage blob agrees actual baseline tree: '+name)
check(proof['commands'][last]['argv']==['ls-tree','-r',m.CANDIDATE],'native final ls-tree bound exactcandidate')
for p,value in initial.items():check(sha(Path(p))==value,'profile remained unchanged during review: '+str(Path(p).relative_to(P)))
report={'decision':'APPROVED_PRELAUNCH_SOURCE_ONLY','native_executed':False,'formal_acceptance':False,'reviewer':'/root/unknown_linux_review','candidate_tree':m.CANDIDATE,'paths':2714,'payloads':22,'modified':11,'added':11,'input_pins':26,'receipt_inputs':27,'expected_archived_inputs_plus_actualworkflow_preimages':39,'original_preimages':11,'selected_roots':27,'required_subtests':31,'PASS_identities_each_mode':58,'package_PASS_each_mode':1,'terminal_events_each_mode':59,'guarded_methods':36,'real_child_attempts':attempts,'private_git_fixture_reviewed_separately':True,'changed_controller_functions':changed,'added_controller_functions':added,'files':{str(p.relative_to(R)):fp(p) for p in sorted(P.rglob('*')) if p.is_file() and '__pycache__' not in p.parts},'composition':fp(R/'root-composition-proof.json'),'checks':checks,'check_count':len(checks),'limits':['Source, Python mock and existing native Git metadata/RAW review only. No Go, SDK, browser, actual controller process or native qualification executed by reviewer.','Exactly selected Linux normal/race qualification is prepared; unknown-OS fallback, Windows/Mac, fullsuite, formal/protection/main adoption are not qualified.','Runtime functions and native process helpers remain unchanged; cooperative resources and original POSIX process-group escape limits persist.','Root must independently guard fresh ownership/whole state/main/PR heads and publication. Agent review is not formal approval.']}
(R/'review-prelaunch.json').write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({k:report[k] for k in ['decision','check_count','guarded_methods','input_pins','receipt_inputs','expected_archived_inputs_plus_actualworkflow_preimages','real_child_attempts']}))
