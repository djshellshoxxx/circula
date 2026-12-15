import hashlib,json,os,shutil,signal,subprocess,time
from pathlib import Path
root=Path(__file__).resolve().parent;raw=root/'raw';raw.mkdir(mode=0o700,exist_ok=False)
node=Path(shutil.which('node')).resolve();receipts=[];start=time.monotonic()
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
assert digest(node)=='564f3d4289b0ce68b048c6ec3555e7b37154ff4419409c7f1319ab211609d9cd'
assert json.loads((root.parent/'result.json').read_text())['node_version']=='v24.24.0'
frozen=[*sorted((root/'source').rglob('*')),*sorted((root/'negative').rglob('*')),*sorted((root/'anchors').glob('*')),root/'inputs.json',root/'qualify.py',root.parent/'result.json',node]
frozen=[p for p in frozen if p.is_file()]
def snapshot():return {str(p.relative_to(root)) if p.is_relative_to(root) else str(p):{'sha256':digest(p),'size':p.stat().st_size} for p in frozen}
def save(name,value):
    p=root/name;p.write_text(json.dumps(value,indent=2)+'\n');p.chmod(0o600)
before=snapshot();save('before-private.json',before)
for x in json.loads((root/'inputs.json').read_text()):
    b=(root/x['path']).read_bytes();assert hashlib.sha1(b'blob '+str(len(b)).encode()+b'\0'+b).hexdigest()==x['sha']
for p in sorted((root/'source').rglob('*')):
    if not p.is_file():continue
    n=root/'negative'/p.relative_to(root/'source')
    assert n.read_bytes()==p.read_bytes()+(b' ' if p.name=='controller-vectors.json' else b'')
assert json.loads((root/'negative/controller-vectors.json').read_text())==json.loads((root/'source/controller-vectors.json').read_text())
def resources():
    s=os.statvfs(root)
    return {'disk_free':s.f_bavail*s.f_frsize,'host_memory_available':int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024}
def interrupted(sig,frame):raise SystemExit(128+sig)
for sig in [signal.SIGTERM,signal.SIGHUP]:signal.signal(sig,interrupted)
env=dict(os.environ,NODE_OPTIONS='',NODE_PATH='')
def run(name,args,expected=0):
    sample=resources()
    if sample['disk_free']<1073741824 or sample['host_memory_available']<3758096384:
        save('admission-rejection.json',{'name':name,'sample':sample});raise RuntimeError('admission rejected')
    minimum=dict(sample);begin=time.monotonic();child=None;rc=None;reason=None
    o=raw/(name+'.stdout');e=raw/(name+'.stderr')
    try:
        with o.open('wb') as fo,e.open('wb') as fe:
            o.chmod(0o600);e.chmod(0o600)
            child=subprocess.Popen(args,cwd=root,env=env,stdout=fo,stderr=fe,start_new_session=True)
            while child.poll() is None:
                s=resources();minimum={k:min(minimum[k],s[k]) for k in s}
                if s['disk_free']<536870912 or s['host_memory_available']<2147483648:reason='resource floor';raise RuntimeError(reason)
                if time.monotonic()-begin>30 or time.monotonic()-start>120:reason='deadline';raise TimeoutError(reason)
                time.sleep(.2)
    finally:
        if child is not None:
            if child.poll() is None:
                try:os.killpg(child.pid,signal.SIGKILL)
                except ProcessLookupError:pass
            rc=child.wait(timeout=10)
            try:os.killpg(child.pid,signal.SIGKILL)
            except ProcessLookupError:pass
        receipt={'name':name,'args':args,'exit_code':rc,'expected_exit':expected,'reason':reason,'seconds':time.monotonic()-begin,'minimum_observed':minimum}
        for label,p in [('stdout',o),('stderr',e)]:receipt[label+'_bytes']=p.stat().st_size;receipt[label+'_sha256']=digest(p)
        receipts.append(receipt);save('receipts.json',receipts)
    assert rc==expected and reason is None,(name,rc,reason)
    return o.read_text(),e.read_text()
try:
    out,err=run('standalone',[str(node),str(root/'source/conformance/controller_hash_qualification.mjs')]);assert not err
    profile=json.loads(out);assert profile=={'fixed':8,'orders':77,'preserved':16,'changed':28,'rejected':9}
    script='const m=await import('+json.dumps((root/'source/conformance/controller_hash_qualification.mjs').as_uri())+');if(typeof m.inputHash!=="function")throw Error("missing export");'
    assert run('silent-import',[str(node),'--input-type=module','-e',script])==('','')
    out,err=run('pin-negative',[str(node),str(root/'negative/conformance/controller_hash_qualification.mjs')],1)
    assert not out and 'unqualified fixture blob' in err and 'AssertionError' in err
    result={'pass':True,'source_head':'a7319e072015dc916f9bbf5feed1345b83d541d5','node_version_reused_same_binary':'v24.24.0','profile':profile,'silent_import':True,'pin_negative_expected_exit':1,'scope':'encoder fixture/property/refusal profile only; not full validation/composition/compiledGo equivalence/CPS/CI/formal/activation'}
finally:
    after=snapshot();save('after-private.json',after);guards={k:before[k]==after[k] for k in before};save('guards.json',guards);assert all(guards.values())
save('result.json',result);print(json.dumps(result))
