"""Independent retained Windows failure review; archived bytes only, no native execution."""
import importlib.util
import json
from pathlib import Path, PureWindowsPath
import collections
import hashlib

ROOT=Path(__file__).resolve().parent
s=importlib.util.spec_from_file_location('archive_checker',ROOT/'review-artifact-checks.py')
a=importlib.util.module_from_spec(s);s.loader.exec_module(a)
O=a.OUT; check=a.check; H=a.H; load=a.load
report=a.verify()
check(report['native_accepted'] is False,'failure never qualification')
frozen=json.loads((ROOT/'review-prelaunch.json').read_text())
executed=json.loads((ROOT/'executed-request.json').read_text())
prepared=json.loads((ROOT/'prepared-request.json').read_text())
check(executed['status']=='OPEN' and executed['launch_authorized'] is True,'executed open')
check({k:v for k,v in executed.items() if k not in ('status','launch_authorized')}=={k:v for k,v in prepared.items() if k not in ('status','launch_authorized')},'authorized open fields only')
check((O/'inputs/request.json').read_bytes()==(ROOT/'executed-request.json').read_bytes(),'archived executed request')
check({p.name for p in (O/'inputs').iterdir()}==set(executed['input_sha256'])|{'request.json','actual-workflow.yml'},'22 exact inputs')
for name,sha in executed['input_sha256'].items():
 check(H((O/'inputs'/name).read_bytes())==sha==frozen['hashes'][name]['sha256'],'frozen input '+name)
check((O/'inputs/actual-workflow.yml').read_bytes()==(O/'inputs/workflow.yml').read_bytes(),'actual workflow binding')
spec=load('inputs/candidate.json');profile=load('inputs/windows-profile.json')
baseline=load('baseline-manifest.json');candidate=load('candidate-before-manifest.json')
prior=ROOT.parent/'circula-backup216-removal-linux-native-20261226/native'
for label,actual,count in [('baseline-before',baseline,2703),('candidate-before',candidate,2707)]:
 expected={p:v['sha256'] for p,v in json.loads((prior/(label+'-manifest.json')).read_text()).items()}
 if label=='candidate-before':expected['cmd/circula/zz_probe_windows_controls_test.go']=spec['payloads']['zz_probe_windows_controls_test.go']
 check(actual==expected and len(actual)==count,'full source map '+label)
for label in ['after-modules','after-compile','after']:
 check(load('candidate-'+label+'-manifest.json')==candidate,'candidate phase integrity')
check(load('baseline-after-sdk-manifest.json')==baseline,'baseline SDK integrity')
mapping={n:n for n in spec['modified']}|spec['added']
check({p for p in set(baseline)|set(candidate) if baseline.get(p)!=candidate.get(p)}=={'cmd/circula/'+n for n in mapping.values()},'only13 changes')
for name,dest in mapping.items():check(H((O/'inputs'/name).read_bytes())==candidate['cmd/circula/'+dest]==spec['payloads'][name],'13 exact payloads')
check({p.name for p in (O/'preimages').iterdir()}==set(spec['modified']),'nine preimage paths')
for name,sha in spec['preimages'].items():check(H((O/'preimages'/name).read_bytes())==sha==baseline['cmd/circula/'+name],'preimage bytes')
sdk=load('sdk-before.json')
check(set(sdk)=={'VERSION','go.env','bin/go.exe','bin/gofmt.exe','pkg/tool/windows_amd64/compile.exe','pkg/tool/windows_amd64/link.exe'},'SDK6 paths')
for label in ['baseline-after-sdk','candidate-before','candidate-after-modules','candidate-after-compile','candidate-after']:
 check(load(label+'-sdk.json')==sdk,'SDK failure-final boundary')
admit=load('admission.json');host=load('host.json');env=load('goenv-before.json')
check(admit['request_sha256']==H((ROOT/'executed-request.json').read_bytes()) and admit['workflow_sha256']==executed['input_sha256']['workflow.yml'],'preSDK request/workflow')
check(admit['source']==a.HEAD and admit['candidate_tree']==a.TREE,'preSDK source')
check(host['python']==admit['python'] and host['system']=='Windows' and host['machine']=='AMD64','actual Python host')
check(all(env[k]==v for k,v in {'GOOS':'windows','GOHOSTOS':'windows','GOARCH':'amd64','GOHOSTARCH':'amd64','CGO_ENABLED':'0','GOVERSION':'go1.26.12','GOTOOLCHAIN':'local','GOWORK':'off','GOFLAGS':'-buildvcs=true -mod=readonly -p=2'}.items()),'actual SDK/stamping scope')
source=PureWindowsPath(env['GOMOD']).parent
commands=load('receipts.json');check(len(commands)==23,'23 command receipts')
for i,r in enumerate(commands):
 check(load('command-%03d/receipt.json'%i)==r,'ordered receipt bytes')
 check(r['job_assigned'] is True and r['job_empty_confirmed'] is True and not r['cleanup_errors'] and r['error'] is None,'all command containment')
 check(PureWindowsPath(r['cwd'])==source,'source working directory')
 check((r['exit'],r['ok'])==((1,False) if i==22 else (0,True)),'exact command dispositions')
def raw(i):return (O/('command-%03d/stdout.raw'%i)).read_bytes()
check(raw(0).decode().strip()==a.HEAD and raw(1).decode().strip()==spec['baseline_tree'],'actual original checkout')
for i in [2,15]:check(not raw(i).strip(),'clean source candidate')
check(not raw(6).strip() and commands[6]['stderr']['bytes']==0 and len(commands[6]['argv'][2:])==13,'readonly formatter')
check(all('-w' not in r['argv'] and '-race' not in r['argv'] for r in commands),'no write formatter/race')
local=raw(12).decode().strip();check(raw(13).decode().strip()==local+' '+a.HEAD,'sole actual source parent')
check(raw(8).decode().strip()==raw(14).decode().strip()==a.TREE,'actual candidate tree')
check(commands[17]['argv'][1:]==['mod','download'] and commands[18]['argv'][1:]==['mod','verify'] and commands[19]['argv'][1:]==['build','-p=1','modernc.org/sqlite'],'readonly modules/serialized warm build')
package=load('native-go-list.json');check(package==json.loads(raw(20)),'GoList RAW')
m=package['Module']
check(package['ImportPath']==a.PACKAGE and package['Name']=='main' and PureWindowsPath(package['Dir'])==source/'cmd/circula' and m['Path']=='github.com/djshellshoxxx/circula' and m['Main'] is True and m['GoVersion']=='1.26.12' and PureWindowsPath(m['GoMod'])==source/'go.mod' and PureWindowsPath(m['Dir'])==source and not m.get('Replace') and not package.get('Error') and not package.get('Incomplete'),'GoList module source binding')
for field,need in profile['native_go_list_required'].items():
 if field.endswith('_require'):check(set(need)<=set(package[field.removesuffix('_require')]),'required compiled files')
 elif field.endswith('_exclude'):check(not set(need)&set(package[field.removesuffix('_exclude')]),'excluded source')
check({'lock_unix.go','lock_other.go','lock_symlink_unix_test.go'}<=set(package['IgnoredGoFiles']),'Unix exclusion')
check(commands[21]['argv'][1:3]==['test','-c'] and commands[22]['argv'][1:]==['test','-json','-count=1','-parallel=2','-timeout=10m','-run','^('+'|'.join(profile['selected_roots'])+')$','./cmd/circula'],'compile then exact selection')
events=[json.loads(l) for l in raw(22).decode().splitlines()]
failed='TestRetentionRemovalRejectsNonregularAndHardlinkOverwrite';skip='TestBackupRetentionRefusesSymlinks'
required=(set(profile['selected_roots'])-{'TestAcquireLockDoesNotFollowSymlink'})|set(profile['required_subtests'])
started=set();ended={};active=set();outputs={};closed=False
for i,e in enumerate(events):
 check(e['Package']==a.PACKAGE and not closed,'event package/order')
 action=e['Action'];name=e.get('Test','')
 if i==0:check(action=='start' and not name,'package start');continue
 if not name:
  if action=='fail':check(set(ended)==started==required,'package fail after all identities');closed=True
  else:check(action=='output','unexpected package event')
  continue
 check(name in required,'known identity')
 if action=='run':
  check(name not in started and ('/' not in name or name.rsplit('/',1)[0] in active),'immediate parent lifecycle');started.add(name);active.add(name)
 elif action=='output':check(name in active,'active output');outputs[name]=outputs.get(name,'')+e['Output']
 else:
  check(name in active and not any(t.startswith(name+'/') for t in active),'unique child-complete terminal')
  check(action==('fail' if name==failed else 'skip' if name==skip else 'pass'),'exact native terminal')
  ended[name]=action;active.remove(name)
check(closed and not active and len(ended)==63 and len(events)==259,'complete failing event stream')
check('symlink privileges vary on Windows' in outputs[skip] and 'zz_retention_remove_errors_test.go:138: multiply linked file overwritten' in outputs[failed],'exact skip/failure output')
check(sum(x=='pass' for x in ended.values())==61 and sum('/' in n and x=='pass' for n,x in ended.items())==35,'61PASS35sub identity observations')
controls=load('native-controls/controls.json');check(set(controls)=={'positive','descendant','timeout','output'},'four controls')
for mode,r in controls.items():
 check(load('native-controls/'+mode+'/receipt.json')==r and r['job_assigned'] and r['job_empty_confirmed'] and not r['cleanup_errors'] and r['stderr']['bytes']==0,'helper containment')
 check(b'NATIVE_CONTROL_READY' in (O/'native-controls'/mode/'stdout.raw').read_bytes(),'helper readiness')
 check(r['argv'][0]==host['executable'] and r['argv'][-2]==mode,'actual Python helper')
 if mode in ('positive','descendant'):check(r['ok'] and r['exit']==0 and r['error'] is None,'positive helper')
 else:check(not r['ok'] and r['exit']==125 and r['error']==('TimeoutError: child deadline exceeded' if mode=='timeout' else 'RuntimeError: combined RAW output budget exceeded'),'expected native abort')
check((O/'native-controls/descendant-marker.txt').read_bytes(),'descendant readiness marker')
for name in ['normal-summary.json','result.json','goenv-after.json','candidate-final-manifest.json','candidate-final-sdk.json']:
 check(not (O/name).exists(),'missing gate remains missing '+name)
helper=(ROOT/'review-readback-fileident_other.go').read_bytes()
check(H(helper)==baseline['cmd/circula/fileident_other.go']==candidate['cmd/circula/fileident_other.go'] and 'fileident_other.go' in package['GoFiles'],'compiled original helper hash')
check(b'//go:build !unix' in helper and b'func singleLink(os.FileInfo) bool { return true }' in helper,'original nonUnix predicate')
closedrequest=json.loads((ROOT/'request.json').read_text())
check(closedrequest['status']=='CLOSED' and closedrequest['launch_authorized'] is False and {k:v for k,v in closedrequest.items() if k not in ('status','launch_authorized')}=={k:v for k,v in executed.items() if k not in ('status','launch_authorized')},'closure only two fields')
oldworkflow=(ROOT/'workflow.yml').read_text();closure=(ROOT/'closure-workflow.yml').read_text()
check(closure==oldworkflow.replace("if: github.event.head_commit.message", "if: github.sha == 'd66c20d69aa1af6c82bc25937c04283c14d4da59' && github.event.head_commit.message"),'closure exact launchSHA guard only')
report.update(status='ACCEPTED_RETAINED_WINDOWS_NATIVE_FAILURE_NOT_QUALIFIED',run_id=52020117019,job_id=160842269191,native_accepted=False,source=a.HEAD,candidate_tree=a.TREE,runner_local_commit=local,command_count=23,native_helpers=4,host=host,go_events=259,pass_root_identities=26,pass_sub_identities=35,pass_test_identities=61,skip_identities=1,failed_root=failed,package_result='FAIL',sdk6_failure_boundary_unchanged=sdk,reached=['preSDK input/workflow/capacity','four native JobObject helpers','baseline source map/preimages','SDK6/Goenv','readonly formatting13','ordinary clean soleparent exacttree candidate','readonly modules/serialized SQLite warm build','native GoList','test binary compilation','selected normal native test','failure-final source/SDK snapshot'],missing=['strict acceptance oracle invocation','normal-summary.json','result.json','post-test Goenv/version/clean/head/tree/final snapshot gates'],root_cause={'proved':'Original Windows-compiled fileident_other.go singleLink returns true; wipe=true admits overwrite callback for established hardlink fixture, whose t.Fatal stops at line138. Source callback predicate mismatch is established.','not_proved':'The failing callback performs no overwrite; actual fixture corruption/OS unlink denial or universal alias/race behavior is not established.'},closure_review={'accepted':True,'only_closed_request_two_fields':True,'only_exact_launch_SHA_workflow_guard':True,'publication_reviewed':False},findings=[])
report['stderr_classification']={'command-007': '1649 bytes of Git LF-to-CRLF future-touch warnings; command exits0 and all observed source phase SHA maps remain exact. All other command/helper stderr streams empty.'}
report['source_fallback_readback']={'file':'review-readback-fileident_other.go','bytes':len(helper),'sha256':H(helper),'binding':'Equal baseline and candidate full-source hash maps; native GoList compiles original nonUnix helper.'}
report['final_docs_review']={'accepted':True,'readme_sha256':H((ROOT/'README.md').read_bytes()),'request_sha256':H((ROOT/'request.json').read_bytes()),'closure_workflow_sha256':H((ROOT/'closure-workflow.yml').read_bytes()),'scope':'Local closure documents and exact two-field/one-guard deltas only; publication not reviewed.'}
(ROOT/'review-native-checks.json').write_text(json.dumps(report,indent=2)+'\n')
concise={k:v for k,v in report.items() if k not in ('archive_member_bindings','commands','errors','sdk6_failure_boundary_unchanged')}
concise['checks_sha256']=H((ROOT/'review-native-checks.json').read_bytes())
(ROOT/'review-native.json').write_text(json.dumps(concise,indent=2)+'\n')
print(json.dumps({k:v for k,v in concise.items() if k not in ('bounds','reached','missing')},indent=2))
