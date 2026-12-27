import types
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import native_controls as n


class FakeRuntime:
    OUTPUT_LIMIT = 128 * 1024 * 1024
    omit_ready = False
    fail = False

    def run(self, argv, cwd, env, target, timeout):
        if self.fail and argv[-2] == 'output':
            raise RuntimeError('fixture exception')
        target.mkdir()
        mode = argv[-2]
        if mode == 'descendant':
            Path(argv[-1]).write_text('synthetic terminated descendant')
        (target / 'stdout.raw').write_bytes(b'' if self.omit_ready else b'NATIVE_CONTROL_READY')
        error = ('TimeoutError: child deadline exceeded' if mode == 'timeout' else
                 'RuntimeError: combined RAW output budget exceeded' if mode == 'output' else None)
        return {'job_assigned': True, 'job_empty_confirmed': True, 'cleanup_errors': [],
                'stdout': {'file': 'stdout.raw'}, 'stderr': {'bytes': 0},
                'ok': error is None, 'error': error}


class Controls(unittest.TestCase):
    def test_synthetic_expected_controls(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(n, 'os', types.SimpleNamespace(name='nt')), patch.object(n.time, 'sleep'):
            runtime = FakeRuntime()
            result = n.controls(runtime, Path(tmp) / 'controls', tmp, {})
            self.assertEqual(set(result), {'positive', 'descendant', 'timeout', 'output'})
            self.assertEqual(runtime.OUTPUT_LIMIT, 128 * 1024 * 1024)

    def test_setup_failure_rejected(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(n, 'os', types.SimpleNamespace(name='nt')):
            runtime = FakeRuntime()
            runtime.omit_ready = True
            with self.assertRaisesRegex(RuntimeError, 'setup failed'):
                n.controls(runtime, Path(tmp) / 'controls', tmp, {})

    def test_budget_restored_on_exception(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(n, 'os', types.SimpleNamespace(name='nt')):
            runtime = FakeRuntime()
            runtime.fail = True
            with self.assertRaises(RuntimeError):
                n.controls(runtime, Path(tmp) / 'controls', tmp, {})
            self.assertEqual(runtime.OUTPUT_LIMIT, 128 * 1024 * 1024)

    def test_non_windows_refuses(self):
        with patch.object(n, 'os', types.SimpleNamespace(name='posix')), self.assertRaises(RuntimeError):
            n.controls(None, None, None, None)


if __name__ == '__main__':
    unittest.main()
