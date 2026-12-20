#!/usr/bin/env python3
"""Bounded native QA041 continuation. No old profile is rerun or removed."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import time

SRC = Path('/workspace/scratch/7b1543290b2c/circula-qa041-seeds-20261220/checkout')
SDK = Path('/workspace/scratch/95ea9c3691cf/circula-ci-20261219.H7vhsg/sdk/go')
ROOT = Path('/home/agent/circula-qa041-native-20261220')
EXPECTED_GO = '1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f'
PRE_DISK, PRE_MEMORY = 1 << 30, 7 * (1 << 29)
ABORT_DISK, ABORT_MEMORY = 1 << 29, 2 << 30
PATH = str(SDK / 'bin') + ':/usr/local/bin:/usr/bin:/bin'
ENV = {'PATH': PATH, 'HOME': '/home/agent', 'LANG': 'C.UTF-8',
       'GOROOT': str(SDK), 'GOCACHE': str(ROOT / 'cache'),
       'GOMODCACHE': str(ROOT / 'modules'), 'GOTMPDIR': str(ROOT / 'tmp'),
       'TMPDIR': str(ROOT / 'tmp'), 'GOTOOLCHAIN': 'local', 'GOWORK': 'off',
       'GOENV': 'off', 'GOPROXY': 'off', 'GOSUMDB': 'sum.golang.org',
       'GOFLAGS': '-buildvcs=true -mod=readonly -p=2', 'GOMAXPROCS': '2',
       'GOMEMLIMIT': '700MiB', 'CGO_ENABLED': '1',
       'GORACE': 'halt_on_error=1 exitcode=66',
       'GIT_DIR': str(SRC / '.git'), 'GIT_WORK_TREE': str(SRC),
       'GIT_INDEX_FILE': str(SRC / '.git/index'),
       'GIT_CONFIG_GLOBAL': '/dev/null', 'GIT_CONFIG_NOSYSTEM': '1'}

def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()

def capacity():
    available = int(next(line.split()[1] for line in Path('/proc/meminfo').read_text().splitlines()
                         if line.startswith('MemAvailable:'))) * 1024
    return {'output_free': shutil.disk_usage(ROOT if ROOT.exists() else ROOT.parent).free,
            'host_available': available}

def git(*args):
    r = subprocess.run(['/usr/bin/git', *args], cwd=SRC, env=ENV, capture_output=True, check=True)
    return r.stdout

def source_manifest():
    paths = git('ls-files', '-z').decode().strip('\0').split('\0')
    return {p: {'sha256': digest(SRC / p), 'bytes': (SRC / p).stat().st_size}
            for p in paths}

def save(path, value):
    temporary = path.with_name(path.name + '.new')
    with temporary.open('w') as stream:
        temporary.chmod(0o600)
        stream.write(json.dumps(value, indent=2) + '\n')
        stream.flush()
        os.fsync(stream.fileno())
    temporary.replace(path)
    fd = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
    try: os.fsync(fd)
    finally: os.close(fd)

def stop_group(child):
    try: os.killpg(child.pid, signal.SIGTERM)
    except ProcessLookupError: pass
    time.sleep(0.2)
    # A leader may exit while compiler/test descendants are still running.
    try: os.killpg(child.pid, signal.SIGKILL)
    except ProcessLookupError: pass
    child.wait()

def interrupted(signum, frame):
    raise KeyboardInterrupt(f'signal {signum}')

def main():
    signal.signal(signal.SIGTERM, interrupted)
    signal.signal(signal.SIGINT, interrupted)
    mode = sys.argv[1]
    assert mode in ('format', 'helper', 'trace')
    assert digest(SDK / 'bin/go') == EXPECTED_GO
    if mode == 'format':
        ROOT.mkdir(exist_ok=True)
        (ROOT / 'cache').mkdir(exist_ok=True)
        (ROOT / 'tmp').mkdir(exist_ok=True)
        (ROOT / 'modules').mkdir(exist_ok=True)
    label = sys.argv[2] if len(sys.argv) > 2 else mode
    assert '/' not in label and label not in ('', '.', '..')
    out = ROOT / label
    out.mkdir(exist_ok=False)
    initial = capacity()
    observations = [initial]
    if len(sys.argv) > 3 and sys.argv[3] == 'wait-capacity':
        deadline = time.monotonic() + 30
        consecutive = 0
        while time.monotonic() < deadline:
            initial = capacity()
            observations.append(initial)
            if initial['output_free'] >= PRE_DISK and initial['host_available'] >= PRE_MEMORY:
                consecutive += 1
                if consecutive == 5: break
            else: consecutive = 0
            time.sleep(0.2)
        if consecutive < 5:
            save(out / 'admission.json', {'observations': observations, 'stable': False})
            save(out / 'result.json', {'status': 'admission_blocked', 'children': 0})
            print(json.dumps({'status': 'admission_blocked', **initial}), flush=True)
            return 2
    save(out / 'admission.json', {'observations': observations, 'initial': initial})
    if initial['output_free'] < PRE_DISK or initial['host_available'] < PRE_MEMORY:
        save(out / 'result.json', {'status': 'admission_blocked', 'children': 0})
        print(json.dumps({'status': 'admission_blocked', **initial}), flush=True)
        return 2
    paths = [p for p in git('diff', '--name-only', '182e85be48125684be6547b01c29f5e36cbe0f7f').decode().splitlines()
             if p.endswith('.go')]
    assert len(paths) == 19 and all(p.endswith('.go') for p in paths)
    before = source_manifest()
    tools = {str(SDK / 'bin' / x): digest(SDK / 'bin' / x) for x in ('go', 'gofmt')}
    tool_dir = SDK / 'pkg/tool/linux_amd64'
    for name in ('compile', 'link', 'asm', 'cgo'):
        tools[str(tool_dir / name)] = digest(tool_dir / name)
    save(out / 'manifest.json', {'source': before, 'tools': tools,
         'head': git('rev-parse', 'HEAD').decode().strip(), 'environment': ENV})
    if mode == 'format':
        commands = [[str(SDK / 'bin/gofmt'), '-w', *paths]]
    elif mode == 'trace':
        commands = [[str(SDK / 'bin/go'), 'run', './scripts/traceability', '-head',
                     git('rev-parse', '--short', 'HEAD').decode().strip(), '-o', 'docs/TRACEABILITY.md'],
                    [str(SDK / 'bin/go'), 'run', './scripts/traceability', '-check', '-o', 'docs/TRACEABILITY.md']]
    else:
        commands = [[str(SDK / 'bin/go'), 'version'],
                    [str(SDK / 'bin/go'), 'env', '-json', 'GOMOD', 'GOWORK', 'GOROOT', 'GOCACHE',
                     'GOMODCACHE', 'GOFLAGS', 'GOTOOLCHAIN', 'CGO_ENABLED'],
                    [str(SDK / 'bin/go'), 'list', '-deps', '-f', '{{if not .Standard}}{{.ImportPath}}{{end}}',
                     './internal/testutil/testrand']]
        commands += [[str(SDK / 'bin/go'), 'test', '-count=1', '-v', './internal/testutil/testrand'],
                         [str(SDK / 'bin/go'), 'test', '-race', '-count=1', '-v', './internal/testutil/testrand']]
    started = time.monotonic()
    minimum = dict(initial)
    receipts = []
    failure = None
    try:
        for i, command in enumerate(commands):
            if mode != 'format':
                assert source_manifest() == before, 'source changed'
            assert all(digest(Path(p)) == h for p, h in tools.items()), 'tool changed'
            for k, v in capacity().items(): minimum[k] = min(minimum[k], v)
            assert minimum['output_free'] >= ABORT_DISK and minimum['host_available'] >= ABORT_MEMORY
            stdout, stderr = out / f'{i:02d}.stdout', out / f'{i:02d}.stderr'
            for path in (stdout, stderr): path.touch(mode=0o600)
            child_started = time.monotonic()
            save(out / 'launch.json', {'command_index': i, 'command': command, 'state': 'about_to_launch'})
            child = None
            reason = None
            monitor_error = None
            previous_handlers = None
            with stdout.open('wb') as so, stderr.open('wb') as se:
                try:
                    child = subprocess.Popen(command, cwd=SRC, env=ENV, stdout=so, stderr=se, start_new_session=True)
                    save(out / 'launch.json', {'command_index': i, 'command': command,
                                             'state': 'running', 'pid': child.pid})
                    while child.poll() is None:
                        c = capacity()
                        for k, v in c.items(): minimum[k] = min(minimum[k], v)
                        elapsed = time.monotonic()
                        if c['output_free'] < ABORT_DISK or c['host_available'] < ABORT_MEMORY:
                            reason = 'resource_abort'
                        elif elapsed - child_started > 240 or elapsed - started > 600:
                            reason = 'deadline_abort'
                        if reason: break
                        time.sleep(0.2)
                except BaseException as error:
                    monitor_error = repr(error)
                    reason = reason or 'monitor_exception'
                finally:
                    previous_handlers = {sig: signal.signal(sig, signal.SIG_IGN)
                                         for sig in (signal.SIGINT, signal.SIGTERM)}
                    try:
                        if child is not None: stop_group(child)
                    finally:
                        so.flush(); se.flush()
                        os.fsync(so.fileno()); os.fsync(se.fileno())
                rc = child.returncode if child is not None else None
            receipt = {'command': command, 'exit': rc, 'reason': reason,
                       'monitor_error': monitor_error,
                       'seconds': time.monotonic() - child_started,
                       'stdout': {'bytes': stdout.stat().st_size, 'sha256': digest(stdout)},
                       'stderr': {'bytes': stderr.stat().st_size, 'sha256': digest(stderr)}}
            receipts.append(receipt)
            save(out / 'receipts.json', receipts)
            for sig, handler in previous_handlers.items(): signal.signal(sig, handler)
            print(json.dumps({'command': i, 'exit': rc, 'reason': reason}), flush=True)
            if rc or reason:
                raise RuntimeError(f'command {i}: exit={rc}, reason={reason}')
            if mode == 'helper' and i == 0:
                assert stdout.read_text().strip() == 'go version go1.26.12 linux/amd64'
            if mode == 'helper' and i == 1:
                binding = json.loads(stdout.read_text())
                assert binding['GOMOD'] == str(SRC / 'go.mod')
                assert binding['GOWORK'] == 'off'
                for key in ('GOROOT', 'GOCACHE', 'GOMODCACHE', 'GOFLAGS', 'GOTOOLCHAIN', 'CGO_ENABLED'):
                    assert binding[key] == ENV[key], key
            if mode == 'helper' and i == 2:
                assert stdout.read_text().split() == ['github.com/djshellshoxxx/circula/internal/testutil/testrand']
            if mode != 'format':
                after = source_manifest()
                if mode == 'trace' and i == 0:
                    assert all(after[p] == value for p, value in before.items() if p != 'docs/TRACEABILITY.md')
                    before = after
                    save(out / 'generated-manifest.json', after)
                else:
                    assert after == before, 'source changed'
        if mode == 'format':
            after = source_manifest()
            assert all(after[p] == value for p, value in before.items() if p not in paths)
            save(out / 'formatted-manifest.json', after)
    except BaseException as error:
        failure = repr(error)
    save(out / 'result.json', {'status': 'failed' if failure else 'pass', 'failure': failure,
                             'commands': len(receipts), 'minimum': minimum,
                             'seconds': time.monotonic() - started})
    return int(failure is not None)

if __name__ == '__main__':
    sys.exit(main())
