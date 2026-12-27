"""Prepared actual-main PR216 Windows native retained candidate controller.
Passive import; execute requires independent OPEN request and native Windows.
"""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import sys
import time
import runtime as R
from admission import validate_events, EXCLUDED, SKIP
from pe_buildinfo import parse as parse_pe
INPUT=Path(__file__).resolve().parent
MAIN='92e00eb4d805d62d62c84956b86c43b3b71a4350'
MAIN_TREE='4257381893b828d1a0e14989bb2c81bd3ca9cfcd'
AID_TREE='801bffd8d25ba35a7e30454c21bdae743f8e6476'
PRETRACE='479486432b510561974c956a48d0ef79783bdd3a'
FINAL_TREE='711dadb7c09af8cb98a7990173c243b922cebc7c'
TRACE='docs/TRACEABILITY.md'
TRACE_SHA256='24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67'
TRACE_BLOB='b872e5389370c9fd0cea825001d33e776f6e5b35'
PREFIX='reconciliation/2026-12-27-backup216-main-windows-controller/profile'
WORKFLOW='.github/workflows/circula-backup216-main-windows-controller.yml'
MESSAGE='Qualify actual-main PR216 Windows retained candidate 20261227'
PACKAGE='github.com/djshellshoxxx/circula/cmd/circula'
EVIDENCE=R.EVIDENCE
require=R.require
PHASE='not_initialized'
def load(name):
    return json.loads((INPUT / name).read_text())


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def blob(raw):
    return hashlib.sha1(b'blob ' + str(len(raw)).encode() + b'\0' + raw).hexdigest()


def maps():
    main = {e['path']: {'mode': e['mode'], 'type': e['type'], 'sha': e['sha']}
            for e in load('main-tree.json')['tree'] if e['type'] != 'tree'}
    matrix = load('path-matrix.json')
    delta = [e for e in matrix if e['candidate'] != e['base'] and e['path'] != TRACE]
    require(len(main) == 2711 and len(delta) == 33 and sum(e['main'] is not None for e in delta) == 15,
            'exact main2711 and delta15modified18added required')
    require(all(e['main'] == e['base'] for e in delta), 'candidate original-main preimage drift')
    union = dict(main)
    for e in delta:
        union[e['path']] = e['candidate']
    require(len(union) == 2729, 'union leaf count')
    newer_names = load('union-proof.json')['main_only_changed']
    require(len(newer_names)==len(set(newer_names))==28 and not set(newer_names)&{e['path'] for e in delta}, 'exact distinct28 newer-main-only names')
    newer = {n: main[n] for n in newer_names}
    require(len(newer) == 28, 'all28 newer-main-only leaves required')
    return main, union, delta, newer


MAIN_INPUTS = ('go.mod','go.sum','Makefile','scripts/traceability/main.go','cmd/circula/ops_readiness_test.go','cmd/circula/backup_status.go')
PRIMARY = ('src/cmd/go/internal/load/pkg.go','src/cmd/go/internal/load/test.go','src/debug/buildinfo/buildinfo.go')
STATIC_INPUTS = ('qualify_windows.py','runtime.py','windows_runtime.py','native_controls.py','workflow.yml','selection.json','main-tree.json','path-matrix.json','union-proof.json','Go-primary/LICENSE','generated-TRACEABILITY.md','trace-reuse-proof.json','cwd-proof/upgrade_test.go','cwd-proof/go-test-primary.go','admission.py','admission-contract.json','pe_buildinfo.py','test_controller.py','run_guarded.py','reference/source-records.json','reference/native_controls.py','reference/windows_runtime.py')

def required_inputs():
    _,_,delta,_=maps()
    return set(STATIC_INPUTS) | {'Go-primary/'+n for n in PRIMARY} | {'main-inputs/'+n for n in MAIN_INPUTS} | {'payloads/'+e['path'] for e in delta} | {'preimages/'+e['path'] for e in delta if e['main']}


def git(*args):
    return R.git(*args)


def leafmap(ref):
    result = {}
    for entry in git('ls-tree', '-r', '-z', ref).split('\0'):
        if entry:
            metadata, name = entry.split('\t', 1)
            mode, kind, oid = metadata.split()
            result[name] = {'mode': mode, 'type': kind, 'sha': oid}
    return result


def manifest(expected):
    result = {}
    for name, e in expected.items():
        path = R.SOURCE / name
        require(e['type'] == 'blob' and path.is_file() and not path.is_symlink() and path.resolve().is_relative_to(R.SOURCE) and not any(p.is_symlink() for p in path.parents if p!=R.SOURCE and p.is_relative_to(R.SOURCE)), 'source nonregular: ' + name)
        raw = path.read_bytes()
        require(blob(raw) == e['sha'],
                'source hash/mode mismatch: ' + name)
        result[name] = {'bytes': len(raw), 'sha256': sha(raw), 'git_blob': e['sha'], 'git_mode': e['mode']}
    return result


def source_binding(head, tree, expected, parent=None):
    require(git('rev-parse', '--abbrev-ref', 'HEAD') == 'HEAD' and git('rev-parse', 'HEAD') == head,
            'detached exact source HEAD required')
    require(git('rev-parse', 'HEAD^{tree}') == tree and git('write-tree') == tree, 'HEAD/index tree mismatch')
    require(git('status', '--porcelain=v1', '--untracked-files=all') == '', 'source must stay clean for stamping')
    require(leafmap('HEAD') == expected, 'full exact source tree metadata mismatch')
    if parent:
        require(git('show', '-s', '--format=%P', 'HEAD') == parent, 'ordinary private sole-parent commit required')
    return manifest(expected)


def archive_inputs():
    # Original request bytes survive malformed JSON and incorrect inventory failures.
    require((INPUT/'request.json').is_file() and not (INPUT/'request.json').is_symlink(),'request must be regular')
    raw=(INPUT/'request.json').read_bytes()
    def archive(name,data):
        archived=R.OUT/'inputs'/name
        if archived.exists():require(archived.is_file() and not archived.is_symlink() and archived.read_bytes()==data,'archived immutable input differs: '+name)
        else:R.save_bytes('inputs/'+name,data)
    archive('request.json',raw);hashes={'request.json':sha(raw)};R.SNAPSHOT['inputs']=dict(hashes)
    R.save('request-observation.json',{'sha256':sha(raw),'bytes':len(raw)})
    request=json.loads(raw)
    for name in sorted(required_inputs()):
        path=INPUT/name;require(path.is_file() and not path.is_symlink(),'nonregular/missing input: '+name)
        data=path.read_bytes();archive(name,data);hashes[name]=sha(data);R.SNAPSHOT['inputs'][name]=sha(data)
    R.save('input-hashes.json',hashes)
    require(type(request) is dict and set(request['pins'])==required_inputs(),'exact mandatory input pin inventory required')
    return request,hashes


def admission_contract(request, hashes):
    require(request['status'] == 'OPEN' and request['launch_authorized'] is True and
            isinstance(request['independent_review_sha256'],str) and re.fullmatch('[0-9a-f]{64}',request['independent_review_sha256']) is not None, 'PREPARED_NOT_OPEN')
    require(request['prefix'] == PREFIX and request['workflow_path'] == WORKFLOW and request['launch_message'] == MESSAGE,
            'request namespace/message mismatch')
    require(request['PR216_head']=='6e7c999b7c02ff4f3f85256b68235c8f923a921f' and request['PR216_base']=='3ad8ff2db73f197b8e7e474d9a00635d1dd10e34','original PR216 identity')
    require(request['main'] == MAIN and request['main_tree'] == MAIN_TREE and request['aid_tree'] == AID_TREE and
            request['pretrace_tree'] == PRETRACE and request['final_tree_policy'] == 'REUSE_EXACT_V1_GENERATED_TRACE_AND_TREE_BEFORE_TESTS' and request['final_tree'] == FINAL_TREE and request['generated_trace_sha256'] == TRACE_SHA256,
            'exact source and observed final tree policy mismatch')
    require(set(request['pins']) == required_inputs(), 'exact mandatory input pin inventory required')
    require(all(re.fullmatch('[0-9a-f]{64}',value) and hashes.get(name) == value for name, value in request['pins'].items()), 'input pin mismatch')
    require(request['main_input_paths'] == list(MAIN_INPUTS), 'exact six current-main reference inputs required')
    require(request['actual_go_required'] == 'go1.26.12 windows/amd64' and request['cgo_enabled'] == '0' and
            request['race'] is False and request['baseline_leaves'] == 2711 and request['union_leaves'] == 2729,
            'runtime/source qualification scope mismatch')
    selection = load('selection.json')
    contract=load('admission-contract.json')
    require(selection['selected_roots']==contract['selected_roots'] and selection['required_subtests']==contract['required_subtests'], 'frozen Windows selection contract')
    require(request['selected_roots'] == selection['selected_roots'] and request['required_subtests'] == selection['required_subtests'],
            'exact selected roots/subtests request mismatch')
    require(len(selection['selected_roots']) == 36 and len(set(selection['selected_roots'])) == 36 and
            len(selection['required_subtests']) == 37 and len(set(selection['required_subtests'])) == 37,
            '36roots37subs required, including all four current-main readiness roots')
    main, union, delta, newer = maps()
    require(set(request['payload_paths']) == {e['path'] for e in delta}, 'all33 payload contract required')
    for e in delta:
        path = e['path']
        require(blob((INPUT / 'payloads' / path).read_bytes()) == e['candidate']['sha'], 'payload blob mismatch: ' + path)
        if e['main']:
            require(blob((INPUT / 'preimages' / path).read_bytes()) == e['main']['sha'], 'preimage blob mismatch: ' + path)
    trace=(INPUT/'generated-TRACEABILITY.md').read_bytes()
    proof=load('trace-reuse-proof.json')
    require(sha(trace)==TRACE_SHA256 and blob(trace)==TRACE_BLOB and proof['tree']==FINAL_TREE and proof['generated_trace_sha256']==TRACE_SHA256 and proof['generated_trace_blob']==TRACE_BLOB and proof['generator_write_commands']==1 and proof['freshness_commands']==1 and proof['head_argument']==MAIN and proof['pretrace_tree']==PRETRACE and proof['unchanged_nontrace']==2728, 'exact original native generated TRACE provenance required')
    require(blob((INPUT/'cwd-proof/upgrade_test.go').read_bytes()) == main['cmd/circula/upgrade_test.go']['sha'], 'actual-main relative migration fixture source proof mismatch')
    return selection


def create_combination(main, union, delta, newer):
    paths = [e['path'] for e in delta]
    for e in delta:
        name = e['path']; path = R.SOURCE / name
        if e['main']:
            require(path.read_bytes() == (INPUT / 'preimages' / name).read_bytes(), 'exact main preimage mismatch: ' + name)
        else:
            require(not path.exists(), 'added path already exists: ' + name)
        path.parent.mkdir(parents=True, exist_ok=True)
        raw=(INPUT / 'payloads' / name).read_bytes()
        R.SNAPSHOT.setdefault('source',{})[name]={'bytes':len(raw),'sha256':sha(raw),'git_blob':e['candidate']['sha'],'git_mode':e['candidate']['mode']}
        path.write_bytes(raw)
    expected = sorted([(' M ' if e['main'] else '?? ') + e['path'] for e in delta], key=lambda x: x[3:])
    require(sorted(git('status', '--porcelain=v1', '--untracked-files=all').splitlines(), key=lambda x: x[3:]) == expected,
            'exact unstaged15modified18added scope required')
    git('add', '--', *paths)
    require(git('diff', '--cached', '--name-status', MAIN).splitlines() ==
            sorted([('M\t' if e['main'] else 'A\t') + e['path'] for e in delta], key=lambda x: x[2:]), 'staged33 scope')
    require(git('write-tree') == PRETRACE and leafmap(PRETRACE) == union, 'full2729 pretrace union mismatch')
    pre = manifest(union)
    require(all(union[n] == v for n,v in main.items() if n not in paths) and len(set(main)-set(paths)-{TRACE}) == 2695,
            'all main entries outside33 delta must be preserved')
    require(all(union[n] == v for n,v in newer.items()), 'all28 current-main-only entries preserved')
    R.save('pretrace-manifest.json', pre)
    R.SNAPSHOT['source']=pre
    # V1's one actual generated output is reused verbatim; V2 runs no write/generation.
    generated=(INPUT/'generated-TRACEABILITY.md').read_bytes()
    require(sha(generated)==TRACE_SHA256 and blob(generated)==TRACE_BLOB, 'native TRACE reuse pin mismatch')
    R.SNAPSHOT['source'][TRACE]={'bytes':len(generated),'sha256':TRACE_SHA256,'git_blob':TRACE_BLOB,'git_mode':union[TRACE]['mode']}
    (R.SOURCE/TRACE).write_bytes(generated)
    R.save_bytes('generated/TRACEABILITY.md', generated)
    require(sha(generated)==R.digest(R.SOURCE/TRACE), 'verbatim reused TRACE archive binding')
    final = dict(union); final[TRACE] = dict(union[TRACE], sha=blob(generated))
    require(final[TRACE] != union[TRACE], 'derived TRACE must reflect new explicit MAIN input')
    post = manifest(final)
    require(post.keys() == pre.keys() and all(post[n] == v for n,v in pre.items() if n != TRACE),
            'all2728 non-TRACE fullbyte/mode entries unchanged')
    require(git('diff', '--name-only').splitlines() == [TRACE], 'only TRACE may change after full pretrace union')
    R.run('go', 'run', './scripts/traceability', '-head', MAIN, '-check', '-o', TRACE)
    require((R.SOURCE / TRACE).read_bytes() == generated, 'freshness must remain read-only')
    git('add', '--', TRACE)
    tree = git('write-tree')
    require(tree == FINAL_TREE and leafmap(tree) == final, 'exact native V1 final tree metadata mismatch')
    R.save('observed-final-tree.json', {'tree':tree,'pretrace_tree':PRETRACE,'leaves':2729,'unchanged_nontrace':2728,
            'generated_trace_sha256':sha(generated),'generated_trace_blob':blob(generated),'head_argument':MAIN,'generator_write_commands':0,'freshness_commands':1,'reused_v1_generator_write_commands':1,'reused_v1_trace_sha256':TRACE_SHA256})
    git('-c', 'user.name=Circula isolated qualification', '-c', 'user.email=circula-qualification@invalid',
        'commit', '-m', 'Runner-local actual-main plus full PR216 aid combination')
    head = git('rev-parse', 'HEAD')
    R.SNAPSHOT['source'] = source_binding(head, tree, final, MAIN)
    R.SNAPSHOT['candidate_head'] = head
    R.save('candidate-commit.json', {'head':head,'tree':tree,'parent':MAIN,'published':False,'runner_local_only':True,'buildvcs':True})
    return head, tree, final


GOENV_KEYS=('GOMOD','GOROOT','GOOS','GOARCH','GOHOSTOS','GOHOSTARCH','CGO_ENABLED','GOVERSION','GOTOOLCHAIN','GOFLAGS','GOTOOLDIR','GOWORK')
SDK_PATHS=('VERSION','go.env','bin/go.exe','bin/gofmt.exe','pkg/tool/windows_amd64/compile.exe','pkg/tool/windows_amd64/link.exe','pkg/tool/windows_amd64/asm.exe','pkg/tool/windows_amd64/test2json.exe')


def validate_goenv(env,source):
    sdk=Path(env.get('GOROOT','')).resolve();source=Path(source).resolve()
    require(Path(env.get('GOMOD','')).resolve()==source/'go.mod' and env.get('GOOS')==env.get('GOHOSTOS')=='windows' and env.get('GOARCH')==env.get('GOHOSTARCH')=='amd64' and env.get('CGO_ENABLED')=='0' and env.get('GOVERSION')=='go1.26.12' and env.get('GOTOOLCHAIN')=='local' and env.get('GOFLAGS')=='-buildvcs=true -mod=readonly -p=2' and env.get('GOWORK')=='off' and Path(env.get('GOTOOLDIR','')).resolve()==sdk/'pkg/tool/windows_amd64','SDK/root module/native target/stamping mismatch')
    return sdk


def bind_sdk():
    require(R.run('go','version')=='go version go1.26.12 windows/amd64','native Go version')
    goenv=json.loads(R.run('go','env','-json',*GOENV_KEYS));sdk=validate_goenv(goenv,R.SOURCE)
    for name in ('go','gofmt'):
        require(Path(shutil.which(name,path=R.ENV['PATH']) or '').resolve()==sdk/('bin/'+name+'.exe'),'PATH tool differs from SDK')
    R.SNAPSHOT['tools']={str(sdk/n):R.digest(sdk/n) for n in SDK_PATHS}
    R.SDK_GO=str(sdk/'bin/go.exe')
    R.save('sdk-before.json',{'files':R.SNAPSHOT['tools'],'goenv':goenv})
    return sdk,goenv


def sdk_phase(label):
    R.input_sdk_binding();R.save('phase-binding-'+label+'.json',{'inputs':R.SNAPSHOT['inputs'],'sdk':R.SNAPSHOT['tools'],'workflow':R.SNAPSHOT['workflow'],'binary':R.SNAPSHOT.get('binary',{})})


def validate_go_list(package,final,delta):
    root=R.SOURCE;module=package.get('Module',{})
    require(package.get('Name')=='main' and package.get('ImportPath')==PACKAGE and Path(package.get('Dir','')).resolve()==root/'cmd/circula' and not package.get('Error') and not package.get('Incomplete'),'GoList package/error binding')
    require(module.get('Path')=='github.com/djshellshoxxx/circula' and module.get('Main') is True and Path(module.get('Dir','')).resolve()==root and Path(module.get('GoMod','')).resolve()==root/'go.mod' and module.get('GoVersion')=='1.26.12' and 'Replace' not in module and not module.get('Error'),'GoList actual root module')
    contract=load('admission-contract.json')
    for field in ('GoFiles','TestGoFiles','CgoFiles','XTestGoFiles','IgnoredGoFiles','SFiles','HFiles','CFiles','CXXFiles','MFiles','FFiles','SysoFiles','SwigFiles','SwigCXXFiles'):
        values=package.get(field,[])
        require(type(values) is list and all(type(v) is str and v and '/' not in v and '\\' not in v for v in values) and len(values)==len(set(values)),'GoList array names')
        require(all('cmd/circula/'+v in final for v in values),'GoList source outside bound tree')
        if field in contract['go_list']:
            rule=contract['go_list'][field];require(set(rule['require'])<=set(values) and not set(rule['exclude'])&set(values),'Windows source selection '+field)
    require(not package.get('CgoFiles') and not package.get('XTestGoFiles'),'CGO0 expected package source scope')
    active=set(package.get('GoFiles',[])+package.get('TestGoFiles',[]));ignored=set(package.get('IgnoredGoFiles',[]))
    aid={Path(e['path']).name for e in delta if e['path'].endswith('.go')}
    excluded={'fileident_link_other.go','fileident_link_unknown.go','lock_other.go','lock_unix.go','zz_singlelink_unknown_test.go'}
    require(aid-excluded<=active and excluded<=ignored and not excluded&active,'full33 Windows aid selection')


def parse_buildinfo(raw,head):
    lines=raw.splitlines(); require(lines and lines[0].endswith(': go1.26.12'),'retained Go version')
    settings={};paths=[];modules=[]
    for line in lines[1:]:
        fields=line.strip().split('\t')
        if fields[0]=='path': paths.append(fields[1:])
        elif fields[0]=='mod': modules.append(fields[1:])
        elif fields[0]=='=>': raise RuntimeError('replacement module in buildinfo')
        elif fields[0]=='build':
            require(len(fields)==2 and '=' in fields[1],'malformed build setting');key,value=fields[1].split('=',1);require(key not in settings,'duplicate build setting');settings[key]=value
    require(len(paths)==1 and paths[0] in ([PACKAGE],[PACKAGE+'.test']) and len(modules)==1 and modules[0][0]=='github.com/djshellshoxxx/circula','retained package/module')
    expected={'GOOS':'windows','GOARCH':'amd64','CGO_ENABLED':'0','vcs':'git','vcs.revision':head,'vcs.modified':'false'}
    require(all(settings.get(k)==v for k,v in expected.items()) and '-race' not in settings,'retained PE target/VCS/normal metadata')
    return settings


def retained_metadata(binary,head):
    before=R.digest(binary);raw=R.run('go','version','-m',str(binary));settings=parse_buildinfo(raw,head)
    passive=parse_pe(binary.read_bytes());require(passive['GoVersion']=='go1.26.12','passive PE version')
    # The independent PE string must reproduce the SDK-reported module/settings text.
    require([l.strip() for l in raw.splitlines()[1:] if l.strip()]==[l.strip() for l in passive['module_text'].splitlines() if l.strip()],'SDK/passive complete module record disagreement')
    passive_settings=parse_buildinfo(str(binary)+': '+passive['GoVersion']+'\n'+passive['module_text'],head)
    require(passive_settings==settings and R.digest(binary)==before,'SDK/passive PE metadata disagreement or binary mutation')
    record={'sha256':before,'bytes':binary.stat().st_size,'buildinfo':settings,'passive_PE':passive,'go_version_m_receipt':len(R.RECEIPTS)-1,'retained_executable':binary.name}
    R.save('normal-binary.json',record);return record


def run_in_package(*argv):
    root=R.SOURCE;env=dict(R.ENV);package=root/'cmd/circula'
    require(package.is_dir() and package.resolve()==package,'package cwd')
    R.SOURCE=package
    try: return R.run(*argv)
    finally:
        R.SOURCE=root;require(R.ENV==env,'package execution changed ROOT environment')


def canonical_command(rec):
    cmd=list(rec.get('command',rec.get('argv',[])))
    if cmd and Path(cmd[0]).name.lower()=='go.exe':cmd[0]='go'
    return tuple(cmd)


def validate_command_accounting():
    commands=[canonical_command(r) for r in R.RECEIPTS]
    tests=[c for c in commands if c[:2]==('go','test')]
    require(len(tests)==1 and '-c' in tests[0] and '-race' not in tests[0] and '-json' not in tests[0],'exact one normal retained compile, no implicit go test runtime')
    require(sum(c[:3]==('go','tool','test2json') for c in commands)==1,'exact one retained native runtime')
    trace=[c for c in commands if c[:3]==('go','run','./scripts/traceability')]
    require(len(trace)==1 and trace[0]==('go','run','./scripts/traceability','-head',MAIN,'-check','-o',TRACE),'zero generation/one readonly freshness')
    require(sum(c[:3]==('go','version','-m') for c in commands)==1,'one original retained buildinfo command')


def execution_accounting():
    comp=[];runtime=[];runs=[];passes=[];skips=[];malformed=0
    for rec in R.RECEIPTS:
        cmd=canonical_command(rec)
        if cmd[:2]==('go','test'):comp.append({'command':list(cmd),'exit':rec.get('exit')})
        if cmd[:3]!=('go','tool','test2json'):continue
        runtime.append({'command':list(cmd),'exit':rec.get('exit')})
        try: lines=(R.OUT/rec['stdout']['file']).read_text(encoding='utf-8').splitlines()
        except (OSError,UnicodeError):malformed+=1;continue
        for line in lines:
            try:
                e=json.loads(line);require(type(e) is dict,'event object')
            except (ValueError,RuntimeError):malformed+=1;continue
            if type(e.get('Test')) is str and e['Test']:
                if e.get('Action')=='run':runs.append(e['Test'])
                if e.get('Action')=='pass':passes.append(e['Test'])
                if e.get('Action')=='skip':skips.append(e['Test'])
    return {'test_compilations_attempted':comp,'target_runtime_commands_attempted':runtime,'actual_test_run_events':runs,'actual_test_pass_events':passes,'actual_test_skip_events':skips,'malformed_runtime_lines':malformed,'native_selected_test_body_started':bool(runs)}


def workflow_path(): return INPUT.parents[len(Path(PREFIX).parts)-1]/WORKFLOW


def archive_workflow(request=None):
    actual=workflow_path();expected=request['pins']['workflow.yml'] if request is not None else None
    if not actual.is_file() or actual.is_symlink():
        R.save('workflow-observation.json',{'status':'UNAVAILABLE_NONREGULAR_OR_MISSING','expected_sha256':expected})
        raise RuntimeError('actual workflow unavailable')
    raw=actual.read_bytes();observed=sha(raw);archived=R.OUT/'inputs/actual-workflow.yml'
    if archived.exists():require(archived.read_bytes()==raw,'archived actual workflow changed')
    else:R.save_bytes('inputs/actual-workflow.yml',raw)
    R.save('workflow-observation.json',{'status':'MATCH' if expected==observed else 'OBSERVED_UNBOUND' if expected is None else 'MISMATCH','expected_sha256':expected,'observed_sha256':observed,'bytes':len(raw)})
    R.SNAPSHOT['workflow']={'path':str(actual),'sha256':observed}
    if expected is not None:require(observed==expected,'actual workflow binding')


def admission_only(output):
    R.native();require(not output.exists(),'evidence attempt already exists')
    output.mkdir(mode=0o700,parents=True);R.OUT=output
    try:
        request,hashes=archive_inputs();admission_contract(request,hashes);archive_workflow(request)
        R.save('workflow-admission.json',{'capacity':R.sample_capacity(output),'request_sha256':hashes['request.json'],'workflow_sha256':request['pins']['workflow.yml']})
    except BaseException as exc:
        if not (output/'workflow-observation.json').exists():
            try:archive_workflow()
            except (OSError,RuntimeError):pass
        R.save('result.json',{'status':'BLOCKED_ADMISSION','phase':'pre_sdk_admission','error':repr(exc),'native_windows_qualification':False,'target_runtime_commands_attempted':[],'actual_test_run_events':[]})
        final_integrity();archive_manifest();raise


def archive_manifest():
    files={str(p.relative_to(R.OUT)):{'bytes':p.stat().st_size,'sha256':R.digest(p)} for p in R.OUT.rglob('*') if p.is_file() and not p.is_symlink() and p.name!='evidence-manifest.json' and not any(x in p.relative_to(R.OUT).parts for x in ('cache','modules','tmp'))}
    R.save('evidence-manifest.json',files)


def reusable(output):
    if not output.exists():return False
    if output.is_symlink() or not output.is_dir() or any(p.is_symlink() for p in output.rglob('*')):return False
    if {p.name for p in output.iterdir()}!={'inputs','input-hashes.json','workflow-admission.json','capacity-observations.jsonl','request-observation.json','workflow-observation.json'}:return False
    try:
        request=load('request.json');names=set(request['pins'])|{'request.json'}
        archived=output/'inputs'
        if {str(p.relative_to(archived)).replace('\\','/') for p in archived.rglob('*') if p.is_file()}!=names|{'actual-workflow.yml'}:return False
        hashes={n:sha((INPUT/n).read_bytes()) for n in names}
        capacity=json.loads((output/'workflow-admission.json').read_text())['capacity']
        if capacity['disk']<1<<30 or capacity['memory']<7<<29:return False
        return json.loads((output/'input-hashes.json').read_text())==hashes and all((archived/n).read_bytes()==(INPUT/n).read_bytes() for n in names) and (archived/'actual-workflow.yml').read_bytes()==workflow_path().read_bytes() and json.loads((output/'workflow-admission.json').read_text())['request_sha256']==hashes['request.json']
    except (OSError,ValueError,KeyError,TypeError):return False


def final_integrity():
    result={}
    for group in ('inputs','tools','source','binary'):
        expected=R.SNAPSHOT.get(group,{})
        actual={};mismatches=[]
        for name,value in expected.items():
            path=INPUT/name if group=='inputs' else R.SOURCE/name if group=='source' else Path(name)
            try:observed={'sha256':R.digest(path),'bytes':path.stat().st_size}
            except (OSError,ValueError) as exc:observed={'error':repr(exc)}
            actual[name]=observed
            if observed.get('sha256')!=(value['sha256'] if group in ('source','binary') else value):mismatches.append(name)
            if group=='binary' and observed.get('bytes')!=value['bytes'] and name not in mismatches:mismatches.append(name)
        result[group]={'actual':actual,'mismatches':mismatches}
    w=R.SNAPSHOT.get('workflow');result['workflow']={'mismatches':[]}
    if w:
        try:require(R.digest(Path(w['path']))==w['sha256'],'workflow changed')
        except (OSError,RuntimeError):result['workflow']['mismatches']=[w['path']]
    R.save('final-integrity.json',result);return result


def main():
    global PHASE
    PHASE='input_admission';request,hashes=archive_inputs();selection=admission_contract(request,hashes);R.input_sdk_binding()
    require(R.SOURCE!=INPUT and R.SOURCE not in INPUT.parents and INPUT not in R.SOURCE.parents and (R.SOURCE/'.git').is_dir() and R.OUT!=R.SOURCE and R.OUT not in R.SOURCE.parents and R.SOURCE not in R.OUT.parents and R.OUT not in INPUT.parents and INPUT not in R.OUT.parents,'separate regular source/input/output directories')
    R.save('admission.json',R.capacity())
    PHASE='four_native_controls'
    from native_controls import controls
    controls_result=controls(R.native(),R.OUT/'native-controls',R.SOURCE,R.ENV)
    require(list(controls_result)==['positive','descendant','timeout','output'],'four unchanged native controls')
    require(time.monotonic()-R.START<1800,'root deadline after controls')
    mainmap,union,delta,newer=maps();PHASE='main_source_binding'
    before=source_binding(MAIN,MAIN_TREE,mainmap);R.SNAPSHOT['source']=before;R.save('baseline-before-manifest.json',before)
    require((R.SOURCE/'cmd/circula/upgrade_test.go').read_bytes()==(INPUT/'cwd-proof/upgrade_test.go').read_bytes(),'relative migration source proof')
    for name in MAIN_INPUTS:require((R.SOURCE/name).read_bytes()==(INPUT/'main-inputs'/name).read_bytes(),'current main input '+name)
    PHASE='sdk_binding';sdk,goenv=bind_sdk();sdk_phase('01-before-combination')
    gofiles=[str(INPUT/'payloads'/e['path']) for e in delta if e['path'].endswith('.go')];require(len(gofiles)==32,'all32 Go payloads')
    require(R.run(str(sdk/'bin/gofmt.exe'),'-l',*gofiles)=='' and R.RECEIPTS[-1]['stderr']['bytes']==0,'strict read-only gofmt all32')
    PHASE='combination';head,tree,final=create_combination(mainmap,union,delta,newer);sdk_phase('02-final-tree-before-tests')
    PHASE='dependencies';R.run('go','mod','download');R.run('go','mod','verify');R.run('go','build','-p=1','modernc.org/sqlite');source_binding(head,tree,final,MAIN);sdk_phase('03-after-modules')
    package=json.loads(R.run('go','list','-json','./cmd/circula'));validate_go_list(package,final,delta);R.save('native-go-list.json',package)
    PHASE='normal_compile';binary=R.OUT/'qualified-normal.test.exe';R.run('go','test','-c','-o',str(binary),'./cmd/circula');R.SNAPSHOT['binary']={str(binary):{'sha256':R.digest(binary),'bytes':binary.stat().st_size}};R.save('compiled-PE-before-metadata.json',R.SNAPSHOT['binary']);metadata=retained_metadata(binary,head)
    roots=selection['selected_roots'];pattern='^('+'|'.join(roots)+')$'
    listed=run_in_package(str(binary),'-test.list',pattern).splitlines();require(R.RECEIPTS[-1]['stderr']['bytes']==0 and len(listed)==len(set(listed))==35 and set(listed)==set(roots)-{EXCLUDED},'actual retained Windows test discovery')
    R.save('normal-test-list.json',listed);source_binding(head,tree,final,MAIN);sdk_phase('04-before-runtime')
    PHASE='normal_runtime'
    raw=run_in_package('go','tool','test2json','-t','-p',PACKAGE,str(binary),'-test.v=test2json','-test.count=1','-test.parallel=2','-test.timeout=14m','-test.run',pattern)
    require(R.RECEIPTS[-1]['exit']==0 and R.RECEIPTS[-1]['stderr']['bytes']==0,'native runtime exit/stderr')
    summary=validate_events([json.loads(line) for line in raw.splitlines()],load('admission-contract.json'));R.save('normal-summary.json',summary)
    require(R.digest(binary)==metadata['sha256'],'retained executable changed');source_binding(head,tree,final,MAIN);sdk_phase('05-after-runtime')
    PHASE='final_integrity';validate_command_accounting()
    require(json.loads(R.run('go','env','-json',*GOENV_KEYS))==goenv and R.run('go','version')=='go version go1.26.12 windows/amd64','final SDK environment/version')
    after=source_binding(head,tree,final,MAIN);require(after==R.SNAPSHOT['source'],'source changed');R.save('candidate-final-manifest.json',after);sdk_phase('06-final')
    integrity=final_integrity();require(all(not v['mismatches'] for v in integrity.values()),'final integrity mismatch');require(time.monotonic()-R.START<1800,'root deadline')
    R.save('result.json',{'status':'QUALIFIED_SELECTED_ACTUAL_MAIN_PR216_WINDOWS_NORMAL','main':MAIN,'candidate_head':head,'candidate_tree':tree,'leaves':2729,'summary':summary,'native_windows_executed':True,'race_executed':False,'retained_PE_executed':True,'runner_local_commit_published':False,'full_suite':False,'native_controls':list(controls_result),'assignment_gap_contained':False,'hard_resource_caps':False,'minimum':R.MINIMUM,'seconds':time.monotonic()-R.START,**execution_accounting()})


def execute(source,output):
    # No failure writer is allowed to touch an existing completed or failed attempt.
    require(reusable(output),'fresh exact admitted evidence required; prior attempts retained')
    R.OUT=output;R.START=time.monotonic()
    try:
        R.initialize(source,output);R.SNAPSHOT['inputs']=json.loads((output/'input-hashes.json').read_text());R.SNAPSHOT['workflow']={'path':str(workflow_path()),'sha256':R.digest(workflow_path())}
        main()
    except BaseException as exc:
        R.save('result.json',{'status':'BLOCKED_OR_UNEXPECTED_FAILURE','phase':PHASE,'error':repr(exc),'native_windows_qualification':False,'minimum':R.MINIMUM,'seconds':time.monotonic()-R.START,**execution_accounting()});raise
    finally:
        R.save('receipts.json',R.RECEIPTS);integrity=final_integrity()
        if any(v['mismatches'] for v in integrity.values()):
            R.save('result.json',{'status':'BLOCKED_FINAL_INTEGRITY_MISMATCH','phase':PHASE,'native_windows_qualification':False,'integrity':integrity,**execution_accounting()})
        archive_manifest()
        require(all(not v['mismatches'] for v in integrity.values()),'final evidence integrity mismatch')


if __name__=='__main__':
    if len(sys.argv)==3 and sys.argv[1]=='--admit':admission_only(Path(sys.argv[2]).resolve())
    else:
        require(len(sys.argv)==4 and Path(sys.argv[2]).resolve()==INPUT,'source payload output arguments')
        execute(Path(sys.argv[1]).resolve(),Path(sys.argv[3]).resolve())
