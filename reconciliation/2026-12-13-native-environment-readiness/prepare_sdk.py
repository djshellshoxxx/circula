import hashlib, json, os, subprocess, tarfile, time, urllib.request
from pathlib import Path

root = Path(__file__).resolve().parent
original = root.parent / 'circula'
def original_guard():
    git_env = dict(os.environ, GIT_OPTIONAL_LOCKS='0')
    status = subprocess.check_output(['git','-C',str(original),'status','--porcelain=v1','-z'],env=git_env)
    paths = [p[3:].decode() for p in status.split(b'\0') if p]
    return {'head':subprocess.check_output(['git','-C',str(original),'rev-parse','HEAD'],text=True,env=git_env).strip(),
            'index_sha256':hashlib.sha256((original/'.git/index').read_bytes()).hexdigest(),
            'status_sha256':hashlib.sha256(status).hexdigest(),
            'dirty_files':{p:hashlib.sha256((original/p).read_bytes()).hexdigest() for p in paths}}
before = original_guard()
(root/'original-before.json').write_text(json.dumps(before,indent=2)+'\n')
s = os.statvfs(root)
assert s.f_bavail*s.f_frsize >= 1073741824
mem = int(next(x.split()[1] for x in open('/proc/meminfo') if x.startswith('MemAvailable:')))*1024
assert mem >= 3758096384
with urllib.request.urlopen('https://go.dev/dl/?mode=json&include=all',timeout=20) as response:
    manifest = json.load(response)
release = next(x for x in manifest if x['version']=='go1.26.12')
entry = next(x for x in release['files'] if x['filename']=='go1.26.12.linux-amd64.tar.gz')
(root/'official-sdk-entry.json').write_text(json.dumps(entry,indent=2)+'\n')
archive = root / entry['filename']
assert not archive.exists()
started = time.monotonic()
digest = hashlib.sha256()
size = 0
with urllib.request.urlopen('https://go.dev/dl/'+entry['filename'],timeout=20) as response, archive.open('xb') as output:
    while chunk := response.read(1048576):
        assert time.monotonic()-started < 180
        output.write(chunk);digest.update(chunk);size += len(chunk)
    output.flush();os.fsync(output.fileno())
assert size==entry['size'] and digest.hexdigest()==entry['sha256']
sdk = root/'sdk'
sdk.mkdir()
with tarfile.open(archive) as tf:
    assert all(m.name=='go' or m.name.startswith('go/') for m in tf.getmembers())
    tf.extractall(sdk,filter='data')
binary = sdk/'go/bin/go'
binary_hash = hashlib.sha256(binary.read_bytes()).hexdigest()
assert binary_hash=='1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f'
version = subprocess.check_output([str(binary),'version'],text=True,timeout=20).strip()
assert version=='go version go1.26.12 linux/amd64'
after=original_guard();assert before==after
result={'archive':entry,'archive_bytes':size,'archive_sha256':digest.hexdigest(),'binary_sha256':binary_hash,'version':version,'original_preserved':True,'elapsed_seconds':time.monotonic()-started,'limits':'New SDK preparation only, no product compilation/test or lost original recovery.'}
(root/'sdk-result.json').write_text(json.dumps(result,indent=2)+'\n')
print(json.dumps(result))
