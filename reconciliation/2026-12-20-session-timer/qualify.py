import hashlib
import json
import os
from pathlib import Path
import signal
import subprocess
import shutil
import time

src = Path.cwd()
receipt = Path(__file__).resolve().parent
out = Path(os.environ['RUNNER_TEMP']) / 'timer-evidence'
out.mkdir()
request = json.loads((receipt / 'source.json').read_text())
def sha(p): return hashlib.sha256(p.read_bytes()).hexdigest()
def save(name, value): (out / name).write_text(json.dumps(value, indent=2) + '\n')
records = []
def command(args, cwd=src, expected=0):
    i = len(records)
    child = subprocess.Popen(args, cwd=cwd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, start_new_session=True,
                             env={k: os.environ[k] for k in ('PATH', 'HOME', 'LANG') if k in os.environ})
    timeout = False
    try: stdout, stderr = child.communicate(timeout=60)
    except subprocess.TimeoutExpired:
        timeout = True
    finally:
        try: os.killpg(child.pid, signal.SIGTERM)
        except ProcessLookupError: pass
        try: os.killpg(child.pid, signal.SIGKILL)
        except ProcessLookupError: pass
        child.wait()
    if timeout: stdout, stderr = child.communicate()
    (out / f'{i:02d}.stdout').write_bytes(stdout); (out / f'{i:02d}.stderr').write_bytes(stderr)
    record = {'args': args, 'exit': child.returncode, 'expected': expected, 'timeout': timeout,
              'stdout_sha256': hashlib.sha256(stdout).hexdigest(), 'stderr_sha256': hashlib.sha256(stderr).hexdigest()}
    records.append(record); save('receipts.json', records)
    print(json.dumps(record), flush=True);print(stdout.decode(), end='', flush=True);print(stderr.decode(), end='', flush=True)
    assert child.returncode == expected and not timeout
    return stdout.decode().strip()
try:
    assert sha(Path(__file__)) == request['controller_sha256']
    assert shutil.disk_usage(out).free >= 1 << 30
    assert int(next(x.split()[1] for x in Path('/proc/meminfo').read_text().splitlines() if x.startswith('MemAvailable:'))) * 1024 >= 7 * (1 << 29)
    assert command(['git', 'rev-parse', 'HEAD']) == request['baseline']
    assert command(['git', 'status', '--porcelain']) == ''
    baseline = out / 'baseline'
    (baseline / 'internal/web/static').mkdir(parents=True);(baseline / 'scripts').mkdir()
    shutil.copyfile(src / 'internal/web/static/app.js', baseline / 'internal/web/static/app.js')
    patch = receipt / 'repair.patch'
    assert sha(patch) == request['patch_sha256']
    command(['git', 'apply', '--index', '--check', str(patch)])
    command(['git', 'apply', '--index', str(patch)])
    assert command(['git', 'write-tree']) == request['tree']
    shutil.copyfile(src / 'scripts/test_app_messages.cjs', baseline / 'scripts/test_app_messages.cjs')
    command(['node', '--version'])
    red = command(['node', '--max-old-space-size=64', '--test', '--test-name-pattern=^long session warning', 'scripts/test_app_messages.cjs'], cwd=baseline, expected=1)
    assert '# fail 3' in red
    green = command(['node', '--max-old-space-size=64', '--test', 'scripts/test_app_messages.cjs'])
    assert '# fail 0' in green and '# skipped 0' in green
    command(['node', '--max-old-space-size=64', '--check', 'internal/web/static/app.js'])
    command(['git', 'diff', '--check', '--cached'])
    assert command(['git', 'write-tree']) == request['tree']
    save('source-manifest.json', {f:sha(src/f) for f in ['scripts/test_app_messages.cjs','internal/web/static/app.js']})
    save('result.json', {'status':'pass','tree':request['tree'],'commands':len(records),'controller_sha256':sha(Path(__file__))})
except BaseException as error:
    save('result.json', {'status':'failed','error':repr(error),'commands':len(records)})
    raise
