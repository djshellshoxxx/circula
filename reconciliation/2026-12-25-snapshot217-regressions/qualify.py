"""Isolated PR 217 missing-source snapshot regression receipt. Never starts Circula.

Preparation only until request.json is explicitly OPEN with all reviewed pins.
Only Python's standard library is required. No process is launched before
request/input and capacity admission checks succeed.
"""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess
import sys
import time

HEAD = '3cf876c014c01e33fabee83490677ed7951fe46a'
TREE = '7568f5f2631451a041a934134a05055b2e80024e'
PREFIX = 'reconciliation/2026-12-25-snapshot217-regressions'
TARGET = 'cmd/circula/zz_snapshot217_regression_test.go'
PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
EVIDENCE = 'snapshot217-regressions-evidence'
FORBIDDEN_MARKERS = ('SNAP217_SETUP_FAILURE',)
SELECTED_TESTS = ('TestOPS217SnapshotMissingSourceReadOnly',
                  'TestOPS217SnapshotExistingSourceControl')
EXPECTED_TERMINAL = {'': 'fail', SELECTED_TESTS[0]: 'fail', SELECTED_TESTS[1]: 'pass'}
EXPECTED_RED_MARKERS = {SELECTED_TESTS[0]: 'SNAP217_CREATED_SOURCE'}
REQUIRED_OUTPUT_MARKERS = {SELECTED_TESTS[0]: ['SNAP217_CREATED_SOURCE'],
                           SELECTED_TESTS[1]: ['SNAP217_CONTROL_OK']}
ROOT_TIMEOUT = 1800
CHILD_TIMEOUT = 900
SOURCE = Path.cwd().resolve()
CONTROLLER = Path(__file__).resolve()
INPUT = CONTROLLER.parent
os.umask(0o077)
OUT = Path(os.environ['RUNNER_TEMP']).resolve() / EVIDENCE
OUT.mkdir(exist_ok=True)
(OUT / 'tmp').mkdir(exist_ok=True)
START = time.monotonic()
RECEIPTS = []
MINIMUM = {'disk': 1 << 63, 'memory': 1 << 63}
ACTIVE = None
SNAPSHOT = {}
ENV = {k: os.environ[k] for k in ('PATH', 'HOME', 'LANG') if k in os.environ}
ENV.update(GOTOOLCHAIN='local', GOWORK='off', GOENV='off',
           GOFLAGS='-buildvcs=true -mod=readonly -p=2', GOMAXPROCS='2',
           GOMEMLIMIT='700MiB', CGO_ENABLED='1',
           GIT_DIR=str(SOURCE / '.git'), GIT_WORK_TREE=str(SOURCE),
           GIT_INDEX_FILE=str(SOURCE / '.git/index'),
           GIT_CONFIG_GLOBAL='/dev/null', GIT_CONFIG_NOSYSTEM='1', GIT_OPTIONAL_LOCKS='0',
           TMPDIR=str(OUT / 'tmp'), GOTMPDIR=str(OUT / 'tmp'),
           GOCACHE=str(OUT / 'cache'), GOMODCACHE=str(OUT / 'modules'))


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def digest(path):
    h = hashlib.sha256()
    with path.open('rb') as stream:
        for chunk in iter(lambda: stream.read(1 << 20), b''):
            h.update(chunk)
    return h.hexdigest()


def sync_dir(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def save_bytes(name, raw):
    path = OUT / name
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary = path.with_name(path.name + '.new')
    with temporary.open('wb') as stream:
        stream.write(raw)
        stream.flush()
        os.fsync(stream.fileno())
    temporary.replace(path)
    sync_dir(path.parent)


def save(name, value):
    save_bytes(name, (json.dumps(value, sort_keys=True, indent=2) + '\n').encode())


def capacity():
    current = {'disk': shutil.disk_usage(OUT).free,
               'memory': int(next(line.split()[1] for line in
                   Path('/proc/meminfo').read_text().splitlines()
                   if line.startswith('MemAvailable:'))) * 1024}
    for key, value in current.items():
        MINIMUM[key] = min(MINIMUM[key], value)
    return current


def interrupted(signum, frame):
    raise KeyboardInterrupt('signal ' + str(signum))


for signo in (signal.SIGTERM, signal.SIGINT):
    signal.signal(signo, interrupted)


def run(*command, allowed=(0,), timeout=CHILD_TIMEOUT):
    """Write RAW directly to complete files; never pipe, truncate, or tail."""
    global ACTIVE
    require(0 < timeout <= CHILD_TIMEOUT, 'child timeout exceeds 900 seconds')
    index = len(RECEIPTS)
    stdout_path = OUT / ('%02d.stdout' % index)
    stderr_path = OUT / ('%02d.stderr' % index)
    child = None
    error = reason = None
    began = time.monotonic()
    save('launch.json', {'command': command, 'state': 'about_to_launch'})
    with stdout_path.open('wb') as stdout, stderr_path.open('wb') as stderr:
        try:
            current = capacity()
            require(current['disk'] >= 512 << 20 and current['memory'] >= 2 << 30,
                    'capacity_abort_before_launch')
            require(time.monotonic() - START < ROOT_TIMEOUT, 'root_deadline_before_launch')
            child = subprocess.Popen(command, cwd=SOURCE, env=ENV,
                                     stdout=stdout, stderr=stderr, start_new_session=True)
            ACTIVE = child
            save('launch.json', {'command': command, 'state': 'running', 'pid': child.pid})
            while child.poll() is None:
                current = capacity()
                if current['disk'] < 512 << 20 or current['memory'] < 2 << 30:
                    reason = 'capacity_abort'
                if time.monotonic() - began >= timeout or time.monotonic() - START >= ROOT_TIMEOUT:
                    reason = 'deadline_abort'
                if reason:
                    break
                time.sleep(0.2)
        except BaseException as exc:
            error = repr(exc)
        finally:
            handlers = {s: signal.signal(s, signal.SIG_IGN)
                        for s in (signal.SIGTERM, signal.SIGINT)}
            try:
                if child is not None:
                    # Kill the entire session, including surviving grandchildren.
                    for signo in (signal.SIGTERM, signal.SIGKILL):
                        try:
                            os.killpg(child.pid, signo)
                        except ProcessLookupError:
                            pass
                        if signo == signal.SIGTERM:
                            time.sleep(0.2)
                    child.wait()
                ACTIVE = None
                for stream in (stdout, stderr):
                    stream.flush()
                    os.fsync(stream.fileno())
            finally:
                for signo, handler in handlers.items():
                    signal.signal(signo, handler)
    record = {'command': command, 'cwd': str(SOURCE),
              'exit': child.returncode if child is not None else None,
              'allowed_exits': allowed, 'error': error, 'reason': reason,
              'seconds': time.monotonic() - began,
              'stdout': {'file': stdout_path.name, 'bytes': stdout_path.stat().st_size,
                         'sha256': digest(stdout_path)},
              'stderr': {'file': stderr_path.name, 'bytes': stderr_path.stat().st_size,
                         'sha256': digest(stderr_path)}}
    RECEIPTS.append(record)
    save('receipts.json', RECEIPTS)
    save('launch.json', dict(record, state='completed'))
    print(json.dumps(record), flush=True)
    require(record['exit'] in allowed and error is None and reason is None,
            'child_or_environment_failure: ' + json.dumps(record))
    return stdout_path.read_text()


def git(*args):
    return run('git', *args).strip()


def source_manifest():
    manifest = {}
    for entry in git('ls-tree', '-r', '-z', 'HEAD').split('\0'):
        if not entry:
            continue
        metadata, name = entry.split('\t', 1)
        mode, kind, blob = metadata.split()
        path = SOURCE / name
        require(kind == 'blob' and path.is_file() and not path.is_symlink(),
                'unexpected nonregular tracked source: ' + name)
        raw = path.read_bytes()
        require(hashlib.sha1(b'blob ' + str(len(raw)).encode() + b'\0' + raw).hexdigest() == blob,
                'tracked source differs from exact commit: ' + name)
        require(bool(path.stat().st_mode & 0o111) == (mode == '100755'),
                'tracked source mode differs: ' + name)
        manifest[name] = {'bytes': len(raw), 'sha256': digest(path),
                          'git_blob': blob, 'git_mode': mode}
    return manifest


def source_binding(request, injected):
    require(git('rev-parse', 'HEAD') == HEAD, 'checkout HEAD mismatch')
    require(git('rev-parse', 'HEAD^{tree}') == TREE and git('write-tree') == TREE,
            'checkout tree/index mismatch')
    expected = '?? ' + TARGET if injected else ''
    require(git('status', '--porcelain=v1', '--untracked-files=all') == expected,
            'unexpected source/index/untracked changes')
    for name in ('go.mod', 'go.sum'):
        require(digest(SOURCE / name) == request['module_files'][name]['sha256'],
                name + ' hash mismatch')
        require(git('rev-parse', 'HEAD:' + name) == request['module_files'][name]['blob'],
                name + ' blob mismatch')


def check_test_result(raw, request, exit_code):
    events = [json.loads(line) for line in raw.splitlines() if line.strip()]
    require(events and all(e.get('Package') == PACKAGE for e in events),
            'missing or unexpected package JSON: compile/environment failure')
    expected = dict(request['expected_terminal'])
    require(all(not e.get('Test') or e['Test'] in expected for e in events),
            'unexpected test JSON outside the exact selected scope')
    require(sum(e.get('Action') == 'start' and not e.get('Test') for e in events) == 1,
            'expected exactly one package start event')
    starts = [e['Test'] for e in events if e.get('Action') == 'run' and e.get('Test')]
    require(len(starts) == len(set(starts)) and set(starts) == set(expected) - {''},
            'missing, duplicate, or unexpected leaf/parent test run events')
    terminal_events = [e for e in events if e.get('Action') in ('pass', 'fail', 'skip')]
    terminal = {e.get('Test', ''): e['Action'] for e in terminal_events}
    require(len(terminal) == len(terminal_events), 'duplicate terminal test event')
    require(terminal == expected and exit_code == 1,
            'unexpected terminal outcomes; not the qualified expected RED')
    require(RECEIPTS[-1]['stderr']['bytes'] == 0,
            'stderr contains compile/environment diagnostics; cannot classify as expected RED')
    require(not any(e.get('Action') == 'build-fail' or
                    e.get('Output', '').startswith(('panic:', 'fatal error:')) for e in events),
            'build/panic failure cannot be classified as expected RED')
    require(not any(marker in e.get('Output', '') for e in events for marker in FORBIDDEN_MARKERS),
            'snapshot setup failure cannot be expected RED')
    for name, markers in request['required_output_markers'].items():
        for marker in markers:
            require(any(e.get('Test') == name and e.get('Action') == 'output' and
                        marker in e.get('Output', '') for e in events),
                    'required snapshot regression/control evidence missing: ' + name + ': ' + marker)
    for name, marker in request['expected_red_markers'].items():
        require(any(e.get('Test') == name and e.get('Action') == 'output' and
                    marker in e.get('Output', '') for e in events),
                'expected regression diagnostic missing: ' + name)
    save('normal-summary.json', {'classification': 'EXPECTED_RED_PRODUCT_FINDING',
                                'terminal': terminal, 'exit': exit_code,
                                'expected_red_markers': request['expected_red_markers'],
                                'required_output_markers': request['required_output_markers'],
                                'forbidden_output_markers': list(FORBIDDEN_MARKERS),
                                'race': 'not requested; no additional scope'})


def main():
    # Copy evidence before admission. PREPARED requests launch zero child processes.
    required_inputs = ('request.json', 'qualify.py', 'workflow.yml',
                       'snapshot_regression_test.go')
    inputs = {}
    for name in required_inputs:
        path = INPUT / name
        if path.is_file():
            save_bytes('inputs/' + name, path.read_bytes())
            inputs[name] = digest(path)
    save('input-hashes.json', inputs)
    request = json.loads((INPUT / 'request.json').read_text())
    require(request['status'] == 'OPEN' and request['launch_authorized'] is True,
            'PREPARED_NOT_OPEN: no launch authorized')
    require(request['prefix'] == PREFIX and request['head'] == HEAD and request['tree'] == TREE,
            'isolated request HEAD/tree/prefix mismatch')
    require(request['test_path'] == TARGET and request['race'] is False, 'scope mismatch')
    for key in ('controller_sha256', 'workflow_sha256', 'test_sha256'):
        require(re.fullmatch('[0-9a-f]{64}', request[key]) is not None,
                'unresolved input pin: ' + key)
    for name, key in (('qualify.py', 'controller_sha256'), ('workflow.yml', 'workflow_sha256'),
                      ('snapshot_regression_test.go', 'test_sha256')):
        require(inputs.get(name) == request[key], 'input hash mismatch: ' + name)
    require(request['selected_tests'] == list(SELECTED_TESTS) and
            request['expected_terminal'] == EXPECTED_TERMINAL and
            request['expected_red_markers'] == EXPECTED_RED_MARKERS and
            request['required_output_markers'] == REQUIRED_OUTPUT_MARKERS,
            'exact missing-source snapshot RED/control scope mismatch')
    require(request['forbidden_output_markers'] == list(FORBIDDEN_MARKERS),
            'forbidden failure marker scope mismatch')
    require(set(request['required_output_markers']) == set(request['expected_terminal']) - {''},
            'required output marker scope differs from exact named terminals')
    require(all(isinstance(markers, list) and markers and len(markers) == len(set(markers)) and
                all(isinstance(marker, str) and marker.strip() for marker in markers)
                for markers in request['required_output_markers'].values()),
            'required output markers must be unique nonempty per-test strings')
    require(request['actual_go_required'] == 'go1.26.12 linux/amd64' and
            request['cgo_enabled'] == '1', 'request runtime scope mismatch')
    require(request['expected_terminal'].get('') == 'fail', 'expected package RED missing')
    require(all(action in ('pass', 'fail') for action in request['expected_terminal'].values()),
            'skipped or unknown expected terminals are forbidden')
    require(len(request['selected_tests']) == len(set(request['selected_tests'])),
            'duplicate selected tests are forbidden')
    terminals = request['expected_terminal']
    failures = {name for name, action in terminals.items() if name and action == 'fail' and
                not any(other.startswith(name + '/') for other in terminals)}
    require(len(failures) == 1 and failures == set(request['expected_red_markers']),
            'exactly one RED leaf with marker coverage is required')
    require(all(isinstance(marker, str) and marker.strip()
                for marker in request['expected_red_markers'].values()),
            'empty RED markers are forbidden')
    for name in terminals:
        if '/' in name:
            require(name.rsplit('/', 1)[0] in terminals, 'missing expected parent terminal: ' + name)
    for name, action in terminals.items():
        if name:
            children = [value for other, value in terminals.items() if other.startswith(name + '/')]
            if children:
                require(action == ('fail' if 'fail' in children else 'pass'),
                        'expected parent terminal contradicts descendants: ' + name)
    require(any(v == 'pass' for k, v in request['expected_terminal'].items() if k),
            'positive control missing')
    require(all(re.fullmatch('Test[A-Za-z0-9_]+', name) for name in request['selected_tests']),
            'only explicitly named top-level tests are permitted')
    require(set(request['selected_tests']) == {name for name in terminals if name and '/' not in name},
            'selected tests differ from expected named test terminals')
    require(SOURCE != INPUT and SOURCE not in INPUT.parents and INPUT not in SOURCE.parents,
            'source and receipt must be separate checkouts')
    require((SOURCE / '.git').is_dir(), 'explicit isolated source Git directory required')
    require(not (SOURCE / TARGET).exists(), 'injected test already exists; existing owners untouched')
    current = capacity()
    save('admission.json', current)
    require(current['disk'] >= 1 << 30 and current['memory'] >= 7 << 29,
            'admission requires 1 GiB output disk and 3.5 GiB host MemAvailable; zero child launches')
    save('environment.json', {k: v for k, v in ENV.items() if k != 'HOME'})
    source_binding(request, False)
    before = source_manifest()
    SNAPSHOT['source'] = before
    SNAPSHOT['inputs'] = inputs
    save('source-before-manifest.json', before)
    require(run('go', 'version').strip() == 'go version go1.26.12 linux/amd64', 'actual Go SDK mismatch')
    goenv = json.loads(run('go', 'env', '-json', 'GOROOT', 'GOMOD', 'CGO_ENABLED',
                           'GOVERSION', 'GOTOOLCHAIN', 'GOOS', 'GOARCH', 'GOFLAGS'))
    require(goenv['GOMOD'] == str(SOURCE / 'go.mod') and goenv['CGO_ENABLED'] == '1' and
            goenv['GOVERSION'] == 'go1.26.12' and goenv['GOTOOLCHAIN'] == 'local' and
            goenv['GOOS'] == 'linux' and goenv['GOARCH'] == 'amd64' and
            '-buildvcs=true' in goenv['GOFLAGS'], 'GOMOD/runtime/CGO/stamping binding mismatch')
    sdk = Path(goenv['GOROOT']).resolve()
    require(Path(shutil.which('go', path=ENV['PATH'])).resolve() == sdk / 'bin/go',
            'PATH Go differs from hashed runtime')
    tool_paths = [sdk / 'bin' / name for name in ('go', 'gofmt')]
    tool_paths += [sdk / 'pkg/tool/linux_amd64' / name for name in ('compile', 'link', 'asm', 'cgo')]
    tools = {str(path): digest(path) for path in tool_paths}
    SNAPSHOT['tools'] = tools
    save('tools-before.json', {'sdk': tools, 'goenv': goenv, 'python': sys.version,
                               'controller_sha256': digest(CONTROLLER)})
    run('go', 'mod', 'download')
    run('go', 'mod', 'verify')
    # Warm only the large SQLite dependency serially, before the p=2 selected test run.
    run('go', 'build', '-p=1', 'modernc.org/sqlite')
    source_binding(request, False)
    require(source_manifest() == before, 'dependency preparation changed tracked sources')
    test_path = SOURCE / TARGET
    try:
        test_path.write_bytes((INPUT / 'snapshot_regression_test.go').read_bytes())
        require(digest(test_path) == request['test_sha256'], 'injected test hash mismatch')
        require(run(str(sdk / 'bin/gofmt'), '-l', TARGET).strip() == '', 'test is not gofmt clean')
        source_binding(request, True)
        run_pattern = '^(' + '|'.join(request['selected_tests']) + ')$'
        raw = run('go', 'test', '-json', '-count=1', '-p=2', '-parallel=2',
                  '-timeout=14m', '-run', run_pattern, './cmd/circula', allowed=(0, 1))
        check_test_result(raw, request, RECEIPTS[-1]['exit'])
        source_binding(request, True)
        require(digest(test_path) == request['test_sha256'], 'tests changed injected source')
        require(source_manifest() == before, 'normal tests changed tracked source')
    finally:
        test_path.unlink(missing_ok=True)
    source_binding(request, False)
    after = source_manifest()
    save('source-after-manifest.json', after)
    require(after == before, 'source hashes differ after removing only injected test')
    require(all(digest(Path(name)) == value for name, value in tools.items()), 'SDK changed')
    require({name: digest(INPUT / name) for name in inputs} == inputs, 'inputs changed')
    afterenv = json.loads(run('go', 'env', '-json', 'GOROOT', 'GOMOD', 'CGO_ENABLED',
                              'GOVERSION', 'GOTOOLCHAIN', 'GOOS', 'GOARCH', 'GOFLAGS'))
    require(afterenv == goenv, 'Go runtime/module binding changed')
    require(run('go', 'version').strip() == 'go version go1.26.12 linux/amd64', 'Go version changed')
    save('tools-after.json', {'sdk': {str(path): digest(path) for path in tool_paths},
                              'goenv': afterenv, 'inputs': inputs})
    save('result.json', {'status': 'EXPECTED_RED_PRODUCT_FINDING', 'head': HEAD, 'tree': TREE,
                         'commands': len(RECEIPTS), 'minimum': MINIMUM,
                         'seconds': time.monotonic() - START,
                         'application_started': False, 'race_run': False})


try:
    main()
except BaseException as exc:
    save('result.json', {'status': 'BLOCKED_OR_UNEXPECTED_FAILURE', 'error': repr(exc),
                         'commands': len(RECEIPTS), 'minimum': MINIMUM,
                         'seconds': time.monotonic() - START,
                         'application_started': False, 'race_run': False})
    raise
finally:
    # RAW streams are fsynced by run() before this receipt, including signal/timeout paths.
    save('receipts.json', RECEIPTS)
    # Even a compile/capacity/timeout/signal failure gets a direct after snapshot.
    # This launches no cleanup/diagnostic child and does not read any secret store.
    integrity = {}
    for group, expected in SNAPSHOT.items():
        actual = {}
        for name, metadata in expected.items():
            path = SOURCE / name if group == 'source' else INPUT / name if group == 'inputs' else Path(name)
            try:
                actual[name] = {'sha256': digest(path), 'bytes': path.stat().st_size,
                                'executable': bool(path.stat().st_mode & 0o111)}
            except (OSError, ValueError) as exc:
                actual[name] = {'error': repr(exc)}
        integrity[group] = actual
        integrity[group + '_mismatches'] = [name for name, value in actual.items()
            if value.get('sha256') != (expected[name]['sha256'] if group == 'source' else expected[name]) or
            (group == 'source' and value.get('executable') != (expected[name]['git_mode'] == '100755'))]
    save('final-integrity.json', integrity)
    evidence_paths = list(OUT.glob('*.json')) + list(OUT.glob('*.stdout')) + list(OUT.glob('*.stderr'))
    evidence_paths += list((OUT / 'inputs').rglob('*')) if (OUT / 'inputs').is_dir() else []
    files = {str(path.relative_to(OUT)): {'bytes': path.stat().st_size, 'sha256': digest(path)}
             for path in evidence_paths if path.is_file() and path.name != 'evidence-manifest.json'}
    save('evidence-manifest.json', files)
