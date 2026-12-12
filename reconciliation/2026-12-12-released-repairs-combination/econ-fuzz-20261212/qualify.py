import os,sys,json,hashlib,pathlib,subprocess,time,signal,shutil,re
R=pathlib.Path('/workspace/scratch/95ea9c3691cf'); D=R/'econ-fuzz-20261212'; S=R/'combined-static-gates-20261212/checkout'; C=D/'checkout'; SDK=R/'oracle-native-20261211/sdk/go'; G=SDK/'bin/go'
BASE='29a2a2714bf426e642245fa445b905baaa4a36a9'; TREE='6e67e8223d61a599d4d3a39b0bc610bf635d5d3c'
MAP=R/'combined-static-gates-20261212/source-map.json'; SM=R/'econ-repair-20261212/sdk-bindings.json'
def h(b): return hashlib.sha256(b).hexdigest()
def save(n,v): (D/n).write_text(json.dumps(v,indent=2)+'\n')
def sources(root):
    m=json.loads(MAP.read_text()); out={}
    for p,x in m.items():
        q=root/p; b=q.read_bytes(); assert not q.is_symlink(); assert len(b)==x['bytes'] and h(b)==x['sha256']; assert hashlib.sha1(b'blob '+str(len(b)).encode()+b'\0'+b).hexdigest()==x['git_blob']; assert bool(q.stat().st_mode&0o111)==(x['mode']=='100755'); out[p]=h(b)
    extras=[str(p.relative_to(root)) for p in root.rglob('*') if p.is_file() and '.git' not in p.relative_to(root).parts and str(p.relative_to(root)) not in m]
    return {'count':len(out),'map_sha256':h(MAP.read_bytes()),'extras':extras}
def sdk():
    assert h(SM.read_bytes())=='068dbda81d289f44636bffd05acb7282926892b4216a8f39e837556ae8b5b74a'
    m=json.loads(SM.read_text())['files']; assert len(m)==15066
    for p,x in m.items(): assert h((SDK/p).read_bytes())==x
    actual={str(p.relative_to(SDK)) for p in SDK.rglob('*') if p.is_file()}; assert actual==set(m)
    return {'files':len(m),'go_sha256':h(G.read_bytes()),'manifest_sha256':h(SM.read_bytes())}
E={'PATH':str(SDK/'bin')+':/usr/bin:/bin','HOME':str(D/'home'),'TMPDIR':str(D/'tmp'),'LANG':'C.UTF-8','GOWORK':'off','GOENV':'off','GOTOOLCHAIN':'local','GOFLAGS':'','GOPROXY':'off','GOSUMDB':'sum.golang.org','GOMAXPROCS':'2','GOMEMLIMIT':'1GiB','GOGC':'50','CGO_ENABLED':'1','GOCACHE':str(R/'oracle-native-20261211/cache'),'GOMODCACHE':str(R/'oracle-native-20261211/modules'),'GOPATH':str(D/'gopath'),'GIT_OPTIONAL_LOCKS':'0'}
receipts=[]
def run(name,argv,cwd,env,seconds):
    start=time.monotonic(); a=D/'raw'/f'{name}.stdout'; b=D/'raw'/f'{name}.stderr'; timed=False
    with a.open('xb') as o,b.open('xb') as e:
        os.chmod(a,0o600); os.chmod(b,0o600); p=subprocess.Popen(argv,cwd=cwd,env=env,stdout=o,stderr=e,start_new_session=True)
        try: rc=p.wait(timeout=seconds)
        except subprocess.TimeoutExpired: timed=True; os.killpg(p.pid,signal.SIGKILL); rc=p.wait()
        try: os.killpg(p.pid,0); absent=False
        except ProcessLookupError: absent=True
        if not absent:
            os.killpg(p.pid,signal.SIGKILL)
            try: os.killpg(p.pid,0); absent=False
            except ProcessLookupError: absent=True
    r={'name':name,'argv':argv,'exit':rc,'seconds':round(time.monotonic()-start,3),'timed_out':timed,'namespace_group_absent':absent,'stdout':{'bytes':a.stat().st_size,'sha256':h(a.read_bytes())},'stderr':{'bytes':b.stat().st_size,'sha256':h(b.read_bytes())}}
    receipts.append(r); save('receipts.json',receipts); assert rc==0 and not timed and absent,r
    return a.read_text(),b.read_text()
def git_state(root): return {p:h((root/'.git'/p).read_bytes()) for p in ['HEAD','index','config']}
def main():
    assert not C.exists() and not (D/'result.json').exists() and not (D/'raw').exists()
    assert shutil.disk_usage(D).free>3*1024**3
    mem=int(re.search(r'MemAvailable:\s+(\d+)',pathlib.Path('/proc/meminfo').read_text())[1])*1024; assert mem>2*1024**3
    for p in ['raw','tmp','home','gopath','fuzzcache']: (D/p).mkdir(mode=0o700)
    pre={'source':sources(S),'sdk':sdk(),'git':git_state(S),'disk_free':shutil.disk_usage(D).free,'mem_available':mem}; assert pre['source']['extras']==[]; save('preflight.json',pre)
    run('clone',['git','clone','--no-hardlinks','--no-checkout',str(S),str(C)],D,E,60)
    GE=dict(E,GIT_DIR=str(C/'.git'),GIT_WORK_TREE=str(C))
    run('checkout',['git','checkout','--detach',BASE],C,GE,30)
    for p in json.loads(MAP.read_text()):
        dst=C/p; dst.parent.mkdir(parents=True,exist_ok=True); shutil.copy2(S/p,dst)
    run('stage',['git','add','--all'],C,GE,30)
    tree,_=run('tree',['git','write-tree'],C,GE,30); assert tree.strip()==TREE
    head,_=run('head',['git','rev-parse','HEAD'],C,GE,30); assert head.strip()==BASE
    cg=git_state(C); own=sources(C); assert own['extras']==[]
    out,_=run('version',[str(G),'version'],C,GE,30); assert out.strip()=='go version go1.26.12 linux/amd64'
    out,_=run('gomod',[str(G),'env','GOMOD'],C,GE,30); assert out.strip()==str(C/'go.mod')
    B=D/'econ-fuzz.test'
    try:
        run('compile',[str(G),'test','-c','-buildvcs=true','-mod=readonly','-p=1','-fuzz=^FuzzStep$','-o',str(B),'./internal/econ'],C,GE,180)
        bi,_=run('buildinfo',[str(G),'version','-m',str(B)],C,GE,30); assert 'vcs.revision='+BASE in bi and 'vcs.modified=true' in bi and 'go1.26.12' in bi
        out,err=run('fuzz',[str(B),'-test.run=^$','-test.fuzz=^FuzzStep$','-test.fuzztime=60s','-test.parallel=1','-test.timeout=100s','-test.fuzzcachedir='+str(D/'fuzzcache'),'-test.v'],C/'internal/econ',E,120)
        combined=out+'\n'+err; counts=[int(x) for x in re.findall(r'execs: (\d+)',combined)]; assert counts and max(counts)>2; assert 'gathering baseline coverage: 2/2 completed' in combined and 'fuzzing with 1 workers' in combined and '--- PASS: FuzzStep' in combined and '\nPASS\n' in combined; assert 'FAIL' not in combined and 'SKIP' not in combined
        save('fuzz-summary.json',{'max_executions':max(counts),'one_worker':True,'baseline':2,'seconds_requested':60,'race':False,'not_full_campaign_or_security_adoption_proof':True,'binary_sha256':h(B.read_bytes()),'buildinfo':bi})
    finally:
        if B.exists(): B.unlink()
        post={'source':sources(S),'sdk':sdk(),'git':git_state(S),'own_source':sources(C),'own_git':git_state(C),'binary_absent':not B.exists(),'tmp_files':[str(p.relative_to(D/'tmp')) for p in (D/'tmp').rglob('*') if p.is_file()]}; save('postflight.json',post)
        assert post['source']==pre['source'] and post['sdk']==pre['sdk'] and post['git']==pre['git'] and post['own_git']==cg and post['own_source']==own and post['binary_absent'] and not post['tmp_files']
    save('result.json',{'status':'PASS','tree':TREE,'baseline':BASE,'receipts':len(receipts),'source_count':2278,'fuzz':json.loads((D/'fuzz-summary.json').read_text()),'limits':'Pure existing FuzzStep only, normal instrumentation/singleworker60s. No policy activation, other fuzz targets, race campaign, fullproject/runtime/platform/formal/publishedhead or adoption claim. RAW private.'})
if __name__=='__main__': main()
