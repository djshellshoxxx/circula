"""Source-only profile freeze checks. No Go, SDK, controller main or child execution."""
import ast
import hashlib
import json
from pathlib import Path
import runpy
ROOT=Path(__file__).resolve().parent
# qualify.py entrypoint is guarded; import-safe bindings only.
m=runpy.run_path(str(ROOT/'qualify.py'),run_name='profile_source_checks')
sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest()
r=json.loads((ROOT/'request.json').read_text());spec=json.loads((ROOT/'candidate.json').read_text())
assert r['status']=='PREPARED_NOT_OPEN' and r['launch_authorized'] is False
assert len(m['PAYLOADS'])==22 and len(m['REPAIR_PATHS'])==11 and len(m['TEST_PATHS'])==11
assert len(m['INPUT_PINS'])==26 and len(m['REQUIRED_INPUTS'])==27
assert len(spec['modified'])==11 and len(spec['added'])==11
assert r['candidate_paths']==list(m['CANDIDATE_PATHS']) and r['modified_paths']==list(m['REPAIR_PATHS']) and r['added_paths']==list(m['TEST_PATHS'])
assert spec['candidate_tree']==r['candidate_tree']==m['CANDIDATE']=='801bffd8d25ba35a7e30454c21bdae743f8e6476'
for dest,name,key in m['PAYLOADS']:
 assert spec['payloads'][name]==r[key]==sha(ROOT/name)
 assert dest=='cmd/circula/'+spec['added'].get(name,name)
for name in spec['modified']:
 assert r[name.removesuffix('.go')+'_preimage_sha256']==spec['preimages'][name]==sha(ROOT/'preimages'/name)
for name,key in m['INPUT_PINS']:assert r[key]==sha(ROOT/name)
assert len(m['SELECTED_TESTS'])==27 and len(m['REQUIRED_SUBTESTS'])==31
assert json.loads((ROOT/'guarded-mocks.json').read_text())['real_process_attempts']==[]
assert json.loads((ROOT/'guarded-mocks.json').read_text())['methods']==36
old=ROOT.parents[1]/'circula-backup216-singlelink-repair-20261226/linux-profile-v2'
assert (ROOT/'native_controls.py').read_bytes()==(old/'native_controls.py').read_bytes()
assert (ROOT/'test_native_controls.py').read_bytes()==(old/'test_native_controls.py').read_bytes()
assert (ROOT/'test_controller.py').read_bytes()==(old/'test_controller.py').read_bytes()
current=ast.parse((ROOT/'qualify.py').read_text());original=ast.parse((old/'qualify.py').read_text())
a={n.name:ast.dump(n) for n in original.body if isinstance(n,(ast.FunctionDef,ast.AsyncFunctionDef))};b={n.name:ast.dump(n) for n in current.body if isinstance(n,(ast.FunctionDef,ast.AsyncFunctionDef))};changed=[n for n in a if a[n]!=b[n]]
assert set(changed)=={'create_candidate','workflow_admission','validate_go_list','main'}
assert set(b)-set(a)=={'compile_candidate','validate_test_command_accounting'}
proof={'status':'SOURCE_PREPARED_NOT_OPEN_NATIVE_UNEXECUTED','candidate_tree':m['CANDIDATE'],'payloads':22,'original_preimages':11,'modified':11,'added':11,'tracked_paths':2714,'input_pins':26,'executed_inputs_including_request':27,'actualworkflow_extra_binding':1,'selected_roots':27,'required_subtests':31,'pass_identities_each_mode':58,'package_terminal_each_mode':1,'stdlib_guarded_mock_methods':36,'private_git_fixture_methods':1,'Go_or_native_execution':False,'changed_controller_functions':changed,'new_controller_functions':sorted(set(b)-set(a)),'runtime_functions_unchanged':sorted(set(a)-set(changed)),'files':{str(p.relative_to(ROOT)):{'bytes':p.stat().st_size,'sha256':sha(p)} for p in sorted(ROOT.rglob('*')) if p.is_file() and '__pycache__' not in p.parts and p.name!='writer-checks.json'},'limitations':['Source/mock/privateGitfixture evidence only, not Go formatting/compilation/runtime or platform readiness.','Native Linux excludes Windows/unknown-platform files; no fallback/Windows/Mac/fullsuite/native claim.','Native old controller resource/process limitations retained; boundary hashing not continuous; no reservation/hardRSS caps/escape containment.']}
(ROOT/'writer-checks.json').write_text(json.dumps(proof,indent=2)+'\n');print(json.dumps({k:v for k,v in proof.items() if k not in ['files','runtime_functions_unchanged','limitations']}))
