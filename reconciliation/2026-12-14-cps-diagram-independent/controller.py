import hashlib,json,os,re,signal,subprocess,sys,time
from pathlib import Path
from xml.etree import ElementTree as ET
root=Path(__file__).resolve().parent
source=root/'source';out=root/'execution';out.mkdir(exist_ok=False);(out/'raw').mkdir()
env=dict(os.environ,PYTHONDONTWRITEBYTECODE='1',PYTHONNOUSERSITE='1',PYTHONPATH=str(source/'conformance'))
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def manifest():return {str(p.relative_to(source)):sha(p) for p in sorted(source.rglob('*')) if p.is_file()}
expected=json.loads((root/'source-manifest.json').read_text())
assert manifest()=={x['path']:x['sha256'] for x in expected}
before=manifest();controller_hash=sha(Path(__file__))
def resources():
 s=os.statvfs(root);m=int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024
 return {'disk_free':s.f_bavail*s.f_frsize,'host_memory_available':m}
def interrupted(sig,frame):raise SystemExit(128+sig)
for sig in (signal.SIGTERM,signal.SIGHUP):signal.signal(sig,interrupted)
receipts=[]
def run(name,args,data=None):
 r=resources();assert r['disk_free']>=1073741824 and r['host_memory_available']>=3758096384
 minimum=dict(r);start=time.monotonic();reason=None;c=None;absent=False
 stdout=out/'raw'/(name+'.stdout');stderr=out/'raw'/(name+'.stderr')
 # Known small synthetic DOT blocks only; use an owned input file, no pipe buffering.
 inp=out/(name+'.input')
 if data is not None:inp.write_bytes(data)
 with stdout.open('wb') as o,stderr.open('wb') as e:
  os.chmod(stdout,0o600);os.chmod(stderr,0o600)
  stream=inp.open('rb') if data is not None else open(os.devnull,'rb')
  try:
   c=subprocess.Popen(args,cwd=source,env=env,stdin=stream,stdout=o,stderr=e,start_new_session=True)
   while c.poll() is None:
    r=resources();minimum={k:min(minimum[k],r[k]) for k in r}
    if r['disk_free']<536870912 or r['host_memory_available']<2147483648:reason='resource_abort'
    if time.monotonic()-start>60:reason='deadline'
    if reason:break
    time.sleep(1)
  finally:
   stream.close()
   if c is not None:
    if c.poll() is None:
     try:os.killpg(c.pid,signal.SIGKILL)
     except ProcessLookupError:pass
    rc=c.wait(timeout=10)
    try:os.killpg(c.pid,signal.SIGKILL)
    except ProcessLookupError:pass
    end=time.monotonic()+5
    while time.monotonic()<end:
     try:os.killpg(c.pid,0)
     except ProcessLookupError:absent=True;break
     time.sleep(.1)
 receipt={'name':name,'args':args,'exit_code':rc,'reason':reason,'seconds':time.monotonic()-start,'minimum_observed':minimum,'process_group_absent_in_namespace':absent,'stdout_bytes':stdout.stat().st_size,'stderr_bytes':stderr.stat().st_size,'stdout_sha256':sha(stdout),'stderr_sha256':sha(stderr)}
 receipts.append(receipt);(out/'receipts.json').write_text(json.dumps(receipts,indent=2)+'\n');print(json.dumps(receipt),flush=True)
 assert rc==0 and reason is None and absent
 return stdout.read_bytes(),stderr.read_bytes()
try:
 binding,err=run('python-binding',[sys.executable,'-B','-c',"import sys,reference,json,importlib.metadata as m;from pathlib import Path;assert Path(reference.__file__).resolve()==Path('conformance/reference.py').resolve();print(json.dumps({'python':sys.version.split()[0],'reference':str(Path(reference.__file__).resolve()),'jsonschema':m.version('jsonschema'),'referencing':m.version('referencing')}))"])
 assert not err
 (out/'environment.json').write_bytes(binding)
 stdout,stderr=run('diagram-tests',[sys.executable,'-B','conformance/diagram_qualification.py'])
 assert not stdout and b'Ran 5 tests' in stderr and stderr.rstrip().endswith(b'OK')
 names=re.findall(rb'^(test_[a-z_]+) \(__main__\.DiagramTests\.\1\) \.\.\. ok$',stderr,re.M)
 assert len(names)==5 and len(set(names))==5
 version,err=run('graphviz-version',['/usr/bin/dot','-V'])
 (out/'graphviz-version.txt').write_bytes(version+err)
 blocks=re.findall(r'## (\w+)\n.*?```dot\n(.*?)\n```',(source/'GENERATED-DIAGRAMS.md').read_text(),re.S)
 inventory={'architecture':(9,7),'controller':(11,14),'settlement':(6,7),'transaction':(8,10)}
 assert len(blocks)==4 and {name for name,_ in blocks}==set(inventory)
 rendered=[]
 for name,block in blocks:
  svg,err=run('dot-'+name,['/usr/bin/dot','-Tsvg'],block.encode())
  assert not err
  tree=ET.fromstring(svg);nodes=sum(x.get('class')=='node' for x in tree.iter());edges=sum(x.get('class')=='edge' for x in tree.iter())
  assert (nodes,edges)==inventory[name]
  rendered.append({'graph':name,'nodes':nodes,'edges':edges})
 (out/'result.json').write_text(json.dumps({'head':'fae35424097d4d1717d71bd5f023ef49f0ff8b83','test_methods':[x.decode() for x in names],'tests':5,'dot_graphs':rendered,'pass':True,'limits':'Independent Python3.12+Graphviz qualification only. Mermaidtext notrendered; no Go/fullCPS/CI/formal/protocoladoption/activation.'},indent=2)+'\n')
finally:
 after=manifest();guards={'source_equal':before==after,'source_files':len(after),'controller_equal':controller_hash==sha(Path(__file__))}
 (out/'guards.json').write_text(json.dumps(guards,indent=2)+'\n')
 assert guards['source_equal'] and guards['controller_equal']
