"""Read-only native Windows observation of fixed source plus one guarded test patch."""
from pathlib import Path
import hashlib,json,os,platform,subprocess,sys,time
SOURCE=Path(sys.argv[1]).resolve();PATCH=Path(sys.argv[2]).resolve();OUT=Path(sys.argv[3]).resolve();OUT.mkdir(parents=True,exist_ok=True)
HEAD='15733e653554c9d189a1055d4699c44a05ab1b01';TREE='b0ab3d2a7c74dd771083ae2f57dffbf47e959028';PREPARED='970d07dc8da493094dbef5f797f48ff45134b372';TARGET='cmd/circula/password_denylist_test.go';PKG='github.com/djshellshoxxx/circula/cmd/circula'
env={k:v for k,v in os.environ.items() if not k.upper().startswith('GIT_')};env.pop('CIRCULA_TEST_DENYLIST_FAILS_CLOSED_PATH',None);env.update(GOTOOLCHAIN='local',GOFLAGS='-p=2 -mod=readonly',GOMAXPROCS='2',GOMEMLIMIT='768MiB')
bound=dict(env,GIT_DIR=str(SOURCE/'.git'),GIT_WORK_TREE=str(SOURCE));receipt={'platform':platform.platform(),'source':HEAD,'tree':TREE,'prepared_tree':PREPARED,'scope':'Complete actual CLI compilation; only password-denylist fixtures executed; no fullCLI/fullproject/platform-main acceptance.'}
def capture(args,scope=bound):
 r=subprocess.run(args,cwd=SOURCE,env=scope,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=180);assert r.returncode==0,r.stderr.decode(errors='replace');return r.stdout

def build(name):
 exe=OUT/(name+'.test.exe');cmd=['go','test','-c','-buildvcs=true','-o',str(exe),'./cmd/circula'];start=time.monotonic()
 with (OUT/(name+'-compile.log')).open('wb') as f:r=subprocess.run(cmd,cwd=SOURCE,env=bound,stdout=f,stderr=subprocess.STDOUT,timeout=900)
 receipt[name+'_compile']={'command':cmd,'exit':r.returncode,'seconds':time.monotonic()-start};assert r.returncode==0
 info=capture(['go','version','-m',str(exe)]).decode();(OUT/(name+'-build-info.txt')).write_text(info,encoding='utf-8');assert 'vcs.revision='+HEAD in info and 'GOOS=windows' in info
 assert 'vcs.modified='+('false' if name=='baseline' else 'true') in info
 receipt[name+'_binary']={'bytes':exe.stat().st_size,'sha256':hashlib.sha256(exe.read_bytes()).hexdigest()};return exe

def execute(name,exe,pattern):
 cmd=['go','tool','test2json','-t','-p',PKG,str(exe),'-test.v=test2json','-test.run='+pattern,'-test.timeout=5m'];start=time.monotonic()
 with (OUT/(name+'.jsonl')).open('wb') as f:r=subprocess.run(cmd,cwd=SOURCE,env=env,stdout=f,stderr=subprocess.STDOUT,timeout=360)
 lines=(OUT/(name+'.jsonl')).read_text(encoding='utf-8').splitlines();events=[json.loads(x) for x in lines];summary={'command':cmd,'exit':r.returncode,'seconds':time.monotonic()-start,'named_pass':sum(x.get('Action')=='pass' and bool(x.get('Test')) for x in events),'named_fail':sum(x.get('Action')=='fail' and bool(x.get('Test')) for x in events),'named_skip':sum(x.get('Action')=='skip' and bool(x.get('Test')) for x in events)};receipt[name+'_tests']=summary;return summary,''.join(x.get('Output','') for x in events)
try:
 assert sys.platform=='win32','Native Windows execution required'
 assert capture(['git','rev-parse','HEAD']).decode().strip()==HEAD
 assert capture(['git','rev-parse','HEAD^{tree}']).decode().strip()==TREE
 assert capture(['git','status','--porcelain'])==b''
 original=capture(['git','show','HEAD:'+TARGET]);assert hashlib.sha256(original).hexdigest()=='92b23505edc8a32fcbf7909e94d28776f1a2cd8f2e28d6a15805abe07288679a'
 assert (SOURCE/TARGET).read_bytes().replace(b'\r\n',b'\n')==original
 # Checkout may convert the evidence patch to CRLF; guard the immutable Git blob.
 patch_bytes=capture(['git','-C',str(PATCH.parent),'show','HEAD:reconciliation/2026-12-03-main15733-qualification/repair.patch'],env)
 assert hashlib.sha256(patch_bytes).hexdigest()=='04d227e90ca224047e80465fa55544ff15eacb061f0785c57e998c7c879915f5'
 checked_out_patch=PATCH.read_bytes();assert checked_out_patch.replace(b'\r\n',b'\n')==patch_bytes
 receipt['patch_binding']={'canonical_sha256':hashlib.sha256(patch_bytes).hexdigest(),'checkout_sha256':hashlib.sha256(checked_out_patch).hexdigest(),'checkout_newlines_converted':checked_out_patch!=patch_bytes}
 PATCH=OUT/'guarded-repair.patch';PATCH.write_bytes(patch_bytes)
 assert capture(['go','env','GOVERSION']).decode().strip()=='go1.26.11'
 assert Path(capture(['go','env','GOMOD']).decode().strip()).resolve()==SOURCE/'go.mod'
 receipt['go_env']=capture(['go','env','GOMOD','GOVERSION','GOOS','GOARCH']).decode()
 baseline=build('baseline');result,output=execute('baseline',baseline,'^TestPasswordDenylistFailsClosed$')
 if result['exit']==0:
  assert result['named_pass']==1 and result['named_fail']==0 and result['named_skip']==0;receipt['baseline_observation']='Passed in this execution; original hosted cleanup failure remains historical, no same-run defect red claimed.'
 else:
  assert result['named_fail']==1 and result['named_pass']==0 and result['named_skip']==0 and 'TempDir RemoveAll cleanup' in output and 'being used by another process' in output;receipt['baseline_observation']='Native original cleanup failure reproduced.'
 # Apply in a private index: Git's Windows worktree EOL conversion must not
 # alter the canonical patch/result identity used for this qualification.
 index=dict(bound,GIT_INDEX_FILE=str(OUT/'qualification.index'))
 capture(['git','read-tree','HEAD'],index)
 capture(['git','apply','--cached','--check',str(PATCH)],index)
 capture(['git','apply','--cached',str(PATCH)],index)
 assert capture(['git','diff','--cached','--name-only'],index).decode().splitlines()==[TARGET]
 assert capture(['git','write-tree'],index).decode().strip()==PREPARED
 prepared=capture(['git','show',':'+TARGET],index)
 assert hashlib.sha256(prepared).hexdigest()=='b87a5a18c65e41cae1e3e0d8a20c023f9d7d968f918e7db823876cafd5d50cc5'
 (SOURCE/TARGET).write_bytes(prepared)
 assert (SOURCE/TARGET).read_bytes()==prepared
 assert capture(['git','diff','--name-only']).decode().splitlines()==[TARGET]
 patched=build('patched');result,_=execute('patched',patched,'^TestPasswordDenylist')
 assert result['exit']==0 and result['named_pass']==5 and result['named_fail']==0 and result['named_skip']==0
 assert capture(['git','diff','--name-only']).decode().splitlines()==[TARGET]
 assert capture(['git','diff','--exit-code','--','go.mod','go.sum'])==b''
 receipt['qualified_selected_native_windows']=True
except BaseException as exc:
 receipt['error']=repr(exc);raise
finally:
 (OUT/'receipt.json').write_text(json.dumps(receipt,indent=2)+'\n',encoding='utf-8')
