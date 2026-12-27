#!/usr/bin/env python3
"""Independent stdlib/source review. No child creation; unique per-run immutable files."""
import ast,contextlib,copy,hashlib,io,json,os,platform,sys,tempfile,unittest
from pathlib import Path
from unittest import mock
sys.dont_write_bytecode=True
R=Path(__file__).resolve().parent;P=R/'profile';OLD=R.parent/'circula-backup216-singlelink-repair-20261226/macos-profile';LINUX=R.parent/'circula-backup216-unknown-links-linux-20261226/profile'
RUN=Path(__file__).stem;checks=[];attempts=[];stdout=io.StringIO();stderr=io.StringIO()
read=lambda p:json.loads(p.read_text());sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest()
def fp(p):return {'path':str(p),'bytes':p.stat().st_size,'sha256':sha(p)}
def check(ok,label):
 if not ok:raise AssertionError(label)
 checks.append(label)
def audit(event,args):
 if event in {'subprocess.Popen','os.system','os.fork','os.forkpty','os.posix_spawn','os.posix_spawnp','pty.spawn'} or event.startswith(('os.exec','os.spawn')):
  attempts.append(event);raise AssertionError('independent review forbids child creation: '+event)
sys.addaudithook(audit)
def functions(p):return {n.name:ast.dump(n,include_attributes=False) for n in ast.parse(p.read_text()).body if isinstance(n,(ast.FunctionDef,ast.ClassDef))}
def rejects(f,label):
 try:f()
 except RuntimeError:checks.append(label);return
 raise AssertionError('negative accepted: '+label)
initial={str(p):sha(p) for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
original_temporary=tempfile.TemporaryDirectory
def temporary(*a,**kw):kw['dir']=R;return original_temporary(*a,**kw)
try:
 sys.path.insert(0,str(P))
 with contextlib.redirect_stdout(stdout),contextlib.redirect_stderr(stderr),mock.patch.object(platform,'platform',return_value='synthetic reviewer mock host'),mock.patch.object(tempfile,'TemporaryDirectory',side_effect=temporary):
  import test_controller,test_native_controls,test_profile_bindings,test_candidate_inventory
  m=test_controller.m
  suite=unittest.defaultTestLoader.loadTestsFromNames(['test_controller','test_native_controls','test_profile_bindings'])
  for name in unittest.defaultTestLoader.getTestCaseNames(test_candidate_inventory.CandidateInventory):
   if name!='test_private_real_git_tracked_then_untracked_interleaving_reaches_next_gate':suite.addTest(test_candidate_inventory.CandidateInventory(name))
  result=unittest.TextTestRunner(verbosity=2).run(suite)
 check(result.wasSuccessful() and not result.skipped and not attempts,'all guarded stdlib methods pass, zero actual process attempts; private Git fixture excluded')
 request=read(P/'request.json');spec=read(P/'candidate.json');linux=read(LINUX/'candidate.json')
 check(request['status']=='PREPARED_NOT_OPEN' and request['launch_authorized'] is False,'prepared request not authorized')
 check(request==read(P/'prepared-request.json'),'prepared snapshot exact')
 check(m.CANDIDATE==spec['candidate_tree']==request['candidate_tree']=='801bffd8d25ba35a7e30454c21bdae743f8e6476','exact801b candidate pin')
 check(m.HEAD==spec['baseline']=='6e7c999b7c02ff4f3f85256b68235c8f923a921f' and m.TREE==spec['baseline_tree']=='5ab754376332c0ca38c0925766450594730c73a0','original source head/tree exact')
 check(m.MAIN==request['main_observed']=='92e00eb4d805d62d62c84956b86c43b3b71a4350','main observed exact')
 check(m.PREFIX=='reconciliation/2026-12-26-backup216-unknown-links-macos/profile' and m.WORKFLOW_PATH=='.github/workflows/circula-backup216-unknown-links-macos.yml' and m.MESSAGE=='Qualify isolated PR216 unknown-link repair macOS 20261226','new isolated macOS launch identity exact')
 check(len(m.PAYLOADS)==22 and len(m.REPAIR_PATHS)==11 and len(m.TEST_PATHS)==11,'exact22 payload partition11modified11added')
 check(spec['tracked_paths']==request['candidate_tracked_files']==2714 and spec['baseline_tracked_paths']==request['baseline_tracked_files']==2703,'exact2703to2714 path counts')
 check(spec['modified']==linux['modified'] and spec['added']==linux['added'],'source mapping unchanged from frozen Linux')
 check(spec['additive_baseline_candidate_tree']=='5a955b8fd67ada5f69a5470e76da0b2cd6dbd0de' and spec['additive_baseline_tracked_paths']==2711,'advisory baseline normalized to actual5a955/2711 in new profile only')
 check(len(m.INPUT_PINS)==26 and len(m.REQUIRED_INPUTS)==27,'26 pins27 receiptinputs')
 for name,key in m.INPUT_PINS:check(sha(P/name)==request[key],'input pin '+name)
 for path,name,key in m.PAYLOADS:
  check((P/name).read_bytes()==(LINUX/name).read_bytes(),'immutable frozen Linux Go payload '+name)
  check(sha(P/name)==spec['payloads'][name],'manifest payload SHA '+name)
 for name,h in spec['preimages'].items():
  check((P/'preimages'/name).read_bytes()==(LINUX/'preimages'/name).read_bytes(),'immutable original preimage '+name)
  check(sha(P/'preimages'/name)==h==request[name.removesuffix('.go')+'_preimage_sha256'],'preimage pin '+name)
 check(len(spec['preimages'])==len(list((P/'preimages').glob('*.go')))==11,'exact11 original preimages')
 oldf,newf=functions(OLD/'qualify.py'),functions(P/'qualify.py');changed=sorted(n for n in oldf if oldf[n]!=newf.get(n));added=sorted(set(newf)-set(oldf))
 check(changed==['create_candidate','main','validate_go_list','workflow_admission'],'only four expected existing controller functions changed')
 check(added==['compile_candidate','validate_test_command_accounting'],'only explicit compile/accounting helpers added')
 text=(P/'qualify.py').read_text();calls=[ast.unparse(n.func) for n in ast.walk(ast.parse(text)) if isinstance(n,ast.Call)]
 check('platform.platform' not in calls and 'platform.mac_ver' not in calls and 'platform.uname' not in calls,'no implicit uname-p/sw_vers platform metadata subprocess calls')
 check('os.uname' in calls and "'host_uname'" in text and "'python': sys.version" in text,'native direct kernel metadata and Python version explicitly captured without patchversion inference')
 workflow=(P/'workflow.yml').read_text()
 check('runs-on: macos-15-intel' in workflow and "go-version: '1.26.12'" in workflow and 'persist-credentials: false' in workflow and 'cache: false' in workflow,'native Intel exactSDK private checkout workflow binding')
 check(m.MESSAGE in workflow and 'branches: [automation/circula-coordinator]' in workflow and m.WORKFLOW_PATH in workflow and m.PREFIX in workflow,'exact new launch identity and isolated workflow paths')
 for name in ['native_controls.py','test_native_controls.py']:check((P/name).read_bytes()==(OLD/name).read_bytes(),'macOS native process helper unchanged '+name)
 oldreq=read(OLD/'prepared-request.json');check(request['selected_tests']==oldreq['selected_tests'] and request['required_subtests']==oldreq['required_subtests'],'all27root31sub58identities unchanged')
 check(tuple(request['selected_tests'])==m.SELECTED_TESTS and tuple(request['required_subtests'])==m.REQUIRED_SUBTESTS,'frozen roots/subtests request controller agreement')
 check(len(m.SELECTED_TESTS)==27 and len(m.REQUIRED_SUBTESTS)==31 and len(set(m.SELECTED_TESTS)|set(m.REQUIRED_SUBTESTS))==58,'exact27roots31subs58unique identities')
 source=Path('/synthetic/independent-source');pkg=test_profile_bindings.package(source)
 with mock.patch.object(m,'SOURCE',source):
  m.validate_go_list(pkg);checks.append('independent synthetic native GoList positive model')
  for key,name,action in [('TestGoFiles','zz_singlelink_supported_test.go','remove'),('GoFiles','fileident_link_unknown.go','append'),('TestGoFiles','zz_singlelink_unknown_test.go','append'),('GoFiles','fileident_link_windows.go','append'),('TestGoFiles','zz_retention_windows_links_test.go','append')]:
   v=copy.deepcopy(pkg);getattr(v[key],action)(name);rejects(lambda:m.validate_go_list(v),'GoList negative '+name)
 normal=('go','test','-json','./cmd/circula');race=('go','test','-race','-json','./cmd/circula');comp=('go','test','-c','-o','/private-cache/test','./cmd/circula')
 for label,commands in [('duplicate normal',[comp,normal,normal]),('duplicate race',[comp,race,race]),('race compile',[comp+('-race',),normal,race]),('missing compile',[normal,race]),('extra compile',[comp,comp,normal,race])]:
  with mock.patch.object(m,'RECEIPTS',[{'command':x} for x in commands]):rejects(m.validate_test_command_accounting,'command accounting negative '+label)
 for p,h in initial.items():check(sha(Path(p))==h,'profile unchanged during guarded review '+str(Path(p).relative_to(P)))
 check({str(p) for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}==set(initial),'profile file inventory unchanged during guarded review')
 report={'decision':'APPROVED_PRELAUNCH_SOURCE_ONLY','reviewer':'/root/current_macos_review','worker_finished':False,'native_executed':False,'formal_acceptance':False,'source_adopted':False,'candidate_tree':m.CANDIDATE,'paths':2714,'payloads':22,'modified':11,'added':11,'input_pins':26,'receipt_inputs':27,'original_preimages':11,'expected_archived_bindings':39,'selected_roots':27,'required_subtests':31,'PASS_identities_each_mode':58,'package_PASS_each_mode':1,'terminal_events_each_mode':59,'guarded_methods':result.testsRun,'real_child_attempts':attempts,'changed_controller_functions':changed,'added_controller_functions':added,'checks':checks,'check_count':len(checks),'files':{str(Path(p).relative_to(P)):fp(Path(p)) for p in initial},'own_script':fp(Path(__file__)),'limits':['Independent guarded stdlib mock/source review only; no Go, SDK, browser, controller native qualification or real Git subprocess. Separate composition proof review required.','Exact selected native macOS Intel Go1.26.12CGO1 normal/race preparation only. Actual unknown fallback, Windows/Linux/fullsuite/E2E/formal/main adoption not qualified.','Native free+inactive memory is a heuristic, no MemAvailable/immediately available memory/reservation/hard RSS/output cap. Bounded vm_stat observation is outside product groups. Original POSIX process-group escape limits remain.','Root remains sole publisher and must freshly reconcile ownership/whole state/main/PR heads. Agent review is not formal approval.']}
 (R/(RUN+'.json')).write_text(json.dumps(report,indent=2)+'\n')
 print(json.dumps({'decision':report['decision'],'checks':len(checks),'guarded_methods':result.testsRun,'report':fp(R/(RUN+'.json'))}))
except BaseException as exc:
 (R/(RUN+'-failure.json')).write_text(json.dumps({'decision':'BLOCKED_REVIEW','exception':repr(exc),'checks':checks,'process_attempts':attempts,'script':fp(Path(__file__))},indent=2)+'\n')
 raise
finally:
 (R/(RUN+'.stdout.raw')).write_text(stdout.getvalue());(R/(RUN+'.stderr.raw')).write_text(stderr.getvalue())
