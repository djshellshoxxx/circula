from pathlib import Path
import hashlib,json,os,subprocess
r=Path(__file__).parent;p=r/'profile';spec=json.loads((p/'candidate.json').read_text());g='/workspace/scratch/7b1543290b2c/circula-currentmain-preservation-20261225/native-objects.git';env=dict(os.environ,GIT_INDEX_FILE=str(r/'composition.index'));receipts=[]
def run(a,data=None):
 x=subprocess.run(['git','--git-dir='+g,*a],input=data,capture_output=True,env=env);i=len(receipts)
 (r/('composition-%02d.stdout.raw'%i)).write_bytes(x.stdout);(r/('composition-%02d.stderr.raw'%i)).write_bytes(x.stderr)
 receipts.append({'argv':a,'exit':x.returncode,'stdout_bytes':len(x.stdout),'stdout_sha256':hashlib.sha256(x.stdout).hexdigest(),'stderr_bytes':len(x.stderr),'stderr_sha256':hashlib.sha256(x.stderr).hexdigest()});assert x.returncode==0
 return x.stdout.decode().strip()
a=run(['ls-tree','-r',spec['baseline_tree']]);before=dict(x.split('\t',1)[::-1] for x in a.splitlines());assert len(before)==2703
run(['read-tree',spec['baseline_tree']])
for n in spec['modified']:
 blob=run(['hash-object',str(p/'preimages'/n)]);assert before['cmd/circula/'+n].split()[-1]==blob
for n in spec['modified']+list(spec['added']):
 blob=run(['hash-object','-w','--stdin'],(p/n).read_bytes());run(['update-index','--add','--cacheinfo','100644',blob,'cmd/circula/'+spec['added'].get(n,n)])
tree=run(['write-tree','--missing-ok']);assert tree==spec['candidate_tree'];b=run(['ls-tree','-r',tree]);after=dict(x.split('\t',1)[::-1] for x in b.splitlines());assert len(after)==2714
changed=[x for x in after if after[x]!=before.get(x)];assert len(changed)==22
proof={'status':'EXACT801B_SOURCE_METADATA_COMPOSITION','baseline':spec['baseline_tree'],'candidate':tree,'baseline_paths':2703,'candidate_paths':2714,'modified':11,'added':11,'payloads':22,'original_preimage_blob_matches':11,'commands':receipts,'changed':changed,'limits':'Sparse metadata with missing unchanged blob contents allowed; no full source checkout/original ancestry or Go formatting/compile/runtime acceptance.'};(r/'composition-proof.json').write_text(json.dumps(proof,indent=2)+'\n');print(json.dumps({k:v for k,v in proof.items() if k not in ['commands','changed']}))
