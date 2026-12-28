"""Isolated PR216 native macOS retention and lock normal/race receipt. Never starts packaged Circula.

Preparation only until request.json is explicitly OPEN with all reviewed pins.
Only Python's standard library is required. No product process is launched before request/input and capacity admission checks succeed.
The bounded native vm_stat capacity query is an explicitly separate observation subprocess.
"""
import hashlib
import json
import os
import platform
from pathlib import Path
import re
import shutil
import signal
import subprocess
import sys
import time

HEAD = '6e7c999b7c02ff4f3f85256b68235c8f923a921f'
TREE = '5ab754376332c0ca38c0925766450594730c73a0'
CANDIDATE = '801bffd8d25ba35a7e30454c21bdae743f8e6476'
MAIN = '92e00eb4d805d62d62c84956b86c43b3b71a4350'
MESSAGE = 'Qualify isolated PR216 unknown-link repair macOS 20261226'
PREFIX = 'reconciliation/2026-12-26-backup216-unknown-links-macos/profile'
WORKFLOW_PATH = '.github/workflows/circula-backup216-unknown-links-macos.yml'
PAYLOADS = (('cmd/circula/backup_verify.go', 'backup_verify.go', 'backup_verify_sha256'), ('cmd/circula/lock_unix.go', 'lock_unix.go', 'lock_unix_sha256'), ('cmd/circula/lock_windows.go', 'lock_windows.go', 'lock_windows_sha256'), ('cmd/circula/lock_other.go', 'lock_other.go', 'lock_other_sha256'), ('cmd/circula/backup_retention.go', 'backup_retention.go', 'backup_retention_sha256'), ('cmd/circula/serve.go', 'serve.go', 'serve_sha256'), ('cmd/circula/backup_retention_test.go', 'backup_retention_test.go', 'backup_retention_test_sha256'), ('cmd/circula/backup_test.go', 'backup_test.go', 'backup_test_sha256'), ('cmd/circula/backup_rollback_test.go', 'backup_rollback_test.go', 'backup_rollback_test_sha256'), ('cmd/circula/backupcrypt.go', 'backupcrypt.go', 'backupcrypt_sha256'), ('cmd/circula/backup_path_hardening_test.go', 'backup_path_hardening_test.go', 'backup_path_hardening_test_sha256'), ('cmd/circula/zz_backup216_safety_regression_test.go', 'backup_safety_regression_test.go', 'test_sha256'), ('cmd/circula/zz_retention_current_keeper_test.go', 'zz_retention_current_keeper_test.go', 'zz_retention_current_keeper_test_sha256'), ('cmd/circula/zz_probe_windows_controls_test.go', 'zz_probe_windows_controls_test.go', 'zz_probe_windows_controls_test_sha256'), ('cmd/circula/zz_retention_remove_errors_test.go', 'zz_retention_remove_errors_test.go', 'zz_retention_remove_errors_test_sha256'), ('cmd/circula/fileident_link_other.go', 'fileident_link_other.go', 'fileident_link_other_sha256'), ('cmd/circula/fileident_link_windows.go', 'fileident_link_windows.go', 'fileident_link_windows_sha256'), ('cmd/circula/zz_singlelink_windows_test.go', 'zz_singlelink_windows_test.go', 'zz_singlelink_windows_test_sha256'), ('cmd/circula/zz_retention_windows_links_test.go', 'zz_retention_windows_links_test.go', 'zz_retention_windows_links_test_sha256'), ('cmd/circula/fileident_link_unknown.go', 'fileident_link_unknown.go', 'fileident_link_unknown_sha256'), ('cmd/circula/zz_singlelink_unknown_test.go', 'zz_singlelink_unknown_test.go', 'zz_singlelink_unknown_test_sha256'), ('cmd/circula/zz_singlelink_supported_test.go', 'zz_singlelink_supported_test.go', 'zz_singlelink_supported_test_sha256'))
REPAIR_PATHS = tuple(path for path, _, _ in PAYLOADS[:11])
TEST_PATHS = tuple(path for path, _, _ in PAYLOADS[11:])
CANDIDATE_PATHS = tuple(path for path, _, _ in PAYLOADS)
REQUIRED_INPUTS = ('request.json', 'qualify.py', 'workflow.yml', 'native_controls.py', 'candidate.json') + tuple(name for _, name, _ in PAYLOADS)
INPUT_PINS = (('qualify.py', 'controller_sha256'), ('workflow.yml', 'workflow_sha256'), ('native_controls.py', 'native_controls_sha256'), ('candidate.json', 'candidate_sha256')) + tuple((name, key) for _, name, key in PAYLOADS)
PACKAGE = 'github.com/djshellshoxxx/circula/cmd/circula'
EVIDENCE = 'backup216-unknown-links-macos-evidence'
SELECTED_TESTS = ('TestBackupSafetyRetentionPreservesLastIntactArchive', 'TestBackupSafetyRetentionPrunesOlderWhenBothArchivesVerify', 'TestBackupSafetyProbeLockHeldReadOnly', 'TestBackupRetentionLegacyModeMatchesExisting', 'TestBackupRetentionTieredGFSMode', 'TestBackupRetentionPreRestoreDoesNotDisplaceRegularTiers', 'TestBackupRetentionLastHealthySafeguard', 'TestBackupRetentionRefusesSymlinks', 'TestBackupPruneCLIDryRunByDefaultApplyAndInterruptedRestoreGate', 'TestBackupRetentionScheduledJobUsesTieredPolicy', 'TestPruneKeepsDailyAndNewestPerMonth', 'TestBackupNamesPreserveSubsecondTimeAndLegacyRetention', 'TestPruneKeepsFutureDatedBackupsOutOfCounts', 'TestRollbackAnchorMonotonicSequenceAcrossSnapshots', 'TestLockRefusesSecondHolder', 'TestAcquireLockDoesNotFollowSymlink', 'TestRetentionCurrentKeeperRevalidatesAfterPlanning', 'TestRetentionCurrentKeeperRequiresConfiguredTrust', 'TestRetentionCurrentKeeperSignedEncryptedPositiveControl', 'TestRetentionCurrentKeeperRefusesDestructiveHardlinkAliases', 'TestRetentionRemovalStopsAtEveryArtifactFailure', 'TestRetentionRemovalCompletedPrefixAndOrder', 'TestRetentionRemovalCheckedHelper', 'TestRetentionRemovalRejectsNonregularAndHardlinkOverwrite', 'TestRetentionRemovalFullPositiveControl', 'TestRetentionRemovalNestedReportedErrorPrivacy', 'TestZeroFileRefusesReplacedName')
REQUIRED_SUBTESTS = ('TestBackupSafetyProbeLockHeldReadOnly/absent_does_not_create', 'TestBackupSafetyProbeLockHeldReadOnly/held_is_detected_and_remains_held', 'TestBackupSafetyProbeLockHeldReadOnly/unlocked_preserves_bytes', 'TestPruneKeepsFutureDatedBackupsOutOfCounts/50_years_ahead,_default_counts', 'TestPruneKeepsFutureDatedBackupsOutOfCounts/an_hour_ahead_in_the_current_month', 'TestPruneKeepsFutureDatedBackupsOutOfCounts/backup_at_now_counts', 'TestPruneKeepsFutureDatedBackupsOutOfCounts/several_future-dated_files', 'TestRetentionCurrentKeeperRefusesDestructiveHardlinkAliases/payload_to_manifest', 'TestRetentionCurrentKeeperRefusesDestructiveHardlinkAliases/payload_to_payload', 'TestRetentionCurrentKeeperRefusesDestructiveHardlinkAliases/wal_to_payload', 'TestRetentionCurrentKeeperRefusesDestructiveHardlinkAliases/wal_to_valid_global_rollback_anchor', 'TestRetentionCurrentKeeperRequiresConfiguredTrust/legacy_helper_cannot_infer_signed_encrypted_context', 'TestRetentionCurrentKeeperRequiresConfiguredTrust/missing_decryption_key', 'TestRetentionCurrentKeeperRequiresConfiguredTrust/wrong_signing_key_even_with_synthetic_opt_in', 'TestRetentionCurrentKeeperRevalidatesAfterPlanning/cancelled_before_apply', 'TestRetentionCurrentKeeperRevalidatesAfterPlanning/global_rollback_anchor_tampered_after_plan', 'TestRetentionCurrentKeeperRevalidatesAfterPlanning/keeper_path_outside_backup_directory', 'TestRetentionCurrentKeeperRevalidatesAfterPlanning/matching_checksum_but_unrecoverable_sqlite', 'TestRetentionCurrentKeeperRevalidatesAfterPlanning/payload_changed_after_plan', 'TestRetentionRemovalStopsAtEveryArtifactFailure/plaintext', 'TestRetentionRemovalStopsAtEveryArtifactFailure/encrypted', 'TestRetentionRemovalStopsAtEveryArtifactFailure/plaintext/old.sqlite-wal', 'TestRetentionRemovalStopsAtEveryArtifactFailure/plaintext/old.sqlite-shm', 'TestRetentionRemovalStopsAtEveryArtifactFailure/plaintext/old.sqlite', 'TestRetentionRemovalStopsAtEveryArtifactFailure/plaintext/old.sqlite.manifest.json', 'TestRetentionRemovalStopsAtEveryArtifactFailure/plaintext/old.sqlite.anchor.json', 'TestRetentionRemovalStopsAtEveryArtifactFailure/encrypted/old.sqlite.db.enc', 'TestRetentionRemovalStopsAtEveryArtifactFailure/encrypted/old.sqlite.db.enc.manifest.json', 'TestRetentionRemovalStopsAtEveryArtifactFailure/encrypted/old.sqlite.db.enc.anchor.json', 'TestRetentionRemovalCheckedHelper/false', 'TestRetentionRemovalCheckedHelper/true')
FORBIDDEN_MARKERS = ('last intact archive did not survive retention',)
TEST_SCOPE = 'native macOS Intel exact twenty-seven roots and thirty-one subtests normal and race; every required identity and package PASS; zero skip/fail or exclusions; full suite not executed'
FIXTURE_SCOPE = 'private synthetic SQL/data/key/lock/account/network fixtures, in-process CLI run/backupNow and loopback test fixtures permitted; no separate packaged binary/server, E2E/global setup, held activation or production state'
ORIGINAL_SAFETY_SHA256 = '485f8a0e0e815648cd4750a6519708cd5061a957b22fba3aa6d5bb5ee9e8f06e'
ROOT_TIMEOUT = 1800
CHILD_TIMEOUT = 900
SOURCE = None
CONTROLLER = Path(__file__).resolve()
INPUT = CONTROLLER.parent
OUT = None
START = None
RECEIPTS = []
MINIMUM = {'disk': 1 << 63, 'memory': 1 << 63}
ACTIVE = None
SNAPSHOT = {}
ENV = {}
OUTPUT_BUDGET = 128 << 20
PHASE = 'not_initialized'


def initialize():
    global SOURCE, OUT, START, ENV
    require(sys.platform == 'darwin' and platform.machine() == 'x86_64',
            'native macOS Intel host required before initialization or child launch')
    os.umask(0o077)
    SOURCE = Path.cwd().resolve()
    OUT = Path(os.environ['RUNNER_TEMP']).resolve() / EVIDENCE
    OUT.mkdir(exist_ok=True)
    (OUT / 'tmp').mkdir(exist_ok=True)
    START = time.monotonic()
    ENV = {k: os.environ[k] for k in ('PATH', 'HOME', 'LANG') if k in os.environ}
    ENV.update(GOTOOLCHAIN='local', GOWORK='off', GOENV='off',
               GOFLAGS='-buildvcs=true -mod=readonly -p=2', GOMAXPROCS='2',
               GOMEMLIMIT='700MiB', CGO_ENABLED='1',
               GIT_DIR=str(SOURCE / '.git'), GIT_WORK_TREE=str(SOURCE),
               GIT_INDEX_FILE=str(SOURCE / '.git/index'),
               GIT_CONFIG_GLOBAL='/dev/null', GIT_CONFIG_NOSYSTEM='1', GIT_OPTIONAL_LOCKS='0',
               TMPDIR=str(OUT / 'tmp'), GOTMPDIR=str(OUT / 'tmp'),
               GOCACHE=str(OUT / 'cache'), GOMODCACHE=str(OUT / 'modules'))
    for signo in (signal.SIGTERM, signal.SIGINT):
        signal.signal(signo, interrupted)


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


def parse_vm_stat(raw):
    """Free+inactive page-count heuristic; not MemAvailable or immediate availability."""
    text = raw.decode('ascii', errors='strict')
    headers = re.findall(r'^Mach Virtual Memory Statistics: \(page size of ([1-9][0-9]*) bytes\)', text, re.M)
    require(len(headers) == 1, 'vm_stat page-size header absent/duplicated')
    counts = {}
    for label in ('Pages free', 'Pages inactive'):
        matches = re.findall(r'^' + label + r':\s+([0-9]+)\.\s*$', text, re.M)
        require(len(matches) == 1, 'vm_stat count absent/duplicated: ' + label)
        counts[label] = int(matches[0])
    page_size = int(headers[0])
    require(page_size in (4096, 16384), 'unsupported native page size')
    return {'memory': (counts['Pages free'] + counts['Pages inactive']) * page_size,
            'page_size': page_size, 'page_counts': counts,
            'memory_metric': 'free+inactive page-count heuristic; not MemAvailable, immediate availability, or reservation'}


def sample_capacity(output):
    require(sys.platform == 'darwin' and platform.machine() == 'x86_64', 'native macOS Intel capacity required')
    began = time.monotonic()
    error = None
    try:
        result = subprocess.run(('/usr/bin/vm_stat',), stdin=subprocess.DEVNULL,
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                env={'PATH': '/usr/bin:/bin', 'LANG': 'C', 'LC_ALL': 'C'},
                                timeout=2, check=False)
        observed_stdout, observed_stderr, exit_code = result.stdout, result.stderr, result.returncode
    except subprocess.TimeoutExpired as exc:
        observed_stdout, observed_stderr, exit_code = exc.stdout or b'', exc.stderr or b'', None
        error = repr(exc)
    except OSError as exc:
        observed_stdout, observed_stderr, exit_code = b'', b'', None
        error = repr(exc)
    # This small native observation is outside product-command session tracking.
    # Its timeout and post-capture size guard are cooperative, not hard output/RSS caps.
    record = {'command': ['/usr/bin/vm_stat'], 'exit': exit_code,
              'stdout': observed_stdout.decode('ascii', errors='backslashreplace'),
              'stderr': observed_stderr.decode('ascii', errors='backslashreplace'),
              'seconds': time.monotonic() - began, 'error': error}
    output.mkdir(exist_ok=True, parents=True)
    with (output / 'capacity-observations.jsonl').open('a', encoding='utf-8') as stream:
        stream.write(json.dumps(record, sort_keys=True) + '\n')
        stream.flush()
        os.fsync(stream.fileno())
    require(error is None and exit_code == 0 and not observed_stderr and len(observed_stdout) <= 65536,
            'native vm_stat query failed or exceeded post-capture size guard')
    return dict(parse_vm_stat(observed_stdout), disk=shutil.disk_usage(output).free)


def capacity():
    current = sample_capacity(OUT)
    for key in MINIMUM:
        MINIMUM[key] = min(MINIMUM[key], current[key])
    return current


def interrupted(signum, frame):
    raise KeyboardInterrupt('signal ' + str(signum))


def cleanup_process_group(child):
    """Reap before escalation; every permission/OS error remains a failure."""
    errors, journal = [], []

    def send(signo, stage):
        try:
            os.killpg(child.pid, signo)
        except ProcessLookupError:
            journal.append({'stage': stage, 'pid': child.pid, 'signal': signo, 'result': 'group_absent'})
            return True
        except OSError as exc:
            journal.append({'stage': stage, 'pid': child.pid, 'signal': signo, 'result': 'os_error', 'error': repr(exc), 'errno': exc.errno})
            errors.append(stage + ': ' + repr(exc))
            return False
        journal.append({'stage': stage, 'pid': child.pid, 'signal': signo, 'result': 'signal_delivered'})
        return False

    def reap(timeout, stage, grace=False):
        try:
            code = child.wait(timeout=timeout)
        except subprocess.TimeoutExpired as exc:
            journal.append({'stage': stage, 'pid': child.pid, 'result': 'still_running_at_grace_end' if grace else 'reap_timeout', 'timeout': timeout})
            if not grace:
                errors.append(stage + ': ' + repr(exc))
            return
        except OSError as exc:
            journal.append({'stage': stage, 'pid': child.pid, 'result': 'os_error', 'error': repr(exc), 'errno': exc.errno})
            errors.append(stage + ': ' + repr(exc))
            return
        journal.append({'stage': stage, 'pid': child.pid, 'result': 'direct_child_reaped', 'exit': code})

    def absent(stage):
        try:
            os.killpg(child.pid, 0)
        except ProcessLookupError:
            journal.append({'stage': stage, 'pid': child.pid, 'result': 'group_absent'})
            return True
        except OSError as exc:
            journal.append({'stage': stage, 'pid': child.pid, 'result': 'os_error', 'error': repr(exc), 'errno': exc.errno})
            errors.append(stage + ': ' + repr(exc))
            return False
        journal.append({'stage': stage, 'pid': child.pid, 'result': 'group_present'})
        return False

    def await_absence(timeout, stage):
        # Permit ordinary signal delivery/reaping to settle. Observation errors
        # remain fatal; this is not an EPERM retry or proof of the V1 cause.
        began = time.monotonic()
        until = began + timeout
        journal.append({'stage': stage + '_grace', 'pid': child.pid,
                        'result': 'bounded_group_drain_started', 'timeout': timeout,
                        'initial_settle_seconds': 0.05, 'poll_seconds': 0.05})
        time.sleep(min(0.05, timeout))
        while time.monotonic() < until:
            previous_errors = len(errors)
            if absent(stage):
                journal.append({'stage': stage + '_grace', 'pid': child.pid,
                                'result': 'group_drained', 'seconds': time.monotonic() - began})
                return True
            if len(errors) != previous_errors:
                journal.append({'stage': stage + '_grace', 'pid': child.pid,
                                'result': 'observation_error_fatal', 'seconds': time.monotonic() - began})
                return False
            remaining = until - time.monotonic()
            if remaining > 0:
                time.sleep(min(0.05, remaining))
        journal.append({'stage': stage + '_grace', 'pid': child.pid,
                        'result': 'group_drain_grace_expired', 'seconds': time.monotonic() - began})
        return False

    # Only the original process group is targeted; escaping descendants are not contained.
    send(signal.SIGTERM, 'send_sigterm')
    reap(0.5, 'reap_after_sigterm', grace=True)
    if await_absence(0.5, 'probe_after_reap'):
        journal.append({'stage': 'escalation_decision', 'pid': child.pid, 'result': 'skip_sigkill_group_demonstrably_absent'})
    else:
        journal.append({'stage': 'escalation_decision', 'pid': child.pid, 'result': 'sigkill_required_absence_not_proven'})
        send(signal.SIGKILL, 'send_sigkill')
    reap(5, 'final_reap')
    empty = await_absence(5, 'final_group_probe')
    if not empty:
        errors.append('process group not confirmed absent after bounded cleanup')
    return {'group_empty_confirmed': empty, 'cleanup_errors': errors, 'cleanup_journal': journal}


def run(*command, allowed=(0,), timeout=CHILD_TIMEOUT, env_overrides=None, control=None):
    """Write RAW directly to complete files; never pipe, truncate, or tail."""
    global ACTIVE
    require(0 < timeout <= CHILD_TIMEOUT, 'child timeout exceeds 900 seconds')
    require(allowed == (0,), 'product allowed-exit override forbidden')
    if control is not None:
        require(control in ('positive', 'descendant', 'deadline', 'output') and
                command == (sys.executable, '-I', str(INPUT / 'native_controls.py'), '--fixture', control, str(OUT / 'tmp/native-controls')),
                'only exact pinned native fixture command can use control acceptance')
    budget = 1024 if control == 'output' else OUTPUT_BUDGET
    expected_reason = {'deadline': 'deadline_abort', 'output': 'output_budget_abort'}.get(control)
    cleanup_errors = []
    cleanup_journal = []
    group_empty = None
    require(env_overrides is None, 'environment overrides forbidden')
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
                if stdout_path.stat().st_size + stderr_path.stat().st_size > budget:
                    reason = 'output_budget_abort'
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
                    cleanup = cleanup_process_group(child)
                    group_empty = cleanup['group_empty_confirmed']
                    cleanup_errors.extend(cleanup['cleanup_errors'])
                    cleanup_journal.extend(cleanup['cleanup_journal'])
                ACTIVE = None
                for stream in (stdout, stderr):
                    stream.flush()
                    os.fsync(stream.fileno())
            finally:
                for signo, handler in handlers.items():
                    signal.signal(signo, handler)
    if stdout_path.stat().st_size + stderr_path.stat().st_size > budget:
        reason = 'output_budget_abort'
    record = {'command': command, 'cwd': str(SOURCE),
              'exit': child.returncode if child is not None else None,
              'allowed_exits': allowed, 'error': error, 'reason': reason,
              'control': control, 'output_budget': budget,
              'group_empty_confirmed': group_empty, 'cleanup_errors': cleanup_errors, 'cleanup_journal': cleanup_journal,
              'ok': child is not None and child.returncode == 0 and error is None and reason is None and group_empty is True and not cleanup_errors,
              'accepted_expected_control': bool(expected_reason and reason == expected_reason and child is not None and child.returncode in (-signal.SIGTERM, -signal.SIGKILL) and error is None and group_empty is True and not cleanup_errors),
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
    require(record['ok'] if expected_reason is None else record['accepted_expected_control'],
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
    require(exit_code == 0 and RECEIPTS[-1]['stderr']['bytes'] == 0,
            'GREEN qualification requires exit 0 and empty stderr')
    events = [json.loads(line) for line in raw.splitlines() if line.strip()]
    require(events and all(isinstance(e, dict) and e.get('Package') == package for e in events),
            'missing or unexpected package JSON')
    required = set(selected) | set(REQUIRED_SUBTESTS)
    require(len(selected) == 27 and len(set(selected)) == 27 and len(REQUIRED_SUBTESTS) == 31 and
            len(required) == 58, 'exact unique27root31sub contract required')
    require(allow_subtests is True, 'native macOS exact subtest oracle required')
    started = set()
    ended = set()
    terminal = {}
    package_started = package_ended = False
    for i, event in enumerate(events):
        action, name = event.get('Action'), event.get('Test', '')
        require(not package_ended, 'event after package terminal')
        require(action in ('start', 'run', 'pause', 'cont', 'output', 'pass', 'fail', 'skip'),
                'unknown/build-failure action')
        require(not any(marker in event.get('Output', '') for marker in FORBIDDEN_MARKERS) and
                not event.get('Output', '').startswith(('panic:', 'fatal error:')), 'failure marker')
        if action == 'start':
            require(not name and not package_started and i == 0, 'package start order/duplicate')
            package_started = True
            continue
        require(package_started, 'event before package start')
        if name:
            require(name in required, 'unknown identity: ' + name)
            parent = name.rsplit('/', 1)[0] if '/' in name else ''
            if action == 'run':
                require(name not in started and name not in ended, 'duplicate/restarted identity')
                require(not parent or (parent in started and parent not in ended), 'child before/after parent')
                started.add(name)
            else:
                require(name in started and name not in ended, 'event before run/after terminal')
                if action in ('pass', 'fail', 'skip'):
                    require(action == 'pass', 'all selected test/subtest identities must PASS')
                    require(all(child in ended for child in required if child.startswith(name + '/')),
                            'parent terminal before required child terminals')
                    ended.add(name)
                    terminal[name] = action
                else:
                    require(action in ('output', 'pause', 'cont'), 'invalid test event')
        elif action in ('pass', 'fail', 'skip'):
            require(action == 'pass' and started == required and ended == required,
                    'early/missing/failing package terminal')
            terminal[''] = action
            package_ended = True
        else:
            require(action == 'output', 'invalid package event')
    require(package_started and package_ended and set(terminal) == required | {''},
            'missing exact58identities/package terminal')
    return events, terminal


def check_retention_result(raw, exit_code, race):
    _, terminal = validate_pass_events(raw, SELECTED_TESTS, exit_code, True)
    require(all(terminal.get(name) == 'pass' for name in REQUIRED_SUBTESTS),
            'all thirty-one required selected subtests required PASS')
    save('race-summary.json' if race else 'normal-summary.json',
         {'classification': 'PASS_SELECTED_NATIVE_MACOS_RETENTION_AND_LOCK_TESTS', 'terminal': terminal, 'exit': exit_code,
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
    for name, filename, _ in PAYLOADS[:11]:
        key = filename.removesuffix('.go') + '_preimage_sha256'
        path = SOURCE / name
        require(digest(path) == request[key], 'baseline preimage mismatch before write: ' + name)
        save_bytes('inputs/baseline-' + path.name, path.read_bytes())
        preimages[name] = digest(path)
    save('baseline-source-binding.json', {'head': HEAD, 'tree': TREE,
          'repair_preimages_sha256': preimages,
          'tests_absent': {name: not (SOURCE / name).exists() for name in TEST_PATHS},
          'tracked_paths': len(before), 'clean': True})
    # Only twenty-two allowlisted paths are written/staged, preserving every other owner.
    for name, filename, key in payloads:
        (SOURCE / name).write_bytes((INPUT / filename).read_bytes())
        require(digest(SOURCE / name) == request[key], 'verbatim candidate file mismatch: ' + name)
    expected_unstaged = sorted([' M ' + name for name in REPAIR_PATHS] + ['?? ' + name for name in TEST_PATHS], key=lambda line: line[3:])
    require(sorted(git('status', '--porcelain=v1', '--untracked-files=all').splitlines(), key=lambda line: line[3:]) == expected_unstaged,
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
    require(len(before) == 2703 and len(candidate) == 2714,
            'exact baseline/candidate tracked path counts must be 2703/2714')
    require(set(candidate) == set(before) | set(TEST_PATHS), 'candidate tracked path set mismatch')
    require(all(candidate[name] == value for name, value in before.items() if name not in REPAIR_PATHS),
            'candidate changed an original tracked owner beyond eleven allowlisted production/fixture files')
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


def workflow_admission(folder, output, actual_workflow):
    """Import-safe request/input admission; only bounded vm_stat is executed here."""
    require(sys.platform == 'darwin' and platform.machine() == 'x86_64', 'native macOS Intel required')
    os.umask(0o077)
    output.mkdir(mode=0o700, exist_ok=True, parents=True)
    archived = output / 'inputs'
    archived.mkdir(mode=0o700, exist_ok=True)
    hashes = {}
    for name in REQUIRED_INPUTS:
        source = folder / name
        require(source.is_file() and not source.is_symlink(), 'missing/nonregular input: ' + name)
        raw = source.read_bytes()
        (archived / name).write_bytes(raw)
        hashes[name] = hashlib.sha256(raw).hexdigest()
    request = json.loads((folder / 'request.json').read_text())
    require(request['status'] == 'OPEN' and request['launch_authorized'] is True, 'PREPARED_NOT_OPEN')
    require(request['prefix'] == PREFIX and request['workflow_path'] == WORKFLOW_PATH and
            request['head'] == HEAD and request['tree'] == TREE and
            request['candidate_tree'] == CANDIDATE and request['main_observed'] == MAIN and
            request['launch_message'] == MESSAGE, 'exact source/workflow candidate mismatch')
    expected_workflow = folder.parents[len(Path(PREFIX).parts) - 1] / WORKFLOW_PATH
    require(actual_workflow.resolve() == expected_workflow.resolve() and
            actual_workflow.is_file() and not actual_workflow.is_symlink() and
            digest(actual_workflow) == hashes['workflow.yml'], 'actual workflow differs from reviewed workflow')
    (archived / 'actual-workflow.yml').write_bytes(actual_workflow.read_bytes())
    for name, key in INPUT_PINS:
        require(hashes[name] == request[key], 'input SHA mismatch: ' + name)
    require(request['candidate_paths'] == list(CANDIDATE_PATHS) and request['modified_paths'] == list(REPAIR_PATHS) and
            request['added_paths'] == list(TEST_PATHS) and request['selected_tests'] == list(SELECTED_TESTS) and
            request['required_subtests'] == list(REQUIRED_SUBTESTS) and request['test_scope'] == TEST_SCOPE and
            request['test_fixture_scope'] == FIXTURE_SCOPE and request['actual_go_required'] == 'go1.26.12 darwin/amd64' and
            request['race'] is True and request['cgo_enabled'] == '1' and request['baseline_tracked_files'] == 2703 and
            request['candidate_tracked_files'] == 2714 and request['test_sha256'] == ORIGINAL_SAFETY_SHA256 and
            request['forbidden_output_markers'] == list(FORBIDDEN_MARKERS), 'exact native qualification scope mismatch')
    for _, filename, _ in PAYLOADS[:11]:
        require(re.fullmatch('[0-9a-f]{64}', request[filename.removesuffix('.go') + '_preimage_sha256']), 'invalid preimage pin')
    admission = sample_capacity(output)
    (output / 'workflow-admission.json').write_text(json.dumps(admission, indent=2) + '\n')
    (output / 'workflow-input-hashes.json').write_text(json.dumps(hashes, indent=2) + '\n')
    require(admission['disk'] >= 1 << 30 and admission['memory'] >= 7 << 29,
            'pre-SDK requires 1GiB disk and3.5GiB free+inactive page-count heuristic')


def native_go_execution():
    commands = 0
    starts = []
    for receipt in RECEIPTS:
        if receipt['command'][:2] != ('go', 'test'):
            continue
        commands += 1
        for line in (OUT / receipt['stdout']['file']).read_text().splitlines():
            try:
                event = json.loads(line)
            except (ValueError, TypeError):
                continue
            if event.get('Action') == 'run' and event.get('Test'):
                starts.append(event['Test'])
    return {'native_go_test_commands_attempted': commands,
            'native_go_test_events_started': bool(starts),
            'native_go_test_started_events': len(starts)}


def validate_go_list(targetpackage):
    gofiles = targetpackage.get('GoFiles', [])
    testfiles = targetpackage.get('TestGoFiles', [])
    ignored = targetpackage.get('IgnoredGoFiles', [])
    require(targetpackage.get('ImportPath') == PACKAGE and
            targetpackage.get('Dir') == str(SOURCE / 'cmd/circula') and
            len(gofiles) == len(set(gofiles)) and len(testfiles) == len(set(testfiles)) and
            {'lock_unix.go', 'backupcrypt.go', 'fileident_unix.go', 'fileident_link_other.go'} <= set(gofiles) and
            not {'lock_windows.go', 'lock_other.go', 'fileident_other.go', 'fileident_link_windows.go', 'fileident_link_unknown.go'} & set(gofiles) and
            {'lock_symlink_unix_test.go', 'backup_path_hardening_test.go',
             'backup_retention_test.go', 'backup_test.go', 'backup_rollback_test.go',
             'zz_backup216_safety_regression_test.go', 'zz_retention_current_keeper_test.go',
             'zz_retention_remove_errors_test.go', 'zz_singlelink_supported_test.go'} <= set(testfiles) and
            not {'zz_probe_windows_controls_test.go', 'zz_singlelink_windows_test.go', 'zz_retention_windows_links_test.go', 'zz_singlelink_unknown_test.go'} & set(testfiles) and
            {'lock_windows.go', 'lock_other.go', 'fileident_other.go', 'fileident_link_windows.go',
             'zz_probe_windows_controls_test.go', 'zz_singlelink_windows_test.go', 'zz_retention_windows_links_test.go', 'fileident_link_unknown.go', 'zz_singlelink_unknown_test.go'} <= set(ignored),
            'native macOS source/build-tag/test binding mismatch')


def compile_candidate(request, candidate):
    run('go', 'test', '-c', '-o', str(OUT / 'cache/qualified.test'), './cmd/circula')
    source_binding(request, True)
    require(source_manifest() == candidate, 'test compilation changed candidate source')
    input_sdk_binding()


def validate_test_command_accounting():
    commands = [record['command'] for record in RECEIPTS if record['command'][:2] == ('go', 'test')]
    require(len(commands) == 3 and
            sum('-json' in command and '-c' not in command and '-race' not in command for command in commands) == 1 and
            sum('-json' in command and '-c' not in command and '-race' in command for command in commands) == 1 and
            sum('-c' in command and '-json' not in command and '-race' not in command for command in commands) == 1,
            'exactly one native test compilation and two selected normal/race commands required')


def main():
    global PHASE
    PHASE = 'input_request_admission'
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
    require(request['prefix'] == PREFIX and request['workflow_path'] == WORKFLOW_PATH and request['head'] == HEAD and request['tree'] == TREE and
            request['candidate_tree'] == CANDIDATE and request['main_observed'] == MAIN and request['launch_message'] == MESSAGE,
            'isolated request baseline HEAD/tree/prefix mismatch')
    require(request['candidate_paths'] == list(CANDIDATE_PATHS) and request['race'] is True,
            'exact twenty-two-path normal/race repair scope mismatch')
    require(request['modified_paths'] == list(REPAIR_PATHS) and request['added_paths'] == list(TEST_PATHS) and
            request['baseline_tracked_files'] == 2703 and request['candidate_tracked_files'] == 2714,
            'exact eleven modified/eleven added path and tracked count scope mismatch')
    require(request['test_sha256'] == ORIGINAL_SAFETY_SHA256, 'entire original safety regression file must remain verbatim')
    require(re.findall(r'^func (Test\w+)\(t \*testing\.T\)', (INPUT / 'zz_retention_current_keeper_test.go').read_text(), re.M) == list(SELECTED_TESTS[16:20]),
            'exact four current-keeper roots must match frozen selected roots')
    require(re.findall(r'^func (Test\w+)\(t \*testing\.T\)', (INPUT / 'zz_retention_remove_errors_test.go').read_text(), re.M) == list(SELECTED_TESTS[20:26]), 'exact six removal-reporting roots required')
    for key in tuple(key for _, key in INPUT_PINS) + tuple(filename.removesuffix('.go') + '_preimage_sha256' for _, filename, _ in PAYLOADS[:11]):
        require(re.fullmatch('[0-9a-f]{64}', request[key]) is not None, 'unresolved input/preimage pin: ' + key)
    require(re.fullmatch('[0-9a-f]{40}', request['candidate_tree']) is not None and request['candidate_tree'] != TREE,
            'unresolved or unchanged candidate tree pin')
    require(set(inputs) == set(REQUIRED_INPUTS), 'exact twenty-seven receipt inputs required')
    for name, key in INPUT_PINS:
        require(inputs.get(name) == request[key], 'input hash mismatch: ' + name)
    require(request['selected_tests'] == list(SELECTED_TESTS) and request['required_subtests'] == list(REQUIRED_SUBTESTS) and
            request['test_scope'] == TEST_SCOPE and request['forbidden_output_markers'] == list(FORBIDDEN_MARKERS),
            'exact selected normal/race retention and lock acceptance scope mismatch')
    require(request['test_fixture_scope'] == FIXTURE_SCOPE, 'fixture boundary mismatch')
    require(request['actual_go_required'] == 'go1.26.12 darwin/amd64' and
            request['cgo_enabled'] == '1', 'request runtime scope mismatch')
    require(SOURCE != INPUT and SOURCE not in INPUT.parents and INPUT not in SOURCE.parents,
            'source and receipt must be separate checkouts')
    require((SOURCE / '.git').is_dir(), 'explicit isolated source Git directory required')
    require(all(not (SOURCE / name).exists() for name in TEST_PATHS),
            'injected test already exists; existing owners untouched')
    current = capacity()
    save('admission.json', current)
    require(current['disk'] >= 1 << 30 and current['memory'] >= 7 << 29,
            'admission requires 1 GiB output disk and 3.5 GiB free+inactive page-count heuristic; zero product/Go child launches; vm_stat observed')
    save('environment.json', {k: v for k, v in ENV.items() if k != 'HOME'})
    PHASE = 'native_process_group_controls'
    import importlib.util
    spec = importlib.util.spec_from_file_location('circula_macos_native_controls', INPUT / 'native_controls.py')
    controls = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(controls)
    controls.qualify(sys.modules[__name__])
    PHASE = 'baseline_source_binding'
    source_binding(request, False)
    before = source_manifest()
    require(len(before) == 2703, 'exact baseline must have 2703 tracked paths')
    SNAPSHOT['source'] = before
    SNAPSHOT['inputs'] = inputs
    save('baseline-before-manifest.json', before)
    PHASE = 'native_sdk_binding'
    require(run('go', 'version').strip() == 'go version go1.26.12 darwin/amd64', 'actual Go SDK mismatch')
    goenv = json.loads(run('go', 'env', '-json', 'GOROOT', 'GOMOD', 'CGO_ENABLED',
                           'GOVERSION', 'GOTOOLCHAIN', 'GOOS', 'GOARCH', 'GOFLAGS'))
    require(goenv['GOMOD'] == str(SOURCE / 'go.mod') and goenv['CGO_ENABLED'] == '1' and
            goenv['GOVERSION'] == 'go1.26.12' and goenv['GOTOOLCHAIN'] == 'local' and
            goenv['GOOS'] == 'darwin' and goenv['GOARCH'] == 'amd64' and
            '-buildvcs=true' in goenv['GOFLAGS'], 'GOMOD/runtime/CGO/stamping binding mismatch')
    sdk = Path(goenv['GOROOT']).resolve()
    require(Path(shutil.which('go', path=ENV['PATH'])).resolve() == sdk / 'bin/go',
            'PATH Go differs from hashed runtime')
    tool_paths = [sdk / 'bin' / name for name in ('go', 'gofmt')]
    tool_paths += [sdk / 'pkg/tool/darwin_amd64' / name for name in ('compile', 'link', 'asm', 'cgo')]
    tools = {str(path): digest(path) for path in tool_paths}
    SNAPSHOT['tools'] = tools
    save('tools-before.json', {'sdk': tools, 'goenv': goenv, 'python': sys.version,
                               'host_uname': dict(zip(('sysname', 'nodename', 'release', 'version', 'machine'), os.uname())),
                               'machine': platform.machine(),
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
    PHASE = 'candidate_creation'
    candidate = create_candidate(request, before)
    PHASE = 'dependencies_serial_sqlite'
    run('go', 'mod', 'download')
    run('go', 'mod', 'verify')
    # Warm only the large SQLite dependency serially, before the p=2 selected test run.
    run('go', 'build', '-p=1', 'modernc.org/sqlite')
    source_binding(request, True)
    require(source_manifest() == candidate, 'dependency preparation changed candidate source')
    input_sdk_binding()
    targetpackage = json.loads(run('go', 'list', '-json', './cmd/circula'))
    validate_go_list(targetpackage)
    save('native-go-list.json', targetpackage)
    PHASE = 'native_test_compilation'
    compile_candidate(request, candidate)
    run_pattern = '^(' + '|'.join(SELECTED_TESTS) + ')$'
    for race in (False, True):
        PHASE = 'selected_race' if race else 'selected_normal'
        args = ('go', 'test') + (('-race',) if race else ()) + ('-json', '-count=1', '-p=2', '-parallel=2', '-timeout=14m', '-run', run_pattern, './cmd/circula')
        raw = run(*args)
        check_retention_result(raw, RECEIPTS[-1]['exit'], race)
        source_binding(request, True)
        after = source_manifest()
        require(after == candidate, 'normal/race retention and lock tests changed candidate source')
        save('candidate-after-race-manifest.json' if race else 'candidate-after-normal-manifest.json', after)
        input_sdk_binding()
    PHASE = 'final_integrity'
    validate_test_command_accounting()
    require(all((OUT / name).is_file() for name in ('normal-summary.json', 'race-summary.json')),
            'both normal/race summaries required')
    require(all(digest(Path(name)) == value for name, value in tools.items()), 'SDK changed')
    require({name: digest(INPUT / name) for name in inputs} == inputs, 'inputs changed')
    afterenv = json.loads(run('go', 'env', '-json', 'GOROOT', 'GOMOD', 'CGO_ENABLED',
                              'GOVERSION', 'GOTOOLCHAIN', 'GOOS', 'GOARCH', 'GOFLAGS'))
    require(afterenv == goenv, 'Go runtime/module binding changed')
    require(run('go', 'version').strip() == 'go version go1.26.12 darwin/amd64', 'Go version changed')
    source_binding(request, True)
    final_source = source_manifest()
    save('candidate-final-manifest.json', final_source)
    require(final_source == candidate, 'final candidate source changed')
    require(all(digest(Path(name)) == value for name, value in tools.items()), 'final SDK changed')
    require({name: digest(INPUT / name) for name in inputs} == inputs, 'final inputs changed')
    save('tools-after.json', {'sdk': {str(path): digest(path) for path in tool_paths},
                              'goenv': afterenv, 'inputs': inputs})
    save('result.json', {'status': 'QUALIFIED_SELECTED_NATIVE_MACOS_CONFIRMED_LINK_CALLERS_NORMAL_RACE', 'baseline_head': HEAD, 'baseline_tree': TREE,
                         'candidate_head': SNAPSHOT['candidate_head'], 'candidate_tree': request['candidate_tree'],
                         'runner_local_only': True, 'published': False,
                         'commands': len(RECEIPTS), 'minimum': MINIMUM,
                         'seconds': time.monotonic() - START,
                         'packaged_application_started': False,
                         'test_fixtures_may_use_loopback': True, 'race_requested': True,
                         'native_controller_executed': True, **native_go_execution(), 'retention_tests_executed': True})



def execute():
    initialize()
    try:
        main()
    except BaseException as exc:
        save('result.json', {'status': 'BLOCKED_OR_UNEXPECTED_FAILURE', 'error': repr(exc), 'phase': PHASE,
                             'native_controller_executed': True, **native_go_execution(),
                             'commands': len(RECEIPTS), 'minimum': MINIMUM,
                             'seconds': time.monotonic() - START,
                             'packaged_application_started': False,
                             'test_fixtures_may_use_loopback': True, 'race_requested': True,
                             'native_macos_selected_tests_started': observed_retention_run(),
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
        evidence_paths = list(OUT.glob('*.json')) + list(OUT.glob('*.jsonl')) + list(OUT.glob('*.stdout')) + list(OUT.glob('*.stderr'))
        evidence_paths += list((OUT / 'inputs').rglob('*')) if (OUT / 'inputs').is_dir() else []
        files = {str(path.relative_to(OUT)): {'bytes': path.stat().st_size, 'sha256': digest(path)}
                 for path in evidence_paths if path.is_file() and path.name != 'evidence-manifest.json'}
        save('evidence-manifest.json', files)


if __name__ == '__main__':
    execute()
