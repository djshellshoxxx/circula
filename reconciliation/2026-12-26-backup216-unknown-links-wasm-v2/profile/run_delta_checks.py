"""Source-only minimal V2 controller delta and exact prior fixture reuse proof."""
import ast
import copy
import hashlib
import json
from pathlib import Path
import sys
P=Path(__file__).resolve().parent
OLD=P.parent.parent/'circula-backup216-unknown-links-wasm-20261226/profile/preparation-runs/005/inputs'
OUT=P/'delta-check-runs';OUT.mkdir(exist_ok=True)
n=1
while (OUT/('%03d'%n)).exists():n+=1
OUT=OUT/('%03d'%n);OUT.mkdir()
checks=[]
def require(value,label):
    checks.append({'check':label,'ok':bool(value)})
    if not value:raise RuntimeError(label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
MAPPING={'backup216-unknown-links-wasm-v2':'backup216-unknown-links-wasm',
 'Qualify isolated PR216 unknown fallback JS WASM V2 20261226':'Qualify isolated PR216 unknown fallback JS WASM 20261226',
 '9d444871717588cc268c06bfee6bad2fc662f141':'3a249c13fb611a5762d81bf00dd7e69ae3400db7',
 '198fed085e1b348ddb2c70d19a80b63f66e8813e':'960d0549cfc13576f4f35e2951b0880ffa262617',
 'active_v2_controller_repair':'active_feasibility_and_profile_preparation'}
EXTRAS={'run_admission_regression.py','run_delta_checks.py','v2-controller-repair.json','fixture-reuse-proof.json'}
class Normalize(ast.NodeTransformer):
    def visit_Constant(self,node):
        if isinstance(node.value,str):
            value=node.value
            for old,new in MAPPING.items():value=value.replace(old,new)
            return ast.copy_location(ast.Constant(value=value),node)
        return node
old=ast.parse((OLD/'qualify.py').read_text());new=ast.parse((P/'qualify.py').read_text())
new=Normalize().visit(new)
expected_stmt=ast.parse('out.mkdir(parents=True, exist_ok=True, mode=0o700)').body[0]
found=0
for node in ast.walk(new):
    if isinstance(node,ast.FunctionDef) and node.name=='workflow_admission':
        indices=[i for i,x in enumerate(node.body) if ast.dump(x)==ast.dump(expected_stmt)]
        require(len(indices)==1,'one exact mkdir with parents/exist_ok/mode0700 in workflow_admission')
        i=indices[0]
        require(ast.dump(node.body[i+1])==ast.dump(ast.parse('current = runtime.sample_capacity(out)').body[0]),'mkdir immediately before capacity helper')
        node.body.pop(i);found+=1
    if isinstance(node,ast.Assign) and any(isinstance(t,ast.Name) and t.id=='REQUIRED_INPUTS' for t in node.targets):
        removed=[]
        for child in ast.walk(node.value):
            if isinstance(child,ast.Tuple):
                retained=[]
                for item in child.elts:
                    if isinstance(item,ast.Constant) and item.value in EXTRAS:removed.append(item.value)
                    else:retained.append(item)
                child.elts=retained
        require(set(removed)==EXTRAS and len(removed)==len(EXTRAS),'only exact four regression input additions')
require(found==1,'one workflow_admission function')
require(ast.dump(new)==ast.dump(old),'full controller AST exact after only authorized normalizations and mkdir removal')
for folder in ('module','source-inputs'):
    a={str(f.relative_to(P/folder)):sha(f) for f in sorted((P/folder).rglob('*')) if f.is_file()}
    b={str(f.relative_to(OLD/folder)):sha(f) for f in sorted((OLD/folder).rglob('*')) if f.is_file()}
    require(a==b,'exact '+folder+' bytes and inventory unchanged')
for name in ('runtime.py','native_controls.py','extraction-proof.json','run_private_git_fixture.py','test_runtime.py','test_native_controls.py','reference/Go-LICENSE'):
    require((P/name).read_bytes()==(OLD/name).read_bytes(),'unchanged exact '+name)
oldtree=ast.parse((OLD/'qualify.py').read_text());newtree=ast.parse((P/'qualify.py').read_text())
for name in ('configure_runtime','host_environment'):
    a=next(x for x in oldtree.body if isinstance(x,ast.FunctionDef) and x.name==name)
    b=next(x for x in newtree.body if isinstance(x,ast.FunctionDef) and x.name==name)
    require(ast.dump(a)==ast.dump(b),'normal-config '+name+' AST unchanged')
reuse=json.loads((P/'fixture-reuse-proof.json').read_text())
module=json.loads((P/'extraction-proof.json').read_text())['module_inputs']
require(module==reuse['source_inventory'],'reused fixture002 exact module inventory')
for name,h in reuse['archive_sha256'].items():require(sha(P/'reused-v1-git-fixture002'/name)==h,'reused historical fixture RAW '+name)
report={'status':'PASS_MINIMAL_V2_AST_AND_FIXTURE_REUSE_SOURCE_ONLY','checks':checks,'count':len(checks),'controller_before':sha(OLD/'qualify.py'),'controller_after':sha(P/'qualify.py'),'Go_Node_native_browser_wrapper_executed':False,'new_Git_execution':False}
(OUT/'checks.json').write_text(json.dumps(report,sort_keys=True,indent=2)+'\n')
(OUT/'stdout.raw').write_text(json.dumps(report,sort_keys=True,indent=2)+'\n');(OUT/'stderr.raw').write_bytes(b'')
print(json.dumps({'run':str(OUT),'status':report['status'],'checks':len(checks)}))
