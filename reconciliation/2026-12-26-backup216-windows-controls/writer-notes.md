# Supplemental Windows probe controls — writer notes

Only `zz_probe_windows_controls_test.go` is new Go source, intended for `cmd/circula` over the unchanged COMPLETE11 candidate `a46db0f93863a2ce9fbd6239d4698453a22f21bf`, derived from exact PR216 head `6e7c999b7c02ff4f3f85256b68235c8f923a921f`. It is a Windows-only test supplement, not a replacement product patch or source-owner transfer. Do not apply to main alone; the helper APIs require PR216 plus the repair.

Three roots/four subtests, seven proposed test identities:

- `TestWindowsProbeRejectsInvalidObjects/directory`: prove directory and preserved child bytes, require public helper `held=false` with nonnil error.
- `TestWindowsProbeRejectsInvalidObjects/embedded_nul`: test an actually invalid NUL-containing path, require refusal and unchanged valid-prefix file bytes.
- `TestWindowsProbeRejectsSymlinkObjects/regular_target`: create actual Windows file symlink, positively verify `Lstat` mode and `Readlink` target before and after refusal; require unchanged target bytes.
- `TestWindowsProbeRejectsSymlinkObjects/dangling_target`: same actual symlink witnesses; require target remains absent and link destination/kind retained.
- `TestWindowsProbePreservesAccessDenied`: private regular non-symlink TempDir file, capture original non-NULL DACL bytes and protection bit; install an actual empty protected ACL, not a NULL ACL; positively require `os.Open` returns `ERROR_ACCESS_DENIED` before probing. Require probe returns false/error wrapping the SAME Windows error. Restore original ACL bytes and protected/unprotected state, query exact equality and verify file bytes. Cleanup is registered BEFORE the mutation and attempts restoration on all `Fatal` paths, reports restoration failures, then checks bytes after successful restoration.

Existing absent/unlocked/held controls are not duplicated. These tests call the public `probeLockHeld` entry point. Symlink/nonregular cases can be rejected at `Lstat` before `probeExistingLock`; no claim of direct backend reparse-branch coverage, arbitrary junction/reparse-tag coverage, path-replacement-race coverage, process isolation or universal filesystem security follows.

Symlink creation unavailable means test FAIL, never a passing skip. Filesystem/DACL fixture unsupported, nonmatching restoration, missing positive access-denied witness or altered error classification also FAIL, never skip/normalized success. Only the newly created regular file DACL is changed. Directory, owner, group, SACL, process token and privileges are not modified. The saved/compared scope is ACL bytes and protection bit, not the entire security descriptor or every control bit. No operations target user files or external systems.

All Windows API calls use standard-library `syscall.NewLazyDLL`/`LazyProc.Call`, with no new dependency. `SetNamedSecurityInfoW` returns DWORD status directly; the three BOOL query APIs use nonzero success and inspect last-error only on failure. ACL output uses tracked `unsafe.Pointer`, bounds checks against the captured Go descriptor buffer BEFORE reading the header/copy, and `runtime.KeepAlive`; no uintptr-to-pointer reconstruction of stored ACL addresses. ACL is copied as its self-contained binary data. Setting a zero-ACE eight-byte revision2 ACL denies access; a NULL DACL would instead grant access and is explicitly refused.

Primary API references inspected:

- [GetFileSecurityW](https://learn.microsoft.com/en-us/windows/win32/api/securitybaseapi/nf-securitybaseapi-getfilesecurityw): self-relative descriptor and size-probe contract.
- [GetSecurityDescriptorDacl](https://learn.microsoft.com/en-us/windows/win32/api/securitybaseapi/nf-securitybaseapi-getsecuritydescriptordacl): present versus NULL/empty DACL distinction.
- [GetSecurityDescriptorControl](https://learn.microsoft.com/en-us/windows/win32/api/securitybaseapi/nf-securitybaseapi-getsecuritydescriptorcontrol): WORD control output/DWORD revision.
- [SetNamedSecurityInfoW](https://learn.microsoft.com/en-us/windows/win32/api/aclapi/nf-aclapi-setnamedsecurityinfow): SE_FILE_OBJECT, DACL/protection flags and return status; owner/group/SACL excluded by mask. Unprotecting can trigger inheritance reordering, so equality is checked and a different restored DACL fails rather than weakening the comparison.

Independent source review requested pointer bounds/Go pointer-provenance safeguards; implemented before any native execution. The source remains unformatted by Go tooling and uncompiled/unexecuted here: no local Go/formatter/native Windows readiness probe or hosted job ran in this writer lane. Parent performs exact supplemental patch/tree proof and decides qualification after independent review. Source review cannot establish Windows API behavior, symlink privileges, ACL restoration, Go compilation or test PASS.
