import hashlib,json,os,signal,subprocess,time
from pathlib import Path
source_root=Path(__file__).resolve().parent;root=source_root/'green';root.mkdir(exist_ok=False);ready=source_root.parent/'native-ready-20261213';wt=source_root/'checkout';go=ready/'sdk/go/bin/go'
for p in ['raw','tmp','bin']:(root/p).mkdir(exist_ok=True)
env=dict(os.environ,GIT_DIR=str(wt/'.git'),GIT_WORK_TREE=str(wt),GIT_OPTIONAL_LOCKS='0',GOROOT=str(ready/'sdk/go'),
 GOTOOLCHAIN='local',GOWORK='off',GOENV='off',GOFLAGS='-mod=readonly -p=1',GOOS='linux',GOARCH='amd64',CGO_ENABLED='1',
 GOMAXPROCS='2',GOMEMLIMIT='1GiB',GOGC='50',GOMODCACHE=str(ready/'modules'),GOCACHE=str(ready/'cache'),TMPDIR=str(root/'tmp'),HOME=str(ready/'home'),GOPROXY='off',GOSUMDB='sum.golang.org')
def git(*a):return subprocess.check_output(['git',*a],cwd=wt,env=env)
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def manifest(p):return {str(x.relative_to(p)):digest(x) for x in sorted(p.rglob('*')) if x.is_file()}
def resources():
 s=os.statvfs(root);m=int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024
 return {'disk':s.f_bavail*s.f_frsize,'host_memory_available':m}
def source():return {p.decode():digest(wt/p.decode()) for p in git('ls-files','--cached','--others','--exclude-standard','-z').split(b'\0') if p}
def old_guard():
 p=source_root.parent/'circula';e=dict(os.environ,GIT_OPTIONAL_LOCKS='0');b=json.loads((ready/'original-before.json').read_text())
 return {'status_sha256':hashlib.sha256(subprocess.check_output(['git','-C',str(p),'status','--porcelain=v1','-z'],env=e)).hexdigest(),'head':subprocess.check_output(['git','-C',str(p),'rev-parse','HEAD'],env=e,text=True).strip(),'index_sha256':digest(p/'.git/index'),'dirty_files':{x:digest(p/x) for x in b['dirty_files']}}
def stop_signal(sig,frame):raise SystemExit(128+sig)
for sig in [signal.SIGTERM,signal.SIGHUP]:signal.signal(sig,stop_signal)
retained=json.loads((ready/'original-before.json').read_text())
assert old_guard()=={k:retained[k] for k in ['head','index_sha256','status_sha256','dirty_files']}
assert git('rev-parse','HEAD').decode().strip()=='29a2a2714bf426e642245fa445b905baaa4a36a9'
allowed={'internal/web/h_trades.go','internal/web/refusal.go','internal/web/templates/propose.html','internal/web/messages/en.json','internal/web/trade_listing_correction_test.go','internal/web/messages/trade_listing_detail_test.go','docs/dev/MESSAGES.md','docs/TRACEABILITY.md'}
assert set(git('diff','e94ec680849d2d26e26eeb85e4910efe50c691e2','--name-only').decode().splitlines()) <= allowed
assert set(git('ls-files','--others','--exclude-standard').decode().splitlines()) <= allowed
assert digest(go)=='1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f'
before={'source':source(),'sdk':manifest(ready/'sdk/go'),'modules':manifest(ready/'modules'),'old':old_guard(),
 'git_head':git('rev-parse','HEAD').decode().strip(),'git_index':digest(wt/'.git/index'),'seed_head':subprocess.check_output(['git','-C',str(ready/'checkout'),'rev-parse','HEAD'],env=dict(os.environ,GIT_OPTIONAL_LOCKS='0'),text=True).strip()}
(root/'before-private.json').write_text(json.dumps(before,sort_keys=True));os.chmod(root/'before-private.json',0o600)
receipts=[]
def run(name,args,deadline,exe=None,expected=0):
 r=resources();assert r['disk']>=1073741824 and r['host_memory_available']>=3758096384
 out=root/'raw'/f'{name}.stdout';err=root/'raw'/f'{name}.stderr'
 start=time.monotonic();reason=None;minimum=dict(r)
 with out.open('wb') as o,err.open('wb') as e:
  os.chmod(out,0o600);os.chmod(err,0o600)
  c=None;thrown=None;rc=None;group_absent=True
  try:
   c=subprocess.Popen([str(exe or go),*args],cwd=wt,env=env,stdout=o,stderr=e,start_new_session=True)
   while c.poll() is None:
    r=resources();minimum={k:min(minimum[k],r[k]) for k in r}
    if r['disk']<536870912 or r['host_memory_available']<2147483648:reason='resource_abort'
    if time.monotonic()-start>deadline:reason='deadline'
    if reason:break
    time.sleep(1)
  except BaseException as exc:
   reason='controller_exception';thrown=exc
  finally:
   if c is not None:
    if c.poll() is None:
     try:os.killpg(c.pid,signal.SIGKILL)
     except ProcessLookupError:pass
    rc=c.wait(timeout=10)
    try:
     os.killpg(c.pid,0)
     os.killpg(c.pid,signal.SIGKILL)
    except ProcessLookupError:pass
    until=time.monotonic()+5
    while True:
     try:os.killpg(c.pid,0);group_absent=False
     except ProcessLookupError:group_absent=True
     if group_absent or time.monotonic()>=until:break
     time.sleep(.1)
 receipt={'name':name,'args':args,'exit_code':rc,'reason':reason,'seconds':time.monotonic()-start,'minimum_observed':minimum,
  'process_group_absent_in_namespace':group_absent,'stdout_bytes':out.stat().st_size,'stderr_bytes':err.stat().st_size,'stdout_sha256':digest(out),'stderr_sha256':digest(err)}
 receipts.append(receipt);(root/'receipts.json').write_text(json.dumps(receipts,indent=2)+'\n');print(json.dumps(receipt),flush=True)
 if thrown is not None:raise thrown
 assert rc==expected and reason is None and group_absent
 return out.read_text()
try:
 binding=run('binding',['env','GOMOD','GOVERSION'],30);assert binding.splitlines()==[str(wt/'go.mod'),'go1.26.12']
 files=['internal/web/h_trades.go','internal/web/refusal.go','internal/web/trade_listing_correction_test.go','internal/web/messages/trade_listing_detail_test.go']
 run('format',['-w',*files],30,exe=ready/'sdk/go/bin/gofmt')
 formatted=source()
 assert set(before['source'])==set(formatted) and {p for p in formatted if formatted[p]!=before['source'][p]} <= set(files)
 frozen=formatted
 run('trace-generate',['run','./scripts/traceability','-head','29a2a271','-o','docs/TRACEABILITY.md'],600)
 generated=source()
 assert set(frozen)==set(generated) and {p for p in generated if generated[p]!=frozen[p]} <= {'docs/TRACEABILITY.md'}
 diagnostic=source_root/'full-citations.md'
 run('trace-citations',['run','./scripts/traceability','-head','29a2a271','-max-cites','10000','-o',str(diagnostic)],600)
 row=next(x for x in diagnostic.read_text().splitlines() if x.startswith('| UX-047 |'))
 for name in ['TestTradeArchivedListingCorrectionHTTP','TestTradeInvalidListingCorrectionHTTP','TestTradeListingDetailCatalogueRouting','TestTradeListingDetailMessages']:
  assert name in row
 run('trace-freshness',['run','./scripts/traceability','-head','29a2a271','-check','-o','docs/TRACEABILITY.md'],600)
 own=files+['internal/web/templates/propose.html','internal/web/messages/en.json','docs/dev/MESSAGES.md','docs/TRACEABILITY.md']
 git('add','--',*own)
 before['source']=source();before['git_index']=digest(wt/'.git/index')
 (root/'before-private.json').write_text(json.dumps(before,sort_keys=True));os.chmod(root/'before-private.json',0o600)
 final_tree=git('write-tree').decode().strip()
 (root/'source-tree.txt').write_text(final_tree+'\n')
 cases=[]
 for package,pattern,required in [
  ('web','^Test(TradeArchivedListingCorrectionHTTP|TradeInvalidListingCorrectionHTTP|TradeListingDetailCatalogueRouting|TradeProposalTemplates|SelfErasurePasswordDetailCatalogueRoutingHTTP)$', {'TestTradeArchivedListingCorrectionHTTP','TestTradeInvalidListingCorrectionHTTP','TestTradeListingDetailCatalogueRouting','TestTradeProposalTemplates','TestSelfErasurePasswordDetailCatalogueRoutingHTTP'}),
  ('messages','.',{'TestTradeListingDetailMessages'})]:
  for mode in ['normal','race']:
   binary=root/'bin'/f'{package}.{mode}.test'
   flags=['-race'] if mode=='race' else []
   run(package+'-'+mode+'-compile',['test','-c',*flags,'-buildvcs=true','-o',str(binary),'./internal/web'+('/messages' if package=='messages' else '')],600)
   info=run(package+'-'+mode+'-buildinfo',['version','-m',str(binary)],30)
   assert 'go1.26.12' in info and 'vcs.revision=29a2a2714bf426e642245fa445b905baaa4a36a9' in info and 'vcs.modified=true' in info
   if mode=='race':assert '-race=true' in info
   (root/(package+'-'+mode+'-buildinfo.txt')).write_text(info)
   name=package+'-'+mode+'-test'
   output=run(name,['tool','test2json','-t','-p','github.com/djshellshoxxx/circula/internal/web'+('/messages' if package=='messages' else ''),str(binary),'-test.v=test2json','-test.run='+pattern,'-test.count=1','-test.timeout=120s'],180)
   rows=[json.loads(line) for line in output.splitlines() if line.strip()]
   passed=[x['Test'] for x in rows if x.get('Action')=='pass' and 'Test' in x]
   assert len(passed)==len(set(passed)) and required <= set(passed)
   if package=='web': assert set(passed)==required|{'TestTradeInvalidListingCorrectionHTTP/'+kind for kind in ['malformed','missing','paused','wrong_owner','wrong_direction']}
   assert not any(x.get('Action') in ['fail','skip'] for x in rows)
   assert 'WARNING: DATA RACE' not in output and not (root/'raw'/(name+'.stderr')).read_bytes()
   cases.append({'package':package,'mode':mode,'passed':passed,'failures':0,'skips':0,'binary_sha256':digest(binary)})
 for package in ['web','messages']:
  assert set(next(c['passed'] for c in cases if c['package']==package and c['mode']=='normal'))==set(next(c['passed'] for c in cases if c['package']==package and c['mode']=='race'))
 run('web-vet',['vet','./internal/web','./internal/web/messages'],600)
 fmt=run('format-check',['-l',*files],30,exe=ready/'sdk/go/bin/gofmt');assert not fmt.strip()
 (root/'test-results.json').write_text(json.dumps({'cases':cases,'limits':'Selected web HTTP/template/routing tests plus full messages package, normal/race only; not full20/newcombination project/runtime/browser/nativeplatform/formal or publishedhead acceptance.'},indent=2)+'\n')
finally:
 after={'source':source(),'sdk':manifest(ready/'sdk/go'),'modules':manifest(ready/'modules'),'old':old_guard(),
 'git_head':git('rev-parse','HEAD').decode().strip(),'git_index':digest(wt/'.git/index'),
 'seed_head':subprocess.check_output(['git','-C',str(ready/'checkout'),'rev-parse','HEAD'],env=dict(os.environ,GIT_OPTIONAL_LOCKS='0'),text=True).strip()}
 (root/'after-private.json').write_text(json.dumps(after,sort_keys=True));os.chmod(root/'after-private.json',0o600)
 guards={k:before[k]==after[k] for k in before}
 (root/'guards.json').write_text(json.dumps({'equal':guards,'source_files':len(before['source']),'sdk_files':len(before['sdk']),'module_files':len(before['modules'])},indent=2)+'\n')
 assert all(guards.values())
(root/'result.json').write_text(json.dumps({'source_tree':final_tree,'commands':len(receipts),'pass':True},indent=2)+'\n')
