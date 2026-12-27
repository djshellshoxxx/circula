"""Passive cumulative checkpoint consistency checks. No Git, Go, SDK, network or controller actions."""
from pathlib import Path
import hashlib, json, re
P = Path(__file__).resolve().parent

def load(n): return json.loads((P/n).read_text())
def pin(n):
    b=(P/n).read_bytes()
    return {'bytes':len(b),'sha256':hashlib.sha256(b).hexdigest()}
def obj(kind, b): return hashlib.sha1(kind.encode()+b' '+str(len(b)).encode()+b'\0'+b).hexdigest()
def tree_hash(entries):
    root={}
    for path,(mode,oid) in entries.items():
        parts=path.split('/'); cur=root
        for part in parts[:-1]: cur=cur.setdefault(part,{})
        assert parts[-1] not in cur
        cur[parts[-1]]=(mode,oid)
    def walk(d):
        body=b''
        for name,node in sorted(d.items(),key=lambda kv:(kv[0]+('/' if isinstance(kv[1],dict) else '')).encode()):
            mode,oid=('40000',walk(node)) if isinstance(node,dict) else node
            body+=mode.encode()+b' '+name.encode()+b'\0'+bytes.fromhex(oid)
        return obj('tree',body)
    return walk(root)
def saved_tree(n):
    out={}
    for entry in (P/n).read_bytes().split(b'\0'):
        if not entry: continue
        left,path=entry.split(b'\t',1);mode,kind,oid=left.decode().split()
        assert path.decode() not in out
        out[path.decode()]=(mode,oid)
    return out

def passive_patch_replay():
    lines=(P/'supplement.patch').read_text().splitlines(keepends=True)
    sections=[]; i=0
    while i<len(lines):
        assert lines[i].startswith('--- ')
        old=lines[i][4:].strip(); new=lines[i+1][4:].strip(); assert lines[i+1].startswith('+++ ')
        i+=2; hunks=[]
        while i<len(lines) and not lines[i].startswith('--- '):
            match=re.fullmatch(r'@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@.*\n',lines[i]);assert match
            start=int(match[1]);oldcount=int(match[2] or 1);newcount=int(match[4] or 1);i+=1;h=[]
            while i<len(lines) and not lines[i].startswith(('@@ ','--- ')):
                assert lines[i][0] in ' +-';h.append(lines[i]);i+=1
            assert sum(x[0] in ' -' for x in h)==oldcount
            assert sum(x[0] in ' +' for x in h)==newcount
            hunks.append((start,h))
        sections.append((old,new,hunks))
    result={}
    for old,new,hunks in sections:
        name=new.removeprefix('b/');pre=[] if old=='/dev/null' else (P/'preimages'/Path(name).name).read_text().splitlines(keepends=True)
        out=[];pos=0
        for start,h in hunks:
            anchor=max(0,start-1);assert anchor>=pos
            out+=pre[pos:anchor];pos=anchor
            for line in h:
                if line[0] in ' -':assert pos<len(pre) and pre[pos]==line[1:];pos+=1
                if line[0] in ' +':out.append(line[1:])
        out+=pre[pos:];body=''.join(out).encode();assert body==(P/Path(name).name).read_bytes()
        result[name]={'bytes':len(body),'sha256':hashlib.sha256(body).hexdigest(),'git_blob':obj('blob',body)}
    assert len(result)==5
    return result

checks={}
before=saved_tree('tree-12.stdout');after=saved_tree('tree-13.stdout')
assert len(before)==2707 and len(after)==2710
assert tree_hash(before)=='3ca60340cae46d5f64b56d809b5afcd09981a906'
assert tree_hash(after)=='942eb30bec25c5a236aaeb8d6af31b91702f837a'
changed={x for x in before.keys()|after.keys() if before.get(x)!=after.get(x)}
replay=passive_patch_replay();assert set(replay)==changed
for n,v in replay.items():assert after[n]==('100644',v['git_blob'])
assert sum(x in before for x in changed)==2 and sum(x not in before for x in changed)==3
checks['patch_and_tree']={'prior_tree':tree_hash(before),'candidate_tree':tree_hash(after),'prior_paths':len(before),'candidate_paths':len(after),'exact_delta':replay,'patch':pin('supplement.patch'),'method':'Strict in-memory unified patch replay against two saved preimages; reconstructed Git trees from all saved leaf metadata, without Git or checkout mutation. Added paths already exist in candidate, so applying this addition patch again is inappropriate.'}
assert pin('supplement.patch')=={'bytes':5273,'sha256':'91023a9d341b8c89f324e056b006974eec9939f6d97af3aeda6f4ec0284c3c0a'}
# Host manifests are metadata observations; this does not locally rehash missing source/SDK bodies.
base=load('linux-v2-native/baseline-before-manifest.json'); linux=load('linux-v2-native/candidate-final-manifest.json');mac=load('macos-native/candidate-final-manifest.json')
assert len(base)==2703 and len(linux)==len(mac)==2710 and linux==mac
assert tree_hash({n:(v['git_mode'],v['git_blob']) for n,v in base.items()})=='5ab754376332c0ca38c0925766450594730c73a0'
assert tree_hash({n:(v['git_mode'],v['git_blob']) for n,v in linux.items()})==tree_hash(after)
wbase=load('native/baseline-manifest.json');wcandidate=load('native/candidate-final-manifest.json')
assert wbase=={n:v['sha256'] for n,v in base.items()}
assert wcandidate=={n:v['sha256'] for n,v in linux.items()}
delta={n for n in base.keys()|linux.keys() if base.get(n)!=linux.get(n)}
assert len(delta)==17 and len(base.keys()-linux.keys())==0 and len(linux.keys()-base.keys())==7
checks['cross_platform_metadata']={'baseline':2703,'candidate':2710,'payload_paths':17,'modified_originals':10,'added_paths':7,'all_baseline_and_candidate_SHA_maps_same':True,'Unix_all_leaf_metadata_same':True,'bounds':'Host manifests and archived payload bodies only; not local full unarchived source/allSDK body rehash or continuous monitoring.'}
w=load('evidence.json');wr=load('review-native.json');l=load('linux-v2-evidence.json');lr=load('review-linux-v2-native.json');lc=load('review-linux-v2-native-closure.json');cp=load('review-linux-v2-native-compact.json');m=load('macos-evidence.json');mr=load('root-macos-artifact-checks.json')
assert (w['run'],w['job'],w['artifact'])==(52029321775,160871685949,17943279831)
assert w['PASS_roots']+w['PASS_subtests']==w['PASS_test_sub_identities']==64
assert w['terminal_events']==64+w['package_PASS']+len(w['original_SKIP'])==66
assert w['receipts']==w['commands_exit0']+w['native_helpers']==33 and w['complete_RAW_files']==66 and w['complete_RAW_bytes']==487222
assert w['stderr'][0]['bytes']==2160 and len(w['stderr'][0]['text'].splitlines())==17
assert wr['native_accepted'] and not wr['formal_approval'] and wr['findings']==[]
for e,expected in [(l,(52032341584,160881565656,17944532694,2155916)),(m,(52033321006,160884741688,17945772629,2122559))]:
    assert (e['run'],e['job'],e['artifact'],e['complete_RAW_bytes'])==expected
    assert e['receipts']==e['product_commands_exit0']+e['native_helpers']==82 and e['complete_RAW_files']==164 and e['stderr_bytes']==0
    for s in e['summaries']:
        assert s['events']==237 and s['roots']==27 and s['subtests']==31 and s['package_PASS']==1 and s['oracle']['terminals']==59
        assert s['oracle']['validated']
    assert not e['formal'] and not e['source_adopted'] and not e['main_merge']
assert lr['findings']==lc['findings']==cp['findings']==[] and lc['finished'] and cp['finished']
for n,v in cp['pins'].items():assert pin(n)==v
assert lc['pins']['linux-v2-evidence.json']==pin('linux-v2-evidence-full.json')
checks['report_consistency']={'Windows':'selected native normal CGO0 accepted,64testsubPASS+package+originalSKIP=66term;Unix build exclusion retained','Linux':'selected native normal/race CGO1 accepted;58same identities+package=59term each; closure then representation-only compaction resolve historical pending/pins','macOS':'runtime/root checks selected normal/race CGO1,58same identities+package each; independent final report checked separately at finalize','native_reexecution':False,'formal':False}
macfinal=load('review-macos-native.json');macdocs=load('review-macos-native-finaldocs.json')
assert macfinal['status']=='ACCEPTED_SELECTED_NATIVE_MACOS_NORMAL_RACE_ONLY' and macfinal['reviewer_finished'] and macfinal['native_accepted'] and not macfinal['formal_approval'] and macfinal['findings']==[]
assert macfinal['final_docs_and_local_closure']==macdocs
for n,v in macdocs['files'].items():assert pin(n)==v
assert pin('review-macos-native-checks.json')==macfinal['checks'] and pin('review-macos-native-finaldocs.json')==macfinal['final_document_review']
assert (macfinal['run_id'],macfinal['job_id'],macfinal['artifact_id'])==(m['run'],m['job'],m['artifact'])
for mode,s in macfinal['modes'].items():
    rootmode=next(v for v in m['summaries'] if v['mode']==mode)
    assert s['events']==rootmode['events']==237 and s['PASS_test_sub_IDs']==58 and s['terminal_events']==59 and s['skip_fail']==0 and s['RAW_sha256']==rootmode['oracle']['RAW_sha256']
assert m['independent_artifact_review']=='ACCEPTED_SELECTED_NATIVE_NORMAL_RACE_ONLY'
checks['report_consistency']['macOS']='Independent final selected native normal/race CGO1 artifact and exact final documentation/local closure accepted; same58 identities+package=59term each,237events0skipfail. Publication/release and any closure-job outcome remain separate.'
state=load('linux-final-state.json')
assert state['status']=='active' and state['owner']==state['integration_owner']=='codex-autonomous-01a2318d-20261201' and state['workers_finished'] is False
scope={x.get('id',x.get('task_id')):x for x in state['tasks']}
assert scope['CORE-backup216-singlelink-linux-native-20261226']['status']=='released'
assert scope['CORE-backup216-singlelink-macos-native-20261226']['status']=='active_native_qualification'
checks['ownership_snapshot']={'global_active':True,'global_workers_finished':False,'source_integration_owner':'codex-autonomous-01a2318d-20261201','Linux_scope':'released','Mac_scope':'active_native_qualification','bounds':'Saved whole state only. Accepted Mac review is not a published release or global completion; root must verify fresh state/head/main/source before publication.'}
c=load('final-census.json');cd=load('final-census-delta.json')
assert len(c['branches'])==264 and len(c['PRs'])==33 and c['coverage']['branch_pages']==[100,100,64,0] and c['coverage']['pr_pages']==[33,0]
assert cd=={'added':[],'removed':[],'changed':['automation/circula-coordinator'],'PRAdded':[],'PRRemoved':[],'PRHeadBaseChanged':[]}
assert c['main']=='92e00eb4d805d62d62c84956b86c43b3b71a4350'
checks['census']={'branches':264,'PRs':33,'delta':cd,'bounds':c['coverage']['semantic'],'coordinator_at_snapshot':next(x['sha'] for x in c['branches'] if x['name']=='automation/circula-coordinator'),'fresh_ref_query':False}
t=load('terminal-census.json');td=load('terminal-census-delta.json')
assert len(t['branches'])==264 and len(t['PRs'])==33 and t['coverage']['branch_pages']==[100,100,64,0] and t['coverage']['pr_pages']==[33,0]
oldbranches={x['name']:x['sha'] for x in c['branches']};newbranches={x['name']:x['sha'] for x in t['branches']}
assert oldbranches.keys()==newbranches.keys() and [n for n in oldbranches if oldbranches[n]!=newbranches[n]]==['automation/circula-coordinator']
assert t['PRs']==c['PRs'] and t['main']==c['main'] and t['observed_coordinator']==newbranches['automation/circula-coordinator']=='af5df545dc93df8d6f3de6e830b776560eb94a7f'
assert td=={'added':[],'removed':[],'changed':['automation/circula-coordinator'],'PRadded':[],'PRremoved':[],'PRheadbasechanged':[]}
assert t['active']==t['queued']=={'total_count':0,'first100':[]}
checks['terminal_census']={'branches':264,'PRs':33,'delta_recomputed':True,'observed_coordinator':t['observed_coordinator'],'active_queued':0,'bounds':t['bounds'],'semantic':t['coverage']['semantic'],'fresh_ref_query_by_this_reviewer':False}
checks['readme_links']={'method':'Read exact immutable GitHub URL strings and corresponding local historical checkpoint README bodies; no live URL/ref query. Historical bounds remain historical.','links':re.findall(r'\]\((https://[^)]+)\)',(P/'README.md').read_text())}
reviewed=['README.md','evidence.json','review-native.json','linux-v2-evidence.json','review-linux-v2-native.json','review-linux-v2-native-closure.json','review-linux-v2-native-compact.json','macos-profile/README.md','macos-evidence.json','root-macos-artifact-checks.json','review-macos-native.json','review-macos-native-checks.json','review-macos-native-finaldocs.json','review-source.json','review-tree.json','tree-proof.json','supplement.patch','tree-12.stdout','tree-13.stdout','final-census.json','final-census-delta.json','terminal-census.json','terminal-census-delta.json','linux-final-state.json']
checks['reviewed_file_pins']={n:pin(n) for n in reviewed}
checks['findings']=[]
print(json.dumps(checks,indent=2))
