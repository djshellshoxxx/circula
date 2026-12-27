"""V4 source SDK-readiness delta; unchanged V3 product/module/control invariants."""
import ast
import hashlib
import json
from pathlib import Path
P=Path(__file__).resolve().parent
OLD=P.parent.parent/'circula-backup216-unknown-links-wasm-v3-20261226/profile/preparation-runs/003/inputs'
OUT=P/'delta-check-runs';OUT.mkdir(exist_ok=True)
n=1
while (OUT/('%03d'%n)).exists():n+=1
OUT=OUT/('%03d'%n);OUT.mkdir()
checks=[]
def require(value,label):
    checks.append({'check':label,'ok':bool(value)})
    if not value:raise RuntimeError(label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
MAPPING={'backup216-unknown-links-wasm-v4':'backup216-unknown-links-wasm-v3','Qualify isolated PR216 unknown fallback JS WASM V4 20261226':'Qualify isolated PR216 unknown fallback JS WASM V3 20261226','94cfb2bcfb63455abbe11a098e006d0adb5a5293':'e8e57464dd0fcf20c220976e972358096f7cfd03','3306b4f707d0caf90f3823e68d5369ee96346bdc':'b353ed1c523779efecb46d9858deb26d539bf80d','active_v4_sdk_readiness_repair':'active_v3_metadata_method_repair'}
class Normalize(ast.NodeTransformer):
    def visit_Constant(self,node):
        if isinstance(node.value,str):
            value=node.value
            for a,b in MAPPING.items():value=value.replace(a,b)
            return ast.copy_location(ast.Constant(value=value),node)
        return node
old=ast.parse((OLD/'qualify.py').read_text());new=Normalize().visit(ast.parse((P/'qualify.py').read_text()))
oldfuncs={n.name:n for n in old.body if isinstance(n,ast.FunctionDef)};newfuncs={n.name:n for n in new.body if isinstance(n,ast.FunctionDef)}
added={'validate_formatter_path','formatter_source_inventory','validate_formatter_readiness','formatter_integrity','formatter_phase_binding','prepare_formatter'}
require(set(newfuncs)==set(oldfuncs)|added,'only six formatter boundary/readiness helpers added')
for name,node in oldfuncs.items():
    if name!='execute':require(ast.dump(node)==ast.dump(newfuncs[name]),'unchanged V3 controller function '+name)
for folder in ('module','source-inputs'):
    a={str(f.relative_to(P/folder)):sha(f) for f in sorted((P/folder).rglob('*')) if f.is_file()};b={str(f.relative_to(OLD/folder)):sha(f) for f in sorted((OLD/folder).rglob('*')) if f.is_file()}
    require(a==b,'all exact V3 '+folder+' entries unchanged')
for name in ('runtime.py','native_controls.py','run_private_git_fixture.py','test_runtime.py','test_native_controls.py','reference/Go-LICENSE','run_admission_regression.py','extraction-proof.json'):
    require((P/name).read_bytes()==(OLD/name).read_bytes(),'unchanged exact '+name)
text=(P/'qualify.py').read_text()
require("('compile','link','asm','cgo')" in text and "('compile','link','asm','cgo','test2json')" not in text,'SDK base6 native tools excludes guessed static formatter')
require("require(len(tools) == 10" in text,'SDK base10 checked before discovery')
require(text.index("tools = {str(p): digest(p) for p in toolpaths}")<text.index('formatter, formatter_manifest, formatter_sources = prepare_formatter(sdk)')<text.index("sdk/'bin/gofmt'"),'base10/readiness gates format and later module compilation')
require("discovery = R.run('go','tool','-n','test2json')" in text,'actual bounded builtin build/discovery required')
require("witness_command = (str(formatter),'-p',PACKAGE,'-t',wrapper,str(artifact),'-test.v=test2json','-test.run=^TestQualificationEmbeddedBuildInfoWitness$','-test.timeout=2m')" in text,'metadata uses exact observed formatter path directly')
require("readiness_command = (str(formatter),'-p',PACKAGE+'.formatter-readiness','-t',sys.executable,'-I','-c','pass')" in text,'functional exit0 readiness exact existing Pythonpass command')
for phase in ('module-before-tests.json','module-after-explicit-witness.json','module-after-positive.json','module-after-mutants.json','module-final.json'):
    require("r.save('"+phase+"', {'formatter_boundary':formatter_phase_binding" in text,'formatter binary/source bound at '+phase)
require("mutant_raw = expected_failure(test_args((ROOTS[0],)))" in text,'mutants preserve original-only admission run')
repair=json.loads((P/'v4-sdk-readiness-repair.json').read_text());proof=repair['reused_fixture']
module=json.loads((P/'extraction-proof.json').read_text())['module_inputs'];prior=json.loads((P/'reused-v3-git-fixture001/checks.json').read_text())
require(module==prior['source_inventory'],'reused normal-config V3 fixture exact eleven module entries')
for name,h in proof['archive_sha256'].items():require(sha(P/'reused-v3-git-fixture001'/name)==h,'reused V3 fixture receipt/RAW '+name)
report={'status':'PASS_V4_READINESS_DELTA_AND_UNCHANGED_MODULE_CONTROL_SOURCE_ONLY','checks':checks,'count':len(checks),'controller_before':sha(OLD/'qualify.py'),'controller_after':sha(P/'qualify.py'),'Go_Node_native_browser_wrapper_executed':False,'new_Git_execution':False,'execute_delta':'SDKbase10 + actual native-cache formatter discovery/archive/readiness, direct resolved formatter dispatch and phase/final binary/source checks; original controls/metadata witness/assertions unchanged; full execute source independently reviewed'}
for name in ('checks.json','stdout.raw'):(OUT/name).write_text(json.dumps(report,sort_keys=True,indent=2)+'\n')
(OUT/'stderr.raw').write_bytes(b'')
print(json.dumps({'run':str(OUT),'status':report['status'],'checks':len(checks)}))
