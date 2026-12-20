"""Isolated dependency graph qualification; never activates application E2E."""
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
out = Path(os.environ['RUNNER_TEMP']) / 'dependency-evidence'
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
    c=capacity();save('admission.json',c)
    assert c['disk']>=1<<30 and c['memory']>=7*(1<<29)
    assert digest(Path(__file__))==request['controller_sha256']
    assert git('rev-parse','HEAD')==request['baseline'];clean()
    patch=Path(__file__).with_name('prepared.patch');assert digest(patch)==request['patch_sha256']
    git('apply','--index','--check',str(patch));git('apply','--index',str(patch))
    assert git('write-tree')==request['prepared_tree']
    git('-c','user.name=Circula qualification','-c','user.email=circula-qualification@users.noreply.github.com','-c','commit.gpgsign=false','commit','-m','Prepare exact dependency intent')
    clean();assert run('go','version')=='go version go1.26.12 linux/amd64'
    assert run('go','env','GOMOD')==str(source/'go.mod')
    sdk=Path(run('go','env','GOROOT'));tools={}
    for n in ('go','gofmt'):
        p=sdk/'bin'/n;tools[str(p)]=digest(p)
    for n in ('compile','link','asm','cgo'):
        p=sdk/'pkg/tool/linux_amd64'/n;tools[str(p)]=digest(p)
    save('tools.json',{'sdk':tools,'controller_sha256':digest(Path(__file__)),'python':sys.version})
    run('go','mod','tidy')
    run('go','mod','download','-json')
    run('go','mod','verify')
    graph=run('go','list','-m','-json','all');(out/'module-graph.jsonstream').write_text(graph+'\n')
    decoder=json.JSONDecoder();remaining=graph;modules=[]
    while remaining.strip():
        obj,offset=decoder.raw_decode(remaining.lstrip());modules.append(obj);remaining=remaining.lstrip()[offset:]
    evidence=[]
    for i,module in enumerate(modules):
        if module.get('Main') or not module.get('Dir'):continue
        directory=Path(module['Dir'])
        candidates=[directory/'go.mod']+[p for p in directory.iterdir() if p.is_file() and (p.name.lower().startswith(('license','licence','copying')))]
        for path in candidates:
            if not path.is_file():continue
            assert path.stat().st_size<200000
            dest=out/'module-sources'/str(i)/path.name;dest.parent.mkdir(parents=True,exist_ok=True);shutil.copyfile(path,dest)
            evidence.append({'module':module['Path'],'version':module.get('Version'),'file':str(dest.relative_to(out)),'sha256':digest(dest),'bytes':dest.stat().st_size})
    selected={m['Path']:m.get('Version') for m in modules if m['Path'] in request['required_versions']}
    assert selected==request['required_versions'],'resolved graph changed selected versions'
    assert all(any(e['module']==name and e['file'].endswith('/go.mod') for e in evidence) for name in selected)
    save('selected-versions.json',selected)
    save('module-source-manifest.json',evidence)
    text=(source/'go.mod').read_text()
    for module,version in request['required_versions'].items():
        assert __import__('re').search(r'(?m)^\s*'+__import__('re').escape(module)+' '+__import__('re').escape(version)+r'(?:\s|$)',text),'intended version changed: '+module
    run('go','mod','tidy','-diff')
    run('bash','scripts/licenses.sh')
    run('bash','scripts/licenses.sh','--check')
    changed=git('diff','--name-only').splitlines();assert set(changed)<=set(['go.mod','go.sum','docs/legal/DEPENDENCIES.md'])
    assert 'The product is dual licensed (AGPL-3.0-only and a' in (source/'docs/legal/DEPENDENCIES.md').read_text()
    git('add','go.mod','go.sum','docs/legal/DEPENDENCIES.md')
    git('-c','user.name=Circula qualification','-c','user.email=circula-qualification@users.noreply.github.com','-c','commit.gpgsign=false','commit','-m','Resolve combined module graph and regenerate licence catalogue')
    clean();sha=git('rev-parse','HEAD');tree=git('write-tree')
    for f in ('go.mod','go.sum','docs/legal/DEPENDENCIES.md'):
        dest=out/'final'/f;dest.parent.mkdir(parents=True,exist_ok=True);shutil.copyfile(source/f,dest)
    save('source.json',{'runner_commit':sha,'tree':tree,'request':request})
    patchout=run('git','diff','--binary','--full-index',request['baseline'],sha)
    (out/'complete.patch').write_text(patchout+'\n')
    binary=out/'circula';run('go','build','-o',str(binary),'./cmd/circula')
    info=run('go','version','-m',str(binary));assert 'vcs.revision='+sha in info and 'vcs.modified=false' in info
    assert git('write-tree')==tree;clean()
    files=git('ls-files').splitlines()
    save('source-manifest.json',{f:{'bytes':(source/f).stat().st_size,'sha256':digest(source/f)} for f in files})
    assert all(digest(Path(path))==expected for path,expected in tools.items())
    assert digest(Path(__file__))==request['controller_sha256']
    save('result.json',{'status':'pass','source':sha,'tree':tree,'commands':len(receipts),'minimum':minimum,'seconds':time.monotonic()-started})

try:main()
except BaseException as exc:
    save('result.json',{'status':'failed','error':repr(exc),'commands':len(receipts),'minimum':minimum})
    raise
