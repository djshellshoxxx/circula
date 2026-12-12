"""Root-only serial static gates. Review this file and pin its SHA before running.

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
PINS = dict(zip((SELF, ROOT / 'controller-bindings.json', ROOT / 'source-map.json', ROOT / 'paths.json'), sys.argv[1:]))
for path, digest in PINS.items():
    require(not path.is_symlink() and sha(path.read_bytes()) == digest, 'controller/input pin mismatch')
bindings = json.loads((ROOT / 'controller-bindings.json').read_bytes())
source_map = json.loads((ROOT / 'source-map.json').read_bytes())
released = json.loads((ROOT / 'paths.json').read_bytes())
require(bindings['claim'] == 'CORE-combined-static-gates-20261212', 'claim mismatch')
require(bindings['claim_base'] == 'dfeff4677667fc887dfb9ec509d6ba703b59c20c', 'claim base mismatch')
require(bindings['baseline'] == BASE and bindings['exact_tree'] == TREE, 'source identity mismatch')
require(bindings['source_map_sha256'] == PINS[ROOT / 'source-map.json'], 'map binding mismatch')
require(bindings['paths_sha256'] == PINS[ROOT / 'paths.json'], 'path binding mismatch')
require(len(source_map) == bindings['source_count'] == 2278, 'source count mismatch')
require(len(released) == len(set(released)) == bindings['released_count'] == 13, 'released count mismatch')
require({p: source_map[p] for p in released} == bindings['released_13'], 'released mapping mismatch')
require(bindings['missing_tools'] == ['golangci-lint', 'govulncheck', 'gitleaks'], 'missing tool scope mismatch')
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
out = ROOT / 'native'
out.mkdir(mode=0o700, exist_ok=False)
tmp = out / 'tmp'
tmp.mkdir(mode=0o700)
objects = tmp / 'objects'
objects.mkdir(mode=0o700)
index = tmp / 'source.index'
started = time.monotonic()
deadline = started + 900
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
env = {key: private[key] for key in allowed if key in private}
del private
require(env.get('GOSUMDB') == 'sum.golang.org', 'GOSUMDB binding mismatch')
require('PATH' in env and all(k in env for k in ('GOCACHE', 'GOMODCACHE', 'GOPATH')), 'build cache environment incomplete')
env['PATH'] = str(SDK / 'bin') + os.pathsep + env['PATH']
env.update(GOROOT=str(SDK), TMPDIR=str(tmp), GIT_DIR=str(CO / '.git'), GIT_WORK_TREE=str(CO),
           GIT_INDEX_FILE=str(index), GIT_OBJECT_DIRECTORY=str(objects),
           GIT_ALTERNATE_OBJECT_DIRECTORIES=str(CO / '.git/objects'), GIT_CONFIG_GLOBAL='/dev/null',
           GIT_CONFIG_NOSYSTEM='1', GIT_OPTIONAL_LOCKS='0', GOWORK='off', GOENV='off', GOFLAGS='',
           GOTOOLCHAIN='local', CGO_ENABLED='1', GOMAXPROCS='2', GOMEMLIMIT='1GiB', GOGC='50',
           PYTHONDONTWRITEBYTECODE='1')
require(not any(k.upper().startswith('CIRCULA_') for k in env), 'application environment not permitted')


def absent(pgid):
    try:
        os.killpg(pgid, 0)
        return False
    except ProcessLookupError:
        return True


def run(name, args, input_data=None, limit=300):
    remaining = deadline - time.monotonic()
    require(remaining > 0, 'overall deadline reached')
    begin = time.monotonic()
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
           'seconds': round(time.monotonic() - begin, 3), 'timed_out': timed_out,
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


def gate(name, args, predicate=None):
    guard()
    rc, so, se, expired = run(name, args)
    passed = rc == 0 and not expired and (predicate(so, se) if predicate else True)
    gates.append({'name': name, 'status': 'pass' if passed else 'fail', 'receipt': name})
    dump('gate-results.json', gates)
    guard()


status = 'failed'
failure = None
cleanup_ok = False
try:
    dump('pre-source-git.json', guard())
    dump('pre-sdk.json', sdk_guard())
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
    missing = []
    for tool in bindings['missing_tools']:
        found = shutil.which(tool, path=env['PATH'])
        missing.append({'name': tool, 'status': 'missing' if found is None else 'available_not_executed', 'passed': False})
    dump('unexecuted-tools.json', missing)
    python = shutil.which('python3', path=env['PATH'])
    require(python is not None, 'hygiene Python interpreter missing')
    dump('tool-bindings.json', {'python3_path': python, 'python3_file_sha256': sha(Path(python).resolve().read_bytes()),
                               'python_bytecode_disabled': True, 'sdk_path_prepended': True})

    def valid_go_env(so, se):
        try:
            info = json.loads(so)
            return not se and info == {'GOVERSION': 'go1.26.12', 'GOROOT': str(SDK), 'GOMOD': str(CO / 'go.mod'),
                                       'GOWORK': 'off', 'GOTOOLCHAIN': 'local', 'GOFLAGS': ''}
        except (ValueError, TypeError):
            return False

    migration_tests = ast.parse((CO / 'scripts/test_check_migrations.py').read_text())
    expected_migration_tests = sorted(node.name for node in ast.walk(migration_tests)
                                      if isinstance(node, ast.FunctionDef) and node.name.startswith('test_'))
    require(expected_migration_tests == sorted(['test_recorded_bypass', 'test_multiline_comments_conflict_modes_and_quoted_names',
                                               'test_additive_schema_and_literal_text_are_allowed',
                                               'test_exemption_requires_real_comment_reason_on_statement_line']),
            'migration parser unittest source set mismatch')
    dump('migration-parser-test-scope.json', {'source': 'scripts/test_check_migrations.py',
                                           'source_sha256': source_map['scripts/test_check_migrations.py']['sha256'],
                                           'expected_method_count': 4, 'expected_methods': expected_migration_tests})

    def valid_hygiene(so, se):
        # The parser unittest runner emits four success dots and an exact OK
        # outcome. A skip, expected failure, failure or error cannot match.
        return (so.splitlines()[-1:] == [b'hygiene checks: ok'] and
                re.fullmatch(rb'\.{4}\n-+\nRan 4 tests in [0-9.]+s\n\nOK\n', se) is not None)

    gate('go-env', [GO, 'env', '-json', 'GOVERSION', 'GOROOT', 'GOMOD', 'GOWORK', 'GOTOOLCHAIN', 'GOFLAGS'], valid_go_env)
    require(gates[-1]['status'] == 'pass', 'official SDK or GOMOD verification failed')
    gate('go-mod-verify', [GO, 'mod', 'verify'], lambda so, se: so.strip() == b'all modules verified' and not se)
    gate('go-vet-whole-project', [GO, 'vet', '-buildvcs=true', '-mod=readonly', '-p=1', './...'])
    gate('gofmt-whole-source', [GOFMT, '-l', '.'], lambda so, se: not so and not se)
    gate('action-pins', ['bash', 'scripts/check-action-pins.sh'], lambda so, se: so.strip() == b'action pins and permissions: ok' and not se)
    gate('hygiene', ['bash', 'scripts/check-hygiene.sh'], valid_hygiene)
    require(git('post-exact-tree', 'write-tree').decode().strip() == TREE, 'post-check source index tree mismatch')
    status = 'completed_static_gates' if all(g['status'] == 'pass' for g in gates) else 'completed_with_static_failures'
except BaseException as exc:
    failure = {'type': type(exc).__name__, 'label': str(exc) if isinstance(exc, RuntimeError) else 'controller interrupted or internal error'}
finally:
    post_errors = []
    for name, function in [('post-source-git.json', guard), ('post-sdk.json', sdk_guard)]:
        try:
            dump(name, function())
        except BaseException as exc:
            post_errors.append({'phase': name, 'type': type(exc).__name__})
    # No temporary index or object database is archived or left behind.
    try:
        shutil.rmtree(tmp)
        cleanup_ok = not tmp.exists()
    except OSError:
        cleanup_ok = False
    result = {'status': status, 'failure': failure, 'post_guard_errors': post_errors,
              'temporary_index_objects_removed': cleanup_ok, 'source_index_verified': index_ready,
              'static_gates': gates, 'unavailable_gates_are_not_passes': bindings['missing_tools'],
              'seconds': round(time.monotonic() - started, 3), 'controller_sha256': PINS[SELF],
              'no_runtime_go_tests_or_activation': True}
    dump('result.json', result)
    print(json.dumps({'status': status, 'gate_count': len(gates), 'failed_gate_count': sum(g['status'] != 'pass' for g in gates),
                      'post_guard_error_count': len(post_errors), 'temporary_cleanup_ok': cleanup_ok}), flush=True)
sys.exit(0 if status == 'completed_static_gates' and not post_errors and cleanup_ok else 1)
