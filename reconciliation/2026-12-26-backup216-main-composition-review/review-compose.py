#!/usr/bin/env python3
"""Read-only leaf metadata reproduction. Writes only review-results.json."""
import collections, hashlib, json, pathlib
ROOT=pathlib.Path(__file__).resolve().parent

def read(name): return json.loads((ROOT/name).read_text())
def leafmap(doc):
    entries=doc['tree']
    assert doc['truncated'] is False
    assert len({e['path'] for e in entries})==len(entries)
    return {e['path']:{k:e[k] for k in ('mode','type','sha')} for e in entries if e['type']!='tree'}
def collisions(paths):
    paths=set(paths)
    return sorted((p,p[:i]) for p in paths for i,c in enumerate(p) if c=='/' and p[:i] in paths)
def treehash(leaves):
    trie={}
    for p,v in leaves.items():
        n=trie
        for part in p.split('/')[:-1]: n=n.setdefault(part,{})
        assert p.split('/')[-1] not in n
        n[p.split('/')[-1]]=v
    nodes={}
    def build(n,prefix=''):
        entries=[]
        for name,v in n.items():
            if 'mode' in v: mode=v['mode'].lstrip('0'); sha=v['sha']; isdir=False
            else: mode='40000'; sha=build(v,prefix+name+'/'); isdir=True
            entries.append((name+('/' if isdir else ''), mode.encode()+b' '+name.encode()+b'\0'+bytes.fromhex(sha)))
        body=b''.join(x[1] for x in sorted(entries))
        sha=hashlib.sha1(b'tree '+str(len(body)).encode()+b'\0'+body).hexdigest()
        nodes[prefix.rstrip('/')]=sha
        return sha
    return build(trie),nodes

def delta(a,b):return sorted(p for p in set(a)|set(b) if a.get(p)!=b.get(p))
def counts(a,b,paths):
    return dict(collections.Counter('added' if p not in a else 'deleted' if p not in b else 'modified' for p in paths))
base_doc,main_doc=read('base-tree.json'),read('main-tree.json')
base,main=leafmap(base_doc),leafmap(main_doc)
candidate=read('candidate-tree.json')
raw=(ROOT/'candidate-ls-tree.raw').read_bytes(); assert raw.endswith(b'\0')
native={}
for item in raw[:-1].split(b'\0'):
    meta,path=item.split(b'\t',1); mode,kind,sha=meta.decode().split(' '); path=path.decode()
    assert path not in native
    native[path]={'mode':mode,'type':kind,'sha':sha}
assert native==candidate
compare=read('compare.json')
assert compare['base_commit']['sha']=='92e00eb4d805d62d62c84956b86c43b3b71a4350'
assert compare['merge_base_commit']['sha']=='fa291037c5cbb1d76d8f19ba80466a812760d45c'
assert compare['commits'][-1]['sha']=='6e7c999b7c02ff4f3f85256b68235c8f923a921f'
expected={'base':compare['merge_base_commit']['commit']['tree']['sha'],'main':compare['base_commit']['commit']['tree']['sha'],'candidate':'801bffd8d25ba35a7e30454c21bdae743f8e6476'}
results={'method':'Python standard library; exact (mode,type,sha) leaf identities; Git tree object Merkle reconstruction, not content/runtime qualification','inputs':{},'maps':{}}
for name,leaves,doc in [('base',base,base_doc),('main',main,main_doc),('candidate',candidate,None)]:
    assert not collisions(leaves)
    tree,nodes=treehash(leaves); assert tree==expected[name], (name,tree,expected[name])
    if doc:
        trees={e['path']:e['sha'] for e in doc['tree'] if e['type']=='tree'}
        assert trees=={p:s for p,s in nodes.items() if p}
    results['maps'][name]={'leaves':len(leaves),'tree_nodes':len(nodes)-1,'reconstructed_root_tree':tree,'types':dict(collections.Counter(v['type'] for v in leaves.values())),'modes':dict(collections.Counter(v['mode'] for v in leaves.values())),'path_prefix_collisions':0}
for n in ['base-tree.json','main-tree.json','candidate-tree.json','candidate-ls-tree.raw','compare.json','path-matrix.json']:
    data=(ROOT/n).read_bytes();results['inputs'][n]={'bytes':len(data),'sha256':hashlib.sha256(data).hexdigest()}
cb,mb=delta(base,candidate),delta(base,main)
shared=sorted(set(cb)&set(mb)); assert shared==['docs/TRACEABILITY.md']
matrix=[{'path':p,'base':base.get(p),'main':main.get(p),'candidate':candidate.get(p),'main_changed':main.get(p)!=base.get(p)} for p in cb]
assert matrix==read('path-matrix.json')
assert len(cb)==34 and len([p for p in cb if main.get(p)==base.get(p)])==33
results['changes']={'candidate_vs_base':{'paths':cb,**counts(base,candidate,cb)},'main_vs_base':{'paths':mb,**counts(base,main,mb)},'candidate_vs_main':{'paths':delta(main,candidate),**counts(main,candidate,delta(main,candidate))},'shared_changed_paths':shared,'candidate_only_change_paths':sorted(set(cb)-set(mb)),'main_only_change_paths':sorted(set(mb)-set(cb)),'union_leaf_paths':len(set(base)|set(main)|set(candidate)),'union_prefix_collisions':collisions(set(base)|set(main)|set(candidate)),'candidate_native_raw_matches_json':True,'path_matrix_matches_independent_reconstruction':True}
assert not results['changes']['union_prefix_collisions']
# Candidate-only changes transplant by exact metadata identity; shared TRACE deliberately unresolved.
composition=dict(main)
for p in set(cb)-set(shared):
    if p in candidate: composition[p]=candidate[p]
    else: composition.pop(p,None)
assert not collisions(composition)
preserve=sorted(p for p in mb if p not in shared)
assert all(composition.get(p)==main.get(p) for p in preserve)
assert all(composition.get(p)==main.get(p) for p in set(main)|set(composition) if p not in cb)
assert all(composition.get(p)==candidate.get(p) for p in set(cb)-set(shared))
results['preservation']={'unresolved_paths':shared,'nonshared_main_changed_leaves_preserved':len(preserve),'all_main_leaves_outside_candidate_delta_preserved':len(set(main)-set(cb)),'candidate_only_delta_exact_identities_transplantable':len(set(cb)-set(shared)),'partial_composition_leaves_with_main_TRACE_left_in_place':len(composition),'partial_only_not_product_tree_or_qualification':True}
(ROOT/'review-results.json').write_text(json.dumps(results,indent=2)+'\n')
print(json.dumps({'maps':results['maps'],'change_counts':{k:{kk:vv for kk,vv in v.items() if kk!='paths'} for k,v in results['changes'].items() if isinstance(v,dict)},'preservation':results['preservation']},indent=2))
