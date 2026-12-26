# Isolated native Windows COMPLETE11 qualification

Exact source head `6e7c999b7c02ff4f3f85256b68235c8f923a921f`, baseline tree `5ab754376332c0ca38c0925766450594730c73a0`, unchanged COMPLETE11 candidate `a46db0f93863a2ce9fbd6239d4698453a22f21bf`. Existing source and integration owners retain authority. No product aid replacement, PR adoption, activation or deployment.

This genuinely new Windows profile preserves the [original source repair](https://github.com/djshellshoxxx/circula/blob/9b9048ab5a8240f8d7fc4fd39cb9d67355e12836/reconciliation/2026-12-26-backup216-retention-repair/README.md) and [prepared Windows oracle](https://github.com/djshellshoxxx/circula/blob/29d332d7f84fe191c7c26f0589c5679d5c036689/reconciliation/2026-12-26-backup216-windows-preflight/README.md). All older closed profiles remain untouched.

## Scope and required evidence

Native Windows amd64, Go1.26.12, CGO0, normal mode only. Source-specific expectation is 18 applicable top-level roots and 19 subtests PASS, one original explicit Windows skip, one Unix build exclusion. Original assertions unchanged. Race/fullsuite/native macOS/dedicated reparse-point and invalid-path/access-denied controls/formal approval/protections/full PR acceptance remain outside this selection. Crosscompile history and Linux tests do not supply native Windows results.

Before product tests, four native runtime controls must demonstrate a positive child, actual descendant drain, expected deadline abort, and expected output-budget abort, with markers, full RAW, assigned-job and empty-job evidence. Controls fail closed before Go on setup/containment mismatch. These are tooling controls, not four product tests. The temporary 1024-byte output-control budget is restored; product commands retain 128MiB polled output budget. No native success is inferred from Python mocks.

Windows Job Objects use kill-on-close and explicit terminate/query-empty/reap. Assignment occurs after Popen: the spawn-to-assignment window remains uncontained and short-child assignment failure is an error. Nested outer jobs/platform permissions are tested rather than assumed. Cooperative .2s polling, 1GiB disk/3.5GiB available-memory admission, 512MiB/2GiB abort thresholds, 900s child/1800s product-controller/40min job limits, Go700MiB soft heap and p2. No hard RSS/output caps, reservations, universal process escape protection or whole-host audit. Resource polling does not run continuously inside external setup-go action; admission is checked before SDK and fresh native controller/each child.

Both checkouts preserve LF through core.autocrlf=false before checkout; hashes are not normalized. Actual workflow matches reviewed prefix bytes before SDK. Seven hashed inputs, exact request pre/post, nine preimages, exact source/candidate Git trees, 2703/2705 tracked-file content manifests and six SDK-file pre/post commitments are checked. Native ordinary local candidate commit retains actual PR source as sole parent and VCS stamping stays enabled. No hooks/signing bypass. Complete command receipts and RAW plus executed inputs/preimages are archived; SDK/compiler/module caches are excluded from upload and not claimed archived. Failure snapshots preserve source/SDK pre/post where reached.

## Local preparation

Python3.12.16 stdlib only; no additional packages needed/installed. Root17 Python methods PASS (10 mocked runtime, 3 input/source/platform gates, 4 mocked native-control orchestration). These are not Go/native Windows tests. Reviewer found receipt-relative-path, Windows checkout byte preservation, cache artifact scope and failure-manifest persistence issues; all repaired before any native attempt. Earlier Windows oracle defects were repaired in its frozen checkpoint. No product assertions weakened.

Independent prelaunch review is recorded in review-prelaunch.json. Runtime source notes retain exact limitations. Request was PREPARED_NOT_OPEN until all seven final pins and prelaunch review were bound. Native status must come from terminal result/receipts and archived original inputs, not this document or launch journal.

All holds preserved: SEC-026, GOV-021/reviewer recovery, fifteen separately owned future modules, PR177 defaults/retention policy, practical mail/CPS. Do not merge coordinator into main. Global active ownership/workers unfinished is not released by this isolated work. Existing owner adopts COMPLETE11 once and qualifies intended combination/TRACE/current required CI/native/formal/protections and ordinary serialized guarded merge plus separate actual-main checks.
