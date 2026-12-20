import hashlib
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import time

ROOT = Path(__file__).resolve().parent
SRC = ROOT.parent / 'checkout'
SDK = Path('/workspace/scratch/95ea9c3691cf/circula-ci-20261219.H7vhsg/sdk/go')
BASE = Path('/workspace/scratch/95ea9c3691cf/circula-ci-20261219.H7vhsg')
os.umask(0o077)
for name in ('raw', 'tmp', 'out'):
    (ROOT / name).mkdir(exist_ok=False)
env = os.environ.copy()
env.update(GOROOT=str(SDK), PATH=str(SDK / 'bin') + os.pathsep + env['PATH'],
           GOCACHE=str(BASE / 'cache'), GOMODCACHE=str(BASE / 'modules'),
           GOTOOLCHAIN='local', GOWORK='off', GOENV='off', GOPROXY='off',
           GOSUMDB='sum.golang.org', GOFLAGS='-buildvcs=true -p=2',
           GIT_DIR=str(SRC / '.git'), GIT_WORK_TREE=str(SRC),
           GIT_INDEX_FILE=str(SRC / '.git/index'), GIT_CONFIG_GLOBAL='/dev/null',
           GIT_CONFIG_NOSYSTEM='1', TMPDIR=str(ROOT / 'tmp'), GOTMPDIR=str(ROOT / 'tmp'),
           GOMAXPROCS='2', GOMEMLIMIT='700MiB',
           GORACE='halt_on_error=1 exitcode=66')

def git(*args):
    return subprocess.check_output(['git', *args], cwd=SRC, env=env)

head = git('rev-parse', 'HEAD').decode().strip()
assert head == '669d0396afa33e9010bfa667568c8ba0b7bbae87'
assert not git('status', '--porcelain', '--untracked-files=all')
paths = [os.fsdecode(p) for p in git('ls-files', '-z').split(b'\0') if p]
tool_paths = [SDK / 'bin/go', SDK / 'VERSION']
tool_paths += [SDK / 'pkg/tool/linux_amd64' / n for n in ('compile', 'link', 'asm', 'cgo')]

def digest(path):
    path = Path(path)
    content = os.readlink(path).encode() if path.is_symlink() else path.read_bytes()
    return hashlib.sha256(content).hexdigest()

def manifest():
    return {str(p): digest(p) for p in [*(SRC / p for p in paths), *tool_paths]}

before = manifest()
assert before[str(SDK / 'bin/go')] == '1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f'

def capacity():
    mem = next(int(l.split()[1]) * 1024 for l in Path('/proc/meminfo').read_text().splitlines() if l.startswith('MemAvailable:'))
    return shutil.disk_usage(ROOT).free, mem

disk, memory = capacity()
assert disk >= 1024**3 and memory >= 3584 * 1024**2, (disk, memory)
minimum = [disk, memory]
start = time.monotonic()
receipts = []

def run(label, args):
    assert manifest() == before
    assert git('rev-parse', 'HEAD').decode().strip() == head
    assert not git('status', '--porcelain', '--untracked-files=all')
    stdout, stderr = ROOT / 'raw' / (label + '.stdout'), ROOT / 'raw' / (label + '.stderr')
    opened = time.monotonic()
    aborted = None
    with stdout.open('xb') as out, stderr.open('xb') as err:
        child = subprocess.Popen(args, cwd=SRC, env=env, stdout=out, stderr=err, start_new_session=True)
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
        result = {'label': label, 'args': args, 'exit_code': child.returncode,
                  'seconds': time.monotonic() - opened, 'aborted': aborted,
                  'stdout': {'bytes': stdout.stat().st_size, 'sha256': digest(stdout)},
                  'stderr': {'bytes': stderr.stat().st_size, 'sha256': digest(stderr)}}
        receipts.append(result)
        (ROOT / 'receipts.json').write_text(json.dumps(receipts, indent=2) + '\n')
        assert aborted is None and child.returncode == 0, result
    assert manifest() == before
    assert git('rev-parse', 'HEAD').decode().strip() == head
    assert not git('status', '--porcelain', '--untracked-files=all')

go = str(SDK / 'bin/go')
run('binding', [go, 'env', 'GOMOD', 'GOROOT', 'GOCACHE', 'GOMODCACHE', 'GOFLAGS'])
assert (ROOT / 'raw/binding.stdout').read_text().splitlines()[0] == str(SRC / 'go.mod')
pattern = '^(TestGOV018WriteOffAppearsInChangeLogAndMemberHistory|TestGOV018_WriteOffVisibleInAuditAndHistory|TestQA022MemberLimitReductionNoticeAndChangeLogEntry)$'
for label, flags in [('normal', []), ('race', ['-race'])]:
    run(label, [go, 'test', *flags, '-count=1', '-timeout=90s', '-v', '-run', pattern, './internal/service'])
run('vet', [go, 'vet', './internal/service'])
binary = str(ROOT / 'out/circula')
run('build', [go, 'build', '-o', binary, './cmd/circula'])
run('buildinfo', [go, 'version', '-m', binary])
info = (ROOT / 'raw/buildinfo.stdout').read_text()
assert 'vcs.revision=' + head in info and 'vcs.modified=false' in info
(ROOT / 'result.json').write_text(json.dumps({'head': head, 'source_guards': len(paths),
    'tool_guards': len(tool_paths), 'manifest_unchanged': manifest() == before,
    'minimum_output_free': minimum[0], 'minimum_host_available': minimum[1],
    'seconds': time.monotonic() - start, 'commands': len(receipts), 'result': 'pass'}, indent=2) + '\n')
(ROOT / 'manifest-private.json').write_text(json.dumps(before, indent=2) + '\n')
print((ROOT / 'result.json').read_text(), end='')
