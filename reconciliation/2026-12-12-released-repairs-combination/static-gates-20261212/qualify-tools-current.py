"""Root-only serial source-pinned tool gates. Review this file and pin its SHA before running.

All child output is private. The real Git index is never changed. No source fix,
runtime Go test, installer, network probe, commit, ref or application activation.
"""
from pathlib import Path
import ast
import hashlib
import json
import os
import re
import shutil
import signal
import stat
import subprocess
import sys
import time

WORK = Path('/workspace/scratch/95ea9c3691cf')
ROOT = WORK / 'combined-static-gates-20261212'
CO = ROOT / 'checkout'
ORIGINAL = WORK / 'released-combination-20261212/checkout'
SDK = WORK / 'oracle-native-20261211/sdk/go'
GO = SDK / 'bin/go'
GOFMT = SDK / 'bin/gofmt'
SDKMETA = WORK / 'econ-repair-20261212/sdk-bindings.json'
SDKMETAHASH = '068dbda81d289f44636bffd05acb7282926892b4216a8f39e837556ae8b5b74a'
BASE = '29a2a2714bf426e642245fa445b905baaa4a36a9'
TREE = '6e67e8223d61a599d4d3a39b0bc610bf635d5d3c'


def require(condition, label):
    if not condition:
        raise RuntimeError(label)


def sha(data):
    return hashlib.sha256(data).hexdigest()


require(__debug__, 'Python optimization is not permitted')
require(len(sys.argv) == 5, 'four reviewed SHA256 arguments required')
SELF = Path(__file__).resolve()
PINS = dict(zip((SELF, ROOT / 'tool-current-transport-bindings.json', ROOT / 'source-map.json', ROOT / 'paths.json'), sys.argv[1:]))
for path, digest in PINS.items():
    require(not path.is_symlink() and sha(path.read_bytes()) == digest, 'controller/input pin mismatch')
bindings = json.loads((ROOT / 'tool-current-transport-bindings.json').read_bytes())
source_map = json.loads((ROOT / 'source-map.json').read_bytes())
released = json.loads((ROOT / 'paths.json').read_bytes())
require(bindings['claim'] == 'CORE-combined-static-gates-20261212', 'claim mismatch')
require(bindings['claim_base'] == '9db3ad0b2bb8c6c33199f42b5137571c8cbe9f13', 'claim base mismatch')
require(bindings['baseline'] == BASE and bindings['exact_tree'] == TREE, 'source identity mismatch')
require(bindings['source_map_sha256'] == PINS[ROOT / 'source-map.json'], 'map binding mismatch')
require(bindings['paths_sha256'] == PINS[ROOT / 'paths.json'], 'path binding mismatch')
require(len(source_map) == bindings['source_count'] == 2278, 'source count mismatch')
require(len(released) == len(set(released)) == bindings['released_count'] == 13, 'released count mismatch')
require({p: source_map[p] for p in released} == bindings['released_13'], 'released mapping mismatch')
require(bindings['phase'] == 'current-configured-transport', 'phase mismatch')
require(bindings['controlled_goflags'] == '-buildvcs=true -mod=readonly -p=1', 'controlled GOFLAGS mismatch')
require(bindings['tool_timeout_seconds'] == 600 and bindings['aggregate_timeout_seconds'] == 1800, 'deadline binding mismatch')
require(bindings['minimum_free_bytes'] == 3 * 1024**3, 'disk floor binding mismatch')
require(bindings['source_policies'] == {p: source_map[p]['sha256'] for p in ('.github/workflows/ci.yml', '.golangci.yml', '.gitleaks.toml', '.github/vuln-waivers.json', 'scripts/check_govulncheck.py', 'scripts/check_gitleaks_config.py')}, 'source policy pin mismatch')
require(bindings['sdk_manifest_sha256'] == SDKMETAHASH, 'SDK metadata binding mismatch')
ORIGINAL_RECORD = WORK / 'released-combination-20261212/source-bindings.json'
ORIGINAL_FINAL = WORK / 'released-combination-20261212/native/final-source-bindings.json'
require(sha(ORIGINAL_RECORD.read_bytes()) == bindings['original_record_sha256'], 'original Git record pin mismatch')
require(sha(ORIGINAL_FINAL.read_bytes()) == bindings['original_final_sha256'], 'original final map pin mismatch')
require(json.loads(ORIGINAL_RECORD.read_bytes())['git'] == bindings['original_git'], 'original recorded Git metadata mismatch')
require(json.loads(ORIGINAL_FINAL.read_bytes())['source'] == {p: v['sha256'] for p, v in source_map.items()}, 'original final source record mismatch')
require(sha(SDKMETA.read_bytes()) == SDKMETAHASH, 'SDK manifest pin mismatch')
sdkmeta = json.loads(SDKMETA.read_bytes())
require(sdkmeta['archive_sha256'] == '625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f', 'SDK archive mismatch')
require(sdkmeta['files']['bin/go'] == '1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f', 'Go executable mismatch')
require(sdkmeta['files']['bin/gofmt'] == '8623d5c91696df8aa3d3ca55916ae7605e80ca41659c6d1a69aeaaabf53c8457', 'gofmt executable mismatch')

os.umask(0o077)
out = ROOT / 'tool-native-current-transport'
out.mkdir(mode=0o700, exist_ok=False)
tmp = out / 'tmp'
tmp.mkdir(mode=0o700)
objects = tmp / 'objects'
objects.mkdir(mode=0o700)
index = tmp / 'source.index'
started = time.monotonic()
deadline = started + 1800
receipts = []
gates = []
index_ready = False


def write_raw(path, data):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, 'wb') as stream:
        stream.write(data)


def dump(name, value):
    path = out / name
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, 'wb') as stream:
        stream.write((json.dumps(value, sort_keys=True, indent=2) + '\n').encode())


# Read only the explicit build allowlist. Values never enter receipts or prints.
private = json.loads((WORK / 'oracle-native-20261211/environment.json').read_bytes())
allowed = ('HOME', 'PATH', 'LANG', 'CC', 'GOCACHE', 'GOMODCACHE', 'GOPATH', 'GOPROXY', 'GOSUMDB',
           'HTTP_PROXY', 'HTTPS_PROXY', 'ALL_PROXY', 'NO_PROXY', 'http_proxy', 'https_proxy', 'all_proxy', 'no_proxy')
transport_keys = ('HTTP_PROXY', 'HTTPS_PROXY', 'ALL_PROXY', 'NO_PROXY', 'http_proxy', 'https_proxy', 'all_proxy', 'no_proxy')
# Saved transport is used solely for boolean change detection, never as a fallback.
env = {key: private[key] for key in allowed if key in private and key not in transport_keys}
current_transport = {key: os.environ[key] for key in transport_keys if key in os.environ}
transport_observations = {key: {'saved_present': key in private, 'current_present': key in current_transport,
                              'differs_from_saved': key in current_transport and current_transport[key] != private.get(key)}
                          for key in transport_keys}
transport_valid = all(key in current_transport and bool(current_transport[key]) and
                      transport_observations[key]['differs_from_saved'] for key in ('HTTP_PROXY', 'HTTPS_PROXY'))
transport_valid = transport_valid and all(key not in current_transport or
                                         (bool(current_transport[key]) and transport_observations[key]['differs_from_saved'])
                                         for key in ('http_proxy', 'https_proxy'))
env.update(current_transport)
del current_transport
del private
require(env.get('GOSUMDB') == 'sum.golang.org', 'GOSUMDB binding mismatch')
require('PATH' in env and all(k in env for k in ('GOCACHE', 'GOMODCACHE', 'GOPATH')), 'build cache environment incomplete')
env['PATH'] = str(SDK / 'bin') + os.pathsep + env['PATH']
env.update(GOROOT=str(SDK), TMPDIR=str(tmp), GIT_DIR=str(CO / '.git'), GIT_WORK_TREE=str(CO),
           GIT_INDEX_FILE=str(index), GIT_OBJECT_DIRECTORY=str(objects),
           GIT_ALTERNATE_OBJECT_DIRECTORIES=str(CO / '.git/objects'), GIT_CONFIG_GLOBAL='/dev/null',
           GIT_CONFIG_NOSYSTEM='1', GIT_OPTIONAL_LOCKS='0', GOWORK='off', GOENV='off', GOFLAGS='-buildvcs=true -mod=readonly -p=1',
           GOTOOLCHAIN='local', CGO_ENABLED='1', GOMAXPROCS='2', GOMEMLIMIT='1GiB', GOGC='50',
           PYTHONDONTWRITEBYTECODE='1')
require(not any(k.upper().startswith('CIRCULA_') for k in env), 'application environment not permitted')


def absent(pgid):
    try:
        os.killpg(pgid, 0)
        return False
    except ProcessLookupError:
        return True


def run(name, args, input_data=None, limit=600):
    remaining = deadline - time.monotonic()
    require(remaining > 0, 'overall deadline reached')
    begin = time.monotonic()
    begin_utc = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())
    proc = subprocess.Popen([str(a) for a in args], cwd=CO, env=env,
                            stdin=subprocess.PIPE if input_data is not None else subprocess.DEVNULL,
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE, start_new_session=True)
    timed_out = killed = False
    try:
        so, se = proc.communicate(input=input_data, timeout=min(limit, remaining))
    except subprocess.TimeoutExpired:
        timed_out = killed = True
        try:
            os.killpg(proc.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        try:
            so, se = proc.communicate(timeout=5)
        except subprocess.TimeoutExpired as exc:
            so, se = exc.output or b'', exc.stderr or b''
            # Preserve already captured data before rejecting failed cleanup.
            proc.stdout.close()
            proc.stderr.close()
    if not absent(proc.pid):
        killed = True
        try:
            os.killpg(proc.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        end_cleanup = time.monotonic() + 2
        while not absent(proc.pid) and time.monotonic() < end_cleanup:
            time.sleep(.05)
    write_raw(out / (name + '.stdout'), so)
    write_raw(out / (name + '.stderr'), se)
    rec = {'name': name, 'argv': [str(a) for a in args], 'exit': proc.returncode,
           'stdout_bytes': len(so), 'stderr_bytes': len(se), 'stdout_sha256': sha(so), 'stderr_sha256': sha(se),
           'seconds': round(time.monotonic() - begin, 3), 'started_utc': begin_utc, 'ended_utc': time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()), 'timed_out': timed_out,
           'group_cleanup_kill': killed, 'owned_group_absent_current_namespace': absent(proc.pid)}
    receipts.append(rec)
    dump('receipts.json', receipts)
    print(json.dumps({'phase': name, 'exit': proc.returncode, 'seconds': rec['seconds'], 'timed_out': timed_out}), flush=True)
    require(rec['owned_group_absent_current_namespace'], 'owned process group cleanup failed')
    return proc.returncode, so, se, timed_out


def git(name, *args, input_data=None):
    rc, so, se, expired = run('git-' + name, ['git', *args], input_data, limit=30)
    require(rc == 0 and not se and not expired, 'bounded Git operation failed')
    return so


def source_guard(root):
    require(root.is_dir() and not root.is_symlink(), 'source root mismatch')
    actual = {}
    for path in root.rglob('*'):
        rel = path.relative_to(root)
        if '.git' in rel.parts:
            continue
        require(not path.is_symlink(), 'source symlink not permitted')
        if path.is_file():
            data = path.read_bytes()
            mode = '100755' if path.stat().st_mode & stat.S_IXUSR else '100644'
            actual[str(rel)] = {'mode': mode, 'git_blob': hashlib.sha1(b'blob ' + str(len(data)).encode() + b'\0' + data).hexdigest(),
                                'sha256': sha(data), 'bytes': len(data)}
    require(actual == source_map, 'exact composed source map drift')
    return {'file_count': len(actual), 'source_map_sha256': PINS[ROOT / 'source-map.json']}


def gitmeta(root):
    require((root / '.git').is_dir() and not (root / '.git').is_symlink(), 'actual Git directory mismatch')
    result = {}
    for rel in ('HEAD', 'index', 'config'):
        path = root / '.git' / rel
        require(not path.is_symlink(), 'Git metadata symlink not permitted')
        result[rel] = sha(path.read_bytes())
    return result


def guard():
    for path, digest in PINS.items():
        require(not path.is_symlink() and sha(path.read_bytes()) == digest, 'reviewed input drift')
    require(sha(ORIGINAL_RECORD.read_bytes()) == bindings['original_record_sha256'], 'original Git record drift')
    require(sha(ORIGINAL_FINAL.read_bytes()) == bindings['original_final_sha256'], 'original final source record drift')
    require(gitmeta(CO) == bindings['new_git'], 'actual checkout Git metadata drift')
    require(gitmeta(ORIGINAL) == bindings['original_git'], 'original checkout Git metadata drift')
    for name, digest in bindings['phase1_records'].items():
        require(sha((ROOT / 'native' / name).read_bytes()) == digest, 'phase1 static receipt drift')
    for rel, digest in bindings['prior_tool_attempt_records'].items():
        require(sha((WORK / rel).read_bytes()) == digest, 'preserved prior tool attempt drift')
    return {'new_source': source_guard(CO), 'original_source': source_guard(ORIGINAL),
            'new_git': gitmeta(CO), 'original_git': gitmeta(ORIGINAL)}


def sdk_guard():
    require(sha(SDKMETA.read_bytes()) == SDKMETAHASH, 'SDK manifest drift')
    require(len(sdkmeta['files']) == sdkmeta['verified_files'] == 15066, 'SDK inventory count mismatch')
    actual = set()
    for path in SDK.rglob('*'):
        require(not path.is_symlink(), 'SDK symlink not permitted')
        if path.is_file():
            rel = str(path.relative_to(SDK))
            actual.add(rel)
            require(rel in sdkmeta['files'] and sha(path.read_bytes()) == sdkmeta['files'][rel], 'SDK file drift')
    require(actual == set(sdkmeta['files']), 'SDK file set drift')
    return {'verified_files': len(actual), 'manifest_sha256': SDKMETAHASH,
            'go_sha256': sdkmeta['files']['bin/go'], 'gofmt_sha256': sdkmeta['files']['bin/gofmt']}


TOOL_SPECS = [
    ('govulncheck-gate', ['python3', 'scripts/check_govulncheck.py']),
    ('gitleaks-exception-controls', ['python3', 'scripts/check_gitleaks_config.py', '--', 'go', 'run',
                                    'github.com/zricethezav/gitleaks/v8@v8.28.0']),
    ('gitleaks-whole-source', [str(GO), 'run', '-buildvcs=true', '-mod=readonly', '-p=1',
                             'github.com/zricethezav/gitleaks/v8@v8.28.0', 'dir', '.', '--no-banner', '--redact', '--verbose']),
    ('golangci-lint-whole-project', [str(GO), 'run', '-buildvcs=true', '-mod=readonly', '-p=1',
                                   'github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0', 'run', '--timeout=5m']),
]
gates = [{'name': name, 'status': 'not_run', 'reason': 'not reached'} for name, args in TOOL_SPECS]
EXCEPTION_CONTROL_LINES = [
    'PASS original encoded documents before exceptions: 8 findings',
    'PASS original documents after exceptions: 0 findings',
    'PASS decoded documents before exceptions: 18 findings',
    'PASS decoded documents after exceptions: 0 findings',
    'PASS synthetic replacements in original contexts: 18 findings',
    'PASS extended values are not excepted: 18 findings',
    'PASS prefixed-paths: 18 findings',
    'PASS suffixed-paths: 18 findings',
    'PASS same-line generic and provider controls: 12 findings',
    'PASS exceptions affect only their target rule: 6 findings',
    'PASS: all ten real-scanner checks; original repository documents were not modified.',
]


def free_disk_guard(name):
    records = []
    # All source, SDK, output and reused caches must have sufficient capacity.
    # Do not archive private cache paths or other private environment values.
    for label, path in [('output', out), ('checkout', CO), ('SDK', SDK),
                        ('build_cache', Path(env['GOCACHE'])), ('module_cache', Path(env['GOMODCACHE']))]:
        target = path
        while not target.exists() and target != target.parent:
            target = target.parent
        free = shutil.disk_usage(target).free
        records.append({'location_class': label, 'free_bytes': free, 'minimum_bytes': bindings['minimum_free_bytes'],
                        'sufficient': free >= bindings['minimum_free_bytes']})
    dump(name + '-disk.json', records)
    require(all(record['sufficient'] for record in records), 'free disk below 3GiB floor')


def tool_gate(number, name, args):
    guard()
    free_disk_guard(name)
    # Keep a short margin for postchecks and owned temporary cleanup.
    require(deadline - time.monotonic() > 10, 'aggregate deadline margin reached')
    rc, so, se, expired = run(name, args, limit=min(600, deadline - time.monotonic() - 10))
    passed = rc == 0 and not expired
    if name == 'govulncheck-gate':
        passed = passed and bool(re.fullmatch(rb'govulncheck gate: [0-9]+ called, [0-9]+ not called, [0-9]+ waiver\(s\): PASS',
                                              so.splitlines()[-1] if so.splitlines() else b''))
        passed = passed and not any(line.startswith(b'FAIL:') for line in so.splitlines())
    elif name == 'gitleaks-exception-controls':
        passed = passed and so.decode(errors='replace').splitlines() == EXCEPTION_CONTROL_LINES and not se
    gates[number] = {'name': name, 'status': 'pass' if passed else ('timeout' if expired else 'fail'),
                     'receipt': name, 'policy': 'source-pinned tool command exit zero and wrapper success outcome where applicable'}
    dump('gate-results.json', gates)
    guard()
    if not passed:
        for later in range(number + 1, len(gates)):
            gates[later]['reason'] = 'stopped after first failed or timed-out tool; no retry'
        dump('gate-results.json', gates)
        raise RuntimeError('tool gate failed; remaining tool gates not run')


status = 'failed'
failure = None
cleanup_ok = False
try:
    dump('transport-configuration-check.json', {'keys': transport_observations,
                                               'source': 'current process configured transport only',
                                               'saved_transport_used_for_execution': False,
                                               'changed_configured_transport_required': True,
                                               'direct_network_fallback': False, 'one_fresh_attempt_only': True})
    require(transport_valid, 'current HTTP/HTTPS configured transport not changed')
    dump('gate-results.json', gates)
    dump('pre-source-git.json', guard())
    dump('pre-sdk.json', sdk_guard())
    phase1 = json.loads((ROOT / 'native/result.json').read_bytes())
    require(phase1['status'] == 'completed_static_gates' and len(phase1['static_gates']) == 6 and
            all(item['status'] == 'pass' for item in phase1['static_gates']) and
            not phase1['post_guard_errors'] and phase1['temporary_index_objects_removed'], 'phase1 static qualification invalid')
    require(git('head', 'rev-parse', 'HEAD').decode().strip() == BASE, 'actual HEAD mismatch')
    git('read-tree', 'read-tree', BASE)
    for i, rel in enumerate(released):
        blob = git('hash-released-%02d' % i, 'hash-object', '-w', '--stdin', input_data=(CO / rel).read_bytes()).decode().strip()
        require(blob == source_map[rel]['git_blob'], 'released Git blob mismatch')
    index_info = ''.join('%s %s\t%s\n' % (source_map[p]['mode'], source_map[p]['git_blob'], p) for p in released).encode()
    git('update-index', 'update-index', '--index-info', input_data=index_info)
    require(git('exact-tree', 'write-tree').decode().strip() == TREE, 'temporary source index tree mismatch')
    staged = git('index-list', 'ls-files', '--stage', '-z')
    expected_stage = b''.join(('%s %s 0\t%s\0' % (v['mode'], v['git_blob'], p)).encode() for p, v in sorted(source_map.items()))
    require(staged == expected_stage, 'temporary source index entries mismatch')
    index_ready = True
    dump('source-index.json', {'head': BASE, 'tree': TREE, 'entry_count': len(source_map), 'released_count': len(released),
                              'stage_list_sha256': sha(staged), 'stage_list_bytes': len(staged),
                              'all_commands_use_private_index_and_objects': True,
                              'actual_git_dir_and_work_tree_explicit': True, 'real_index_unchanged': gitmeta(CO) == bindings['new_git'],
                              'index_archived': False, 'private_objects_with_actual_objects_as_alternate': True})
    python = shutil.which('python3', path=env['PATH'])
    require(python is not None, 'wrapper Python interpreter missing')
    require(shutil.which('go', path=env['PATH']) == str(GO), 'nested go does not resolve to pinned SDK')
    dump('tool-bindings.json', {'python3_path': python, 'python3_file_sha256': sha(Path(python).resolve().read_bytes()),
                               'python_bytecode_disabled': True, 'sdk_path_prepended': True,
                               'controlled_goflags': bindings['controlled_goflags'],
                               'goflags_scope_exception': bindings['goflags_scope_exception'],
                               'tool_versions': bindings['tool_versions'], 'source_policies': bindings['source_policies'],
                               'commands': [{'name': name, 'argv': args} for name, args in TOOL_SPECS],
                               'govulncheck_defaults': bindings['govulncheck_defaults'],
                               'current_utc_date_at_controller_start': time.strftime('%Y-%m-%d', time.gmtime()),
                               'transport': 'current process configured transport; sum.golang.org; no TLS weakening or direct fallback',
                               'transport_presence_change_booleans': transport_observations,
                               'tool_executable_claim_stamp_assertion': False})
    for number, (name, args) in enumerate(TOOL_SPECS):
        tool_gate(number, name, args)
    require(git('post-exact-tree', 'write-tree').decode().strip() == TREE, 'post-check source index tree mismatch')
    status = 'completed_tool_gates'
except BaseException as exc:
    failure = {'type': type(exc).__name__, 'label': str(exc) if isinstance(exc, RuntimeError) else 'controller interrupted or internal error'}
finally:
    post_errors = []
    for name, function in [('post-source-git.json', guard), ('post-sdk.json', sdk_guard)]:
        try:
            dump(name, function())
        except BaseException as exc:
            post_errors.append({'phase': name, 'type': type(exc).__name__})
    try:
        shutil.rmtree(tmp)
        cleanup_ok = not tmp.exists()
    except OSError:
        cleanup_ok = False
    elapsed = time.monotonic() - started
    result = {'status': status, 'failure': failure, 'post_guard_errors': post_errors,
              'temporary_index_objects_removed': cleanup_ok, 'source_index_verified': index_ready,
              'tool_gates': gates, 'seconds': round(elapsed, 3), 'aggregate_deadline_seconds': 1800,
              'aggregate_deadline_met': elapsed <= 1800, 'controller_sha256': PINS[SELF],
              'prior_six_static_gates_rerun': False, 'runtime_go_tests_or_activation': False,
              'tool_passes_require_actual_success_not_availability': True, 'stop_on_first_failure_no_retry': True,
              'transport_source': 'current process configured transport, verified changed from saved transport',
              'one_fresh_attempt_only_no_direct_fallback': True}
    dump('gate-results.json', gates)
    dump('result.json', result)
    print(json.dumps({'status': status, 'passed_tool_count': sum(g['status'] == 'pass' for g in gates),
                      'not_run_tool_count': sum(g['status'] == 'not_run' for g in gates),
                      'post_guard_error_count': len(post_errors), 'temporary_cleanup_ok': cleanup_ok}), flush=True)
sys.exit(0 if status == 'completed_tool_gates' and not post_errors and cleanup_ok and elapsed <= 1800 else 1)

