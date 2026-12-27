from pathlib import Path
import ast,hashlib,json,os,subprocess
R=Path(__file__).parent;S=R.parent.parent/'circula-backup216-unknown-links-linux-20261226/profile';O=R.parent.parent/'circula-backup216-windows-retention-links-20261226/native-profile'
sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest()
spec=json.loads((R/'candidate.json').read_text());req=json.loads((R/'request.json').read_text());checks=[]
def check(x,n):
 assert x,n;checks.append(n)
check(req['status']=='PREPARED_NOT_OPEN' and req['launch_authorized'] is False,'requestclosedprelaunch')
check((R/'request.json').read_bytes()==(R/'prepared-request.json').read_bytes(),'preparedsnapshotexact')
check(len(spec['modified'])==11 and len(spec['added'])==11 and len(spec['payloads'])==22,'22payloadpartition')
for n,h in spec['payloads'].items():check(sha(R/n)==h==sha(S/n),'exactfrozenpayload:'+n)
for n,h in spec['preimages'].items():check(sha(R/'preimages'/n)==h==sha(S/'preimages'/n),'exactoriginalpreimage:'+n)
check(len(req['input_sha256'])==29,'29inputpins')
for n,h in req['input_sha256'].items():check(sha(R/n)==h,'inputpin:'+n)
for n in ['windows_runtime.py','native_controls.py','windows_results.py','test_windows_runtime.py','test_native_controls.py','test_windows_results.py']:check((R/n).read_bytes()==(O/n).read_bytes(),'unchangedruntimeoracle:'+n)
check(json.loads((R/'windows-profile.json').read_text())['selected_roots']==json.loads((O/'windows-profile.json').read_text())['selected_roots'],'alloldselectedrootsretained')
check(json.loads((R/'windows-profile.json').read_text())['required_subtests']==json.loads((O/'windows-profile.json').read_text())['required_subtests'],'alloldsubIDsretained')
a=ast.parse((O/'qualify_windows.py').read_text());b=ast.parse((R/'qualify_windows.py').read_text());fa={n.name:ast.dump(n,include_attributes=False) for n in a.body if isinstance(n,(ast.FunctionDef,ast.AsyncFunctionDef))};fb={n.name:ast.dump(n,include_attributes=False) for n in b.body if isinstance(n,(ast.FunctionDef,ast.AsyncFunctionDef))};changed=[n for n in fa if fa[n]!=fb[n]];check(changed==['metadata_gate','validate_go_list','main'],'only3controllerfunctiondeltas')
proof=R/'proof';proof.mkdir(exist_ok=True);index=proof/'source.index';env=dict(os.environ,GIT_INDEX_FILE=str(index));git=R.parent.parent/'circula-currentmain-preservation-20261225/native-objects.git';calls=[]
def run(args,data=None):
 p=subprocess.run(['git','--git-dir='+str(git),*args],input=data,capture_output=True,env=env);i=len(calls);(proof/f'{i:02d}.stdout').write_bytes(p.stdout);(proof/f'{i:02d}.stderr').write_bytes(p.stderr);calls.append({'argv':args,'exit':p.returncode,'stdout_sha256':hashlib.sha256(p.stdout).hexdigest(),'stderr_sha256':hashlib.sha256(p.stderr).hexdigest()});check(p.returncode==0,f'gitcommand:{i}');return p.stdout.decode().strip()
old=run(['ls-tree','-r',spec['baseline_tree']]);om=dict(l.split('\t',1)[::-1] for l in old.splitlines());run(['read-tree',spec['baseline_tree']])
mapping={n:n for n in spec['modified']}|spec['added']
for n,dest in sorted(mapping.items()):
 blob=run(['hash-object','-w','--stdin'],(R/n).read_bytes());run(['update-index','--add','--cacheinfo','100644',blob,'cmd/circula/'+dest])
tree=run(['write-tree','--missing-ok']);check(tree==spec['candidate_tree']=='801bffd8d25ba35a7e30454c21bdae743f8e6476','exact801btree')
new=run(['ls-tree','-r',tree]);nm=dict(l.split('\t',1)[::-1] for l in new.splitlines());check(len(om)==2703 and len(nm)==2714,'fullleafcounts')
check(set(n for n in nm if nm[n]!=om.get(n))=={'cmd/circula/'+n for n in mapping.values()},'exact22pathdelta')
for n in spec['modified']:check(run(['hash-object',str(R/'preimages'/n)])==om['cmd/circula/'+n].split()[-1],'originalnativeblob:'+n)
result={'status':'SOURCE_AND_NATIVE_GIT_METADATA_CHECKS_PASS_NOT_GO_NATIVE_ACCEPTANCE','checks':checks,'check_count':len(checks),'changed_controller_functions':changed,'candidate':tree,'paths':[len(om),len(nm)],'payloads':22,'modified':11,'added':11,'input_pins':29,'expected_archived_inputs':31,'preimages':11,'total_archived_bindings':42,'git_commands':calls,'limits':['SparseGitmetadata withmissingunchangedblobcontents allowed, notfullcheckout/originalancestry/Goformat-parse-compile/nativeacceptance.','No Go/SDK/browser/controller runtime execution; Pythonstdlib+ordinaryGitonly.','candidateadvisorybaseline correctedto5a955/2711; payload/preimagebytesexactLinux, fullcandidateJSONintentionallynotbyteexactoldLinuxmetadata.']}
(R/'writer-checks.json').write_text(json.dumps(result,indent=2)+'\n');print(json.dumps({k:v for k,v in result.items() if k not in ['checks','git_commands','limits']}))
