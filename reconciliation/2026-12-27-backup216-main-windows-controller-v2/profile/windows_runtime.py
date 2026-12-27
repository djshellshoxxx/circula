"""Prepared Win64 child containment. Importable elsewhere; run/admit fail closed.

Only synthetic tests have run unless a separate native receipt establishes otherwise.
Job assignment follows Popen: the spawn-to-assignment window is not contained.
Memory/disk/output polling is cooperative, not a reservation or hard resource cap.
"""
import ctypes as C
import hashlib
import json
import math
import os
from pathlib import Path
import shutil
import subprocess
import time

GIB = 1024 ** 3
ADMIT_DISK = GIB
ADMIT_MEMORY = 7 * GIB // 2
ABORT_DISK = GIB // 2
ABORT_MEMORY = 2 * GIB
POLL_SECONDS = 0.2
OUTPUT_LIMIT = 128 * 1024 ** 2
REAP_SECONDS = 5.0
DWORD = C.c_uint32
QWORD = C.c_uint64
HANDLE = C.c_void_p


class MEMORYSTATUSEX(C.Structure):
    _fields_ = [('dwLength', DWORD), ('dwMemoryLoad', DWORD)] + [
        (name, QWORD) for name in ('ullTotalPhys', 'ullAvailPhys', 'ullTotalPageFile',
                                  'ullAvailPageFile', 'ullTotalVirtual',
                                  'ullAvailVirtual', 'ullAvailExtendedVirtual')]


class BASIC_LIMIT(C.Structure):
    _fields_ = [('PerProcessUserTimeLimit', C.c_int64), ('PerJobUserTimeLimit', C.c_int64),
                ('LimitFlags', DWORD), ('MinimumWorkingSetSize', C.c_size_t),
                ('MaximumWorkingSetSize', C.c_size_t), ('ActiveProcessLimit', DWORD),
                ('Affinity', C.c_size_t), ('PriorityClass', DWORD), ('SchedulingClass', DWORD)]


class IO_COUNTERS(C.Structure):
    _fields_ = [(name, QWORD) for name in ('ReadOperationCount', 'WriteOperationCount',
                'OtherOperationCount', 'ReadTransferCount', 'WriteTransferCount', 'OtherTransferCount')]


class EXTENDED_LIMIT(C.Structure):
    _fields_ = [('BasicLimitInformation', BASIC_LIMIT), ('IoInfo', IO_COUNTERS),
                ('ProcessMemoryLimit', C.c_size_t), ('JobMemoryLimit', C.c_size_t),
                ('PeakProcessMemoryUsed', C.c_size_t), ('PeakJobMemoryUsed', C.c_size_t)]


class BASIC_ACCOUNTING(C.Structure):
    _fields_ = [(name, C.c_int64) for name in ('TotalUserTime', 'TotalKernelTime',
                'ThisPeriodTotalUserTime', 'ThisPeriodTotalKernelTime')] + [
                (name, DWORD) for name in ('TotalPageFaultCount', 'TotalProcesses',
                                         'ActiveProcesses', 'TotalTerminatedProcesses')]


def _require_windows():
    if os.name != 'nt' or C.sizeof(HANDLE) != 8:
        raise RuntimeError('native 64-bit Windows required; no process launched')


class _WinAPI:
    def __init__(self):
        _require_windows()
        self.k = C.WinDLL('kernel32', use_last_error=True)
        for name, args, result in (
            ('GlobalMemoryStatusEx', [C.POINTER(MEMORYSTATUSEX)], C.c_int),
            ('CreateJobObjectW', [C.c_void_p, C.c_wchar_p], HANDLE),
            ('SetInformationJobObject', [HANDLE, C.c_int, C.c_void_p, DWORD], C.c_int),
            ('AssignProcessToJobObject', [HANDLE, HANDLE], C.c_int),
            ('TerminateJobObject', [HANDLE, C.c_uint], C.c_int),
            ('QueryInformationJobObject', [HANDLE, C.c_int, C.c_void_p, DWORD, C.POINTER(DWORD)], C.c_int),
            ('CloseHandle', [HANDLE], C.c_int),
        ):
            function = getattr(self.k, name)
            function.argtypes, function.restype = args, result

    @staticmethod
    def check(value, operation):
        if not value:
            raise OSError(C.get_last_error(), operation)
        return value

    def capacity(self, path):
        memory = MEMORYSTATUSEX()
        memory.dwLength = C.sizeof(memory)
        self.check(self.k.GlobalMemoryStatusEx(C.byref(memory)), 'GlobalMemoryStatusEx')
        return {'disk': shutil.disk_usage(path).free, 'memory': int(memory.ullAvailPhys)}

    def create_job(self):
        handle = self.check(self.k.CreateJobObjectW(None, None), 'CreateJobObjectW')
        try:
            limits = EXTENDED_LIMIT()
            limits.BasicLimitInformation.LimitFlags = 0x2000  # KILL_ON_JOB_CLOSE; no breakaway flags.
            self.check(self.k.SetInformationJobObject(handle, 9, C.byref(limits), C.sizeof(limits)),
                       'SetInformationJobObject(KILL_ON_JOB_CLOSE)')
        except BaseException:
            self.k.CloseHandle(handle)
            raise
        return handle

    def assign(self, job, process):
        # CPython Windows Popen owns the process HANDLE until Popen is released.
        self.check(self.k.AssignProcessToJobObject(job, HANDLE(int(process._handle))),
                   'AssignProcessToJobObject')

    def terminate(self, job):
        self.check(self.k.TerminateJobObject(job, 125), 'TerminateJobObject')

    def active(self, job):
        info = BASIC_ACCOUNTING()
        self.check(self.k.QueryInformationJobObject(job, 1, C.byref(info), C.sizeof(info), None),
                   'QueryInformationJobObject(BasicAccounting)')
        return int(info.ActiveProcesses)

    def close(self, job):
        self.check(self.k.CloseHandle(job), 'CloseHandle(job)')


def _threshold(capacity, disk, memory):
    if capacity['disk'] < disk or capacity['memory'] < memory:
        raise RuntimeError('capacity below threshold: ' + json.dumps(capacity, sort_keys=True))


def admit(path):
    """Native capacity sample; raises before launch if disk<1GiB or available RAM<3.5GiB."""
    _require_windows()
    sample = _WinAPI().capacity(Path(path))
    _threshold(sample, ADMIT_DISK, ADMIT_MEMORY)
    return sample


admission = admit


def _file_receipt(path):
    digest = hashlib.sha256()
    size = 0
    with path.open('rb') as stream:
        for chunk in iter(lambda: stream.read(1024 ** 2), b''):
            digest.update(chunk)
            size += len(chunk)
    return {'file': path.name, 'bytes': size, 'sha256': digest.hexdigest()}


def run(argv, cwd, env, out, timeout):
    """Return complete receipt (including failures); caller MUST require receipt['ok'].

    out is a NEW private directory below an existing parent. No shell or environment
    inheritance: env is the caller's explicit mapping, never recorded in the receipt.
    stdout.raw/stderr.raw are complete byte streams, never truncated. A 128MiB combined
    polled output budget aborts work (overshoot possible). No native qualification is
    inferred from successfully calling this helper. Non-Windows raises before writes.
    """
    _require_windows()
    if (not isinstance(argv, (list, tuple)) or not argv or
            not all(isinstance(a, str) and '\0' not in a for a in argv)):
        raise ValueError('argv must be a nonempty string sequence without NUL')
    if not isinstance(env, dict) or not all(isinstance(k, str) and isinstance(v, str) for k, v in env.items()):
        raise ValueError('explicit string environment required')
    if not isinstance(timeout, (int, float)) or not math.isfinite(timeout) or timeout <= 0:
        raise ValueError('finite positive timeout required')
    cwd, out = Path(cwd).resolve(strict=True), Path(out).absolute()
    if not cwd.is_dir() or not out.parent.is_dir():
        raise ValueError('cwd and output parent must already exist')
    out.mkdir(mode=0o700, exist_ok=False)
    stdout, stderr = out / 'stdout.raw', out / 'stderr.raw'
    start = time.monotonic()
    api, job, process = None, None, None
    receipt = {'argv': list(argv), 'cwd': str(cwd), 'exit': None, 'ok': False,
               'job_assigned': False, 'job_empty_confirmed': False, 'error': None,
               'cleanup_errors': [], 'minima': None, 'poll_seconds': POLL_SECONDS,
               'output_budget': OUTPUT_LIMIT, 'spawn_assignment_window': True,
               'limits': 'cooperative polling, no resource reservation or hard RSS/output cap'}
    with stdout.open('xb') as output, stderr.open('xb') as errors:
        try:
            api = _WinAPI()
            sample = api.capacity(out)
            receipt['admission'] = sample
            receipt['minima'] = dict(sample)
            _threshold(sample, ADMIT_DISK, ADMIT_MEMORY)
            job = api.create_job()
            process = subprocess.Popen(list(argv), cwd=cwd, env=dict(env), stdin=subprocess.DEVNULL,
                                       stdout=output, stderr=errors, shell=False, close_fds=True,
                                       creationflags=0x00000200)  # CREATE_NEW_PROCESS_GROUP, not BREAKAWAY.
            receipt['pid'] = process.pid
            api.assign(job, process)
            receipt['job_assigned'] = True
            while True:
                sample = api.capacity(out)
                receipt['minima'] = {k: min(receipt['minima'][k], sample[k]) for k in sample}
                _threshold(sample, ABORT_DISK, ABORT_MEMORY)
                if stdout.stat().st_size + stderr.stat().st_size > OUTPUT_LIMIT:
                    raise RuntimeError('combined RAW output budget exceeded')
                if time.monotonic() - start > timeout:
                    raise TimeoutError('child deadline exceeded')
                result = process.poll()
                if result is not None:
                    receipt['exit'] = result
                    break
                time.sleep(POLL_SECONDS)
        except BaseException as error:
            receipt['error'] = type(error).__name__ + ': ' + str(error)
        finally:
            # Even a normally exited parent may leave descendants. End the whole
            # assigned job and require zero active members before considering success.
            if job is not None:
                try:
                    api.terminate(job)
                    deadline = time.monotonic() + REAP_SECONDS
                    while api.active(job):
                        if time.monotonic() >= deadline:
                            raise TimeoutError('job members did not terminate within reap deadline')
                        time.sleep(POLL_SECONDS)
                    receipt['job_empty_confirmed'] = True
                except BaseException as error:
                    receipt['cleanup_errors'].append('job: ' + type(error).__name__ + ': ' + str(error))
                    # If explicit termination/query failed, closing the configured
                    # kill-on-close handle is the remaining containment mechanism.
                    try:
                        api.close(job)
                        job = None
                    except BaseException as close_error:
                        receipt['cleanup_errors'].append('emergency close: ' + str(close_error))
            if process is not None:
                try:
                    if not receipt['job_assigned'] and process.poll() is None:
                        process.kill()  # Direct parent only; escaped pre-assignment children are unproved.
                    receipt['exit'] = process.wait(timeout=REAP_SECONDS)
                except BaseException as error:
                    receipt['cleanup_errors'].append('process: ' + type(error).__name__ + ': ' + str(error))
            if job is not None:
                try:
                    api.close(job)
                except BaseException as error:
                    receipt['cleanup_errors'].append('close: ' + type(error).__name__ + ': ' + str(error))
            for stream in (output, errors):
                stream.flush()
                os.fsync(stream.fileno())
    receipt['seconds'] = time.monotonic() - start
    receipt['stdout'], receipt['stderr'] = _file_receipt(stdout), _file_receipt(stderr)
    # Final observation closes the already-exited/flush race; complete RAW remains archived.
    if receipt['stdout']['bytes'] + receipt['stderr']['bytes'] > OUTPUT_LIMIT:
        receipt['error'] = receipt['error'] or 'RuntimeError: combined final RAW output budget exceeded'
    if api is not None:
        try:
            final = api.capacity(out)
            receipt['final_capacity'] = final
            receipt['minima'] = {k: min(receipt['minima'][k], final[k]) for k in final}
            _threshold(final, ABORT_DISK, ABORT_MEMORY)
        except BaseException as error:
            receipt['error'] = receipt['error'] or type(error).__name__ + ': ' + str(error)
    receipt['ok'] = (receipt['error'] is None and not receipt['cleanup_errors'] and
                     receipt['exit'] == 0 and receipt['job_assigned'] and receipt['job_empty_confirmed'])
    # Atomic replace, file fsync. Windows directory-fsync is deliberately not claimed.
    temporary = out / 'receipt.json.new'
    with temporary.open('x', encoding='utf-8', newline='\n') as stream:
        json.dump(receipt, stream, sort_keys=True, indent=2)
        stream.write('\n')
        stream.flush()
        os.fsync(stream.fileno())
    temporary.replace(out / 'receipt.json')
    return receipt
