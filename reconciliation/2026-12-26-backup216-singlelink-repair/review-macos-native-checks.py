"""Independent Mac artifact/source/RAW review. Executes only frozen pure validators, never native controllers."""
from collections import Counter
import ast
import hashlib
import json
import math
from pathlib import Path,PurePosixPath
import re
import stat
import sys
import types
import zipfile

ROOT=Path(__file__).resolve().parent
LAUNCH='e7a7cd57b199e3e7ffaf9363067c15fa9e1eee6c'
SOURCE='6e7c999b7c02ff4f3f85256b68235c8f923a921f'
TREE='5ab754376332c0ca38c0925766450594730c73a0'
CANDIDATE='942eb30bec25c5a236aaeb8d6af31b91702f837a'
OPEN_SHA='4aa2871010f160d34e53530c1d294ff5a363e79e802a6785d5be7d2d310c8907'

def sha(data):return hashlib.sha256(data).hexdigest()
def binding(path):
    data=path.read_bytes();return {'bytes':len(data),'sha256':sha(data)}
def blob(data):return hashlib.sha1(b'blob '+str(len(data)).encode()+b'\0'+data).hexdigest()
def pairs(values):
    result={}
    for key,value in values:
        assert key not in result,'duplicate JSON key'
        result[key]=value
    return result

def strict(raw):return json.loads(raw,object_pairs_hook=pairs,parse_constant=lambda value:(_ for _ in ()).throw(ValueError(value)))
def tree_entries(raw):
    result={}
    for entry in raw.split(b'\0'):
        if entry:
            meta,path=entry.split(b'\t',1);assert path.decode() not in result
            result[path.decode()]=meta.decode().split()
    return result

def tree_hash(entries):
    def visit(items):
        dirs={};rows=[]
        for path,meta in items.items():
            name,sep,tail=path.partition('/')
            if sep:dirs.setdefault(name,{})[tail]=meta
            else:rows.append((name.encode(),False,meta[0],meta[2]))
        for name,items in dirs.items():rows.append((name.encode(),True,'40000',visit(items)))
        rows.sort(key=lambda item:item[0]+(b'/' if item[1] else b''))
        raw=b''.join(mode.encode()+b' '+name+b'\0'+bytes.fromhex(identity) for name,isdir,mode,identity in rows)
        return hashlib.sha1(b'tree '+str(len(raw)).encode()+b'\0'+raw).hexdigest()
    return visit(entries)

def main():
    archive_path=ROOT/'macos-original-artifact.zip';log_path=ROOT/'macos-native-job.log'
    assert binding(archive_path)=={'bytes':2137398,'sha256':'837e9d0dd78414be1344dbb808630d1d1f02ec960db080dfd032327d1f30b6b0'}
    assert binding(log_path)=={'bytes':226155,'sha256':'15b621f483ba5618e0c64faf1636f3ebb16a7455a0b8e51eee2e4604e6d76bcb'}
    with zipfile.ZipFile(archive_path) as archive:
        infos=archive.infolist();names=[entry.filename for entry in infos]
        assert len(names)==len(set(names))==len(set(name.casefold() for name in names))==219 and archive.testzip() is None
        contents={}
        for entry in infos:
            path=PurePosixPath(entry.filename)
            assert not path.is_absolute() and '..' not in path.parts and '\\' not in entry.filename and ':' not in entry.filename
            assert not entry.is_dir() and not stat.S_ISLNK(entry.external_attr>>16)
            raw=archive.read(entry);assert len(raw)==entry.file_size
            file=ROOT/'macos-native'/entry.filename
            assert stat.S_ISREG(file.lstat().st_mode) and stat.S_IMODE(file.stat().st_mode)==0o600 and file.read_bytes()==raw
            contents[entry.filename]=raw
    assert stat.S_IMODE((ROOT/'macos-native').stat().st_mode)==0o700
    assert stat.S_IMODE(archive_path.stat().st_mode)==stat.S_IMODE(log_path.stat().st_mode)==0o600
    js={name:strict(raw) for name,raw in contents.items() if name.endswith('.json')}
    manifest=js['evidence-manifest.json'];assert set(manifest)==set(contents)-{'evidence-manifest.json'} and len(manifest)==218
    for name,meta in manifest.items():assert meta=={'bytes':len(contents[name]),'sha256':sha(contents[name])}
    request=js['inputs/request.json'];assert len(contents['inputs/request.json'])==10481 and sha(contents['inputs/request.json'])==OPEN_SHA
    assert request['status']=='OPEN' and request['launch_authorized'] is True
    assert request['head']==SOURCE and request['tree']==TREE and request['candidate_tree']==CANDIDATE
    prelaunch=strict((ROOT/'review-macos-prelaunch-checks.json').read_bytes())
    code=contents['inputs/qualify.py'];assert sha(code)==request['controller_sha256']=='699fea9e17b5dcb67f33ab3e213be3562c38cfd5339c3fd6139a3687f4fc0ffe'
    constants={}
    for node in ast.parse(code.decode()).body:
        if isinstance(node,ast.Assign) and len(node.targets)==1 and isinstance(node.targets[0],ast.Name):
            try:constants[node.targets[0].id]=ast.literal_eval(node.value)
            except (ValueError,TypeError):pass
    payloads=constants['PAYLOADS'];assert len(payloads)==17
    pins=[('qualify.py','controller_sha256'),('workflow.yml','workflow_sha256'),('native_controls.py','native_controls_sha256')]+[(name,key) for _,name,key in payloads]
    inputs={name:sha(contents['inputs/'+name]) for name in ['request.json']+[name for name,key in pins]}
    assert len(inputs)==21 and inputs==js['workflow-input-hashes.json']==js['input-hashes.json']==js['tools-after.json']['inputs']
    for name,key in pins:
        assert inputs[name]==request[key]==prelaunch['profile_files'][name]['sha256']
    assert contents['inputs/workflow.yml']==contents['inputs/actual-workflow.yml']
    assert sha(contents['inputs/workflow.yml'])=='771a8d9a8cc2ed5c1d2e56eb98824b3cfc54e9dccb6bc4a415862ceb849210ea'
    expected_archived=set(inputs)|{'actual-workflow.yml'}|{'baseline-'+name for _,name,_ in payloads[:10]}
    assert {name.removeprefix('inputs/') for name in names if name.startswith('inputs/')}==expected_archived and len(expected_archived)==32
    baseline=js['baseline-before-manifest.json'];candidate=js['candidate-before-manifest.json']
    assert len(baseline)==2703 and len(candidate)==2710
    source={item['path']:item for item in strict((ROOT/'audit/source-go.json').read_bytes())['files']}
    for path,item in source.items():
        data=item['content'].encode();assert baseline[path]['sha256']==sha(data) and baseline[path]['bytes']==len(data) and baseline[path]['git_blob']==blob(data)==item['sha']
    expected_candidate=dict(baseline)
    for path,name,key in payloads:
        data=contents['inputs/'+name]
        assert sha(data)==request[key]
        expected_candidate[path]={'bytes':len(data),'sha256':sha(data),'git_blob':blob(data),'git_mode':'100644'}
    assert candidate==expected_candidate
    assert set(candidate)-set(baseline)==set(request['added_paths'])
    assert {name for name in baseline if baseline[name]!=candidate[name]}==set(request['modified_paths'])
    for path,name,_ in payloads[:10]:
        data=contents['inputs/baseline-'+name];assert data==source[path]['content'].encode()
        assert sha(data)==request[name.removesuffix('.go')+'_preimage_sha256']==baseline[path]['sha256']
    for name in ('candidate-after-normal-manifest.json','candidate-after-race-manifest.json','candidate-final-manifest.json'):assert js[name]==candidate
    receipts=js['receipts.json'];assert len(receipts)==82
    source_path=Path(receipts[0]['cwd']);assert str(source_path)=='/Users/runner/work/circula/circula/source'
    raw_bindings={};control_records=[];journal=[]
    for index,receipt in enumerate(receipts):
        assert receipt['cwd']==str(source_path) and receipt['allowed_exits']==[0] and receipt['environment_overrides']=={}
        assert receipt['error'] is None and receipt['cleanup_errors']==[] and receipt['group_empty_confirmed'] is True
        assert math.isfinite(receipt['seconds']) and receipt['seconds']>=0
        journal.extend(receipt['cleanup_journal'])
        assert not any(entry['result'] in ('os_error','observation_error_fatal','group_drain_grace_expired','reap_timeout') for entry in receipt['cleanup_journal'])
        for stream in ('stdout','stderr'):
            meta=receipt[stream];assert meta['file']=='%02d.%s'%(index,stream)
            data=contents[meta['file']];assert len(data)==meta['bytes'] and sha(data)==meta['sha256']
            raw_bindings[meta['file']]={'bytes':len(data),'sha256':sha(data)}
        assert receipt['stderr']['bytes']==0
        if receipt['control'] is None:
            assert receipt['ok'] is True and receipt['exit']==0 and receipt['reason'] is None and receipt['accepted_expected_control'] is False
        else:
            control_records.append(index);kind=receipt['control']
            assert index<4 and receipt['command'][1]=='-I' and receipt['command'][3:5]==['--fixture',kind]
            assert PurePosixPath(receipt['command'][2]).name=='native_controls.py'
            assert ('NATIVE_'+kind.upper()+'_READY').encode() in contents[receipt['stdout']['file']]
            if kind in ('positive','descendant'):
                assert receipt['ok'] is True and receipt['exit']==0 and receipt['reason'] is None and receipt['accepted_expected_control'] is False
            else:
                assert receipt['ok'] is False and receipt['exit']==-15 and receipt['accepted_expected_control'] is True
                assert receipt['reason']=={'deadline':'deadline_abort','output':'output_budget_abort'}[kind]
        assert receipt['output_budget']==(1024 if receipt['control']=='output' else 128<<20)
    assert control_records==[0,1,2,3] and len(raw_bindings)==164 and sum(meta['bytes'] for meta in raw_bindings.values())==2122559
    assert len(journal)==820 and sum(entry['result']=='skip_sigkill_group_demonstrably_absent' for entry in journal)==82
    assert not any(entry.get('signal')==9 for entry in journal)
    controls=js['native-controls-summary.json'];assert controls['status']=='PASS_FOUR_NATIVE_PROCESS_GROUP_CONTROLS' and controls['product_tests'] is False
    assert [entry['kind'] for entry in controls['controls']]==['positive','descendant','deadline','output']
    for entry in controls['controls']:
        receipt=receipts[entry['receipt']]
        assert entry['exit']==receipt['exit'] and entry['ok']==receipt['ok'] and entry['reason']==receipt['reason'] and entry['group_empty_confirmed'] is True
    log=log_path.read_bytes().decode('utf-8-sig');assert len(log.splitlines())==873 and '##[error]' not in log and '##[warning]' not in log
    logged=[]
    for line in log.splitlines():
        value=re.sub(r'^\S+Z\s+','',line)
        if value.startswith('{"command":'):logged.append(strict(value))
    assert logged==receipts
    assert LAUNCH in log and SOURCE in log and '219 files uploaded' in log and sha(archive_path.read_bytes()) in log
    env=js['environment.json']
    assert env['CGO_ENABLED']=='1' and env['GOTOOLCHAIN']=='local' and env['GOWORK']=='off' and env['GOENV']=='off'
    assert env['GOFLAGS']=='-buildvcs=true -mod=readonly -p=2' and env['GOMAXPROCS']=='2' and env['GOMEMLIMIT']=='700MiB'
    assert env['GIT_DIR']==str(source_path/'.git') and env['GIT_WORK_TREE']==str(source_path) and env['GIT_INDEX_FILE']==str(source_path/'.git/index')
    assert env['GIT_CONFIG_GLOBAL']=='/dev/null' and env['GIT_CONFIG_NOSYSTEM']=='1' and 'HOME' not in env
    assert set(env)=={'CGO_ENABLED','GIT_CONFIG_GLOBAL','GIT_CONFIG_NOSYSTEM','GIT_DIR','GIT_INDEX_FILE','GIT_OPTIONAL_LOCKS','GIT_WORK_TREE','GOCACHE','GOENV','GOFLAGS','GOMAXPROCS','GOMEMLIMIT','GOMODCACHE','GOTMPDIR','GOTOOLCHAIN','GOWORK','LANG','PATH','TMPDIR'}
    before_tools=js['tools-before.json'];after_tools=js['tools-after.json'];sdk=before_tools['sdk'];goenv=before_tools['goenv']
    assert sdk==after_tools['sdk'] and goenv==after_tools['goenv']
    sdkroot=Path(goenv['GOROOT']);assert set(sdk)=={str(sdkroot/'bin'/name) for name in ('go','gofmt')}|{str(sdkroot/'pkg/tool/darwin_amd64'/name) for name in ('compile','link','asm','cgo')}
    assert before_tools['controller_sha256']==sha(code) and before_tools['machine']=='x86_64' and before_tools['mac_ver'][0]=='15.8.3'
    assert goenv['GOMOD']==str(source_path/'go.mod') and goenv['GOOS']=='darwin' and goenv['GOARCH']=='amd64' and goenv['CGO_ENABLED']=='1'
    assert goenv['GOVERSION']=='go1.26.12' and goenv['GOTOOLCHAIN']=='local' and goenv['GOFLAGS']==env['GOFLAGS']
    integrity=js['final-integrity.json'];assert integrity['source_mismatches']==integrity['inputs_mismatches']==integrity['tools_mismatches']==[]
    assert set(integrity['source'])==set(candidate) and set(integrity['inputs'])==set(inputs) and set(integrity['tools'])==set(sdk)
    for path,meta in candidate.items():
        assert integrity['source'][path]['sha256']==meta['sha256'] and integrity['source'][path]['bytes']==meta['bytes']
        assert integrity['source'][path]['executable']==(meta['git_mode']=='100755')
    for name,value in inputs.items():assert integrity['inputs'][name]['sha256']==value and integrity['inputs'][name]['bytes']==len(contents['inputs/'+name])
    for path,value in sdk.items():assert integrity['tools'][path]['sha256']==value
    local=js['candidate-commit.json']['head'];assert local=='8a4e62b77adcd295618c5fe7db43159ac09549c7'
    commit=js['candidate-commit.json'];assert commit['parent']==SOURCE and commit['tree']==CANDIDATE and commit['source_clean'] and commit['buildvcs'] and commit['runner_local_only'] and not commit['published']
    baseline_binding=js['baseline-source-binding.json'];assert baseline_binding['head']==SOURCE and baseline_binding['tree']==TREE and baseline_binding['tracked_paths']==2703 and baseline_binding['clean'] is True
    assert set(baseline_binding['repair_preimages_sha256'])==set(request['modified_paths']) and all(baseline_binding['tests_absent'].values()) and set(baseline_binding['tests_absent'])==set(request['added_paths'])
    def output(index):return contents['%02d.stdout'%index].decode().rstrip('\n')
    baseline_indices=[];candidate_indices=[]
    for index,receipt in enumerate(receipts):
        command=receipt['command']
        if command==['git','rev-parse','--abbrev-ref','HEAD']:assert output(index)=='HEAD'
        if command==['git','rev-parse','HEAD']:assert output(index)==(SOURCE if index<23 else local)
        if command in (['git','rev-parse','HEAD^{tree}'],['git','write-tree']):assert output(index)==(TREE if index<23 else CANDIDATE)
        if command==['git','status','--porcelain=v1','--untracked-files=all'] and index!=23:assert output(index)==''
        if command==['git','show','-s','--format=%P','HEAD']:assert output(index)==SOURCE
        for name in ('go.mod','go.sum'):
            if command==['git','rev-parse','HEAD:'+name]:assert output(index)==request['module_files'][name]['blob']
        if command==['git','ls-tree','-r','-z','HEAD']:
            entries=tree_entries(contents[receipt['stdout']['file']]);expected=baseline if index<23 else candidate
            assert set(entries)==set(expected) and tree_hash(entries)==(TREE if index<23 else CANDIDATE)
            assert all(entries[path]==[meta['git_mode'],'blob',meta['git_blob']] for path,meta in expected.items())
            (baseline_indices if index<23 else candidate_indices).append(index)
    assert baseline_indices==[11,22] and candidate_indices==[37,49,60,70,81]
    inventory=output(23).splitlines();expected=sorted([' M '+path for path in request['modified_paths']]+['?? '+path for path in request['added_paths']],key=lambda line:line[3:])
    assert inventory!=expected and sorted(inventory,key=lambda line:line[3:])==expected
    assert sha(contents['23.stdout'])=='f4ae930734c0b9627fda8c3801e0840552c50ef5c2c6e124bf9ee41532f26316'
    assert output(25).splitlines()==sorted(['M\t'+path for path in request['modified_paths']]+['A\t'+path for path in request['added_paths']],key=lambda line:line[2:])
    assert receipts[24]['command']==['git','add','--',*request['candidate_paths']]
    assert receipts[14]['command'][:2]==[str(sdkroot/'bin/gofmt'),'-l'] and [PurePosixPath(name).name for name in receipts[14]['command'][2:]]==[name for _,name,_ in payloads] and output(14)==''
    assert output(12)==output(72)=='go version go1.26.12 darwin/amd64'
    assert strict(contents['13.stdout'])==strict(contents['71.stdout'])==goenv
    assert receipts[38]['command']==['go','mod','download'] and receipts[39]['command']==['go','mod','verify'] and output(39)=='all modules verified'
    assert receipts[40]['command']==['go','build','-p=1','modernc.org/sqlite']
    q=types.ModuleType('review_macos_native_pure_validators');q.__file__=str(ROOT/'macos-profile/qualify.py');sys.modules[q.__name__]=q
    exec(compile(code.decode(),q.__file__,'exec'),q.__dict__)
    q.SOURCE=source_path
    package=strict(contents['50.stdout']);assert receipts[50]['command']==['go','list','-json','./cmd/circula'];q.validate_go_list(package)
    assert package['Module']['Main'] is True and package['Module']['Dir']==str(source_path) and package['Module']['GoMod']==str(source_path/'go.mod') and package['Module']['GoVersion']=='1.26.12'
    assert set(package['GoFiles'])|set(package['TestGoFiles'])|set(package['IgnoredGoFiles'])=={PurePosixPath(path).name for path in candidate if path.startswith('cmd/circula/') and path.count('/')==2 and path.endswith('.go')}
    mode_summaries={};identity_sets=[]
    for mode,index,race in [('normal',51,False),('race',61,True)]:
        args=['go','test']+(['-race'] if race else [])+['-json','-count=1','-p=2','-parallel=2','-timeout=14m','-run','^('+'|'.join(request['selected_tests'])+')$','./cmd/circula']
        assert receipts[index]['command']==args
        raw=contents['%02d.stdout'%index].decode();events=[strict(line) for line in raw.splitlines()]
        assert len(events)==237 and Counter(event['Action'] for event in events)=={'start':1,'run':58,'output':119,'pass':59}
        q.RECEIPTS[:]=[receipts[index]]
        _,terminal=q.validate_pass_events(raw,request['selected_tests'],receipts[index]['exit'],True)
        expected_ids=set(request['selected_tests'])|set(request['required_subtests']);assert len(expected_ids)==58 and set(terminal)==expected_ids|{''} and all(value=='pass' for value in terminal.values())
        summary=js[mode+'-summary.json'];assert summary['terminal']==terminal and summary['top_level_tests']==27 and summary['subtests']==31 and summary['terminal_count_including_package']==59 and summary['race']==race and summary['exit']==0 and summary['full_suite_executed'] is False
        assert terminal['TestZeroFileRefusesReplacedName']==terminal['TestRetentionRemovalRejectsNonregularAndHardlinkOverwrite']=='pass'
        identity_sets.append(expected_ids);mode_summaries[mode]={'events':237,'PASS_roots':27,'PASS_subtests':31,'PASS_test_sub_IDs':58,'package_PASS':1,'terminal_events':59,'skip_fail':0,'RAW_sha256':sha(contents['%02d.stdout'%index]),'same_original_positive_and_retention_assertions_PASS':True}
    assert identity_sets[0]==identity_sets[1]
    observations=[strict(line) for line in contents['capacity-observations.jsonl'].splitlines()];assert len(observations)==2112
    estimates=[]
    for observation in observations:
        assert observation['command']==['/usr/bin/vm_stat'] and observation['exit']==0 and observation['error'] is None and observation['stderr']=='' and len(observation['stdout'].encode('ascii'))<=65536
        estimate=q.parse_vm_stat(observation['stdout'].encode('ascii'));estimates.append(estimate['memory'])
    for name in ('workflow-admission.json','admission.json'):
        value=js[name];assert value['disk']>=1<<30 and value['memory']>=7<<29
        assert value['memory']==(value['page_counts']['Pages free']+value['page_counts']['Pages inactive'])*value['page_size']
    result=js['result.json'];assert result['status']=='QUALIFIED_SELECTED_NATIVE_MACOS_CONFIRMED_LINK_CALLERS_NORMAL_RACE'
    assert result['baseline_head']==SOURCE and result['baseline_tree']==TREE and result['candidate_head']==local and result['candidate_tree']==CANDIDATE
    assert result['commands']==82 and result['runner_local_only'] and not result['published'] and not result['packaged_application_started']
    assert result['native_go_test_commands_attempted']==2 and result['native_go_test_events_started'] and result['native_go_test_started_events']==116 and result['race_requested'] and result['native_controller_executed'] and result['retention_tests_executed']
    assert result['minimum']=={'disk':110296920064,'memory':4914982912}
    assert min(estimates[1:])==result['minimum']['memory'] and all(value>=2<<30 for value in estimates)
    assert 0<result['seconds']<1800
    api_run=strict((ROOT/'review-macos-native-api-run.json').read_bytes());api_jobs=strict((ROOT/'review-macos-native-api-jobs.json').read_bytes());api_artifacts=strict((ROOT/'review-macos-native-api-artifacts.json').read_bytes());api_commit=strict((ROOT/'review-macos-native-api-launch.json').read_bytes())
    assert api_run['id']==52033321006 and api_run['head_sha']==LAUNCH and api_run['run_attempt']==1 and api_run['status']=='completed' and api_run['conclusion']=='success'
    assert api_run['path']==request['workflow_path'] and api_run['head_commit']['tree_id']=='0058cd4a8204a18d8723c9c7139ee57be717d1ff'
    assert api_commit['sha']==LAUNCH and api_commit['tree']['sha']=='0058cd4a8204a18d8723c9c7139ee57be717d1ff' and [parent['sha'] for parent in api_commit['parents']]==['ba87176fa8a7757b1467d707295e1ec0a47ccecc']
    assert api_jobs['total_count']==len(api_jobs['jobs'])==1;job=api_jobs['jobs'][0]
    assert job['id']==160884741688 and job['head_sha']==LAUNCH and job['run_attempt']==1 and job['conclusion']=='success' and job['labels']==['macos-15-intel']
    assert all(step['status']=='completed' and step['conclusion']=='success' for step in job['steps'])
    assert api_artifacts['total_count']==len(api_artifacts['artifacts'])==1;artifact=api_artifacts['artifacts'][0]
    assert artifact['id']==17945772629 and artifact['size_in_bytes']==2137398 and artifact['digest']=='sha256:'+binding(archive_path)['sha256'] and not artifact['expired']
    assert artifact['workflow_run']['id']==api_run['id'] and artifact['workflow_run']['head_sha']==LAUNCH
    report={'status':'INDEPENDENT_SELECTED_NATIVE_MACOS_NORMAL_RACE_ARTIFACT_PASS','run':api_run['id'],'job':job['id'],'artifact':artifact['id'],'attempt':1,'launch':LAUNCH,'source':SOURCE,'source_tree':TREE,'candidate_tree':CANDIDATE,'runner_local_candidate':local,
        'zip':{**binding(archive_path),'safe_unique_CRC_members':219,'private_exact_extraction':True},'log':{**binding(log_path),'UTF8_lines':873,'all82_printed_receipts_equal_archive':True},
        'api_snapshots':{name:binding(ROOT/name) for name in ['review-macos-native-api-run.json','review-macos-native-api-jobs.json','review-macos-native-api-artifacts.json','review-macos-native-api-launch.json']},
        'evidence_manifest_all218members_verified':True,'members':{name:{'bytes':len(raw),'sha256':sha(raw)} for name,raw in sorted(contents.items())},
        'receipts':82,'ordinary_exit0_commands':78,'native_controls':4,'RAW_streams':164,'RAW_bytes':2122559,'all_stderr_empty':True,'RAW_bindings':raw_bindings,
        'control_observations':controls,'cleanup_journal_records':820,'observed_skip_SIGKILL_decisions':82,'SIGKILL_executed':0,'OS_cleanup_errors':0,
        'baseline_source_paths':2703,'candidate_source_paths':2710,'exact17payload_composition':True,'preimages_original6e7':10,'archived_inputs':32,'native_input_hashes':21,'request_pins':20,
        'both_tree_metadata_hashes_rebuilt_from_all_entries':True,'baseline_manifest_original149knownbody_matches':True,'all_candidate_phase_maps_equal':True,'final_integrity_all_source_inputs_tools_match':True,
        'ordinary_detached_local_candidate_parent6e7_exact942tree_clean':True,'actual_interleaved_inventory_matches_retainedLinuxV1_SHA':sha(contents['23.stdout']),'complete_status_inventory_and_staged_scope_verified':True,
        'SDK6_before_after_final_equal':True,'SDK6':sdk,'Goenv':goenv,'host':{key:before_tools[key] for key in ('python','host_platform','mac_ver','machine')},
        'GoList':{'GoFiles':len(package['GoFiles']),'TestGoFiles':len(package['TestGoFiles']),'IgnoredGoFiles':len(package['IgnoredGoFiles']),'Unixhelpers_originalpositive_compiled_and_Windows_files_ignored':True},
        'modes':mode_summaries,'normal_and_race_same58_IDs':True,'capacity_observations':2112,'all_VM_queries_success_and_free_inactive_parsed':True,'minimum_vm_memory_matches_root_record':True,'minimum_observed':result['minimum'],'runtime_seconds':result['seconds'],
        'bounds':['Only archived byte/metadata/RAW and pure frozen validators used locally; no Go/SDK/native/controller/ref action.','Native whole-source/body Gitblob verification and SDK6 phase hashes are host observations; not local rehash of unarchived whole source/allSDK or continuous monitoring.','Processgroups exclude escaped descendants. This run observed noSIGKILL/noEPERM; it does not establish nativeKILL/EPERM acceptance or historicalMacV1cause.','vm_stat free+inactive heuristic excludespurgeable, is not reservation/immediateavailability. Query/output/resource bounds remaincooperative, no hardRSS/outputcap.','Same58IDs eachmode are repeated observations, not116unique tests. Nofullsuite/fullPR/formal/protection/merge/main/activation qualification.'],
        'missing_required_profile_gates':[],'formal_approval':False,'findings':[]}
    (ROOT/'review-macos-native-checks.json').write_text(json.dumps(report,indent=2)+'\n')
    print(json.dumps({'status':report['status'],'checks':binding(ROOT/'review-macos-native-checks.json'),'modes':mode_summaries,'receipts':82,'RAW_bytes':2122559},indent=2))

if __name__=='__main__':main()
