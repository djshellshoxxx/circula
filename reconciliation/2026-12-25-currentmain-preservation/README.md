# Current-main preservation and QA-041 detector repair

December 25, 2026 Pacific. This coordination evidence is never a product branch or a merge candidate. The global source/integration owner remains active; this round owns only its isolated reconciliation and detector repair aid.

## Refreshed source and queue

Actual main is `92e00eb4d805d62d62c84956b86c43b3b71a4350`, Git tree `4257381893b828d1a0e14989bb2c81bd3ca9cfcd`. The separate Git commit metadata binds this tree; the recursive-tree endpoint's top-level `sha` was a commit SHA and must not be used as a tree ID. Native serialization independently reproduces all 182 subtree IDs. Current main has 2,711 tracked blobs.

The old complete27 aid at [the December 20 release](https://github.com/djshellshoxxx/circula/blob/bba814b86e9705760195f2c8f564ca59ba62d23b/reconciliation/2026-12-20-core27-runtime/README.md) must **not be applied wholesale to current main**. Its 62,713-byte public patch was read and source-recovered against exact old preimages, with independent byte/blob/hash review. That is source recovery, not reconstruction of historical test output or renewed runtime qualification.

| Old aid paths | Current disposition |
|---|---|
| go.mod, go.sum, legal dependency catalogue (3) | Byte-identical to old final; remove from missing-adoption queue. |
| Eight service test files | Newer alternative seed logging and reporter propagation; preserve current implementation. |
| Three docs | Newer authoritative content; regenerate TRACE only for an intended source combination. |
| Eight other test files | Old preimages remain, but no standalone missing-feature inference: current main has a different seed guard. |
| app.js and Node test file | Old preimages remain; the timer2 repair is still unique by selected source comparison. Owner selectively reconciles it into the appropriate current UI candidate. |
| Three old testrand files absent | Absence does not prove missing seed-reporting behavior. Do not start a competing helper rewrite. |

PR metadata now reports 170/171/179/183 merged and 83/85/107/167/172/173/174 closed without merge. These records remove them from the open queue; this review does not newly prove every closed PR's semantic preservation. Do not reclose or remerge them. PR177 and PR163 retain their holds. New governance/SDK/protocol branches remain separately owned; titles and implementation are not owner policy approval.

The full head-name/SHA census is 262 heads, pages 100+100+62+0, versus historical213: 53 added names, four removed names, seven changed common names. All31 open PR changed-file lists were paginated; none touches `internal/testutil/seed_report_test.go`. New/changed branch content classification is incomplete outside this selected preservation map. The 29 inherited historical semantic dispositions remain uncertain. Current main CI metadata includes cancelled runs; no current-main product qualification is inferred from old main182 evidence.

## Localized detector repair

Current main's lexical detector unions identifiers across all arguments to a seeding constructor. It can accept PCG(a,b) when only a is logged, and can mistake a shared conversion/function name for a logged input. The isolated repair retains one obligation per nonconstant argument and excludes call targets when collecting seed/log input names. All14 existing planted controls remain byte-identical. Eight new controls comprise six expected baseline failures and two compliant positives.

This remains a lexical guard. It does not establish runtime value equality, full expression/dataflow reporting, scope resolution, const-shadow safety, logging receiver identity, dot-import coverage, or reporting across function boundaries. QA-041 remains partial; no policy, runtime RNG, workload, or production code changes are proposed.

Native qualification is pending. The intended profile requires exact six RED negatives on unchanged main plus the appended controls, candidate full testutil normal/race including the repository scan, vet, gofmt, one TRACE generation/check, and a clean VCS-stamped CLI build. Selected Linux evidence will not qualify full-repository/platform/formal/protection acceptance.

## Environment and preservation

Local Python3.12.16 standard library and Git2.56.1 executed successfully. No third-party Python library is needed. `/usr/bin/go` is a different utility, so no local Golang readiness or execution is claimed. Prior December20 scratch/SDK/cache/RAW roots are unavailable in this executor; do not recreate lost RAW, delete prior artifacts, or transfer old qualifications to current source.

Native tree construction uses API-bound tree metadata and explicitly permits missing unchanged blob contents. It is not a full checkout or native original-commit/ancestry reconstruction. Two preparation corrections were evidence driven: correcting the root commit/tree SHA distinction, and permitting missing objects in write-tree. An unbound default-index diff could not read missing objects; the explicitly bound isolated index passes diff --check. None was a product test execution.

Keep all activation, privacy, security, future-module and owner-decision holds. No standard E2E/global setup, deployment, product-ref/PR mutation, merge, or integration takeover is authorized by this record. Preserve this new root and all remotely preserved historical records. Next source/integration owner adopts only qualified, current-preimage work in an appropriate existing candidate, satisfies required combined CI/native/formal/protection gates, and verifies actual main separately.
