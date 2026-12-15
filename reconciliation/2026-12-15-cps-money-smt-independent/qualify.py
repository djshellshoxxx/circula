import hashlib,json,os,signal,subprocess,sys,time,shutil
from pathlib import Path
r=Path(__file__).resolve().parent;raw=r/'raw';raw.mkdir(mode=0o700,exist_ok=False);(r/'tmp').mkdir()
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
inputs=json.loads((r/'inputs.json').read_text())
paths=[r/'source'/x['path'] for x in inputs['files']]+[r/'inputs.json',r/'qualify.py',r/'solve.py',Path(sys.executable).resolve(),Path(inputs['library']['path'])]
def snap():return {str(p):{'sha256':digest(p),'bytes':p.stat().st_size} for p in paths}
def save(name,data):
 p=r/name;p.write_text(json.dumps(data,indent=2)+'\n');p.chmod(0o600)
for x in inputs['files']:
 b=(r/'source'/x['path']).read_bytes();assert hashlib.sha1(b'blob '+str(len(b)).encode()+b'\0'+b).hexdigest()==x['blob']
before=snap();save('before-private.json',before);receipts=[];start=time.monotonic()
def resources():
 s=os.statvfs(r);return {'output_free':s.f_bavail*s.f_frsize,'host_memory_available':int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024}
env=dict(os.environ,PYTHONDONTWRITEBYTECODE='1',PYTHONNOUSERSITE='1',TMPDIR=str(r/'tmp'),HOME=str(r))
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
    if time.monotonic()-begin>30 or time.monotonic()-start>60:reason='deadline';raise TimeoutError(reason)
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
 import re
 out,err=run('money-solver',[sys.executable,'-I','-B',str(r/'solve.py')])
 assert not err
 data=json.loads(out);assert data['version']==inputs['library']['version']
 output=data['output'];assert 'error' not in output.lower() and 'unknown' not in output.lower()
 states=re.findall(r'^(unsat|sat)$',output,re.M);assert states==['unsat']*8+['sat']*5
 labels=re.findall(r'^[PN][0-9]+ .+$',output,re.M)
 expected_labels=re.findall(r'^\(echo "([^"]+)"\)$',(r/'source/docs/protocols/money-invariants.smt2').read_text(),re.M)
 assert labels==expected_labels and len(labels)==13
 tokens=re.findall(r'\((a|b|total)\s+(-?\d+|\(-\s+\d+\))\)',output)
 def val(t):return -int(t[3:-1].strip()) if t.startswith('(-') else int(t)
 values=[(k,val(v)) for k,v in tokens]
 hi=2**63-1;lo=-2**63;cap=2**62
 triples=[(hi,1,hi+1),(lo,-1,lo-1),(cap,1,cap+1),(hi,-hi,0),(cap,cap,2*cap)]
 assert values==[(k,v) for row in triples for k,v in zip(['a','b','total'],row)],values
 result={'pass':True,'source':inputs['source'],'python':sys.version.split()[0],'z3':data['version'],'unsat':8,'sat':5,'labels':labels,'witnesses':triples,'checks':'Exact labels/status order and fifteen native get-value integers matched','limits':'Mathematical integer abstraction/manual source relation, not Go compiled equivalence or formal approval'}
finally:
 after=snap();save('after-private.json',after);guards={k:before[k]==after[k] for k in before};save('guards.json',guards);assert all(guards.values())
save('result.json',result);print(json.dumps(result))
