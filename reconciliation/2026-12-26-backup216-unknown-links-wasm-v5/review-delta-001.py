"""V5 minimal target launcher and qualification-only parallelism delta."""
import ast
import sys
sys.dont_write_bytecode=True
attempts=[]
def audit(event,args):
    if event in {'os.exec','subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('no exec/children in independent delta review')
sys.addaudithook(audit)
import copy
import hashlib
import json
from pathlib import Path
R=Path(__file__).resolve().parent;P=R/'profile'
OLD=R.parent/'circula-backup216-unknown-links-wasm-v4-20261226/profile/preparation-runs/002/inputs'
OUT=R/'review-delta-runs';OUT.mkdir(exist_ok=True)
n=1
while (OUT/('%03d'%n)).exists():n+=1
OUT=OUT/('%03d'%n);OUT.mkdir()
checks=[]
def require(value,label):
    checks.append({'check':label,'ok':bool(value)})
    if not value:raise RuntimeError(label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
MAPPING={'backup216-unknown-links-wasm-v5':'backup216-unknown-links-wasm-v4','Qualify isolated PR216 unknown fallback JS WASM V5 20261226':'Qualify isolated PR216 unknown fallback JS WASM V4 20261226','58ac806075d5d7c246b479d00ebbeb26dae2a40c':'94cfb2bcfb63455abbe11a098e006d0adb5a5293','9848ecab18c71b6414b7377be4c93fb3cfbdcd77':'3306b4f707d0caf90f3823e68d5369ee96346bdc','active_v5_target_singlethread_qualification':'active_v4_sdk_readiness_repair'}
class Normalize(ast.NodeTransformer):
    def visit_Constant(self,node):
        if isinstance(node.value,str):
            value=node.value
            for a,b in MAPPING.items():value=value.replace(a,b)
            return ast.copy_location(ast.Constant(value=value),node)
        return node
old=ast.parse((OLD/'qualify.py').read_text());new=Normalize().visit(ast.parse((P/'qualify.py').read_text()))
oldfuncs={n.name:n for n in old.body if isinstance(n,ast.FunctionDef)};newfuncs={n.name:n for n in new.body if isinstance(n,ast.FunctionDef)}
require(set(oldfuncs)==set(newfuncs),'no original controller function additions/removals')
for name,node in oldfuncs.items():
    if name not in ('execute','validate_request','validate_buildinfo_payload'):
        require(ast.dump(node)==ast.dump(newfuncs[name]),'unchanged V4 controller function '+name)
requestfn=newfuncs['validate_request'];removed={}
for node in ast.walk(requestfn):
    if isinstance(node,ast.Dict):
        pairs=[]
        for k,v in zip(node.keys,node.values):
            if isinstance(k,ast.Constant) and k.value in ('target_GOMAXPROCS','host_GOMAXPROCS'):removed[k.value]=v.value
            else:pairs.append((k,v))
        node.keys=[k for k,v in pairs];node.values=[v for k,v in pairs]
require(removed=={'target_GOMAXPROCS':'1','host_GOMAXPROCS':'2'},'exact pinned target1/host2 request additions')
require(ast.dump(requestfn)==ast.dump(oldfuncs['validate_request']),'request changes only claim/status/namespace plus explicit target/host binding')
metadata=newfuncs['validate_buildinfo_payload']
metadata.body=[n for n in metadata.body if not (isinstance(n,ast.Expr) and isinstance(n.value,ast.Call) and any(isinstance(a,ast.Constant) and a.value=='observed target GOMAXPROCS must be exactly integer1' for a in n.value.args))]
for node in ast.walk(metadata):
    if isinstance(node,ast.Set):node.elts=[x for x in node.elts if not(isinstance(x,ast.Constant) and x.value=='gomaxprocs')]
    if isinstance(node,ast.Dict):
        pairs=[(k,v) for k,v in zip(node.keys,node.values) if not(isinstance(k,ast.Constant) and k.value=='gomaxprocs')];node.keys=[k for k,v in pairs];node.values=[v for k,v in pairs]
require(ast.dump(metadata)==ast.dump(oldfuncs['validate_buildinfo_payload']),'metadata only adds strict observed integer1 schema/check/return field')
execute=newfuncs['execute'];oldexecute=oldfuncs['execute']
def assignment(node,name):return isinstance(node,ast.Assign) and any(isinstance(t,ast.Name) and t.id==name for t in node.targets)
oldwitness=next(n for n in oldexecute.body if assignment(n,'witness_command'))
expected_witness=ast.parse("witness_command = (str(formatter),'-p',PACKAGE,'-t') + target_prefix + (str(artifact),'-test.v=test2json','-test.run=^TestQualificationEmbeddedBuildInfoWitness$','-test.timeout=2m')").body[0]
found=[];retained=[]
for node in execute.body:
    if assignment(node,'target_prefix'):
        require(ast.dump(node)==ast.dump(ast.parse("target_prefix = (sys.executable,'-I',str(INPUT/'target_exec.py'),'--runner',wrapper,'--')").body[0]),'explicit bound SDK runner args for target prefix');found.append('prefix');continue
    if assignment(node,'exec_launcher'):
        require(ast.dump(node)==ast.dump(ast.parse('exec_launcher = shlex.join(target_prefix)').body[0]),'implicit Go exec string safely joined');found.append('join');continue
    if isinstance(node,ast.Expr) and isinstance(node.value,ast.Call) and any(isinstance(a,ast.Constant) and a.value=='target launcher quoting or host parallelism binding failed' for a in node.value.args):found.append('require');continue
    if isinstance(node,ast.Expr) and isinstance(node.value,ast.Call) and node.value.args and isinstance(node.value.args[0],ast.Constant) and node.value.args[0].value=='target-launcher-binding.json':found.append('save');continue
    if assignment(node,'witness_command'):
        require(ast.dump(node)==ast.dump(expected_witness),'retained WASM uses same explicit target launcher prefix');node=copy.deepcopy(oldwitness)
    retained.append(node)
execute.body=retained
for node in ast.walk(execute):
    if isinstance(node,ast.Tuple):
        for i,entry in enumerate(node.elts):
            if isinstance(entry,ast.Name) and entry.id=='exec_launcher':node.elts[i]=ast.Name(id='wrapper',ctx=ast.Load())
require(sorted(found)==['join','prefix','require','save'],'exact four target launcher binding statements')
require(ast.dump(execute)==ast.dump(oldexecute),'execute delta only explicit target prefix + safe implicit -exec launcher')
for folder in ('module','source-inputs'):
    a={str(f.relative_to(P/folder)):sha(f) for f in sorted((P/folder).rglob('*')) if f.is_file()};b={str(f.relative_to(OLD/folder)):sha(f) for f in sorted((OLD/folder).rglob('*')) if f.is_file()}
    if folder=='module':
        require(set(a)==set(b),'same eleven synthetic module entries')
        a.pop('zz_qualification_buildinfo_test.go');b.pop('zz_qualification_buildinfo_test.go')
    require(a==b,'original exact '+folder+' entries unchanged')
newgo=(P/'module/zz_qualification_buildinfo_test.go').read_text();oldgo=(OLD/'module/zz_qualification_buildinfo_test.go').read_text()
newgo=newgo.replace('\t"runtime"\n','').replace('\ttargetGOMAXPROCS := runtime.GOMAXPROCS(0)\n\tif targetGOMAXPROCS != 1 {\n\t\tt.Fatalf("target GOMAXPROCS must be 1, got %d", targetGOMAXPROCS)\n\t}\n','')
newgo=newgo.replace('''		GoVersion  string               `json:"go_version"`
		GOMAXPROCS int                  `json:"gomaxprocs"`
		Settings   []debug.BuildSetting `json:"settings"`
	}{GoVersion: info.GoVersion, GOMAXPROCS: targetGOMAXPROCS, Settings: info.Settings}''','''		GoVersion string               `json:"go_version"`
		Settings  []debug.BuildSetting `json:"settings"`
	}{GoVersion: info.GoVersion, Settings: info.Settings}''')
require(newgo==oldgo,'qualification Go witness only adds observed parallelism1 check and JSON integer field')
for name in ('runtime.py','native_controls.py','run_private_git_fixture.py','test_runtime.py','test_native_controls.py','reference/Go-LICENSE'):
    require((P/name).read_bytes()==(OLD/name).read_bytes(),'unchanged exact '+name)
for name in ('run_guarded_mocks.py','run_admission_regression.py','run_formatter_regression.py'):
    require((P/name).read_text().replace("{'os.exec','subprocess.Popen'","{'subprocess.Popen'")==(OLD/name).read_text(),'only os.exec audit blocking added to '+name)
require(not attempts,'zero actual exec/child attempts under independent audit')
report={'real_child_attempts':attempts,'status':'PASS_MINIMAL_V5_TARGET_ONLY_LAUNCHER_PARALLELISM_DELTA','checks':checks,'count':len(checks),'controller_before':sha(OLD/'qualify.py'),'controller_after':sha(P/'qualify.py'),'Go_Node_native_browser_wrapper_executed':False,'scope':'exact normalized controller AST delta and qualification Go witness text delta; original product/control/environment/formatter/resource functions unchanged'}
for name in ('checks.json','stdout.raw'):(OUT/name).write_text(json.dumps(report,sort_keys=True,indent=2)+'\n')
(OUT/'stderr.raw').write_bytes(b'')
print(json.dumps({'run':str(OUT),'status':report['status'],'checks':len(checks)}))
