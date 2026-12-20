"""Isolated consolidated Go/Node runtime qualification; never activates application E2E."""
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
out = Path(os.environ['RUNNER_TEMP']) / 'core27-evidence'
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

def run(*command, timeout=900):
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
                if time.monotonic() - began > timeout or time.monotonic() - started > 5400: reason = 'deadline_abort'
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
    for path, stream in ((so,sys.stdout),(se,sys.stderr)):
        if path.stat().st_size<=65536:print(path.read_text(),end='',file=stream,flush=True)
        else:print('Complete stream retained in artifact: '+path.name+' ('+str(path.stat().st_size)+' bytes)',file=stream,flush=True)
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

def go_events(name, text, required=(), all_packages=None):
    events=[json.loads(line) for line in text.splitlines() if line.strip()]
    terminal=[e for e in events if e.get('Action') in ('pass','fail','skip')]
    keys=[(e.get('Package'),e.get('Test')) for e in terminal]
    assert len(keys)==len(set(keys)),'duplicate terminal event'
    assert not any(e['Action']=='fail' for e in terminal)
    packages={e['Package']:e['Action'] for e in terminal if not e.get('Test')}
    if all_packages is not None:assert set(packages)==set(all_packages),'package coverage mismatch'
    passed={e.get('Test') for e in terminal if e.get('Test') and e['Action']=='pass'}
    assert set(required)<=passed,'required named test missing/skipped'
    summary={'package_pass':sum(v=='pass' for v in packages.values()),'package_skip_or_no_test':sum(v=='skip' for v in packages.values()),'test_subtest_pass':sum(bool(e.get('Test')) and e['Action']=='pass' for e in terminal),'test_subtest_skip':sum(bool(e.get('Test')) and e['Action']=='skip' for e in terminal),'terminal_events':len(terminal),'required':required,'packages':packages}
    save(name+'-summary.json',summary)
    return summary

def main():
    c=capacity();save('admission.json',c);assert c['disk']>=1<<30 and c['memory']>=7*(1<<29)
    assert digest(Path(__file__))==request['controller_sha256']
    assert git('rev-parse','HEAD')==request['baseline'];clean()
    patch=Path(__file__).with_name('prepared.patch');assert digest(patch)==request['patch_sha256']
    git('apply','--index','--check',str(patch));git('apply','--index',str(patch));assert git('write-tree')==request['prepared_tree']
    git('-c','user.name=Circula qualification','-c','user.email=circula-qualification@users.noreply.github.com','-c','commit.gpgsign=false','commit','-m','Prepare exact released27path composition');clean()
    assert run('go','version')=='go version go1.26.12 linux/amd64';assert run('go','env','GOMOD')==str(source/'go.mod')
    sdk=Path(run('go','env','GOROOT'));tools={}
    for n in ('go','gofmt'):
        p=sdk/'bin'/n;tools[str(p)]=digest(p)
    for n in ('compile','link','asm','cgo'):
        p=sdk/'pkg/tool/linux_amd64'/n;tools[str(p)]=digest(p)
    node=run('node','--version');assert int(node.removeprefix('v').split('.')[0])>=22
    save('tools.json',{'sdk':tools,'node':node,'python':sys.version,'controller_sha256':digest(Path(__file__))})
    run('go','mod','download');run('go','mod','verify')
    for path,wanted in request['dependency_files'].items():assert digest(source/path)==wanted
    run('go','run','./scripts/traceability','-head',request['input_head'],'-o','docs/TRACEABILITY.md')
    assert git('diff','--name-only').splitlines()==['docs/TRACEABILITY.md']
    git('add','docs/TRACEABILITY.md');git('-c','user.name=Circula qualification','-c','user.email=circula-qualification@users.noreply.github.com','-c','commit.gpgsign=false','commit','-m','Regenerate consolidated27path traceability once')
    clean();sha=git('rev-parse','HEAD');tree=git('write-tree');shutil.copyfile(source/'docs/TRACEABILITY.md',out/'TRACEABILITY.md');save('source.json',{'runner_commit':sha,'tree':tree,'request':request})
    run('go','run','./scripts/traceability','-check','-o','docs/TRACEABILITY.md')
    packages=run('go','list','./...').splitlines()
    # Full ordinary suite, no -short/no exclusions; complete JSON stays in RAW.
    text=run('go','test','-json','-count=1','-p','2','-timeout','60m','./...',timeout=3600)
    normal=go_events('normal',text,['TestAPIMatchesOpenAPI','TestEqualizeArgonParamsMatrix','TestCommittedPostingsSurviveReopenAndVerify','TestQA041NoDirectRandomImportsInTests'],packages)
    tests=['TestEqualizeArgonParamsMatrix','TestEqualizeVerifyLoginPasswordDifferentThreadsRunsFullTargetPass']
    text=run('go','test','-race','-json','-count=1','-p','2','-timeout','15m','-run','^('+'|'.join(tests)+')$','./internal/service')
    auth=go_events('race-auth',text,tests)
    tests=['TestCommittedPostingsSurviveReopenAndVerify','TestPostingFailingMidwayLeavesNoPartialRows','TestConcurrentWritersNeverSilentlyLoseWrites','TestCommitAcknowledgmentFailurePreservesPostingAndReplay']
    text=run('go','test','-race','-json','-count=1','-p','2','-timeout','15m','-run','^('+'|'.join(tests)+')$','./internal/store')
    store=go_events('race-store',text,tests)
    text=run('go','test','-race','-json','-count=1','-p','2','-timeout','15m','./internal/contract','./internal/testutil/testrand')
    contract=go_events('race-contract-helper',text,['TestAPIMatchesOpenAPI','TestQA041NoDirectRandomImportsInTests'],['github.com/djshellshoxxx/circula/internal/contract','github.com/djshellshoxxx/circula/internal/testutil/testrand'])
    text=run('node','--test-reporter=tap','--test','scripts/test_app_messages.cjs',timeout=60)
    for label,value in [('tests',21),('pass',21),('fail',0),('cancelled',0),('skipped',0),('todo',0)]:assert ('# '+label+' '+str(value)+'\n') in text+'\n'
    run('node','--check','internal/web/static/app.js',timeout=60)
    binary=out/'circula';run('go','build','-o',str(binary),'./cmd/circula');info=run('go','version','-m',str(binary));assert 'vcs.revision='+sha in info and 'vcs.modified=false' in info
    assert git('write-tree')==tree;clean()
    files=git('ls-files').splitlines();save('source-manifest.json',{f:{'bytes':(source/f).stat().st_size,'sha256':digest(source/f)} for f in files})
    for path,wanted in request['dependency_files'].items():assert digest(source/path)==wanted
    assert all(digest(Path(p))==h for p,h in tools.items());assert digest(Path(__file__))==request['controller_sha256']
    save('result.json',{'status':'pass','source':sha,'tree':tree,'commands':len(receipts),'minimum':minimum,'seconds':time.monotonic()-started,'normal':normal,'race_auth':auth,'race_store':store,'race_contract_helper':contract,'node_tests_pass':21})

try:main()
except BaseException as exc:
    save('result.json',{'status':'failed','error':repr(exc),'commands':len(receipts),'minimum':minimum})
    raise
