import hashlib,json,os,signal,shutil,subprocess,time
from pathlib import Path
r=Path(__file__).resolve().parent
proof=r/'proof';proof.mkdir(exist_ok=False)
template=r/'empty-template';template.mkdir(exist_ok=False)
raw=r/'proof-raw';raw.mkdir(exist_ok=False)
before=(r/'go.mod.before').read_bytes();after=(r/'go.mod.after').read_bytes()
assert before.replace(b'go 1.26.11',b'go 1.26.12',1)==after
(proof/'go.mod').write_bytes(before)
git=str(Path(shutil.which('git')).resolve())
env=dict(os.environ,GIT_DIR=str(proof/'.git'),GIT_WORK_TREE=str(proof),GIT_INDEX_FILE=str(proof/'.git/index'),GIT_OPTIONAL_LOCKS='0',GIT_CONFIG_NOSYSTEM='1',GIT_CONFIG_GLOBAL='/dev/null',GIT_CONFIG_COUNT='0')
receipts=[]
def h(p):return hashlib.sha256(p.read_bytes()).hexdigest()
frozen={n:h(r/n) for n in ['go.mod.before','go.mod.after','ci.yml','toolchain.patch','verify_patch.py']}
def capacity():
 s=os.statvfs(r);m=int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024
 return {'disk':s.f_bavail*s.f_frsize,'host_memory':m}
def run(name,args,expected=0):
 minimum=capacity();(r/'last-admission.json').write_text(json.dumps(minimum))
 if minimum['disk']<1073741824 or minimum['host_memory']<3758096384:
  (r/'admission-rejection.json').write_text(json.dumps(minimum));raise RuntimeError('admission rejected')
 out=raw/(name+'.stdout');err=raw/(name+'.stderr');p=None;start=time.monotonic()
 with out.open('wb') as o,err.open('wb') as e:
  os.chmod(out,0o600);os.chmod(err,0o600)
  try:
   p=subprocess.Popen([git,*args],cwd=proof,env=env,stdout=o,stderr=e,start_new_session=True)
   while p.poll() is None:
    cap=capacity();minimum={k:min(minimum[k],cap[k]) for k in cap}
    assert cap['disk']>=536870912 and cap['host_memory']>=2147483648
    if time.monotonic()-start>30:raise TimeoutError(name)
    time.sleep(.2)
  finally:
   if p is not None:
    if p.poll() is None:
     try:os.killpg(p.pid,signal.SIGKILL)
     except ProcessLookupError:pass
    rc=p.wait(timeout=10)
  receipt={'name':name,'args':args,'exit_code':rc,'expected_exit':expected,'minimum_observed':minimum,'stdout_bytes':out.stat().st_size,'stderr_bytes':err.stat().st_size,'stdout_sha256':h(out),'stderr_sha256':h(err)}
  receipts.append(receipt);(r/'proof-receipts.json').write_text(json.dumps(receipts,indent=2)+'\n')
  assert rc==expected
try:
 run('init',['-c','init.defaultBranch=proof','init','-q','--template='+str(template)])
 run('check',['apply','--check',str(r/'toolchain.patch')])
 run('apply',['apply',str(r/'toolchain.patch')])
 assert (proof/'go.mod').read_bytes()==after
 run('reapply-rejected',['apply','--check',str(r/'toolchain.patch')],1)
 assert 'patch does not apply' in (raw/'reapply-rejected.stderr').read_text()
 assert (proof/'go.mod').read_bytes()==after
 (r/'proof-result.json').write_text(json.dumps({'pass':True,'minimal_fixture_only':True,'postimage_sha256':h(proof/'go.mod'),'git_binary_sha256':h(Path(git)),'controlled_commands':4,'limits':'Gitpatchmechanicsonly/notfullcheckout/Go-module-binding/build/vulnerabilityscan/CI/mergeacceptance'},indent=2)+'\n')
finally:
 guards={n:h(r/n)==v for n,v in frozen.items()}
 (r/'proof-guards.json').write_text(json.dumps(guards,indent=2)+'\n');assert all(guards.values())
