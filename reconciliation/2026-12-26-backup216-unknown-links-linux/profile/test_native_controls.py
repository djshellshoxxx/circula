"""Mocked helper-control orchestration, not native process containment acceptance."""
import importlib.util
from pathlib import Path
import tempfile
import types
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location('macos_native_controls_under_test', ROOT / 'native_controls.py')
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)


class FakeController:
    def __init__(self, out):
        self.OUT, self.INPUT = out, ROOT
        self.RECEIPTS = []
        self.saved = {}
        self.bad_marker = self.bad_expected = self.bad_cleanup = False

    def save(self, name, data):
        self.saved[name] = data

    def run(self, *command, timeout, control):
        folder = self.OUT / 'tmp/native-controls'
        folder.mkdir(parents=True, exist_ok=True)
        if control == 'descendant':
            (folder / 'heartbeat').write_bytes(b'tick\n')
        expected = control in ('deadline', 'output')
        self.RECEIPTS.append({'stderr': {'bytes': 0}, 'group_empty_confirmed': not self.bad_cleanup,
                              'cleanup_errors': [], 'ok': not expected,
                              'accepted_expected_control': expected and not self.bad_expected,
                              'exit': -15 if expected else 0,
                              'reason': {'deadline': 'deadline_abort', 'output': 'output_budget_abort'}.get(control)})
        return '' if self.bad_marker else 'NATIVE_' + control.upper() + '_READY'


class NativeControlTests(unittest.TestCase):
    def test_all_four_exact_control_scopes(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as td, mock.patch.object(m.time, 'sleep'):
            c = FakeController(Path(td))
            m.qualify(c)
            self.assertEqual(len(c.RECEIPTS), 4)
            self.assertEqual([r['ok'] for r in c.RECEIPTS], [True, True, False, False])
            self.assertEqual(c.saved['native-controls-summary.json']['status'], 'PASS_FOUR_NATIVE_PROCESS_GROUP_CONTROLS')

    def test_missing_setup_marker_fails(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as td:
            c = FakeController(Path(td)); c.bad_marker = True
            with self.assertRaisesRegex(RuntimeError, 'marker'):
                m.qualify(c)

    def test_wrong_abort_acceptance_fails(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as td, mock.patch.object(m.time, 'sleep'):
            c = FakeController(Path(td)); c.bad_expected = True
            with self.assertRaisesRegex(RuntimeError, 'expected status'):
                m.qualify(c)

    def test_group_cleanup_not_confirmed_fails(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as td:
            c = FakeController(Path(td)); c.bad_cleanup = True
            with self.assertRaisesRegex(RuntimeError, 'cleanup'):
                m.qualify(c)


if __name__ == '__main__':
    unittest.main()
