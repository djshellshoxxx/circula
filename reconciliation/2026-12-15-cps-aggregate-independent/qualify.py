import hashlib,json,os,signal,subprocess,sys,time,shutil
from pathlib import Path
r=Path(__file__).resolve().parent;raw=r/'raw';raw.mkdir(mode=0o700,exist_ok=False);(r/'tmp').mkdir()
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
inputs=json.loads((r/'inputs.json').read_text())
paths=[r/'source'/x['path'] for x in inputs['files']]+[r/'inputs.json',r/'qualify.py',Path(sys.executable).resolve(),r/'entry.py']
def snap():return {str(p):{'sha256':digest(p),'bytes':p.stat().st_size} for p in paths}
def save(name,data):
 p=r/name;p.write_text(json.dumps(data,indent=2)+'\n');p.chmod(0o600)
for x in inputs['files']:
 b=(r/'source'/x['path']).read_bytes();assert hashlib.sha1(b'blob '+str(len(b)).encode()+b'\0'+b).hexdigest()==x['blob']
paths += [p for p in Path(inputs['sdk']).rglob('*') if p.is_file()]
paths += [r/'source/.git'/p for p in ['HEAD','index','config']]
paths += [p for p in (r/'negative').rglob('*') if p.is_file()]
assert digest(Path(inputs['sdk'])/'bin/go')==inputs['go_sha256']
before=snap();save('before-private.json',before);receipts=[];start=time.monotonic()
def resources():
 s=os.statvfs(r);return {'output_free':s.f_bavail*s.f_frsize,'host_memory_available':int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024}
env=dict(os.environ,PYTHONDONTWRITEBYTECODE='1',PYTHONNOUSERSITE='1',TMPDIR=str(r/'tmp'),HOME=str(r))
env.pop('PYTHONPATH',None)
sdk=Path(inputs['sdk']);env.update(PATH=str(sdk/'bin')+os.pathsep+env['PATH'],GOROOT=str(sdk),GOTOOLCHAIN='local',GOWORK='off',GOENV='off',GOPROXY='off',GOCACHE=str(r/'cache'),GOPATH=str(r/'gopath'),GOMAXPROCS='2',GOMEMLIMIT='700MiB',GOFLAGS='-buildvcs=true -p=1',GORACE='halt_on_error=1 exitcode=66',GIT_DIR=str(r/'source/.git'),GIT_WORK_TREE=str(r/'source'),GIT_INDEX_FILE=str(r/'source/.git/index'),GIT_CONFIG_NOSYSTEM='1',GIT_CONFIG_GLOBAL='/dev/null',GIT_CONFIG_COUNT='0')
def stop(sig,frame):raise SystemExit(128+sig)
for sig in [signal.SIGTERM,signal.SIGHUP]:signal.signal(sig,stop)
def run(name,args,expected=0):
 sample=resources();save('last-admission.json',{'child':name,'sample':sample})
 if sample['output_free']<1073741824 or sample['host_memory_available']<3758096384:
  save('admission-rejection.json',{'child':name,'sample':sample});raise RuntimeError('admission')
 minimum=dict(sample);child=None;rc=None;reason=None;begin=time.monotonic();o=raw/(name+'.stdout');e=raw/(name+'.stderr')
 try:
  with o.open('wb') as fo,e.open('wb') as fe:
   o.chmod(0o600);e.chmod(0o600);child=subprocess.Popen(args,cwd=r/'source',env=env,stdout=fo,stderr=fe,start_new_session=True)
   while child.poll() is None:
    s=resources();minimum={k:min(minimum[k],s[k]) for k in s}
    if s['output_free']<536870912 or s['host_memory_available']<2147483648:reason='resource';raise RuntimeError(reason)
    if time.monotonic()-begin>240 or time.monotonic()-start>300:reason='deadline';raise TimeoutError(reason)
    time.sleep(.2)
 finally:
  if child is not None:
   if child.poll() is None:
    try:os.killpg(child.pid,signal.SIGKILL)
    except ProcessLookupError:pass
   rc=child.wait(timeout=10)
   try:os.killpg(child.pid,signal.SIGKILL)
   except ProcessLookupError:pass
  item={'name':name,'args':args,'exit_code':rc,'reason':reason,'seconds':time.monotonic()-begin,'minimum_observed':minimum}
  for k,p in [('stdout',o),('stderr',e)]:item[k+'_bytes']=p.stat().st_size;item[k+'_sha256']=digest(p)
  receipts.append(item);save('receipts.json',receipts)
 assert rc==expected and reason is None,(name,rc,reason)
 return o.read_text(),e.read_text()
try:
 out,err=run('go-metadata',[str(sdk/'bin/go'),'env','GOVERSION','GOMOD','GOROOT','GOFLAGS']);assert not err
 meta=out.splitlines();assert meta[0]=='go1.26.12' and meta[1]==str(r/'source/go.mod') and meta[2]==str(sdk) and '-buildvcs=true' in meta[3]
 out,err=run('aggregate-entry',[sys.executable,'-I','-B',str(r/'entry.py')]);assert not err
 lines=out.splitlines();runtime=json.loads(lines[0]);assert runtime['python']=='3.12.16'
 expected='2024 sums, 4 error paths, 1 expected-value control passed; SQLite fast='
 assert len(lines)==4 and lines[1].startswith('race=False: '+expected) and lines[2].startswith('race=True: '+expected) and lines[3].startswith('source blob 5049513fc8eb943ab861a6fcfe06fbb75f3bdad1 SQLite '),lines
 out,err=run('pin-negative',[sys.executable,'-I','-B',str(r/'negative/docs/protocols/conformance/aggregate_qualification.py')],1)
 assert not out and 'ValueError: source pin mismatch' in err
 result={'pass':True,'source':inputs['source'],'runtime':runtime,'go_metadata':meta,'output_lines':lines[1:],'scope':'Unchanged aggregate script, preserved tempdir/nestedcapture wrapper; isolated namedfile normal/race builds, NOT fullrepo/store-driver/platform/formal qualification'}
finally:
 after=snap();save('after-private.json',after);guards={k:before[k]==after[k] for k in before};save('guards.json',guards);assert all(guards.values())
save('result.json',result);print(json.dumps(result))
