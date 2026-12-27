"""Cached original-source native Git metadata review; no Git/Go child execution."""
import hashlib,json,sys
from pathlib import Path
R=Path(__file__).resolve().parent;P=R/'profile';L=R.parent/'circula-backup216-unknown-links-linux-20261226';W=R.parent/'circula-backup216-unknown-links-windows-20261226/profile';checks=[];attempts=[];RUN=Path(__file__).stem
sha=lambda p:hashlib.sha256(p.read_bytes()).hexdigest();read=lambda p:json.loads(p.read_text())
def ck(ok,label):
 if not ok:raise AssertionError(label)
 checks.append(label)
def audit(event,args):
 if event in {'subprocess.Popen','os.system','os.fork','os.forkpty','os.posix_spawn','os.posix_spawnp','pty.spawn'} or event.startswith(('os.exec','os.spawn')):
  attempts.append(event);raise AssertionError('composition review forbids children')
sys.addaudithook(audit)
def fp(p):return {'path':str(p),'bytes':p.stat().st_size,'sha256':sha(p)}
proofpath=L/'root-composition-proof.json';ck(proofpath.stat().st_size==21509 and sha(proofpath)=='190a736faaf6cfc03468d1a1e790f9a12f15a4d87f93d2ed2fc8bbb9c4f03216','cached original root proof immutable exact21509B190a')
proof=read(proofpath);spec=read(P/'candidate.json');ck((proof['source'],proof['baseline_tree'],proof['candidate'],proof['paths'],proof['payloads'],proof['modified'],proof['added'],proof['original_preimages'])==('6e7c999b7c02ff4f3f85256b68235c8f923a921f','5ab754376332c0ca38c0925766450594730c73a0','801bffd8d25ba35a7e30454c21bdae743f8e6476',[2703,2714],22,11,11,11),'full original-source composition scope exact')
ck(len(proof['commands'])==59,'59 cached metadata commands')
raw=[]
for i,c in enumerate(proof['commands']):
 ck(c['exit']==0,'cached metadata command exit0 '+str(i))
 for stream in ['stdout','stderr']:
  p=L/('composition-%02d.%s'%(i,stream));ck(sha(p)==c[stream+'_sha256'],'cached complete root RAW exact '+p.name);raw.append(fp(p))
def leaf(p):return dict(line.split('\t',1)[::-1] for line in p.read_text().splitlines())
def blob(p):b=p.read_bytes();return hashlib.sha1(b'blob '+str(len(b)).encode()+b'\0'+b).hexdigest()
ls=[i for i,c in enumerate(proof['commands']) if c['argv'][:2]==['ls-tree','-r']];ck(len(ls)==2,'one full baseline one full candidate cached leaf map')
base=leaf(L/('composition-%02d.stdout'%ls[0]));cand=leaf(L/('composition-%02d.stdout'%ls[1]));ck(len(base)==2703 and len(cand)==2714,'full leaf counts2703to2714')
expected=base.copy();mapping={n:n for n in spec['modified']}|spec['added']
for name,dest in mapping.items():
 ck((P/name).read_bytes()==(L/'profile'/name).read_bytes()==(W/name).read_bytes(),'all-platform frozen Go bytes exact '+name)
 ck(sha(P/name)==spec['payloads'][name],'new macOS manifest payload pin '+name)
 expected['cmd/circula/'+dest]='100644 blob '+blob(P/name)
ck(expected==cand,'all2714 candidate leaf entries exact originalbaseline plus22payloads')
for name in spec['modified']:
 p=P/'preimages'/name;ck(p.read_bytes()==(L/'profile/preimages'/name).read_bytes()==(W/'preimages'/name).read_bytes(),'all-platform original preimage bytes exact '+name);ck(base['cmd/circula/'+name]=='100644 blob '+blob(p),'preimage matches full original baseline tree '+name)
wt=[i for i,c in enumerate(proof['commands']) if c['argv']==['write-tree','--missing-ok']];ck(len(wt)==1 and (L/('composition-%02d.stdout'%wt[0])).read_text().strip()==spec['candidate_tree'],'cached sparse native write-tree --missing-ok exact801b; absent blobs not asserted')
ck(not attempts,'zero children in metadata review')
report={'decision':'APPROVED_CACHED_SOURCE_METADATA_COMPOSITION','reviewer':'/root/current_macos_review','formal_acceptance':False,'native_executed':False,'candidate_tree':spec['candidate_tree'],'cached_proof':fp(proofpath),'new_candidate_manifest':fp(P/'candidate.json'),'commands':59,'raw_streams':118,'raw':raw,'check_count':len(checks),'checks':checks,'real_child_attempts':attempts,'limits':['Cached original Linux root native Git metadata/RAW reviewed offline; not fresh checkout/native Go or actual macOS qualification.','Sparse object-store metadata proves source leaf mapping, not absent blob bytes/full source checkout. Original preimage and22 local payload bytes are directly reviewed.','No old frozen proof/source/profile files edited or rerun. New native macOS job must independently prove actual source tree. Agent review is not formal acceptance.']}
(R/(RUN+'.json')).write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({'decision':report['decision'],'checks':len(checks),'report':fp(R/(RUN+'.json'))}))
