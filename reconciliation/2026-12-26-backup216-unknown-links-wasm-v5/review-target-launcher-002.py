"""Independent V5 launcher/metadata adversarial mocks; zero real exec or children."""
import ast
import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shlex
import sys
import tempfile
from unittest import mock

R=Path(__file__).resolve().parent; P=R/'profile'; checks=[]; attempts=[]
sys.dont_write_bytecode=True
def audit(event,args):
    if event in {'os.exec','subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event); raise RuntimeError('independent review forbids actual exec/children')
sys.addaudithook(audit)
def ck(value,label):
    if not value: raise AssertionError(label)
    checks.append(label)
def reject(call,label):
    try: call()
    except (RuntimeError,ValueError,TypeError,KeyError,OSError,AttributeError): checks.append('rejected '+label)
    else: raise AssertionError('accepted '+label)
def load(name,path):
    spec=importlib.util.spec_from_file_location(name,path); m=importlib.util.module_from_spec(spec); spec.loader.exec_module(m); return m
q=load('independent_v5_target_controller',P/'qualify.py')
l=load('independent_v5_target_launcher',P/'target_exec.py')
initial={str(p.relative_to(P)):hashlib.sha256(p.read_bytes()).hexdigest() for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
with tempfile.TemporaryDirectory(prefix='review-target-launcher-002-',dir=R) as name:
    root=Path(name); runner=root/'sdk/lib/wasm/go_js_wasm_exec'; runner.parent.mkdir(parents=True)
    runner.write_bytes(b'inert private review fixture; never execute\n'); runner.chmod(0o700)
    arguments=['--runner',str(runner),'--','/private/with space/test.wasm','-test.v=test2json','argument with spaces',"embedded'quote",'$(never execute)']
    for source in ({'GOMAXPROCS':'2','QUALIFICATION_EXPECTED_REVISION':'a'*40,'PATH':'/private/path','GIT_DIR':'/private/.git','KEEP':'unchanged'}, {'KEEP':'unchanged'}):
        before=dict(source)
        with mock.patch.dict(os.environ,source,clear=True), mock.patch.object(l.os,'execve',return_value='MOCK_REPLACEMENT') as call:
            ck(l.main(arguments)=='MOCK_REPLACEMENT','mocked exec replacement returned')
            ck(call.call_count==1,'exactly one mocked execve invocation')
            path,argv,env=call.call_args.args
            ck(path==str(runner) and argv==[str(runner),*arguments[3:]],'absolute SDK runner and all target arguments preserved as array')
            ck(env==dict(source,GOMAXPROCS='1') and env is not os.environ,'only target environment copy changes GOMAXPROCS to1')
            ck(dict(os.environ)==before,'parent host environment remains unchanged')
            prefix=(sys.executable,'-I',str(P/'target_exec.py'),'--runner',str(runner),'--')
            ck(shlex.split(shlex.join(prefix))==list(prefix),'actual implicit launcher prefix round trips through quoting')
            invalid=[[],['--runner'],['--runner',str(runner),'--'],['bad',str(runner),'--','x'],['--runner',str(runner),'bad','x'],['--runner','relative','--','x'],['--runner',str(root/'absent'),'--','x'],['--runner',str(runner.parent),'--','x']]
            for args in invalid:
                count=call.call_count; reject(lambda a=args:l.main(a),'malformed/incomplete/unbound runner '+repr(args))
                ck(call.call_count==count,'invalid arguments fail before mocked execve')
            link=runner.parent/'alias'; link.symlink_to(runner)
            reject(lambda:l.main(['--runner',str(link),'--','x']),'symlink runner')
            parentlink=root/'sdk-link'; parentlink.symlink_to(root/'sdk',target_is_directory=True)
            reject(lambda:l.main(['--runner',str(parentlink/'lib/wasm/go_js_wasm_exec'),'--','x']),'symlink SDK parent')
            wrong=root/'other/go_js_wasm_exec'; wrong.parent.mkdir(); wrong.write_bytes(b'inert'); wrong.chmod(0o700)
            reject(lambda:l.main(['--runner',str(wrong),'--','x']),'wrong lib/wasm layout')
            runner.chmod(0o600); reject(lambda:l.main(arguments),'nonexecutable runner'); runner.chmod(0o700)
            link.unlink(); parentlink.unlink(); wrong.unlink(); wrong.parent.rmdir()
for value in ('2','1','8','0','',None):
    source={'KEEP':'unchanged'}
    if value is not None:source['GOMAXPROCS']=value
    before=dict(source); result=l.target_environment(source)
    ck(result==dict(source,GOMAXPROCS='1') and source==before and result is not source,'environment value override without mutation '+repr(value))

revision='a'*40; settings={'GOOS':'js','GOARCH':'wasm','CGO_ENABLED':'0','vcs':'git','vcs.revision':revision,'vcs.modified':'false'}
base={'go_version':'go1.26.12','gomaxprocs':1,'settings':[{'Key':k,'Value':v} for k,v in settings.items()]}
ck(q.validate_buildinfo_payload(base,revision)['gomaxprocs']==1,'observed target integer1 accepted')
for value in (True,False,1.0,'1',None,0,2,-1,[],{}):
    bad=copy.deepcopy(base);bad['gomaxprocs']=value
    reject(lambda b=bad:q.validate_buildinfo_payload(b,revision),'target gomaxprocs '+repr(value))
bad=copy.deepcopy(base);del bad['gomaxprocs'];reject(lambda:q.validate_buildinfo_payload(bad,revision),'missing target gomaxprocs')
for key,value in (('GOMAXPROCS',1),('target_gomaxprocs',1)):
    bad=copy.deepcopy(base);bad[key]=bad.pop('gomaxprocs');reject(lambda b=bad:q.validate_buildinfo_payload(b,revision),'wrong target metadata field '+key)
event={'Action':'output','Test':q.ROOTS[-1],'Package':q.PACKAGE,'Output':'    zz_qualification_buildinfo_test.go:69: QUALIFICATION_BUILDINFO_JSON '+json.dumps(base)+'\n'}
encoded=json.dumps(event)+'\n'
ck(q.validate_buildinfo_marker(encoded,revision)['gomaxprocs']==1,'exact target observation survives marker validator')
duplicate=copy.deepcopy(event);duplicate['Output']=duplicate['Output'].replace('"gomaxprocs": 1','"gomaxprocs":1,"gomaxprocs":1')
reject(lambda:q.validate_buildinfo_marker(json.dumps(duplicate)+'\n',revision),'duplicate target observation JSON key')

text=(P/'target_exec.py').read_text();tree=ast.parse(text)
calls=[ast.unparse(n.func) for n in ast.walk(tree) if isinstance(n,ast.Call)]
ck(calls.count('os.execve')==1,'launcher has one execve call site')
imports=[alias.name for n in ast.walk(tree) if isinstance(n,ast.Import) for alias in n.names]
ck('subprocess' not in imports,'launcher does not import subprocess')
for forbidden in ('Popen','setsid','setpgid','fork','spawn','system','execv'):
    ck(all(c.split('.')[-1] != forbidden for c in calls),'launcher lacks process escape call '+forbidden)
source=(P/'qualify.py').read_text()
ck("target_prefix = (sys.executable,'-I',str(INPUT/'target_exec.py'),'--runner',wrapper,'--')" in source,'one pinned isolated Python target prefix')
ck("witness_command = (str(formatter),'-p',PACKAGE,'-t') + target_prefix" in source,'retained WASM witness uses same target prefix')
ck("return ('go','test','-exec',exec_launcher" in source and "exec_launcher = shlex.join(target_prefix)" in source,'implicit positive and mutants use target prefix')
ck("raw = r.run(*test_args(ROOTS))" in source and "expected_failure(test_args((ROOTS[0],)))" in source,'positive7 IDs and admission-only mutants keep shared launcher')
ck("GOMAXPROCS='2'" in source and "R.ENV['GOMAXPROCS'] == '2'" in source,'host compiler and formatter remain GOMAXPROCS2')
witness=(P/'module/zz_qualification_buildinfo_test.go').read_text()
ck('targetGOMAXPROCS := runtime.GOMAXPROCS(0)' in witness and 'if targetGOMAXPROCS != 1 {' in witness and 'GOMAXPROCS: targetGOMAXPROCS' in witness,'Go witness observes rather than assigns runtime parallelism')
ck('runtime.GOMAXPROCS(1)' not in witness and 'Skip' not in witness,'witness cannot repair observation or skip')
for name in ('run_guarded_mocks.py','run_admission_regression.py','run_formatter_regression.py','run_target_launcher_regression.py'):
    ck("'os.exec'" in (P/name).read_text(),'writer guard blocks real os.exec '+name)
after={str(p.relative_to(P)):hashlib.sha256(p.read_bytes()).hexdigest() for p in P.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
ck(initial==after,'frozen profile unchanged during target review')
ck(not attempts,'zero actual exec/child attempts')
report={'decision':'INDEPENDENT_V5_TARGET_LAUNCHER_AND_METADATA_MOCKS_PASS_ONLY','check_count':len(checks),'checks':checks,'controller_sha256':hashlib.sha256((P/'qualify.py').read_bytes()).hexdigest(),'launcher_sha256':hashlib.sha256((P/'target_exec.py').read_bytes()).hexdigest(),'real_child_attempts':attempts,'Go_Node_SDK_browser_wrapper_executed':False,'limits':'Inert filesystem fixtures, copied environment, mocked execve, source inspection, and synthetic JSON only; actual SDK runner and WASM remain unexecuted locally.'}
with (R/'review-target-launcher-002.json').open('x') as f:json.dump(report,f,indent=2);f.write('\n')
print(json.dumps({'decision':report['decision'],'checks':len(checks),'actual_exec_or_children':len(attempts)}))
