"""Prepared actual-main PR216 macOS native retained candidate controller.
Passive import; execute requires independent OPEN request and native macOS.
"""
import hashlib
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import shutil
import sys
import time
import runtime as R
from admission import validate_events
from macho_buildinfo import parse as parse_macho
INPUT=Path(__file__).resolve().parent
MAIN='92e00eb4d805d62d62c84956b86c43b3b71a4350'
MAIN_TREE='4257381893b828d1a0e14989bb2c81bd3ca9cfcd'
AID_TREE='801bffd8d25ba35a7e30454c21bdae743f8e6476'
PRETRACE='479486432b510561974c956a48d0ef79783bdd3a'
FINAL_TREE='711dadb7c09af8cb98a7990173c243b922cebc7c'
TRACE='docs/TRACEABILITY.md'
TRACE_SHA256='24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67'
TRACE_BLOB='b872e5389370c9fd0cea825001d33e776f6e5b35'
PREFIX='reconciliation/2026-12-27-backup216-main-combination-macos/profile'
WORKFLOW='.github/workflows/circula-backup216-main-combination-macos.yml'
MESSAGE='Qualify actual-main PR216 Mac retained combination 20261227'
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
PRIMARY = ('src/cmd/go/internal/load/pkg.go','src/cmd/go/internal/load/test.go','src/debug/buildinfo/buildinfo.go','src/cmd/go/internal/tool/tool.go','src/cmd/test2json/main.go','src/cmd/internal/test2json/test2json.go','src/cmd/go/internal/work/build.go','src/cmd/go/internal/cache/cache.go','src/debug/macho/file.go','src/debug/macho/macho.go','src/cmd/link/internal/ld/macho.go','src/cmd/go/internal/modfetch/coderepo.go','src/cmd/vendor/golang.org/x/mod/module/pseudo.go')
STATIC_INPUTS = ('qualify_macos.py','runtime.py','native_controls.py','workflow.yml','selection.json','main-tree.json','path-matrix.json','union-proof.json','Go-primary/LICENSE','Go-primary/src/cmd/vendor/golang.org/x/mod/LICENSE','generated-TRACEABILITY.md','trace-reuse-proof.json','cwd-proof/upgrade_test.go','cwd-proof/go-test-primary.go','admission.py','admission-contract.json','macho_buildinfo.py','test_controller.py','run_guarded.py','reference/public-macos-qualify.py','reference/public-macos-qualify.py.api.json','README.md','ownership.json','publication-allowlist.json','formatter_fixture.py')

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
        require(blob(raw) == e['sha'] and bool(path.stat().st_mode & 0o111)==(e['mode']=='100755'),
                'source hash/mode mismatch: ' + name)
        result[name] = {'bytes': len(raw), 'sha256': sha(raw), 'git_blob': e['sha'], 'git_mode': e['mode']}
    return result


def git_metadata_manifest():
    """Passive final/failure guard for exactly observed Git identity/tag/object state.

    No Git configuration or credential files are read. This is file integrity,
    never a hostile-parent/path-race or whole-host containment guarantee.
    """
    root=R.SOURCE/'.git'
    require(root.is_dir() and not root.is_symlink(),'regular explicit Git metadata directory')
    paths=[]
    for name in ('HEAD','index','shallow','packed-refs'):
        path=root/name
        if path.exists() or path.is_symlink():paths.append(path)
        elif name in ('HEAD','index'):raise RuntimeError('required Git identity file absent: '+name)
    for name in ('refs','objects'):
        directory=root/name
        if directory.exists():
            require(directory.is_dir() and not directory.is_symlink(),'regular Git refs/objects directory')
            for path in directory.rglob('*'):
                require(not path.is_symlink(),'symlink Git refs/object entry')
                if path.is_dir():continue
                paths.append(path)
        elif name=='objects':raise RuntimeError('Git objects absent')
    result={}
    for path in paths:
        require(R.regular_file(path),'nonregular Git identity/tag/object file')
        result[str(path.relative_to(root))]={'sha256':R.digest(path),'bytes':path.stat().st_size}
    return result


def vcs_binding(head,parent=None):
    require(re.fullmatch('[0-9a-f]{40}',head) is not None,'full Git revision identity')
    require(git('tag','--list')=='','untagged source required for exact clean module pseudoversion; tags are never changed')
    epoch_text=git('show','-s','--format=%ct','HEAD')
    require(re.fullmatch('[1-9][0-9]{0,11}',epoch_text) is not None,'ordinary Git committer epoch')
    epoch=int(epoch_text);stamp=datetime.fromtimestamp(epoch,timezone.utc)
    utc=stamp.strftime('%Y-%m-%dT%H:%M:%SZ');version='v0.0.0-'+stamp.strftime('%Y%m%d%H%M%S')+'-'+head[:12]
    git('cat-file','commit',head)
    raw=(R.OUT/R.RECEIPTS[-1]['stdout']['file']).read_bytes()
    require(hashlib.sha1(b'commit '+str(len(raw)).encode()+b'\0'+raw).hexdigest()==head,'observed commit bytes/full revision mismatch')
    headers=raw.split(b'\n\n',1)[0].decode('utf-8')
    committers=re.findall(r'^committer .+ ([0-9]+) [+-][0-9]{4}$',headers,re.M)
    require(committers==[epoch_text],'Git committer epoch/raw commit disagreement')
    record={'head':head,'committer_epoch':epoch,'committer_utc_RFC3339':utc,'expected_module_version':version,'tags':[],'commit_raw_sha256':sha(raw),'commit_raw_receipt':len(R.RECEIPTS)-1,'files':git_metadata_manifest()}
    old=R.SNAPSHOT.get('vcs')
    if old:
        if old['head']==head:
            require(all(record[k]==old[k] for k in ('head','committer_epoch','committer_utc_RFC3339','expected_module_version','tags','commit_raw_sha256','files')),'phase Git identity/tag/time/object drift')
        else:require(old['head']==MAIN and parent==MAIN,'only ordinary MAIN-to-candidate VCS transition')
    R.SNAPSHOT['vcs']=record;R.save('vcs-binding-current.json',record)
    return record


def source_binding(head, tree, expected, parent=None):
    require(git('rev-parse', '--abbrev-ref', 'HEAD') == 'HEAD' and git('rev-parse', 'HEAD') == head,
            'detached exact source HEAD required')
    require(git('rev-parse', 'HEAD^{tree}') == tree and git('write-tree') == tree, 'HEAD/index tree mismatch')
    require(git('status', '--porcelain=v1', '--untracked-files=all') == '', 'source must stay clean for stamping')
    require(leafmap('HEAD') == expected, 'full exact source tree metadata mismatch')
    if parent:
        require(git('show', '-s', '--format=%P', 'HEAD') == parent, 'ordinary private sole-parent commit required')
    vcs_binding(head,parent)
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
    require(request['actual_go_required'] == 'go1.26.12 darwin/amd64' and request['cgo_enabled'] == '1' and
            request['race'] is True and request['baseline_leaves'] == 2711 and request['union_leaves'] == 2729,
            'runtime/source qualification scope mismatch')
    ownership=load('ownership.json')
    require(all(request.get(k)==v for k,v in ownership.items()),'separate task/profile/global ownership contract')
    selection = load('selection.json')
    contract=load('admission-contract.json')
    require(selection['selected_tests']==contract['selected_roots'] and selection['required_subtests']==contract['required_subtests'], 'frozen original Linux selection contract')
    require(request['selected_roots'] == selection['selected_tests'] and request['required_subtests'] == selection['required_subtests'],
            'exact selected roots/subtests request mismatch')
    require(len(selection['selected_tests']) == 31 and len(set(selection['selected_tests'])) == 31 and
            len(selection['required_subtests']) == 31 and len(set(selection['required_subtests'])) == 31,
            '31roots31subs required, including all four current-main readiness roots')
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
        path.write_bytes(raw);path.chmod(0o755 if e['candidate']['mode']=='100755' else 0o644)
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
SDK_PATHS=('VERSION','go.env','bin/go','bin/gofmt','pkg/tool/darwin_amd64/compile','pkg/tool/darwin_amd64/link','pkg/tool/darwin_amd64/asm')


def validate_goenv(env,source):
    sdk=Path(env.get('GOROOT','')).resolve();source=Path(source).resolve()
    require(Path(env.get('GOMOD','')).resolve()==source/'go.mod' and env.get('GOOS')==env.get('GOHOSTOS')=='darwin' and env.get('GOARCH')==env.get('GOHOSTARCH')=='amd64' and env.get('CGO_ENABLED')=='1' and env.get('GOVERSION')=='go1.26.12' and env.get('GOTOOLCHAIN')=='local' and env.get('GOFLAGS')=='-buildvcs=true -mod=readonly -p=2' and env.get('GOWORK')=='off' and Path(env.get('GOTOOLDIR','')).resolve()==sdk/'pkg/tool/darwin_amd64','SDK/root module/native target/stamping mismatch')
    return sdk


def bind_sdk():
    require(R.run('go','version')=='go version go1.26.12 darwin/amd64','native Go version')
    goenv=json.loads(R.run('go','env','-json',*GOENV_KEYS));sdk=validate_goenv(goenv,R.SOURCE)
    for name in ('go','gofmt'):
        require(Path(shutil.which(name,path=R.ENV['PATH']) or '').resolve()==sdk/('bin/'+name),'PATH tool differs from SDK')
    for name in SDK_PATHS:
        path=sdk/name;require(path.is_file() and not path.is_symlink() and not getattr(path,'is_junction',lambda:False)() and not getattr(path.stat(),'st_file_attributes',0)&0x400,'regular native SDK file required: '+name)
    R.SNAPSHOT['tools']={str(sdk/n):R.digest(sdk/n) for n in SDK_PATHS}
    R.SDK_GO=str(sdk/'bin/go')
    R.save('sdk-before.json',{'files':R.SNAPSHOT['tools'],'goenv':goenv})
    return sdk,goenv


def sdk_phase(label):
    R.input_sdk_binding();formatter_integrity()
    if 'vcs' in R.SNAPSHOT:require(git_metadata_manifest()==R.SNAPSHOT['vcs']['files'],'phase Git identity/tag/time/object file drift')
    R.save('phase-binding-'+label+'.json',{'inputs':R.SNAPSHOT['inputs'],'sdk':R.SNAPSHOT['tools'],'workflow':R.SNAPSHOT['workflow'],'binary':R.SNAPSHOT.get('binary',{}),'formatter':R.SNAPSHOT.get('formatter',{}),'formatter_copy':R.SNAPSHOT.get('formatter_copy'),'vcs':R.SNAPSHOT.get('vcs')})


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
            rule=contract['go_list'][field];require(set(rule['require'])<=set(values) and not set(rule['exclude'])&set(values),'macOS source selection '+field)
    require(not package.get('CgoFiles') and not package.get('XTestGoFiles'),'bound package itself has no cgo/xtest files; dependencies may use native CGO1')
    active=set(package.get('GoFiles',[])+package.get('TestGoFiles',[]));ignored=set(package.get('IgnoredGoFiles',[]))
    aid={Path(e['path']).name for e in delta if e['path'].endswith('.go')}
    excluded={'lock_windows.go','lock_other.go','fileident_link_windows.go','fileident_link_unknown.go','zz_probe_windows_controls_test.go','zz_singlelink_windows_test.go','zz_retention_windows_links_test.go','zz_singlelink_unknown_test.go'}
    require(aid-excluded<=active and excluded<=ignored and not excluded&active,'full33 macOS aid selection')


def parse_buildinfo(raw,head,race=False):
    lines=raw.splitlines();require(lines and lines[0].endswith(': go1.26.12'),'retained Go version')
    settings={};paths=[];modules=[]
    for line in lines[1:]:
        fields=line.strip().split('\t')
        require(fields and fields[0] in ('path','mod','dep','build'), 'unknown or replacement buildinfo record')
        if fields[0]=='path':paths.append(fields[1:])
        elif fields[0]=='mod':modules.append(fields[1:])
        elif fields[0]=='build':
            require(len(fields)==2 and '=' in fields[1],'malformed build setting');key,value=fields[1].split('=',1);require(key not in settings,'duplicate build setting');settings[key]=value
    # Official load/test.go inherits the main package BuildInfo; conditional regeneration uses .test.
    vcs=R.SNAPSHOT.get('vcs',{})
    require(vcs.get('head')==head,'candidate Git metadata/time must be bound before binary metadata')
    require(paths in ([[PACKAGE]],[[PACKAGE+'.test']]) and len(modules)==1 and modules[0]==['github.com/djshellshoxxx/circula',vcs.get('expected_module_version')],'one exact SDK-derived retained package path/root module/pseudoversion')
    expected={'GOOS':'darwin','GOARCH':'amd64','CGO_ENABLED':'1','vcs':'git','vcs.revision':head,'vcs.modified':'false','vcs.time':vcs['committer_utc_RFC3339']}
    require(all(settings.get(k)==v for k,v in expected.items()),'retained MachO native target/clean candidate VCS')
    require(settings.get('-race')=='true' if race else '-race' not in settings,'retained normal/race mode mismatch')
    return settings


def retained_metadata(binary,head,race=False):
    require(binary.is_file() and not binary.is_symlink() and bool(binary.stat().st_mode & 0o111),'regular executable retained MachO')
    before=R.digest(binary);raw=R.run('go','version','-m',str(binary));require(raw.splitlines()[0]==str(binary)+': go1.26.12','exact queried binary path')
    settings=parse_buildinfo(raw,head,race);passive=parse_macho(binary.read_bytes())
    require(passive['GoVersion']=='go1.26.12','passive MachO version')
    require([l.strip() for l in raw.splitlines()[1:] if l.strip()]==[l.strip() for l in passive['module_text'].splitlines() if l.strip()],'SDK/passive complete module record disagreement')
    require(parse_buildinfo(str(binary)+': '+passive['GoVersion']+'\n'+passive['module_text'],head,race)==settings and R.digest(binary)==before,'SDK/passive MachO metadata disagreement or binary mutation')
    record={'sha256':before,'bytes':binary.stat().st_size,'buildinfo':settings,'passive_MachO':passive,'go_version_m_receipt':len(R.RECEIPTS)-1,'retained_executable':binary.name,'race':race}
    R.save(('race' if race else 'normal')+'-binary.json',record);return record


def run_in_package(*argv):
    root=R.SOURCE;env=dict(R.ENV);package=root/'cmd/circula'
    require(package.is_dir() and package.resolve()==package,'package cwd')
    R.SOURCE=package
    try: return R.run(*argv)
    finally:
        R.SOURCE=root;unchanged=R.ENV==env;R.ENV=env;require(unchanged,'package execution changed ROOT environment')


def canonical_command(rec):
    cmd=list(rec.get('command',rec.get('argv',[])))
    if cmd and Path(cmd[0]).name=='go':cmd[0]='go'
    bound=R.SNAPSHOT.get('formatter_copy')
    if cmd and bound and Path(cmd[0]).resolve()==Path(bound).resolve():
        if READINESS_PACKAGE in cmd:return ('formatter-readiness',*cmd[1:])
        return ('go','tool','test2json',*cmd[1:])
    return tuple(cmd)


def validate_command_accounting():
    commands=[canonical_command(r) for r in R.RECEIPTS]
    tests=[c for c in commands if c[:2]==('go','test')]
    require(len(tests)==2 and all('-c' in c and '-json' not in c for c in tests) and sum('-race' in c for c in tests)==1,'exact2 retained normal/race compiles and no implicit go test runtime')
    runs=[c for c in commands if c[:3]==('go','tool','test2json')]
    require(len(runs)==2 and all('-test.v=test2json' in c and '-test.count=1' in c for c in runs),'exact2 retained normal/race native runtimes')
    trace=[c for c in commands if c[:3]==('go','run','./scripts/traceability')]
    require(trace==[('go','run','./scripts/traceability','-head',MAIN,'-check','-o',TRACE)],'zero generation/one readonly freshness')
    require(sum(c[:3]==('go','version','-m') for c in commands)==3,'two target and formatter buildinfo commands')
    require(sum(c[:4]==('go','tool','-n','test2json') for c in commands)==4,'initial and before each runtime and final formatter discoveries')
    require(sum(c and c[0]=='formatter-readiness' for c in commands)==1,'one15second separate readiness0product')


def execution_accounting():
    comp=[];runtime=[];runs=[];passes=[];skips=[];malformed=0
    for rec in R.RECEIPTS:
        cmd=canonical_command(rec)
        if cmd[:2]==('go','test'):comp.append({'command':list(cmd),'exit':rec.get('exit')})
        if cmd[:3]!=('go','tool','test2json'):continue
        runtime.append({'command':list(rec.get('command',rec.get('argv',[]))),'classification':list(cmd[:3]),'exit':rec.get('exit')})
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
    return {'test_compilations_attempted':comp,'target_runtime_commands_attempted':runtime,'actual_test_run_events':runs,'actual_test_pass_events':passes,'actual_test_skip_events':skips,'malformed_runtime_lines':malformed,'native_selected_test_body_started':bool(runs),'capacity_observation_children':R.OBSERVATIONS}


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
        current=R.sample_capacity(output)
        require(current['disk']>=1<<30 and current['memory']>=7<<29,'pre-SDK admission1GiBdisk3.5GiBfree+inactive heuristic')
        R.save('workflow-admission.json',{'capacity':current,'request_sha256':hashes['request.json'],'workflow_sha256':request['pins']['workflow.yml']})
    except BaseException as exc:
        if not (output/'workflow-observation.json').exists():
            try:archive_workflow()
            except (OSError,RuntimeError):pass
        R.save('result.json',{'status':'BLOCKED_ADMISSION','phase':'pre_sdk_admission','error':repr(exc),'native_macos_qualification':False,'target_runtime_commands_attempted':[],'actual_test_run_events':[]})
        final_integrity();archive_manifest();raise


def archive_manifest():
    files={str(p.relative_to(R.OUT)):{'bytes':p.stat().st_size,'sha256':R.digest(p)} for p in R.OUT.rglob('*') if p.is_file() and not p.is_symlink() and p!=R.OUT/'evidence-manifest.json' and p.relative_to(R.OUT).parts[0] not in ('cache','modules','tmp')}
    R.save('evidence-manifest.json',files)


def reusable(output):
    if not output.exists():return False
    if output.is_symlink() or not output.is_dir() or any(p.is_symlink() for p in output.rglob('*')):return False
    if {p.name for p in output.iterdir()}!={'inputs','input-hashes.json','workflow-admission.json','capacity-observations.jsonl','observations','request-observation.json','workflow-observation.json'}:return False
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
    for group in ('inputs','tools','source','binary','formatter'):
        expected=R.SNAPSHOT.get(group,{})
        actual={};mismatches=[]
        for name,value in expected.items():
            path=INPUT/name if group=='inputs' else R.SOURCE/name if group=='source' else Path(name)
            try:
                observed={'sha256':R.digest(path),'bytes':path.stat().st_size,'executable':bool(path.stat().st_mode & 0o111)}
                observed['regular_nonreparse']=path.is_file() and not path.is_symlink() and not getattr(path,'is_junction',lambda:False)() and not getattr(path.stat(),'st_file_attributes',0)&0x400 and not any(parent.is_symlink() or getattr(parent,'is_junction',lambda:False)() or getattr(parent.stat(),'st_file_attributes',0)&0x400 for parent in path.parents)
            except (OSError,ValueError) as exc:observed={'error':repr(exc)}
            actual[name]=observed
            if observed.get('sha256')!=(value['sha256'] if group in ('source','binary','formatter') else value):mismatches.append(name)
            if not observed.get('regular_nonreparse') and name not in mismatches:mismatches.append(name)
            if group in ('binary','formatter') and observed.get('bytes')!=value['bytes'] and name not in mismatches:mismatches.append(name)
            if group=='source' and observed.get('executable')!=(value['git_mode']=='100755') and name not in mismatches:mismatches.append(name)
            if (group=='binary' or group=='formatter' and value.get('executable')) and not observed.get('executable') and name not in mismatches:mismatches.append(name)
        result[group]={'actual':actual,'mismatches':mismatches}
    w=R.SNAPSHOT.get('workflow');result['workflow']={'mismatches':[]}
    if w:
        try:require(R.regular_file(Path(w['path'])) and R.digest(Path(w['path']))==w['sha256'],'workflow changed')
        except (OSError,RuntimeError):result['workflow']['mismatches']=[w['path']]
    bound=R.SNAPSHOT.get('vcs')
    if bound:
        try:
            actual=git_metadata_manifest();expected=bound['files']
            differences=sorted(name for name in set(actual)|set(expected) if actual.get(name)!=expected.get(name))
            result['vcs']={'actual':actual,'mismatches':differences,'expected_head':bound['head'],'expected_committer_utc_RFC3339':bound['committer_utc_RFC3339'],'expected_module_version':bound['expected_module_version'],'semantic_rechecked_by_child':False}
        except (OSError,RuntimeError,ValueError) as exc:result['vcs']={'mismatches':['Git metadata observation failed'],'error':repr(exc)}
    R.save('final-integrity.json',result);return result


READINESS_PACKAGE='qualification/formatter-readiness'
FORMATTER_SOURCE_DIRS=('src/cmd/test2json','src/cmd/internal/test2json')
FORMATTER_DRIVER_SOURCE='src/cmd/go/internal/tool/tool.go'
FORMATTER_PINNED_SOURCES=(FORMATTER_DRIVER_SOURCE,'src/cmd/test2json/main.go','src/cmd/internal/test2json/test2json.go','src/cmd/go/internal/work/build.go','src/cmd/go/internal/cache/cache.go')


def validate_formatter_path(text,cache,sdk):
    require(type(text) is str and text and text==text.strip() and '\n' not in text and '\r' not in text and not any(ord(ch)<32 for ch in text) and '"' not in text,'single actual formatter path required')
    path=Path(text);cache=Path(cache).resolve();sdk=Path(sdk).resolve()
    require('..' not in path.parts and path.is_absolute() and path.name=='test2json' and bool(path.stat().st_mode & 0o111),'native formatter executable path')
    require(not path.is_symlink() and not (getattr(path,'is_junction',lambda:False)()) and not (getattr(path.stat(),'st_file_attributes',0)&0x400) and path.is_file() and path.resolve().is_relative_to(cache) and not path.resolve().is_relative_to(sdk),'formatter must be a regular private-cache executable')
    require(not any(parent.is_symlink() or getattr(parent,'is_junction',lambda:False)() or getattr(parent.stat(),'st_file_attributes',0)&0x400 for parent in path.parents if parent.is_relative_to(cache)),'formatter symlink parent')
    require(not str(path).startswith(('\\\\','//')),'local formatter path required')
    require(0<path.stat().st_size<=64<<20,'bounded native formatter size')
    return path.resolve()


def formatter_buildinfo(raw,pe,binary):
    lines=raw.splitlines();require(lines and lines[0]==str(binary)+': go1.26.12','native formatter Go version')
    require(pe['GoVersion']=='go1.26.12','passive formatter version')
    body=[l.strip() for l in lines[1:] if l.strip()]
    require(body==[l.strip() for l in pe['module_text'].splitlines() if l.strip()],'formatter SDK/passive records mismatch')
    paths=[];settings={}
    for line in body:
        fields=line.split('\t')
        require(fields and fields[0] in ('path','build'),'unknown formatter buildinfo record')
        if fields[0]=='path':paths.append(fields[1:])
        elif fields[0]=='build':
            require(len(fields)==2 and '=' in fields[1],'formatter setting syntax');k,v=fields[1].split('=',1);require(k not in settings,'formatter duplicate setting');settings[k]=v
        elif fields[0] in ('mod','dep','=>'):raise RuntimeError('formatter must bind standard SDK source, no module replacement')
    require(paths==[['cmd/test2json']],'actual SDK formatter package')
    require(settings.get('GOOS')=='darwin' and settings.get('GOARCH')=='amd64' and settings.get('CGO_ENABLED')=='1' and '-race' not in settings,'formatter native normal target')
    return settings


def observe_formatter_sources(sdk):
    paths=[sdk/name for name in FORMATTER_PINNED_SOURCES]
    for name in FORMATTER_SOURCE_DIRS:
        directory=sdk/name;require(directory.is_dir() and not directory.is_symlink(),'SDK formatter source directory')
        paths+=sorted(directory.rglob('*'))
    result={}
    for path in paths:
        require(not path.is_symlink() and not getattr(path,'is_junction',lambda:False)() and not getattr(path.stat(),'st_file_attributes',0)&0x400,'SDK source nonreparse entry')
        if path.is_dir():continue
        require(path.is_file() and not path.is_symlink() and path.resolve().is_relative_to(sdk),'regular SDK formatter source')
        result[str(path)]={'sha256':R.digest(path),'bytes':path.stat().st_size}
    for name in FORMATTER_PINNED_SOURCES:
        require((sdk/name).read_bytes()==(INPUT/'Go-primary'/name).read_bytes(),'actual SDK formatter source differs from official pinned Go1.26.12: '+name)
    require(len(result)>=3,'complete formatter/driver SDK source inventory')
    return result


def formatter_integrity():
    for name,value in R.SNAPSHOT.get('formatter',{}).items():
        path=Path(name);require(path.is_file() and not path.is_symlink() and not getattr(path,'is_junction',lambda:False)() and not getattr(path.stat(),'st_file_attributes',0)&0x400 and not any(parent.is_symlink() or getattr(parent,'is_junction',lambda:False)() or getattr(parent.stat(),'st_file_attributes',0)&0x400 for parent in path.parents) and R.digest(path)==value['sha256'] and path.stat().st_size==value['bytes'] and (not value.get('executable') or bool(path.stat().st_mode & 0o111)),'formatter/source integrity changed: '+name)


def validate_readiness(raw):
    require(type(raw) is str and len(raw.encode())<=16384,'bounded formatter fixture output')
    events=[json.loads(line) for line in raw.splitlines()]
    require(0<len(events)<=16 and all(type(e) is dict for e in events),'formatter event objects')
    chunks=[]
    require(events and events[0].get('Action')=='start','formatter readiness initial start')
    run=False;passed=False;package=False
    for i,event in enumerate(events):
        require(type(event) is dict and event.get('Package')==READINESS_PACKAGE and not package,'formatter readiness package/lifecycle')
        action=event.get('Action');name=event.get('Test')
        require('Test' not in event or name=='TestFormatterReadiness','formatter readiness identity')
        if action=='start':require(i==0 and name is None,'formatter readiness start')
        elif action=='run':require(not run and name=='TestFormatterReadiness','formatter readiness run');run=True
        elif action=='output':
            if name:require(run and not passed,'formatter output outside active test')
            require(type(event.get('Output')) is str,'formatter output text');chunks.append(event['Output'])
            require(not any(s in event['Output'].lower() for s in ('panic:','fatal error:','data race')),'formatter readiness diagnostic')
        elif action=='pass':
            if name:require(run and not passed,'formatter readiness test pass');passed=True
            else:require(run and passed,'formatter readiness package pass');package=True
        else:raise RuntimeError('formatter readiness failure/unknown action')
    require(not any(s in ''.join(chunks).lower() for s in ('panic:','fatal error:','data race')),'formatter split diagnostic')
    require(package and run and passed,'formatter readiness incomplete')
    return {'status':'FORMATTER_FUNCTIONAL_READY','fixture_test_PASS':1,'package_PASS':1,'product_tests':0,'events':len(events)}


def prepare_formatter(sdk):
    # Go1.26 supports built-in tools built lazily in GOCACHE. Never guess a SDK tool path.
    sources=observe_formatter_sources(sdk);R.SNAPSHOT['formatter']=dict(sources)
    R.save('formatter-source-before.json',sources)
    for name in sources:
        R.save_bytes('formatter-sdk-source/'+str(Path(name).relative_to(sdk)),Path(name).read_bytes())
    resolved_text=R.run('go','tool','-n','test2json');resolved=validate_formatter_path(resolved_text,R.ENV['GOCACHE'],sdk)
    observed={'sha256':R.digest(resolved),'bytes':resolved.stat().st_size,'executable':True}
    R.SNAPSHOT['formatter'][str(resolved)]=observed
    retained=R.OUT/'retained-formatter/test2json';retained.parent.mkdir(exist_ok=False)
    with retained.open('xb') as stream:stream.write(resolved.read_bytes());stream.flush();os.fsync(stream.fileno())
    retained.chmod(0o700)
    require(R.digest(retained)==observed['sha256'],'original/private formatter copy mismatch')
    R.SNAPSHOT['formatter'][str(retained)]=dict(observed);R.SNAPSHOT['formatter_copy']=str(retained);R.SNAPSHOT['formatter_origin']=str(resolved);R.SNAPSHOT['formatter_sdk']=str(sdk)
    raw=R.run('go','version','-m',str(retained));pe=parse_macho(retained.read_bytes());settings=formatter_buildinfo(raw,pe,retained)
    R.save('formatter-binding.json',{'discovery_command':['go','tool','-n','test2json'],'original_resolved_path':str(resolved),'retained_copy':str(retained),'original_and_copy':observed,'SDK_GOROOT':str(sdk),'SDK_go_sha256':R.SNAPSHOT['tools'][str(sdk/'bin/go')],'source_files':sources,'buildinfo':settings,'passive_MachO':pe,'product_tests':0})
    formatter_integrity()
    raw=R.run(str(retained),'-t','-p',READINESS_PACKAGE,sys.executable,'-u',str(INPUT/'formatter_fixture.py'),timeout=15)
    require(R.RECEIPTS[-1]['stderr']['bytes']==0,'formatter readiness stderr')
    R.save('formatter-readiness.json',validate_readiness(raw));formatter_integrity()
    return retained


def rediscover_formatter():
    formatter_integrity()
    observed=validate_formatter_path(R.run('go','tool','-n','test2json'),R.ENV['GOCACHE'],Path(R.SNAPSHOT['formatter_sdk']))
    require(str(observed)==R.SNAPSHOT['formatter_origin'],'formatter rediscovery path changed')
    require(R.digest(observed)==R.SNAPSHOT['formatter'][str(observed)]['sha256'],'formatter rediscovery hash changed')
    formatter_integrity()


def main():
    global PHASE
    PHASE='input_admission';request,hashes=archive_inputs();selection=admission_contract(request,hashes);R.input_sdk_binding()
    require(R.SOURCE!=INPUT and R.SOURCE not in INPUT.parents and INPUT not in R.SOURCE.parents and (R.SOURCE/'.git').is_dir() and R.OUT!=R.SOURCE and R.OUT not in R.SOURCE.parents and R.SOURCE not in R.OUT.parents and R.OUT not in INPUT.parents and INPUT not in R.OUT.parents,'separate regular source/input/output directories')
    current=R.capacity();R.save('admission.json',current);require(current['disk']>=1<<30 and current['memory']>=7<<29,'admission1GiBdisk3.5GiBfree+inactive heuristic')
    PHASE='four_native_controls'
    import native_controls
    native_controls.qualify(R)
    controls_result=['positive','descendant','deadline','output']
    require(time.monotonic()-R.START<1800,'root deadline after controls')
    mainmap,union,delta,newer=maps();PHASE='main_source_binding'
    before=source_binding(MAIN,MAIN_TREE,mainmap);R.SNAPSHOT['source']=before;R.save('baseline-before-manifest.json',before)
    require((R.SOURCE/'cmd/circula/upgrade_test.go').read_bytes()==(INPUT/'cwd-proof/upgrade_test.go').read_bytes(),'relative migration source proof')
    for name in MAIN_INPUTS:require((R.SOURCE/name).read_bytes()==(INPUT/'main-inputs'/name).read_bytes(),'current main input '+name)
    PHASE='sdk_binding';sdk,goenv=bind_sdk();sdk_phase('01-before-combination')
    gofiles=[str(INPUT/'payloads'/e['path']) for e in delta if e['path'].endswith('.go')];require(len(gofiles)==32,'all32 Go payloads')
    require(R.run(str(sdk/'bin/gofmt'),'-l',*gofiles)=='' and R.RECEIPTS[-1]['stderr']['bytes']==0,'strict read-only gofmt all32')
    PHASE='formatter_discovery_readiness';formatter=prepare_formatter(sdk);sdk_phase('01b-formatter-ready')
    PHASE='combination';head,tree,final=create_combination(mainmap,union,delta,newer);sdk_phase('02-final-tree-before-tests')
    PHASE='dependencies';R.run('go','mod','download');R.run('go','mod','verify');R.run('go','build','-p=1','modernc.org/sqlite');source_binding(head,tree,final,MAIN);sdk_phase('03-after-modules')
    package=json.loads(R.run('go','list','-json','./cmd/circula'));validate_go_list(package,final,delta);R.save('native-go-list.json',package)
    roots=selection['selected_tests'];pattern='^('+'|'.join(roots)+')$';summaries={}
    for race in (False,True):
        label='race' if race else 'normal';PHASE=label+'_compile';binary=R.OUT/('qualified-'+label+'.test')
        R.run('go','test',*(('-race',) if race else ()),'-c','-o',str(binary),'./cmd/circula')
        R.SNAPSHOT.setdefault('binary',{})[str(binary)]={'sha256':R.digest(binary),'bytes':binary.stat().st_size}
        R.save('compiled-'+label+'-MachO-before-metadata.json',R.SNAPSHOT['binary']);metadata=retained_metadata(binary,head,race)
        listed=run_in_package(str(binary),'-test.list',pattern).splitlines()
        require(R.RECEIPTS[-1]['stderr']['bytes']==0 and len(listed)==len(set(listed))==31 and set(listed)==set(roots),'actual retained native test discovery31 roots')
        R.save(label+'-test-list.json',listed);source_binding(head,tree,final,MAIN);sdk_phase('04-before-'+label+'-runtime');rediscover_formatter()
        PHASE=label+'_runtime'
        raw=run_in_package(str(formatter),'-t','-p',PACKAGE,str(binary),'-test.v=test2json','-test.count=1','-test.parallel=2','-test.timeout=14m','-test.run',pattern)
        require(R.RECEIPTS[-1]['exit']==0 and R.RECEIPTS[-1]['stderr']['bytes']==0,'native runtime exit/stderr')
        summary=validate_events([json.loads(line) for line in raw.splitlines()],load('admission-contract.json'));summaries[label]=summary;R.save(label+'-summary.json',summary)
        require(R.digest(binary)==metadata['sha256'],'retained executable changed');source_binding(head,tree,final,MAIN);sdk_phase('05-after-'+label+'-runtime')
    PHASE='final_integrity';rediscover_formatter();validate_command_accounting()
    require(json.loads(R.run('go','env','-json',*GOENV_KEYS))==goenv and R.run('go','version')=='go version go1.26.12 darwin/amd64','final SDK environment/version')
    after=source_binding(head,tree,final,MAIN);require(after==R.SNAPSHOT['source'],'source changed');R.save('candidate-final-manifest.json',after);sdk_phase('06-final')
    integrity=final_integrity();require(all(not v['mismatches'] for v in integrity.values()),'final integrity mismatch');require(time.monotonic()-R.START<1800,'root deadline')
    R.save('result.json',{'status':'QUALIFIED_SELECTED_ACTUAL_MAIN_PR216_MACOS_NORMAL_RACE','main':MAIN,'candidate_head':head,'candidate_tree':tree,'leaves':2729,'summary':summaries,'native_macos_executed':True,'race_executed':True,'retained_MachO_executed':True,'retained_formatter_executed':True,'formatter_readiness_product_tests':0,'runner_local_commit_published':False,'full_suite':False,'native_controls':controls_result,'escaping_descendants_contained':False,'hard_resource_caps':False,'minimum':R.MINIMUM,'seconds':time.monotonic()-R.START,**execution_accounting()})


def execute(source,output):
    # No failure writer is allowed to touch an existing completed or failed attempt.
    require(reusable(output),'fresh exact admitted evidence required; prior attempts retained')
    R.OUT=output;R.START=time.monotonic()
    observations=[json.loads(line) for line in (output/'capacity-observations.jsonl').read_text().splitlines()]
    R.OBSERVATIONS=len(observations)
    for record in observations:
        for key in R.MINIMUM:
            if 'capacity' in record:R.MINIMUM[key]=min(R.MINIMUM[key],record['capacity'][key])
    try:
        R.initialize(source,output);R.SNAPSHOT['inputs']=json.loads((output/'input-hashes.json').read_text());R.SNAPSHOT['workflow']={'path':str(workflow_path()),'sha256':R.digest(workflow_path())}
        main()
    except BaseException as exc:
        R.save('result.json',{'status':'BLOCKED_OR_UNEXPECTED_FAILURE','phase':PHASE,'error':repr(exc),'native_macos_qualification':False,'minimum':R.MINIMUM,'seconds':time.monotonic()-R.START,**execution_accounting()});raise
    finally:
        R.save('receipts.json',R.RECEIPTS);integrity=final_integrity()
        if any(v['mismatches'] for v in integrity.values()):
            R.save('result.json',{'status':'BLOCKED_FINAL_INTEGRITY_MISMATCH','phase':PHASE,'native_macos_qualification':False,'integrity':integrity,**execution_accounting()})
        archive_manifest()
        require(all(not v['mismatches'] for v in integrity.values()),'final evidence integrity mismatch')


if __name__=='__main__':
    if len(sys.argv)==3 and sys.argv[1]=='--admit':admission_only(Path(sys.argv[2]).resolve())
    else:
        require(len(sys.argv)==4 and Path(sys.argv[2]).resolve()==INPUT,'source payload output arguments')
        execute(Path(sys.argv[1]).resolve(),Path(sys.argv[3]).resolve())
