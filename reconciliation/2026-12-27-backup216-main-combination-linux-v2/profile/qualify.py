"""Actual-main plus full unadopted PR216 aid: prepared selected Linux qualification.
Only stdlib Python is used by preparation. This driver never calls runtime.main/execute.
"""
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import sys
import time

INPUT = Path(__file__).resolve().parent
MAIN = '92e00eb4d805d62d62c84956b86c43b3b71a4350'
MAIN_TREE = '4257381893b828d1a0e14989bb2c81bd3ca9cfcd'
AID_TREE = '801bffd8d25ba35a7e30454c21bdae743f8e6476'
PRETRACE = '479486432b510561974c956a48d0ef79783bdd3a'
TRACE = 'docs/TRACEABILITY.md'
FINAL_TREE = '711dadb7c09af8cb98a7990173c243b922cebc7c'
TRACE_SHA256 = '24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67'
TRACE_BLOB = 'b872e5389370c9fd0cea825001d33e776f6e5b35'
PREFIX = 'reconciliation/2026-12-27-backup216-main-combination-linux-v2/profile'
WORKFLOW = '.github/workflows/circula-backup216-main-combination-linux-v2.yml'
MESSAGE = 'Qualify isolated actual-main PR216 combination Linux V2 20261227'
EVIDENCE = 'backup216-main-combination-linux-v2-evidence'
PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
spec = importlib.util.spec_from_file_location('passive_linux_runtime', INPUT / 'runtime.py')
R = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = R
spec.loader.exec_module(R)
require = R.require
PHASE = 'not_initialized'


def load(name):
    return json.loads((INPUT / name).read_text())


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def blob(raw):
    return hashlib.sha1(b'blob ' + str(len(raw)).encode() + b'\0' + raw).hexdigest()


def host_environment():
    # Retain ordinary inherited config locations without reading or printing them.
    keep = ('PATH', 'HOME', 'LANG', 'LC_ALL', 'XDG_CONFIG_HOME', 'GIT_CONFIG_SYSTEM')
    return {k: os.environ[k] for k in keep if k in os.environ}


def evidence_output_reusable(out):
    if out.is_symlink():return False
    if not out.exists():return True
    if not out.is_dir():return False
    expected={'inputs','input-hashes.json','workflow-admission.json','capacity-observations.jsonl'}
    if {p.name for p in out.iterdir()} != expected:return False
    if any(p.is_symlink() for p in out.rglob('*')):return False
    try:
        request=load('request.json');names={'request.json'}|set(request['pins'])
        archived=out/'inputs'
        if {str(p.relative_to(archived)) for p in archived.rglob('*') if p.is_file()} != names|{'actual-workflow.yml'}:return False
        hashes={n:sha((INPUT/n).read_bytes()) for n in names}
        if json.loads((out/'input-hashes.json').read_text()) != hashes:return False
        if not all((archived/n).read_bytes()==(INPUT/n).read_bytes() for n in names):return False
        if sha((archived/'actual-workflow.yml').read_bytes()) != request['pins']['workflow.yml']:return False
        capacity=json.loads((out/'workflow-admission.json').read_text())
        return capacity['disk']>=1<<30 and capacity['memory']>=7<<29
    except (OSError,ValueError,KeyError,TypeError):return False


def initialize():
    R.EVIDENCE = EVIDENCE
    R.INPUT = INPUT
    out = Path(os.environ['RUNNER_TEMP']).resolve() / EVIDENCE
    require(evidence_output_reusable(out), 'existing attempt evidence must never be reused')
    R.initialize()
    R.ENV.pop('GIT_CONFIG_GLOBAL', None)
    R.ENV.pop('GIT_CONFIG_NOSYSTEM', None)
    R.ENV.update(host_environment())
    R.ENV.update(GOMOD=str(R.SOURCE / 'go.mod'), GOOS='linux', GOARCH='amd64')
    require(not any(k in R.ENV for k in ('GIT_CONFIG_GLOBAL', 'GIT_CONFIG_NOSYSTEM')),
            'normal global/system Git configuration required')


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
STATIC_INPUTS = ('qualify.py','runtime.py','native_controls.py','workflow.yml','selection.json','main-tree.json','path-matrix.json','union-proof.json','Go-primary/LICENSE','source-feasibility.json','run_guarded_mocks.py','run_private_git_fixture.py','writer-tests/test_controller.py','writer-tests/test_native_controls.py','generated-TRACEABILITY.md','trace-reuse-proof.json','cwd-proof/upgrade_test.go','cwd-proof/go-test-primary.go')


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
        require(e['type'] == 'blob' and path.is_file() and not path.is_symlink(), 'source nonregular: ' + name)
        raw = path.read_bytes()
        require(blob(raw) == e['sha'] and bool(path.stat().st_mode & 0o111) == (e['mode'] == '100755'),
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
    request = load('request.json')
    require(set(request['pins']) == required_inputs(), 'exact mandatory input pin inventory required')
    names = ['request.json'] + sorted(request['pins'])
    hashes = {}
    for name in names:
        path = INPUT / name
        require(path.is_file() and not path.is_symlink(), 'nonregular/missing input: ' + name)
        raw = path.read_bytes()
        hashes[name] = sha(raw)
        archived = R.OUT / 'inputs' / name
        if archived.exists():
            require(archived.is_file() and not archived.is_symlink() and archived.read_bytes() == raw, 'archived immutable input differs: ' + name)
        else:
            R.save_bytes('inputs/' + name, raw)
    R.SNAPSHOT['inputs'] = hashes
    R.save('input-hashes.json', hashes)
    return request, hashes


def admission_contract(request, hashes):
    require(request['status'] == 'OPEN' and request['launch_authorized'] is True and
            isinstance(request['independent_review_sha256'],str) and re.fullmatch('[0-9a-f]{64}',request['independent_review_sha256']) is not None, 'PREPARED_NOT_OPEN')
    require(request['prefix'] == PREFIX and request['workflow_path'] == WORKFLOW and request['launch_message'] == MESSAGE,
            'request namespace/message mismatch')
    require(request['main'] == MAIN and request['main_tree'] == MAIN_TREE and request['aid_tree'] == AID_TREE and
            request['pretrace_tree'] == PRETRACE and request['final_tree_policy'] == 'REUSE_EXACT_V1_GENERATED_TRACE_AND_TREE_BEFORE_TESTS' and request['final_tree'] == FINAL_TREE and request['generated_trace_sha256'] == TRACE_SHA256,
            'exact source and observed final tree policy mismatch')
    require(set(request['pins']) == required_inputs(), 'exact mandatory input pin inventory required')
    require(all(re.fullmatch('[0-9a-f]{64}',value) and hashes.get(name) == value for name, value in request['pins'].items()), 'input pin mismatch')
    require(request['main_input_paths'] == list(MAIN_INPUTS), 'exact six current-main reference inputs required')
    require(request['actual_go_required'] == 'go1.26.12 linux/amd64' and request['cgo_enabled'] == '1' and
            request['race'] is True and request['baseline_leaves'] == 2711 and request['union_leaves'] == 2729,
            'runtime/source qualification scope mismatch')
    selection = load('selection.json')
    require(request['selected_tests'] == selection['selected_tests'] and request['required_subtests'] == selection['required_subtests'],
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


def workflow_admission(folder, output, actual_workflow):
    require(folder.resolve() == INPUT, 'admission input directory mismatch')
    require(not output.exists(), 'workflow evidence output already exists; retain prior attempt')
    R.OUT = output
    output.mkdir(mode=0o700, parents=True, exist_ok=True)
    request, hashes = archive_inputs()
    admission_contract(request, hashes)
    expected = folder.parents[len(Path(PREFIX).parts) - 1] / WORKFLOW
    require(actual_workflow.resolve() == expected.resolve() and actual_workflow.is_file() and
            not actual_workflow.is_symlink() and R.digest(actual_workflow) == hashes['workflow.yml'],
            'actual workflow differs from reviewed bytes')
    R.save_bytes('inputs/actual-workflow.yml', actual_workflow.read_bytes())
    current = R.sample_capacity(output)
    R.save('workflow-admission.json', current)
    require(current['disk'] >= 1 << 30 and current['memory'] >= 7 << 29, 'pre-SDK native capacity admission')


def sdk_phase(label):
    R.input_sdk_binding()
    R.save('phase-binding-' + label + '.json', {'inputs': R.SNAPSHOT['inputs'], 'sdk': R.SNAPSHOT['tools']})


def bind_sdk():
    require(R.run('go', 'version').strip() == 'go version go1.26.12 linux/amd64', 'exact Go version required')
    keys = ('GOROOT', 'GOMOD', 'CGO_ENABLED', 'GOVERSION', 'GOTOOLCHAIN', 'GOOS', 'GOARCH', 'GOFLAGS')
    env = json.loads(R.run('go', 'env', '-json', *keys))
    require(env['GOMOD'] == str(R.SOURCE / 'go.mod') and env['CGO_ENABLED'] == '1' and env['GOVERSION'] == 'go1.26.12' and
            env['GOTOOLCHAIN'] == 'local' and env['GOOS'] == 'linux' and env['GOARCH'] == 'amd64' and
            env['GOFLAGS'] == '-buildvcs=true -mod=readonly -p=2', 'SDK module/CGO/target/stamping binding mismatch')
    sdk = Path(env['GOROOT']).resolve()
    require(Path(shutil.which('go', path=R.ENV['PATH'])).resolve() == sdk / 'bin/go', 'PATH SDK mismatch')
    tools = [sdk / 'bin' / n for n in ('go', 'gofmt')] + [sdk / 'pkg/tool/linux_amd64' / n for n in ('compile', 'link', 'asm', 'cgo')]
    R.SNAPSHOT['tools'] = {str(path): R.digest(path) for path in tools}
    R.save('tools-before.json', {'sdk': R.SNAPSHOT['tools'], 'goenv': env})
    return sdk, env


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
        path.chmod(0o755 if e['candidate']['mode'] == '100755' else 0o644)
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


def validate_events(raw, required, code, stderr_bytes):
    require(code == 0 and stderr_bytes == 0, 'selected qualification requires exit0 empty stderr')
    events = [json.loads(line) for line in raw.splitlines() if line.strip()]
    require(events and all(isinstance(e,dict) for e in events) and events[0].get('Action') == 'start', 'package start required')
    started, ended = set(),set(); package_ended=False
    for i,e in enumerate(events):
        action,name=e.get('Action'),e.get('Test','')
        require(e.get('Package') == PACKAGE and not package_ended, 'unexpected package/event after terminal')
        require(action in ('start','run','pause','cont','output','pass','fail','skip'), 'unknown event')
        output=e.get('Output','')
        require(not any(s in output for s in ('last intact archive did not survive retention','WARNING: DATA RACE','panic:','fatal error:')), 'failure marker')
        if action == 'start':
            require(i == 0 and not name, 'duplicate package start');continue
        if name:
            require(name in required, 'unknown identity: '+name)
            parent=name.rsplit('/',1)[0] if '/' in name else ''
            if action=='run':
                require(name not in started and (not parent or parent in started-ended), 'duplicate/orphan run');started.add(name)
            else:
                require(name in started-ended, 'event before run or after terminal')
                if action in ('pass','fail','skip'):
                    require(action=='pass' and all(c in ended for c in required if c.startswith(name+'/')), 'nonPASS/early parent')
                    ended.add(name)
                else:require(action in ('pause','cont','output'), 'test action')
        elif action in ('pass','fail','skip'):
            require(action=='pass' and started == ended == required, 'package must PASS every exact identity');package_ended=True
        else:require(action=='output','package action')
    require(package_ended and ended==required, 'missing package/all identity terminals')
    return {'events':len(events),'PASS_ids':sorted(ended),'package_PASS':True,'skip':0,'fail':0}


def validate_go_list(target, final, delta):
    R.validate_go_list(target)
    active=set(target.get('GoFiles',[])+target.get('TestGoFiles',[])+target.get('CgoFiles',[])+target.get('XTestGoFiles',[]))
    for key in ('GoFiles','TestGoFiles','CgoFiles','XTestGoFiles','IgnoredGoFiles','SFiles','HFiles','CFiles','CXXFiles','MFiles','FFiles','SysoFiles','SwigFiles','SwigCXXFiles'):
        names=target.get(key,[])
        require(len(names)==len(set(names)), 'duplicate GoList source names: '+key)
        for name in names:
            require(isinstance(name,str) and Path(name).name==name and 'cmd/circula/'+name in final, 'GoList source outside bound final tree: '+str(name))
    excluded={'lock_windows.go','lock_other.go','fileident_link_windows.go','fileident_link_unknown.go','zz_probe_windows_controls_test.go','zz_singlelink_windows_test.go','zz_retention_windows_links_test.go','zz_singlelink_unknown_test.go'}
    expected={Path(e['path']).name for e in delta if e['path'].endswith('.go')}-excluded
    require(expected <= active and not excluded & active, 'all Linux-active full33 aid sources/tests required')
    require('ops_readiness_test.go' in target.get('TestGoFiles',[]) and 'backup_status.go' in target.get('GoFiles',[]), 'current-main readiness and status source selection required')
    module=target.get('Module',{})
    require(module.get('Path')=='github.com/djshellshoxxx/circula' and module.get('Main') is True and module.get('GoMod')==str(R.SOURCE/'go.mod'), 'actual target package module binding mismatch')


def validate_buildinfo(raw, head, race):
    lines = raw.splitlines()
    require(lines and lines[0].endswith(': go1.26.12'), 'test binary Go version mismatch')
    settings={}; paths=[]; modules=[]
    for line in lines[1:]:
        fields=line.strip().split('\t')
        if fields and fields[0]=='path':paths.append(fields[1:])
        if fields and fields[0]=='mod':modules.append(fields[1:])
        if len(fields)==2 and fields[0]=='build' and '=' in fields[1]:
            k,v=fields[1].split('=',1);require(k not in settings,'duplicate build setting');settings[k]=v
    require(len(paths)==1 and paths[0] in ([PACKAGE],[PACKAGE+'.test']) and len(modules)==1 and modules[0][0]=='github.com/djshellshoxxx/circula', 'test binary package/module metadata mismatch')
    for k,v in {'GOOS':'linux','GOARCH':'amd64','CGO_ENABLED':'1','vcs':'git','vcs.revision':head,'vcs.modified':'false'}.items():
        require(settings.get(k)==v,'test binary build setting mismatch: '+k)
    require(settings.get('-race') == 'true' if race else '-race' not in settings, 'race buildinfo mismatch')
    return settings


def main():
    global PHASE
    PHASE='input_admission';request, hashes=archive_inputs();selection=admission_contract(request,hashes)
    require(R.SOURCE != INPUT and R.SOURCE not in INPUT.parents and INPUT not in R.SOURCE.parents and (R.SOURCE/'.git').is_dir(), 'separate source/receipt checkouts required')
    current=R.capacity();R.save('admission.json',current)
    require(current['disk']>=1<<30 and current['memory']>=7<<29,'1GiB disk/3.5GiB memory admission')
    R.save('environment.json', {'qualification':{k:R.ENV[k] for k in ('GOMOD','GIT_DIR','GIT_WORK_TREE','GIT_INDEX_FILE','GIT_OPTIONAL_LOCKS','GOFLAGS','GOTOOLCHAIN','GOWORK','GOENV','GOOS','GOARCH','CGO_ENABLED','GOMAXPROCS','GOMEMLIMIT','TMPDIR','GOTMPDIR','GOCACHE','GOMODCACHE')},'normal_config':{'global_system_suppression':False,'HOME_present':'HOME' in R.ENV,'XDG_CONFIG_HOME_present':'XDG_CONFIG_HOME' in R.ENV,'GIT_CONFIG_SYSTEM_present':'GIT_CONFIG_SYSTEM' in R.ENV,'contents_read_or_printed':False},'bounds':{'root_seconds':1800,'child_seconds':900,'admit_disk':1<<30,'admit_MemAvailable':7<<29,'abort_disk':512<<20,'abort_MemAvailable':2<<30,'hard_caps_or_reservation':False}})
    PHASE='four_native_controls'
    s=importlib.util.spec_from_file_location('native_controls',INPUT/'native_controls.py');controls=importlib.util.module_from_spec(s);s.loader.exec_module(controls);controls.qualify(R)
    mainmap,union,delta,newer=maps()
    PHASE='main_source_binding';before=source_binding(MAIN,MAIN_TREE,mainmap);R.SNAPSHOT['source']=before;R.save('baseline-before-manifest.json',before)
    require((R.SOURCE/'cmd/circula/upgrade_test.go').read_bytes()==(INPUT/'cwd-proof/upgrade_test.go').read_bytes(), 'relative migration fixture source changed')
    for name in request['main_input_paths']:
        require((R.SOURCE/name).read_bytes()==(INPUT/'main-inputs'/name).read_bytes(),'current-main input bytes mismatch: '+name)
    PHASE='sdk_binding';sdk,goenv=bind_sdk();sdk_phase('01-before-combination')
    gofiles=[str(INPUT/'payloads'/e['path']) for e in delta if e['path'].endswith('.go')]
    require(len(gofiles)==32,'32Go +1YAML full payload formatting scope')
    require(R.run(str(sdk/'bin/gofmt'),'-l',*gofiles).strip()=='' and R.RECEIPTS[-1]['stderr']['bytes']==0,'strict read-only gofmt')
    PHASE='combination_exact_trace_reuse';head,tree,final=create_combination(mainmap,union,delta,newer);sdk_phase('02-final-tree-before-tests')
    PHASE='serial_dependencies';R.run('go','mod','download');R.run('go','mod','verify');R.run('go','build','-p=1','modernc.org/sqlite')
    target=json.loads(R.run('go','list','-json','./cmd/circula'));validate_go_list(target,final,delta)
    require('ops_readiness_test.go' in target['TestGoFiles'],'current-main readiness must be included')
    R.save('native-go-list.json',target)
    roots=selection['selected_tests'];required=set(roots)|set(selection['required_subtests']);pattern='^('+'|'.join(roots)+')$'
    for race in (False,True):
        label='race' if race else 'normal';PHASE=label+'_compile'
        binary=R.OUT/('qualified-'+label+'.test')
        R.run('go','test','-c',*(('-race',) if race else ()),'-o',str(binary),'./cmd/circula')
        buildinfo=R.run('go','version','-m',str(binary));settings=validate_buildinfo(buildinfo,head,race)
        R.save(label+'-binary.json',{'sha256':R.digest(binary),'bytes':binary.stat().st_size,'buildinfo':settings})
        listed=run_in_package(str(binary),'-test.list',pattern).splitlines()
        require(listed==roots or set(listed)==set(roots) and len(listed)==len(roots),'actual binary selected test-list discovery mismatch')
        R.save(label+'-test-list.json',listed)
        source_binding(head,tree,final,MAIN);sdk_phase('03-normal-before-runtime' if not race else '05-race-before-runtime')
        PHASE=label+'_runtime'
        raw=run_in_package('go','tool','test2json','-t','-p',PACKAGE,str(binary),'-test.v=test2json','-test.count=1','-test.parallel=2','-test.timeout=14m','-test.run',pattern)
        summary=validate_events(raw,required,R.RECEIPTS[-1]['exit'],R.RECEIPTS[-1]['stderr']['bytes'])
        R.save(label+'-summary.json',summary)
        require(R.digest(binary)==load_evidence(label+'-binary.json')['sha256'],'retained binary changed')
        source_binding(head,tree,final,MAIN);sdk_phase('04-after-normal' if not race else '06-after-race')
    PHASE='final_integrity'
    validate_command_accounting()
    require(json.loads(R.run('go','env','-json',*goenv))==goenv,'final SDK env changed')
    require(R.run('go','version').strip()=='go version go1.26.12 linux/amd64','final SDK version changed')
    after=source_binding(head,tree,final,MAIN);require(after==R.SNAPSHOT['source'],'final source manifest changed')
    sdk_phase('07-final');R.save('candidate-final-manifest.json',after)
    R.save('result.json',{'status':'QUALIFIED_SELECTED_ACTUAL_MAIN_PR216_COMBINATION_LINUX_NORMAL_RACE','main':MAIN,'pretrace_tree':PRETRACE,'candidate_head':head,'candidate_tree':tree,'leaves':2729,'selected_roots':31,'required_subtests':31,'published':False,'full_suite':False,'packaged_application_started':False,'commands':len(R.RECEIPTS),'minimum':R.MINIMUM,'seconds':time.monotonic()-R.START,**execution_accounting()})


def load_evidence(name):
    return json.loads((R.OUT/name).read_text())


def run_in_package(*command):
    """Match cmd/go test's package working directory; keep explicit root Git/module ENV."""
    root=R.SOURCE
    package=root/'cmd/circula'
    require(package.is_dir() and package.resolve()==package, 'actual source package working directory required')
    before_env=dict(R.ENV)
    R.SOURCE=package
    try:
        return R.run(*command)
    finally:
        R.SOURCE=root
        require(R.ENV==before_env, 'package execution changed explicit root environment')


def validate_command_accounting():
    commands=[tuple(rec['command']) for rec in R.RECEIPTS]
    compilations=[c for c in commands if c[:2]==('go','test')]
    require(len(compilations)==2 and all('-c' in c for c in compilations) and sum('-race' in c for c in compilations)==1, 'exact one normal/one race retained test compilation required')
    require(sum(c[:3]==('go','tool','test2json') for c in commands)==2, 'exact two selected target runtimes required')
    require(sum(c[:3]==('go','run','./scripts/traceability') and '-check' not in c for c in commands)==0 and sum(c[:3]==('go','run','./scripts/traceability') and '-check' in c for c in commands)==1, 'no TRACE generator writes; exact one read-only freshness required')
    require(all((R.OUT/(n+'-summary.json')).is_file() for n in ('normal','race')), 'both strict selected summaries required')


def execution_accounting():
    compiled = []; runtime = []; runs = []; pass_ids = []; malformed = 0
    for rec in R.RECEIPTS:
        cmd = tuple(rec['command'])
        if cmd[:2] == ('go','test') and '-c' in cmd:
            compiled.append({'command':list(cmd),'exit':rec['exit']})
        if cmd[:3] == ('go','tool','test2json'):
            runtime.append({'command':list(cmd),'exit':rec['exit']})
            try: raw=(R.OUT/rec['stdout']['file']).read_bytes()
            except OSError:malformed+=1;continue
            for line in raw.decode('utf-8',errors='replace').splitlines():
                try: e=json.loads(line)
                except (ValueError,TypeError): malformed+=1;continue
                if not isinstance(e,dict):malformed+=1;continue
                if e.get('Action')=='run' and e.get('Test'): runs.append(e['Test'])
                if e.get('Action')=='pass' and e.get('Test'): pass_ids.append(e['Test'])
    return {'test_compilations_attempted':compiled,'target_runtime_commands_attempted':runtime,
            'actual_test_run_events':runs,'actual_test_pass_events':pass_ids,'malformed_runtime_lines':malformed,
            'native_selected_test_body_started':bool(runs)}


def final_integrity():
    report={}
    for group,expected in R.SNAPSHOT.items():
        if group=='candidate_head':continue
        actual={};mismatches=[]
        for name,value in expected.items():
            path=R.SOURCE/name if group=='source' else INPUT/name if group=='inputs' else Path(name)
            try:
                observed={'sha256':R.digest(path),'bytes':path.stat().st_size,'executable':bool(path.stat().st_mode&0o111)}
            except (OSError,ValueError) as exc:observed={'error':repr(exc)}
            actual[name]=observed
            if observed.get('sha256') != (value['sha256'] if group=='source' else value) or (group=='source' and observed.get('executable') != (value['git_mode']=='100755')):mismatches.append(name)
        report[group]={'actual':actual,'mismatches':mismatches}
    R.save('final-integrity.json',report)


def execute():
    # Existing attempts are rejected before the failure writer is allowed to touch them.
    out=Path(os.environ['RUNNER_TEMP']).resolve()/EVIDENCE
    require(evidence_output_reusable(out), 'existing attempt evidence must never be reused')
    R.OUT=out;R.START=time.monotonic()
    try:
        initialize()
        main()
    except BaseException as exc:
        R.save('result.json',{'status':'BLOCKED_OR_UNEXPECTED_FAILURE','phase':PHASE,'error':repr(exc),'commands':len(R.RECEIPTS),'minimum':R.MINIMUM,'seconds':time.monotonic()-R.START,'packaged_application_started':False,**execution_accounting()})
        raise
    finally:
        R.save('receipts.json',R.RECEIPTS)
        final_integrity()
        files={str(p.relative_to(R.OUT)):{'bytes':p.stat().st_size,'sha256':R.digest(p)} for p in R.OUT.rglob('*') if p.is_file() and not p.is_symlink() and p.name!='evidence-manifest.json' and not any(x in p.relative_to(R.OUT).parts for x in ('cache','modules','tmp'))}
        R.save('evidence-manifest.json',files)


if __name__=='__main__':execute()
