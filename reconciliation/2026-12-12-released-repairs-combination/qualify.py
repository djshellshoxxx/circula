"""Root-only serial qualification of the exact released-repair composition.

No RED rerun. Raw output stays private; public terminal summaries omit Output.
"""
from pathlib import Path
import hashlib
import json
import os
import re
import shutil
import signal
import subprocess
import sys
import time

WORK = Path('/workspace/scratch/95ea9c3691cf')
ROOT = WORK / 'released-combination-20261212'
CO = ROOT / 'checkout'
SDK = WORK / 'oracle-native-20261211/sdk/go'
GO = SDK / 'bin/go'
BASE = '29a2a2714bf426e642245fa445b905baaa4a36a9'
SDKHASH = '1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f'
SDKMETA = WORK / 'econ-repair-20261212/sdk-bindings.json'
SDKMETAHASH = '068dbda81d289f44636bffd05acb7282926892b4216a8f39e837556ae8b5b74a'
TRACE = 'docs/TRACEABILITY.md'
PACKAGES = ('./internal/service', './internal/web', './internal/api', './internal/econ', './internal/econ/sim')
COUNTS = dict(zip(PACKAGES, (45, 42, 12, 27, 17)))


def sha(data):
    return hashlib.sha256(data).hexdigest()


assert len(sys.argv) == 5, 'controller, source, selection, protected SHA-256 arguments required'
SELF = Path(__file__).resolve()
PINS = {SELF: sys.argv[1], ROOT / 'source-bindings.json': sys.argv[2],
        ROOT / 'controller-inputs.json': sys.argv[3], ROOT / 'controller-protected.json': sys.argv[4]}
for path, digest in PINS.items():
    assert not path.is_symlink() and sha(path.read_bytes()) == digest, str(path)
binding = json.loads((ROOT / 'source-bindings.json').read_bytes())
inputs = json.loads((ROOT / 'controller-inputs.json').read_bytes())
protected = json.loads((ROOT / 'controller-protected.json').read_bytes())
assert binding['baseline'] == inputs['head'] == BASE
assert binding['claim'] == inputs['claim'] == 'CORE-released-repairs-combination-20261212'
assert binding['claim_base'] == inputs['claim_base'] == 'bed39c56c261d07efc4e0fba20017c929afd6e38'
assert inputs['no_red_rerun'] and inputs['no_global_e2e_or_activation']
assert set(inputs['expected_named']) == set(PACKAGES)
assert inputs['expected_named_counts'] == COUNTS
expected = {pkg: set(inputs['expected_named'][pkg]) for pkg in PACKAGES}
assert {pkg: len(names) for pkg, names in expected.items()} == COUNTS
chosen = {pkg: set(names) for pkg, names in inputs['selected_tops'].items()}
assert set(chosen) == set(PACKAGES[:3])
for pkg in chosen:
    assert chosen[pkg] == {n.split('/')[0] for n in expected[pkg]}
    assert all(re.fullmatch(r'Test[A-Za-z0-9_]+', n) for n in chosen[pkg])
assert inputs['unrestricted_packages'] == list(PACKAGES[3:])
assert {pkg: len(v) for pkg, v in chosen.items()} == dict(zip(PACKAGES[:3], (13, 4, 2)))
assert set(protected) == {'circula', 'sec005-wording-20261211/checkout',
    'auth-mfa-combination-20261212/checkout', 'econ-repair-20261212/checkout',
    'api-oracle-mutation-20261211/checkout', 'oracle-native-20261211/checkout',
    'auth-main-composition-20261212/checkout', 'argon-shape-20261212/checkout'}
for rec in protected.values():
    assert set(rec) == {'source', 'git'} and set(rec['git']) == {'HEAD', 'index', 'config'}
assert sha(SDKMETA.read_bytes()) == SDKMETAHASH
sdkmeta = json.loads(SDKMETA.read_bytes())
assert sdkmeta['archive_sha256'] == '625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f'
assert (CO / '.git').is_dir() and not (CO / '.git').is_symlink()

os.umask(0o077)
out = ROOT / 'native'
out.mkdir(mode=0o700, exist_ok=False)
tmp = out / 'tmp'
tmp.mkdir(mode=0o700)
bins = out / 'bins'
bins.mkdir(mode=0o700)
started = time.monotonic()
deadline = started + 2400
receipts = []


def dump(name, value):
    target = out / name
    fd = os.open(target, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, 'wb') as stream:
        stream.write((json.dumps(value, sort_keys=True, indent=2) + '\n').encode())


private = json.loads((WORK / 'oracle-native-20261211/environment.json').read_bytes())
allowed = ('HOME', 'PATH', 'LANG', 'CC', 'GOCACHE', 'GOMODCACHE', 'GOPATH', 'GOPROXY', 'GOSUMDB',
    'HTTP_PROXY', 'HTTPS_PROXY', 'ALL_PROXY', 'NO_PROXY', 'http_proxy', 'https_proxy', 'all_proxy', 'no_proxy')
env = {key: private[key] for key in allowed if key in private}
del private
assert env.get('GOSUMDB') == 'sum.golang.org'
env.update(GOROOT=str(SDK), TMPDIR=str(tmp), GIT_DIR=str(CO / '.git'), GIT_WORK_TREE=str(CO),
    GIT_CONFIG_GLOBAL='/dev/null', GIT_CONFIG_NOSYSTEM='1', GIT_OPTIONAL_LOCKS='0',
    GOWORK='off', GOENV='off', GOFLAGS='', GOTOOLCHAIN='local', CGO_ENABLED='1',
    GOMAXPROCS='2', GOMEMLIMIT='1GiB', GOGC='50')
runtime = {key: value for key, value in env.items()
    if not key.startswith('GIT_') and key.lower() not in {'http_proxy', 'https_proxy', 'all_proxy', 'no_proxy'}}
assert not any(key.startswith('GIT_') or key.lower() in {'http_proxy', 'https_proxy', 'all_proxy', 'no_proxy'} for key in runtime)
assert not any(key.upper().startswith('CIRCULA_') for key in runtime)


def invoke(args, execution_env, limit, cwd=CO):
    remaining = deadline - time.monotonic()
    assert remaining > 0, 'overall deadline reached'
    start = time.monotonic()
    process = subprocess.Popen([str(a) for a in args], cwd=cwd, env=execution_env,
        stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, start_new_session=True)
    expired = killed = False
    try:
        so, se = process.communicate(timeout=min(limit, remaining))
    except subprocess.TimeoutExpired:
        expired = killed = True
        try:
            os.killpg(process.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        so, se = process.communicate(timeout=10)

    def absent():
        try:
            os.killpg(process.pid, 0)
            return False
        except ProcessLookupError:
            return True

    if not absent():
        killed = True
        try:
            os.killpg(process.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        for unused in range(20):
            if absent():
                break
            time.sleep(.05)
    return process.returncode, so, se, {'seconds': round(time.monotonic() - start, 3),
        'timed_out': expired, 'group_cleanup_kill': killed, 'owned_group_absent_current_namespace': absent()}


def run(name, args, runtime_mode=False, limit=240, cwd=CO):
    rc, so, se, cleanup = invoke(args, runtime if runtime_mode else env, limit, cwd)
    for suffix, data in [('stdout', so), ('stderr', se)]:
        fd = os.open(out / (name + '.' + suffix), os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, 'wb') as stream:
            stream.write(data)
    receipts.append({'name': name, 'argv': [str(a) for a in args], 'exit': rc,
        'stdout_bytes': len(so), 'stderr_bytes': len(se), 'stdout_sha256': sha(so),
        'stderr_sha256': sha(se), **cleanup})
    dump('receipts.json', receipts)
    print(json.dumps({'phase': name, 'exit': rc, 'seconds': cleanup['seconds']}), flush=True)
    assert not cleanup['timed_out'] and cleanup['owned_group_absent_current_namespace']
    return rc, so, se


def git(*args):
    rc, so, se, cleanup = invoke(['git', *args], env, 20)
    if rc or se or cleanup['timed_out'] or not cleanup['owned_group_absent_current_namespace']:
        for suffix, data in [('stdout', so), ('stderr', se)]:
            fd = os.open(out / ('git-failure.' + suffix), os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
            with os.fdopen(fd, 'wb') as stream:
                stream.write(data)
        dump('git-failure.json', {'argv': list(args), 'exit': rc, **cleanup})
        raise RuntimeError('bounded Git command failed')
    return so


def inventory(root):
    result = {}
    for path in root.rglob('*'):
        rel = path.relative_to(root)
        if '.git' in rel.parts:
            continue
        assert not path.is_symlink(), str(rel)
        if path.is_file():
            result[str(rel)] = sha(path.read_bytes())
    return result


def gitmeta(root):
    result = {}
    for rel in ['HEAD', 'index', 'config']:
        path = root / '.git' / rel
        assert not path.is_symlink()
        result[rel] = sha(path.read_bytes())
    return result


def sdkguard():
    assert sha(SDKMETA.read_bytes()) == SDKMETAHASH
    assert len(sdkmeta['files']) == sdkmeta['verified_files'] == 15066
    actual = set()
    for path in SDK.rglob('*'):
        assert not path.is_symlink(), str(path.relative_to(SDK))
        if path.is_file():
            actual.add(str(path.relative_to(SDK)))
    assert actual == set(sdkmeta['files'])
    for path, digest in sdkmeta['files'].items():
        assert sha((SDK / path).read_bytes()) == digest, path


def priorguard():
    for rel, rec in protected.items():
        root = WORK / rel
        assert inventory(root) == rec['source'], rel
        assert gitmeta(root) == rec['git'], rel


pre = binding['pre_generation_source']
base = binding['baseline_source']
post12 = binding['postimages']
assert len(base) == 2274 and len(post12) == 12 and TRACE not in post12
assert set(base).issubset(pre) and {p: pre[p] for p in post12} == post12
assert {p for p in pre if pre[p] != base.get(p)} == set(post12)
assert pre[TRACE] == base[TRACE]
assert binding['git'] == gitmeta(CO)
assert git('rev-parse', 'HEAD').decode().strip() == BASE
assert set(git('ls-tree', '-r', '--name-only', BASE).decode().splitlines()) == set(base)
newpaths = sorted(set(pre) - set(base))
assert git('ls-files', '--others', '--exclude-standard').decode().splitlines() == newpaths
assert len(newpaths) == 4
current = dict(pre)


def guard():
    for path, digest in PINS.items():
        assert sha(path.read_bytes()) == digest, str(path)
    assert sha(GO.read_bytes()) == SDKHASH
    assert gitmeta(CO) == binding['git']
    assert inventory(CO) == current, 'exact composed source drift'
    assert git('rev-parse', 'HEAD').decode().strip() == BASE
    assert git('ls-files', '--others', '--exclude-standard').decode().splitlines() == newpaths


def qualify(tag, pkg, race):
    binary = bins / tag
    try:
        guard()
        rc, so, se = run(tag + '-compile', [GO, 'test', '-c', '-buildvcs=true', '-mod=readonly', '-p=1']
            + (['-race'] if race else []) + ['-o', binary, pkg])
        assert rc == 0 and not so and not se
        binary_digest = sha(binary.read_bytes())
        guard()
        rc, so, se = run(tag + '-buildinfo', [GO, 'version', '-m', binary], True)
        receipts[-1]['binary_sha256'] = binary_digest
        dump('receipts.json', receipts)
        assert rc == 0 and not se and b'go1.26.12' in so
        assert ('vcs.revision=' + BASE).encode() in so and b'vcs.modified=true' in so
        assert (b'-race=true' in so) == race
        guard()
        args = [GO, 'tool', 'test2json', '-t', '-p', pkg, binary,
            '-test.v', '-test.count=1', '-test.timeout=180s']
        if pkg in chosen:
            args.append('-test.run=^(' + '|'.join(sorted(chosen[pkg])) + ')$')
        rc, so, se = run(tag + '-run', args, True, limit=200, cwd=CO / pkg.removeprefix('./'))
        rows = [json.loads(line) for line in so.splitlines()]
        terminal = [{key: row[key] for key in ('Action', 'Test', 'Elapsed') if key in row}
            for row in rows if row.get('Action') in ('pass', 'fail', 'skip')]
        # Save actual terminal evidence before making coverage/success assertions.
        receipts[-1].update(binary_sha256=binary_digest, mode='race' if race else 'normal', terminal=terminal)
        dump('receipts.json', receipts)
        named = [row['Test'] for row in terminal if row.get('Test')]
        packages = [row for row in terminal if not row.get('Test')]
        assert not se and b'DATA RACE' not in so and rc == 0
        assert rows and all(row.get('Package') == pkg for row in rows)
        assert len(packages) == 1 and all(row['Action'] == 'pass' for row in terminal)
        assert len(named) == len(set(named)) and set(named) == expected[pkg], pkg
        if pkg in chosen:
            assert {name for name in named if '/' not in name} == chosen[pkg]
        guard()
        return set(named), terminal
    finally:
        if binary.exists():
            binary.unlink()


sets = {}
public_runs = {}
complete = False
try:
    priorguard()
    sdkguard()
    guard()
    rc, so, se = run('gomod', [GO, 'env', '-json', 'GOMOD', 'GOWORK', 'GOVERSION', 'GOSUMDB', 'CGO_ENABLED'])
    assert rc == 0 and not se and json.loads(so) == {'GOMOD': str(CO / 'go.mod'), 'GOWORK': 'off',
        'GOVERSION': 'go1.26.12', 'GOSUMDB': 'sum.golang.org', 'CGO_ENABLED': '1'}
    guard()
    rc, so, se = run('traceability-generate', [GO, 'run', '-buildvcs=true', '-mod=readonly', '-p=1',
        './scripts/traceability', '-root', '.', '-head', BASE[:7], '-o', TRACE])
    assert rc == 0
    generated = (CO / TRACE).read_bytes()
    current[TRACE] = sha(generated)
    guard()
    assert current[TRACE] != pre[TRACE]
    assert b'Execution evidence: not supplied.' in generated
    assert b'not recorded' in generated and b'Execution evidence: build `' not in generated
    assert {p for p in current if current[p] != base.get(p)} == set(post12) | {TRACE}
    dump('final-source-bindings.json', {'baseline': BASE, 'source': current,
        'changed13': {p: current[p] for p in sorted(set(post12) | {TRACE})},
        'pre_generation_bindings_sha256': PINS[ROOT / 'source-bindings.json'],
        'generator_output_sha256': current[TRACE], 'citation_inventory_only': True})
    rc, so, se = run('traceability-check', [GO, 'run', '-buildvcs=true', '-mod=readonly', '-p=1',
        './scripts/traceability', '-root', '.', '-check', '-o', TRACE])
    assert rc == 0 and not so and b'is up to date' in se
    guard()
    for race in (False, True):
        for pkg in PACKAGES:
            tag = ('race-' if race else 'normal-') + pkg.removeprefix('./').replace('/', '-')
            sets[tag], public_runs[tag] = qualify(tag, pkg, race)
    for pkg in PACKAGES:
        stem = pkg.removeprefix('./').replace('/', '-')
        assert sets['normal-' + stem] == sets['race-' + stem] == expected[pkg]
    guard()
    changed_go = sorted(p for p in post12 if p.endswith('.go'))
    assert len(changed_go) == 11
    rc, so, se = run('gofmt', [SDK / 'bin/gofmt', '-l', *changed_go])
    assert rc == 0 and not so and not se
    guard()
    rc, so, se = run('vet', [GO, 'vet', '-buildvcs=true', '-mod=readonly', '-p=1', *PACKAGES])
    assert rc == 0 and not so and not se
    guard()
    priorguard()
    sdkguard()
    assert not list(tmp.iterdir()) and not list(bins.iterdir())
    dump('terminal-summary.json', {'status': 'complete', 'baseline': BASE,
        'scope': 'exact composed released repairs; full binary compilation for five packages in normal/race; selected service/web/API; unrestricted pure econ/sim',
        'controller_sha256': PINS[SELF], 'source_bindings_sha256': PINS[ROOT / 'source-bindings.json'],
        'selection_bindings_sha256': PINS[ROOT / 'controller-inputs.json'],
        'protected_bindings_sha256': PINS[ROOT / 'controller-protected.json'],
        'final_source_bindings_sha256': sha((out / 'final-source-bindings.json').read_bytes()),
        'changed13': {p: current[p] for p in sorted(set(post12) | {TRACE})},
        'named_terminal_by_mode_package': public_runs, 'named_counts_per_mode': COUNTS,
        'same_normal_race_named_sets': True, 'no_red_rerun': True, 'citation_inventory_only': True,
        'private_raw_excluded_from_public_capsules': True, 'runtime_selectors_cleared': True,
        'old_source_git_sdk_preserved': True, 'tmp_empty': True, 'binaries_deleted': True,
        'no_standard_e2e_global_step12_mail_smtp_policy_activation': True,
        'sec026_default_off_preserved': True, 'manual_server_benchmark': 'not run; QA040/DEC023 pending',
        'whole_requirement_acceptance_or_performance_claim': False})
    complete = True
finally:
    cleanup_errors = []
    for owned in [bins, tmp]:
        try:
            assert owned.parent == out and not owned.is_symlink()
            for path in owned.iterdir():
                if path.is_dir() and not path.is_symlink():
                    shutil.rmtree(path)
                else:
                    path.unlink()
        except Exception as error:
            cleanup_errors.append(type(error).__name__)
    dump('cleanup.json', {'completed': complete, 'bins_empty': not list(bins.iterdir()),
        'tmp_empty': not list(tmp.iterdir()), 'cleanup_errors': cleanup_errors})
    assert not cleanup_errors
