"""Synthetic stdlib tests only: no native Windows API or subprocess execution."""
import ctypes
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import windows_runtime as w


class FakeAPI:
    def __init__(self, samples=None, assign_error=False, terminate_error=False, active_error=False):
        self.samples = list(samples or [{'disk': 10*w.GIB, 'memory': 10*w.GIB}])
        self.assign_error, self.terminate_error, self.active_error = assign_error, terminate_error, active_error
        self.calls = []

    def capacity(self, path):
        self.calls.append('capacity')
        return dict(self.samples.pop(0) if len(self.samples) > 1 else self.samples[0])

    def create_job(self):
        self.calls.append('create')
        return 42

    def assign(self, job, process):
        self.calls.append('assign')
        if self.assign_error:
            raise OSError('assignment refused')

    def terminate(self, job):
        self.calls.append('terminate')
        if self.terminate_error:
            raise OSError('terminate refused')

    def active(self, job):
        self.calls.append('active')
        if self.active_error:
            raise OSError('query refused')
        return 0

    def close(self, job):
        self.calls.append('close')


class FakeProcess:
    pid = 1234

    def __init__(self, argv, **kwargs):
        self.kwargs = kwargs
        self.polls = 0
        self.killed = False
        self.result = 0
        kwargs['stdout'].write(b'complete stdout\x00\xff\n')
        kwargs['stdout'].flush()
        kwargs['stderr'].write(b'complete stderr\x00\xfe\n')
        kwargs['stderr'].flush()

    def poll(self):
        self.polls += 1
        return None if self.polls == 1 else self.result

    def wait(self, timeout):
        return self.result

    def kill(self):
        self.killed = True
        self.result = 125


class RuntimeTests(unittest.TestCase):
    def invoke(self, api=None, factory=FakeProcess, **overrides):
        api = api or FakeAPI()
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        root = Path(temporary.name)
        with patch.object(w, '_require_windows'), patch.object(w, '_WinAPI', return_value=api), \
                patch.object(w.subprocess, 'Popen', side_effect=factory) as popen, patch.object(w.time, 'sleep'):
            result = w.run(['C:\\tools\\go.exe', 'version'], root, {'SYSTEMROOT': 'C:\\Windows'}, root/'command', 60)
        return result, root/'command', api, popen

    def test_non_windows_refuses_before_creation_or_spawn(self):
        with tempfile.TemporaryDirectory() as directory, patch.object(w.os, 'name', 'posix'), \
                patch.object(w.subprocess, 'Popen') as popen:
            output = Path(directory)/'must-not-exist'
            with self.assertRaisesRegex(RuntimeError, 'native 64-bit Windows'):
                w.run(['anything'], directory, {}, output, 1)
            self.assertFalse(output.exists())
            popen.assert_not_called()

    def test_windows_abi_layout_fixed_widths(self):
        if ctypes.sizeof(ctypes.c_void_p) != 8:
            self.skipTest('layout test scoped to 64-bit pointer host')
        for structure, size in [(w.MEMORYSTATUSEX, 64), (w.BASIC_LIMIT, 64),
                                (w.IO_COUNTERS, 48), (w.EXTENDED_LIMIT, 144), (w.BASIC_ACCOUNTING, 48)]:
            with self.subTest(structure=structure.__name__):
                self.assertEqual(ctypes.sizeof(structure), size)
        self.assertEqual(w.BASIC_LIMIT.Affinity.offset, 48)
        self.assertEqual(w.EXTENDED_LIMIT.ProcessMemoryLimit.offset, 112)

    def test_complete_raw_receipt_and_cleanup(self):
        result, root, api, popen = self.invoke()
        self.assertTrue(result['ok'])
        self.assertEqual(result['exit'], 0)
        self.assertTrue(result['job_empty_confirmed'])
        self.assertEqual(api.calls[-3:], ['terminate', 'active', 'close'])
        for name in ('stdout', 'stderr'):
            blob = (root/result[name]['file']).read_bytes()
            self.assertEqual(result[name]['bytes'], len(blob))
            self.assertEqual(result[name]['sha256'], hashlib.sha256(blob).hexdigest())
        self.assertEqual(json.loads((root/'receipt.json').read_text()), result)
        options = popen.call_args.kwargs
        self.assertFalse(options['shell'])
        self.assertEqual(options['env'], {'SYSTEMROOT': 'C:\\Windows'})
        self.assertFalse(options['creationflags'] & 0x01000000)  # no breakaway
        self.assertNotIn('SYSTEMROOT', (root/'receipt.json').read_text())

    def test_admission_boundaries(self):
        for key, minimum in [('disk', w.ADMIT_DISK), ('memory', w.ADMIT_MEMORY)]:
            with self.subTest(key=key):
                sample = {'disk': 10*w.GIB, 'memory': 10*w.GIB}
                sample[key] = minimum-1
                result, root, api, popen = self.invoke(FakeAPI([sample]))
                self.assertFalse(result['ok'])
                self.assertIn('capacity below threshold', result['error'])
                self.assertEqual(result['stdout']['bytes'], 0)
                popen.assert_not_called()
                sample[key] = minimum
                w._threshold(sample, w.ADMIT_DISK, w.ADMIT_MEMORY)

    def test_abort_boundaries_preserve_raw(self):
        for key, minimum in [('disk', w.ABORT_DISK), ('memory', w.ABORT_MEMORY)]:
            with self.subTest(key=key):
                sample = {'disk': 10*w.GIB, 'memory': 10*w.GIB}
                sample[key] = minimum-1
                result, root, api, popen = self.invoke(FakeAPI([{'disk': 10*w.GIB, 'memory': 10*w.GIB}, sample]))
                self.assertFalse(result['ok'])
                self.assertIn('capacity below threshold', result['error'])
                self.assertGreater(result['stdout']['bytes'], 0)
                self.assertIn('terminate', api.calls)

    def test_nonzero_exit_is_receipted(self):
        def failed(argv, **kwargs):
            process = FakeProcess(argv, **kwargs)
            process.result = 17
            return process
        result, *_ = self.invoke(factory=failed)
        self.assertEqual(result['exit'], 17)
        self.assertFalse(result['ok'])
        self.assertIsNone(result['error'])

    def test_assignment_failure_never_qualifies(self):
        process_holder = []
        def spawn(argv, **kwargs):
            process_holder.append(FakeProcess(argv, **kwargs))
            return process_holder[-1]
        result, root, api, popen = self.invoke(FakeAPI(assign_error=True), spawn)
        self.assertFalse(result['ok'])
        self.assertFalse(result['job_assigned'])
        self.assertIn('assignment refused', result['error'])
        self.assertTrue(process_holder[0].killed)

    def test_cleanup_failures_never_qualify(self):
        for options in ({'terminate_error': True}, {'active_error': True}):
            with self.subTest(options=options):
                result, root, api, popen = self.invoke(FakeAPI(**options))
                self.assertFalse(result['ok'])
                self.assertTrue(result['cleanup_errors'])
                self.assertIn('close', api.calls)

    def test_output_budget_aborts_without_truncation(self):
        with patch.object(w, 'OUTPUT_LIMIT', 1):
            result, root, api, popen = self.invoke()
        self.assertFalse(result['ok'])
        self.assertIn('output budget', result['error'])
        self.assertEqual((root/'stdout.raw').read_bytes(), b'complete stdout\x00\xff\n')

    def test_timeout_is_receipted(self):
        with patch.object(w.time, 'monotonic', side_effect=[0, 61, 61, 61]):
            result, root, api, popen = self.invoke()
        self.assertFalse(result['ok'])
        self.assertIn('deadline', result['error'])


if __name__ == '__main__':
    unittest.main()
