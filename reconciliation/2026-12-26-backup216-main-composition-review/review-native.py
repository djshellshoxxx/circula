#!/usr/bin/env python3
"""Read-only Git metadata and one text merge; writes only review-* outputs."""
import collections,hashlib,json,os,pathlib,runpy,subprocess
ROOT=pathlib.Path(__file__).resolve().parent
scope=runpy.run_path(str(ROOT/'review-compose.py'))
base,main,candidate=scope['base'],scope['main'],scope['candidate']
store='/workspace/scratch/7b1543290b2c/circula-currentmain-preservation-20261225/native-objects.git'
env=dict(os.environ,GIT_NO_LAZY_FETCH='1',GIT_OPTIONAL_LOCKS='0',GIT_TERMINAL_PROMPT='0')
report={'commands':[],'native_tree_presence':{}}
def run(label,argv,data=None,cwd=ROOT):
    r=subprocess.run(argv,input=data,stdout=subprocess.PIPE,stderr=subprocess.PIPE,env=env,cwd=cwd,timeout=30)
    for stream in ['stdout','stderr']:(ROOT/('review-'+label+'.'+stream+'.raw')).write_bytes(getattr(r,stream))
    report['commands'].append({'label':label,'argv':argv,'exit':r.returncode,'stdout_bytes':len(r.stdout),'stdout_sha256':hashlib.sha256(r.stdout).hexdigest(),'stderr_bytes':len(r.stderr),'stderr_sha256':hashlib.sha256(r.stderr).hexdigest()})
    return r

def parse(raw):
    assert raw.endswith(b'\0');result={}
    for item in raw[:-1].split(b'\0'):
        meta,path=item.split(b'\t',1);mode,kind,sha=meta.decode().split();path=path.decode();assert path not in result
        result[path]={'mode':mode,'type':kind,'sha':sha}
    return result

for name,m in [('base',base),('main',main),('candidate',candidate)]:
    tree=scope['expected'][name]
    r=run('native-'+name,['git','--git-dir='+store,'ls-tree','-rz',tree])
    if r.returncode:
        assert name in ('base','main') and r.returncode==128 and r.stderr==b'fatal: not a tree object\n' and not r.stdout
        report['native_tree_presence'][name]={'tree':tree,'present':False,'limit':'Not imported: API leafmap Merkle reconstruction verified separately'}
    else:
        assert not r.stderr and parse(r.stdout)==m
        report['native_tree_presence'][name]={'tree':tree,'present':True,'exact_map_match':True}
        if name=='candidate':assert r.stdout==(ROOT/'candidate-ls-tree.raw').read_bytes()

composition=scope['composition'];tree,nodes=scope['treehash'](composition)
assert tree=='479486432b510561974c956a48d0ef79783bdd3a'
u=json.loads((ROOT/'union-proof.json').read_text());assert u['union_metadata_tree']==tree and u['union_leaves']==len(composition)
r=run('native-partial-union',['git','--git-dir='+store,'ls-tree','-rz',tree]);assert r.returncode==0 and not r.stderr and parse(r.stdout)==composition
report['partial_union']={'tree':tree,'leaves':len(composition),'main_TRACE_left_unregenerated':True,'product_or_qualification':False}
# Sparse coverage is measured, without a lazy fetch or an attempt to complete this store.
objects=sorted(set(v['sha'] for m in (base,main,candidate) for v in m.values()))
r=run('sparse-objects',['git','--git-dir='+store,'cat-file','--batch-check'],''.join(s+'\n' for s in objects).encode());assert r.returncode==0 and not r.stderr
lines=r.stdout.decode().splitlines();assert len(lines)==len(objects)
stats=collections.Counter()
for sha,line in zip(objects,lines):
    parts=line.split();assert parts[0]==sha
    if parts[1]=='missing':assert len(parts)==2;stats['missing']+=1
    else:assert parts[1]=='blob' and len(parts)==3 and int(parts[2])>=0;stats['present_blob']+=1
report['sparse_blob_coverage']={'distinct_union_blob_ids':len(objects),**stats,'all_unchanged_content_present':stats['missing']==0,'no_lazy_fetch':True}

trace={}
for name,m in [('base',base),('main',main),('candidate',candidate)]:
    data=(ROOT/(name+'-TRACEABILITY.md')).read_bytes()
    sha=hashlib.sha1(b'blob '+str(len(data)).encode()+b'\0'+data).hexdigest()
    assert sha==m['docs/TRACEABILITY.md']['sha']
    trace[name]={'bytes':len(data),'git_blob':sha,'sha256':hashlib.sha256(data).hexdigest()}
# Preserve the exact saved command's relative path labels to compare its stdout bytes.
t=json.loads((ROOT/'trace-merge.json').read_text())
r=run('trace-merge',t['command'],cwd=ROOT.parent)
assert r.returncode==1 and not r.stderr and r.stdout==(ROOT/'trace-merge.stdout.raw').read_bytes()
lines=r.stdout.decode().splitlines();starts=[i for i,s in enumerate(lines) if s.startswith('<<<<<<< ')];assert len(starts)==1
start=starts[0];end=next(i for i in range(start+1,len(lines)) if lines[i].startswith('>>>>>>> '))
region=lines[start:end+1];assert len(region)==7
assert [x for x in region if x.startswith('Input: git HEAD ')]==[(ROOT/(n+'-TRACEABILITY.md')).read_text().splitlines()[4] for n in ('main','base','candidate')]
report['trace']={'inputs':trace,'same_saved_merge_stdout':True,'exit':r.returncode,'conflict_regions':len(starts),'conflict_content_lines':3,'only_conflicted_content':'generated Input: git HEAD line','requires_owner_regeneration_on_complete_intended_combination':True}

origin=pathlib.Path('/workspace/scratch/7b1543290b2c/circula-backup216-unknown-links-linux-20261226')
p=origin/'composition-proof.json';d=json.loads(p.read_text())
assert d['source']=='6e7c999b7c02ff4f3f85256b68235c8f923a921f' and d['candidate']==scope['expected']['candidate'] and len(d['commands'])==59
for i,c in enumerate(d['commands']):
    assert c['exit']==0
    for stream in ['stdout','stderr']:
        data=(origin/('composition-'+str(i).zfill(2)+'.'+stream)).read_bytes()
        assert hashlib.sha256(data).hexdigest()==c[stream+'_sha256']
report['cached_origin_witness']={'path':str(p),'sha256':hashlib.sha256(p.read_bytes()).hexdigest(),'commands_with_all_saved_no_suffix_stream_hashes_rechecked':59,'source':d['source'],'baseline_tree':d['baseline_tree'],'candidate_tree':d['candidate'],'baseline_candidate_paths':d['paths'],'payloads':d['payloads'],'modified':d['modified'],'added':d['added'],'original_preimages':d['original_preimages'],'reexecuted_historical_commands':False,'original_commit_ancestry_or_full_checkout_established':False}
current_raw=json.loads((origin/'original-composition-raw-current-manifest.json').read_text())
for stream in current_raw['streams']:
    data=(origin/stream['path']).read_bytes();assert len(data)==stream['bytes'] and hashlib.sha256(data).hexdigest()==stream['sha256']
report['cached_origin_witness']['separate_current_RAW_inventory_rechecked_streams']=len(current_raw['streams'])
report['cached_origin_witness']['RAW_inventory_status']=current_raw['status']
report['cached_origin_witness']['same_index_dot_raw_streams_are_not_original_command_mapping']=True
report['limits']=['Sparse metadata and text merge source assessment only','No Go, Node, SDK, browser, profile, runtime, full combination CI, formal or protection execution','No product/ref/PR changes, source adoption, owner transfer, full checkout, or original commit ancestry claim']
(ROOT/'review-native-results.json').write_text(json.dumps(report,indent=2)+'\n')
print(json.dumps({k:v for k,v in report.items() if k!='commands'},indent=2))
