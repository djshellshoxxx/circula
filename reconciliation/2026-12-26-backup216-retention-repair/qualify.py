"""Isolated PR216 retention and lock normal/race and Windows crosscompile receipt. Never starts packaged Circula.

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

HEAD = '6e7c999b7c02ff4f3f85256b68235c8f923a921f'
TREE = '5ab754376332c0ca38c0925766450594730c73a0'
PREFIX = 'reconciliation/2026-12-26-backup216-retention-repair'
WORKFLOW_PATH = '.github/workflows/circula-backup216-retention-repair.yml'
PAYLOADS = (('cmd/circula/backup_verify.go', 'backup_verify.go', 'backup_verify_sha256'), ('cmd/circula/lock_unix.go', 'lock_unix.go', 'lock_unix_sha256'), ('cmd/circula/lock_windows.go', 'lock_windows.go', 'lock_windows_sha256'), ('cmd/circula/lock_other.go', 'lock_other.go', 'lock_other_sha256'), ('cmd/circula/backup_retention.go', 'backup_retention.go', 'backup_retention_sha256'), ('cmd/circula/serve.go', 'serve.go', 'serve_sha256'), ('cmd/circula/backup_retention_test.go', 'backup_retention_test.go', 'backup_retention_test_sha256'), ('cmd/circula/backup_test.go', 'backup_test.go', 'backup_test_sha256'), ('cmd/circula/backup_rollback_test.go', 'backup_rollback_test.go', 'backup_rollback_test_sha256'), ('cmd/circula/zz_backup216_safety_regression_test.go', 'backup_safety_regression_test.go', 'test_sha256'), ('cmd/circula/zz_retention_current_keeper_test.go', 'zz_retention_current_keeper_test.go', 'zz_retention_current_keeper_test_sha256'))
REPAIR_PATHS = tuple(path for path, _, _ in PAYLOADS[:9])
TEST_PATHS = tuple(path for path, _, _ in PAYLOADS[9:])
CANDIDATE_PATHS = tuple(path for path, _, _ in PAYLOADS)
REQUIRED_INPUTS = ('request.json', 'qualify.py', 'workflow.yml') + tuple(name for _, name, _ in PAYLOADS)
INPUT_PINS = (('qualify.py', 'controller_sha256'), ('workflow.yml', 'workflow_sha256')) + tuple((name, key) for _, name, key in PAYLOADS)
PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
EVIDENCE = 'backup216-retention-repair-evidence'
SELECTED_TESTS = ('TestBackupSafetyRetentionPreservesLastIntactArchive', 'TestBackupSafetyRetentionPrunesOlderWhenBothArchivesVerify', 'TestBackupSafetyProbeLockHeldReadOnly', 'TestBackupRetentionLegacyModeMatchesExisting', 'TestBackupRetentionTieredGFSMode', 'TestBackupRetentionPreRestoreDoesNotDisplaceRegularTiers', 'TestBackupRetentionLastHealthySafeguard', 'TestBackupRetentionRefusesSymlinks', 'TestBackupPruneCLIDryRunByDefaultApplyAndInterruptedRestoreGate', 'TestBackupRetentionScheduledJobUsesTieredPolicy', 'TestPruneKeepsDailyAndNewestPerMonth', 'TestBackupNamesPreserveSubsecondTimeAndLegacyRetention', 'TestPruneKeepsFutureDatedBackupsOutOfCounts', 'TestRollbackAnchorMonotonicSequenceAcrossSnapshots', 'TestLockRefusesSecondHolder', 'TestAcquireLockDoesNotFollowSymlink', 'TestRetentionCurrentKeeperRevalidatesAfterPlanning', 'TestRetentionCurrentKeeperRequiresConfiguredTrust', 'TestRetentionCurrentKeeperSignedEncryptedPositiveControl', 'TestRetentionCurrentKeeperRefusesDestructiveHardlinkAliases')
REQUIRED_SUBTESTS = ('TestBackupSafetyProbeLockHeldReadOnly/unlocked_preserves_bytes',
                     'TestBackupSafetyProbeLockHeldReadOnly/absent_does_not_create',
                     'TestBackupSafetyProbeLockHeldReadOnly/held_is_detected_and_remains_held')
FORBIDDEN_MARKERS = ('last intact archive did not survive retention',)
TEST_SCOPE = 'exact twenty retention and lock top-level tests normal and race; every actual subtest and package PASS; zero skip/fail; original three read-only probe subtests required; retention tests executed; full suite not executed'
WINDOWS_ENV = {'GOOS': 'windows', 'GOARCH': 'amd64', 'CGO_ENABLED': '0'}
FIXTURE_SCOPE = 'private synthetic SQL/data/key/lock/account/network fixtures, in-process CLI run/backupNow and loopback test fixtures permitted; no separate packaged binary/server, E2E/global setup, held activation or production state'
ORIGINAL_SAFETY_SHA256 = '485f8a0e0e815648cd4750a6519708cd5061a957b22fba3aa6d5bb5ee9e8f06e'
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


def run(*command, allowed=(0,), timeout=CHILD_TIMEOUT, env_overrides=None):
    """Write RAW directly to complete files; never pipe, truncate, or tail."""
    global ACTIVE
    require(0 < timeout <= CHILD_TIMEOUT, 'child timeout exceeds 900 seconds')
    require(env_overrides is None or env_overrides == WINDOWS_ENV, 'only exact reviewed Windows crosscompile environment override allowed')
    child_env = dict(ENV, **(env_overrides or {}))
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
            child = subprocess.Popen(command, cwd=SOURCE, env=child_env,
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
              'environment_overrides': env_overrides or {},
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


def check_retention_result(raw, exit_code, race):
    _, terminal = validate_pass_events(raw, SELECTED_TESTS, exit_code, True)
    require(all(terminal.get(name) == 'pass' for name in REQUIRED_SUBTESTS),
            'all three unchanged read-only lock regression subtests required PASS')
    save('race-summary.json' if race else 'normal-summary.json',
         {'classification': 'PASS_SELECTED_RETENTION_AND_LOCK_TESTS', 'terminal': terminal, 'exit': exit_code,
          'top_level_tests': len(SELECTED_TESTS), 'subtests': sum('/' in n for n in terminal),
          'terminal_count_including_package': len(terminal), 'race': race,
          'retention_tests_executed': True, 'full_suite_executed': False})


def observed_retention_run():
    """Failure receipts report actual run events, even when qualification failed."""
    lock_only = {'TestBackupSafetyProbeLockHeldReadOnly', 'TestLockRefusesSecondHolder',
                 'TestAcquireLockDoesNotFollowSymlink'}
    for receipt in RECEIPTS:
        if receipt['command'][:2] != ('go', 'test') or '-json' not in receipt['command']:
            continue
        for line in (OUT / receipt['stdout']['file']).read_text().splitlines():
            try:
                event = json.loads(line)
            except (ValueError, TypeError):
                continue
            root = event.get('Test', '').split('/', 1)[0]
            if event.get('Action') == 'run' and root in SELECTED_TESTS and root not in lock_only:
                return True
    return False


def create_candidate(request, before):
    payloads = PAYLOADS
    preimages = {}
    for name, filename, _ in PAYLOADS[:9]:
        key = filename.removesuffix('.go') + '_preimage_sha256'
        path = SOURCE / name
        require(digest(path) == request[key], 'baseline preimage mismatch before write: ' + name)
        save_bytes('inputs/baseline-' + path.name, path.read_bytes())
        preimages[name] = digest(path)
    save('baseline-source-binding.json', {'head': HEAD, 'tree': TREE,
          'repair_preimages_sha256': preimages,
          'tests_absent': {name: not (SOURCE / name).exists() for name in TEST_PATHS},
          'tracked_paths': len(before), 'clean': True})
    # Only eleven allowlisted paths are written/staged, preserving every other owner.
    for name, filename, key in payloads:
        (SOURCE / name).write_bytes((INPUT / filename).read_bytes())
        require(digest(SOURCE / name) == request[key], 'verbatim candidate file mismatch: ' + name)
    expected_unstaged = sorted([' M ' + name for name in REPAIR_PATHS] + ['?? ' + name for name in TEST_PATHS], key=lambda line: line[3:])
    require(git('status', '--porcelain=v1', '--untracked-files=all').splitlines() == expected_unstaged,
            'candidate source scope mismatch before staging')
    git('add', '--', *CANDIDATE_PATHS)
    expected_staged = sorted(['M\t' + name for name in REPAIR_PATHS] + ['A\t' + name for name in TEST_PATHS], key=lambda line: line[2:])
    require(git('diff', '--cached', '--name-status', HEAD).splitlines() == expected_staged,
            'candidate staged path/status scope mismatch')
    require(git('write-tree') == request['candidate_tree'], 'candidate index tree pin mismatch')
    git('-c', 'user.name=Circula isolated qualification',
        '-c', 'user.email=circula-qualification@invalid',
        'commit', '-m', 'Runner-local isolated PR216 retention repair candidate')
    SNAPSHOT['candidate_head'] = git('rev-parse', 'HEAD')
    source_binding(request, True)
    candidate = source_manifest()
    require(len(before) == 2703 and len(candidate) == 2705,
            'exact baseline/candidate tracked path counts must be 2703/2705')
    require(set(candidate) == set(before) | set(TEST_PATHS), 'candidate tracked path set mismatch')
    require(all(candidate[name] == value for name, value in before.items() if name not in REPAIR_PATHS),
            'candidate changed an original tracked owner beyond nine allowlisted production/fixture files')
    for name, filename, key in payloads:
        require(candidate[name]['git_mode'] == (before[name]['git_mode'] if name in REPAIR_PATHS else '100644') and
                candidate[name]['sha256'] == request[key], 'candidate production/test hash or mode mismatch: ' + name)
    SNAPSHOT['source'] = candidate
    save('candidate-before-manifest.json', candidate)
    save('candidate-commit.json', {'head': SNAPSHOT['candidate_head'], 'parent': HEAD,
          'tree': request['candidate_tree'], 'runner_local_only': True,
          'published': False, 'source_clean': True, 'buildvcs': True})
    return candidate


def input_sdk_binding():
    require(all(digest(Path(name)) == value for name, value in SNAPSHOT['tools'].items()), 'SDK changed at phase boundary')
    require({name: digest(INPUT / name) for name in SNAPSHOT['inputs']} == SNAPSHOT['inputs'], 'inputs changed at phase boundary')


def main():
    # Copy evidence before admission. PREPARED requests launch zero child processes.
    required_inputs = REQUIRED_INPUTS
    inputs = {}
    for name in required_inputs:
        path = INPUT / name
        if path.is_file() and not path.is_symlink():
            save_bytes('inputs/' + name, path.read_bytes())
            inputs[name] = digest(path)
    save('input-hashes.json', inputs)
    SNAPSHOT['inputs'] = inputs
    request = json.loads((INPUT / 'request.json').read_text())
    require(request['status'] == 'OPEN' and request['launch_authorized'] is True,
            'PREPARED_NOT_OPEN: no launch authorized')
    require(request['prefix'] == PREFIX and request['workflow_path'] == WORKFLOW_PATH and request['head'] == HEAD and request['tree'] == TREE,
            'isolated request baseline HEAD/tree/prefix mismatch')
    require(request['candidate_paths'] == list(CANDIDATE_PATHS) and request['race'] is True,
            'exact eleven-path normal/race repair scope mismatch')
    require(request['modified_paths'] == list(REPAIR_PATHS) and request['added_paths'] == list(TEST_PATHS) and
            request['baseline_tracked_files'] == 2703 and request['candidate_tracked_files'] == 2705,
            'exact nine modified/two added path and tracked count scope mismatch')
    require(request['test_sha256'] == ORIGINAL_SAFETY_SHA256, 'entire original safety regression file must remain verbatim')
    require(re.findall(r'^func (Test\w+)\(t \*testing\.T\)', (INPUT / 'zz_retention_current_keeper_test.go').read_text(), re.M) == list(SELECTED_TESTS[-4:]),
            'exact four current-keeper roots must match frozen selected roots')
    for key in tuple(key for _, key in INPUT_PINS) + tuple(filename.removesuffix('.go') + '_preimage_sha256' for _, filename, _ in PAYLOADS[:9]):
        require(re.fullmatch('[0-9a-f]{64}', request[key]) is not None, 'unresolved input/preimage pin: ' + key)
    require(re.fullmatch('[0-9a-f]{40}', request['candidate_tree']) is not None and request['candidate_tree'] != TREE,
            'unresolved or unchanged candidate tree pin')
    require(set(inputs) == set(REQUIRED_INPUTS), 'exact fourteen receipt inputs required')
    for name, key in INPUT_PINS:
        require(inputs.get(name) == request[key], 'input hash mismatch: ' + name)
    require(request['selected_tests'] == list(SELECTED_TESTS) and request['required_subtests'] == list(REQUIRED_SUBTESTS) and
            request['test_scope'] == TEST_SCOPE and request['forbidden_output_markers'] == list(FORBIDDEN_MARKERS),
            'exact selected normal/race retention and lock acceptance scope mismatch')
    require(request['windows_crosscompile_environment'] == WINDOWS_ENV and request['windows_native_execution'] is False,
            'Windows crosscompile-only scope mismatch')
    require(request['test_fixture_scope'] == FIXTURE_SCOPE, 'fixture boundary mismatch')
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
    require(len(before) == 2703, 'exact baseline must have 2703 tracked paths')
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
    formatting = run(str(sdk / 'bin/gofmt'), '-l', *(str(INPUT / name) for _, name, _ in PAYLOADS))
    require(RECEIPTS[-1]['stderr']['bytes'] == 0, 'gofmt listing stderr must be empty')
    if formatting.strip():
        # Read-only diagnostic preserves the exact formatter diff in complete RAW.
        # No formatter write option is used; the original nonempty -l still fails.
        run(str(sdk / 'bin/gofmt'), '-d', *(str(INPUT / name) for _, name, _ in PAYLOADS))
    require(formatting.strip() == '', 'repair/test input is not gofmt clean')
    source_binding(request, False)
    require(source_manifest() == before, 'SDK binding changed baseline tracked source')
    candidate = create_candidate(request, before)
    run('go', 'mod', 'download')
    run('go', 'mod', 'verify')
    # Warm only the large SQLite dependency serially, before the p=2 selected test run.
    run('go', 'build', '-p=1', 'modernc.org/sqlite')
    source_binding(request, True)
    require(source_manifest() == candidate, 'dependency preparation changed candidate source')
    input_sdk_binding()
    run_pattern = '^(' + '|'.join(SELECTED_TESTS) + ')$'
    for race in (False, True):
        args = ('go', 'test') + (('-race',) if race else ()) + ('-json', '-count=1', '-p=2', '-parallel=2', '-timeout=14m', '-run', run_pattern, './cmd/circula')
        raw = run(*args)
        check_retention_result(raw, RECEIPTS[-1]['exit'], race)
        source_binding(request, True)
        after = source_manifest()
        require(after == candidate, 'normal/race retention and lock tests changed candidate source')
        save('candidate-after-race-manifest.json' if race else 'candidate-after-normal-manifest.json', after)
        input_sdk_binding()
    targetenv = json.loads(run('go', 'env', '-json', 'GOOS', 'GOARCH', 'CGO_ENABLED', 'GOMOD', 'GOVERSION', 'GOFLAGS', env_overrides=WINDOWS_ENV))
    require(all(targetenv[k] == v for k, v in WINDOWS_ENV.items()) and targetenv['GOMOD'] == str(SOURCE / 'go.mod') and
            targetenv['GOVERSION'] == 'go1.26.12' and '-buildvcs=true' in targetenv['GOFLAGS'], 'Windows crosscompile target/runtime/stamping mismatch')
    targetpackage = json.loads(run('go', 'list', '-json', './cmd/circula', env_overrides=WINDOWS_ENV))
    require(targetpackage['ImportPath'] == PACKAGE and targetpackage['Dir'] == str(SOURCE / 'cmd/circula') and
            'lock_windows.go' in targetpackage['GoFiles'] and 'lock_unix.go' not in targetpackage['GoFiles'] and
            'lock_other.go' not in targetpackage['GoFiles'] and
            {'backup_verify.go', 'backup_retention.go', 'serve.go', 'lock_windows.go'} <= set(targetpackage['GoFiles']) and
            {'backup_retention_test.go', 'backup_test.go', 'backup_rollback_test.go', 'zz_backup216_safety_regression_test.go', 'zz_retention_current_keeper_test.go'} <= set(targetpackage['TestGoFiles']),
            'Windows selected source/fixture binding mismatch')
    binary = OUT / 'tmp' / 'backup216-retention-crosscompile.test.exe'
    require(not binary.exists(), 'crosscompile output already exists')
    raw = run('go', 'test', '-c', '-p=2', '-o', str(binary), './cmd/circula', env_overrides=WINDOWS_ENV)
    require(raw.strip() == '' and RECEIPTS[-1]['stderr']['bytes'] == 0 and binary.is_file() and not binary.is_symlink() and
            binary.stat().st_size > 2, 'Windows test binary compile did not produce expected output')
    with binary.open('rb') as stream:
        require(stream.read(2) == b'MZ', 'Windows test binary output lacks PE prefix')
    save('windows-crosscompile-summary.json', {'classification': 'CROSSCOMPILE_ONLY_NOT_NATIVE_WINDOWS',
         'environment': targetenv, 'source_files': targetpackage['GoFiles'], 'test_files': targetpackage['TestGoFiles'],
         'binary_bytes': binary.stat().st_size, 'binary_sha256': digest(binary), 'executed': False, 'archived': False})
    source_binding(request, True)
    after = source_manifest()
    require(after == candidate, 'crosscompile changed candidate source')
    save('candidate-after-crosscompile-manifest.json', after)
    input_sdk_binding()
    require(sum(record['command'][:2] == ('go', 'test') for record in RECEIPTS) == 3,
            'exactly two selected native tests and one crosscompile command required')
    require(all((OUT / name).is_file() for name in ('normal-summary.json', 'race-summary.json', 'windows-crosscompile-summary.json')),
            'all normal/race/crosscompile summaries required')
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
    save('result.json', {'status': 'QUALIFIED_SELECTED_LINUX_RETENTION_LOCK_AND_WINDOWS_CROSSCOMPILE', 'baseline_head': HEAD, 'baseline_tree': TREE,
                         'candidate_head': SNAPSHOT['candidate_head'], 'candidate_tree': request['candidate_tree'],
                         'runner_local_only': True, 'published': False,
                         'commands': len(RECEIPTS), 'minimum': MINIMUM,
                         'seconds': time.monotonic() - START,
                         'packaged_application_started': False,
                         'test_fixtures_may_use_loopback': True, 'race_requested': True,
                         'windows_native_executed': False, 'retention_tests_executed': True})


try:
    main()
except BaseException as exc:
    save('result.json', {'status': 'BLOCKED_OR_UNEXPECTED_FAILURE', 'error': repr(exc),
                         'commands': len(RECEIPTS), 'minimum': MINIMUM,
                         'seconds': time.monotonic() - START,
                         'packaged_application_started': False,
                         'test_fixtures_may_use_loopback': True, 'race_requested': True,
                         'windows_native_executed': False,
                         'retention_tests_executed': observed_retention_run(),
                         'retention_normal_passed': (OUT / 'normal-summary.json').is_file(),
                         'retention_race_passed': (OUT / 'race-summary.json').is_file()})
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
