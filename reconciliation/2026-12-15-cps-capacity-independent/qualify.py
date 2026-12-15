import hashlib,json,os,signal,subprocess,sys,time,shutil
from pathlib import Path
r=Path(__file__).resolve().parent;raw=r/'raw';raw.mkdir(mode=0o700,exist_ok=False);(r/'tmp').mkdir()
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
inputs=json.loads((r/'inputs.json').read_text())
paths=[r/'source'/x['path'] for x in inputs['files']]+[r/'inputs.json',r/'qualify.py',r/'entry.py']+[Path(inputs['runtime'][k]) for k in ['python_binary']]
def snap():return {str(p):{'sha256':digest(p),'bytes':p.stat().st_size} for p in paths}
def save(name,data):
 p=r/name;p.write_text(json.dumps(data,indent=2)+'\n');p.chmod(0o600)
for x in inputs['files']:
 b=(r/'source'/x['path']).read_bytes();assert hashlib.sha1(b'blob '+str(len(b)).encode()+b'\0'+b).hexdigest()==x['blob']
package_paths=set()
for root in inputs['packages'].values():
 p=Path(root);package_paths.update([p] if p.is_file() else [q for q in p.rglob('*') if q.is_file()])
paths+=sorted(package_paths)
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
    if time.monotonic()-begin>60 or time.monotonic()-start>120:reason='deadline';raise TimeoutError(reason)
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
 out,err=run('capacity-entry',[sys.executable,'-I','-B',str(r/'entry.py')]);assert not err
 lines=out.splitlines();runtime=json.loads(lines[0]);assert runtime['python']==inputs['runtime']['python'] and runtime['versions']==inputs['versions']
 assert len(lines)==2 and lines[1]=='fixed=14 generated_invariants=2000 negative=14'
 data=json.loads((r/'cases-private.json').read_text());calls=data['calls'];controls=data['controls'];assert len(calls)==2019 and len(controls)==14
 def oracle(v):
  balance,payee,default,override,expiry,now,reserved,amount,request=[None if x is None else int(x) for x in v[:9]];direction,system=v[9:]
  bound=2**62;policy=2**50;lo=-2**63;hi=2**63-1
  if not(-bound<=balance<=bound and -bound<=payee<=bound and 0<=default<=policy and (override is None or 0<=override<=policy) and lo<=now<=hi and (expiry is None or lo<=expiry<=hi) and 0<=reserved<=hi and 1<=amount<=policy and 0<=request<=hi):raise ValueError('profile')
  limit=default
  if override is not None:
   if expiry is None or expiry>now:limit=override
  available=balance+limit-reserved;need=amount
  if direction=='request':need+=request
  if not(lo<=available<=hi and lo<=need<=hi):raise ValueError('profile')
  posting='allow'
  if balance-amount< -bound or balance-amount>bound:posting='payer-bound'
  elif payee+amount< -bound or payee+amount>bound:posting='payee-bound'
  elif not system and amount>balance+limit:posting='credit'
  return [str(limit),str(available),str(need),need<=available,posting]
 for i,c in enumerate(calls):
  if 2014<=i<2018:
   assert c['error']=='builtins.ValueError' and c['output'] is None
   try:oracle(c['input'])
   except ValueError:pass
   else:raise AssertionError('semantic negative accepted by oracle')
  else:
   assert c['error'] is None and json.dumps(c['output'])==json.dumps(oracle(c['input']))
 assert all(x['error'] is not None for x in controls)
 result={'pass':True,'source':inputs['source'],'runtime':runtime,'fixed':14,'generated':2000,'all_five_output_fields':True,'negative_controls':14,'evaluate_records':2019,'limits':'Same Python runtime manual source-related oracle, not compiled Go differential execution; portable bounded arithmetic only'}
finally:
 after=snap();save('after-private.json',after);guards={k:before[k]==after[k] for k in before};save('guards.json',guards);assert all(guards.values())
save('result.json',result);print(json.dumps(result))
