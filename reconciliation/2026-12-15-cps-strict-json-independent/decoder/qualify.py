import hashlib,json,os,shutil,signal,subprocess,sys,time
from pathlib import Path
root=Path(__file__).resolve().parent
raw=root/'raw';raw.mkdir(mode=0o700,exist_ok=False)
node=Path(shutil.which('node')).resolve();python=Path(sys.executable).resolve()
receipts=[];start=time.monotonic()
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
frozen=[*sorted((root/'source').glob('*')),root/'inputs.json',root/'make_cases.py',root/'cases.json',root/'replay.mjs',root/'crosscheck.py',root/'qualify.py',node,python]
def snapshot():return {str(p.relative_to(root)) if p.is_relative_to(root) else str(p):{'sha256':digest(p),'size':p.stat().st_size} for p in frozen}
before=snapshot()
def private_json(name,value):
    p=root/name;p.write_text(json.dumps(value,indent=2)+'\n');p.chmod(0o600)
private_json('before-private.json',before)
for x in json.loads((root/'inputs.json').read_text()):
    b=(root/x['path']).read_bytes();assert hashlib.sha1(b'blob '+str(len(b)).encode()+b'\0'+b).hexdigest()==x['sha']
def resources():
    s=os.statvfs(root)
    return {'disk_free':s.f_bavail*s.f_frsize,'host_memory_available':int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024}
env=dict(os.environ,NODE_OPTIONS='',NODE_PATH='',PYTHONDONTWRITEBYTECODE='1',PYTHONNOUSERSITE='1')
def interrupted(sig,frame):raise SystemExit(128+sig)
for sig in [signal.SIGTERM,signal.SIGHUP]:signal.signal(sig,interrupted)
def run(name,args,deadline):
    sample=resources()
    if sample['disk_free']<1073741824 or sample['host_memory_available']<3758096384:
        private_json('admission-rejection.json',{'name':name,'sample':sample});raise RuntimeError('resource admission rejected')
    minimum=dict(sample);beg=time.monotonic();child=None;rc=None;reason=None
    out=raw/(name+'.stdout');err=raw/(name+'.stderr')
    try:
        with out.open('wb') as fo,err.open('wb') as fe:
            out.chmod(0o600);err.chmod(0o600)
            child=subprocess.Popen(args,cwd=root,env=env,stdout=fo,stderr=fe,start_new_session=True)
            while child.poll() is None:
                s=resources();minimum={k:min(minimum[k],s[k]) for k in s}
                if s['disk_free']<536870912 or s['host_memory_available']<2147483648:reason='resource floor';raise RuntimeError(reason)
                if time.monotonic()-beg>deadline or time.monotonic()-start>300:reason='deadline';raise TimeoutError(reason)
                time.sleep(.2)
    finally:
        if child is not None:
            if child.poll() is None:
                try:os.killpg(child.pid,signal.SIGKILL)
                except ProcessLookupError:pass
            rc=child.wait(timeout=10)
            try:os.killpg(child.pid,signal.SIGKILL)
            except ProcessLookupError:pass
        receipt={'name':name,'args':args,'exit_code':rc,'reason':reason,'seconds':time.monotonic()-beg,'minimum_observed':minimum}
        for label,p in [('stdout',out),('stderr',err)]:
            receipt[label+'_bytes']=p.stat().st_size;receipt[label+'_sha256']=digest(p)
        receipts.append(receipt);private_json('receipts.json',receipts)
    assert rc==0 and reason is None,(name,rc,reason)
    assert not err.read_bytes(),name
    return out.read_text()
try:
    version=run('node-version',[str(node),'--version'],30).strip();assert version=='v24.24.0'
    profile=json.loads(run('standalone',[str(node),str(root/'source/strict_json_qualification.mjs')],60))
    assert profile=={'accepted':18,'rejected':34,'prototypeChecks':3,'generated':2000,'generatedDuplicateControls':2000,'seed':167711}
    outcomes=json.loads(run('cross-node',[str(node),str(root/'replay.mjs')],60));assert len(outcomes)==696
    cross=json.loads(run('cross-python',[str(python),'-I','-B',str(root/'crosscheck.py')],60))
    assert cross['cases']==696 and cross['matching_profiles']==693 and cross['js_accepted']==565 and cross['js_rejected']==131
    assert cross['reference_import_binding'] and len(cross['declared_unsafe_divergences'])==3
    script='const m=await import('+json.dumps((root/'source/strict_json_qualification.mjs').as_uri())+');if(typeof m.strictJSON!=="function")throw Error("missing export");'
    assert run('silent-import',[str(node),'--input-type=module','-e',script],30)==''
    result={'pass':True,'source_head':'a7319e072015dc916f9bbf5feed1345b83d541d5','node_version':version,'profile':profile,'crosscheck':cross,'silent_import':True,'scope':'isolated synthetic decoding only; no schema/semantic/full composition/CPS/project/CI/formal/activation acceptance'}
finally:
    after=snapshot();private_json('after-private.json',after)
    guards={k:before[k]==after[k] for k in before};private_json('guards.json',guards);assert all(guards.values())
private_json('result.json',result)
print(json.dumps(result))
