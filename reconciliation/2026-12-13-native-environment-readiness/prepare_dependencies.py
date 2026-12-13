import hashlib, json, os, subprocess, time
from pathlib import Path

root=Path(__file__).resolve().parent
wt=root/'checkout'
for name in ['modules','cache','tmp','home']:(root/name).mkdir(exist_ok=True)
env=dict(os.environ, GIT_DIR=str(wt/'.git'),GIT_WORK_TREE=str(wt),GIT_OPTIONAL_LOCKS='0',
 GOTOOLCHAIN='local',GOWORK='off',GOENV='off',GOFLAGS='-mod=readonly -p=1',
 GOMAXPROCS='2',GOMEMLIMIT='1GiB',GOGC='50',GOMODCACHE=str(root/'modules'),
 GOCACHE=str(root/'cache'),TMPDIR=str(root/'tmp'),HOME=str(root/'home'))
go=str(root/'sdk/go/bin/go')
def git(*args):return subprocess.check_output(['git',*args],cwd=wt,env=env,text=True).strip()
assert git('rev-parse','HEAD')=='29a2a2714bf426e642245fa445b905baaa4a36a9'
assert git('rev-parse','HEAD^{tree}')=='82455a3e102d3271d7f1c85d8594437aaa5a4fe6'
assert not git('status','--porcelain=v1')
source={p:hashlib.sha256((wt/p).read_bytes()).hexdigest() for p in ['go.mod','go.sum']}
results=[]
for args in [['version'],['env','GOMOD','GOVERSION','GOWORK','GOTOOLCHAIN','GOSUMDB','GOPROXY'],['mod','download','all'],['mod','verify']]:
 s=os.statvfs(root);assert s.f_bavail*s.f_frsize>=1073741824
 mem=int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024
 assert mem>=3758096384
 start=time.monotonic()
 try:
  c=subprocess.run([go,*args],cwd=wt,env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=240)
  row={'args':args,'exit_code':c.returncode,'seconds':time.monotonic()-start,
   'stdout':c.stdout.decode(errors='replace'),'stderr':c.stderr.decode(errors='replace')}
 except subprocess.TimeoutExpired as e:
  row={'args':args,'timeout':True,'seconds':time.monotonic()-start}
 results.append(row);(root/'dependency-results.json').write_text(json.dumps(results,indent=2)+'\n')
 print(json.dumps(row),flush=True)
 if row.get('exit_code')!=0:break
 if args[0]=='env':assert row['stdout'].splitlines()[0]==str(wt/'go.mod')
assert source=={p:hashlib.sha256((wt/p).read_bytes()).hexdigest() for p in source}
assert not git('status','--porcelain=v1')
(root/'checkout-result.json').write_text(json.dumps({'head':git('rev-parse','HEAD'),'tree':git('rev-parse','HEAD^{tree}'),
 'source_hashes':source,'clean':True,'commands':len(results),'commands_all_passed':all(r.get('exit_code')==0 for r in results),
 'limits':'No product build/test; git binding configured but compiled VCS stamping not yet executed. Host memory snapshot admission only; no continuous resource monitor.'},indent=2)+'\n')
