import argparse,hashlib,json,os,pathlib,re,signal,subprocess,tempfile,time,shutil,sys
if sys.flags.optimize: raise RuntimeError("assertion-enabled Python required")
p=argparse.ArgumentParser();p.add_argument('--source',required=True);p.add_argument('--binary',required=True);p.add_argument('--chromium',required=True);p.add_argument('--out',required=True);a=p.parse_args();src=pathlib.Path(a.source).resolve();qa=pathlib.Path(__file__).parent;out=pathlib.Path(a.out).resolve();assert not out.exists();out.mkdir(mode=0o700)
assert not os.environ.get('NODE_OPTIONS');assert not (src/'e2e/.state').exists()
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def source():
 env=dict(os.environ,GIT_OPTIONAL_LOCKS='0')
 for k in list(env):
  if k.startswith('GIT_') and k!='GIT_OPTIONAL_LOCKS':del env[k]
 def git(*args):return subprocess.check_output(['git','-C',str(src),*args],env=env)
 assert git('rev-parse','HEAD').decode().strip()=='15733e653554c9d189a1055d4699c44a05ab1b01'
 with tempfile.TemporaryDirectory(prefix='fx-index-') as ix:
  checkenv=dict(env,GIT_INDEX_FILE=ix+'/index')
  def indexed(*args):return subprocess.check_output(['git','-C',str(src),*args],env=checkenv)
  indexed('read-tree','HEAD');indexed('add','-A','--','.')
  assert indexed('write-tree').decode().strip()=='ebb6efd520d43aa0224870eb000a921f0b7c6974'
 files=git('ls-files','-z').decode().split('\0')+git('ls-files','--others','--exclude-standard','-z').decode().split('\0')
 return {'head':git('rev-parse','HEAD').decode().strip(),'index':sha(src/'.git/index'),'config':sha(src/'.git/config'),'files':{n:sha(src/n) for n in sorted(set(files)-{''})}}
before=source();assert sha(src/'internal/web/static/app.js')=='8b3b297e4977067ed6bfcf5c37cf6884f84274e3e7747ef1f67976027ce56da3'
proc=None;cleanup=False;result=None;logs=b'';code=None;t=time.monotonic()
root=None
try:
 root=pathlib.Path(tempfile.mkdtemp(prefix='fx-',dir='/tmp'));root.chmod(0o700);assert len(str(root/'tmp/org.chromium.Chromium.XXXXXX/SingletonSocket').encode())<=80
 for n in ['tmp','cache','config']:(root/n).mkdir(mode=0o700)
 env=dict(os.environ,TMPDIR=str(root/'tmp'),XDG_CACHE_HOME=str(root/'cache'),XDG_CONFIG_HOME=str(root/'config'),CIRCULA_BIN=str(pathlib.Path(a.binary).resolve()))
 for k in list(env):
  if k.startswith('GIT_'):del env[k]
 args=['node',str(qa/'run-focus.cjs'),'--source',str(src),'--chromium',str(pathlib.Path(a.chromium).resolve()),'--out',str(root/'result.json')]
 proc=subprocess.Popen(args,cwd=src,env=env,start_new_session=True,stdout=subprocess.PIPE,stderr=subprocess.STDOUT)
 try:logs,_=proc.communicate(timeout=300)
 except subprocess.TimeoutExpired:
  os.killpg(proc.pid,signal.SIGTERM)
  try:logs,_=proc.communicate(timeout=35)
  except subprocess.TimeoutExpired:os.killpg(proc.pid,signal.SIGKILL);logs,_=proc.communicate(timeout=5)
 code=proc.returncode
 if (root/'result.json').exists():result=json.loads((root/'result.json').read_text())
finally:
 if proc:
  for sig in [signal.SIGTERM,signal.SIGKILL]:
   try:os.killpg(proc.pid,sig)
   except ProcessLookupError:break
   time.sleep(0.2)
  try:os.killpg(proc.pid,0);cleanup=False
  except ProcessLookupError:cleanup=True
 if root is not None:shutil.rmtree(root)
after=source();assert not (src/'e2e/.state').exists()
text=logs.decode(errors='replace')
for secret in ['correct horse battery staple','e2e-setup-secret-0123456789abcdef']:text=text.replace(secret,'[REDACTED]')
text=re.sub(r'(?i)(cookie|authorization|csrf|token)([\s:="\x27]+)[^\s\n]+',r'\1\2[REDACTED]',text)
text=re.sub(r'(https?://[^\s?]+)\?[^\s]+',r'\1?[REDACTED]',text)
(out/'process.log').write_text(text)
receipt={'exit':code,'seconds':time.monotonic()-t,'result':result,'source_before':before,'source_after':after,'source_unchanged':before==after,'binary_sha256':sha(pathlib.Path(a.binary)),'chromium_sha256':sha(pathlib.Path(a.chromium)),'known_process_group_absent':cleanup,'private_tmp_removed':root is not None and not root.exists(),'limits':'Native Chrome/real GoHTTP with controlled client clock and response overlays. Not server clock/session-auth expiry, full suite, screen reader or formal/main qualification. Detached browser absence relies on Playwright+host cleanup.'}
receipt['diagnostics']={'process.log':{'kind':'redacted-derived, not original raw log','bytes':len(text.encode()),'sha256':hashlib.sha256(text.encode()).hexdigest()}}
receipt['accepted']=code==0 and bool(result and result.get('accepted')) and before==after and cleanup and root is not None and not root.exists()
(out/'receipt.json').write_text(json.dumps(receipt,indent=2)+'\n');print(json.dumps({'accepted':receipt['accepted'],'exit':code,'source_unchanged':before==after,'cleanup':cleanup}));raise SystemExit(0 if receipt['accepted'] else 1)
