import hashlib,json,os,signal,ssl,subprocess,tarfile,time,urllib.request
from pathlib import Path
root=Path(__file__).resolve().parent;wt=root/'checkout';sdk=root/'sdk';raw=root/'raw';raw.mkdir(exist_ok=False)
start=time.monotonic();receipts=[]
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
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
 if time.monotonic()-start>480:raise TimeoutError('setup deadline')
 return r
def gitold(*a):return subprocess.check_output(['git','-C',str(root.parent/'circula'),*a],env=dict(os.environ,GIT_OPTIONAL_LOCKS='0'))
old=root.parent/'circula'
dirty=['internal/web/h_gov.go','internal/web/messages/en.json','internal/web/messages/messages_test.go','internal/web/messages/terms_rules_leave_test.go','internal/web/static/app.js','internal/web/terms_rules_leave_catalog_test.go','scripts/test_app_messages.cjs']
def guard():return {'head':gitold('rev-parse','HEAD').decode().strip(),'status_sha256':hashlib.sha256(gitold('status','--porcelain=v1','-z')).hexdigest(),'index_sha256':digest(old/'.git/index'),'dirty':{p:digest(old/p) for p in dirty}}
before=guard();(root/'original-before.json').write_text(json.dumps(before,indent=2)+'\n');os.chmod(root/'original-before.json',0o600)
env=dict(os.environ,GIT_OPTIONAL_LOCKS='0');ca=env['SSL_CERT_FILE'];assert Path(ca).is_file();ctx=ssl.create_default_context(cafile=ca);env['GIT_SSL_CAINFO']=ca
for k in ['GIT_DIR','GIT_WORK_TREE','GIT_INDEX_FILE','GIT_OBJECT_DIRECTORY','GIT_ALTERNATE_OBJECT_DIRECTORIES']:env.pop(k,None)
def stop(sig,frame):raise SystemExit(128+sig)
for sig in (signal.SIGTERM,signal.SIGHUP):signal.signal(sig,stop)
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
 run('clone',['git','clone','--single-branch','--no-tags','--branch','docs/protocol-specification-formalization','https://github.com/djshellshoxxx/circula',str(wt)],180)
 head='1eceb816c987e1153cd57fcfd77213e271726682'
 run('pin',['git','-C',str(wt),'checkout','--detach',head],30)
 assert run('head',['git','-C',str(wt),'rev-parse','HEAD'],30).strip()==head
 assert not run('status',['git','-C',str(wt),'status','--porcelain=v1'],30).strip()
 tracked=run('tracked',['git','-C',str(wt),'ls-files','-z'],30).split('\0')[:-1]
 source_before={p:digest(wt/p) for p in tracked}
 (root/'source-before-private.json').write_text(json.dumps(source_before,sort_keys=True));os.chmod(root/'source-before-private.json',0o600)
 admit()
 with urllib.request.urlopen('https://go.dev/dl/?mode=json&include=all',context=ctx,timeout=15) as response:manifest=response.read(10000001)
 assert len(manifest)<=10000000
 (root/'official-manifest.json').write_bytes(manifest)
 version=next(x for x in json.loads(manifest) if x['version']=='go1.26.12')
 archive=next(x for x in version['files'] if x['os']=='linux' and x['arch']=='amd64' and x['kind']=='archive')
 assert archive['sha256']=='625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f' and archive['size']==67114759
 target=root/archive['filename'];received=0
 with urllib.request.urlopen('https://go.dev/dl/'+archive['filename'],context=ctx,timeout=15) as response,target.open('wb') as output:
  while True:
   monitor();chunk=response.read(1048576)
   if not chunk:break
   received+=len(chunk);assert received<=archive['size'];output.write(chunk)
 assert received==archive['size'] and digest(target)==archive['sha256']
 sdk.mkdir(exist_ok=False)
 with tarfile.open(target,'r:gz') as tf:
  members=tf.getmembers();assert len(members)<30000 and sum(m.size for m in members)<600000000
  for n,m in enumerate(members):
   assert (m.name.startswith('go/') or (m.name=='go' and m.isdir())) and '..' not in Path(m.name).parts and not Path(m.name).is_absolute() and (m.isfile() or m.isdir())
   if n%100==0:monitor()
   tf.extract(m,sdk,filter='data')
 go=sdk/'go/bin/go';assert digest(go)=='1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f'
 for p in ['modules','cache','tmp','home']:(root/p).mkdir(exist_ok=True)
 own=dict(env,GIT_DIR=str(wt/'.git'),GIT_WORK_TREE=str(wt),GOROOT=str(sdk/'go'),GOTOOLCHAIN='local',GOENV='off',GOWORK='off',GOPROXY='off',GOSUMDB='sum.golang.org',GOFLAGS='-mod=readonly -p=1',GOMODCACHE=str(root/'modules'),GOCACHE=str(root/'cache'),TMPDIR=str(root/'tmp'),HOME=str(root/'home'),GOMAXPROCS='2',GOMEMLIMIT='1GiB',GOGC='50')
 assert 'go version go1.26.12 linux/amd64' in run('goversion',[str(go),'version'],30,own)
 # GOMOD uses explicit working tree; -C selects the checkout without changing the controller cwd.
 binding=run('gomod',[str(go),'-C',str(wt),'env','GOMOD','GOVERSION'],30,own)
 assert binding.splitlines()==[str(wt/'go.mod'),'go1.26.12']
 source_after={p:digest(wt/p) for p in tracked}
 (root/'source-after-private.json').write_text(json.dumps(source_after,sort_keys=True));os.chmod(root/'source-after-private.json',0o600)
 assert source_before==source_after
 (root/'result.json').write_text(json.dumps({'source_head':head,'tracked_files':len(tracked),'source_preserved':True,'sdk_version':'go1.26.12','sdk_sha256':digest(go),'archive':archive,'commands':len(receipts),'pass':True,'limits':'SDK+checkout+GOMOD binding only; no modules downloaded/verified, no product compile/test/VCS stampedbinary/CPS or main acceptance. HTTPS official manifest/archive integrity not releaseattestation.'},indent=2)+'\n')
finally:
 after=guard();(root/'original-after.json').write_text(json.dumps(after,indent=2)+'\n');os.chmod(root/'original-after.json',0o600);(root/'guards.json').write_text(json.dumps({'original_equal':before==after},indent=2)+'\n');assert before==after
