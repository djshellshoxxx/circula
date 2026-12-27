"""Native Intel macOS cooperative POSIX runtime. Import is passive; no host probes."""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess
import sys
import time
INPUT=Path(__file__).resolve().parent
SOURCE=OUT=START=None
ENV={};RECEIPTS=[];SNAPSHOT={};MINIMUM={'disk':1<<63,'memory':1<<63}
SDK_GO=None
ACTIVE=None
OBSERVATIONS=0
EVIDENCE='backup216-main-combination-macos-evidence'
CHILD_TIMEOUT=900
ROOT_TIMEOUT=1800
OUTPUT_BUDGET=128<<20


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def digest(path):
    h = hashlib.sha256()
    with path.open('rb') as stream:
        for chunk in iter(lambda: stream.read(1 << 20), b''):
            h.update(chunk)
    return h.hexdigest()


def sync_dir(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def save_bytes(name, raw):
    path = OUT / name
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary = path.with_name(path.name + '.new')
    with temporary.open('xb') as stream:
        stream.write(raw)
        stream.flush()
        os.fsync(stream.fileno())
    temporary.replace(path)
    sync_dir(path.parent)


def save(name, value):
    save_bytes(name, (json.dumps(value, sort_keys=True, indent=2) + '\n').encode())


def parse_vm_stat(raw):
    """Free+inactive page-count heuristic; not MemAvailable or immediate availability."""
    require(type(raw) is bytes and len(raw)<=65536,'bounded vm_stat bytes required')
    text = raw.decode('ascii', errors='strict')
    headers = re.findall(r'^Mach Virtual Memory Statistics: \(page size of ([1-9][0-9]*) bytes\)', text, re.M)
    require(len(headers) == 1, 'vm_stat page-size header absent/duplicated')
    counts = {}
    for label in ('Pages free', 'Pages inactive'):
        matches = re.findall(r'^' + label + r':\s+([0-9]+)\.\s*$', text, re.M)
        require(len(matches) == 1, 'vm_stat count absent/duplicated: ' + label)
        counts[label] = int(matches[0])
    page_size = int(headers[0])
    require(page_size in (4096, 16384), 'unsupported native page size')
    return {'memory': (counts['Pages free'] + counts['Pages inactive']) * page_size,
            'page_size': page_size, 'page_counts': counts,
            'memory_metric': 'free+inactive page-count heuristic; not MemAvailable, immediate availability, or reservation'}


def capacity():
    current = sample_capacity(OUT)
    for key in MINIMUM:
        MINIMUM[key] = min(MINIMUM[key], current[key])
    return current


def interrupted(signum, frame):
    raise KeyboardInterrupt('signal ' + str(signum))


def cleanup_process_group(child):
    """Reap before escalation; every permission/OS error remains a failure."""
    errors, journal = [], []

    def send(signo, stage):
        try:
            os.killpg(child.pid, signo)
        except ProcessLookupError:
            journal.append({'stage': stage, 'pid': child.pid, 'signal': signo, 'result': 'group_absent'})
            return True
        except OSError as exc:
            journal.append({'stage': stage, 'pid': child.pid, 'signal': signo, 'result': 'os_error', 'error': repr(exc), 'errno': exc.errno})
            errors.append(stage + ': ' + repr(exc))
            return False
        journal.append({'stage': stage, 'pid': child.pid, 'signal': signo, 'result': 'signal_delivered'})
        return False

    def reap(timeout, stage, grace=False):
        try:
            code = child.wait(timeout=timeout)
        except subprocess.TimeoutExpired as exc:
            journal.append({'stage': stage, 'pid': child.pid, 'result': 'still_running_at_grace_end' if grace else 'reap_timeout', 'timeout': timeout})
            if not grace:
                errors.append(stage + ': ' + repr(exc))
            return
        except OSError as exc:
            journal.append({'stage': stage, 'pid': child.pid, 'result': 'os_error', 'error': repr(exc), 'errno': exc.errno})
            errors.append(stage + ': ' + repr(exc))
            return
        journal.append({'stage': stage, 'pid': child.pid, 'result': 'direct_child_reaped', 'exit': code})

    def absent(stage):
        try:
            os.killpg(child.pid, 0)
        except ProcessLookupError:
            journal.append({'stage': stage, 'pid': child.pid, 'result': 'group_absent'})
            return True
        except OSError as exc:
            journal.append({'stage': stage, 'pid': child.pid, 'result': 'os_error', 'error': repr(exc), 'errno': exc.errno})
            errors.append(stage + ': ' + repr(exc))
            return False
        journal.append({'stage': stage, 'pid': child.pid, 'result': 'group_present'})
        return False

    def await_absence(timeout, stage):
        # Permit ordinary signal delivery/reaping to settle. Observation errors
        # remain fatal; this is not an EPERM retry or proof of the V1 cause.
        began = time.monotonic()
        until = began + timeout
        journal.append({'stage': stage + '_grace', 'pid': child.pid,
                        'result': 'bounded_group_drain_started', 'timeout': timeout,
                        'initial_settle_seconds': 0.05, 'poll_seconds': 0.05})
        time.sleep(min(0.05, timeout))
        while time.monotonic() < until:
            previous_errors = len(errors)
            if absent(stage):
                journal.append({'stage': stage + '_grace', 'pid': child.pid,
                                'result': 'group_drained', 'seconds': time.monotonic() - began})
                return True
            if len(errors) != previous_errors:
                journal.append({'stage': stage + '_grace', 'pid': child.pid,
                                'result': 'observation_error_fatal', 'seconds': time.monotonic() - began})
                return False
            remaining = until - time.monotonic()
            if remaining > 0:
                time.sleep(min(0.05, remaining))
        journal.append({'stage': stage + '_grace', 'pid': child.pid,
                        'result': 'group_drain_grace_expired', 'seconds': time.monotonic() - began})
        return False

    # Only the original process group is targeted; escaping descendants are not contained.
    send(signal.SIGTERM, 'send_sigterm')
    reap(0.5, 'reap_after_sigterm', grace=True)
    if await_absence(0.5, 'probe_after_reap'):
        journal.append({'stage': 'escalation_decision', 'pid': child.pid, 'result': 'skip_sigkill_group_demonstrably_absent'})
    else:
        journal.append({'stage': 'escalation_decision', 'pid': child.pid, 'result': 'sigkill_required_absence_not_proven'})
        send(signal.SIGKILL, 'send_sigkill')
    reap(5, 'final_reap')
    empty = await_absence(5, 'final_group_probe')
    if not empty:
        errors.append('process group not confirmed absent after bounded cleanup')
    return {'group_empty_confirmed': empty, 'cleanup_errors': errors, 'cleanup_journal': journal}


def run(*command, allowed=(0,), timeout=CHILD_TIMEOUT, env_overrides=None, control=None):
    """Write RAW directly to complete files; never pipe, truncate, or tail."""
    global ACTIVE
    require(0 < timeout <= CHILD_TIMEOUT, 'child timeout exceeds 900 seconds')
    require(allowed == (0,), 'product allowed-exit override forbidden')
    if control is not None:
        require(control in ('positive', 'descendant', 'deadline', 'output') and
                command == (sys.executable, '-I', str(INPUT / 'native_controls.py'), '--fixture', control, str(OUT / 'tmp/native-controls')),
                'only exact pinned native fixture command can use control acceptance')
    budget = 1024 if control == 'output' else OUTPUT_BUDGET
    expected_reason = {'deadline': 'deadline_abort', 'output': 'output_budget_abort'}.get(control)
    cleanup_errors = []
    cleanup_journal = []
    group_empty = None
    require(env_overrides is None, 'environment overrides forbidden')
    child_env = dict(ENV, **(env_overrides or {}))
    if command[0]=='go' and SDK_GO: command=(SDK_GO,)+command[1:]
    index = len(RECEIPTS)
    stdout_path = OUT / ('%02d.stdout' % index)
    stderr_path = OUT / ('%02d.stderr' % index)
    child = None
    error = reason = None
    began = time.monotonic()
    save('launch.json', {'command': command, 'state': 'about_to_launch'})
    with stdout_path.open('xb') as stdout, stderr_path.open('xb') as stderr:
        try:
            current = capacity()
            require(current['disk'] >= 512 << 20 and current['memory'] >= 2 << 30,
                    'capacity_abort_before_launch')
            require(time.monotonic() - START < ROOT_TIMEOUT, 'root_deadline_before_launch')
            child = subprocess.Popen(command, cwd=SOURCE, env=child_env,
                                     stdout=stdout, stderr=stderr, start_new_session=True)
            ACTIVE = child
            save('launch.json', {'command': command, 'state': 'running', 'pid': child.pid})
            while child.poll() is None:
                current = capacity()
                if current['disk'] < 512 << 20 or current['memory'] < 2 << 30:
                    reason = 'capacity_abort'
                if stdout_path.stat().st_size + stderr_path.stat().st_size > budget:
                    reason = 'output_budget_abort'
                if time.monotonic() - began >= timeout or time.monotonic() - START >= ROOT_TIMEOUT:
                    reason = 'deadline_abort'
                if reason:
                    break
                time.sleep(0.2)
        except BaseException as exc:
            error = repr(exc)
        finally:
            handlers = {s: signal.signal(s, signal.SIG_IGN)
                        for s in (signal.SIGTERM, signal.SIGINT)}
            try:
                if child is not None:
                    cleanup = cleanup_process_group(child)
                    group_empty = cleanup['group_empty_confirmed']
                    cleanup_errors.extend(cleanup['cleanup_errors'])
                    cleanup_journal.extend(cleanup['cleanup_journal'])
                ACTIVE = None
                for stream in (stdout, stderr):
                    stream.flush()
                    os.fsync(stream.fileno())
            finally:
                for signo, handler in handlers.items():
                    signal.signal(signo, handler)
    if stdout_path.stat().st_size + stderr_path.stat().st_size > budget:
        reason = 'output_budget_abort'
    record = {'command': command, 'cwd': str(SOURCE),
              'exit': child.returncode if child is not None else None,
              'allowed_exits': allowed, 'error': error, 'reason': reason,
              'control': control, 'output_budget': budget,
              'group_empty_confirmed': group_empty, 'cleanup_errors': cleanup_errors, 'cleanup_journal': cleanup_journal,
              'ok': child is not None and child.returncode == 0 and error is None and reason is None and group_empty is True and not cleanup_errors,
              'accepted_expected_control': bool(expected_reason and reason == expected_reason and child is not None and child.returncode in (-signal.SIGTERM, -signal.SIGKILL) and error is None and group_empty is True and not cleanup_errors),
              'environment_overrides': env_overrides or {},
              'seconds': time.monotonic() - began,
              'stdout': {'file': stdout_path.name, 'bytes': stdout_path.stat().st_size,
                         'sha256': digest(stdout_path)},
              'stderr': {'file': stderr_path.name, 'bytes': stderr_path.stat().st_size,
                         'sha256': digest(stderr_path)}}
    RECEIPTS.append(record)
    save('receipts.json', RECEIPTS)
    save('launch.json', dict(record, state='completed'))
    print(json.dumps(record), flush=True)
    require(record['ok'] if expected_reason is None else record['accepted_expected_control'],
            'child_or_environment_failure: ' + json.dumps(record))
    return stdout_path.read_bytes().decode('utf-8',errors='strict').rstrip('\r\n')


def git(*args):
    return run('git', *args).rstrip('\n')


def native():
    require(sys.platform=='darwin' and os.uname().machine=='x86_64','native macOS Intel required')
    return sys.modules[__name__]


def host_environment():
    keys=('PATH','HOME','LANG','LC_ALL','XDG_CONFIG_HOME','GIT_CONFIG_SYSTEM','GIT_CONFIG_GLOBAL')
    env={k:os.environ[k] for k in keys if k in os.environ}
    for key in ('GIT_CONFIG_SYSTEM','GIT_CONFIG_GLOBAL'):
        if key in env:require(env[key] and Path(env[key]).resolve()!=Path('/dev/null'),'null Git configuration pointer')
    return env


def initialize(source,output):
    global SOURCE,OUT,START,ENV
    native();os.umask(0o077);SOURCE=Path(source).resolve();OUT=Path(output).resolve();START=time.monotonic()
    ENV=host_environment()
    for key in ('tmp','cache','modules'):(OUT/key).mkdir(exist_ok=False)
    ENV.update(GOTOOLCHAIN='local',GOWORK='off',GOENV='off',GOFLAGS='-buildvcs=true -mod=readonly -p=2',GOMAXPROCS='2',GOMEMLIMIT='700MiB',CGO_ENABLED='1',GOOS='darwin',GOARCH='amd64',GOMOD=str(SOURCE/'go.mod'),GIT_DIR=str(SOURCE/'.git'),GIT_WORK_TREE=str(SOURCE),GIT_INDEX_FILE=str(SOURCE/'.git/index'),GIT_OPTIONAL_LOCKS='0',TMPDIR=str(OUT/'tmp'),GOTMPDIR=str(OUT/'tmp'),GOCACHE=str(OUT/'cache'),GOMODCACHE=str(OUT/'modules'))
    for signo in (signal.SIGTERM,signal.SIGINT):signal.signal(signo,interrupted)
    save('environment.json',{'qualification':{k:v for k,v in ENV.items() if k not in host_environment()},'normal_git_configuration':True,'benign_config_pointer_names':[k for k in ('GIT_CONFIG_SYSTEM','GIT_CONFIG_GLOBAL') if k in ENV],'config_contents_read':False,'host':{'python':sys.version,'uname':list(os.uname()),'executable':sys.executable}})


def sample_capacity(output):
    """Separately tracked bounded observation child; original RAW is never product coverage."""
    global OBSERVATIONS
    native();output=Path(output);output.mkdir(exist_ok=True,parents=True)
    index=OBSERVATIONS;OBSERVATIONS+=1;began=time.monotonic();error=None
    try:
        result=subprocess.run(('/usr/bin/vm_stat',),stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,env={'PATH':'/usr/bin:/bin','LANG':'C','LC_ALL':'C'},timeout=2,check=False)
        observed_stdout,observed_stderr,exit_code=result.stdout,result.stderr,result.returncode
    except subprocess.TimeoutExpired as exc:
        observed_stdout,observed_stderr,exit_code=exc.stdout or b'',exc.stderr or b'',None;error=repr(exc)
    except OSError as exc:
        observed_stdout,observed_stderr,exit_code=b'',b'',None;error=repr(exc)
    folder=output/'observations';folder.mkdir(exist_ok=True)
    streams={}
    for field,raw in (('stdout',observed_stdout),('stderr',observed_stderr)):
        path=folder/('%06d.%s.raw'%(index,field))
        with path.open('xb') as stream:stream.write(raw);stream.flush();os.fsync(stream.fileno())
        streams[field]={'file':str(path.relative_to(output)),'bytes':len(raw),'sha256':hashlib.sha256(raw).hexdigest()}
    record={'observation_index':index,'command':['/usr/bin/vm_stat'],'classification':'capacity_observation_child_NOT_product_test','exit':exit_code,'seconds':time.monotonic()-began,'error':error,**streams}
    current=None
    try:
        require(error is None and exit_code==0 and not observed_stderr and len(observed_stdout)<=65536,'native vm_stat query failed or exceeded post-capture size guard')
        current=dict(parse_vm_stat(observed_stdout),disk=shutil.disk_usage(output).free);record['capacity']=current
    except BaseException as exc:
        record['parse_error']=repr(exc);raise
    finally:
        with (output/'capacity-observations.jsonl').open('a',encoding='utf-8') as stream:stream.write(json.dumps(record,sort_keys=True)+'\n');stream.flush();os.fsync(stream.fileno())
    for key in MINIMUM:MINIMUM[key]=min(MINIMUM[key],current[key])
    return current


def regular_file(path):
    path=Path(path)
    return path.is_file() and not path.is_symlink() and not any(parent.is_symlink() for parent in path.parents)


def input_sdk_binding():
    for name,value in SNAPSHOT.get('inputs',{}).items():require(regular_file(INPUT/name) and digest(INPUT/name)==value,'input changed: '+name)
    for name,value in SNAPSHOT.get('tools',{}).items():require(regular_file(Path(name)) and digest(Path(name))==value,'SDK changed: '+name)
    for name,value in SNAPSHOT.get('binary',{}).items():require(regular_file(Path(name)) and digest(Path(name))==value['sha256'] and Path(name).stat().st_size==value['bytes'] and bool(Path(name).stat().st_mode & 0o111),'retained MachO changed')
    if 'workflow' in SNAPSHOT:require(regular_file(Path(SNAPSHOT['workflow']['path'])) and digest(Path(SNAPSHOT['workflow']['path']))==SNAPSHOT['workflow']['sha256'],'actual workflow changed')
