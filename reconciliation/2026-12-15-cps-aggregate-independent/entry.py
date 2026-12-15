import importlib.util,json,os,shutil,sqlite3,subprocess,sys,tempfile
from pathlib import Path
r=Path(__file__).resolve().parent;s=r/'source/docs/protocols/conformance/aggregate_qualification.py'
spec=importlib.util.spec_from_file_location('pinned_aggregate',s);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
assert Path(m.__file__).resolve()==s
original_tmp=tempfile.TemporaryDirectory;original_run=subprocess.run
tempfile.TemporaryDirectory=lambda *a,**k:original_tmp(*a,**dict(k,delete=False))
calls=[]
def run(args,**kwargs):
 assert args[0]=='go' or Path(args[0]).name=='adapter',args
 kwargs.setdefault('capture_output',True)
 failure=None
 try:p=original_run(args,**kwargs)
 except subprocess.CalledProcessError as e:p=e;failure=e
 index=len(calls);n=r/'nested';n.mkdir(exist_ok=True)
 for label,value in [('stdout',p.stdout),('stderr',p.stderr)]:
  value=value or b'';value=value.encode() if isinstance(value,str) else value
  q=n/(str(index)+'.'+label);q.write_bytes(value);q.chmod(0o600)
 calls.append({'args':args,'exit':p.returncode,'race': '-race' in args})
 (r/'nested-calls.json').write_text(json.dumps(calls,indent=2)+'\n')
 if failure is not None:raise failure
 if Path(args[0]).name=='adapter':
  saved=n/('adapter-'+str(index));shutil.copyfile(args[0],saved)
  v=original_run(['go','version','-m',args[0]],capture_output=True,check=True,timeout=15)
  (n/('adapter-'+str(index)+'.metadata')).write_bytes(v.stdout)
  (n/('adapter-'+str(index)+'.metadata.stderr')).write_bytes(v.stderr)
  assert not v.stderr
 return p
subprocess.run=run
print(json.dumps({'python':sys.version.split()[0],'sqlite':sqlite3.sqlite_version,'import':str(s)}))
m.run()
assert len(calls)==4 and all(x['exit']==0 for x in calls)
