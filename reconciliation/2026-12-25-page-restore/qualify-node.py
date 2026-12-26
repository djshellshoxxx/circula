"""Bounded local Node qualification; synthetic fixtures only, no application start."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import time

root = Path(__file__).resolve().parent
old = root.parent / 'circula-currentmain-preservation-20261225/source/old-final'
node = Path('/opt/codex/runtimes/codex-primary-runtime/dependencies/node/bin/node')
os.umask(0o077)
out = root / 'native-node'
out.mkdir(exist_ok=False)
receipts = []
start = time.monotonic()
minimum = {'disk': 1 << 63, 'memory': 1 << 63}


def interrupt(signum, frame):
    raise KeyboardInterrupt(str(signum))


signal.signal(signal.SIGTERM, interrupt)
signal.signal(signal.SIGINT, interrupt)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def save(name, obj):
    p = out / name
    with p.open('w') as f:
        f.write(json.dumps(obj, indent=2) + '\n')
        f.flush()
        os.fsync(f.fileno())


def capacity():
    c = {'disk': shutil.disk_usage(out).free,
         'memory': int(next(l.split()[1] for l in Path('/proc/meminfo').read_text().splitlines()
                            if l.startswith('MemAvailable:'))) * 1024}
    for k, v in c.items():
        minimum[k] = min(minimum[k], v)
    return c


def run(cwd, args, expected=0):
    i = len(receipts)
    so, se = out / f'{i:02}.stdout', out / f'{i:02}.stderr'
    child = None
    error = reason = None
    began = time.monotonic()
    with so.open('wb') as stdout, se.open('wb') as stderr:
        try:
            c = capacity()
            assert c['disk'] >= 512 << 20 and c['memory'] >= 2 << 30
            child = subprocess.Popen([str(node), *args], cwd=cwd,
                                     env={k: os.environ[k] for k in ('PATH', 'HOME', 'LANG') if k in os.environ},
                                     stdout=stdout, stderr=stderr, start_new_session=True)
            while child.poll() is None:
                c = capacity()
                if c['disk'] < 512 << 20 or c['memory'] < 2 << 30:
                    reason = 'resource_abort'
                if time.monotonic() - began > 60 or time.monotonic() - start > 180:
                    reason = 'deadline_abort'
                if reason:
                    break
                time.sleep(0.2)
        except BaseException as exc:
            error = repr(exc)
        finally:
            handlers = {s: signal.signal(s, signal.SIG_IGN) for s in (signal.SIGTERM, signal.SIGINT)}
            if child is not None:
                for sig in (signal.SIGTERM, signal.SIGKILL):
                    try:
                        os.killpg(child.pid, sig)
                    except ProcessLookupError:
                        pass
                    if sig == signal.SIGTERM:
                        time.sleep(0.1)
                child.wait()
            stdout.flush()
            stderr.flush()
            os.fsync(stdout.fileno())
            os.fsync(stderr.fileno())
    rec = {'command': [str(node), *args], 'cwd': str(cwd), 'exit': child.returncode if child else None,
           'expected': expected, 'error': error, 'reason': reason, 'seconds': time.monotonic() - began,
           'stdout': {'file': so.name, 'bytes': so.stat().st_size, 'sha256': digest(so)},
           'stderr': {'file': se.name, 'bytes': se.stat().st_size, 'sha256': digest(se)}}
    receipts.append(rec)
    save('receipts.json', receipts)
    for signum, handler in handlers.items():
        signal.signal(signum, handler)
    assert rec['exit'] == expected and error is None and reason is None, rec
    return so.read_text()


def main():
    c = capacity()
    save('admission.json', c)
    assert c['disk'] >= 1 << 30 and c['memory'] >= 7 << 29
    inputs = {str(p): digest(p) for p in (node, Path(__file__), root / 'app.js', root / 'test_app_messages.cjs',
                                         old / 'internal/web/static/app.js', old / 'scripts/test_app_messages.cjs')}
    save('inputs.json', inputs)
    for name, app in [('baseline', old / 'internal/web/static/app.js'), ('candidate', root / 'app.js')]:
        d = out / name
        (d / 'internal/web/static').mkdir(parents=True)
        (d / 'scripts').mkdir()
        shutil.copyfile(app, d / 'internal/web/static/app.js')
        shutil.copyfile(root / 'test_app_messages.cjs', d / 'scripts/test_app_messages.cjs')
    version = run(root, ['--version']).strip()
    assert version == 'v24.24.0'
    red = run(out / 'baseline', ['--max-old-space-size=64', '--test', '--test-reporter=tap',
                                 'scripts/test_app_messages.cjs'], expected=1)
    required = [
        'persisted pageshow immediately shows the warning after a frozen page enters the warning window',
        'persisted pageshow immediately ends a session restored beyond its absolute expiry',
        'persisted pageshow hides a stale warning after a clock reversal and cancels its old expiry timer',
    ]
    failed = [line.split(' - ', 1)[1] for line in red.splitlines() if line.startswith('not ok ')]
    assert failed == required, failed
    for label, count in [('tests', 25), ('pass', 22), ('fail', 3), ('cancelled', 0), ('skipped', 0), ('todo', 0)]:
        assert f'# {label} {count}\n' in red + '\n'
    run(out / 'candidate', ['--check', 'internal/web/static/app.js'])
    run(out / 'candidate', ['--check', 'scripts/test_app_messages.cjs'])
    green = run(out / 'candidate', ['--max-old-space-size=64', '--test', '--test-reporter=tap',
                                   'scripts/test_app_messages.cjs'])
    for label, count in [('tests', 25), ('pass', 25), ('fail', 0), ('cancelled', 0), ('skipped', 0), ('todo', 0)]:
        assert f'# {label} {count}\n' in green + '\n'
    assert all(digest(Path(p)) == h for p, h in inputs.items())
    for name, app in [('baseline', old / 'internal/web/static/app.js'), ('candidate', root / 'app.js')]:
        assert digest(out / name / 'internal/web/static/app.js') == digest(app)
        assert digest(out / name / 'scripts/test_app_messages.cjs') == digest(root / 'test_app_messages.cjs')
    save('result.json', {'status': 'pass', 'node': version, 'commands': len(receipts),
                          'baseline_pass': 22, 'baseline_expected_fail': 3, 'candidate_pass': 25,
                          'skip': 0, 'minimum': minimum, 'seconds': time.monotonic() - start,
                          'scope': 'Synthetic Node VM, not browser/BFCache/Go-embedding/auth acceptance'})


try:
    main()
except BaseException as exc:
    save('result.json', {'status': 'failed', 'error': repr(exc), 'commands': len(receipts), 'minimum': minimum})
    raise
