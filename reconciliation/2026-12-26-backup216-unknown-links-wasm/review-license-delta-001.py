"""Independent license-only packaging delta and guarded SDK-license models."""
import ast
import hashlib
import importlib.util
import json
from pathlib import Path
import sys
import tempfile
R=Path(__file__).resolve().parent;P=R/'profile';OLD=P/'preparation-runs/004/inputs';checks=[];attempts=[]
sys.dont_write_bytecode=True
def audit(event,args):
    if event in {'subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('no real children permitted')
sys.addaudithook(audit)
def check(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
old=json.loads((R/'prelaunch-review-superseded-002.json').read_text());request=json.loads((P/'request.json').read_text());freeze=json.loads((P/'writer-freeze.json').read_text())
before=old['static_input_pins'];after=request['input_pins']
check(set(after)-set(before)=={'reference/Go-LICENSE'} and not set(before)-set(after),'only added static input is retained Go license')
changed={name for name in before if before[name]!=after[name]}
check(changed=={'README.md','qualify.py','test_profile.py'},'only three existing static inputs change for license packaging')
for name in set(before)-changed:check(sha(P/name)==before[name]==after[name],'prior approved static input unchanged: '+name)
for name in after:check(sha(P/name)==after[name]==freeze['static_input_pins'][name],'new freeze exact pin: '+name)
prior=json.loads((OLD/'request.json').read_text());a={k:v for k,v in prior.items() if k not in {'input_pins','required_inputs'}};b={k:v for k,v in request.items() if k not in {'input_pins','required_inputs'}}
check(a==b,'request scope and all non-input fields unchanged from approved prepared request')
check(request['status']=='PREPARED_NOT_OPEN' and request['launch_authorized'] is False,'license packaging opens no launch')
primary=json.loads((R/'review-go-license-primary-001.json').read_text())['structuredContent'];raw=primary['content'].encode()
check(hashlib.sha1(b'blob '+str(len(raw)).encode()+b'\0'+raw).hexdigest()==primary['sha']=='2a7cf70da6e498df9c11ab6a5eaa2ddd7af34da4','independent exact official Go1.26.12 LICENSE Git blob')
check(raw==(R/'reference/Go-LICENSE').read_bytes()==(P/'reference/Go-LICENSE').read_bytes(),'archived profile and root license exact official source bytes')
check(len(raw)==1453 and sha(P/'reference/Go-LICENSE')=='911f8f5782931320f5b8d1160a76365b83aea6447ee6c04fa6d5591467db9dad','Go BSD license exact length and SHA256')
def functions(path):return {n.name:n for n in ast.parse(path.read_text()).body if isinstance(n,(ast.FunctionDef,ast.ClassDef))}
oldf,newf=functions(OLD/'qualify.py'),functions(P/'qualify.py')
check(set(newf)-set(oldf)=={'validate_sdk_license'} and not set(oldf)-set(newf),'only license validation helper added')
for name in oldf:
    if name!='execute':check(ast.dump(oldf[name],include_attributes=False)==ast.dump(newf[name],include_attributes=False),'existing function AST unchanged: '+name)
execute=newf['execute'];execute.body=[n for n in execute.body if not (isinstance(n,ast.Expr) and isinstance(n.value,ast.Call) and isinstance(n.value.func,ast.Name) and n.value.func.id=='validate_sdk_license') and not (isinstance(n,ast.AugAssign) and isinstance(n.target,ast.Name) and n.target.id=='toolpaths' and ast.unparse(n.value)=="[sdk / 'LICENSE']")]
check(ast.dump(execute,include_attributes=False)==ast.dump(oldf['execute'],include_attributes=False),'execute changes only precompile license check and shared SDK hash-set membership')
spec=importlib.util.spec_from_file_location('independent_license_delta',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
with tempfile.TemporaryDirectory(prefix='review-license-',dir=R) as td:
    sdk=Path(td);path=sdk/'LICENSE'
    def rejected(label):
        try:q.validate_sdk_license(sdk)
        except RuntimeError:checks.append('license check rejects '+label)
        else:raise AssertionError(label)
    rejected('missing file');path.mkdir();rejected('directory');path.rmdir()
    path.write_bytes(raw);check(q.validate_sdk_license(sdk)==sha(P/'reference/Go-LICENSE'),'license check accepts exact ordinary SDK license')
    path.write_bytes(raw+b'changed');rejected('altered bytes');path.unlink()
    path.symlink_to(P/'reference/Go-LICENSE');rejected('symlink even with exact target bytes')
source=(P/'qualify.py').read_text()
check(source.index('validate_sdk_license(sdk)',source.index('def execute'))<source.index("'go','test','-c'"),'SDK license exact check occurs before compilation')
check("toolpaths += [sdk/'LICENSE']" in source and "'sdk':tools" in source and 'all(digest(p)==h for p,h in tools.items())' in source,'SDK license included initial/final shared hash set')
check((P/'workflow.yml').read_bytes()==(OLD/'workflow.yml').read_bytes(),'artifact retention unchanged and retains reference license through inputs directory')
check('/inputs' in (P/'workflow.yml').read_text(),'retained artifact inputs include pinned license')
check(json.loads((P/'git-fixture-runs/002/checks.json').read_text())['source_inventory']==q.inventory(P/'module'),'normal-config private Git fixture remains applicable to unchanged module')
check(not attempts,'zero children attempted for license delta review')
report={'decision':'LICENSE_ONLY_PACKAGING_DELTA_SOURCE_PASS','check_count':len(checks),'checks':checks,'real_child_attempts':attempts,'target_executed':False,'changed_static_inputs':sorted(changed),'added_static_input':'reference/Go-LICENSE','request_sha256':sha(P/'request.json'),'controller_sha256':sha(P/'qualify.py'),'license_sha256':sha(P/'reference/Go-LICENSE'),'private_git_fixture_reuse':'002 module unchanged; root authorized reuse','limits':'Source and synthetic license checks only; actual SDK license will be observed on hosted runner before compilation. No project license selection or runtime acceptance.'}
with (R/'review-license-delta-001.json').open('x') as out:json.dump(report,out,indent=2);out.write('\n')
print(json.dumps({'decision':report['decision'],'check_count':len(checks),'real_child_attempts':attempts}))
