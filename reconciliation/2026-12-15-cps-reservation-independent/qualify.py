import hashlib,json,os,signal,subprocess,sys,time,shutil
from pathlib import Path
r=Path(__file__).resolve().parent;raw=r/'raw';raw.mkdir(mode=0o700,exist_ok=False);(r/'tmp').mkdir()
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
inputs=json.loads((r/'inputs.json').read_text())
paths=[r/'source'/x['path'] for x in inputs['files']]+[r/'inputs.json',r/'qualify.py',r/'entry.py']+[Path(inputs['runtime'][k]) for k in ['extension','python_binary','sqlite_module','sqlite_dbapi']]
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
 out,err=run('reservation-entry',[sys.executable,'-I','-B',str(r/'entry.py')]);assert not err
 lines=out.splitlines();runtime=json.loads(lines[0]);assert runtime['python']==inputs['runtime']['python'] and runtime['sqlite']==inputs['runtime']['sqlite'] and runtime['versions']==inputs['versions']
 assert len(lines)==2 and lines[1]=='15 fixed, 2000 generated, 6 predicate mutations, 6 fixture refusals; SQLite '+runtime['sqlite']
 data=json.loads((r/'cases-private.json').read_text());calls=data['calls'];assert len(calls)==2027
 for c in calls[:2015]:
  expected=sum(v['amount'] for v in c['rows'] if v['network']=='net' and v['payer']=='a' and v['status']=='proposed' and v['kind']=='trade' and v['expires'] is not None and v['expires']>0 and v['creator']=='alice')
  assert c['query']==data['sql'] and c['error'] is None and type(c['native'][0]) is int and c['native']==[expected] and type(c['expected']) is int and c['expected']==expected
 for c in calls[2015:2021]:assert c['error']=='builtins.AssertionError' and c['native'] is not None and c['native'][0]>0 and c['expected']==0
 for c in calls[2021:]:assert c['native'] is None and c['error'] in ['builtins.ValueError','jsonschema.exceptions.ValidationError']
 result={'pass':True,'source':inputs['source'],'runtime':runtime,'fixed':15,'generated':2000,'predicate_mutations':6,'fixture_refusals':6,'source_pin_refusal':True,'calls':2027,'limits':'Explicit full-file-pin imported maintained run with traced SQLite cursor/observe wrappers; synthetic projection only, not Go/authorization/production driver/formal acceptance'}
finally:
 after=snap();save('after-private.json',after);guards={k:before[k]==after[k] for k in before};save('guards.json',guards);assert all(guards.values())
save('result.json',result);print(json.dumps(result))
