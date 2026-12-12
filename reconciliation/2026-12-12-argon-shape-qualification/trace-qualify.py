from pathlib import Path
import os, json, hashlib, subprocess, signal, time

ROOT = Path('/workspace/scratch/95ea9c3691cf/argon-shape-20261212')
CO = ROOT/'checkout'
SDK = ROOT.parent/'oracle-native-20261211/sdk/go'
assert json.loads((ROOT/'native/result.json').read_text())['status'] == 'complete'
os.umask(0o077)
OUT = ROOT/'trace-native'
OUT.mkdir(mode=0o700, exist_ok=False)
private = json.loads((ROOT.parent/'oracle-native-20261211/environment.json').read_text())
env = {k:private[k] for k in ['HOME','PATH','LANG','CC','GOCACHE','GOMODCACHE','GOPATH','GOPROXY','GOSUMDB','HTTP_PROXY','HTTPS_PROXY','ALL_PROXY','NO_PROXY','http_proxy','https_proxy','all_proxy','no_proxy'] if k in private}
del private
assert env['GOSUMDB'] == 'sum.golang.org'
env.update(GOROOT=str(SDK), GIT_DIR=str(CO/'.git'), GIT_WORK_TREE=str(CO), GIT_CONFIG_GLOBAL='/dev/null', GIT_CONFIG_NOSYSTEM='1', GIT_OPTIONAL_LOCKS='0', GOWORK='off', GOENV='off', GOFLAGS='', GOTOOLCHAIN='local', CGO_ENABLED='1', GOMAXPROCS='2', GOMEMLIMIT='1GiB', GOGC='50', TMPDIR=str(OUT))
digest = lambda b: hashlib.sha256(b).hexdigest()
binding_raw = (ROOT/'native-bindings.json').read_bytes()
assert digest(binding_raw) == '5ad5081abb3e2def9cc9a92c5d0af5edf611b3e8fd1a8d888a985fcc24eb2c4f'
assert digest((SDK/'bin/go').read_bytes()) == '1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f'
binding = json.loads(binding_raw)
before = {p:digest((CO/p).read_bytes()) for p in binding['postimages']}
assert before == binding['postimages']
git_before = {p:digest((CO/'.git'/p).read_bytes()) for p in ['HEAD','index','config']}
doc_before = digest((CO/'docs/TRACEABILITY.md').read_bytes())
base = [str(SDK/'bin/go'),'run','-buildvcs=true','-mod=readonly','-p=1','./scripts/traceability','-root',str(CO)]
generated = ROOT/'generated-TRACEABILITY.md'
assert not generated.exists()
receipts = []
for name, args, expected, marker in [
    ('old-check',['-check','-o',str(CO/'docs/TRACEABILITY.md')],1,b'is out of date'),
    ('generate',['-head','29a2a27','-o',str(generated)],0,b'traceability: wrote'),
    ('new-check',['-check','-o',str(generated)],0,b'is up to date'),
]:
    start = time.monotonic()
    proc = subprocess.Popen(base+args,cwd=CO,env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,start_new_session=True)
    expired = False
    try:
        stdout,stderr = proc.communicate(timeout=120)
    except subprocess.TimeoutExpired:
        expired = True
        try: os.killpg(proc.pid,signal.SIGKILL)
        except ProcessLookupError: pass
        stdout,stderr = proc.communicate(timeout=10)
    try:
        os.killpg(proc.pid,0)
        absent = False
    except ProcessLookupError:
        absent = True
    if not absent:
        try: os.killpg(proc.pid,signal.SIGKILL)
        except ProcessLookupError: pass
        for _ in range(20):
            try: os.killpg(proc.pid,0)
            except ProcessLookupError:
                absent = True
                break
            time.sleep(.05)
    for suffix,data in [('stdout',stdout),('stderr',stderr)]:
        (OUT/(name+'.'+suffix)).write_bytes(data)
    receipts.append({'name':name,'argv':base+args,'exit':proc.returncode,'seconds':round(time.monotonic()-start,3),'stdout_bytes':len(stdout),'stderr_bytes':len(stderr),'stdout_sha256':digest(stdout),'stderr_sha256':digest(stderr),'timed_out':expired,'owned_group_absent_current_namespace':absent})
    (OUT/'receipts.json').write_text(json.dumps(receipts,indent=2)+'\n')
    assert not expired and absent and proc.returncode == expected and not stdout and marker in stderr
    print(json.dumps({'phase':name,'exit':proc.returncode}),flush=True)
assert before == {p:digest((CO/p).read_bytes()) for p in before}
assert git_before == {p:digest((CO/'.git'/p).read_bytes()) for p in git_before}
assert doc_before == digest((CO/'docs/TRACEABILITY.md').read_bytes())
(OUT/'result.json').write_text(json.dumps({'status':'complete','generated_sha256':digest(generated.read_bytes()),'generated_bytes':generated.stat().st_size,'source_seven_unchanged':True,'git_metadata_unchanged':True,'original_doc_unchanged':True,'citation_inventory_only':True},indent=2)+'\n')
