# COMPLETE11 native Windows preflight

Source-only preparation for the existing PR216 candidate, not a product change or Windows qualification.

Source head `6e7c999b7c02ff4f3f85256b68235c8f923a921f`; candidate tree `a46db0f93863a2ce9fbd6239d4698453a22f21bf`. The complete repair remains the unchanged [COMPLETE11 aid](https://github.com/djshellshoxxx/circula/blob/9b9048ab5a8240f8d7fc4fd39cb9d67355e12836/reconciliation/2026-12-26-backup216-retention-repair/README.md). No alternative patch, source adoption, integration transfer or old workflow modification.

## Definite portability blockers

| Source | Windows disposition |
|---|---|
| Baseline `cmd/circula/lock_symlink_unix_test.go:1`, blob `d7b31e97d08fd1ad85f36fae1d8f803fa38f9f9c` | Build constraint `unix` excludes `TestAcquireLockDoesNotFollowSymlink`. |
| Candidate `backup_retention_test.go:309–312` | `TestBackupRetentionRefusesSymlinks` explicitly skips with `symlink privileges vary on Windows`. Privileged runner configuration does not remove this unconditional skip. |
| Existing Linux `qualify.py:59,78,103–104,159–161,385–419` | Linux SDK paths, `/dev/null`, `O_DIRECTORY`, `/proc/meminfo`, and Unix process groups require a new Windows controller. Changing `runs-on` alone is invalid. |

Prepared Windows expectation: 18 applicable top-level tests and 19 required subtests PASS; one separately recorded existing skip; one Unix build exclusion; one package PASS. These are source-derived expectations, NOT executed Windows results. The 19 identities originate in the preserved Linux summary and were source-reviewed for Windows applicability. Every missing identity, unexpected skip/failure, duplicate terminal and package mismatch is rejected by `windows_results.py`. Its `native_execution_claim` is deliberately false: the oracle alone cannot attest platform, source binding or environment.

The remaining 18 selected roots have no explicit Windows skip in the inspected selected source. The selected rollback test omits a Unix permission assertion on Windows, not the test itself. Four hardlink controls fail if unavailable; none skips. Same-volume hardlinks, file IDs and `os.SameFile` must be demonstrated natively. `fastSeedVerifyDB` closes its store before returning (baseline `backup_verify_test.go:19–41`, blob `3f67304fe320c602604246aa52262ecb4e5c594d`). Source review found no fixture-owned persistent store there; this is not runtime cleanup proof.

## Prepared tooling and checks

Python 3.12.16 standard library executed successfully. No extra Python packages needed or installed. `python -m unittest -v test_windows_results.py`: 3 top-level Python tests PASS, including 14 stream-rejection subcases plus a duplicate-required-identity control. Positive stream is synthetic, not Go output. No Go, compiler, formatter, native Windows/macOS, controller or hosted job executed. No local wrapper probes. No source regression or Windows product defect established.

## Next executable acceptance

Create a genuinely new native Windows profile, leaving closed profiles untouched. Bind exact source/COMPLETE11 preimages/candidate tree, SDK and original module manifests; preserve VCS stamping with explicit Git binding. Verify actual Windows host/toolchain and same-volume hardlink/file-ID support before tests. Implement Windows resource admission, bounded output/process-tree termination and complete receipt capture; the current prepared oracle is not a process controller.

Run the 18 applicable roots and all 19 source-bound subtests with the original assertions. Record the one existing skip and build exclusion explicitly. Keep original three lock probe controls, intact and signed/encrypted positive pruning, corruption preservation, configured trust refusal and all four hardlink aliases. Add dedicated native Windows reparse/dangling-link controls preserving target bytes/absence, and directory/invalid-path/access-denied error controls. Their missing execution is not covered by the existing skip or crosscompile. Refuse unexpected skips or setup-only successes. Preserve complete Go JSON/RAW, source/toolchain pre/post bindings and cleanup evidence. A further race mode needs its own actual cgo/toolchain qualification; no race assertion is inferred from normal execution.

Existing source owner still owns adoption once into the existing candidate, intended-combination TRACE once, full current required CI/native/formal/protection gates, ordinary serialized guarded merge, and separate actual-main checks. Global owner remains active/workers unfinished. Quiet CI or this isolated release does not prove termination or transfer. Inherited deletion-error reporting remains unresolved and was not reproduced or repaired here.

## Reconciliation

Main remains `92e00eb4d805d62d62c84956b86c43b3b71a4350`; PR216 and all 31 open PR heads/bases unchanged at entry. Branch metadata pagination 100+100+62+0; broader semantic classification incomplete and 29 inherited historical dispositions uncertain. No product branches, source ref changes, PR mutations, merges, deployment, activation or jobs. All SEC-026/GOV-021/recovery/future-module/PR177 holds preserved. Independent source and prepared-oracle review recorded separately. No formal approval or native qualification transfer.

Independent review found premature package completion/parent lifecycle and duplicate-required-identity gaps in the first prepared oracle. Root repaired both and added negative controls before publication. One repair command used the wrong working directory and failed before edits; the following old two-test run is not final acceptance. Corrected edits and the final three-test run passed. No product/Go test failure or weakened assertion.
