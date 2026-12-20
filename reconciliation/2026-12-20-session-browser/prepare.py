import hashlib, json, os, subprocess, shutil
from pathlib import Path
root = Path(__file__).resolve().parent
assert shutil.disk_usage(os.environ['RUNNER_TEMP']).free >= 1 << 30
assert int(next(x.split()[1] for x in Path('/proc/meminfo').read_text().splitlines() if x.startswith('MemAvailable:'))) * 1024 >= 7 * (1 << 29)
request = json.loads((root / 'request.json').read_text())
patch = root.parent / '2026-12-20-session-timer/repair.patch'
assert hashlib.sha256(patch.read_bytes()).hexdigest() == request['patch_sha256']
for f in ['check.cjs','prepare.py']:
    assert hashlib.sha256((root/f).read_bytes()).hexdigest() == request['controllers'][f]
assert subprocess.check_output(['git','rev-parse','HEAD'],text=True).strip() == request['baseline']
assert subprocess.check_output(['git','status','--porcelain'],text=True) == ''
subprocess.run(['git','apply','--index','--check',str(patch)],check=True)
subprocess.run(['git','apply','--index',str(patch)],check=True)
tree = subprocess.check_output(['git','write-tree'],text=True).strip()
assert tree == request['tree']
out = Path(os.environ['RUNNER_TEMP'])/'browser-evidence'
manifest = {f:hashlib.sha256(Path(f).read_bytes()).hexdigest() for f in ['internal/web/static/app.js','scripts/test_app_messages.cjs','e2e/package.json','e2e/package-lock.json','e2e/launch.js']}
(out/'source.json').write_text(json.dumps({'tree':tree,'files':manifest,'request':request},indent=2))
