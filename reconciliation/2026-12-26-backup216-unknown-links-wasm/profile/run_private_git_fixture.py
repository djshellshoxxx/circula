"""Ordinary private Git fixture only. Never executes Go/Node/source/native fixtures."""
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
P=Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('q',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
root=P/'git-fixture-runs';root.mkdir(exist_ok=True)
i=1
while (root/('%03d'%i)).exists():i+=1
out=root/('%03d'%i);out.mkdir()
source=out/'module';shutil.copytree(P/'module',source)
env=q.host_environment()
env.update(GIT_DIR=str(source/'.git'),GIT_WORK_TREE=str(source),GIT_INDEX_FILE=str(source/'.git/index'),GIT_OPTIONAL_LOCKS='0',
GIT_AUTHOR_NAME='Source slice qualification',GIT_AUTHOR_EMAIL='qualification@invalid',GIT_COMMITTER_NAME='Source slice qualification',GIT_COMMITTER_EMAIL='qualification@invalid',GIT_AUTHOR_DATE='2026-12-26T00:00:00Z',GIT_COMMITTER_DATE='2026-12-26T00:00:00Z')
receipts=[]
def run(*command):
    if not command or command[0]!='git' or command[1] not in ('init','add','commit','status','rev-parse','show','write-tree'):raise RuntimeError('fixture permits only ordinary Git commands')
    result=subprocess.run(command,cwd=source,env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=30,check=False)
    n=len(receipts)
    for suffix,raw in (('stdout',result.stdout),('stderr',result.stderr)):(out/('%02d.%s.raw'%(n,suffix))).write_bytes(raw)
    receipts.append({'command':list(command),'cwd':str(source),'exit':result.returncode,'stdout_sha256':hashlib.sha256(result.stdout).hexdigest(),'stderr_sha256':hashlib.sha256(result.stderr).hexdigest()})
    (out/'receipts.json').write_text(json.dumps(receipts,indent=2)+'\n')
    q.require(result.returncode==0,'ordinary Git fixture command failed')
    return result.stdout.decode('utf-8')
q.R=type('Fixture',(),{'SOURCE':source,'run':staticmethod(run)})()
run('git','init');run('git','add','--',*q.MODULE_FILES);run('git','commit','-m','Private stdlib JS WASM source-slice qualification fixture')
binding=q.git_binding()
report={'status':'PASS_ORDINARY_PRIVATE_GIT_SOURCE_BINDING_ONLY','binding':binding,'source_inventory':q.inventory(source),'commands':len(receipts),'Go_Node_native_browser_wrapper_executed':False,'module_is_original_source_ancestry':False,'config_policy':'ordinary global/system config retained; existing GIT_CONFIG_GLOBAL/GIT_CONFIG_SYSTEM and XDG_CONFIG_HOME locations preserved without reading or printing config; no hook/signing bypass'}
(out/'checks.json').write_text(json.dumps(report,sort_keys=True,indent=2)+'\n')
print(json.dumps({'run':str(out),'report':report},indent=2))
