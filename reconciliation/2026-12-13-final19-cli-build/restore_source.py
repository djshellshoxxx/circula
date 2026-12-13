import hashlib,json,os,subprocess,tarfile
from pathlib import Path
root=Path(__file__).resolve().parent;seed=root.parent/'native-ready-20261213/checkout';env=dict(os.environ,GIT_OPTIONAL_LOCKS='0')
ref='158b75d6e7ee9818055aaf7571238967cf54e824'
path='reconciliation/2026-12-12-released-repairs-combination/ux047-erasure-preparation-20261212/combined-qualification-20261212/qualification.tar.xz'
data=subprocess.check_output(['git','-C',str(seed),'show',ref+':'+path],env=env)
assert len(data)==300624 and hashlib.sha256(data).hexdigest()=='daa9f46b9651b0b2211a47235328b7134a5c24609dc8257f48b105dce2d449bb'
archive=root/'source-capsule.tar.xz';archive.write_bytes(data)
with tarfile.open(archive) as tf:
 members=tf.getmembers();assert len(members)==24 and len({m.name for m in members})==24
 assert all(m.isfile() and not Path(m.name).is_absolute() and '..' not in Path(m.name).parts for m in members)
 tf.extractall(root/'source-capsule',filter='data')
patches=[p for p in (root/'source-capsule').rglob('*') if p.is_file() and hashlib.sha256(p.read_bytes()).hexdigest()=='7f12515e94f449e7e56849f332e16f76dfaf9644374bd6ec55299d03ac7353d6']
assert len(patches)==1 and patches[0].stat().st_size==122729
wt=root/'checkout';assert not wt.exists()
subprocess.run(['git','clone','--shared','--no-checkout',str(seed),str(wt)],env=env,check=True,timeout=120)
env.update(GIT_DIR=str(wt/'.git'),GIT_WORK_TREE=str(wt))
def git(*a):return subprocess.check_output(['git',*a],cwd=wt,env=env)
subprocess.run(['git','checkout','--detach','29a2a2714bf426e642245fa445b905baaa4a36a9'],cwd=wt,env=env,check=True)
assert not git('status','--porcelain').strip()
subprocess.run(['git','apply','--index',str(patches[0])],cwd=wt,env=env,check=True)
tree=git('write-tree').decode().strip();assert tree=='ce870720d97f9cce7f9b83082bac952b60766010'
paths=git('diff','--cached','--name-only').decode().splitlines();assert len(paths)==19
assert len(git('ls-files','-z').split(b'\0'))-1==2281
assert not git('diff','--name-only').strip()
result={'base':'29a2a2714bf426e642245fa445b905baaa4a36a9','tree':tree,'tracked_files':2281,'changed_paths':paths,'patch_applied_once':True,'capsule_sha256':hashlib.sha256(data).hexdigest(),'patch_sha256':hashlib.sha256(patches[0].read_bytes()).hexdigest(),'patch_bytes':122729,'limits':'NEW source reconstruction from published application aid, not recovery/reparse of old original private raw evidence. No product commit/ref or runtime.'}
(root/'source-result.json').write_text(json.dumps(result,indent=2)+'\n');print(json.dumps(result))
