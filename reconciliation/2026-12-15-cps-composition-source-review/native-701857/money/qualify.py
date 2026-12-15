import hashlib,json,os,signal,subprocess,sys,time
from pathlib import Path
r=Path(__file__).resolve().parent;raw=r/'raw';raw.mkdir(mode=0o700,exist_ok=False);(r/'tmp').mkdir()
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
paths=[*sorted((r/'current').rglob('*')),*sorted((r/'original').rglob('*')),r/'inputs.json',r/'controls.py',r/'qualify.py',Path(sys.executable).resolve()];paths=[p for p in paths if p.is_file()]
def snap():return {str(p):{'sha256':digest(p),'bytes':p.stat().st_size} for p in paths}
def save(name,data):
 p=r/name;p.write_text(json.dumps(data,indent=2)+'\n');p.chmod(0o600)
for x in json.loads((r/'inputs.json').read_text()):
 b=(r/x['path']).read_bytes();assert hashlib.sha1(b'blob '+str(len(b)).encode()+b'\0'+b).hexdigest()==x['blob'],x['path']
before=snap();save('before-private.json',before);receipts=[];start=time.monotonic()
def resources():
 s=os.statvfs(r);return {'output_free':s.f_bavail*s.f_frsize,'host_memory_available':int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024}
env=dict(os.environ,PYTHONDONTWRITEBYTECODE='1',PYTHONNOUSERSITE='1',TMPDIR=str(r/'tmp'),HOME=str(r))
def stop(sig,frame):raise SystemExit(128+sig)
for sig in [signal.SIGTERM,signal.SIGHUP]:signal.signal(sig,stop)
def run(name,args):
 sample=resources();save('last-admission.json',{'child':name,'sample':sample})
 if sample['output_free']<1073741824 or sample['host_memory_available']<3758096384:
  save('admission-rejection.json',{'child':name,'sample':sample});raise RuntimeError('admission')
 minimum=dict(sample);child=None;rc=None;reason=None;begin=time.monotonic();o=raw/(name+'.stdout');e=raw/(name+'.stderr')
 try:
  with o.open('wb') as fo,e.open('wb') as fe:
   o.chmod(0o600);e.chmod(0o600);child=subprocess.Popen(args,cwd=r,env=env,stdout=fo,stderr=fe,start_new_session=True)
   while child.poll() is None:
    s=resources();minimum={k:min(minimum[k],s[k]) for k in s}
    if s['output_free']<536870912 or s['host_memory_available']<2147483648:reason='resource';raise RuntimeError(reason)
    if time.monotonic()-begin>60 or time.monotonic()-start>240:reason='deadline';raise TimeoutError(reason)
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
 assert rc==0 and reason is None and not e.read_bytes(),(name,rc,reason)
 return json.loads(o.read_text())
try:
 meta=run('python-metadata',[sys.executable,'-I','-B','-c',"import sys,json,importlib.metadata as m;print(json.dumps({'python':sys.version.split()[0],'jsonschema':m.version('jsonschema'),'referencing':m.version('referencing')}))"])
 assert meta=={'python':'3.12.16','jsonschema':'4.26.0','referencing':'0.37.0'}
 profile=run('repaired-offline',[sys.executable,'-I','-B',str(r/'current/conformance/money_qualification.py')]);assert profile=={'fixed':21,'generated':4458,'negative_controls':13,'native':0}
 controls=run('targeted-controls',[sys.executable,'-I','-B',str(r/'controls.py')]);assert controls=={'original_acceptances':4,'repaired_refusals':4,'boolean_keyorder_positives':2,'exact_import_binding':True}
 result={'pass':True,'source':'701857fad12309a23f91fd8c89ccc8491af39c46','metadata':meta,'profile':profile,'controls':controls,'volume':'memory-backed tmpfs /tmp; no writes to constrained workspace','limits':'Python only; no Go/native adapter/full module/Node/CPS/formal qualification'}
finally:
 after=snap();save('after-private.json',after);guards={k:before[k]==after[k] for k in before};save('guards.json',guards);assert all(guards.values())
save('result.json',result);print(json.dumps(result))
