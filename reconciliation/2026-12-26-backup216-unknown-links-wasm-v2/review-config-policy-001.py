"""Explicit unsuppressed ordinary Git configuration checks; no config reads."""
import ast
import importlib.util
import json
from pathlib import Path
from types import SimpleNamespace
import sys
from unittest import mock
R=Path(__file__).resolve().parent;P=R/'profile';checks=[];attempts=[]
sys.dont_write_bytecode=True
def audit(event,args):
    if event in {'subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event);raise RuntimeError('no child permitted')
sys.addaudithook(audit)
spec=importlib.util.spec_from_file_location('independent_config_review',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
def check(value,label):
    if not value:raise AssertionError(label)
    checks.append(label)
base={'PATH':'/synthetic/path','HOME':'/synthetic/home','LANG':'C','XDG_CONFIG_HOME':'/synthetic/xdg','GIT_CONFIG_GLOBAL':'/synthetic/global','GIT_CONFIG_SYSTEM':'/synthetic/system','GIT_CONFIG_NOSYSTEM':'1','GIT_CONFIG_COUNT':'1','GIT_CONFIG_KEY_0':'core.hooksPath','GIT_CONFIG_VALUE_0':'/dev/null','GIT_CONFIG_PARAMETERS':'-c commit.gpgsign=false','PRIVATE_SECRET':'unrelated'}
with mock.patch.dict(q.os.environ,base,clear=True):
    env=q.host_environment()
    check(set(env)=={'PATH','HOME','LANG','XDG_CONFIG_HOME','GIT_CONFIG_GLOBAL','GIT_CONFIG_SYSTEM'},'host environment retains only normal process and existing Git config locations')
    for key in ('HOME','XDG_CONFIG_HOME','GIT_CONFIG_GLOBAL','GIT_CONFIG_SYSTEM'):check(env[key]==base[key],'existing config location preserved unchanged: '+key)
    runtime=SimpleNamespace(interrupted=lambda *args: None)
    with mock.patch.object(q,'load_runtime',return_value=runtime),mock.patch.object(q.sys,'platform','linux'),mock.patch.object(q.platform,'machine',return_value='x86_64'),mock.patch.object(q.signal,'signal'):
        q.configure_runtime(R/'review-synthetic-no-files')
    for key in ('HOME','XDG_CONFIG_HOME','GIT_CONFIG_GLOBAL','GIT_CONFIG_SYSTEM'):check(runtime.ENV[key]==base[key],'qualification runtime retains existing config location: '+key)
    for key in ('GIT_CONFIG_NOSYSTEM','GIT_CONFIG_COUNT','GIT_CONFIG_KEY_0','GIT_CONFIG_VALUE_0','GIT_CONFIG_PARAMETERS','PRIVATE_SECRET'):check(key not in runtime.ENV,'qualification refuses injected suppression/config values: '+key)
with mock.patch.dict(q.os.environ,{'PATH':'/synthetic/path','HOME':'/synthetic/home'},clear=True):
    check(q.host_environment()=={'PATH':'/synthetic/path','HOME':'/synthetic/home'},'absent config location remains absent; no replacement or suppression inserted')
for name in ('qualify.py','run_private_git_fixture.py'):
    source=(P/name).read_text();tree=ast.parse(source)
    check(('R.ENV = host_environment()' if name=='qualify.py' else 'env=q.host_environment()') in source,'same ordinary environment helper used: '+name)
    for node in ast.walk(tree):
        if isinstance(node,ast.Call):
            for keyword in node.keywords:
                check(keyword.arg not in {'GIT_CONFIG_GLOBAL','GIT_CONFIG_SYSTEM','GIT_CONFIG_NOSYSTEM','GIT_CONFIG_COUNT','GIT_CONFIG_PARAMETERS'},'no explicit config suppression assignment: '+name+':'+str(node.lineno)+':'+str(keyword.arg))
    strings=[node.value for node in ast.walk(tree) if isinstance(node,ast.Constant) and isinstance(node.value,str)]
    for bad in ('--no-verify','--no-gpg-sign','commit.gpgsign=false','core.hooksPath=/dev/null','GIT_CONFIG_NOSYSTEM','GIT_CONFIG_COUNT','GIT_CONFIG_PARAMETERS'):
        check(not any(bad in value for value in strings),'no hook/signing/config bypass literal '+bad+' in '+name)
fixture=json.loads((R.parent/'circula-backup216-unknown-links-wasm-20261226/profile/git-fixture-runs/002/checks.json').read_text())
check(fixture['status']=='PASS_ORDINARY_PRIVATE_GIT_SOURCE_BINDING_ONLY' and 'ordinary global/system config retained' in fixture['config_policy'],'fresh normal-config ordinary Git fixture passed separately')
check(not attempts,'zero process attempts in explicit config mocks')
report={'status':'PASS_UNSUPPRESSED_ORDINARY_GIT_CONFIG_SOURCE_AND_MOCKS','check_count':len(checks),'checks':checks,'real_child_attempts':attempts,'config_contents_read_or_printed':False,'target_executed':False}
with (R/'review-config-policy-001.json').open('x') as out:json.dump(report,out,indent=2);out.write('\n')
print(json.dumps({'status':report['status'],'check_count':len(checks),'real_child_attempts':attempts}))
