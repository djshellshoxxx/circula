"""Root-only serial Argon parameter-shape regression qualifier; private raw output."""
from pathlib import Path
import os, sys, json, subprocess, hashlib, signal, time

ROOT = Path('/workspace/scratch/95ea9c3691cf/argon-shape-20261212')
CO = ROOT/'checkout'
SDK = Path('/workspace/scratch/95ea9c3691cf/oracle-native-20261211/sdk/go')
GO = SDK/'bin/go'
BASE = '29a2a2714bf426e642245fa445b905baaa4a36a9'
SDKHASH = '1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f'
PRIOR = Path('/workspace/scratch/95ea9c3691cf/auth-mfa-combination-20261212')
SIX = {'internal/service/password.go','internal/service/recovery.go','internal/service/cir_fnd_03_auth_test.go','internal/service/cir_fnd_03_expiry_race_test.go','internal/web/render.go','internal/web/mfa_departure_blocker_test.go'}
AUTH = {'TestCIRFND03BreakGlassCannotReinstateSuspendedAdminOrReviewer','TestCIRFND03ExplicitSessionBindingAndTenantIsolation','TestCIRFND03LegacyArgon2EqualizationEdgeCases','TestCIRFND03OperatorActionsAttributeBreakGlassSessionAndOperators','TestCIRFND03BreakGlassCannotReinstateSuspendedBreakGlassGrantee','TestCIRFND03LegacyPasswordHashWrongPasswordMatchesUnknownLoginWork','TestCIRFND03MultipleLiveBreakGlassSessionsFailClosedWithoutSessionID','TestCIRFND03OperatorCredentialsRecheckExplicitSessionAfterLazyExpiry','TestCIRFND03SuspendedAdminRequiresBreakGlassForOperatorCredentialOps'}
WEB = {'TestDepartureAdminBlockerMFAEnrolment','TestDepartureAndClosureBlockersRenderAsLinks'}
def sha(b): return hashlib.sha256(b).hexdigest()
assert len(sys.argv)==4 and sha(Path(__file__).read_bytes())==sys.argv[1]
started=time.monotonic();deadline=started+1200
assert sha(GO.read_bytes())==SDKHASH and (CO/'.git').is_dir() and not (CO/'.git').is_symlink()
braw=(ROOT/'native-bindings.json').read_bytes();assert sha(braw)==sys.argv[2]
binding=json.loads(braw);assert binding['head']==BASE and set(binding['baseline'])==SIX
assert binding['baseline']=={p:binding['red_postimages'][p] for p in SIX}
praw=(ROOT/'controller-protected.json').read_bytes();assert sha(praw)==sys.argv[3]
protected=json.loads(praw)
assert set(protected)=={'circula','sec005-wording-20261211/checkout','auth-mfa-combination-20261212/checkout','econ-repair-20261212/checkout','api-oracle-mutation-20261211/checkout','oracle-native-20261211/checkout','auth-main-composition-20261212/checkout'}
os.umask(0o077)
out=ROOT/'native';out.mkdir(mode=0o700,exist_ok=False)
tmp=out/'tmp';tmp.mkdir(mode=0o700);bins=out/'bins';bins.mkdir(mode=0o700)
def dump(name,value):
    target=out/name
    data=(json.dumps(value,indent=2)+'\n').encode()
    fd=os.open(target,os.O_WRONLY|os.O_CREAT|os.O_TRUNC,0o600)
    with os.fdopen(fd,'wb') as stream:stream.write(data)
private=json.loads(Path('/workspace/scratch/95ea9c3691cf/oracle-native-20261211/environment.json').read_text())
env={k:private[k] for k in ['HOME','PATH','LANG','CC','GOCACHE','GOMODCACHE','GOPATH','GOPROXY','GOSUMDB','HTTP_PROXY','HTTPS_PROXY','ALL_PROXY','NO_PROXY','http_proxy','https_proxy','all_proxy','no_proxy'] if k in private}
del private
assert env.get('GOSUMDB')=='sum.golang.org'
env.update(GOROOT=str(SDK),TMPDIR=str(tmp),GIT_DIR=str(CO/'.git'),GIT_WORK_TREE=str(CO),GIT_CONFIG_GLOBAL='/dev/null',GIT_CONFIG_NOSYSTEM='1',GIT_OPTIONAL_LOCKS='0',GOWORK='off',GOENV='off',GOFLAGS='',GOTOOLCHAIN='local',CGO_ENABLED='1',GOMAXPROCS='2',GOMEMLIMIT='1GiB',GOGC='50')
runtime={k:v for k,v in env.items() if not k.startswith('GIT_') and k.lower() not in {'http_proxy','https_proxy','all_proxy','no_proxy'}}
assert not any(k.startswith('GIT_') for k in runtime)
sdkraw=Path('/workspace/scratch/95ea9c3691cf/econ-repair-20261212/sdk-bindings.json').read_bytes();assert sha(sdkraw)=='068dbda81d289f44636bffd05acb7282926892b4216a8f39e837556ae8b5b74a'
sdkmeta=json.loads(sdkraw);assert sdkmeta['archive_sha256']=='625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f'
def sdkguard():
    assert len(sdkmeta['files'])==sdkmeta['verified_files']==15066
    assert set(sdkmeta['files'])=={str(p.relative_to(SDK)) for p in SDK.rglob('*') if p.is_file()}
    for p,v in sdkmeta['files'].items():assert not (SDK/p).is_symlink() and sha((SDK/p).read_bytes())==v,p
sdkguard()
receipts=[]
def invoke(args,execution_env,timeout,cwd=CO):
    timeout=min(timeout,deadline-time.monotonic());assert timeout>0,'overall deadline reached'
    start=time.monotonic();p=subprocess.Popen([str(x) for x in args],cwd=cwd,env=execution_env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,start_new_session=True)
    expired=False;killed=False
    try:so,se=p.communicate(timeout=timeout)
    except subprocess.TimeoutExpired:
        expired=True;killed=True
        try:os.killpg(p.pid,signal.SIGKILL)
        except ProcessLookupError:pass
        so,se=p.communicate(timeout=10)
    def absent():
        try:os.killpg(p.pid,0);return False
        except ProcessLookupError:return True
    if not absent():
        killed=True
        try:os.killpg(p.pid,signal.SIGKILL)
        except ProcessLookupError:pass
        for _ in range(20):
            if absent():break
            time.sleep(.05)
    return p.returncode,so,se,{'seconds':round(time.monotonic()-start,3),'timed_out':expired,'group_cleanup_kill':killed,'owned_group_absent_current_namespace':absent()}
def run(name,args,runtime_mode=False,timeout=180,cwd=CO):
    rc,so,se,cleanup=invoke(args,runtime if runtime_mode else env,timeout,cwd)
    for suffix,data in [('stdout',so),('stderr',se)]:
        fd=os.open(out/(name+'.'+suffix),os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
        with os.fdopen(fd,'wb') as stream:stream.write(data)
    receipts.append({'name':name,'argv':[str(x) for x in args],'exit':rc,'stdout_bytes':len(so),'stderr_bytes':len(se),'stdout_sha256':sha(so),'stderr_sha256':sha(se),**cleanup})
    dump('receipts.json',receipts);print(json.dumps({'phase':name,'exit':rc,'seconds':cleanup['seconds']}),flush=True)
    assert not cleanup['timed_out'] and cleanup['owned_group_absent_current_namespace']
    return rc,so,se
def git(*args):
    rc,so,se,cleanup=invoke(['git',*args],env,20)
    if rc or se or cleanup['timed_out'] or not cleanup['owned_group_absent_current_namespace']:
        for suffix,data in [('stdout',so),('stderr',se)]:
            fd=os.open(out/('git-failure.'+suffix),os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
            with os.fdopen(fd,'wb') as stream:stream.write(data)
        dump('git-failure.json',{'argv':list(args),'exit':rc,**cleanup})
        raise RuntimeError('bounded Git command failed')
    return so
assert git('rev-parse','HEAD').decode().strip()==BASE
paths=git('ls-tree','-r','--name-only',BASE).decode().splitlines();assert len(paths)==2274
basefiles={p:git('show',BASE+':'+p) for p in paths}
for p,blob in [('internal/service/password.go','1e7dbdedc8f636e735d1d0f069933300590b795b'),('internal/service/recovery.go','4324859860923407d92ba2ee480321537cd104b8')]:
    assert hashlib.sha1(b'blob '+str(len(basefiles[p])).encode()+b'\0'+basefiles[p]).hexdigest()==blob
post={p:(ROOT/'postimage'/p).read_bytes() for p in binding['postimages']}
red={p:(ROOT/'red-postimage'/p).read_bytes() for p in binding['red_postimages']}
assert set(post)==set(red) and len(set(post)-SIX)==1
newfile=next(iter(set(post)-SIX));assert newfile.startswith('internal/service/') and newfile.endswith('_test.go')
assert set(post)==SIX|{newfile}
for p,b in post.items():assert sha(b)==binding['postimages'][p]
for p,b in red.items():assert sha(b)==binding['red_postimages'][p]
prior_raw=(PRIOR/'native-bindings.json').read_bytes();assert sha(prior_raw)=='b4457674c1d2e21d27467969b532cf0cf87c06248ca50728f9895362b48b582c'
prior_binding=json.loads(prior_raw);assert prior_binding['baseline']==BASE and set(prior_binding['postimages'])==SIX
for p in SIX:
    assert red[p]==(PRIOR/'postimage'/p).read_bytes() and sha(red[p])==prior_binding['postimages'][p],p
assert red[newfile]==post[newfile]
assert {p for p in post if post[p]!=red[p]}=={'internal/service/password.go','internal/service/cir_fnd_03_auth_test.go'}
newtops=set(binding['new_test_names']);assert newtops=={'TestArgonShapePaddingWrongPasswordTrace','TestArgonShapePaddingCorrectPasswordTrace','TestArgonShapePaddingReusesAdmissionAndCancels','TestArgonShapePaddingSaltBounds'}
expected_new=set(binding['new_expected_named']);expected_fail=set(binding['red_expected_failed_named'])
assert newtops.issubset(expected_new) and expected_fail and expected_fail.issubset(expected_new)
assert {x.split('/')[0] for x in expected_new}==newtops
newpaths=sorted(set(post)-set(paths))
assert set(newpaths)=={'internal/service/cir_fnd_03_expiry_race_test.go','internal/web/mfa_departure_blocker_test.go',newfile}
indexsha=sha((CO/'.git/index').read_bytes());configsha=sha((CO/'.git/config').read_bytes())
def treefiles(root):return {str(p.relative_to(root)):p for p in root.rglob('*') if p.is_file() and '.git' not in p.relative_to(root).parts}
def priorguard():
    for rel,records in protected.items():
        root=ROOT.parent/rel;actual=treefiles(root)
        assert set(actual)==set(records['source']),rel
        for p,digest in records['source'].items():assert not actual[p].is_symlink() and sha(actual[p].read_bytes())==digest,(rel,p)
        for p,digest in records['git'].items():assert sha((root/'.git'/p).read_bytes())==digest,(rel,p)
def guard(current):
    assert git('rev-parse','HEAD').decode().strip()==BASE and sha(GO.read_bytes())==SDKHASH
    assert sha((CO/'.git/index').read_bytes())==indexsha and sha((CO/'.git/config').read_bytes())==configsha
    assert set(treefiles(CO))==set(paths)|set(newpaths)
    for p,b in basefiles.items():assert not (CO/p).is_symlink() and (CO/p).read_bytes()==current.get(p,b),p
    for p in newpaths:assert not (CO/p).is_symlink() and (CO/p).read_bytes()==current[p],p
    assert git('ls-files','--others','--exclude-standard').decode().splitlines()==newpaths
    priorguard()
def swap(current):
    for p in post:
        if red[p]!=post[p]:
            assert not (CO/p).is_symlink();(CO/p).write_bytes(current[p])
def qualify(tag,pkg,chosen,race=False,red_mode=False):
    binary=bins/tag;pattern='^('+'|'.join(sorted(chosen))+')$'
    try:
        rc,so,se=run(tag+'-compile',[GO,'test','-c','-buildvcs=true','-mod=readonly','-p=1']+(['-race'] if race else [])+['-o',binary,pkg],timeout=240);assert rc==0 and not so and not se
        bh=sha(binary.read_bytes());rc,so,se=run(tag+'-buildinfo',[GO,'version','-m',binary],True)
        assert rc==0 and not se and b'go1.26.12' in so and ('vcs.revision='+BASE).encode() in so and b'vcs.modified=true' in so and ((b'-race=true' in so)==race)
        rc,so,se=run(tag+'-run',[GO,'tool','test2json','-t','-p',pkg,binary,'-test.v','-test.count=1','-test.timeout=180s','-test.run='+pattern],True,timeout=200,cwd=CO/pkg.removeprefix('./'))
        rows=[json.loads(l) for l in so.splitlines()];terms=[x for x in rows if x.get('Action') in ('pass','fail','skip')];named=[x for x in terms if x.get('Test')];packages=[x for x in terms if not x.get('Test')]
        assert not se and b'DATA RACE' not in so and len(packages)==1 and all(x.get('Package')==pkg for x in rows)
        names=[x['Test'] for x in named];assert len(names)==len(set(names)) and {n for n in names if '/' not in n}==chosen
        assert not any(x['Action']=='skip' for x in terms)
        failed={x['Test'] for x in named if x['Action']=='fail'}
        if red_mode:
            assert rc==1 and packages[0]['Action']=='fail' and set(names)==expected_new and failed==expected_fail
        else:
            assert rc==0 and all(x['Action']=='pass' for x in terms)
            if pkg.endswith('service'):
                assert {n for n in names if n.split('/')[0] in newtops}==expected_new
                assert len([n for n in names if n.split('/')[0] in AUTH])==22
                assert any(n.endswith('/different_memory_uses_full_target') for n in names)
                assert all('TestCIRFND03OperatorCredentialsRecheckExplicitSessionAfterLazyExpiry/'+cmd+'/'+mode in names for cmd in ['reset-password','reset-mfa','unlock'] for mode in ['explicit-session','sole-session'])
            else:assert len(names)==7
        receipts[-1].update(binary_sha256=bh,mode='red' if red_mode else ('race' if race else 'normal'),terminal=terms)
        dump('receipts.json',receipts)
        return set(names),failed
    finally:
        if binary.exists():binary.unlink()
guard(post)
rc,so,se=run('gomod',[GO,'env','-json','GOMOD','GOWORK','GOVERSION','GOSUMDB','CGO_ENABLED'])
assert rc==0 and not se and json.loads(so)=={'GOMOD':str(CO/'go.mod'),'GOWORK':'off','GOVERSION':'go1.26.12','GOSUMDB':'sum.golang.org','CGO_ENABLED':'1'}
sets={};red_names=set();red_failed=set()
try:
    try:
        swap(red);guard(red)
        red_names,red_failed=qualify('red-service','./internal/service',newtops,red_mode=True)
        guard(red)
    finally:
        swap(post)
    guard(post)
    for race in (False,True):
        for pkg in ('./internal/service','./internal/web'):
            tag=('race-' if race else 'normal-')+pkg.rsplit('/',1)[-1]
            sets[tag],failed=qualify(tag,pkg,AUTH|newtops if pkg.endswith('service') else WEB,race)
            assert not failed;guard(post)
    for pkg in ['service','web']:assert sets['normal-'+pkg]==sets['race-'+pkg]
    rc,so,se=run('gofmt',[SDK/'bin/gofmt','-l',*sorted(post)]);assert rc==0 and not so and not se
    rc,so,se=run('vet',[GO,'vet','-buildvcs=true','-mod=readonly','-p=1','./internal/service','./internal/web'],timeout=240);assert rc==0 and not so and not se
    guard(post);sdkguard();assert not list(tmp.iterdir()) and not list(bins.iterdir())
    dump('result.json',{'status':'complete','baseline':BASE,'controller_sha256':sha(Path(__file__).read_bytes()),'input_bindings_sha256':sha(braw),'protected_bindings_sha256':sha(praw),'source_files':len(paths)+len(newpaths),'red_expected_failure':True,'red_named':sorted(red_names),'red_failed_named':sorted(red_failed),'green_named_by_mode_package':{k:sorted(v) for k,v in sets.items()},'same_normal_race_names':True,'original_six_red_preserved':True,'unmodified_overlay_four_green_preserved':True,'git_source_all_prior_sdk_guards':True,'runtime_selectors_cleared':True,'tmp_empty':True,'binaries_deleted':True,'scope':'Exact ordered Argon parameter trace regression; selected auth9+new4 and web2; complete service/web package binary compilation normal/race; format/vet','timing_privacy_or_performance_claim':False,'manual_server_benchmark':'not run; QA040/DEC023 pending'})
finally:
    swap(post)
    for p in bins.iterdir():p.unlink()
