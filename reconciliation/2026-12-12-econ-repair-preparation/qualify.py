"""Serial isolated econ-only RED/GREEN qualifier. No application/service imports."""
from pathlib import Path
import os, sys, json, subprocess, hashlib, signal, time, re

ROOT = Path('/workspace/scratch/95ea9c3691cf/econ-repair-20261212')
CO = ROOT/'checkout'
SDK = Path('/workspace/scratch/95ea9c3691cf/oracle-native-20261211/sdk/go')
GO = SDK/'bin/go'
BASE = '29a2a2714bf426e642245fa445b905baaa4a36a9'
SDKHASH = '1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f'
CP = 'internal/econ/controller.go'
TP = 'internal/econ/input_identity_regression_test.go'
def sha(b): return hashlib.sha256(b).hexdigest()
assert len(sys.argv)==5 and sha(Path(__file__).read_bytes())==sys.argv[1]
assert sha(GO.read_bytes())==SDKHASH and (CO/'.git').is_dir()
out=ROOT/'native';out.mkdir(exist_ok=False)
tmp=out/'tmp';tmp.mkdir(); bins=out/'bins';bins.mkdir()
private=json.loads(Path('/workspace/scratch/95ea9c3691cf/oracle-native-20261211/environment.json').read_text())
env={k:private[k] for k in ['HOME','PATH','LANG','CC','GOCACHE','GOMODCACHE','GOPATH','GOPROXY','GOSUMDB','HTTP_PROXY','HTTPS_PROXY','ALL_PROXY','NO_PROXY','http_proxy','https_proxy','all_proxy','no_proxy'] if k in private}
assert env.get('GOSUMDB')=='sum.golang.org'
env.update(GOROOT=str(SDK),TMPDIR=str(tmp),GIT_DIR=str(CO/'.git'),GIT_WORK_TREE=str(CO),GIT_CONFIG_GLOBAL='/dev/null',GIT_CONFIG_NOSYSTEM='1',GIT_OPTIONAL_LOCKS='0',GOWORK='off',GOENV='off',GOFLAGS='',GOTOOLCHAIN='local',CGO_ENABLED='1',GOMAXPROCS='2',GOMEMLIMIT='1GiB',GOGC='50')
runtime={k:v for k,v in env.items() if not k.startswith('GIT_') and k.lower() not in {'http_proxy','https_proxy','all_proxy','no_proxy'}}
sdkraw=(ROOT/'sdk-bindings.json').read_bytes();assert sha(sdkraw)==sys.argv[4]
sdkmeta=json.loads(sdkraw)
assert sdkmeta['archive_sha256']=='625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f'
def sdkguard():
    assert len(sdkmeta['files'])==sdkmeta['verified_files']==15066
    assert set(sdkmeta['files'])=={str(p.relative_to(SDK)) for p in SDK.rglob('*') if p.is_file()}
    for p,v in sdkmeta['files'].items():assert not (SDK/p).is_symlink() and sha((SDK/p).read_bytes())==v,p
sdkguard()
receipts=[]
def invoke(args, execution_env, timeout, cwd=CO):
    start=time.monotonic(); p=subprocess.Popen([str(x) for x in args],cwd=cwd,env=execution_env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,start_new_session=True)
    expired=False; killed=False
    try:
        so,se=p.communicate(timeout=timeout)
    except subprocess.TimeoutExpired:
        expired=True; killed=True
        try: os.killpg(p.pid,signal.SIGKILL)
        except ProcessLookupError: pass
        so,se=p.communicate(timeout=10)
    def absent():
        try: os.killpg(p.pid,0); return False
        except ProcessLookupError: return True
    if not absent():
        killed=True
        try: os.killpg(p.pid,signal.SIGKILL)
        except ProcessLookupError: pass
        for _ in range(20):
            if absent():break
            time.sleep(.05)
    return p.returncode,so,se,{'seconds':round(time.monotonic()-start,3),'timed_out':expired,'group_cleanup_kill':killed,'owned_group_absent_current_namespace':absent()}
def run(name,args,runtime_mode=False,timeout=180,cwd=CO):
    rc,so,se,cleanup=invoke(args,runtime if runtime_mode else env,timeout,cwd)
    (out/(name+'.stdout')).write_bytes(so);(out/(name+'.stderr')).write_bytes(se)
    rec={'name':name,'argv':[str(x) for x in args],'exit':rc,'stdout_bytes':len(so),'stderr_bytes':len(se),'stdout_sha256':sha(so),'stderr_sha256':sha(se),**cleanup}
    receipts.append(rec);(out/'receipts.json').write_text(json.dumps(receipts,indent=2)+'\n');print(json.dumps({'phase':name,'exit':rc,'seconds':cleanup['seconds']}),flush=True)
    assert not cleanup['timed_out'] and cleanup['owned_group_absent_current_namespace']
    return rc,so,se
git_calls=0
def git(*args):
    global git_calls
    git_calls+=1
    rc,so,se,cleanup=invoke(['git',*args],env,20)
    if rc or se or cleanup['timed_out'] or not cleanup['owned_group_absent_current_namespace']:
        (out/'git-failure.stdout').write_bytes(so);(out/'git-failure.stderr').write_bytes(se)
        (out/'git-failure.json').write_text(json.dumps({'argv':list(args),'exit':rc,**cleanup},indent=2)+'\n')
        raise RuntimeError('bounded Git command failed')
    return so
assert git('rev-parse','HEAD').decode().strip()==BASE
paths=git('ls-tree','-r','--name-only',BASE).decode().splitlines();assert len(paths)==2274
basefiles={p:git('show',BASE+':'+p) for p in paths}
red=(ROOT/'frozen/red'/CP).read_bytes();green=(ROOT/'reviewed-green-controller.go').read_bytes();test=(ROOT/'frozen/green'/TP).read_bytes()
assert sha(green)==sys.argv[2] and sha(test)==sys.argv[3]
assert red==basefiles[CP] and (CO/CP).read_bytes()==red and (CO/TP).read_bytes()==test
indexsha=sha((CO/'.git/index').read_bytes());configsha=sha((CO/'.git/config').read_bytes())
protected=Path('/workspace/scratch/95ea9c3691cf/oracle-native-20261211/checkout')
prior={p:sha((protected/p).read_bytes()) for p in paths}
def guard(controller):
    assert sha(GO.read_bytes())==SDKHASH and git('rev-parse','HEAD').decode().strip()==BASE
    assert sha((CO/'.git/index').read_bytes())==indexsha and sha((CO/'.git/config').read_bytes())==configsha
    for p,b in basefiles.items(): assert (CO/p).read_bytes()==(controller if p==CP else b),p
    assert (CO/TP).read_bytes()==test
    assert git('ls-files','--others','--exclude-standard').decode().splitlines()==[TP]
    assert all(sha((protected/p).read_bytes())==v for p,v in prior.items())
guard(red)
rc,so,se=run('gomod',[GO,'env','-json','GOMOD','GOWORK','GOVERSION','GOSUMDB','CGO_ENABLED'])
v=json.loads(so);assert rc==0 and not se and v=={'GOMOD':str(CO/'go.mod'),'GOWORK':'off','GOVERSION':'go1.26.12','GOSUMDB':'sum.golang.org','CGO_ENABLED':'1'}
reg=r'^(TestInputHashCategoryBoundaryRegression|TestWarmupUpperBoundRegression)$'
def buildrun(tag,pkg,race=False,selection=None,red_mode=False):
    binary=bins/tag
    try:
        args=[GO,'test','-c','-buildvcs=true','-mod=readonly','-p=1']+(['-race'] if race else [])+['-o',binary,pkg]
        rc,so,se=run(tag+'-compile',args);assert rc==0 and not so and not se
        bh=sha(binary.read_bytes());rc,so,se=run(tag+'-buildinfo',[GO,'version','-m',binary],True)
        assert rc==0 and not se and b'go1.26.12' in so and ('vcs.revision='+BASE).encode() in so and b'vcs.modified=true' in so and ((b'-race=true' in so)==race)
        args=[GO,'tool','test2json','-t','-p',pkg,binary,'-test.v','-test.count=1','-test.timeout=120s']+(['-test.run='+selection] if selection else [])
        rc,so,se=run(tag+'-run',args,True,cwd=CO/pkg.removeprefix('./'))
        rows=[json.loads(l) for l in so.splitlines()];terms=[r for r in rows if r.get('Action') in ('pass','fail','skip')];named=[r for r in terms if r.get('Test')];package=[r for r in terms if not r.get('Test')]
        assert not se and b'DATA RACE' not in so and len(package)==1 and all(r.get('Package')==pkg for r in rows)
        diagnostic=''.join(r.get('Output','') for r in rows)
        if red_mode:
            assert rc==1 and package[0]['Action']=='fail' and len(named)==2 and all(r['Action']=='fail' for r in named) and {r['Test'] for r in named}=={'TestInputHashCategoryBoundaryRegression','TestWarmupUpperBoundRegression'}
            assert 'accepted one-category and two-category runs share input hash 5a524bf4d9bb7b7dcedc6702d6187b21a6086e2f95606f6863ba99e36d9a6c4e' in diagnostic
            assert 'Validate error = <nil>, want econ: invalid policy' in diagnostic and 'NewState error = <nil>, want econ: invalid policy' in diagnostic and 'Step error = <nil>, want econ: invalid policy' in diagnostic
            assert 'fixture 0 policy refused' not in diagnostic and 'fixture 1 policy refused' not in diagnostic
        else: assert rc==0 and named and all(r['Action']=='pass' for r in terms)
        receipts[-1].update(binary_sha256=bh,normal_or_race='race' if race else 'normal',terminal=terms)
        (out/'receipts.json').write_text(json.dumps(receipts,indent=2)+'\n')
    finally:
        if binary.exists():binary.unlink()
try:
    buildrun('red-econ','./internal/econ',selection=reg,red_mode=True);guard(red)
    (CO/CP).write_bytes(green);guard(green)
    for race in (False,True):
        for pkg in ('./internal/econ','./internal/econ/sim'):
            buildrun(('race-' if race else 'normal-')+pkg.rsplit('/',1)[-1],pkg,race);guard(green)
    rc,so,se=run('gofmt',[SDK/'bin/gofmt','-l',CP,TP]);assert rc==0 and not so and not se
    rc,so,se=run('vet',[GO,'vet','-buildvcs=true','-mod=readonly','-p=1','./internal/econ/...']);assert rc==0 and not so and not se
    guard(green);sdkguard();assert not list(tmp.iterdir()) and not list(bins.iterdir())
    result={'status':'complete','baseline':BASE,'source_files':len(paths)+1,'red_named_fail':2,'green_modes':['normal','race'],'scope':'pure econ and sim only; no service/store/application/activation','controller_sha256':sha(Path(__file__).read_bytes()),'red_controller_sha256':sha(red),'green_controller_sha256':sha(green),'test_sha256':sha(test),'prior_checkout_unchanged':True,'git_index_config_unchanged':True,'tmp_empty':True,'binaries_deleted':True}
    (out/'result.json').write_text(json.dumps(result,indent=2)+'\n')
finally:
    for p in bins.iterdir():p.unlink()
