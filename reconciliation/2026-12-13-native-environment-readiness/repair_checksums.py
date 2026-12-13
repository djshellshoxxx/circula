import hashlib,json,os,subprocess,time
from pathlib import Path
root=Path(__file__).resolve().parent;wt=root/'checkout'
env=dict(os.environ,GIT_DIR=str(wt/'.git'),GIT_WORK_TREE=str(wt),GIT_OPTIONAL_LOCKS='0',
 GOROOT=str(root/'sdk/go'),GOTOOLCHAIN='local',GOWORK='off',GOENV='off',GOFLAGS='-mod=readonly -p=1',
 GOOS='linux',GOARCH='amd64',GOMAXPROCS='2',GOMEMLIMIT='1GiB',GOGC='50',GOMODCACHE=str(root/'modules'),
 GOCACHE=str(root/'cache'),TMPDIR=str(root/'tmp'),HOME=str(root/'home'))
def git(*a):return subprocess.check_output(['git',*a],cwd=wt,env=env)
assert git('rev-parse','HEAD').strip()==b'29a2a2714bf426e642245fa445b905baaa4a36a9'
assert git('diff','--name-only').decode().splitlines()==['go.sum']
extra=(wt/'go.sum').read_bytes();original=git('show','HEAD:go.sum');patch=git('diff','--','go.sum')
assert len(extra.splitlines())==len(original.splitlines())+8
(root/'expanded-go.sum').write_bytes(extra);(root/'expanded-go-sum.patch').write_bytes(patch)
failure={'controller':'prepare_dependencies.py','exit_code':1,'boundary':'Final go.mod/go.sum source-hash equality assertion',
 'cause_observed':'go mod download all appended eight go.sum lines despite GOFLAGS=-mod=readonly; all four subprocesses exited0.',
 'expanded_sha256':hashlib.sha256(extra).hexdigest(),'committed_sha256':hashlib.sha256(original).hexdigest(),
 'not_claimed':'Not product/test/compiler failure; not full initial preparation success.'}
(root/'dependency-controller-failure.json').write_text(json.dumps(failure,indent=2)+'\n')
with (wt/'go.sum').open('wb') as f:f.write(original);f.flush();os.fsync(f.fileno())
assert (wt/'go.sum').read_bytes()==git('show','HEAD:go.sum')
assert not git('status','--porcelain=v1').strip()
assert os.statvfs(root).f_bavail*os.statvfs(root).f_frsize>=1073741824
mem=int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024
assert mem>=3758096384
before={p:hashlib.sha256((wt/p).read_bytes()).hexdigest() for p in ['go.mod','go.sum']}
start=time.monotonic();c=subprocess.run([str(root/'sdk/go/bin/go'),'mod','verify'],cwd=wt,env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=120)
assert c.returncode==0 and c.stdout==b'all modules verified\n'
assert before=={p:hashlib.sha256((wt/p).read_bytes()).hexdigest() for p in before}
assert not git('status','--porcelain=v1').strip()
result={'head':git('rev-parse','HEAD').decode().strip(),'tree':git('rev-parse','HEAD^{tree}').decode().strip(),
 'source_hashes':before,'clean':True,'repair':'Preserved eight added go.sum lines and diff; restored owncheckout exactHEAD go.sum; did not repeat download.',
 'verification':{'args':['mod','verify'],'exit_code':c.returncode,'seconds':time.monotonic()-start,'stdout':c.stdout.decode(),'stderr':c.stderr.decode()},
 'GOROOT_explicit':True,'GOOS':'linux','GOARCH':'amd64',
 'limits':'Environment preparation only; no product compile/test/VCS-stamped binary. Snapshot admission, no continuous resource monitor; GOMEMLIMIT soft not enforced ceiling.'}
(root/'checkout-result.json').write_text(json.dumps(result,indent=2)+'\n');print(json.dumps(result))
