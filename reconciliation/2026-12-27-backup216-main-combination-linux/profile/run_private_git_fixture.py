"""Fresh ordinary Git metadata fixture only. No Go/Node/SDK/source process execution."""
import hashlib, importlib.util, json, os
from pathlib import Path
import subprocess
P=Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('combo_git_fixture',P/'qualify.py');q=importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
runs=P/'private-git-runs';runs.mkdir(exist_ok=True)
i=1
while (runs/('%03d'%i)).exists():i+=1
out=runs/('%03d'%i);out.mkdir(mode=0o700)
source=out/'source';source.mkdir(mode=0o700)
for n in ('qualify.py','runtime.py','request.json'):(out/n).write_bytes((P/n).read_bytes())
env=q.host_environment();env.update(GIT_DIR=str((source/'.git').resolve()),GIT_WORK_TREE=str(source.resolve()),GIT_INDEX_FILE=str((source/'.git/index').resolve()),GIT_OPTIONAL_LOCKS='0',GIT_AUTHOR_NAME='Circula private metadata fixture',GIT_AUTHOR_EMAIL='qualification@invalid',GIT_COMMITTER_NAME='Circula private metadata fixture',GIT_COMMITTER_EMAIL='qualification@invalid',GIT_AUTHOR_DATE='2026-12-27T00:00:00Z',GIT_COMMITTER_DATE='2026-12-27T00:00:00Z')
assert not any(k in env for k in ('GIT_CONFIG_GLOBAL','GIT_CONFIG_NOSYSTEM'))
receipts=[]
def run(*command):
    if command[0]!='git' or command[1] not in ('init','add','commit','status','rev-parse','show','write-tree','ls-tree','checkout'):
        raise RuntimeError('fixture permits only bounded ordinary Git metadata commands')
    done=subprocess.run(command,cwd=source,env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=30,check=False)
    index=len(receipts)
    for suffix,raw in (('stdout',done.stdout),('stderr',done.stderr)):(out/('%03d.%s.raw'%(index,suffix))).write_bytes(raw)
    receipts.append({'command':list(command),'exit':done.returncode,'stdout_sha256':hashlib.sha256(done.stdout).hexdigest(),'stderr_sha256':hashlib.sha256(done.stderr).hexdigest()})
    (out/'receipts.json').write_text(json.dumps(receipts,indent=2)+'\n')
    q.require(done.returncode==0,'ordinary Git fixture command failed; no config/hook/signing bypass')
    return done.stdout.decode('utf-8')
q.R.SOURCE=source.resolve();q.R.run=run
run('git','init')
(source/'README.md').write_bytes(b'Private synthetic metadata fixture; no product ancestry.\n')
run('git','add','--','README.md');run('git','commit','-m','Private baseline metadata fixture')
parent=run('git','rev-parse','HEAD').strip();run('git','checkout','--detach',parent)
main_tree=run('git','write-tree').strip();baseline=q.leafmap('HEAD');q.source_binding(parent,main_tree,baseline)
(source/'qualification.txt').write_bytes(b'Private isolated candidate metadata.\n');run('git','add','--','qualification.txt');run('git','commit','-m','Private sole-parent candidate metadata fixture')
head=run('git','rev-parse','HEAD').strip();tree=run('git','write-tree').strip();leaves=q.leafmap('HEAD');bound=q.source_binding(head,tree,leaves,parent)
(source/'unexpected').write_bytes(b'guard')
try:q.source_binding(head,tree,leaves,parent)
except RuntimeError as exc:q.require('clean' in str(exc),'expected dirty/untracked refusal');dirty_rejected=True
else:raise RuntimeError('untracked source accepted')
(source/'unexpected').unlink();q.source_binding(head,tree,leaves,parent)
report={'status':'PASS_FRESH_ORDINARY_PRIVATE_GIT_METADATA_ONLY','commands':len(receipts),'parent':parent,'head':head,'tree':tree,'leaves':leaves,'manifest':bound,'dirty_untracked_rejected':dirty_rejected,'normal_global_system_config':True,'config_suppression':False,'hooks_signing_bypassed':False,'Go_Node_SDK_browser_wrapper_executed':False,'is_actual_main_ancestry':False,'is_full_combination_fixture':False}
(out/'checks.json').write_text(json.dumps(report,indent=2)+'\n');print(json.dumps({'run':str(out),'report':report},indent=2))
