"""Independent revised Mac prepared-profile audit. Read-only except review-macos-prelaunch JSON."""
import ast
import copy
import hashlib
import json
from pathlib import Path
import re
import sys

ROOT=Path(__file__).resolve().parent
PROFILE=ROOT/'macos-profile'
SAVED=ROOT/'saved-macos-draft1'
OLD=ROOT.parent/'circula-backup216-removal-native-v2-20261226'

def binding(path):
    data=path.read_bytes()
    return {'bytes':len(data),'sha256':hashlib.sha256(data).hexdigest()}

def blob(data):
    return hashlib.sha1(b'blob '+str(len(data)).encode()+b'\0'+data).hexdigest()

def functions(text):
    return {node.name:ast.get_source_segment(text,node) for node in ast.parse(text).body if isinstance(node,ast.FunctionDef)}

def literals(text):
    result={}
    for node in ast.parse(text).body:
        if isinstance(node,ast.Assign) and len(node.targets)==1 and isinstance(node.targets[0],ast.Name):
            try:result[node.targets[0].id]=ast.literal_eval(node.value)
            except (ValueError,TypeError):pass
    return result

def main():
    request=json.loads((PROFILE/'request.json').read_text())
    candidate=json.loads((PROFILE/'candidate.json').read_text())
    source_review=json.loads((ROOT/'review.json').read_text())
    text=(PROFILE/'qualify.py').read_text()
    saved_text=(SAVED/'qualify.py').read_text()
    assert binding(PROFILE/'qualify.py')['sha256']=='699fea9e17b5dcb67f33ab3e213be3562c38cfd5339c3fd6139a3687f4fc0ffe'
    assert binding(PROFILE/'request.json')['sha256']=='499deea2f8e72dbc1d7999042c025e411b33b95a967f19bbd54a420e8cf1ad59'
    assert binding(PROFILE/'writer-checks.json')['sha256']=='5c87ad51a96df81dc9ba01797739c23e4e9c3d8720623abe2d73c5600a9d6fd5'
    old_line="require(git('status', '--porcelain=v1', '--untracked-files=all').splitlines() == expected_unstaged,"
    new_line="require(sorted(git('status', '--porcelain=v1', '--untracked-files=all').splitlines(), key=lambda line: line[3:]) == expected_unstaged,"
    assert saved_text.count(old_line)==1 and text==saved_text.replace(old_line,new_line,1)
    constants=literals(text)
    payloads=constants['PAYLOADS']
    assert len(payloads)==len(set(path for path,_,_ in payloads))==17
    assert len({name for _,name,_ in payloads})==17
    assert request['status']=='PREPARED_NOT_OPEN' and request['launch_authorized'] is False
    assert (PROFILE/'request.json').read_bytes()==(PROFILE/'prepared-request.json').read_bytes()
    assert request['head']==candidate['baseline']==source_review['source']==constants['HEAD']=='6e7c999b7c02ff4f3f85256b68235c8f923a921f'
    assert request['tree']==candidate['baseline_tree']==constants['TREE']=='5ab754376332c0ca38c0925766450594730c73a0'
    assert request['candidate_tree']==candidate['candidate_tree']==constants['CANDIDATE']=='942eb30bec25c5a236aaeb8d6af31b91702f837a'
    assert request['main_observed']==constants['MAIN']=='92e00eb4d805d62d62c84956b86c43b3b71a4350'
    assert request['prefix']==constants['PREFIX']=='reconciliation/2026-12-26-backup216-singlelink-repair/macos-profile'
    assert request['workflow_path']==constants['WORKFLOW_PATH']=='.github/workflows/circula-backup216-singlelink-macos-native.yml'
    assert request['launch_message']==constants['MESSAGE']=='Qualify isolated PR216 confirmed link callers macOS 20261226'
    assert request['candidate_paths']==[path for path,_,_ in payloads]
    assert request['modified_paths']==[path for path,_,_ in payloads[:10]]
    assert request['added_paths']==[path for path,_,_ in payloads[10:]]
    assert request['baseline_tracked_files']==candidate['baseline_tracked_paths']==2703
    assert request['candidate_tracked_files']==candidate['tracked_paths']==2710
    assert candidate['payload_count']==17 and len(candidate['modified'])==10 and len(candidate['added'])==7
    pins=[('qualify.py','controller_sha256'),('workflow.yml','workflow_sha256'),('native_controls.py','native_controls_sha256')]+[(name,key) for _,name,key in payloads]
    assert len(pins)==20
    for name,key in pins:assert binding(PROFILE/name)['sha256']==request[key]
    source={item['path']:item for item in json.loads((ROOT/'audit/source-go.json').read_text())['files']}
    package={path:item['content'].encode() for path,item in source.items()}
    tree={}
    for entry in (ROOT/'tree-13.stdout').read_bytes().split(b'\0'):
        if entry:
            metadata,path=entry.split(b'\t',1);tree[path.decode()]=metadata.decode().split()
    payload_proof={}
    preimage_proof={}
    for path,name,key in payloads:
        data=(PROFILE/name).read_bytes()
        assert binding(PROFILE/name)['sha256']==request[key]==candidate['payloads'][name]
        assert tree[path]==['100644','blob',blob(data)]
        assert data==(ROOT/'native-profile'/name).read_bytes()
        package[path]=data
        payload_proof[path]={'filename':name,'git_blob':blob(data),**binding(PROFILE/name)}
    for path,name,_ in payloads[:10]:
        data=(PROFILE/'preimages'/name).read_bytes()
        assert data==source[path]['content'].encode() and blob(data)==source[path]['sha']
        assert binding(PROFILE/'preimages'/name)['sha256']==request[name.removesuffix('.go')+'_preimage_sha256']==candidate['preimages'][name]
        preimage_proof[path]={'git_blob':blob(data),**binding(PROFILE/'preimages'/name)}
    witnesses={}
    for name in ('backup_path_hardening_test.go','fileident_unix.go','fileident_other.go','lock_symlink_unix_test.go'):
        path='cmd/circula/'+name;file=PROFILE/('readback-cmd__circula__'+name);data=file.read_bytes()
        assert data==source[path]['content'].encode() and blob(data)==source[path]['sha']
        witnesses[path]={'git_blob':blob(data),**binding(file)}
    for name in ('go.mod','go.sum'):
        file=PROFILE/('readback-'+name);data=file.read_bytes()
        assert binding(file)['sha256']==request['module_files'][name]['sha256'] and blob(data)==request['module_files'][name]['blob']
        witnesses[name]={'git_blob':blob(data),**binding(file)}
    previous=json.loads((OLD/'prepared-request.json').read_text())
    assert request['selected_tests']==previous['selected_tests']+['TestZeroFileRefusesReplacedName']==list(constants['SELECTED_TESTS'])
    assert request['required_subtests']==previous['required_subtests']==list(constants['REQUIRED_SUBTESTS'])
    assert len(package)==156
    definitions={}
    for path,data in package.items():
        for name in re.findall(r'^func (Test\w+)\(t \*testing\.T\)',data.decode(),re.M):definitions.setdefault(name,[]).append(path)
    assert all(len(definitions.get(name,[]))==1 for name in request['selected_tests'])
    assert len(request['selected_tests'])==len(set(request['selected_tests']))==27
    assert len(request['required_subtests'])==len(set(request['required_subtests']))==31
    assert len(set(request['selected_tests'])|set(request['required_subtests']))==58
    assert definitions['TestZeroFileRefusesReplacedName']==['cmd/circula/backup_path_hardening_test.go']
    assert witnesses['cmd/circula/backup_path_hardening_test.go']['sha256']=='fe0f3f67bff022b81abda2b74a62c45faca1ae6d6b8725e86507073b26c51100'
    assert request['actual_go_required']=='go1.26.12 darwin/amd64' and request['cgo_enabled']=='1' and request['race'] is True
    old_functions=functions((OLD/'qualify.py').read_text());new_functions=functions(text);draft_functions=functions(saved_text)
    changed=sorted(name for name in old_functions if old_functions[name]!=new_functions[name])
    unchanged=sorted(name for name in old_functions if old_functions[name]==new_functions[name])
    assert changed==['create_candidate','main','validate_pass_events','workflow_admission']
    assert set(new_functions)-set(old_functions)=={'validate_go_list'}
    assert len(unchanged)==20
    assert all(new_functions[name]==draft_functions[name] for name in draft_functions if name!='create_candidate')
    normalized_oracle=old_functions['validate_pass_events'].replace('len(selected) == 26 and len(set(selected)) == 26','len(selected) == 27 and len(set(selected)) == 27').replace('len(required) == 57','len(required) == 58').replace('unique26root31sub','unique27root31sub').replace('exact57identities','exact58identities')
    assert new_functions['validate_pass_events']==normalized_oracle
    assert 'parse_meminfo' not in new_functions and '/proc/meminfo' not in text
    for name in ('parse_vm_stat','sample_capacity','cleanup_process_group','run','initialize','source_manifest','source_binding','input_sdk_binding','execute'):
        assert old_functions[name]==new_functions[name]
    for name in ('native_controls.py','test_native_controls.py'):
        assert (PROFILE/name).read_bytes()==(OLD/name).read_bytes()
    preservation=json.loads((ROOT/'macos-draft1-preservation.json').read_text())
    saved_names={str(file.relative_to(SAVED)) for file in SAVED.rglob('*') if file.is_file()}
    assert len(preservation['files'])==len(saved_names)==54 and set(preservation['files'])==saved_names
    for name,expected in preservation['files'].items():assert binding(SAVED/name)==expected
    draft_request=json.loads((SAVED/'request.json').read_text())
    assert set(request)==set(draft_request)
    assert {key for key in request if request[key]!=draft_request[key]}=={'controller_sha256','blockers'}
    assert hashlib.sha256((OLD/'request.json').read_bytes()).hexdigest()=='0c031b2a3ad103ca36a79e146bb851c1f79afca920c90777a7ee22eebf144efc'
    assert json.loads((OLD/'request.json').read_text())['status']=='CLOSED'
    fixture=PROFILE/'git-fixture-evidence'
    receipts=json.loads((fixture/'receipts.json').read_text());assert len(receipts)==7
    fixture_streams={}
    for index,receipt in enumerate(receipts):
        assert receipt['exit']==0
        for stream in ('stdout','stderr'):
            file=fixture/('%02d.%s.raw'%(index,stream));meta=binding(file)
            assert meta=={'bytes':receipt[stream+'_bytes'],'sha256':receipt[stream+'_sha256']}
            fixture_streams[file.name]=meta
    retained=(PROFILE/'prior-linux-v1-23.stdout.raw').read_bytes()
    assert hashlib.sha256(retained).hexdigest()=='f4ae930734c0b9627fda8c3801e0840552c50ef5c2c6e124bf9ee41532f26316'
    assert (fixture/'04.stdout.raw').read_bytes()==retained
    inventory=retained.decode().splitlines()
    expected_inventory=sorted([' M '+path for path in request['modified_paths']]+['?? '+path for path in request['added_paths']],key=lambda line:line[3:])
    assert inventory!=expected_inventory and sorted(inventory,key=lambda line:line[3:])==expected_inventory
    expected_staged=sorted(['M\t'+path for path in request['modified_paths']]+['A\t'+path for path in request['added_paths']],key=lambda line:line[2:])
    assert (fixture/'06.stdout.raw').read_text().splitlines()==expected_staged
    assert (PROFILE/'test_candidate_inventory.py').read_text().count('def test_')==4
    replay=json.loads((ROOT/'review-macos-prelaunch-git-replay.json').read_text())
    assert replay['methods']==33 and replay['failures']==replay['errors']==replay['skips']==0 and len(replay['private_git_calls_replayed'])==7
    tests=[]
    for label,methods in [('author',33),('independent',14)]:
        stderr=ROOT/('review-macos-prelaunch-'+label+'.stderr.raw');log=stderr.read_text()
        assert re.search(r'^Ran '+str(methods)+r' tests in ',log,re.M) and log.endswith('\nOK\n') and 'skipped=' not in log
        tests.append({'label':label,'methods':methods,'failures':0,'skips':0,'stdout':binding(ROOT/('review-macos-prelaunch-'+label+'.stdout.raw')),'stderr':binding(stderr),'summary':log.splitlines()[-3:]})
    workflow=(PROFILE/'workflow.yml').read_text()
    assert binding(PROFILE/'workflow.yml')['sha256']=='771a8d9a8cc2ed5c1d2e56eb98824b3cfc54e9dccb6bc4a415862ceb849210ea'
    assert 'runs-on: macos-15-intel' in workflow and 'timeout-minutes: 40' in workflow
    assert 'contents: read' in workflow and 'cancel-in-progress: false' in workflow
    assert workflow.count('persist-credentials: false')==2 and 'ref: ${{ github.sha }}' in workflow and 'ref: '+constants['HEAD'] in workflow
    assert constants['PREFIX']+'/request.json' in workflow and constants['WORKFLOW_PATH'] in workflow
    assert "github.event.head_commit.message == '"+constants['MESSAGE']+"'" in workflow
    assert workflow.index("module['workflow_admission']")<workflow.index('name: Check out exact PR216 source separately')<workflow.index('actions/setup-go@')
    assert 'python3 -I' in workflow and 'if: always()' in workflow
    assert 'folder.parents[len(Path(PREFIX).parts) - 1] / WORKFLOW_PATH' in new_functions['workflow_admission']
    opened=copy.deepcopy(request);opened.update(status='OPEN',launch_authorized=True)
    assert {key for key in request if request[key]!=opened[key]}=={'status','launch_authorized'}
    opened_bytes=(json.dumps(opened,indent=2)+'\n').encode()
    files={file.name:binding(file) for file in PROFILE.iterdir() if file.is_file()}
    report={'status':'INDEPENDENT_REVISED_MACOS_PRELAUNCH_STATIC_CHECKS_PASS_PREPARED_ONLY','reviewer':'/root/singlelink_review','python':sys.version,'extra_python_packages':[],
        'source':request['head'],'source_tree':request['tree'],'candidate_tree':request['candidate_tree'],'tracked_paths':2710,
        'profile_files':files,'source_review':binding(ROOT/'review.json'),'tree_review':binding(ROOT/'review-tree.json'),
        'payloads':payload_proof,'preimages_original6e7':preimage_proof,'source_witnesses':witnesses,'native_required_inputs':21,'hash_pins':20,
        'candidate_package_Go_files':156,'every27selected_root_unique_source_definition':True,
        'per_mode_expectation':{'roots':27,'subtests':31,'PASS_test_sub_ids':58,'package_PASS':1,'terminals':59,'skip_fail':0,'modes':['normal','race']},
        'runtime_function_preservation':{'unchanged20_from_MacV2':unchanged,'four_adapted':changed,'pure_added':'validate_go_list','all_functions_except_create_candidate_byte_exact_initial_draft':True,'entire_controller_equals_initial_draft_plus_only_one_canonical_sort_wrapper':True,'Darwin_vm_stat_and_EPERM_cleanup_not_replaced':True},
        'source_and_pin_deltas':'Product17payloads/preimages/workflow/helpers unchanged. Request changes from initialdraft onlycontroller_sha256 and explanatoryblockers; finalOPEN may change onlystatus/launchbool.',
        'initial_draft_preservation':{'files':54,'all_bytes_exact':True,'manifest':binding(ROOT/'macos-draft1-preservation.json'),'reviewer_blocked_draft':binding(ROOT/'review-macos-prelaunch-draft1.json')},
        'inventory_regression':{'retained_status_sha256':hashlib.sha256(retained).hexdigest(),'lines':17,'tracked':10,'untracked':7,'retained_status_equals_saved_private_Git_status':True,'writer_private_Git_receipts':7,'writer_private_Git_RAW_streams':14,'streams':fixture_streams,'reviewer_fresh_Git_executed':False,'author_Git_scenario_replayed':binding(ROOT/'review-macos-prelaunch-git-replay.json'),'independent_full_create_candidate_positive_and_before_staging_mutants_PASS':True,'staged_inventory_strict_unchanged':True},
        'tests':tests,'author_test_scope':'All33author methods executed with seven preserved Git responses replayed for oneprivateGitfixture; no freshGit/ref/native launch. Other32useoriginalmocks. Fourteenindependenttests arepuremocks.',
        'reviewer_code':{name:binding(ROOT/name) for name in ['review-macos-prelaunch-tests.py','review-macos-prelaunch-author-runner.py','review-macos-prelaunch-checks.py']},
        'reviewed_OPEN_transition':{'only_keys':['status','launch_authorized'],'from':{'status':'PREPARED_NOT_OPEN','launch_authorized':False},'to':{'status':'OPEN','launch_authorized':True},'all20pins_and_allother_request_values_immutable':True,'expected_bytes':len(opened_bytes),'expected_sha256':hashlib.sha256(opened_bytes).hexdigest()},
        'native_executed':False,'formal_approval':False,'findings':[]}
    (ROOT/'review-macos-prelaunch-checks.json').write_text(json.dumps(report,indent=2)+'\n')
    print(json.dumps({'status':report['status'],'checks':binding(ROOT/'review-macos-prelaunch-checks.json'),'OPEN':report['reviewed_OPEN_transition']},indent=2))

if __name__=='__main__':main()
