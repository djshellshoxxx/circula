"""Source-bound standard-library mock checks; reject every actual process creation."""
import json
from pathlib import Path
import platform
import sys
import unittest
from unittest import mock
ROOT=Path(__file__).resolve().parent
attempts=[]
def audit(event,args):
    if event in {'subprocess.Popen','os.system','os.fork','os.posix_spawn','os.posix_spawnp','pty.spawn'}:
        attempts.append(event)
        raise RuntimeError('real child forbidden in mock suite: '+event)
sys.addaudithook(audit)
with mock.patch.object(platform,'platform',return_value='synthetic guarded mock host'):
    import test_controller,test_native_controls,test_profile_bindings,test_candidate_inventory
    suite=unittest.defaultTestLoader.loadTestsFromNames(['test_controller','test_native_controls','test_profile_bindings'])
    for name in unittest.defaultTestLoader.getTestCaseNames(test_candidate_inventory.CandidateInventory):
        if name!='test_private_real_git_tracked_then_untracked_interleaving_reaches_next_gate':
            suite.addTest(test_candidate_inventory.CandidateInventory(name))
    result=unittest.TextTestRunner(verbosity=2).run(suite)
proof={'scope':'Python stdlib mock/source checks only; private real Git fixture excluded','methods':result.testsRun,'errors':len(result.errors),'failures':len(result.failures),'skipped':len(result.skipped),'real_process_attempts':attempts,'native_or_Go_executed':False}
(ROOT/'guarded-mocks.json').write_text(json.dumps(proof,indent=2)+'\n')
raise SystemExit(0 if result.wasSuccessful() and not attempts else 1)
