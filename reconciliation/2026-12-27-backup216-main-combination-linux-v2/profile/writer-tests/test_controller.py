"""Synthetic controller contracts only; no Go or native Linux process is executed."""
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
spec = importlib.util.spec_from_file_location('linux_controller_under_test', ROOT / 'qualify.py')
m = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = m
with mock.patch('subprocess.Popen', side_effect=AssertionError('import launched child')), mock.patch('subprocess.run', side_effect=AssertionError('import launched child')):
    spec.loader.exec_module(m)

MEM = b'MemTotal:       8000000 kB\nMemAvailable:   4000000 kB\nMemFree: 100 kB\n'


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
        with mock.patch.object(m.sys, 'platform', 'darwin'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), mock.patch.object(m.subprocess, 'Popen') as child:
            with self.assertRaisesRegex(RuntimeError, 'native Linux'):
                m.initialize()
            child.assert_not_called()

    def test_memavailable_estimate_and_bounded_read(self):
        self.assertEqual(m.parse_meminfo(MEM)['memory'], 4000000 * 1024)
        opener = mock.mock_open(read_data=MEM)
        with tempfile.TemporaryDirectory(dir=ROOT) as td, mock.patch.object(m.sys, 'platform', 'linux'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), mock.patch('builtins.open', opener), mock.patch.object(m.shutil, 'disk_usage', return_value=types.SimpleNamespace(free=2 << 30)), mock.patch.object(m.subprocess, 'run') as run:
            observed = m.sample_capacity(Path(td))
            self.assertEqual(observed['memory'], 4000000 * 1024)
            self.assertEqual(observed['disk'], 2 << 30)
            opener.assert_called_once_with('/proc/meminfo', 'rb')
            opener().read.assert_called_once_with(65537)
            run.assert_not_called()

    def test_meminfo_parse_rejects_malformed_controls(self):
        for data in (b'', MEM + b'MemAvailable: 1 kB\n', MEM.replace(b'MemAvailable:', b'Unknown:'), MEM.replace(b'4000000 kB', b'0 kB'), MEM.replace(b'4000000 kB', b'-1 kB'), MEM.replace(b'4000000 kB', b'1 MB'), MEM.replace(b'4000000 kB', b'1'), MEM.replace(b'4000000 kB', b'bad kB'), MEM + b'x' * 65537, MEM + b'\xff'):
            with self.subTest(data=data[:80]), self.assertRaises((RuntimeError, UnicodeError)):
                m.parse_meminfo(data)

    def test_meminfo_read_error_preserves_observation(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as td, mock.patch.object(m.sys, 'platform', 'linux'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), mock.patch('builtins.open', side_effect=PermissionError(13, 'synthetic meminfo denied')), mock.patch.object(m.subprocess, 'run') as run:
            with self.assertRaisesRegex(RuntimeError, 'capacity observation failed'):
                m.sample_capacity(Path(td))
            record = json.loads((Path(td) / 'capacity-observations.jsonl').read_text())
            self.assertIn('PermissionError', record['error'])
            self.assertEqual(record['raw'], '')
            self.assertIsNone(record['memory'])
            run.assert_not_called()

    def test_linux_capacity_rejects_wrong_arch_before_read(self):
        with mock.patch.object(m.sys, 'platform', 'linux'), mock.patch.object(m.platform, 'machine', return_value='aarch64'), mock.patch('builtins.open') as opener:
            with self.assertRaisesRegex(RuntimeError, 'native Linux amd64'):
                m.sample_capacity(ROOT)
            opener.assert_not_called()

    def test_low_capacity_workflow_admission_stops_before_sdk(self):
        for disk, memory in ((2 << 30, (7 << 29) - 1), ((1 << 30) - 1, 8 << 30)):
            with self.subTest(disk=disk, memory=memory), tempfile.TemporaryDirectory(dir=ROOT) as td:
                folder, output = Path(td) / 'receipt' / m.PREFIX, Path(td) / 'output'
                folder.mkdir(parents=True)
                actual = Path(td) / 'receipt' / m.WORKFLOW_PATH
                actual.parent.mkdir(parents=True)
                actual.write_bytes((ROOT / 'workflow.yml').read_bytes())
                for name in m.REQUIRED_INPUTS:
                    (folder / name).write_bytes((ROOT / name).read_bytes())
                request = json.loads((folder / 'request.json').read_text())
                request.update(status='OPEN', launch_authorized=True)
                (folder / 'request.json').write_text(json.dumps(request))
                with mock.patch.object(m.sys, 'platform', 'linux'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), mock.patch.object(m, 'sample_capacity', return_value={'disk': disk, 'memory': memory}), mock.patch.object(m.subprocess, 'Popen') as child, mock.patch.object(m.subprocess, 'run') as run:
                    with self.assertRaisesRegex(RuntimeError, 'pre-SDK requires'):
                        m.workflow_admission(folder, output, actual)
                    child.assert_not_called()
                    run.assert_not_called()
                    self.assertTrue((output / 'workflow-admission.json').is_file())

    def test_low_capacity_child_abort_precedes_popen(self):
        for disk, memory in ((2 << 30, (2 << 30) - 1), ((512 << 20) - 1, 8 << 30)):
            with self.subTest(disk=disk, memory=memory), tempfile.TemporaryDirectory(dir=ROOT) as td, mock.patch.object(m, 'OUT', Path(td)), mock.patch.object(m, 'SOURCE', ROOT), mock.patch.object(m, 'START', m.time.monotonic()), mock.patch.object(m, 'ENV', {}), mock.patch.object(m, 'capacity', return_value={'disk': disk, 'memory': memory}), mock.patch.object(m.subprocess, 'Popen') as child:
                m.RECEIPTS.clear()
                with self.assertRaisesRegex(RuntimeError, 'child_or_environment_failure'):
                    m.run('synthetic-low-capacity')
                child.assert_not_called()
                self.assertFalse(m.RECEIPTS[-1]['ok'])
                self.assertIn('capacity_abort_before_launch', m.RECEIPTS[-1]['error'])

    def test_exact_oracle_positive(self):
        _, terminal = validate(events())
        self.assertEqual(len(terminal), 59)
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
        with mock.patch.object(m, 'REQUIRED_SUBTESTS', m.REQUIRED_SUBTESTS + (m.REQUIRED_SUBTESTS[0],)), self.assertRaisesRegex(RuntimeError, 'unique27root31sub'):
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
        calls, waits, clock, killed = [], [0], [0.0], [False]
        child = types.SimpleNamespace(pid=12345, returncode=-9)
        def wait(timeout):
            calls.append(('wait', timeout)); waits[0] += 1
            if waits[0] == 1:
                raise subprocess.TimeoutExpired(['synthetic'], timeout)
            return -9
        child.wait = wait
        def killpg(pid, signo):
            calls.append(('signal', signo, clock[0]))
            if signo == m.signal.SIGKILL:
                killed[0] = True
            elif signo == 0 and killed[0]:
                raise ProcessLookupError()
        with mock.patch.object(m.os, 'killpg', side_effect=killpg), mock.patch.object(m.time, 'monotonic', side_effect=lambda: clock[0]), mock.patch.object(m.time, 'sleep', side_effect=lambda seconds: clock.__setitem__(0, clock[0] + seconds)):
            result = m.cleanup_process_group(child)
        kills = [e for e in calls if e[:2] == ('signal', m.signal.SIGKILL)]
        self.assertEqual(len(kills), 1)
        self.assertGreaterEqual(kills[0][2], 0.5)
        self.assertLessEqual(kills[0][2], 0.55)
        self.assertTrue(result['group_empty_confirmed'])
        self.assertEqual(result['cleanup_errors'], [])
        self.assertIn('still_running_at_grace_end', [e['result'] for e in result['cleanup_journal']])
        self.assertIn('group_drain_grace_expired', [e['result'] for e in result['cleanup_journal']])

    def test_group_drains_during_grace_without_sigkill(self):
        clock, probes, calls = [0.0], [0], []
        child = types.SimpleNamespace(pid=12345, returncode=-15, wait=lambda timeout: -15)
        def killpg(pid, signo):
            calls.append((signo, clock[0]))
            if signo == 0:
                probes[0] += 1
                if probes[0] >= 2:
                    raise ProcessLookupError()
        with mock.patch.object(m.os, 'killpg', side_effect=killpg), mock.patch.object(m.time, 'monotonic', side_effect=lambda: clock[0]), mock.patch.object(m.time, 'sleep', side_effect=lambda seconds: clock.__setitem__(0, clock[0] + seconds)):
            result = m.cleanup_process_group(child)
        self.assertNotIn(m.signal.SIGKILL, [e[0] for e in calls])
        self.assertTrue(result['group_empty_confirmed'])
        self.assertEqual(result['cleanup_errors'], [])
        pre = [e for e in result['cleanup_journal'] if e['stage'] == 'probe_after_reap']
        self.assertEqual([e['result'] for e in pre], ['group_present', 'group_absent'])
        probes_at = [e[1] for e in calls if e[0] == 0]
        self.assertGreaterEqual(probes_at[0], 0.05)
        self.assertGreaterEqual(probes_at[1] - probes_at[0], 0.05)
        self.assertLess(probes_at[1], 0.5)
        self.assertIn('skip_sigkill_group_demonstrably_absent', [e['result'] for e in result['cleanup_journal']])

    def test_group_drain_timeout_is_bounded_and_fails_closed(self):
        clock, kills = [0.0], []
        child = types.SimpleNamespace(pid=12345, returncode=-9, wait=lambda timeout: -9)
        def killpg(pid, signo):
            if signo == m.signal.SIGKILL:
                kills.append(clock[0])
        with mock.patch.object(m.os, 'killpg', side_effect=killpg), mock.patch.object(m.time, 'monotonic', side_effect=lambda: clock[0]), mock.patch.object(m.time, 'sleep', side_effect=lambda seconds: clock.__setitem__(0, clock[0] + seconds)):
            result = m.cleanup_process_group(child)
        self.assertEqual(len(kills), 1)
        self.assertFalse(result['group_empty_confirmed'])
        self.assertTrue(result['cleanup_errors'])
        self.assertGreaterEqual(clock[0], 5.5)
        self.assertLessEqual(clock[0], 5.6)
        expired = [e for e in result['cleanup_journal'] if e['result'] == 'group_drain_grace_expired']
        self.assertEqual([e['stage'] for e in expired], ['probe_after_reap_grace', 'final_group_probe_grace'])

    def test_permission_error_at_each_cleanup_stage_remains_failure(self):
        for failure_stage in ('send_sigterm', 'reap_after_sigterm', 'probe_after_reap', 'send_sigkill', 'final_reap', 'final_group_probe'):
            waits, clock, reached = [0], [0.0], []
            child = types.SimpleNamespace(pid=12345, returncode=-9)
            def wait(timeout):
                waits[0] += 1
                stage = 'reap_after_sigterm' if waits[0] == 1 else 'final_reap'
                reached.append(stage)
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
                    stage = 'probe_after_reap' if waits[0] < 2 else 'final_group_probe'
                reached.append(stage)
                if failure_stage == stage:
                    raise PermissionError(1, 'synthetic denied')
                if stage == 'final_group_probe':
                    raise ProcessLookupError()
            with self.subTest(stage=failure_stage), mock.patch.object(m.os, 'killpg', side_effect=killpg), mock.patch.object(m.time, 'monotonic', side_effect=lambda: clock[0]), mock.patch.object(m.time, 'sleep', side_effect=lambda seconds: clock.__setitem__(0, clock[0] + seconds)):
                result = m.cleanup_process_group(child)
                self.assertIn(failure_stage, reached)
                self.assertTrue(result['cleanup_errors'])
                errors = [e for e in result['cleanup_journal'] if e['stage'] == failure_stage and e['result'] == 'os_error' and e.get('errno') == 1]
                self.assertEqual(len(errors), 1)
                if failure_stage in ('probe_after_reap', 'final_group_probe'):
                    self.assertEqual(reached.count(failure_stage), 1)
                    self.assertIn('observation_error_fatal', [e['result'] for e in result['cleanup_journal']])

    def test_prepared_request_stops_before_capacity_child(self):
        with tempfile.TemporaryDirectory(dir=ROOT) as td, mock.patch.object(m.sys, 'platform', 'linux'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), mock.patch.object(m, 'sample_capacity') as capacity:
            with self.assertRaisesRegex(RuntimeError, 'PREPARED_NOT_OPEN'):
                m.workflow_admission(ROOT, Path(td), ROOT / 'workflow.yml')
            capacity.assert_not_called()


if __name__ == '__main__':
    unittest.main()
