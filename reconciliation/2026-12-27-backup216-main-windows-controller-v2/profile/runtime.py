"""Passive adapter for the narrowly repaired Windows JobObject runtime. Native import is lazy."""
import hashlib
import json
import os
from pathlib import Path, PureWindowsPath
import platform
import sys
import time

INPUT = Path(__file__).resolve().parent
SOURCE = OUT = START = None
ENV = {}; RECEIPTS = []; SNAPSHOT = {}; MINIMUM = {'disk': 1 << 63, 'memory': 1 << 63}
SDK_GO = None
EVIDENCE = 'backup216-main-windows-controller-v2-evidence'


def require(ok, message):
    if not ok: raise RuntimeError(message)


def digest(path):
    h=hashlib.sha256()
    with Path(path).open('rb') as f:
        for block in iter(lambda:f.read(1<<20), b''): h.update(block)
    return h.hexdigest()


def save_bytes(name, raw):
    path=OUT/name; path.parent.mkdir(parents=True,exist_ok=True)
    temporary=path.with_name(path.name+'.new')
    with temporary.open('xb') as f: f.write(raw);f.flush();os.fsync(f.fileno())
    temporary.replace(path)


def save(name,value): save_bytes(name,(json.dumps(value,sort_keys=True,indent=2)+'\n').encode())


def native():
    require(os.name=='nt' and sys.platform=='win32' and platform.machine().lower() in ('amd64','x86_64'), 'native Windows amd64 required')
    import windows_runtime
    return windows_runtime


def host_environment():
    keys=('PATH','SystemRoot','WINDIR','PATHEXT','HOME','USERPROFILE','HOMEDRIVE','HOMEPATH','APPDATA','LOCALAPPDATA','XDG_CONFIG_HOME','GIT_CONFIG_SYSTEM','GIT_CONFIG_GLOBAL')
    env={k:os.environ[k] for k in keys if k in os.environ}
    for key in ('GIT_CONFIG_SYSTEM','GIT_CONFIG_GLOBAL'):
        if key in env:
            value=env[key];base=value.replace('\\','/').rstrip('/').rsplit('/',1)[-1].rstrip(' .').split(':',1)[0].split('.',1)[0].upper()
            require(value and value.lower().replace('\\','/')!='/dev/null' and base!='NUL', 'null Git configuration pointer')
    # No inherited GIT_CONFIG_NOSYSTEM/COUNT or suppression is ever introduced.
    return env


def initialize(source, output):
    global SOURCE,OUT,START,ENV
    native(); SOURCE=Path(source).resolve(); OUT=Path(output).resolve(); START=time.monotonic()
    ENV=host_environment()
    for key in ('tmp','cache','modules'): (OUT/key).mkdir(exist_ok=False)
    ENV.update(GOTOOLCHAIN='local',GOWORK='off',GOENV='off',GOFLAGS='-buildvcs=true -mod=readonly -p=2',GOMAXPROCS='2',GOMEMLIMIT='700MiB',CGO_ENABLED='0',GOOS='windows',GOARCH='amd64',GOMOD=str(SOURCE/'go.mod'),GIT_DIR=str(SOURCE/'.git'),GIT_WORK_TREE=str(SOURCE),GIT_INDEX_FILE=str(SOURCE/'.git/index'),GIT_OPTIONAL_LOCKS='0',TEMP=str(OUT/'tmp'),TMP=str(OUT/'tmp'),GOTMPDIR=str(OUT/'tmp'),GOCACHE=str(OUT/'cache'),GOMODCACHE=str(OUT/'modules'))
    save('environment.json',{'qualification':{k:v for k,v in ENV.items() if k not in host_environment()},'normal_git_configuration':True,'benign_config_pointer_names':[k for k in ('GIT_CONFIG_SYSTEM','GIT_CONFIG_GLOBAL') if k in ENV],'config_contents_read':False,'host':{'python':sys.version,'platform':platform.platform(),'executable':sys.executable}})


def sample_capacity(output):
    sample=native().admission(output)
    with (Path(output)/'capacity-observations.jsonl').open('a',encoding='utf-8') as f:
        f.write(json.dumps({'capacity':sample,'monotonic':time.monotonic(),'metric':'GlobalMemoryStatusEx ullAvailPhys and disk free; no reservation'})+'\n');f.flush();os.fsync(f.fileno())
    for key in MINIMUM: MINIMUM[key]=min(MINIMUM[key],sample[key])
    return sample


def capacity(): return sample_capacity(OUT)


def run(*argv, timeout=900):
    argv=list(argv)
    if argv[0]=='go' and SDK_GO: argv[0]=SDK_GO
    remaining=1800-(time.monotonic()-START); require(remaining>0,'root deadline')
    target=OUT/('command-%03d'%len(RECEIPTS))
    receipt=native().run(argv,str(SOURCE),ENV,target,min(900,timeout,remaining))
    receipt['command']=list(argv);receipt['original_command_directory']=target.name
    # Preserve RAW-relative names, not basename collisions across commands.
    for field in ('stdout','stderr'): receipt[field]['file']=str(Path(target.name)/receipt[field]['file'])
    RECEIPTS.append(receipt);save('receipts.json',RECEIPTS)
    for key in MINIMUM:
        if receipt.get('minima'): MINIMUM[key]=min(MINIMUM[key],receipt['minima'][key])
    require(receipt['ok'] and receipt['exit']==0, 'child failure: '+repr(argv))
    return (OUT/receipt['stdout']['file']).read_bytes().decode('utf-8',errors='strict').rstrip('\r\n')


def git(*args): return run('git',*args)


def input_sdk_binding():
    for name,value in SNAPSHOT.get('inputs',{}).items(): require(digest(INPUT/name)==value,'input changed: '+name)
    for name,value in SNAPSHOT.get('tools',{}).items(): require(digest(Path(name))==value,'SDK changed: '+name)
    for name,value in SNAPSHOT.get('binary',{}).items(): require(digest(Path(name))==value['sha256'] and Path(name).stat().st_size==value['bytes'],'retained PE changed')
    if 'workflow' in SNAPSHOT: require(digest(Path(SNAPSHOT['workflow']['path']))==SNAPSHOT['workflow']['sha256'],'actual workflow changed')
