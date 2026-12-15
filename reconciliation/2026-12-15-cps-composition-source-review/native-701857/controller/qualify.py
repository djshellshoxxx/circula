import hashlib,json,os,signal,subprocess,sys,time,shutil
from pathlib import Path
r=Path(__file__).resolve().parent;raw=r/'raw';raw.mkdir(mode=0o700,exist_ok=False);(r/'tmp').mkdir()
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
node=Path(shutil.which('node')).resolve()
assert digest(node)=='564f3d4289b0ce68b048c6ec3555e7b37154ff4419409c7f1319ab211609d9cd'
prior=Path('/tmp/circula-money-repair-701857-20261215/result.json')
assert json.loads(prior.read_text())['metadata']['python']=='3.12.16'
paths=[*sorted((r/'source').rglob('*')),*sorted((r/'negative').rglob('*')),r/'inputs.json',r/'qualify.py',Path(sys.executable).resolve(),node,prior];paths=[p for p in paths if p.is_file()]
for p in (r/'source').rglob('*'):
 if p.is_file():assert (r/'negative'/p.relative_to(r/'source')).read_bytes()==p.read_bytes()+(b' ' if p.name=='controller-math.json' else b'')
def snap():return {str(p):{'sha256':digest(p),'bytes':p.stat().st_size} for p in paths}
def save(name,data):
 p=r/name;p.write_text(json.dumps(data,indent=2)+'\n');p.chmod(0o600)
for x in json.loads((r/'inputs.json').read_text()):
 b=(r/x['path']).read_bytes();assert hashlib.sha1(b'blob '+str(len(b)).encode()+b'\0'+b).hexdigest()==x['blob'],x['path']
before=snap();save('before-private.json',before);receipts=[];start=time.monotonic()
def resources():
 s=os.statvfs(r);return {'output_free':s.f_bavail*s.f_frsize,'host_memory_available':int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024}
env=dict(os.environ,PYTHONDONTWRITEBYTECODE='1',PYTHONNOUSERSITE='1',TMPDIR=str(r/'tmp'),HOME=str(r),PATH=str(node.parent)+os.pathsep+os.environ['PATH'],NODE_OPTIONS='',NODE_PATH='')
env.pop('PYTHONPATH',None)
def stop(sig,frame):raise SystemExit(128+sig)
for sig in [signal.SIGTERM,signal.SIGHUP]:signal.signal(sig,stop)
def run(name,args,expected=0):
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
 assert rc==expected and reason is None,(name,rc,reason)
 return o.read_text(),e.read_text()
try:
 version,err=run('node-version',[str(node),'--version']);assert version.strip()=='v24.24.0' and not err
 con=r/'source/conformance'
 binding="import sys,json;from pathlib import Path;sys.path.insert(0,"+repr(str(con))+");import controller,reference;assert Path(controller.__file__).resolve()==Path("+repr(str(con/'controller.py'))+");assert Path(reference.__file__).resolve()==Path("+repr(str(con/'reference.py'))+");print(json.dumps({'bound':True}))"
 out,err=run('python-binding',[sys.executable,'-I','-B','-c',binding]);assert json.loads(out)=={'bound':True} and not err
 out,err=run('preflight-selftest',[sys.executable,'-B','-s',str(con/'controller_preflight.py'),'--self-test']);assert not out and 'Ran 8 tests' in err and err.rstrip().endswith('OK') and 'FAILED' not in err
 out,err=run('semantic-preflight',[sys.executable,'-B','-s',str(con/'controller_preflight.py')]);pre=json.loads(out);assert pre=={'pinned_assets':8,'schemas':4,'instances':4,'fixed_vectors':8,'semantic_vectors':8} and not err
 expected={'fixed':8,'projections':17,'generated':2000,'categories':6000,'reasons':['bounded','frozen_missing','frozen_small_cohort','frozen_warmup','held_at_target','increase_blocked','moved'],'seed':167708,'rejected':6,'detected':5,'hashDetected':1,'envelopeDetected':4}
 out,err=run('standalone-composition',[str(node),str(con/'controller_composed_qualification.mjs')]);comp=json.loads(out);assert comp==expected and not err
 out,err=run('combined-gate',[sys.executable,'-B','-s',str(con/'controller_preflight.py'),'--run-node']);combined=json.loads(out);assert combined==dict(pre,composition=expected) and not err
 script="const m=await import("+json.dumps((con/'controller_composed_qualification.mjs').as_uri())+");"
 out,err=run('silent-import',[str(node),'--input-type=module','-e',script]);assert out==err==''
 out,err=run('pin-negative',[str(node),str(r/'negative/conformance/controller_composed_qualification.mjs')],1);assert not out and 'unqualified input blob controller-math.json' in err
 result={'pass':True,'source':'701857fad12309a23f91fd8c89ccc8491af39c46','node':version.strip(),'selftest_methods':8,'preflight':pre,'composition':comp,'combined_gate':combined,'silent_import':True,'pin_negative_exit':1,'limits':'Native exact offline controller combination only; no Go/nativeplatform/fullCPS/formal/activation acceptance; nested Node stderr inside combined helper unarchived; direct Node stderr archived'}

finally:
 after=snap();save('after-private.json',after);guards={k:before[k]==after[k] for k in before};save('guards.json',guards);assert all(guards.values())
save('result.json',result);print(json.dumps(result))
