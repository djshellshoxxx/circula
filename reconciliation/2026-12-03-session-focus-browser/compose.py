import argparse,hashlib,json,os,pathlib,subprocess,tempfile,sys
if sys.flags.optimize: raise RuntimeError("assertion-enabled Python required")
p=argparse.ArgumentParser();p.add_argument('--source',required=True);p.add_argument('--out',required=True);a=p.parse_args();src=pathlib.Path(a.source).resolve();qa=pathlib.Path(__file__).parent;out=pathlib.Path(a.out);assert not out.exists()
env={k:v for k,v in os.environ.items() if not k.startswith('GIT_')}
env.update(GIT_DIR=str(src/'.git'),GIT_WORK_TREE=str(src),GIT_OPTIONAL_LOCKS='0')
def git(*args,input=None,env=env):return subprocess.check_output(['git','-C',str(src),*args],input=input,env=env)
head=git('rev-parse','HEAD').decode().strip();assert head=='15733e653554c9d189a1055d4699c44a05ab1b01';assert not git('status','--porcelain');main='b0ab3d2a7c74dd771083ae2f57dffbf47e959028';final='ebb6efd520d43aa0224870eb000a921f0b7c6974';assert git('rev-parse','HEAD^{tree}').decode().strip()==main
patch=(qa/'complete-main-code.patch').read_bytes();assert len(patch)==53206 and hashlib.sha256(patch).hexdigest()=='f307a42b25b1a8509981cbe5790b7d2cecc84a40665e77e5dda0183332af6f12'
index=(src/'.git/index').read_bytes()
with tempfile.TemporaryDirectory() as d:
 e=dict(env,GIT_INDEX_FILE=d+'/index')
 git('read-tree',main,env=e);git('apply','--cached','--check','-',input=patch,env=e);git('apply','--cached','-',input=patch,env=e);assert git('write-tree',env=e).decode().strip()==final
 paths=git('diff-tree','--no-commit-id','--name-only','-r',main,final).decode().splitlines();assert len(paths)==14
 git('apply','--cached','--reverse','-',input=patch,env=e);assert git('write-tree',env=e).decode().strip()==main
 git('apply','--check','-',input=patch);git('apply','-',input=patch)
 git('read-tree',main,env=e);git('add','-A','--','.',env=e);assert git('write-tree',env=e).decode().strip()==final
assert (src/'.git/index').read_bytes()==index;assert git('rev-parse','HEAD').decode().strip()==head
out.write_text(json.dumps({'head':head,'main_tree':main,'prepared_tree':final,'paths':paths,'index_unchanged':True,'patch_sha256':hashlib.sha256(patch).hexdigest()},indent=2)+'\n')
