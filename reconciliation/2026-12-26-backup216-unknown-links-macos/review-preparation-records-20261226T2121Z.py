"""Offline preservation and private Git fixture receipt review; no subprocesses."""
import hashlib,json,sys
from pathlib import Path
R=Path(__file__).resolve().parent;P=R/'profile';checks=[];attempts=[]
sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest();read=lambda p:json.loads(p.read_text())
def ck(ok,label):
 if not ok:raise AssertionError(label)
 checks.append(label)
def fp(p):return {'path':str(p),'bytes':p.stat().st_size,'sha256':sha(p)}
def audit(event,args):
 if event in {'subprocess.Popen','os.system','os.fork','os.forkpty','os.posix_spawn','os.posix_spawnp','pty.spawn'} or event.startswith(('os.exec','os.spawn')):
  attempts.append(event);raise AssertionError('review forbids child creation')
sys.addaudithook(audit)
for n in ['001','002','003']:
 d=P/'preparation-runs'/n;g=read(d/'guarded-mocks.json')
 ck(g['methods']==37 and not g['errors'] and not g['skipped'] and not g['real_process_attempts'] and not g['native_or_Go_executed'],'guarded preparation nochild37 methods '+n)
 ck(g['failures']==(1 if n=='001' else 0) and g['status']==('FAIL' if n=='001' else 'PASS_GUARDED_STDLIB_MOCKS'),'preserved original preparation classification '+n)
 for name,v in g['raw'].items():p=d/name;ck(p.stat().st_size==v['bytes'] and sha(p)==v['sha256'],'original preparation RAW intact '+n+'/'+name)
 ck((d/'qualify.py').is_file() and (d/'run_guarded_mocks.py').is_file() and len(list((d/'preimages').glob('*.go')))==11,'full scripts/source/preimages snapshot preserved '+n)
failed=(P/'preparation-runs/001/writer-unittest.stderr.raw').read_text();ck('test_memory_sample_timeout_preserves_observation' in failed and 'native macOS Intel capacity required' in failed and '"vm_stat" does not match' in failed,'initial failure exact synthetic fixture host mismatch; not native evidence')
old=(P/'preparation-runs/001/test_controller.py').read_text();fixed=(P/'preparation-runs/002/test_controller.py').read_text();ck("mock.patch.object(m.sys, 'platform', 'linux')" in old and "mock.patch.object(m.sys, 'platform', 'darwin')" in fixed,'test fixture host correction preserved in distinct source snapshots')
d=P/'private-git-runs/001';g=read(d/'private-git-fixture.json');ck(g['status']=='PASS_PRIVATE_GIT_FIXTURE' and g['methods']==1 and g['failures']==g['errors']==g['skips']==0,'one original private Git fixture pass')
rc=read(d/'git-fixture-evidence/receipts.json');ck(len(rc)==len(g['actual_git_children'])==7,'seven ordinary recorded local Git commands')
for i,c in enumerate(rc):
 ck(c['argv']==g['actual_git_children'][i]['argv'] and c['argv'][:3]==['git','-c','core.autocrlf=false'] and c['exit']==0,'ordinary local Git command bound '+str(i))
 ck(not any('hook' in x or 'signing' in x or x in ['--no-verify','--no-gpg-sign'] for x in c['argv']),'no hook/signing bypass command '+str(i))
 for stream in ['stdout','stderr']:
  p=d/'git-fixture-evidence'/('%02d.%s.raw'%(i,stream));ck(p.stat().st_size==c[stream+'_bytes'] and sha(p)==c[stream+'_sha256'],'full original privateGit RAW '+p.name)
 ck(c['stderr_bytes']==0,'privateGit stderr empty '+str(i))
for name,v in g['raw'].items():p=d/name;ck(p.stat().st_size==v['bytes'] and sha(p)==v['sha256'],'privateGit test RAW intact '+name)
scope=read(d/'git-fixture-evidence/scope.json');ck(scope['actual_status_matches_synthetic_current_bytes'] and not scope['controller_runtime_called'] and scope['controller_calls'][-1]==['write-tree'],'fixture stops before actual pinned tree gate with no controller runtime')
status=(d/'git-fixture-evidence/04.stdout.raw').read_text();ck(sha(d/'git-fixture-evidence/04.stdout.raw')==scope['synthetic_current_status_sha256'] and len(status.splitlines())==22 and sum(x.startswith(' M ') for x in status.splitlines())==11 and sum(x.startswith('?? ') for x in status.splitlines())==11,'synthetic nativeGit interleaved22 inventory exact')
staged=(d/'git-fixture-evidence/06.stdout.raw').read_text().splitlines();ck(len(staged)==22 and sum(x.startswith('M\t') for x in staged)==11 and sum(x.startswith('A\t') for x in staged)==11,'private staged22 inventory eleven modified eleven added')
wc=read(P/'writer-checks.json');ck(wc['mock_run']=='preparation-runs/003' and wc['stdlib_guarded_mock_methods']==37 and wc['private_git_children']==7 and not wc['Go_or_native_execution'],'writer latest record claims scope accurately')
for name,v in wc['files'].items():p=P/name;ck(p.stat().st_size==v['bytes'] and sha(p)==v['sha256'],'writer frozen top-level file hash '+name)
report={'decision':'APPROVED_PRESERVED_PREPARATION_AND_PRIVATE_GIT_RECORDS','reviewer':'/root/current_macos_review','check_count':len(checks),'checks':checks,'actual_reviewer_children':attempts,'reviewer_native_executed':False,'formal_acceptance':False,'worker_finished':False,'writer_mock_runs':{'001':'FAIL one test-fixture host mismatch; zero children','002':'PASS37zerochild','003':'PASS37zerochild'},'writer_private_fixture':{'methods':1,'git_commands':7,'RAW_streams':14,'actual_source_tree_proven':False,'Go_SDK_or_product_executed':False},'own_script':fp(Path(__file__)),'files':{str(p.relative_to(P)):fp(p) for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts and any(x in p.parts for x in ['preparation-runs','private-git-runs','source-check-runs'])},'limits':['Records reviewed offline; cached private fixture is synthetic eleven-file baseline, stops before actual801b tree. No new Git/Go/native probes run.','All first-failed/successful raw/script snapshots preserved; no artifact reconstruction or alias overwrite. Agent review not formal acceptance.']}
p=R/(Path(__file__).stem+'.json');p.write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({'decision':report['decision'],'checks':len(checks),'report':fp(p)}))
