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
out = Path(os.environ['RUNNER_TEMP']) / 'composed-evidence'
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
    import base64, socket, sqlite3, urllib.request
    c = capacity(); save('admission.json', c)
    assert c['disk'] >= 1 << 30 and c['memory'] >= 7 * (1 << 29)
    assert digest(Path(__file__)) == request['controller_sha256']
    assert git('rev-parse', 'HEAD') == request['baseline']; clean()
    patch = Path(__file__).with_name('prepared.patch')
    assert digest(patch) == request['patch_sha256']
    git('apply', '--index', '--check', str(patch));git('apply', '--index', str(patch))
    assert git('write-tree') == request['prepared_tree']
    git('-c','user.name=Circula qualification','-c','user.email=circula-qualification@users.noreply.github.com',
        '-c','commit.gpgsign=false','commit','-m','Prepare exact released-aid composition')
    clean()
    assert run('go','version') == 'go version go1.26.12 linux/amd64'
    assert run('go','env','GOMOD') == str(source/'go.mod')
    sdk = Path(run('go','env','GOROOT'))
    tools = {str(sdk/'bin'/n):digest(sdk/'bin'/n) for n in ('go','gofmt')}
    for n in ('compile','link','asm','cgo'):
        f=sdk/'pkg/tool/linux_amd64'/n;tools[str(f)]=digest(f)
    save('tools.json', {'sdk':tools,'controller_sha256':digest(Path(__file__)), 'python':sys.version})
    run('go','mod','verify')
    run('go','run','./scripts/traceability','-head',request['input_head'],'-o','docs/TRACEABILITY.md')
    changed=git('diff','--name-only').splitlines()
    assert changed == ['docs/TRACEABILITY.md']
    git('add','docs/TRACEABILITY.md')
    git('-c','user.name=Circula qualification','-c','user.email=circula-qualification@users.noreply.github.com',
        '-c','commit.gpgsign=false','commit','-m','Regenerate composed-aid traceability once')
    clean(); final_sha=git('rev-parse','HEAD');final_tree=git('write-tree')
    shutil.copyfile(source/'docs/TRACEABILITY.md',out/'TRACEABILITY.md')
    save('source.json', {'runner_commit':final_sha,'final_tree':final_tree,'request':request})
    run('go','run','./scripts/traceability','-check','-o','docs/TRACEABILITY.md')
    binary=out/'circula';run('go','build','-o',str(binary),'./cmd/circula')
    info=run('go','version','-m',str(binary))
    assert 'vcs.revision='+final_sha in info and 'vcs.modified=false' in info
    state=out/'state';state.mkdir()
    with socket.socket() as sock:
        sock.bind(('127.0.0.1',0));port=sock.getsockname()[1]
    origin=f'http://127.0.0.1:{port}'
    server_env={k:env[k] for k in ('PATH','HOME','LANG') if k in env}
    server_env.update(CIRCULA_LISTEN=f'127.0.0.1:{port}',CIRCULA_PUBLIC_BASE_URL=origin,
        CIRCULA_DATABASE=str(state/'circula.db'),CIRCULA_BACKUP_DIR=str(state/'backups'),
        CIRCULA_BACKUP_INTERVAL='0',CIRCULA_MIGRATE_MODE='auto',CIRCULA_COOKIE_SECURE='true',
        CIRCULA_BACKUP_ENCRYPTION_KEY=base64.b64encode(os.urandom(32)).decode(),
        CIRCULA_BACKUP_KEY=base64.b64encode(os.urandom(32)).decode())
    # Only a fresh synthetic loopback database and anonymous GETs. No accounts,
    # networks, setup, login, activity switches, plaintext mode or E2E setup.
    server=None
    with (out/'server.stdout').open('wb') as so,(out/'server.stderr').open('wb') as se:
        try:
            server=subprocess.Popen([str(binary),'serve'],env=server_env,stdout=so,stderr=se,start_new_session=True)
            deadline=time.monotonic()+30
            while True:
                assert server.poll() is None,'server exited before ready'
                assert time.monotonic()<deadline,'readiness timeout'
                c=capacity();assert c['disk']>=512<<20 and c['memory']>=2<<30
                try:
                    with urllib.request.urlopen(origin+'/healthz',timeout=1) as response:
                        if response.status==200:break
                except OSError:time.sleep(0.1)
            with urllib.request.urlopen(origin+'/static/app.js',timeout=5) as response:
                body=response.read();status=response.status;ctype=response.headers.get('Content-Type')
            assert status==200 and body==(source/'internal/web/static/app.js').read_bytes()
            (out/'served-app.js').write_bytes(body)
            save('delivery.json', {'status':status,'content_type':ctype,'bytes':len(body),
                'sha256':hashlib.sha256(body).hexdigest(),'cookie_secure':True,
                'backup_require_encryption':'default true','backup_allow_plaintext_synthetic':'default false',
                'scope':'anonymous loopback GET only; no authenticated template/browser journey'})
        finally:
            handlers={s:signal.signal(s,signal.SIG_IGN) for s in (signal.SIGINT,signal.SIGTERM)}
            if server is not None:
                try:os.killpg(server.pid,signal.SIGTERM)
                except ProcessLookupError:pass
                try:server.wait(timeout=5)
                except subprocess.TimeoutExpired:pass
                try:os.killpg(server.pid,signal.SIGKILL)
                except ProcessLookupError:pass
                server.wait()
            so.flush();se.flush();os.fsync(so.fileno());os.fsync(se.fileno())
            for s,h in handlers.items():signal.signal(s,h)
    assert server.returncode==0, 'server did not stop cleanly'
    with sqlite3.connect(state/'circula.db') as db:
        counts={name:db.execute('SELECT COUNT(*) FROM '+name).fetchone()[0] for name in ('persons','networks')}
    assert counts=={'persons':0,'networks':0};save('fixture-counts.json',counts)
    assert git('write-tree')==final_tree;clean()
    manifest={f:{'bytes':(source/f).stat().st_size,'sha256':digest(source/f)} for f in git('ls-files').splitlines()}
    save('source-manifest.json',manifest)
    save('result.json',{'status':'pass','source':final_sha,'tree':final_tree,'commands':len(receipts),'minimum':minimum,'seconds':time.monotonic()-started})

try:main()
except BaseException as exc:
    save('result.json',{'status':'failed','error':repr(exc),'commands':len(receipts),'minimum':minimum})
    raise

