import hashlib,json,os,signal,subprocess,sys,time,shutil
from pathlib import Path
taskroot=Path(__file__).resolve().parent;root=taskroot/'model';root.mkdir(exist_ok=False);ready=taskroot.parent/'fresh-git-sdk-resume-20261214';wt=ready/'checkout';sdk=ready/'sdk/go';go=sdk/'bin/go';raw=root/'raw';raw.mkdir(exist_ok=False);(root/'bin').mkdir()
os.chmod(root,0o700);start=time.monotonic();receipts=[]
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def manifest(p):return {str(f.relative_to(p)):digest(f) for f in sorted(p.rglob('*')) if f.is_file()}
def resource():
 s=os.statvfs(root);m=int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024
 return {'disk_free':s.f_bavail*s.f_frsize,'host_memory_available':m}
def admit():
 r=resource();(root/'last-admission.json').write_text(json.dumps(r,indent=2)+'\n')
 if not (r['disk_free']>=1073741824 and r['host_memory_available']>=3758096384):
  (root/'admission-rejection.json').write_text(json.dumps(r,indent=2)+'\n');raise RuntimeError('resource admission rejected')
 return r
def monitor():
 r=resource();assert r['disk_free']>=536870912 and r['host_memory_available']>=2147483648
 if time.monotonic()-start>1200:raise TimeoutError('qualification deadline')
 return r
env=dict(os.environ,GIT_DIR=str(wt/'.git'),GIT_WORK_TREE=str(wt),GIT_OPTIONAL_LOCKS='0',GOROOT=str(sdk),GOTOOLCHAIN='local',GOENV='off',GOWORK='off',GOPROXY='off',GOSUMDB='sum.golang.org',GOFLAGS='-mod=readonly -p=1',GOMODCACHE=str(ready/'modules'),GOCACHE=str(ready/'cache'),TMPDIR=str(root/'tmp'),HOME=str(ready/'home'),GOMAXPROCS='2',GOMEMLIMIT='1GiB',GOGC='50',CGO_ENABLED='1',GOOS='linux',GOARCH='amd64',PYTHONDONTWRITEBYTECODE='1',PYTHONNOUSERSITE='1',PYTHONPATH=str(wt/'docs/protocols/conformance'))
(root/'tmp').mkdir()
def git(*a):return subprocess.check_output(['git',*a],cwd=wt,env=env)
def source():return {p.decode():digest(wt/p.decode()) for p in git('ls-files','-z').split(b'\0') if p}
old=taskroot.parent/'circula';old_env=dict(os.environ,GIT_OPTIONAL_LOCKS='0')
old_record=json.loads((ready/'original-before.json').read_text())
def oldguard():return {'head':subprocess.check_output(['git','-C',str(old),'rev-parse','HEAD'],env=old_env,text=True).strip(),'status_sha256':hashlib.sha256(subprocess.check_output(['git','-C',str(old),'status','--porcelain=v1','-z'],env=old_env)).hexdigest(),'index_sha256':digest(old/'.git/index'),'dirty':{p:digest(old/p) for p in old_record['dirty']}}
def stop(sig,frame):raise SystemExit(128+sig)
for sig in (signal.SIGTERM,signal.SIGHUP):signal.signal(sig,stop)
assert digest(go)=='1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f'
assert git('rev-parse','HEAD').decode().strip()=='1eceb816c987e1153cd57fcfd77213e271726682'
assert not git('status','--porcelain=v1').strip()
bins={'normal':'49e78a6904b0bdd524695fc92ca48632588eb8bb3ba53f6a2e659aed981c998f','race':'fd1d0d8d9552576998de51414b59b624a66a671c3cee1ffd1d96da21eff50e22'}
assert all(digest(taskroot/'bin'/('budget-'+k))==v for k,v in bins.items())
before={'bins':bins,'source':source(),'sdk':manifest(sdk),'old':oldguard(),'head':git('rev-parse','HEAD').decode().strip(),'index':digest(wt/'.git/index')}
assert len(before['source'])==2335 and len(before['sdk'])==15066
(root/'before-private.json').write_text(json.dumps(before,sort_keys=True));os.chmod(root/'before-private.json',0o600)
def run(name,args,timeout=120,extra=None):
 minimum=admit();begin=time.monotonic();c=None;reason=None;rc=None;absent=False
 o=raw/(name+'.stdout');e=raw/(name+'.stderr')
 with o.open('wb') as fo,e.open('wb') as fe:
  os.chmod(o,0o600);os.chmod(e,0o600)
  try:
   c=subprocess.Popen(args,cwd=root,env=env if extra is None else extra,stdout=fo,stderr=fe,start_new_session=True)
   while c.poll() is None:
    r=monitor();minimum={k:min(minimum[k],r[k]) for k in r}
    if time.monotonic()-begin>timeout:reason='deadline';break
    time.sleep(1)
  finally:
   if c is not None:
    if c.poll() is None:
     try:os.killpg(c.pid,signal.SIGKILL)
     except ProcessLookupError:pass
    rc=c.wait(timeout=10)
    try:os.killpg(c.pid,signal.SIGKILL)
    except ProcessLookupError:pass
    until=time.monotonic()+5
    while time.monotonic()<until:
     try:os.killpg(c.pid,0)
     except ProcessLookupError:absent=True;break
     time.sleep(.1)
 receipt={'name':name,'args':args,'exit_code':rc,'reason':reason,'seconds':time.monotonic()-begin,'minimum_observed':minimum,'process_group_absent_in_namespace':absent,'stdout_bytes':o.stat().st_size,'stderr_bytes':e.stat().st_size,'stdout_sha256':digest(o),'stderr_sha256':digest(e)}
 receipts.append(receipt);(root/'receipts.json').write_text(json.dumps(receipts,indent=2)+'\n');print(json.dumps(receipt),flush=True)
 assert rc==0 and reason is None and absent
 return o.read_text()
try:
 cases=[]
 for mode in ['normal','race']:
  binary=taskroot/'bin'/('budget-'+mode)
  output=run(mode+'-model',[sys.executable,'-B',str(wt/'docs/protocols/conformance/budget_qualification.py'),str(binary)],180)
  result=json.loads(output);assert result=={'small':12288,'boundary':12288,'generated':6000,'native_matches':30576,'mutations_detected':5}
  assert not (raw/(mode+'-model.stderr')).read_bytes()
  cases.append({'mode':mode,'counts':result,'binary_sha256':digest(binary)})
 (root/'result.json').write_text(json.dumps({'cases':cases,'pass':True,'source_head':before['head'],'limits':'Twoexistingpinnedbins/no furtherbuilds. Generatedindependentserialcases/modelmutationcontrols only; notconcurrentstress/formal/fullCPS/CI/activation.'},indent=2)+'\n')
finally:
 after={'bins':{k:digest(taskroot/'bin'/('budget-'+k)) for k in bins},'source':source(),'sdk':manifest(sdk),'old':oldguard(),'head':git('rev-parse','HEAD').decode().strip(),'index':digest(wt/'.git/index')}
 (root/'after-private.json').write_text(json.dumps(after,sort_keys=True));os.chmod(root/'after-private.json',0o600)
 guards={k:before[k]==after[k] for k in before}
 (root/'guards.json').write_text(json.dumps({'equal':guards,'clean_status':not bool(git('status','--porcelain=v1').strip())},indent=2)+'\n');assert all(guards.values()) and not git('status','--porcelain=v1').strip()
