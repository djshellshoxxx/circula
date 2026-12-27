"""One ordinary private synthetic Git fixture; all RAW retained per unique attempt."""
import contextlib
import hashlib
import io
import json
from pathlib import Path
import shutil
import sys
import unittest
ROOT = Path(__file__).resolve().parent
RUNS = ROOT / 'private-git-runs'
RUNS.mkdir(exist_ok=True)
number = 1
while (RUNS / ('%03d' % number)).exists():
    number += 1
OUT = RUNS / ('%03d' % number)
OUT.mkdir()
for path in ROOT.iterdir():
    if path.is_file():
        shutil.copyfile(path, OUT / path.name)
shutil.copytree(ROOT / 'preimages', OUT / 'preimages')
attempts = []
def audit(event, args):
    if event == 'subprocess.Popen':
        executable, argv, cwd, _ = args
        record = {'program': str(executable), 'argv': list(argv), 'cwd': str(cwd)}
        attempts.append(record)
        if str(executable) != 'git' or not str(Path(cwd).resolve()).startswith(str(ROOT) + '/'):
            raise RuntimeError('private Git fixture rejects child')
    elif event in {'os.system', 'os.fork', 'os.forkpty', 'os.posix_spawn', 'os.posix_spawnp', 'pty.spawn'} or event.startswith(('os.exec', 'os.spawn')):
        raise RuntimeError('private Git fixture rejects spawn: ' + event)
sys.addaudithook(audit)
stdout, stderr = io.StringIO(), io.StringIO()
with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
    import test_candidate_inventory as t
    t.GIT_EVIDENCE_ROOT = OUT / 'git-fixture-evidence'
    suite = unittest.TestSuite([t.CandidateInventory('test_private_real_git_tracked_then_untracked_interleaving_reaches_next_gate')])
    result = unittest.TextTestRunner(stream=stderr, verbosity=2).run(suite)
(OUT / 'private-git.stdout.raw').write_text(stdout.getvalue())
(OUT / 'private-git.stderr.raw').write_text(stderr.getvalue())
proof = {'status': 'PASS_PRIVATE_GIT_FIXTURE' if result.wasSuccessful() else 'FAIL',
    'methods': result.testsRun, 'failures': len(result.failures), 'errors': len(result.errors),
    'skips': len(result.skipped), 'actual_git_children': attempts,
    'scope': 'Ordinary synthetic Git only; no hook/signing bypass or Go/SDK/controller/native product execution.',
    'raw': {p.name: {'bytes': p.stat().st_size, 'sha256': hashlib.sha256(p.read_bytes()).hexdigest()}
            for p in OUT.glob('private-git.*.raw')}}
(OUT / 'private-git-fixture.json').write_text(json.dumps(proof, indent=2)+'\n')
print(json.dumps({'run': str(OUT.relative_to(ROOT)), **proof}, indent=2))
raise SystemExit(0 if result.wasSuccessful() else 1)
