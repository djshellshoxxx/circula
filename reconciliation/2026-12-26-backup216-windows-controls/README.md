# Supplemental Windows public lock-probe controls

SOURCE REVIEW ACCEPTED; FORMATTING/COMPILATION/NATIVE EXECUTION UNEXECUTED.

Exact PR216 source `6e7c999b7c02ff4f3f85256b68235c8f923a921f`; unchanged COMPLETE11 base tree `a46db0f93863a2ce9fbd6239d4698453a22f21bf`. This adds only `cmd/circula/zz_probe_windows_controls_test.go` above that candidate. Supplemental tree `599224649024363a0f31c5cdffa622cd6f5486b4`,2706 tracked paths. Patch9283B/SHA25648ce73a48895248d9369bd6380f69a9bc0e14209cb5f5d13ce81ab9efbf00318. Go source8816B/SHA25650a5ff51afef9134208e80377f3f5bd5b2f968b54fcf58b6447b52a84ffbf297.

This is a test-only supplement, not a replacement production aid. [COMPLETE11 remains the coherent source repair](https://github.com/djshellshoxxx/circula/blob/9b9048ab5a8240f8d7fc4fd39cb9d67355e12836/reconciliation/2026-12-26-backup216-retention-repair/README.md). Do not stack older complete aids or apply this supplement to main alone. Existing source owner may add the file once after exact preimages/ownership reconciliation. No source adoption, product ref or integration transfer.

## Proposed native assertions

Three roots/four subtests/seven proposed test identities:

- `TestWindowsProbeRejectsInvalidObjects`: `directory`, `embedded_nul`. Establish an existing directory/child or existing valid filename prefix before probe; refuse false-unlocked result and preserve bytes.
- `TestWindowsProbeRejectsSymlinkObjects`: `regular_target`, `dangling_target`. Establish target bytes or absence, require actual Windows symlink and exact destination before probe; refuse and preserve destination/target bytes or absence afterward. Fixture creation failure is fatal, never a passing skip.
- `TestWindowsProbePreservesAccessDenied`: save non-NULL DACL bytes and protected/unprotected state; install a private-file empty protected DACL (deny-all, not NULL grant-all); require `os.Open` to produce actual ERROR_ACCESS_DENIED before probing; require the same error category and held=false; restore original DACL/protection and verify bytes. Cleanup is registered before mutation and attempts restoration on every setup/Fatal path, reporting restoration failures. This is DACL/protection restoration, not whole-security-descriptor identity.

All ACL changes stay on one newly created regular file inside the test's own TempDir. No directory/owner/group/SACL/token/privilege changes. Native ACL inheritance normalization must satisfy exact restoration assertions, not be waived. API-backed pointer provenance was repaired during independent review before any execution; no checkptr/race success is inferred. Source uses standard-library Windows API bindings only, with no added dependencies or licence selection.

The public `probeLockHeld` Lstat refusal is tested; this does NOT prove reaching the backend `probeExistingLock` reparse branch, junction handling, hostile-parent/path-race resistance, arbitrary ACL compatibility or general deletion safety. `acquireLock` is unchanged and outside this supplement.

## Evidence and remaining work

Independent source review `review-source.json` status ACCEPTED_SOURCE_REVIEW_NATIVE_UNEXECUTED. Writer/reviewer finished. Root's Python3.12.16 standard-library proof script and native Git2.56.1 executed; four fresh owned-index commands exit0 bind the exact new-file patch/tree. Missing unchanged blob bodies are permitted: this is not full local checkout/original commit ancestry, Go parsing, gofmt, compile, runtime or formal approval. No local Go SDK file was discovered; no known broken wrapper was probed and no local Go/browser readiness is claimed. No additional Python packages needed or installed.

Next execution must use a genuinely new reviewed Windows profile bound to the supplemental tree/source hashes, with formatting/compile gates and positive link/denial/restoration fixtures, complete RAW and source/SDK/GOMOD/Git-stamping controls. Keep every old closed profile untouched; do not reopen or rerun the old healthy profile for status. Report any unsupported symlink/ACL fixture as failed setup, not product success or waived coverage. Unchanged COMPLETE11's [selected native Windows result](https://github.com/djshellshoxxx/circula/blob/4f33fd9d4325da0f1092c95e937b2c5eda6c035a/reconciliation/2026-12-26-backup216-windows-controller/README.md) remains18top19subPASS+one original skip/one Unix exclusion on its ORIGINAL tree/mode. It does not qualify these seven proposed identities or this combination. Existing owner retains full intended-combination/TRACE-once/current required CI/native/race/formal/protection/serialized guarded merge and separate actual-main checks.

Main92e00eb4d805d62d62c84956b86c43b3b71a4350 and all31PR heads/bases unchanged at entry. Branch metadata100+100+62+0; no names added/removed, only coordinator changed. Broader semantic classification incomplete/29 inherited historical dispositions uncertain. Global owner ACTIVE/workers_finished=false, quiet CI/own release is not termination. Coordinator never main. No product branches, product ref/PR mutations, merges, workflows, jobs, reruns, cancels, activation or deployment. All SEC-026/GOV-021/recovery/future15/PR177/practical-mail/CPS holds retained. Preserve all prior roots/RAW/SDK/cache; no cleanup or lost-RAW reconstruction.
