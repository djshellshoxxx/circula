"""Isolated hosted QA041 qualification; never activates application E2E."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import time

source = Path.cwd().resolve()
request = json.loads(Path(__file__).with_name('request.json').read_text())
out = Path(os.environ['RUNNER_TEMP']) / 'qa041-evidence'
out.mkdir(exist_ok=False)
env = {k: os.environ[k] for k in ('PATH', 'HOME', 'LANG') if k in os.environ}
env.update(GOTOOLCHAIN='local', GOWORK='off', GOENV='off',
           GOFLAGS='-buildvcs=true -mod=readonly -p=2', GOMAXPROCS='2',
           GOMEMLIMIT='700MiB', CGO_ENABLED='1',
           GIT_DIR=str(source / '.git'), GIT_WORK_TREE=str(source),
           GIT_INDEX_FILE=str(source / '.git/index'),
           GIT_CONFIG_GLOBAL='/dev/null', GIT_CONFIG_NOSYSTEM='1',
           TMPDIR=str(out / 'tmp'), GOTMPDIR=str(out / 'tmp'))
(out / 'tmp').mkdir()
started = time.monotonic()
receipts = []
minimum = {'disk': 1 << 63, 'memory': 1 << 63}

def save(name, value):
    path = out / name
    temporary = path.with_suffix(path.suffix + '.new')
    with temporary.open('w') as stream:
        stream.write(json.dumps(value, indent=2) + '\n')
        stream.flush(); os.fsync(stream.fileno())
    temporary.replace(path)
    fd = os.open(out, os.O_RDONLY | os.O_DIRECTORY)
    try: os.fsync(fd)
    finally: os.close(fd)

def capacity():
    c = {'disk': shutil.disk_usage(out).free,
         'memory': int(next(x.split()[1] for x in Path('/proc/meminfo').read_text().splitlines()
                            if x.startswith('MemAvailable:'))) * 1024}
    for key, value in c.items(): minimum[key] = min(minimum[key], value)
    return c

def digest(path): return hashlib.sha256(path.read_bytes()).hexdigest()

def interrupt(signum, frame): raise KeyboardInterrupt(str(signum))
signal.signal(signal.SIGTERM, interrupt)
signal.signal(signal.SIGINT, interrupt)

def run(*command):
    i = len(receipts)
    so, se = out / f'{i:02d}.stdout', out / f'{i:02d}.stderr'
    save('launch.json', {'command': command, 'state': 'about_to_launch'})
    child = None
    error = None
    reason = None
    began = time.monotonic()
    with so.open('wb') as stdout, se.open('wb') as stderr:
        try:
            c = capacity()
            assert c['disk'] >= 512 << 20 and c['memory'] >= 2 << 30
            child = subprocess.Popen(command, cwd=source, env=env, stdout=stdout, stderr=stderr,
                                     start_new_session=True)
            save('launch.json', {'command': command, 'pid': child.pid, 'state': 'running'})
            while child.poll() is None:
                c = capacity()
                if c['disk'] < 512 << 20 or c['memory'] < 2 << 30: reason = 'resource_abort'
                if time.monotonic() - began > 900 or time.monotonic() - started > 1800: reason = 'deadline_abort'
                if reason: break
                time.sleep(0.2)
        except BaseException as exc:
            error = repr(exc)
        finally:
            handlers = {s: signal.signal(s, signal.SIG_IGN) for s in (signal.SIGINT, signal.SIGTERM)}
            try:
                if child is not None:
                    try: os.killpg(child.pid, signal.SIGTERM)
                    except ProcessLookupError: pass
                    time.sleep(0.2)
                    try: os.killpg(child.pid, signal.SIGKILL)
                    except ProcessLookupError: pass
                    child.wait()
            finally:
                stdout.flush(); stderr.flush()
                os.fsync(stdout.fileno()); os.fsync(stderr.fileno())
    record = {'command': command, 'exit': child.returncode if child else None,
              'error': error, 'reason': reason, 'seconds': time.monotonic() - began,
              'stdout': {'bytes': so.stat().st_size, 'sha256': digest(so)},
              'stderr': {'bytes': se.stat().st_size, 'sha256': digest(se)}}
    receipts.append(record); save('receipts.json', receipts)
    for s, handler in handlers.items(): signal.signal(s, handler)
    print(json.dumps(record), flush=True)
    print(so.read_text(), end='', flush=True)
    print(se.read_text(), end='', file=sys.stderr, flush=True)
    assert record['exit'] == 0 and error is None and reason is None, record
    return so.read_text().strip()

def git(*args): return run('git', *args)
def clean(): assert git('status', '--porcelain') == ''

def accepted_tests(command, names, seed_marker):
    output = run(*command)
    for name in names:
        assert ('--- PASS: ' + name + ' (') in output, 'missing test pass: ' + name
        assert ('--- SKIP: ' + name) not in output, 'skipped test: ' + name
    assert seed_marker in output, 'seed report absent'

def main():
    c = capacity(); save('admission.json', c)
    assert c['disk'] >= 1 << 30 and c['memory'] >= 7 * (1 << 29)
    assert request['task_id'] == 'CORE-QA041-seed-reporting-20261220'
    assert digest(Path(__file__)) == request['hosted_controller_sha256']
    save('request.json', request)
    assert git('rev-parse', 'HEAD') == request['baseline']
    clean()
    patch = Path(__file__).with_name('prepared.patch')
    assert digest(patch) == request['patch_sha256']
    git('apply', '--index', '--check', str(patch))
    git('apply', '--index', str(patch))
    assert git('write-tree') == request['prepared_tree']
    git('-c', 'user.name=Circula qualification', '-c', 'user.email=circula-qualification@users.noreply.github.com',
        '-c', 'commit.gpgsign=false', 'commit', '-m', 'Prepare exact QA041 source and documentation')
    clean()
    assert run('go', 'version') == 'go version go1.26.12 linux/amd64'
    sdk = Path(run('go', 'env', 'GOROOT'))
    tools = {str(sdk / 'bin' / p): digest(sdk / 'bin' / p) for p in ('go', 'gofmt')}
    for name in ('compile', 'link', 'asm', 'cgo'):
        p = sdk / 'pkg/tool/linux_amd64' / name
        tools[str(p)] = digest(p)
    save('tools.json', {'sdk': tools, 'controller_sha256': digest(Path(__file__)),
                        'patch_sha256': digest(patch), 'python': sys.version})
    assert run('go', 'env', 'GOMOD') == str(source / 'go.mod')
    run('go', 'env', 'GOVERSION', 'GOTOOLCHAIN', 'GOWORK', 'GOFLAGS', 'CGO_ENABLED', 'GOMODCACHE', 'GOCACHE')
    run('go', 'mod', 'verify')
    # Regenerate once on the intended source combination, retaining partial status.
    run('go', 'run', './scripts/traceability', '-head', request['input_head'], '-o', 'docs/TRACEABILITY.md')
    assert git('diff', '--name-only').splitlines() == ['docs/TRACEABILITY.md']
    git('add', 'docs/TRACEABILITY.md')
    git('-c', 'user.name=Circula qualification', '-c', 'user.email=circula-qualification@users.noreply.github.com',
        '-c', 'commit.gpgsign=false', 'commit', '-m', 'Regenerate QA041 traceability once')
    clean()
    final_tree, final_sha = git('write-tree'), git('rev-parse', 'HEAD')
    shutil.copyfile(source / 'docs/TRACEABILITY.md', out / 'TRACEABILITY.md')
    save('source.json', {'baseline': request['baseline'], 'prepared_tree': request['prepared_tree'],
         'final_tree': final_tree, 'runner_commit': final_sha,
         'trace_sha256': digest(out / 'TRACEABILITY.md')})
    changed = git('diff', '--name-only', request['baseline']).splitlines()
    gofiles = [p for p in changed if p.endswith('.go')]
    assert len(gofiles) == 19
    assert run('gofmt', '-l', *gofiles) == ''
    packages = ['./internal/' + p for p in ('api', 'domain', 'econ', 'pwlist', 'service', 'testutil/testrand')]
    run('go', 'test', '-race', '-count=1', '-timeout=10m', '-run=^$', *packages)
    pattern = '^(TestAmountRoundTripProperty|TestContainsMatchesSetMembership|TestScoreRandomEventsStayConsistent|TestRandomWalksKeepEveryInvariant|TestBudgetNeverExceedsLimitUnderRandomOperations)$'
    for race in ([], ['-race']):
        names = pattern[2:-2].split('|')
        accepted_tests(['go', 'test', *race, '-count=1', '-timeout=10m', '-v', '-run', pattern,
            './internal/domain', './internal/econ', './internal/pwlist'], names, 'QA-041 random seed')
    accepted_tests(['go', 'test', '-race', '-count=1', '-timeout=10m', '-v', '-run', '^TestLedgerPropertyIdempotentReplay$', './internal/service'],
                   ['TestLedgerPropertyIdempotentReplay'], 'QA-041 random seed1=')
    accepted_tests(['go', 'test', '-count=1', '-timeout=10m', '-v', '-run', '^TestParallelLargeExportsStayBounded$', './internal/api'],
                   ['TestParallelLargeExportsStayBounded'], 'QA-041 random seed=1')
    run('go', 'vet', *packages)
    run('go', 'run', './scripts/traceability', '-check', '-o', 'docs/TRACEABILITY.md')
    run('bash', 'scripts/check-hygiene.sh')
    binary = out / 'circula'
    run('go', 'build', '-o', str(binary), './cmd/circula')
    info = run('go', 'version', '-m', str(binary))
    assert 'vcs.revision=' + final_sha in info and 'vcs.modified=false' in info
    assert git('write-tree') == final_tree
    clean()
    manifest = {p: {'bytes': (source / p).stat().st_size, 'sha256': digest(source / p)}
                for p in git('ls-files').splitlines()}
    save('source-manifest.json', manifest)
    save('result.json', {'status': 'pass', 'commands': len(receipts), 'minimum': minimum,
                         'seconds': time.monotonic() - started, 'source': final_sha, 'tree': final_tree})

try: main()
except BaseException as exc:
    save('result.json', {'status': 'failed', 'error': repr(exc), 'commands': len(receipts), 'minimum': minimum})
    raise
