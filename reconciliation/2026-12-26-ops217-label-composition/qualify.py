"""Isolated PR 217 label composition repair receipt. Never starts packaged Circula.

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
PREFIX = 'reconciliation/2026-12-26-ops217-label-composition'
TARGET = 'cmd/circula/zz_snapshot217_regression_test.go'
REPAIR = 'cmd/circula/db_check.go'
DIAG_REPAIR = 'cmd/circula/diag_report.go'
DIAG_TARGET = 'cmd/circula/zz_diag_privacy_regression_test.go'
LABEL_REPAIR = 'internal/web/refusal.go'
CATALOGUE_REPAIR = 'internal/web/messages/en.json'
REPAIR_PATHS = (REPAIR, DIAG_REPAIR, LABEL_REPAIR, CATALOGUE_REPAIR)
TEST_PATHS = (DIAG_TARGET, TARGET)
CANDIDATE_PATHS = (REPAIR, DIAG_REPAIR, DIAG_TARGET, TARGET, LABEL_REPAIR, CATALOGUE_REPAIR)
REQUIRED_INPUTS = ('request.json', 'qualify.py', 'workflow.yml', 'db_check.go',
                   'diag_report.go', 'snapshot_regression_test.go', 'diag_privacy_regression_test.go',
                   'refusal.go', 'en.json')
INPUT_PINS = (('qualify.py', 'controller_sha256'), ('workflow.yml', 'workflow_sha256'),
              ('db_check.go', 'db_check_sha256'), ('diag_report.go', 'diag_report_sha256'),
              ('snapshot_regression_test.go', 'test_sha256'),
              ('diag_privacy_regression_test.go', 'diag_test_sha256'),
              ('refusal.go', 'refusal_sha256'), ('en.json', 'en_json_sha256'))
PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
WEB_PACKAGE = 'github.com/djshellshoxxx/circula/internal/web'
CATALOGUE_PACKAGE = 'github.com/djshellshoxxx/circula/internal/web/messages'
EVIDENCE = 'ops217-label-composition-evidence'
FORBIDDEN_MARKERS = ('SNAP217_CREATED_SOURCE', 'SNAP217_SETUP_FAILURE',
                     'OPS217_PRIVACY_LEAK', 'OPS217_SETUP_FAILURE', 'OPS217_DIAGNOSTIC_LOST',
                     'OPS217_EMISSION_FAILURE', 'OPS217_GATE_SETUP_FAILURE',
                     'OPS217_GATE_FAILURE', 'destination=acknowledgement')
SELECTED_TESTS = ('TestOPS217SnapshotMissingSourceReadOnly',
                  'TestOPS217SnapshotExistingSourceControl')
EXPECTED_TERMINAL = {'': 'pass', SELECTED_TESTS[0]: 'pass', SELECTED_TESTS[1]: 'pass'}
REQUIRED_OUTPUT_MARKERS = {SELECTED_TESTS[1]: ['SNAP217_CONTROL_OK']}
EXISTING_DBCHECK_TESTS = ('TestDBCheckHealthyAndVerifyLedgerWhileLocked',
                        'TestDBCheckDetectsLedgerFailureExit3',
                        'TestDBCheckErrorAndPendingMigrationCases')
DIAGNOSTIC_TESTS = ('TestOPS217DiagMalformedManifestPrivacyStdoutAndFile',
                    'TestOPS217DiagUnsupportedManifestPrivacyStdoutAndFile',
                    'TestOPS217DiagConfiguredSecretGateBeforeStdoutAndFile')
DIAGNOSTIC_EXPECTED_TERMINAL = {'': 'pass', **{name: 'pass' for name in DIAGNOSTIC_TESTS}}
DIAGNOSTIC_REQUIRED_OUTPUT_MARKERS = {
    DIAGNOSTIC_TESTS[0]: ['OPS217_SETUP_AND_EMISSION_OK case=malformed-json destinations=stdout,file diagnostic-retained=true'],
    DIAGNOSTIC_TESTS[1]: ['OPS217_SETUP_AND_EMISSION_OK case=unsupported-format destinations=stdout,file diagnostic-retained=true'],
    DIAGNOSTIC_TESTS[2]: ['OPS217_GATE_OK configured-secret blocked before stdout and file creation']}
EXISTING_DIAGNOSTIC_TESTS = ('TestDiagReportStdoutAndOutFilePrivacy',
                             'TestDiagReportFailClosedRedactionGate')
EXISTING_DBCHECK_SCOPE = 'exact three top-level tests; actual subtests permitted; all PASS; package PASS; exit 0; no race/full-suite inference'
EXISTING_DIAGNOSTIC_SCOPE = 'exact two top-level tests; actual subtests permitted; all PASS; package PASS; exit 0; no race/full-suite inference'
WEB_GUARD_TESTS = ('TestValidationMessagesNameFieldAndFix',)
CATALOGUE_TESTS = ('TestValidationMessages', 'TestEveryCatalogueEntryFormats')
WEB_GUARD_SCOPE = 'exact one top-level test; actual subtests permitted; all PASS; package PASS; exit 0; real unchanged service/domain scan; no race/full-suite inference'
CATALOGUE_SCOPE = 'exact two top-level tests; actual subtests permitted and counted; all PASS; package PASS; exit 0; no race/full-suite inference'
FIXTURE_SCOPE = 'standard Go synthetic test fixtures permitted, including loopback httptest server; no packaged CLI, deployed application/server, E2E/global setup or held activation'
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
    return run('git', *args).rstrip('\n')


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


def source_binding(request, candidate=False):
    require(git('rev-parse', '--abbrev-ref', 'HEAD') == 'HEAD',
            'source checkout must stay detached; no branch/remote history updates')
    head = git('rev-parse', 'HEAD')
    tree = request['candidate_tree'] if candidate else TREE
    require(head == (SNAPSHOT['candidate_head'] if candidate else HEAD), 'checkout HEAD mismatch')
    require(git('rev-parse', 'HEAD^{tree}') == tree and git('write-tree') == tree,
            'checkout tree/index mismatch')
    require(git('status', '--porcelain=v1', '--untracked-files=all') == '',
            'source/index/untracked changes; candidate must remain clean for stamping')
    if candidate:
        require(git('show', '-s', '--format=%P', 'HEAD') == HEAD,
                'runner-local candidate must have the exact baseline as its only parent')
    for name in ('go.mod', 'go.sum'):
        require(digest(SOURCE / name) == request['module_files'][name]['sha256'],
                name + ' hash mismatch')
        require(git('rev-parse', 'HEAD:' + name) == request['module_files'][name]['blob'],
                name + ' blob mismatch')


def validate_pass_events(raw, selected, exit_code, allow_subtests, package=PACKAGE):
    events = [json.loads(line) for line in raw.splitlines() if line.strip()]
    require(events and all(e.get('Package') == package for e in events),
            'missing or unexpected package JSON: compile/environment failure')
    require(exit_code == 0 and RECEIPTS[-1]['stderr']['bytes'] == 0,
            'GREEN qualification requires exit 0 and empty stderr')
    require(sum(e.get('Action') == 'start' and not e.get('Test') for e in events) == 1,
            'expected exactly one package start event')
    def permitted(name):
        return name in selected or (allow_subtests and name.split('/', 1)[0] in selected)
    require(all(not e.get('Test') or permitted(e['Test']) for e in events),
            'unexpected test JSON outside the exact selected scope')
    starts = [e['Test'] for e in events if e.get('Action') == 'run' and e.get('Test')]
    require(len(starts) == len(set(starts)), 'duplicate test run events')
    require({e['Test'] for e in events if e.get('Test')} == set(starts),
            'test output/terminal without a matching unique run event')
    require({name for name in starts if '/' not in name} == set(selected),
            'missing or unexpected top-level tests')
    terminals = [e for e in events if e.get('Action') in ('pass', 'fail', 'skip')]
    terminal = {e.get('Test', ''): e['Action'] for e in terminals}
    require(len(terminal) == len(terminals), 'duplicate terminal test/package event')
    require(set(terminal) == set(starts) | {''} and all(v == 'pass' for v in terminal.values()),
            'all and only started tests/subtests and package must terminate PASS; no SKIP')
    require(not any(e.get('Action') == 'build-fail' or
                    e.get('Output', '').startswith(('panic:', 'fatal error:')) for e in events),
            'build/panic failure cannot qualify GREEN')
    require(not any(marker in e.get('Output', '') for e in events for marker in FORBIDDEN_MARKERS),
            'forbidden snapshot/privacy/setup/emission/gate marker')
    return events, terminal


def check_test_result(raw, request, exit_code):
    events, terminal = validate_pass_events(raw, SELECTED_TESTS, exit_code, False)
    require(terminal == EXPECTED_TERMINAL, 'exact snapshot GREEN terminal map mismatch')
    for name, markers in request['required_output_markers'].items():
        for marker in markers:
            require(any(e.get('Test') == name and e.get('Action') == 'output' and
                        marker in e.get('Output', '') for e in events),
                    'required snapshot control evidence missing: ' + name + ': ' + marker)
    save('normal-summary.json', {'classification': 'PASS_SELECTED_SNAPSHOT_REGRESSIONS',
                                'terminal': terminal, 'exit': exit_code,
                                'required_output_markers': request['required_output_markers'],
                                'forbidden_output_markers': list(FORBIDDEN_MARKERS),
                                'race': 'not requested; no additional scope'})


def check_existing_dbcheck_result(raw, exit_code):
    _, terminal = validate_pass_events(raw, EXISTING_DBCHECK_TESTS, exit_code, True)
    save('dbcheck-summary.json', {'classification': 'PASS_SELECTED_EXISTING_DBCHECK_TESTS',
                                  'terminal': terminal, 'exit': exit_code,
                                  'top_level_tests': len(EXISTING_DBCHECK_TESTS),
                                  'subtests': sum('/' in name for name in terminal),
                                  'terminal_count_including_package': len(terminal),
                                  'race': 'not requested; no full-suite inference'})


def check_diagnostic_result(raw, request, exit_code):
    events, terminal = validate_pass_events(raw, DIAGNOSTIC_TESTS, exit_code, False)
    require(terminal == DIAGNOSTIC_EXPECTED_TERMINAL, 'exact diagnostic GREEN terminal map mismatch')
    for name, markers in request['diagnostic_required_output_markers'].items():
        for marker in markers:
            require(any(e.get('Test') == name and e.get('Action') == 'output' and
                        marker in e.get('Output', '') for e in events),
                    'required diagnostic setup/emission/gate evidence missing: ' + name + ': ' + marker)
    save('diagnostic-summary.json', {'classification': 'PASS_SELECTED_DIAGNOSTIC_REGRESSIONS',
                                    'terminal': terminal, 'exit': exit_code,
                                    'required_output_markers': request['diagnostic_required_output_markers'],
                                    'forbidden_output_markers': list(FORBIDDEN_MARKERS),
                                    'race': 'not requested; no full-suite inference'})


def check_existing_diagnostic_result(raw, exit_code):
    _, terminal = validate_pass_events(raw, EXISTING_DIAGNOSTIC_TESTS, exit_code, True)
    save('existing-diagnostic-summary.json', {'classification': 'PASS_SELECTED_EXISTING_DIAGNOSTIC_TESTS',
                                            'terminal': terminal, 'exit': exit_code,
                                            'top_level_tests': len(EXISTING_DIAGNOSTIC_TESTS),
                                            'subtests': sum('/' in name for name in terminal),
                                            'terminal_count_including_package': len(terminal),
                                            'race': 'not requested; no full-suite inference'})


def check_label_result(raw, exit_code, catalogue=False):
    selected = CATALOGUE_TESTS if catalogue else WEB_GUARD_TESTS
    package = CATALOGUE_PACKAGE if catalogue else WEB_PACKAGE
    _, terminal = validate_pass_events(raw, selected, exit_code, True, package)
    save('catalogue-summary.json' if catalogue else 'web-guard-summary.json',
         {'classification': 'PASS_SELECTED_CATALOGUE_TESTS' if catalogue else 'PASS_SELECTED_WEB_VALIDATION_GUARD',
          'package': package, 'terminal': terminal, 'exit': exit_code,
          'top_level_tests': len(selected),
          'subtests': sum('/' in name for name in terminal),
          'terminal_count_including_package': len(terminal),
          'race': 'not requested; no full-suite inference'})


def create_candidate(request, before):
    payloads = ((REPAIR, 'db_check.go', 'db_check_sha256'),
                (DIAG_REPAIR, 'diag_report.go', 'diag_report_sha256'),
                (DIAG_TARGET, 'diag_privacy_regression_test.go', 'diag_test_sha256'),
                (TARGET, 'snapshot_regression_test.go', 'test_sha256'),
                (LABEL_REPAIR, 'refusal.go', 'refusal_sha256'),
                (CATALOGUE_REPAIR, 'en.json', 'en_json_sha256'))
    preimages = {}
    for name, key in ((REPAIR, 'db_check_preimage_sha256'),
                      (DIAG_REPAIR, 'diag_report_preimage_sha256'),
                      (LABEL_REPAIR, 'refusal_preimage_sha256'),
                      (CATALOGUE_REPAIR, 'en_json_preimage_sha256')):
        path = SOURCE / name
        require(digest(path) == request[key], 'baseline preimage mismatch before write: ' + name)
        save_bytes('inputs/baseline-' + path.name, path.read_bytes())
        preimages[name] = digest(path)
    save('baseline-source-binding.json', {'head': HEAD, 'tree': TREE,
          'repair_preimages_sha256': preimages,
          'tests_absent': {name: not (SOURCE / name).exists() for name in TEST_PATHS},
          'tracked_paths': len(before), 'clean': True})
    # Only six allowlisted paths are written/staged, preserving every other owner.
    for name, filename, key in payloads:
        (SOURCE / name).write_bytes((INPUT / filename).read_bytes())
        require(digest(SOURCE / name) == request[key], 'verbatim candidate file mismatch: ' + name)
    require(git('status', '--porcelain=v1', '--untracked-files=all').splitlines() ==
            [' M ' + REPAIR, ' M ' + DIAG_REPAIR, ' M ' + CATALOGUE_REPAIR,
             ' M ' + LABEL_REPAIR, '?? ' + DIAG_TARGET, '?? ' + TARGET],
            'candidate source scope mismatch before staging')
    git('add', '--', *CANDIDATE_PATHS)
    require(git('diff', '--cached', '--name-status', HEAD).splitlines() ==
            ['M\t' + REPAIR, 'M\t' + DIAG_REPAIR, 'A\t' + DIAG_TARGET, 'A\t' + TARGET,
             'M\t' + CATALOGUE_REPAIR, 'M\t' + LABEL_REPAIR],
            'candidate staged path/status scope mismatch')
    require(git('write-tree') == request['candidate_tree'], 'candidate index tree pin mismatch')
    git('-c', 'user.name=Circula isolated qualification',
        '-c', 'user.email=circula-qualification@invalid',
        'commit', '-m', 'Runner-local isolated OPS217 label composition repair candidate')
    SNAPSHOT['candidate_head'] = git('rev-parse', 'HEAD')
    source_binding(request, True)
    candidate = source_manifest()
    require(len(before) == 2718 and len(candidate) == 2720,
            'exact baseline/candidate tracked path counts must be 2718/2720')
    require(set(candidate) == set(before) | set(TEST_PATHS), 'candidate tracked path set mismatch')
    require(all(candidate[name] == value for name, value in before.items() if name not in REPAIR_PATHS),
            'candidate changed an original tracked owner beyond four allowlisted production files')
    for name, filename, key in payloads:
        require(candidate[name]['git_mode'] == (before[name]['git_mode'] if name in REPAIR_PATHS else '100644') and
                candidate[name]['sha256'] == request[key], 'candidate production/test hash or mode mismatch: ' + name)
    SNAPSHOT['source'] = candidate
    save('candidate-before-manifest.json', candidate)
    save('candidate-commit.json', {'head': SNAPSHOT['candidate_head'], 'parent': HEAD,
          'tree': request['candidate_tree'], 'runner_local_only': True,
          'published': False, 'source_clean': True, 'buildvcs': True})
    return candidate


def main():
    # Copy evidence before admission. PREPARED requests launch zero child processes.
    required_inputs = REQUIRED_INPUTS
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
            'isolated request baseline HEAD/tree/prefix mismatch')
    require(request['repair_path'] == REPAIR and request['test_path'] == TARGET and
            request['diag_repair_path'] == DIAG_REPAIR and request['diag_test_path'] == DIAG_TARGET and
            request['refusal_path'] == LABEL_REPAIR and request['en_json_path'] == CATALOGUE_REPAIR and
            request['race'] is False, 'repair scope mismatch')
    for key in tuple(key for _, key in INPUT_PINS) + ('db_check_preimage_sha256', 'diag_report_preimage_sha256',
                                                   'refusal_preimage_sha256', 'en_json_preimage_sha256'):
        require(re.fullmatch('[0-9a-f]{64}', request[key]) is not None,
                'unresolved input/preimage pin: ' + key)
    require(re.fullmatch('[0-9a-f]{40}', request['candidate_tree']) is not None and
            request['candidate_tree'] != TREE, 'unresolved or unchanged candidate tree pin')
    require(set(inputs) == set(REQUIRED_INPUTS), 'exact nine receipt inputs required')
    for name, key in INPUT_PINS:
        require(inputs.get(name) == request[key], 'input hash mismatch: ' + name)
    require(request['selected_tests'] == list(SELECTED_TESTS) and
            request['expected_terminal'] == EXPECTED_TERMINAL and
            request['required_output_markers'] == REQUIRED_OUTPUT_MARKERS and
            request['forbidden_output_markers'] == list(FORBIDDEN_MARKERS),
            'exact missing-source snapshot GREEN/control scope mismatch')
    require(request['existing_dbcheck_tests'] == list(EXISTING_DBCHECK_TESTS) and
            request['existing_dbcheck_scope'] == EXISTING_DBCHECK_SCOPE,
            'existing db-check acceptance scope mismatch')
    require(request['diagnostic_tests'] == list(DIAGNOSTIC_TESTS) and
            request['diagnostic_expected_terminal'] == DIAGNOSTIC_EXPECTED_TERMINAL and
            request['diagnostic_required_output_markers'] == DIAGNOSTIC_REQUIRED_OUTPUT_MARKERS,
            'exact diagnostic regression GREEN/setup/emission/gate scope mismatch')
    require(request['existing_diagnostic_tests'] == list(EXISTING_DIAGNOSTIC_TESTS) and
            request['existing_diagnostic_scope'] == EXISTING_DIAGNOSTIC_SCOPE,
            'existing diagnostic acceptance scope mismatch')
    require(request['web_guard_tests'] == list(WEB_GUARD_TESTS) and
            request['web_guard_scope'] == WEB_GUARD_SCOPE and
            request['web_package'] == WEB_PACKAGE and
            request['catalogue_tests'] == list(CATALOGUE_TESTS) and
            request['catalogue_scope'] == CATALOGUE_SCOPE and
            request['catalogue_package'] == CATALOGUE_PACKAGE and
            request['test_fixture_scope'] == FIXTURE_SCOPE,
            'exact web guard/catalogue/fixture scope mismatch')
    require(request['actual_go_required'] == 'go1.26.12 linux/amd64' and
            request['cgo_enabled'] == '1', 'request runtime scope mismatch')
    require(SOURCE != INPUT and SOURCE not in INPUT.parents and INPUT not in SOURCE.parents,
            'source and receipt must be separate checkouts')
    require((SOURCE / '.git').is_dir(), 'explicit isolated source Git directory required')
    require(all(not (SOURCE / name).exists() for name in TEST_PATHS),
            'injected test already exists; existing owners untouched')
    current = capacity()
    save('admission.json', current)
    require(current['disk'] >= 1 << 30 and current['memory'] >= 7 << 29,
            'admission requires 1 GiB output disk and 3.5 GiB host MemAvailable; zero child launches')
    save('environment.json', {k: v for k, v in ENV.items() if k != 'HOME'})
    source_binding(request, False)
    before = source_manifest()
    require(len(before) == 2718, 'exact baseline must have 2718 tracked paths')
    SNAPSHOT['source'] = before
    SNAPSHOT['inputs'] = inputs
    save('baseline-before-manifest.json', before)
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
    require(run(str(sdk / 'bin/gofmt'), '-l',
                *(str(INPUT / name) for name in ('db_check.go', 'diag_report.go',
                   'snapshot_regression_test.go', 'diag_privacy_regression_test.go', 'refusal.go'))).strip() == '',
            'repair/test input is not gofmt clean')
    source_binding(request, False)
    require(source_manifest() == before, 'SDK binding changed baseline tracked source')
    candidate = create_candidate(request, before)
    run('go', 'mod', 'download')
    run('go', 'mod', 'verify')
    # Warm only the large SQLite dependency serially, before the p=2 selected test run.
    run('go', 'build', '-p=1', 'modernc.org/sqlite')
    source_binding(request, True)
    require(source_manifest() == candidate, 'dependency preparation changed candidate source')
    run_pattern = '^(' + '|'.join(request['selected_tests']) + ')$'
    raw = run('go', 'test', '-json', '-count=1', '-p=2', '-parallel=2',
              '-timeout=14m', '-run', run_pattern, './cmd/circula')
    check_test_result(raw, request, RECEIPTS[-1]['exit'])
    source_binding(request, True)
    require(source_manifest() == candidate, 'snapshot regressions changed candidate source')
    save('candidate-after-snapshot-manifest.json', source_manifest())
    dbcheck_pattern = '^(' + '|'.join(EXISTING_DBCHECK_TESTS) + ')$'
    raw = run('go', 'test', '-json', '-count=1', '-p=2', '-parallel=2',
              '-timeout=14m', '-run', dbcheck_pattern, './cmd/circula')
    check_existing_dbcheck_result(raw, RECEIPTS[-1]['exit'])
    source_binding(request, True)
    after = source_manifest()
    save('candidate-after-dbcheck-manifest.json', after)
    require(after == candidate, 'existing db-check tests changed candidate source')
    diagnostic_pattern = '^(' + '|'.join(DIAGNOSTIC_TESTS) + ')$'
    raw = run('go', 'test', '-json', '-count=1', '-p=2', '-parallel=2',
              '-timeout=14m', '-run', diagnostic_pattern, './cmd/circula')
    check_diagnostic_result(raw, request, RECEIPTS[-1]['exit'])
    source_binding(request, True)
    after = source_manifest()
    save('candidate-after-diagnostic-manifest.json', after)
    require(after == candidate, 'diagnostic regressions changed candidate source')
    existing_diagnostic_pattern = '^(' + '|'.join(EXISTING_DIAGNOSTIC_TESTS) + ')$'
    raw = run('go', 'test', '-json', '-count=1', '-p=2', '-parallel=2',
              '-timeout=14m', '-run', existing_diagnostic_pattern, './cmd/circula')
    check_existing_diagnostic_result(raw, RECEIPTS[-1]['exit'])
    source_binding(request, True)
    after = source_manifest()
    save('candidate-after-existing-diagnostic-manifest.json', after)
    require(after == candidate, 'existing diagnostic tests changed candidate source')
    raw = run('go', 'test', '-json', '-count=1', '-p=2', '-parallel=2',
              '-timeout=14m', '-run', '^TestValidationMessagesNameFieldAndFix$', './internal/web')
    check_label_result(raw, RECEIPTS[-1]['exit'])
    source_binding(request, True)
    after = source_manifest()
    save('candidate-after-web-guard-manifest.json', after)
    require(after == candidate, 'web guard changed candidate source or real service/domain scan inputs')
    raw = run('go', 'test', '-json', '-count=1', '-p=2', '-parallel=2',
              '-timeout=14m', '-run', '^(TestValidationMessages|TestEveryCatalogueEntryFormats)$',
              './internal/web/messages')
    check_label_result(raw, RECEIPTS[-1]['exit'], True)
    source_binding(request, True)
    after = source_manifest()
    save('candidate-after-manifest.json', after)
    require(after == candidate, 'catalogue tests changed candidate source')
    require(sum(record['command'][:2] == ('go', 'test') for record in RECEIPTS) == 6,
            'exactly six serialized selected test commands required')
    require(all((OUT / name).is_file() for name in ('normal-summary.json', 'dbcheck-summary.json',
                'diagnostic-summary.json', 'existing-diagnostic-summary.json',
                'web-guard-summary.json', 'catalogue-summary.json')),
            'all six acceptance summaries required')
    require(all(digest(Path(name)) == value for name, value in tools.items()), 'SDK changed')
    require({name: digest(INPUT / name) for name in inputs} == inputs, 'inputs changed')
    afterenv = json.loads(run('go', 'env', '-json', 'GOROOT', 'GOMOD', 'CGO_ENABLED',
                              'GOVERSION', 'GOTOOLCHAIN', 'GOOS', 'GOARCH', 'GOFLAGS'))
    require(afterenv == goenv, 'Go runtime/module binding changed')
    require(run('go', 'version').strip() == 'go version go1.26.12 linux/amd64', 'Go version changed')
    source_binding(request, True)
    final_source = source_manifest()
    save('candidate-final-manifest.json', final_source)
    require(final_source == candidate, 'final candidate source changed')
    require(all(digest(Path(name)) == value for name, value in tools.items()), 'final SDK changed')
    require({name: digest(INPUT / name) for name in inputs} == inputs, 'final inputs changed')
    save('tools-after.json', {'sdk': {str(path): digest(path) for path in tool_paths},
                              'goenv': afterenv, 'inputs': inputs})
    save('result.json', {'status': 'QUALIFIED_GREEN_OPS217_LABEL_COMPOSITION', 'baseline_head': HEAD, 'baseline_tree': TREE,
                         'candidate_head': SNAPSHOT['candidate_head'], 'candidate_tree': request['candidate_tree'],
                         'runner_local_only': True, 'published': False,
                         'commands': len(RECEIPTS), 'minimum': MINIMUM,
                         'seconds': time.monotonic() - START,
                         'packaged_application_started': False,
                         'test_fixtures_may_use_loopback': True, 'race_run': False})


try:
    main()
except BaseException as exc:
    save('result.json', {'status': 'BLOCKED_OR_UNEXPECTED_FAILURE', 'error': repr(exc),
                         'commands': len(RECEIPTS), 'minimum': MINIMUM,
                         'seconds': time.monotonic() - START,
                         'packaged_application_started': False,
                         'test_fixtures_may_use_loopback': True, 'race_run': False})
    raise
finally:
    # RAW streams are fsynced by run() before this receipt, including signal/timeout paths.
    save('receipts.json', RECEIPTS)
    # Even a compile/capacity/timeout/signal failure gets a direct after snapshot.
    # This launches no cleanup/diagnostic child and does not read any secret store.
    integrity = {}
    for group, expected in SNAPSHOT.items():
        if group == 'candidate_head':
            continue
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
