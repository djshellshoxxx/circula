"""Run Python contracts; optional evidence contains only the private local Git fixture."""
from pathlib import Path
import sys
import unittest

import test_candidate_inventory

if '--retain-git-fixture' in sys.argv[1:]:
    test_candidate_inventory.GIT_EVIDENCE_ROOT = Path(__file__).resolve().parent / 'git-fixture-evidence'

suite = unittest.defaultTestLoader.loadTestsFromNames([
    'test_controller', 'test_native_controls', 'test_profile_bindings', 'test_candidate_inventory'])
result = unittest.TextTestRunner(verbosity=2).run(suite)
raise SystemExit(0 if result.wasSuccessful() else 1)
