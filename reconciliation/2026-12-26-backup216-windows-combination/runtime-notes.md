# Prepared Windows runtime helper

Only Python standard-library synthetic tests executed on the Linux host. No Windows API, native process, Go build/test, hosted job or product state was executed or changed by this writer.

## API

- `admission(path)` (alias `admit(path)`) samples disk availability and `GlobalMemoryStatusEx.ullAvailPhys`; refuses below 1 GiB free disk or 3.5 GiB available physical memory.
- `run(argv, cwd, env, out, timeout)` requires native 64-bit Windows before output creation or process spawning. `out` must be a new directory under an existing parent. `cwd` must exist. `env` is the complete explicit child environment; its values are not recorded. `argv` must be a nonempty string sequence without NUL. Commands use `shell=False` and no breakaway flag.
- `run` returns a dictionary, including nonzero child exits and execution/admission errors when the runtime can persist them. Callers must explicitly require `ok == true`, not merely `exit == 0`.
- Receipt fields include `exit`, `ok`, `error`, `cleanup_errors`, `job_assigned`, `job_empty_confirmed`, `admission`, observed `minima`, `seconds`, and `stdout`/`stderr` objects `{file, bytes, sha256}`. RAW `file` values are basenames relative to `out`: `stdout.raw` and `stderr.raw`. `receipt.json` contains the returned receipt.
- Every 0.2 seconds the helper samples disk/memory, combined RAW size and deadline. It aborts below 512 MiB free disk or 2 GiB available memory, above the 128 MiB combined output budget, or past the finite positive child timeout. RAW is preserved whole, not truncated.
- The helper creates a kill-on-close Job Object before spawning, assigns the child immediately after `Popen`, and explicitly terminates/query-drains the job even after normal parent exit. Job-drain and direct-child wait each have a five-second bound. Assignment or cleanup failures cannot qualify. If explicit job termination/query fails, closing the job handle is attempted before waiting for the child. Unassigned parent fallback only kills the direct parent.
- Receipt files are atomically replaced after file flush/fsync. Windows directory fsync is not claimed. Failure to create/flush/hash/persist output raises rather than inventing a complete receipt.

## Bounds

The process can run between spawn and assignment, and an early child may escape job membership. This module does not use suspended creation and must not be represented as eliminating that window. An assignment failure records failure, attempts direct-parent cleanup, and does not prove escaped descendants were reaped. Existing/nested runner job policy can deny assignment; the module fails closed rather than bypassing it.

Memory and disk samples are volatile shared-host observations, not reservations. Polling permits overshoot and is not a hard output/RSS/CPU cap. No process/job memory limits, whole-host audit, hostile executable containment, malicious child resistance, arbitrary-path security or universal termination guarantee is claimed. Python process creation, Windows API calls, filesystem operations, file hashing and receipt persistence are not forcibly interruptible by the polling deadline. Uncatchable controller loss before assignment remains outside containment. These limitations must remain visible in orchestration and qualification evidence.

The `ctypes` structures use explicit 32/64-bit integer widths rather than host-dependent `wintypes.DWORD`, allowing layout inspection on the 64-bit Linux preparation host. That inspection is not a Windows ABI/runtime test. Actual native host/API behavior, nested-job support, process-tree drain, output persistence and resource aborts still require native controls before relying on this helper for qualification.

## Executed checks

`python -m unittest -v test_windows_runtime.py`: 10 top-level Python tests PASS, 0 failures/skips. Synthetic controls cover non-Windows refusal before creation/spawn, expected 64-bit structure sizes/offsets, whole RAW/hash/receipt equality, explicit environment/no shell/no breakaway, both admission thresholds, both abort thresholds, nonzero exit receipt, assignment failure/direct-parent fallback, termination/query failure, output-budget refusal without truncation, and timeout refusal. All subprocess and Windows API paths in the synthetic tests are mocked; no real child was launched.

## Primary references consulted

- [GlobalMemoryStatusEx](https://learn.microsoft.com/en-us/windows/win32/api/sysinfoapi/nf-sysinfoapi-globalmemorystatusex): initialized `dwLength`, available physical memory, volatile samples.
- [SetInformationJobObject](https://learn.microsoft.com/en-us/windows/win32/api/jobapi2/nf-jobapi2-setinformationjobobject) and [extended limit structure](https://learn.microsoft.com/en-us/windows/win32/api/winnt/ns-winnt-jobobject_extended_limit_information): information class 9 and structure fields. Only kill-on-close is configured; resource memory limits are not.
- [AssignProcessToJobObject](https://learn.microsoft.com/en-us/windows/win32/api/jobapi2/nf-jobapi2-assignprocesstojobobject): nested-job restrictions, post-assignment membership, descendant inheritance and pre-assignment limitations.

Writer scope is only `windows_runtime.py`, `test_windows_runtime.py`, and this note. Publication and orchestration remain with the root coordinator. Native readiness and formal/product acceptance are not granted by this preparation.
