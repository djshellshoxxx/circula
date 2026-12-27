"""PREPARED-only source-slice JS/WASM qualification; stdlib Python orchestration.
Linux host tools cross compile; actual Go tests execute JS/WASM under installed Node.
The imported runtime's process/resource controller and fixture controls are unchanged.
"""
import datetime
import hashlib
import math
import importlib.util
import json
import os
from pathlib import Path
import platform
import re
import shutil
import shlex
import signal
import stat
import sys
import time

INPUT = Path(__file__).resolve().parent
PREFIX = 'reconciliation/2026-12-26-backup216-unknown-links-wasm-v5/profile'
WORKFLOW = '.github/workflows/circula-backup216-unknown-links-wasm-v5.yml'
MESSAGE = 'Qualify isolated PR216 unknown fallback JS WASM V5 20261226'
EVIDENCE = 'backup216-unknown-links-wasm-v5-evidence'
PACKAGE = 'qualification.invalid/circula-unknown-source-slice'
ROOTS = ('TestUnknownPlatformLinkCountRefusesOverwriteAdmission', 'TestUnknownPlatformZeroFilePreservesBytes', 'TestQualificationFilesystemIdentityWitness', 'TestQualificationEmbeddedBuildInfoWitness')
SUBS = tuple(ROOTS[0] + '/' + name for name in ('nil_info', 'uninspectable_info', 'regular_file_info'))
ACTIVE_GO = ('fileident_link_unknown.go', 'fileident_other.go', 'zero_file_slice.go')
ACTIVE_TEST = ('zz_singlelink_unknown_test.go', 'zz_qualification_identity_test.go', 'zz_qualification_buildinfo_test.go')
IGNORED = ('fileident_link_other.go', 'fileident_link_windows.go', 'zz_singlelink_supported_test.go', 'zz_singlelink_windows_test.go')
MODULE_FILES = ('go.mod',) + ACTIVE_GO + ACTIVE_TEST + IGNORED
CLASSIFICATION = 'SOURCE_SLICE_JS_WASM_RUNTIME_ONLY'
SOURCE_INPUTS = ('backupcrypt.go','candidate.json','fileident_link_other.go','fileident_link_unknown.go','fileident_link_windows.go','zz_singlelink_supported_test.go','zz_singlelink_unknown_test.go','zz_singlelink_windows_test.go')
REFERENCES = ('go-tool-primary.go','test2json-main.go','Go-LICENSE','Ubuntu2404-Readme.md','fileident_other.go','go_js_wasm_exec','wasm_exec_node.js','zgoos_js.go')
REQUIRED_INPUTS = ('qualify.py','runtime.py','native_controls.py','workflow.yml','prepare_profile.py','extraction-proof.json','claim-PROTOCOL.md','claim-state.json','README.md','preparation-correction.json','test_profile.py','test_runtime.py','test_native_controls.py','run_guarded_mocks.py','run_private_git_fixture.py','run_admission_regression.py','run_delta_checks.py','v2-controller-repair.json','v3-metadata-method-repair.json','v4-sdk-readiness-repair.json','run_formatter_regression.py','target_exec.py','run_target_launcher_regression.py','v5-target-singlethread-repair.json') + tuple('source-inputs/'+n for n in SOURCE_INPUTS) + tuple('module/'+n for n in MODULE_FILES) + tuple('reference/'+n for n in REFERENCES)
R = None


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def strict_json(raw):
    def pairs(items):
        result = {}
        for key, value in items:
            require(key not in result, "duplicate JSON key")
            result[key] = value
        return result
    def constant(value):
        raise RuntimeError("nonfinite JSON constant: " + value)
    return json.loads(raw, object_pairs_hook=pairs, parse_constant=constant)


def digest(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def inventory(folder):
    return {str(p.relative_to(folder)): {'sha256': digest(p), 'bytes': p.stat().st_size}
            for p in sorted(folder.rglob('*')) if p.is_file() and '.git' not in p.relative_to(folder).parts}


def extract_zero(raw):
    marker = b'func zeroFile(path string, want os.FileInfo) {'
    require(raw.count(marker) == 1, 'zeroFile declaration not unique')
    start = raw.index(marker)
    end = raw.index(b'\n}\n', start) + 3
    return raw[start:end], {'start_byte_inclusive': start, 'end_byte_exclusive': end,
        'start_line_1based': raw[:start].count(b'\n') + 1,
        'end_line_1based_inclusive': raw[:end].count(b'\n'),
        'extraction': 'exact contiguous declaration and function body including closing-brace newline'}


def validate_sources(folder):
    proof = strict_json((folder / 'extraction-proof.json').read_text())
    source = folder / 'source-inputs'
    candidate = strict_json((source / 'candidate.json').read_text())
    require(candidate['candidate_tree'] == '801bffd8d25ba35a7e30454c21bdae743f8e6476', 'source candidate identity mismatch')
    require(all(digest(source / n) == candidate['payloads'][n] for n in ('backupcrypt.go', 'fileident_link_unknown.go', 'zz_singlelink_unknown_test.go') + IGNORED), 'archived candidate payload differs from source composition')
    module = folder / 'module'
    require(set(inventory(module)) == set(MODULE_FILES), 'exact synthetic module inventory required')
    require(inventory(source) == proof['source_inputs'], 'source archive hash mismatch')
    require(inventory(module) == proof['module_inputs'], 'synthetic module source hash mismatch')
    for name in ('fileident_link_unknown.go', 'zz_singlelink_unknown_test.go') + IGNORED:
        require((module / name).read_bytes() == (source / name).read_bytes(), 'full exact source differs: ' + name)
    require((module / 'fileident_other.go').read_bytes() == (folder / 'reference/fileident_other.go').read_bytes(), 'unchanged original !unix helper differs')
    raw = (source / 'backupcrypt.go').read_bytes()
    block, boundary = extract_zero(raw)
    require(boundary == proof['zero_file']['boundary'], 'zeroFile boundary mismatch')
    require(hashlib.sha256(block).hexdigest() == proof['zero_file']['slice_sha256'], 'slice hash mismatch')
    require((module / 'zero_file_slice.go').read_bytes() == b'package main\n\nimport "os"\n\n' + block, 'zeroFile exact function body altered')
    require((module / 'go.mod').read_bytes() == ('module ' + PACKAGE + '\n\ngo 1.26.12\n').encode(), 'stdlib-only module scaffold differs')
    return proof


def validate_sdk_license(sdk, folder=INPUT):
    path = Path(sdk) / 'LICENSE'
    require(path.is_file() and not path.is_symlink(), 'SDK LICENSE must be regular')
    require(path.read_bytes() == (Path(folder) / 'reference/Go-LICENSE').read_bytes(),
            'SDK LICENSE differs from exact official Go1.26.12 reference')
    return digest(path)


def validate_request(folder, actual_workflow, opened=True):
    request = strict_json((folder / 'request.json').read_text())
    require(request['status'] == ('OPEN' if opened else 'PREPARED_NOT_OPEN') and request['launch_authorized'] is opened,
            'PREPARED_NOT_OPEN: no launch authorized')
    expected = {'prefix': PREFIX, 'workflow_path': WORKFLOW, 'launch_message': MESSAGE,
        'claim': '58ac806075d5d7c246b479d00ebbeb26dae2a40c', 'claim_sole_parent': '9848ecab18c71b6414b7377be4c93fb3cfbdcd77',
        'source_head': '6e7c999b7c02ff4f3f85256b68235c8f923a921f', 'source_tree': '5ab754376332c0ca38c0925766450594730c73a0',
        'source_candidate_tree': '801bffd8d25ba35a7e30454c21bdae743f8e6476', 'source_base': '3ad8ff2db73f197b8e7e474d9a00635d1dd10e34',
        'main_observed': '92e00eb4d805d62d62c84956b86c43b3b71a4350', 'classification': CLASSIFICATION,
        'GOOS': 'js', 'GOARCH': 'wasm', 'CGO_ENABLED': '0', 'target_GOMAXPROCS':'1', 'host_GOMAXPROCS':'2', 'host_sdk': 'go1.26.12 linux/amd64',
        'selected_roots': list(ROOTS), 'required_subtests': list(SUBS), 'expected_pass_ids': 7,
        'stdlib_only': True, 'full_product_checkout': False, 'source_adopted': False, 'race': False}
    require(all(request.get(k) == v for k, v in expected.items()), 'request scope/pin mismatch')
    pins = request['input_pins']
    require(set(pins) == set(request['required_inputs']) == set(REQUIRED_INPUTS) and 'request.json' not in pins, 'exact input pin coverage required')
    for name, value in pins.items():
        p = folder / name
        require(not p.is_symlink() and p.is_file() and re.fullmatch('[0-9a-f]{64}', value) is not None and digest(p) == value,
                'input SHA256 mismatch: ' + name)
    require(digest(actual_workflow) == pins['workflow.yml'], 'actual workflow differs from archived workflow')
    require(request.get('independent_review_sha256') is not None and
            (not opened or re.fullmatch('[0-9a-f]{64}', request['independent_review_sha256']) is not None), 'review unresolved')
    if opened:
        require(digest(folder / 'prelaunch-review.json') == request['independent_review_sha256'], 'independent review receipt hash mismatch')
    validate_sources(folder)
    state = json.loads((folder / 'claim-state.json').read_text())
    tasks = [t for t in state['tasks'] if t.get('id') == 'CORE-backup216-unknown-links-wasm-20261226']
    require(len(tasks) == 1 and tasks[0]['workers_finished'] is False and tasks[0]['status'] == 'active_v5_target_singlethread_qualification', 'claim task mismatch')
    require(state['status'] == 'active' and state['owner'] == state['integration_owner'] == 'codex-autonomous-01a2318d-20261201' and state['workers_finished'] is False, 'global ownership mismatch')
    return request


def load_runtime(folder=INPUT):
    spec = importlib.util.spec_from_file_location('source_slice_passive_runtime', folder / 'runtime.py')
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)  # __main__ guard is false; old initialize/execute never called.
    return module


def workflow_admission(folder, out, actual_workflow):
    folder, out = Path(folder), Path(out)
    request = validate_request(folder, actual_workflow)
    runtime = load_runtime(folder)
    out.mkdir(parents=True, exist_ok=True, mode=0o700)
    current = runtime.sample_capacity(out)
    require(current['disk'] >= 1 << 30 and current['memory'] >= 7 << 29,
        'admission requires 1GiB disk and 3.5GiB Linux MemAvailable')
    (out / 'workflow-admission.json').write_text(json.dumps({'status': 'OPEN_REQUEST_AND_CAPACITY_ADMITTED', 'capacity': current,
        'request_sha256': digest(folder / 'request.json'), 'actual_workflow_sha256': digest(actual_workflow)}, sort_keys=True, indent=2) + '\n')
    return request


def validate_events(raw, roots=ROOTS, subs=SUBS, failure_message=None):
    require(isinstance(raw, str) and raw.strip(), 'empty JSON stream')
    events = [strict_json(line) for line in raw.splitlines() if line.strip()]
    required = set(roots) | set(subs)
    started, ended, terminal = set(), set(), {}
    package_started = package_ended = False
    outputs = []
    for i, e in enumerate(events):
        require(isinstance(e, dict) and e.get('Package') == PACKAGE, 'unexpected package or nonobject JSON')
        action, name = e.get('Action'), e.get('Test', '')
        require(not package_ended and action in ('start','run','pause','cont','output','pass','fail'), 'invalid/skip/build/late JSON action')
        out = e.get('Output', '')
        require(isinstance(out, str) and not any(x in out for x in ('panic:', 'fatal error:', '[build failed]')), 'panic/tool failure marker')
        if action == 'start':
            require(i == 0 and not name and not package_started, 'package start order')
            package_started = True
            continue
        require(package_started, 'event before package start')
        if name:
            require(name in required, 'unexpected test identity')
            parent = name.rsplit('/',1)[0] if '/' in name else ''
            if action == 'run':
                require(name not in started and (not parent or parent in started and parent not in ended), 'duplicate/late/early run')
                started.add(name)
            else:
                require(name in started and name not in ended, 'event outside running identity')
                if action in ('pass','fail'):
                    require(all(c in ended for c in required if c.startswith(name + '/')), 'parent ended before child')
                    ended.add(name); terminal[name] = action
                else:
                    require(action in ('output','pause','cont'), 'invalid test action')
        elif action in ('pass','fail'):
            require(started == required and ended == required, 'missing exact identities')
            terminal[''] = action; package_ended = True
        else:
            require(action == 'output', 'invalid package action')
        if action == 'output':
            outputs.append((name,out))
    require(package_started and package_ended and set(terminal) == required | {''}, 'missing exact terminals')
    expected = 'fail' if failure_message else 'pass'
    require(all(v == expected for v in terminal.values()), 'unexpected pass/failure identity')
    if failure_message:
        for name in subs:
            require(any(n == name and failure_message in o for n,o in outputs), 'specific original fatal message absent: ' + name)
        require(all(failure_message in o or not re.search(r'\.go:[0-9]+:', o) for _,o in outputs), 'unexpected assertion error')
    return terminal


def validate_buildinfo_payload(payload, expected_revision):
    require(isinstance(expected_revision, str) and re.fullmatch('[0-9a-f]{40}', expected_revision) is not None,
            'independently observed synthetic Git revision required')
    require(isinstance(payload, dict) and set(payload) == {'go_version','settings','gomaxprocs'} and payload['go_version'] == 'go1.26.12',
            'exact Go1.26.12 buildinfo payload required')
    require(type(payload['gomaxprocs']) is int and payload['gomaxprocs'] == 1, 'observed target GOMAXPROCS must be exactly integer1')
    require(isinstance(payload['settings'], list), 'build settings array required')
    settings = {}
    for item in payload['settings']:
        require(isinstance(item, dict) and set(item) == {'Key','Value'} and isinstance(item['Key'],str) and isinstance(item['Value'],str),
                'exact build setting Key/Value shape required')
        require(item['Key'] not in settings, 'duplicate embedded build setting')
        settings[item['Key']] = item['Value']
    expected = {'GOOS':'js','GOARCH':'wasm','CGO_ENABLED':'0','vcs':'git','vcs.revision':expected_revision,'vcs.modified':'false'}
    require(all(key in settings and settings[key] == value for key,value in expected.items()), 'missing/wrong target/revision/clean build setting')
    return {'go_version':payload['go_version'],'gomaxprocs':payload['gomaxprocs'],'settings':settings,'expected_revision_origin':'observed actual private synthetic Git HEAD; never taken from buildinfo'}


def validate_buildinfo_marker(raw, expected_revision):
    marker = 'QUALIFICATION_BUILDINFO_JSON '
    matches = []
    for line in raw.splitlines():
        event = strict_json(line)
        require(isinstance(event, dict), 'buildinfo JSON event object required')
        output = event.get('Output', '')
        require(isinstance(output, str), 'buildinfo output string required')
        if marker in output:
            require(event.get('Action') == 'output' and event.get('Test') == ROOTS[-1] and event.get('Package') == PACKAGE,
                    'buildinfo marker outside exact witness output')
            match = re.fullmatch(r'\s+zz_qualification_buildinfo_test\.go:[0-9]+: QUALIFICATION_BUILDINFO_JSON (\{[^\n]*\})\n', output)
            require(match is not None, 'malformed buildinfo marker output')
            matches.append(validate_buildinfo_payload(strict_json(match[1]), expected_revision))
    require(len(matches) == 1, 'exactly one embedded buildinfo marker required')
    return matches[0]


FORMATTER_LIMIT = 64 << 20


def validate_formatter_path(raw, cache):
    require(isinstance(raw,str) and raw.endswith('\n') and raw.count('\n') == 1 and '\r' not in raw and '\0' not in raw,
            'formatter discovery must be exactly one newline-terminated absolute path')
    value = raw[:-1]
    path = Path(value)
    require(path.is_absolute() and str(path) == value and not any(c.isspace() for c in value), 'formatter path must be canonical absolute unquoted path')
    cache = Path(cache).resolve(strict=True)
    require(cache.is_dir() and not path.is_symlink(), 'private formatter cache and regular path required')
    actual = path.resolve(strict=True)
    require(actual == path and actual != cache and actual.is_relative_to(cache), 'formatter must resolve inside actual private GOCACHE')
    metadata = actual.stat()
    require(stat.S_ISREG(metadata.st_mode) and metadata.st_mode & 0o111 and metadata.st_uid == os.getuid(),
            'formatter must be owned regular executable')
    require(0 < metadata.st_size <= FORMATTER_LIMIT, 'formatter exceeds bounded 64MiB size')
    with actual.open('rb') as stream:
        header = stream.read(64)
    require(len(header) == 64 and header[:7] == b'\x7fELF\x02\x01\x01' and int.from_bytes(header[18:20],'little') == 62 and int.from_bytes(header[16:18],'little') in (2,3),
            'formatter must be native Linux amd64 ELF executable')
    return actual, {'path':str(actual),'bytes':metadata.st_size,'sha256':digest(actual),'ELF_header_hex':header.hex(),
                    'cache':str(cache),'bound':'observed private-cache native formatter; distinct from SDK base10 and target WASM'}


def formatter_source_inventory(sdk):
    sdk = Path(sdk)
    result = {}
    total = 0
    for folder in ('src/cmd/test2json','src/cmd/internal/test2json'):
        paths = sorted((sdk/folder).glob('*.go'))
        require(1 <= len(paths) <= 64, 'bounded formatter Go source inventory required')
        for path in paths:
            require(path.is_file() and not path.is_symlink() and 0 < path.stat().st_size <= 1 << 20, 'bounded regular formatter source required')
            total += path.stat().st_size
            require(total <= 4 << 20, 'formatter source inventory exceeds 4MiB')
            result[str(path.relative_to(sdk))] = {'bytes':path.stat().st_size,'sha256':digest(path)}
    dispatcher = sdk/'src/cmd/go/internal/tool/tool.go'
    require(dispatcher.is_file() and not dispatcher.is_symlink() and 0 < dispatcher.stat().st_size <= 1 << 20, 'bounded regular SDK dispatcher source required')
    require(dispatcher.read_bytes() == (INPUT/'reference/go-tool-primary.go').read_bytes(), 'SDK dispatcher differs from exact official Go1.26.12 source')
    require((sdk/'src/cmd/test2json/main.go').read_bytes() == (INPUT/'reference/test2json-main.go').read_bytes(), 'SDK formatter main differs from exact official Go1.26.12 source')
    result['src/cmd/go/internal/tool/tool.go'] = {'bytes':dispatcher.stat().st_size,'sha256':digest(dispatcher)}
    return result


def validate_formatter_readiness(raw):
    events = [strict_json(line) for line in raw.splitlines()]
    require(len(events) == 2, 'formatter readiness requires exactly start/pass package events')
    expected_package = PACKAGE + '.formatter-readiness'
    for index,event in enumerate(events):
        wanted = {'Time','Action','Package'} | ({'Elapsed'} if index == 1 else set())
        require(isinstance(event,dict) and set(event) == wanted and event['Package'] == expected_package and event['Action'] == ('start' if index == 0 else 'pass'),
                'formatter readiness requires exact package-only start/pass without output/Test/fail/skip')
        timestamp = event['Time']
        require(isinstance(timestamp,str) and re.fullmatch(r'\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?(?:Z|[+-]\d{2}:\d{2})', timestamp) is not None,
                'formatter readiness RFC3339 timestamp required')
        require(datetime.datetime.fromisoformat(timestamp).tzinfo is not None, 'formatter readiness timezone required')
        if index == 1:
            elapsed = event['Elapsed']
            require(type(elapsed) in (int,float) and math.isfinite(elapsed) and elapsed >= 0, 'formatter readiness finite nonnegative elapsed required')
    return events


def formatter_integrity(formatter, manifest):
    actual, current = validate_formatter_path(str(formatter)+'\n', R.ENV['GOCACHE'])
    require(current == manifest and digest(R.OUT/'formatter.native') == manifest['sha256'], 'actual executed formatter or retained copy changed')
    return current


def formatter_phase_binding(sdk, formatter, manifest, sources):
    current = formatter_integrity(formatter, manifest)
    require(formatter_source_inventory(sdk) == sources, 'formatter source boundary changed at source phase')
    return {'binary':current,'source_hashes':sources}


def prepare_formatter(sdk):
    # SDK base10/license/official source boundaries are established before this
    # bounded go-tool call. -n may build a native builtin; it does not execute it.
    sources = formatter_source_inventory(sdk)
    R.save('formatter-sources-before.json', {'sdk_root':str(sdk),'source_hashes':sources,'scope':'only immediate Go files in two formatter source dirs plus exact dispatcher; no wholeSDK source claim'})
    discovery = R.run('go','tool','-n','test2json')
    require(R.RECEIPTS[-1]['stderr']['bytes'] == 0, 'formatter discovery stderr must be empty')
    formatter, manifest = validate_formatter_path(discovery, R.ENV['GOCACHE'])
    with formatter.open('rb') as stream:
        body = stream.read(FORMATTER_LIMIT+1)
    require(len(body) == manifest['bytes'] and len(body) <= FORMATTER_LIMIT and hashlib.sha256(body).hexdigest() == manifest['sha256'], 'formatter changed during bounded archive')
    R.save_bytes('formatter.native', body)
    R.save('formatter-manifest.json', manifest)
    formatter_integrity(formatter, manifest)
    readiness_command = (str(formatter),'-p',PACKAGE+'.formatter-readiness','-t',sys.executable,'-I','-c','pass')
    readiness_raw = R.run(*readiness_command)
    require(R.RECEIPTS[-1]['stderr']['bytes'] == 0, 'formatter functional readiness stderr must be empty')
    readiness_events = validate_formatter_readiness(readiness_raw)
    formatter_integrity(formatter, manifest)
    require(formatter_source_inventory(sdk) == sources, 'formatter source changed during readiness build/execution')
    R.save('formatter-readiness.json', {'status':'PASS_NATIVE_FORMATTER_FUNCTIONAL_READINESS_ONLY','formatter':manifest,'source_hashes':sources,
        'discovery_receipt':len(R.RECEIPTS)-2,'functional_receipt':len(R.RECEIPTS)-1,'command':readiness_command,'events':readiness_events,
        'Go_or_WASM_test_identities':0,'scope':'host formatter executes empty Python program; not target runtime acceptance; -h not attempted because official custom usage exits2'})
    return formatter, manifest, sources


def host_environment():
    # Retain ordinary host config locations without reading or printing config.
    return {k: os.environ[k] for k in ('PATH', 'HOME', 'LANG', 'XDG_CONFIG_HOME', 'GIT_CONFIG_GLOBAL', 'GIT_CONFIG_SYSTEM') if k in os.environ}


def configure_runtime(out):
    global R
    R = load_runtime()
    require(sys.platform == 'linux' and platform.machine() == 'x86_64', 'native Linux amd64 host required')
    R.INPUT = INPUT; R.OUT = out; R.START = time.monotonic(); R.CONTROLLER = INPUT / 'qualify.py'
    R.RECEIPTS = []; R.MINIMUM = {'disk': 1 << 63, 'memory': 1 << 63}; R.ACTIVE = None
    R.SOURCE = out / 'synthetic-module'
    R.ENV = host_environment()
    R.ENV.update(GOTOOLCHAIN='local', GOWORK='off', GOENV='off', GOFLAGS='-buildvcs=true -mod=readonly -p=2',
        GOMAXPROCS='2', GOMEMLIMIT='700MiB', GOOS='js', GOARCH='wasm', CGO_ENABLED='0', GOPROXY='off', GOSUMDB='off',
        GOMOD=str(R.SOURCE / 'go.mod'), GIT_DIR=str(R.SOURCE / '.git'), GIT_WORK_TREE=str(R.SOURCE), GIT_INDEX_FILE=str(R.SOURCE / '.git/index'),
        GIT_OPTIONAL_LOCKS='0',
        GIT_AUTHOR_NAME='Source slice qualification', GIT_AUTHOR_EMAIL='qualification@invalid',
        GIT_COMMITTER_NAME='Source slice qualification', GIT_COMMITTER_EMAIL='qualification@invalid',
        GIT_AUTHOR_DATE='2026-12-26T00:00:00Z', GIT_COMMITTER_DATE='2026-12-26T00:00:00Z',
        TMPDIR=str(out / 'tmp'), GOTMPDIR=str(out / 'tmp'), GOCACHE=str(out / 'cache'), GOMODCACHE=str(out / 'modules'))
    for sig in (signal.SIGTERM, signal.SIGINT):
        signal.signal(sig, R.interrupted)
    return R


def git(*args):
    return R.run('git', *args).rstrip('\n')


def git_binding(expected=None):
    require(git('status','--porcelain=v1','--untracked-files=all') == '', 'synthetic repository changed')
    head, tree = git('rev-parse','HEAD'), git('rev-parse','HEAD^{tree}')
    require(git('write-tree') == tree and git('show','-s','--format=%P','HEAD') == '', 'synthetic root commit/index mismatch')
    require(inventory(R.SOURCE) == inventory(INPUT / 'module'), 'synthetic source inventory mismatch')
    result = {'synthetic_module_head': head, 'synthetic_module_tree': tree, 'source_origin_candidate': '801bffd8d25ba35a7e30454c21bdae743f8e6476',
            'ancestry': 'ordinary private synthetic root commit; no original Circula source ancestry/tree assertion'}
    require(expected is None or result == expected, 'synthetic source Git identity changed')
    return result


def expected_failure(command):
    before = len(R.RECEIPTS)
    try:
        R.run(*command)
    except RuntimeError:
        require(len(R.RECEIPTS) == before + 1, 'expected failure did not have one complete receipt')
    else:
        raise RuntimeError('mutant unexpectedly passed')
    r = R.RECEIPTS[-1]
    require(r['exit'] == 1 and r['error'] is None and r['reason'] is None and r['group_empty_confirmed'] is True and
            r['cleanup_errors'] == [] and r['stderr']['bytes'] == 0 and r['ok'] is False,
            'expected assertion failure must be clean exit1; resource/process/tool failures never accepted')
    return (R.OUT / r['stdout']['file']).read_text()


def execute():
    os.umask(0o077)
    out = Path(os.environ['RUNNER_TEMP']).resolve() / EVIDENCE
    # workflow admission creates this dir first; never reuse an execution.
    out.mkdir(parents=True, exist_ok=True)
    require(not (out / 'execution-started.json').exists(), 'execution output already used')
    actual = Path(os.environ['GITHUB_WORKSPACE']) / 'receipt' / WORKFLOW
    request = workflow_admission(INPUT, out, actual)
    (out / 'execution-started.json').write_text('{"started":true}\n')
    (out / 'tmp').mkdir(exist_ok=False)
    r = configure_runtime(out)
    for name in ('request.json', 'prelaunch-review.json') + tuple(request['required_inputs']):
        r.save_bytes('inputs/' + name, (INPUT / name).read_bytes())
    r.save_bytes('inputs/actual-workflow.yml', actual.read_bytes())
    shutil.copytree(INPUT / 'module', r.SOURCE)
    controls_spec = importlib.util.spec_from_file_location('native_controls', INPUT / 'native_controls.py')
    controls = importlib.util.module_from_spec(controls_spec); controls_spec.loader.exec_module(controls)
    controls.qualify(r)
    require(len(r.RECEIPTS) == 4 and [x["exit"] for x in r.RECEIPTS] == [0, 0, -signal.SIGTERM, -signal.SIGTERM],
            "four process controls must have exact positive/descendant/deadline/output exits 0,0,TERM,TERM")
    # Observe preinstalled Node before any compilation or target runtime; never install Node.
    node = shutil.which('node', path=r.ENV['PATH'])
    require(node is not None, 'installed Node unavailable')
    node = Path(node).resolve()
    node_before = {'path': str(node), 'sha256': digest(node), 'version': r.run(str(node), '--version').strip(),
                   'image_advisory': 'Node 22.23.5 inventory is advisory; actual installed path/version/hash govern receipt'}
    require(re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+', node_before['version']) is not None, 'invalid Node observation')
    r.save('node-before.json', node_before)
    require(r.run('go','version').strip() == 'go version go1.26.12 linux/amd64', 'Linux host SDK version mismatch')
    goenv = json.loads(r.run('go','env','-json','GOROOT','GOMOD','GOOS','GOARCH','CGO_ENABLED','GOVERSION','GOFLAGS','GOTOOLCHAIN'))
    require(all(goenv.get(k) == r.ENV[k] for k in ('GOMOD','GOOS','GOARCH','CGO_ENABLED','GOTOOLCHAIN')) and goenv['GOVERSION'] == 'go1.26.12' and '-buildvcs=true' in goenv['GOFLAGS'], 'actual target/GOMOD/stamping env mismatch')
    sdk = Path(goenv['GOROOT']).resolve()
    require(Path(shutil.which('go', path=r.ENV['PATH'])).resolve() == sdk / 'bin/go', 'PATH go differs')
    validate_sdk_license(sdk)
    toolpaths = [sdk/'bin'/n for n in ('go','gofmt')] + [sdk/'pkg/tool/linux_amd64'/n for n in ('compile','link','asm','cgo')]
    toolpaths += [sdk/'lib/wasm'/n for n in ('go_js_wasm_exec','wasm_exec.js','wasm_exec_node.js')]
    toolpaths += [sdk/'LICENSE']
    tools = {str(p): digest(p) for p in toolpaths}
    require(len(tools) == 10, 'exact SDK base10 boundary required before formatter discovery')
    for name in ('go_js_wasm_exec','wasm_exec_node.js'):
        require((sdk/'lib/wasm'/name).read_bytes() == (INPUT/'reference'/name).read_bytes(), 'SDK runner differs from exact official Go1.26.12 reference')
    r.save('tools-before.json', {'sdk': tools,'goenv':goenv,'node':node_before,'python':sys.version,'host':'linux/amd64','target':'js/wasm CGO0'})
    formatter, formatter_manifest, formatter_sources = prepare_formatter(sdk)
    require(r.run(str(sdk/'bin/gofmt'),'-l',*(str(r.SOURCE/n) for n in MODULE_FILES if n.endswith('.go'))).strip() == '', 'strict source-module gofmt failed')
    git('init'); git('add','--',*MODULE_FILES); git('commit','-m','Private stdlib JS WASM source-slice qualification fixture')
    binding = git_binding(); r.save('synthetic-module-binding.json',binding)
    r.ENV['QUALIFICATION_EXPECTED_REVISION'] = binding['synthetic_module_head']
    r.save('module-before-tests.json', {'formatter_boundary':formatter_phase_binding(sdk,formatter,formatter_manifest,formatter_sources),'binding': binding, 'inventory': inventory(r.SOURCE)})
    r.run('go','mod','verify')
    module = json.loads(r.run('go','list','-m','-json','all'))
    require(module['Path'] == PACKAGE and module['Main'] is True and module['GoMod'] == str(r.SOURCE/'go.mod'), 'no dependency module allowed')
    package = json.loads(r.run('go','list','-json','.'))
    require(package['ImportPath'] == PACKAGE and sorted(package['GoFiles']) == sorted(ACTIVE_GO) and
        sorted(package['TestGoFiles']) == sorted(ACTIVE_TEST) and sorted(package['IgnoredGoFiles']) == sorted(IGNORED) and
        not package.get('CgoFiles') and not package.get('DepsErrors') and package['Module']['GoMod'] == str(r.SOURCE/'go.mod'), 'actual GOOS js selects wrong source/test files')
    deps = r.run('go','list','-deps','-f','{{if not .Standard}}{{.ImportPath}}{{end}}','.').strip()
    require(deps == PACKAGE, 'third-party dependency present')
    r.save('target-go-list.json',package)
    artifact = out / 'qualified.test.wasm'
    r.run('go','test','-c','-o',str(artifact),'.')
    require(0 < artifact.stat().st_size <= 128 << 20, 'explicit compilation artifact exceeds 128MiB bound')
    with artifact.open('rb') as stream:
        magic = stream.read(8)
    require(magic == b'\x00asm\x01\x00\x00\x00', 'compiled test is not WASM v1')
    r.SNAPSHOT['compiled_wasm_sha256'] = digest(artifact)
    r.save('compiled-wasm.json',{'sha256':digest(artifact),'bytes':artifact.stat().st_size,'magic_version_hex':magic.hex(),'binding':binding,'artifact':'qualified.test.wasm','scope':'explicit go test -c artifact retained; later go test -exec creates a separate implicit test binary whose byte identity is not claimed'})
    wrapper = str(sdk/'lib/wasm/go_js_wasm_exec')
    require(Path(shutil.which('node',path=r.ENV['PATH'])).resolve() == node and digest(node) == node_before['sha256'], 'Node changed before runtime')
    formatter_integrity(formatter, formatter_manifest)
    require(formatter_source_inventory(sdk) == formatter_sources, 'formatter source boundary changed before metadata')
    target_prefix = (sys.executable,'-I',str(INPUT/'target_exec.py'),'--runner',wrapper,'--')
    exec_launcher = shlex.join(target_prefix)
    require(shlex.split(exec_launcher) == list(target_prefix) and R.ENV['GOMAXPROCS'] == '2', 'target launcher quoting or host parallelism binding failed')
    r.save('target-launcher-binding.json', {'launcher_sha256':digest(INPUT/'target_exec.py'),'target_prefix':target_prefix,'implicit_exec_argument':exec_launcher,'sdk_runner':wrapper,'host_GOMAXPROCS':'2','target_GOMAXPROCS':'1','method':'Python execve replaces target launcher without new process group; only child environment changes'})
    witness_command = (str(formatter),'-p',PACKAGE,'-t') + target_prefix + (str(artifact),'-test.v=test2json','-test.run=^TestQualificationEmbeddedBuildInfoWitness$','-test.timeout=2m')
    explicit_raw = r.run(*witness_command)
    require(r.RECEIPTS[-1]['stderr']['bytes'] == 0, 'retained artifact witness stderr not empty')
    explicit_terminal = validate_events(explicit_raw, (ROOTS[-1],), ())
    explicit_metadata = validate_buildinfo_marker(explicit_raw, binding['synthetic_module_head'])
    require(digest(artifact) == r.SNAPSHOT['compiled_wasm_sha256'], 'retained explicit WASM changed during runtime witness')
    r.save('explicit-wasm-runtime-summary.json', {'classification':CLASSIFICATION,'terminal':explicit_terminal,'metadata':explicit_metadata,'wasm_sha256':digest(artifact),'receipt':len(r.RECEIPTS)-1,'scope':'this metadata witness executed the retained explicit-c artifact; later Go test uses its own implicit binary'})
    r.save('module-after-explicit-witness.json', {'formatter_boundary':formatter_phase_binding(sdk,formatter,formatter_manifest,formatter_sources),'binding':git_binding(binding),'inventory':inventory(r.SOURCE)})
    def test_args(roots):
        return ('go','test','-exec',exec_launcher,'-json','-count=1','-p=2','-parallel=2','-timeout=2m','-run','^('+'|'.join(roots)+')$','.')
    raw = r.run(*test_args(ROOTS))
    require(r.RECEIPTS[-1]['stderr']['bytes'] == 0, 'positive target stderr not empty')
    terminal = validate_events(raw)
    positive_metadata = validate_buildinfo_marker(raw, binding['synthetic_module_head'])
    r.save('positive-summary.json',{'classification':CLASSIFICATION,'terminal':terminal,'pass_ids':7,'metadata':positive_metadata,'package_pass':True,'native_unknown_os':False,'whole_product':False})
    r.save('module-after-positive.json', {'formatter_boundary':formatter_phase_binding(sdk,formatter,formatter_manifest,formatter_sources),'binding': git_binding(binding), 'inventory': inventory(r.SOURCE)})
    original_source = r.SOURCE
    text = (original_source/'fileident_link_unknown.go').read_text()
    mutations = (
      ('path', 'func confirmedSingleLink(_ string, _ os.FileInfo) bool { return false }', 'func confirmedSingleLink(_ string, _ os.FileInfo) bool { return true }', 'path predicate admitted overwrite without a supported link-count check'),
      ('open', 'func confirmedSingleLinkFile(_ *os.File, _ os.FileInfo) bool { return false }', 'func confirmedSingleLinkFile(f *os.File, _ os.FileInfo) bool { return f != nil }', 'open-file predicate admitted overwrite without a supported link-count check'),
      ('nil', 'func confirmedSingleLinkFile(_ *os.File, _ os.FileInfo) bool { return false }', 'func confirmedSingleLinkFile(f *os.File, _ os.FileInfo) bool { return f == nil }', 'nil-file predicate admitted overwrite'))
    summaries = []
    for kind,old,new,message in mutations:
        require(text.count(old) == 1, 'mutation target not unique')
        clone = out / ('mutant-'+kind)
        shutil.copytree(INPUT/'module',clone)
        (clone/'fileident_link_unknown.go').write_text(text.replace(old,new))
        r.SOURCE = clone
        for k,v in {'GOMOD':clone/'go.mod','GIT_DIR':clone/'.git','GIT_WORK_TREE':clone,'GIT_INDEX_FILE':clone/'.git/index'}.items():r.ENV[k]=str(v)
        git('init');git('add','--',*MODULE_FILES);git('commit','-m','Private admission predicate expected-failure control '+kind)
        mutant_binding = {'head':git('rev-parse','HEAD'),'tree':git('rev-parse','HEAD^{tree}'),'parents':git('show','-s','--format=%P','HEAD')}
        require(mutant_binding['parents'] == '' and git('status','--porcelain=v1','--untracked-files=all') == '', 'mutant must have its separate clean private Git root')
        r.ENV['QUALIFICATION_EXPECTED_REVISION'] = mutant_binding['head']
        mutant_before = inventory(clone)
        unchanged = digest(clone/'zz_singlelink_unknown_test.go') == digest(INPUT/'module/zz_singlelink_unknown_test.go')
        require(unchanged,'original assertion test changed in control')
        # Only the original admission root runs. Never run the zeroFile test on mutants.
        mutant_raw = expected_failure(test_args((ROOTS[0],)))
        mutant_receipt = len(r.RECEIPTS)-1
        terms = validate_events(mutant_raw,(ROOTS[0],),SUBS,message)
        require(inventory(clone) == mutant_before and git('status','--porcelain=v1','--untracked-files=all') == '', 'mutant control changed fixture sources')
        summaries.append({'binding':mutant_binding,'kind':kind,'terminal':terms,'exact_original_message':message,'source_inventory':inventory(clone),'receipt':mutant_receipt,'zeroFile_mutant_executed':False})
    r.SOURCE = original_source
    r.ENV['QUALIFICATION_EXPECTED_REVISION'] = binding['synthetic_module_head']
    for k,v in {'GOMOD':original_source/'go.mod','GIT_DIR':original_source/'.git','GIT_WORK_TREE':original_source,'GIT_INDEX_FILE':original_source/'.git/index'}.items():r.ENV[k]=str(v)
    r.save('module-after-mutants.json', {'formatter_boundary':formatter_phase_binding(sdk,formatter,formatter_manifest,formatter_sources),'binding': git_binding(binding), 'inventory': inventory(r.SOURCE)})
    require(digest(artifact) == r.SNAPSHOT['compiled_wasm_sha256'], 'retained explicit WASM changed at final boundary')
    formatter_integrity(formatter, formatter_manifest)
    require(formatter_source_inventory(sdk) == formatter_sources, 'formatter source boundary changed at final boundary')
    require(all(digest(p)==h for p,h in tools.items()) and digest(node)==node_before['sha256'], 'SDK/Node changed')
    require(Path(shutil.which('node',path=r.ENV['PATH'])).resolve() == node, 'final SDK runner Node PATH resolution changed')
    require(r.run(str(node),'--version').strip()==node_before['version'], 'Node version changed')
    validate_request(INPUT,actual)
    r.save('expected-failure-summary.json',summaries)
    r.save('module-final.json', {'formatter_boundary':formatter_phase_binding(sdk,formatter,formatter_manifest,formatter_sources),'binding': git_binding(binding), 'inventory': inventory(r.SOURCE)})
    r.save('final-integrity.json',{'classification':CLASSIFICATION,'status':'PASS','inputs':request['input_pins'],'request_sha256':digest(INPUT/'request.json'),
      'sdk_base10':tools,'formatter':formatter_manifest,'formatter_sources':formatter_sources,'node':node_before,'binding':binding,'retained_explicit_wasm_sha256':digest(artifact),'retained_explicit_metadata_witness_executed':True,'module_inventory':inventory(original_source),'minimum_capacity':r.MINIMUM,
      'limits':'Linux host tools; actual JS/WASM target runtime only. No full Circula/native unknown OS/dependency portability claim. Cooperative POSIX group polling cannot contain group-escaping descendants; no hard RSS/output cap or resource reservation.'})


def main():
    try:
        execute()
    except BaseException as exc:
        if R is not None:
            R.save('FAILED.json',{'classification':CLASSIFICATION,'error':repr(exc),'receipts':len(R.RECEIPTS),'not_qualified':True})
        raise
    finally:
        if R is not None:
            raw_manifest = {p.name:{'bytes':p.stat().st_size,'sha256':digest(p),'utf8':bool(p.read_text(encoding='utf-8') is not None)} for p in sorted(R.OUT.glob('*')) if p.suffix in ('.stdout','.stderr')}
            R.save('RAW-manifest.json',raw_manifest)


if __name__ == '__main__':
    main()
