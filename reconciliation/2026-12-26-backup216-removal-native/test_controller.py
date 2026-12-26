"""Synthetic controller contracts only; no Go or native macOS process is executed."""
import copy
import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import types
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location('macos_controller_under_test', ROOT / 'qualify.py')
m = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = m
with mock.patch('subprocess.Popen', side_effect=AssertionError('import launched child')), mock.patch('subprocess.run', side_effect=AssertionError('import launched child')):
    spec.loader.exec_module(m)

VM = b'Mach Virtual Memory Statistics: (page size of 4096 bytes)\nPages free: 1000000.\nPages inactive: 1000000.\nPages purgeable: 1000000.\n'


def events():
    result = [{'Action': 'start', 'Package': m.PACKAGE}]
    def visit(name):
        result.append({'Action': 'run', 'Package': m.PACKAGE, 'Test': name})
        for child in m.REQUIRED_SUBTESTS:
            if child.rsplit('/', 1)[0] == name:
                visit(child)
        result.append({'Action': 'pass', 'Package': m.PACKAGE, 'Test': name})
    for root in m.SELECTED_TESTS:
        visit(root)
    result.append({'Action': 'pass', 'Package': m.PACKAGE})
    return result


def validate(stream):
    m.RECEIPTS[:] = [{'stderr': {'bytes': 0}}]
    return m.validate_pass_events('\n'.join(json.dumps(e) for e in stream), m.SELECTED_TESTS, 0, True)


class ControllerTests(unittest.TestCase):
    def test_import_is_passive_and_platform_gate_precedes_setup(self):
        self.assertIsNone(m.OUT)
        with mock.patch.object(m.sys, 'platform', 'linux'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), mock.patch.object(m.subprocess, 'Popen') as child:
            with self.assertRaisesRegex(RuntimeError, 'native macOS'):
                m.initialize()
            child.assert_not_called()

    def test_memory_estimate_excludes_purgeable(self):
        self.assertEqual(m.parse_vm_stat(VM)['memory'], 2000000 * 4096)

    def test_memory_parse_rejects_malformed_controls(self):
        for data in (b'', VM + b'Pages free: 3.\n', VM.replace(b'Pages inactive: 1000000.\n', b''), VM.replace(b'4096 bytes', b'0 bytes'), VM.replace(b'4096 bytes', b'8192 bytes'), VM.replace(b'Pages free: 1000000.', b'Pages free: -1.'), VM + VM.splitlines(keepends=True)[0]):
            with self.subTest(data=data), self.assertRaises((RuntimeError, UnicodeError)):
                m.parse_vm_stat(data)

    def test_memory_sample_timeout_preserves_observation(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as td, mock.patch.object(m.sys, 'platform', 'darwin'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), mock.patch.object(m.subprocess, 'run', side_effect=subprocess.TimeoutExpired(['/usr/bin/vm_stat'], 2, output=b'partial', stderr=b'error')):
            with self.assertRaisesRegex(RuntimeError, 'vm_stat'):
                m.sample_capacity(Path(td))
            record = json.loads((Path(td) / 'capacity-observations.jsonl').read_text())
            self.assertEqual(record['stdout'], 'partial')
            self.assertEqual(record['stderr'], 'error')
            self.assertIsNone(record['exit'])

    def test_exact_oracle_positive(self):
        _, terminal = validate(events())
        self.assertEqual(len(terminal), 58)
        self.assertTrue(all(v == 'pass' for v in terminal.values()))

    def test_oracle_negative_stream_controls(self):
        original = events()
        first_child = next(i for i, e in enumerate(original) if '/' in e.get('Test', ''))
        mutations = []
        for action in ('skip', 'fail'):
            stream = copy.deepcopy(original); stream[first_child + 1]['Action'] = action; mutations.append(stream)
        stream = copy.deepcopy(original); stream.pop(first_child + 1); mutations.append(stream)
        stream = copy.deepcopy(original); stream.pop(0); mutations.append(stream)
        stream = copy.deepcopy(original); stream.insert(1, copy.deepcopy(stream[0])); mutations.append(stream)
        stream = copy.deepcopy(original); stream.insert(first_child, copy.deepcopy(stream[first_child])); mutations.append(stream)
        stream = copy.deepcopy(original); stream[first_child]['Test'] = 'Unknown/identity'; mutations.append(stream)
        stream = copy.deepcopy(original); stream[first_child]['Package'] = 'other'; mutations.append(stream)
        stream = copy.deepcopy(original); stream.insert(first_child, {'Action': 'pass', 'Package': m.PACKAGE}); mutations.append(stream)
        stream = copy.deepcopy(original); stream[first_child], stream[first_child - 1] = stream[first_child - 1], stream[first_child]; mutations.append(stream)
        stream = copy.deepcopy(original); parent_end = next(i for i, e in enumerate(stream) if e.get('Action') == 'pass' and e.get('Test') == 'TestBackupSafetyProbeLockHeldReadOnly'); parent = stream.pop(parent_end); stream.insert(first_child, parent); mutations.append(stream)
        stream = copy.deepcopy(original); stream.append({'Action': 'output', 'Package': m.PACKAGE, 'Output': 'late'}); mutations.append(stream)
        stream = copy.deepcopy(original); stream[first_child]['Action'] = 'build-fail'; mutations.append(stream)
        stream = copy.deepcopy(original); stream.insert(1, {'Action': 'output', 'Package': m.PACKAGE, 'Output': 'panic: fixture'}); mutations.append(stream)
        for i, stream in enumerate(mutations):
            with self.subTest(mutation=i), self.assertRaises(RuntimeError):
                validate(stream)

    def test_new_nested_removal_oracle_controls(self):
        original = events()
        name = 'TestRetentionRemovalStopsAtEveryArtifactFailure/plaintext/old.sqlite'
        leaf = next(i for i, e in enumerate(original) if e.get('Action') == 'run' and e.get('Test') == name)
        parent = name.rsplit('/', 1)[0]
        parent_start = next(i for i, e in enumerate(original) if e.get('Action') == 'run' and e.get('Test') == parent)
        variants = []
        stream = copy.deepcopy(original); e = stream.pop(leaf); stream.insert(parent_start, e); variants.append(stream)
        stream = copy.deepcopy(original); end = next(i for i, e in enumerate(stream) if e.get('Action') == 'pass' and e.get('Test') == parent); e = stream.pop(end); stream.insert(leaf, e); variants.append(stream)
        variants.append([e for e in original if e.get('Test') != name])
        stream = copy.deepcopy(original); stream.insert(leaf, copy.deepcopy(stream[leaf])); variants.append(stream)
        for i, stream in enumerate(variants):
            with self.subTest(mutation=i), self.assertRaises(RuntimeError):
                validate(stream)

    def test_oracle_required_duplicate_rejected(self):
        with mock.patch.object(m, 'REQUIRED_SUBTESTS', m.REQUIRED_SUBTESTS + (m.REQUIRED_SUBTESTS[0],)), self.assertRaisesRegex(RuntimeError, 'unique26root31sub'):
            validate(events())

    def test_product_exit_and_stderr_not_waived(self):
        m.RECEIPTS[:] = [{'stderr': {'bytes': 1}}]
        with self.assertRaises(RuntimeError):
            m.validate_pass_events('\n'.join(json.dumps(e) for e in events()), m.SELECTED_TESTS, 0, True)
        m.RECEIPTS[:] = [{'stderr': {'bytes': 0}}]
        with self.assertRaises(RuntimeError):
            m.validate_pass_events('\n'.join(json.dumps(e) for e in events()), m.SELECTED_TESTS, 1, True)

    def test_fast_child_final_output_budget_rejected(self):
        def popen(command, **kwargs):
            kwargs['stdout'].write(b'x' * 2048)
            kwargs['stdout'].flush()
            return types.SimpleNamespace(pid=12345, returncode=0, poll=lambda: 0, wait=lambda **kw: 0)
        def killpg(pid, signo):
            if signo == 0:
                raise ProcessLookupError()
        with tempfile.TemporaryDirectory(dir=ROOT) as td, mock.patch.object(m, 'OUT', Path(td)), mock.patch.object(m, 'SOURCE', ROOT), mock.patch.object(m, 'START', m.time.monotonic()), mock.patch.object(m, 'ENV', {}), mock.patch.object(m, 'OUTPUT_BUDGET', 1024), mock.patch.object(m, 'capacity', return_value={'disk': 2 << 30, 'memory': 8 << 30}), mock.patch.object(m.subprocess, 'Popen', side_effect=popen), mock.patch.object(m.os, 'killpg', side_effect=killpg), mock.patch.object(m.time, 'sleep'):
            m.RECEIPTS.clear()
            with self.assertRaisesRegex(RuntimeError, 'child_or_environment_failure'):
                m.run('synthetic-fast-output')
            self.assertEqual(m.RECEIPTS[-1]['reason'], 'output_budget_abort')
            self.assertFalse(m.RECEIPTS[-1]['ok'])
            self.assertEqual(m.RECEIPTS[-1]['stdout']['bytes'], 2048)

    def test_control_exception_requires_exact_pinned_command(self):
        with mock.patch.object(m, 'OUT', ROOT), self.assertRaisesRegex(RuntimeError, 'exact pinned'):
            m.run('arbitrary-command', control='deadline')
        with self.assertRaisesRegex(RuntimeError, 'allowed-exit'):
            m.run('arbitrary-command', allowed=(0, 1))

    def test_reap_then_absent_group_skips_unnecessary_sigkill(self):
        calls = []
        child = types.SimpleNamespace(pid=12345, returncode=-15)
        def wait(timeout):
            calls.append(('wait', timeout))
            return -15
        child.wait = wait
        def killpg(pid, signo):
            calls.append(('signal', signo))
            if signo == 0:
                raise ProcessLookupError()
        with mock.patch.object(m.os, 'killpg', side_effect=killpg):
            result = m.cleanup_process_group(child)
        self.assertEqual(calls, [('signal', m.signal.SIGTERM), ('wait', 0.5), ('signal', 0), ('wait', 5), ('signal', 0)])
        self.assertTrue(result['group_empty_confirmed'])
        self.assertEqual(result['cleanup_errors'], [])
        self.assertIn('skip_sigkill_group_demonstrably_absent', [e['result'] for e in result['cleanup_journal']])

    def test_remaining_group_requires_sigkill_after_reap_probe(self):
        calls, probes, waits = [], [0], [0]
        child = types.SimpleNamespace(pid=12345, returncode=-9)
        def wait(timeout):
            calls.append(('wait', timeout)); waits[0] += 1
            if waits[0] == 1:
                raise subprocess.TimeoutExpired(['synthetic'], timeout)
            return -9
        child.wait = wait
        def killpg(pid, signo):
            calls.append(('signal', signo))
            if signo == 0:
                probes[0] += 1
                if probes[0] > 1:
                    raise ProcessLookupError()
        with mock.patch.object(m.os, 'killpg', side_effect=killpg):
            result = m.cleanup_process_group(child)
        self.assertEqual(calls, [('signal', m.signal.SIGTERM), ('wait', 0.5), ('signal', 0), ('signal', m.signal.SIGKILL), ('wait', 5), ('signal', 0)])
        self.assertTrue(result['group_empty_confirmed'])
        self.assertEqual(result['cleanup_errors'], [])
        self.assertIn('still_running_at_grace_end', [e['result'] for e in result['cleanup_journal']])

    def test_permission_error_at_each_cleanup_stage_remains_failure(self):
        for failure_stage in ('send_sigterm', 'reap_after_sigterm', 'probe_after_reap', 'send_sigkill', 'final_reap', 'final_group_probe'):
            calls, probes, waits = [], [0], [0]
            child = types.SimpleNamespace(pid=12345, returncode=-9)
            def wait(timeout):
                waits[0] += 1
                stage = 'reap_after_sigterm' if waits[0] == 1 else 'final_reap'
                if failure_stage == stage:
                    raise PermissionError(1, 'synthetic denied')
                return -9
            child.wait = wait
            def killpg(pid, signo):
                if signo == m.signal.SIGTERM:
                    stage = 'send_sigterm'
                elif signo == m.signal.SIGKILL:
                    stage = 'send_sigkill'
                else:
                    probes[0] += 1
                    stage = 'probe_after_reap' if probes[0] == 1 else 'final_group_probe'
                if failure_stage == stage:
                    raise PermissionError(1, 'synthetic denied')
                if stage == 'final_group_probe':
                    raise ProcessLookupError()
            with self.subTest(stage=failure_stage), mock.patch.object(m.os, 'killpg', side_effect=killpg):
                result = m.cleanup_process_group(child)
                self.assertTrue(result['cleanup_errors'])
                self.assertTrue(any(e['stage'] == failure_stage and e['result'] == 'os_error' and e.get('errno') == 1 for e in result['cleanup_journal']))

    def test_prepared_request_stops_before_capacity_child(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as td, mock.patch.object(m.sys, 'platform', 'darwin'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), mock.patch.object(m, 'sample_capacity') as capacity:
            with self.assertRaisesRegex(RuntimeError, 'PREPARED_NOT_OPEN'):
                m.workflow_admission(ROOT, Path(td), ROOT / 'workflow.yml')
            capacity.assert_not_called()


if __name__ == '__main__':
    unittest.main()
