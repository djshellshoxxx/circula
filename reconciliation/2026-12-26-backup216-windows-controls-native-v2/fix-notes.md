# V2 ACL restoration fixture repair — source only

V1 source remains untouched at `../circula-backup216-windows-controls-native-20261226/zz_probe_windows_controls_test.go` (8816B/SHA25650a5ff51afef9134208e80377f3f5bd5b2f968b54fcf58b6447b52a84ffbf297). Its native run reached the genuine access-denied witness and the probe's preserved ERROR_ACCESS_DENIED result. It then failed its exact original-DACL/protected-bit restoration check. The V1 diagnostic did not print the original protection bit or either ACL's contents/hash; inheritance-driven ACL normalization is a hypothesis, not a proven account of the byte difference. No product defect is established by this fixture failure.

## Changed source

- Retain the original self-relative security descriptor returned by `GetFileSecurityW(DACL_SECURITY_INFORMATION)` before mutation, rather than discarding it after extracting its DACL.
- Separate descriptor reading from unchanged non-NULL DACL parsing/protected-bit inspection. Preserve typed `unsafe.Pointer`, descriptor bounds and `runtime.KeepAlive` protections.
- Keep the protected empty-DACL mutation through `SetNamedSecurityInfoW` unchanged. No protected baseline is seeded and no denied-access/probe assertions are removed.
- Restore through test-only `SetFileSecurityW(path, DACL_SECURITY_INFORMATION, originalSD)`, supplying the captured descriptor and its original protected bit without asking `SetNamedSecurityInfoW` to recompute an inherited ACL. This low-level API is documented obsolete for general applications; it is used here only for exact snapshot replay in the private fixture. Native behavior is still a hypothesis until a new run passes all original assertions.
- Before restore, parse and require the saved descriptor's protected bit to equal the captured original flag. Owner/group/SACL are not requested or set. Only the newly created regular file in this test's TempDir is affected; no directory/token/privilege changes.
- Retain the exact `bytes.Equal` DACL comparison, original protected-bit comparison, actual ERROR_ACCESS_DENIED precondition and probe error, target-byte equality, and cleanup restoration attempts/reporting. No canonicalized equivalence or assertion waiver.
- On exact restoration failure, report original and observed protected bits, ACL lengths and SHA256 values. This improves diagnosis without dumping the synthetic ACL itself or changing pass criteria.

## Primary sources consulted

- https://learn.microsoft.com/en-us/windows/win32/api/securitybaseapi/nf-securitybaseapi-getfilesecurityw — returned descriptor is self-relative; DACL retrieval uses caller/owner READ_CONTROL rights.
- https://learn.microsoft.com/en-us/windows/win32/api/securitybaseapi/nf-securitybaseapi-setfilesecurityw — accepts a security descriptor, returns BOOL/last-error, requires WRITE_DAC or ownership for DACL writes; documented obsolete in favor of SetNamedSecurityInfo.
- https://learn.microsoft.com/en-us/windows/win32/secauthz/automatic-propagation-of-inheritable-aces — SetNamedSecurityInfo/SetSecurityInfo impose automatic inheritance rules, including ACL transformations.
- https://learn.microsoft.com/en-us/windows/win32/secauthz/security-information — DACL mask selects only DACL; some higher-level SECURITY_INFORMATION members are specific to SetNamedSecurityInfo.
- https://learn.microsoft.com/en-us/windows/win32/secauthz/security-descriptor-control — SE_DACL_PROTECTED denotes protection; inherited/default/self-relative control fields have distinct meanings.

The sources support the API distinctions and the restoration hypothesis. They do not guarantee byte-identical ACL replay for every Windows filesystem/version. The strict native re-read assertions remain the acceptance gate. No Microsoft Q&A answer was relied on.

## Verification bounds

Only source editing/review preparation and Python standard-library hashing/diff inspection occurred in this lane. No gofmt, Go compilation, Go test, native Windows API or fixture execution, hosted job, publication, old-profile mutation or product change occurred. The three test roots/four subtests/seven identities and all refusal/preservation assertions remain. V1 RAW/files must remain preserved. Root must bind a genuinely changed V2 source tree, obtain independent source review, then run the fresh native profile; this is not an Actions rerun or a native pass claim.
