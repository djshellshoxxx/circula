"""Only the private current-scope Git fixture; no Go/SDK/controller child allowed."""
import json
from pathlib import Path
import sys
import unittest
ROOT=Path(__file__).resolve().parent
attempts=[]
def audit(event,args):
    if event=='subprocess.Popen':
        executable,argv,cwd,_=args
        record={'program':str(executable),'argv':list(argv),'cwd':str(cwd)}
        attempts.append(record)
        if str(executable)!='git' or not str(Path(cwd).resolve()).startswith(str(ROOT)+'/'):
            raise RuntimeError('privateGitfixture rejects child')
    elif event in {'os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        raise RuntimeError('privateGitfixture rejects spawn path: '+event)
sys.addaudithook(audit)
import test_candidate_inventory as t
t.GIT_EVIDENCE_ROOT=ROOT/'git-fixture-evidence'
suite=unittest.TestSuite([t.CandidateInventory('test_private_real_git_tracked_then_untracked_interleaving_reaches_next_gate')])
result=unittest.TextTestRunner(verbosity=2).run(suite)
(ROOT/'private-git-fixture.json').write_text(json.dumps({'methods':result.testsRun,'failures':len(result.failures),'errors':len(result.errors),'skips':len(result.skipped),'actual_git_children':attempts,'scope':'Private synthetic Git only, no Go/SDK/controller/native product execution.'},indent=2)+'\n')
raise SystemExit(0 if result.wasSuccessful() else 1)
