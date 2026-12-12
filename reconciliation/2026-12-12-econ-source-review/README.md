# Independent review: pure unwired economic core and simulator

Review completed 2026-12-12 against main `29a2a2714bf426e642245fa445b905baaa4a36a9`, tree `82455a3e102d3271d7f1c85d8594437aaa5a4fe6`. Merged PR165 introduced this pure, offline model; PR163's expansion specifications remain unadopted. This review neither adopts those specifications nor authorizes funding, caps, weights, targets, routes, migrations or activation.

## Findings

**P2 — Replay input serialization omits category count.** `internal/econ/controller.go:InputHash` length-prefixes strings and guardrail/breach lists, but emits category records without a count or a separate end marker. Validation allows control-character category IDs and arbitrary true breach-map keys. Two different accepted policy/state/snapshot inputs therefore have identical complete serialized bytes and the same hash: one has one category and two breach keys, the other has two categories and no breach keys. Their candidate category counts differ, contradicting the documented run-identity claim.

This is an ambiguity before SHA-256, **not a cryptographic SHA-256 collision**, a deployed exploit, or evidence that live rewards were affected. No service/API/page currently uses this package. The [independent report](independent.md) and [synthetic model](hash-model.py) give the complete source-level counterexample.

Root independently transcribed the pinned serialization into a Python standard-library model. The two modeled inputs produced the same **329 bytes**, SHA256 **5a524bf4d9bb7b7dcedc6702d6187b21a6086e2f95606f6863ba99e36d9a6c4e**. [Result](model-result.json) and [receipt](model-receipt.json) distinguish this executed Python model from unexecuted Go/application reproduction. The reviewer separately checked the model against source and the policies' validation constraints. No Go/compiler/application test was run for this finding.

Recommended source-owner repair: encode category cardinality (or another unambiguous structural boundary), advance the serialization domain/version so old/new identities cannot be confused, and add the paired-input regression plus unchanged-input/map-order stability controls. Restricting category characters alone is not a substitute for an unambiguous serialization contract.

**P3 — Accepted warmup can exceed the counter ceiling.** On 64-bit Go, `Policy.Validate` accepts MinWindows2147483648, while `Step` stops incrementing Windows at2147483647. Starting at NewState, the accepted configuration can never leave warmup. This is a source-confirmed boundary inconsistency, not a runtime reproduction. The default seven-window configuration is unaffected. Reject thresholds beyond the supported counter range, or consistently widen the counter; add boundary and validation regressions without selecting new policy defaults.

## Review coverage and limits

Root and the independent reviewer inspected controller validation/EWMA/clamping/guardrails/hash serialization, checked reward arithmetic and cap ordering, budget mutations, simulator ledger/reward accounting, deterministic generator, pair history, churn/participation reporting, scenario validation and existing tests. Complete file sizes, SHA256 and Git blob identities are in [source bindings](source-bindings.json). Mandatory contribution/convention/project records were consulted; main has no expanded specification directory to adopt. PR165's local test/fuzz/mutation statements remain inherited claims, not fresh execution or formal approval by this review.

No additional arithmetic or ledger defect was established in this bounded review. This is not an exhaustive security/bug audit, formal approval, full test qualification or proof of absence of other defects. Model limitations remain: synthetic agents, assumed activity response, predetermined population/churn, no real signup/adoption measurement, and activity/reward/retention counters that do not establish genuine active-new-user outcomes. Do not interpret simulator output as measured adoption or approved economic values.

The source stayed unchanged. No SDK/dependency/browser readiness, application tests, benchmark, stress/fuzz runs, SMTP, external target, product ref, PR mutation, workflow trigger, merge, deployment or activation is claimed. Python used its existing standard library only. Existing dirty oracle proposal files and other workers were preserved.

## Coordination and repository state

Own task CORE-econ-simulation-independent-review-20261212 claimed as a sole child at `4d2a51e13eb106d5be2f3bf0a7c480a2bb0d2d74`. Only this record is released after the assigned reviewer finished and work was preserved. Foreign/global raw state is unchanged; coordinator must never merge into main.

Fresh main remains29a. Four open PRs163/107/85/83 are unchanged; no own product branches/PRs/closures/merges/deletions. [Head inventory](heads.json) covers196 metadata heads in100+96+0 pages; not a semantic all-branch census. Twenty-nine inherited historical dispositions/unavailable anchors remain uncertain. Latest main CI48858266442 still fails with8successful jobs and the previously documented macOS hosted-runner communication failure, cause unknown. No rerun or pass transfer.

The global/foreground source and integration ownership remains unreconciled; this review does not inherit it. Existing source owner should prepare and qualify the two fixes in the appropriate existing candidate after fresh ownership/head guards, maintaining pure/unwired boundaries and all owner decisions. Protect exact-combination CI/formal/protection/native gates and separate actual-main verification. Prior oracle/auth/MFA/mail proposals remain as in the [previous checkpoint](https://github.com/djshellshoxxx/circula/blob/9747057cc3b36c405d442ff990e87b76030a8f89/reconciliation/2026-12-11-pr166-oracle-repair/supplement-20261212/README.md); their closed proofs were not repeated. SEC026/GOV021/recovery/closure/fifteen future holds and UX047partial remain. Whole Core unfinished.
