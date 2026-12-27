"""Pinned launcher args/environment mocks only; all actual exec/children blocked."""
import ast
import importlib.util
import json
import os
from pathlib import Path
import shlex
import sys
from unittest import mock
P=Path(__file__).resolve().parent
OUT=P/'target-launcher-regression-runs';OUT.mkdir(exist_ok=True)
n=1
while (OUT/('%03d'%n)).exists():n+=1
OUT=OUT/('%03d'%n);OUT.mkdir(mode=0o700)
attempts=[]
def audit(event,args):
    if event in {'os.exec','subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('actual exec/child forbidden in target launcher regression: '+event)
sys.addaudithook(audit)
spec=importlib.util.spec_from_file_location('target_launcher',P/'target_exec.py');launcher=importlib.util.module_from_spec(spec);spec.loader.exec_module(launcher)
checks=[]
def require(value,label):
    checks.append({'check':label,'ok':bool(value)})
    if not value:raise RuntimeError(label)
def rejected(call,label):
    try:call()
    except (RuntimeError,OSError,ValueError,TypeError):require(True,label)
    else:raise RuntimeError('accepted invalid launcher fixture: '+label)
runner=OUT/'sdk/lib/wasm/go_js_wasm_exec';runner.parent.mkdir(parents=True);runner.write_bytes(b'qualification fixture, never execute\n');runner.chmod(0o700)
args=['--runner',str(runner),'--','/private/test.wasm','-test.run=^TestQualificationEmbeddedBuildInfoWitness$','argument with spaces']
source={'GOMAXPROCS':'2','QUALIFICATION_EXPECTED_REVISION':'a'*40,'PATH':'/synthetic/path','UNCHANGED':'private fixture'}
with mock.patch.dict(os.environ,source,clear=True),mock.patch.object(launcher.os,'execv',side_effect=AssertionError('unexpected execv')) as execv,mock.patch.object(launcher.os,'execve',return_value='MOCK_EXEC_REPLACEMENT') as execve:
    result=launcher.main(args)
    require(result=='MOCK_EXEC_REPLACEMENT' and execve.call_count==1 and not execv.called,'only one mocked execve used; no execv subprocess or process-group creation')
    path,argv,env=execve.call_args.args
    require(path==str(runner) and argv==[str(runner),*args[3:]],'explicit absolute SDK runner/target args preserved exactly')
    require(env==dict(source,GOMAXPROCS='1'),'target environment changes exactly GOMAXPROCS1')
    require(dict(os.environ)==source,'host GOMAXPROCS2 and own expected revision remain unchanged')
    prefix=(sys.executable,'-I',str(P/'target_exec.py'),'--runner',str(runner),'--')
    require(shlex.split(shlex.join(prefix))==list(prefix),'implicit exec prefix safe quoting roundtrip')
    for values in ([],['--runner'],['--runner',str(runner),'--'],['wrong',str(runner),'--','x'],['--runner',str(runner),'wrong','x'],['--runner','relative','--','x'],['--runner',str(OUT/'absent'),'--','x']):
        before=execve.call_count
        rejected(lambda values=values:launcher.main(values),'reject incomplete/unbound runner args '+repr(values))
        require(execve.call_count==before,'invalid args never reach mocked execve')
    link=runner.parent/'linked';link.symlink_to(runner)
    rejected(lambda:launcher.main(['--runner',str(link),'--','x']),'reject symlink/wrong SDK basename')
    runner.chmod(0o600)
    rejected(lambda:launcher.main(args),'reject nonexecutable SDK runner')
    runner.chmod(0o700)
    parentlink=OUT/'sdk-alias';parentlink.symlink_to(OUT/'sdk',target_is_directory=True)
    rejected(lambda:launcher.main(['--runner',str(parentlink/'lib/wasm/go_js_wasm_exec'),'--','x']),'reject noncanonical SDK parent alias')
for value in ('2','8','0','',None):
    original={'KEEP':'unchanged'}
    if value is not None:original['GOMAXPROCS']=value
    copy_before=dict(original);target=launcher.target_environment(original)
    require(target==dict(original,GOMAXPROCS='1') and original==copy_before,'target-only environment override preserves original mapping '+repr(value))
tree=ast.parse((P/'target_exec.py').read_text())
require(not any(isinstance(n,ast.Import) and any(a.name=='subprocess' for a in n.names) for n in ast.walk(tree)),'launcher imports no subprocess')
source_text=(P/'target_exec.py').read_text()
require('setsid' not in source_text and 'setpgid' not in source_text and 'os.execve(' in source_text,'exec replacement preserves existing process group')
for name in ('run_guarded_mocks.py','run_admission_regression.py','run_formatter_regression.py'):
    require("'os.exec'" in (P/name).read_text(),'explicit os.exec audit guard in '+name)
require(attempts==[],'zero actual exec/child attempts')
report={'status':'PASS_TARGET_LAUNCHER_ARGS_ENVIRONMENT_MOCKS_ONLY','checks':checks,'count':len(checks),'real_exec_or_process_attempts':attempts,'SDK_Go_Node_wrapper_target_executed':False,'host_environment_inherited2_target_copy1':True,'scope':'only private fake SDK runner and mocked execve; never executes fixture or SDK'}
for name in ('checks.json','stdout.raw'):(OUT/name).write_text(json.dumps(report,sort_keys=True,indent=2)+'\n')
(OUT/'stderr.raw').write_bytes(b'')
print(json.dumps({'run':str(OUT),'status':report['status'],'checks':len(checks),'children':len(attempts)}))
