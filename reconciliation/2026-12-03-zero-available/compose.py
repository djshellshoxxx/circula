import argparse,pathlib,os,subprocess,hashlib,json,tempfile,sys
if sys.flags.optimize:raise RuntimeError('assertion-enabled Python required')
p=argparse.ArgumentParser();p.add_argument('--source',required=True);p.add_argument('--stage',choices=['red','green'],required=True);p.add_argument('--out',required=True);a=p.parse_args();src=pathlib.Path(a.source).resolve();q=pathlib.Path(__file__).resolve().parent;out=pathlib.Path(a.out);assert not out.exists();m=json.load(open(q/'source-manifest.json'))
env={k:v for k,v in os.environ.items() if not k.startswith('GIT_')};env.update(GIT_DIR=str(src/'.git'),GIT_WORK_TREE=str(src),GIT_OPTIONAL_LOCKS='0')
def git(*args,input=None,env=env):return subprocess.check_output(['git','-C',str(src),*args],input=input,env=env)
assert git('rev-parse','HEAD').decode().strip()==m['head'];assert git('rev-parse','HEAD^{tree}').decode().strip()==m['main_tree'];assert not git('diff','--cached','--name-only');metadata={p:(src/'.git'/p).read_bytes() for p in ['index','config','HEAD']}
patchnames=['base.patch','red.patch'] if a.stage=='red' else ['green.patch'];old=m['main_tree'] if a.stage=='red' else m['red_tree'];new=m[a.stage+'_tree'];patches=[]
for n in patchnames:
 b=(q/n).read_bytes();v=m['patches'][n];assert len(b)==v['bytes'] and hashlib.sha256(b).hexdigest()==v['sha256'];patches.append(b)
with tempfile.TemporaryDirectory(prefix='circula-compose-') as d:
 e=dict(env,GIT_INDEX_FILE=d+'/index')
 git('read-tree',m['head'],env=e)
 if a.stage=='red':assert not git('status','--porcelain')
 else:git('add','-A','--','.',env=e)
 assert git('write-tree',env=e).decode().strip()==old
 for b in patches:git('apply','--cached','--check','-',input=b,env=e);git('apply','--cached','-',input=b,env=e)
 assert git('write-tree',env=e).decode().strip()==new
 for b in reversed(patches):git('apply','--cached','--reverse','-',input=b,env=e)
 assert git('write-tree',env=e).decode().strip()==old
 for b in patches:git('apply','--check','-',input=b);git('apply','-',input=b)
 git('read-tree',m['head'],env=e);git('add','-A','--','.',env=e);assert git('write-tree',env=e).decode().strip()==new
assert all((src/'.git'/p).read_bytes()==b for p,b in metadata.items());assert hashlib.sha256((src/m['test_path']).read_bytes()).hexdigest()==m['test_sha256']
out.write_text(json.dumps({'stage':a.stage,'source_head':m['head'],'old_tree':old,'new_tree':new,'test_sha256':m['test_sha256'],'real_git_metadata_unchanged':True,'patches':{n:m['patches'][n] for n in patchnames}},indent=2)+'\n')
