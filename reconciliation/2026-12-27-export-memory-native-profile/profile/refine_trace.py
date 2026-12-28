"""Inert final source refinement from independently source-proved TRACE invariance."""
from pathlib import Path
import hashlib,json,shutil
root=Path(__file__).resolve().parent;old=root.parents[1]/'circula-backup216-main-combination-macos-20261227/writer';fresh=root.parent/'reference';proof=root.parent/'feasibility'
for name in ('scan.go','parse.go','legacy-citations.tsv'):
 shutil.copyfile(fresh/name,root/'main-inputs/scripts/traceability'/name)
for name in ('trace-source-proof.json','composition-observations.json','selection-source-proof.json','metadata-source-proof.json','source-excerpts.txt','inputs-manifest.json','feasibility-manifest.json'):
 p=root/'source-proofs'/name;p.parent.mkdir(exist_ok=True);shutil.copyfile(proof/name,p)
shutil.copyfile(old/'generated-TRACEABILITY.md',root/'generated-TRACEABILITY.md')
shutil.copyfile(old.parent/'original-native-capture/original-native/candidate-final-manifest.json',root/'prior-candidate-final-manifest.json')
q=(root/'qualify_macos.py').read_text()
q=q.replace("PRIOR_TREE='711dadb7c09af8cb98a7990173c243b922cebc7c'","PRIOR_TREE='711dadb7c09af8cb98a7990173c243b922cebc7c'\nFINAL_TREE='5ee0e0a3a4e7401863c0a3fbb004b0ded4fa1e84'\nTRACE_SHA256='24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67'\nTRACE_BLOB='b872e5389370c9fd0cea825001d33e776f6e5b35'")
q=q.replace("'cmd/circula/backup_status.go')","'cmd/circula/backup_status.go','scripts/traceability/scan.go','scripts/traceability/parse.go','scripts/traceability/legacy-citations.tsv')")
q=q.replace("'prepare_writer.py')","'prepare_writer.py','refine_trace.py','finalize_prepared.py','generated-TRACEABILITY.md','prior-candidate-final-manifest.json')")
q=q.replace("context={str(p.relative_to(INPUT)) for p in (INPUT/'fixture-context').rglob('*') if p.is_file()}","context={str(p.relative_to(INPUT)) for d in ('fixture-context','source-proofs') for p in (INPUT/d).rglob('*') if p.is_file()}")
q=q.replace("request['final_tree'] is None and request['generated_trace_sha256'] is None and request['final_tree_policy']=='GENERATE_ONCE_FULL_INTENDED_SOURCE_THEN_READONLY_CHECK_BEFORE_COMMIT_AND_COMPILE'","request['final_tree']==FINAL_TREE and request['generated_trace_sha256']==TRACE_SHA256 and request['final_tree_policy']=='SOURCE_PROVED_TRACE_REUSE_ONE_READONLY_FRESHNESS_BEFORE_COMMIT_AND_COMPILE'")
q=q.replace("    return contract\n\n\ndef admission_contract", "    validate_trace_source_proof(main,union)\n    return contract\n\n\ndef admission_contract")
start=q.index('    # New fixture shifts citation lines:');end=q.index("    git('-c','user.name",start)
q=q[:start]+'''    # Fixture-only source proof shows identical deduplicated citation keys; never transfer old711 acceptance.
    generated=(INPUT/'generated-TRACEABILITY.md').read_bytes();require(sha(generated)==TRACE_SHA256 and blob(generated)==TRACE_BLOB,'exact source-proved reused TRACE bytes')
    final=validate_trace_source_proof(main,union)
    (R.SOURCE/TRACE).write_bytes(generated);R.save_bytes('generated/TRACEABILITY.md',generated)
    R.SNAPSHOT['source'][TRACE]={'bytes':len(generated),'sha256':sha(generated),'git_blob':blob(generated),'git_mode':union[TRACE]['mode']}
    post=manifest(final)
    require(post.keys()==pre.keys() and all(post[n]==v for n,v in pre.items() if n!=TRACE),'all2728 nonTRACE entries preserved while setting source-proved TRACE')
    require(set(git('diff','--name-only').splitlines())<={TRACE},'only TRACE unstaged output allowed')
    R.run('go','run','./scripts/traceability','-head',MAIN,'-check','-o',TRACE)
    require((R.SOURCE/TRACE).read_bytes()==generated and manifest(final)==post,'freshness read-only full source')
    git('add','--',TRACE);tree=git('write-tree');require(tree==FINAL_TREE and leafmap(tree)==final,'pinned NEW full final tree')
    R.save('observed-final-tree.json',{'tree':tree,'pretrace_tree':PRETRACE,'leaves':2729,'unchanged_nontrace':2728,'generated_trace_sha256':sha(generated),'generated_trace_blob':blob(generated),'head_argument':MAIN,'generator_write_commands':0,'freshness_commands':1,'before_commit_and_compile':True,'prior_qualification_reused':False,'source_proved_TRACE_bytes_reused':True})
    R.save('derived-final-manifest-before-commit.json',post)
''' +q[end:]
q=q.replace("require(trace==[('go','run','./scripts/traceability','-head',MAIN,'-o',TRACE),('go','run','./scripts/traceability','-head',MAIN,'-check','-o',TRACE)],'exactly one generation and one readonly freshness')","require(trace==[('go','run','./scripts/traceability','-head',MAIN,'-check','-o',TRACE)],'zero generation and one readonly freshness')")
idx=q.index('\ndef source_selection_proof():')
q=q[:idx]+'''
def tree_hash(entries):
    root={}
    for name,e in entries.items():
        node=root
        for part in name.split('/')[:-1]:node=node.setdefault(part,{})
        node[name.split('/')[-1]]=e
    def walk(node):
        records=[]
        for name,e in node.items():
            if 'sha' in e:mode=e['mode'];oid=e['sha'];order=name.encode()
            else:mode='40000';oid=walk(e);order=(name+'/').encode()
            records.append((order,mode.encode()+b' '+name.encode()+b'\\0'+bytes.fromhex(oid)))
        raw=b''.join(r for _,r in sorted(records));return hashlib.sha1(b'tree '+str(len(raw)).encode()+b'\\0'+raw).hexdigest()
    return walk(root)


def validate_trace_source_proof(main,union):
    prior={n:{'mode':e['git_mode'],'type':'blob','sha':e['git_blob']} for n,e in load('prior-candidate-final-manifest.json').items()}
    require(tree_hash(prior)==PRIOR_TREE and len(prior)==2729,'passive prior metadata Merkle commitment')
    expected=dict(prior);expected['internal/api/export_memory_test.go']=dict(prior['internal/api/export_memory_test.go'],sha='40e47a3434f8cac7f29ca89defdaefebd817d190')
    final=dict(union);final[TRACE]=dict(union[TRACE],sha=TRACE_BLOB)
    require(final==expected and tree_hash(main)==MAIN_TREE and tree_hash(union)==PRETRACE and tree_hash(final)==FINAL_TREE,'NEW full intended metadata exact prior711 plus ONLY fixture; preTRACE/final commitments')
    proof=load('source-proofs/trace-source-proof.json')
    require(proof['classification']=='SOURCE_DERIVED_FIXTURE_ONLY_INVARIANCE_NOT_NATIVE_FRESHNESS' and proof['citation_key']==['id','path','sym','test'] and proof['legacy_rows_for_changed_file']==0 and proof['source_keys_deduplicated'] is True and proof['code_citation_line_numbers'] is False,'strict source invariance proof')
    require(proof['already_present_mention_count_same_function']==2 and proof['new_mention_count_same_function']==3 and proof['expected_TRACE_bytes']['git_blob']==TRACE_BLOB and proof['expected_TRACE_bytes']['sha256']==TRACE_SHA256,'duplicate same-function mention and exact TRACE identity')
    for name,binding in proof['generator_bindings'].items():
        raw=(INPUT/'main-inputs'/name).read_bytes()
        require(blob(raw)==binding['git_blob']==prior[name]['sha']==main[name]['sha'] and sha(raw)==binding['sha256'],'generator main/scan/parse/legacy source binding '+name)
    require(sha((INPUT/'generated-TRACEABILITY.md').read_bytes())==TRACE_SHA256 and blob((INPUT/'generated-TRACEABILITY.md').read_bytes())==TRACE_BLOB,'TRACE bytes')
    return final

''' +q[idx:]
(root/'qualify_macos.py').write_text(q)
p=root/'source-preparation.json';d=json.loads(p.read_text());d.update(final_tree='5ee0e0a3a4e7401863c0a3fbb004b0ded4fa1e84',generated_trace_sha256='24b51083faf6ba6cf62396128c2875b059af4b6c4adf647993036d3c77985b67',trace_policy='SOURCE_PROVED_TRACE_REUSE_ONE_READONLY_FRESHNESS_BEFORE_COMMIT_AND_COMPILE',trace_generation_executed=0,trace_freshness_executed=0,native_qualification_transferred=False);p.write_text(json.dumps(d,indent=2,sort_keys=True)+'\n')
print(json.dumps({'trace_policy':d['trace_policy'],'final_metadata_commitment':d['final_tree'],'native_freshness_executed':0}))
