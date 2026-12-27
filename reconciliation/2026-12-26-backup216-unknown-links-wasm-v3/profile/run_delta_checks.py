"""V3 authorized metadata method delta; original product/control invariants."""
import ast
import hashlib
import json
from pathlib import Path
P=Path(__file__).resolve().parent
OLD=P.parent.parent/'circula-backup216-unknown-links-wasm-v2-20261226/profile/preparation-runs/001/inputs'
OUT=P/'delta-check-runs';OUT.mkdir(exist_ok=True)
n=1
while (OUT/('%03d'%n)).exists():n+=1
OUT=OUT/('%03d'%n);OUT.mkdir()
checks=[]
def require(value,label):
    checks.append({'check':label,'ok':bool(value)})
    if not value:raise RuntimeError(label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
old=ast.parse((OLD/'qualify.py').read_text());new=ast.parse((P/'qualify.py').read_text())
MAPPING={'backup216-unknown-links-wasm-v3':'backup216-unknown-links-wasm-v2',
 'Qualify isolated PR216 unknown fallback JS WASM V3 20261226':'Qualify isolated PR216 unknown fallback JS WASM V2 20261226',
 'e8e57464dd0fcf20c220976e972358096f7cfd03':'9d444871717588cc268c06bfee6bad2fc662f141',
 'b353ed1c523779efecb46d9858deb26d539bf80d':'198fed085e1b348ddb2c70d19a80b63f66e8813e',
 'active_v3_metadata_method_repair':'active_v2_controller_repair'}
class Normalize(ast.NodeTransformer):
    def visit_Constant(self,node):
        if isinstance(node.value,str):
            value=node.value
            for a,b in MAPPING.items():value=value.replace(a,b)
            return ast.copy_location(ast.Constant(value=value),node)
        return node
normalized=Normalize().visit(ast.parse((P/'qualify.py').read_text()))
oldfuncs={n.name:n for n in old.body if isinstance(n,ast.FunctionDef)}
newfuncs={n.name:n for n in normalized.body if isinstance(n,ast.FunctionDef)}
require(set(newfuncs)==set(oldfuncs)|{'validate_buildinfo_payload','validate_buildinfo_marker'},'only two new metadata validators')
for name,node in oldfuncs.items():
    if name not in ('execute','validate_request'):
        require(ast.dump(node)==ast.dump(newfuncs[name]),'unchanged controller function '+name)
requestfn=newfuncs['validate_request']
for node in ast.walk(requestfn):
    if isinstance(node,ast.Dict):
        for k,v in zip(node.keys,node.values):
            if isinstance(k,ast.Constant) and k.value=='expected_pass_ids':
                require(isinstance(v,ast.Constant) and v.value==7,'exact seven unique positive identities')
                v.value=6
require(ast.dump(requestfn)==ast.dump(oldfuncs['validate_request']),'request changes only claim/status/namespace plus seven IDs')
for folder in ('module','source-inputs'):
    a={str(f.relative_to(P/folder)):sha(f) for f in sorted((P/folder).rglob('*')) if f.is_file()}
    b={str(f.relative_to(OLD/folder)):sha(f) for f in sorted((OLD/folder).rglob('*')) if f.is_file()}
    if folder=='module':
        require(set(a)==set(b)|{'zz_qualification_buildinfo_test.go'},'exact one additive qualification-only module file')
        a.pop('zz_qualification_buildinfo_test.go')
    require(a==b,'all previous '+folder+' files byte exact')
for name in ('runtime.py','native_controls.py','run_private_git_fixture.py','test_runtime.py','test_native_controls.py','reference/Go-LICENSE','run_admission_regression.py'):
    require((P/name).read_bytes()==(OLD/name).read_bytes(),'unchanged exact '+name)
text=(P/'qualify.py').read_text()
require("r.run('go','version','-m'" not in text,'unsupported native WASM reader removed')
require("('compile','link','asm','cgo','test2json')" in text,'SDK test2json included in boundary hashes')
require("witness_command = ('go','tool','test2json','-p',PACKAGE,'-t',wrapper,str(artifact),'-test.v=test2json','-test.run=^TestQualificationEmbeddedBuildInfoWitness$','-test.timeout=2m')" in text,'exact source-reviewed retained artifact execution command')
require(text.index('explicit_raw = r.run(*witness_command)')<text.index('raw = r.run(*test_args(ROOTS))'),'explicit retained artifact executes before later original positive suite')
require("r.ENV['QUALIFICATION_EXPECTED_REVISION'] = binding['synthetic_module_head']" in text,'expected revision supplied by independent observed synthetic Git HEAD')
require("mutant_raw = expected_failure(test_args((ROOTS[0],)))" in text,'mutants run only original admission root')
require(text.count("digest(artifact) == r.SNAPSHOT['compiled_wasm_sha256']")==2,'retained artifact digest checked after explicit runtime and final boundary')
report={'status':'PASS_V3_AUTHORIZED_METHOD_DELTA_AND_PRODUCT_CONTROL_INVARIANTS','checks':checks,'count':len(checks),'controller_before':sha(OLD/'qualify.py'),'controller_after':sha(P/'qualify.py'),'Go_Node_native_browser_wrapper_executed':False,'new_Git_execution':False,'execute_delta':'replaces unsupported native reader with actual retained-WASM test2json witness, adds independent expected revision and strict metadata summaries; unchanged control helpers and original product bytes proved above; independently reviewed full execute source remains required'}
for name in ('checks.json','stdout.raw'):(OUT/name).write_text(json.dumps(report,sort_keys=True,indent=2)+'\n')
(OUT/'stderr.raw').write_bytes(b'')
print(json.dumps({'run':str(OUT),'status':report['status'],'checks':len(checks)}))
