import hashlib
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import time

ROOT = Path(__file__).resolve().parent
SRC = ROOT / 'checkout'
SDK = Path('/workspace/scratch/95ea9c3691cf/circula-ci-20261219.H7vhsg/sdk/go')
CACHE = SDK.parent.parent
MODE = sys.argv[1]
OUT = ROOT / MODE
os.umask(0o077)
OUT.mkdir(exist_ok=False)
for name in ('raw', 'tmp', 'out'):
    (OUT / name).mkdir()
env = os.environ.copy()
env.pop('GIT_COMMON_DIR', None)
env.update(GOROOT=str(SDK), PATH=str(SDK / 'bin') + os.pathsep + env['PATH'],
           GOCACHE=str(CACHE / 'cache'), GOMODCACHE=str(CACHE / 'modules'),
           GOTOOLCHAIN='local', GOWORK='off', GOENV='off', GOPROXY='off',
           GOSUMDB='sum.golang.org', GOFLAGS='-buildvcs=true -p=2',
           GIT_DIR=str(SRC / '.git'), GIT_WORK_TREE=str(SRC),
           GIT_INDEX_FILE=str(SRC / '.git/index'), GIT_CONFIG_GLOBAL='/dev/null',
           GIT_CONFIG_NOSYSTEM='1', TMPDIR=str(OUT / 'tmp'), GOTMPDIR=str(OUT / 'tmp'),
           GOMAXPROCS='2', GOMEMLIMIT='700MiB', GORACE='halt_on_error=1 exitcode=66')

def git(*args):
    return subprocess.check_output(['git', *args], cwd=SRC, env=env)

head = git('rev-parse', 'HEAD').decode().strip()
assert not git('status', '--porcelain', '--untracked-files=all')
paths = [os.fsdecode(p) for p in git('ls-files', '-z').split(b'\0') if p]
tools = [SDK / 'bin/go', SDK / 'VERSION']
tools += [SDK / 'pkg/tool/linux_amd64' / n for n in ('compile', 'link', 'asm', 'cgo')]

def digest(path):
    p = Path(path)
    return hashlib.sha256(os.readlink(p).encode() if p.is_symlink() else p.read_bytes()).hexdigest()

def manifest():
    return {str(p): digest(p) for p in [*(SRC / p for p in paths), *tools]}

before = manifest()
assert before[str(SDK / 'bin/go')] == '1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f'

def capacity():
    mem = next(int(l.split()[1]) * 1024 for l in Path('/proc/meminfo').read_text().splitlines() if l.startswith('MemAvailable:'))
    return shutil.disk_usage(OUT).free, mem

disk, memory = capacity()
assert disk >= 1024**3 and memory >= 3584 * 1024**2, (disk, memory)
minimum = [disk, memory]
start = time.monotonic()
receipts = []

def run(label, args, expected=0, childenv=None):
    assert manifest() == before
    assert git('rev-parse', 'HEAD').decode().strip() == head
    assert not git('status', '--porcelain', '--untracked-files=all')
    stdout, stderr = OUT / 'raw' / (label + '.stdout'), OUT / 'raw' / (label + '.stderr')
    opened = time.monotonic()
    aborted = None
    with stdout.open('xb') as out, stderr.open('xb') as err:
        child = subprocess.Popen(args, cwd=SRC, env=env if childenv is None else childenv,
                                 stdout=out, stderr=err, start_new_session=True)
        try:
            while child.poll() is None:
                disk, memory = capacity()
                minimum[0], minimum[1] = min(minimum[0], disk), min(minimum[1], memory)
                if disk < 512 * 1024**2 or memory < 2048 * 1024**2:
                    raise RuntimeError('capacity floor crossed')
                if time.monotonic() - opened > 240 or time.monotonic() - start > 600:
                    raise RuntimeError('execution deadline crossed')
                time.sleep(0.2)
        except BaseException as exc:
            aborted = str(exc)
            if child.poll() is None:
                os.killpg(child.pid, signal.SIGTERM)
                try:
                    child.wait(timeout=2)
                except subprocess.TimeoutExpired:
                    os.killpg(child.pid, signal.SIGKILL)
            child.wait()
        result = {'label': label, 'args': args, 'expected_exit': expected, 'exit_code': child.returncode,
                  'seconds': time.monotonic() - opened, 'aborted': aborted,
                  'stdout': {'bytes': stdout.stat().st_size, 'sha256': digest(stdout)},
                  'stderr': {'bytes': stderr.stat().st_size, 'sha256': digest(stderr)}}
        receipts.append(result)
        (OUT / 'receipts.json').write_text(json.dumps(receipts, indent=2) + '\n')
        assert aborted is None and child.returncode == expected, result
    assert manifest() == before
    assert git('rev-parse', 'HEAD').decode().strip() == head
    assert not git('status', '--porcelain', '--untracked-files=all')

go = str(SDK / 'bin/go')
if MODE == 'baseline':
    assert head == '58b6b7eb03266fae5a50a31c4d9204a86ff899b8'
    run('version', [go, 'version'])
    run('binding', [go, 'env', 'GOMOD', 'GOROOT', 'GOCACHE', 'GOMODCACHE', 'GOFLAGS'])
    assert (OUT / 'raw/binding.stdout').read_text().splitlines()[0] == str(SRC / 'go.mod')
    run('modules', [go, 'mod', 'verify'])
    run('hygiene', ['bash', 'scripts/check-hygiene.sh'], 1)
    text = (OUT / 'raw/hygiene.stdout').read_text()
    assert 'alice.smith@realcorp.io' in text and '555-867-5309' in text
    assert text.count('QA-043:') == 2
elif MODE == 'qualified':
    assert head == 'e13ad8f30d89b55060a438695a4d25f3a543c6ce'
    assert git('rev-parse', 'HEAD^').decode().strip() == '58b6b7eb03266fae5a50a31c4d9204a86ff899b8'
    run('binding', [go, 'env', 'GOMOD', 'GOROOT', 'GOCACHE', 'GOMODCACHE', 'GOFLAGS'])
    assert (OUT / 'raw/binding.stdout').read_text().splitlines()[0] == str(SRC / 'go.mod')
    run('hygiene', ['bash', 'scripts/check-hygiene.sh'])
    controls_env = env.copy()
    for name in ('GIT_DIR', 'GIT_WORK_TREE', 'GIT_INDEX_FILE', 'GIT_COMMON_DIR'):
        controls_env.pop(name, None)
    run('hygiene-controls', ['bash', 'scripts/test-check-hygiene.sh'], childenv=controls_env)
    run('format', ['bash', '-c', 'test -z "$(gofmt -l cmd/circula/ops004_staging_refresh_pii_test.go)"'])
    pattern = '^TestOPS004(StagingRefreshPersonalDataScan|PersonalDataScannerSelfTest)$'
    for label, flags in [('normal', []), ('race', ['-race'])]:
        run(label, [go, 'test', *flags, '-count=1', '-timeout=120s', '-v', '-run', pattern, './cmd/circula'])
    run('vet', [go, 'vet', './cmd/circula'])
    binary = str(OUT / 'out/circula')
    run('build', [go, 'build', '-o', binary, './cmd/circula'])
    run('buildinfo', [go, 'version', '-m', binary])
    info = (OUT / 'raw/buildinfo.stdout').read_text()
    assert 'vcs.revision=' + head in info and 'vcs.modified=false' in info
else:
    raise ValueError(MODE)
(OUT / 'result.json').write_text(json.dumps({'head': head, 'tree': git('rev-parse', 'HEAD^{tree}').decode().strip(),
    'source_guards': len(paths), 'tool_guards': len(tools), 'manifest_unchanged': manifest() == before,
    'minimum_output_free': minimum[0], 'minimum_host_available': minimum[1],
    'seconds': time.monotonic() - start, 'commands': len(receipts), 'result': 'pass'}, indent=2) + '\n')
(OUT / 'manifest-private.json').write_text(json.dumps(before, indent=2) + '\n')
print((OUT / 'result.json').read_text(), end='')
