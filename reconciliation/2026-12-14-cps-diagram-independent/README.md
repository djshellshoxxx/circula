# Independent CPS diagram qualification — 2026-12-14 Pacific

Exact PR167 head: fae35424097d4d1717d71bd5f023ef49f0ff8b83; main recovery anchor29a2a2714bf426e642245fa445b905baaa4a36a9. This independent run qualifies the newly added diagram slice on Python3.12, without editing the separately owned CPS branch or taking application/integration ownership.

## Actual acceptance

- Seven retrieved public source/input/generated files matched exact-commit Git blob SHA1 metadata before execution. Source-manifest.json records Git blob SHA1, SHA256 and byte sizes; the independent reviewer rechecked all seven.
- Python3.12.16 with existing jsonschema4.26.0/referencing0.37.0; imported reference.py was explicitly bound to the owned source directory. No dependencies were installed and no repository runtime/module was changed.
- Five named unittest methods passed: inventory, order/regeneration, graph rejection, state rejection, strict wire/schema rejection. Their 19 source-defined negative-control subcases are not19 separate named tests. Canonical GENERATED-DIAGRAMS.md freshness passed without --write.
- Graphviz2.42.4 rendered all four fixed DOT blocks to SVG. XML class-group counts matched architecture9nodes/7edges, controller11/14, settlement6/7, transaction8/10:34nodes and38edges total. This checks fixed graph inventories; it is not visual/manual accessibility review.
- Seven controlled child commands exited0, root controller exited0, source/controller guards passed, and all owned process groups were absent in this namespace. All14 stdout/stderr RAW file sizes/hashes independently matched receipts.

Source/controller read-only guard: seven original file hashes unchanged and controller SHA256 f07cbfde85a324093049e76447f10d0776cea8996af7f95ba0106553246c071e unchanged. No generator --write, source repair, Go/compiler execution, held fixture setup, PR mutation, branch/PR creation, merge, deployment or activation occurred. These are current native Python/Graphviz results; the earlier author's Python3.13 report was not reparsed or relabelled.

## Bounds

1GiB disk/3.5GiB host MemAvailable before each child; sampled once/second with512MiB disk/2GiB host abort floors and nominal60s deadline; owned-session kill/wait/reap. No aborts. Minimum sampled free disk12,844,720,128B and host memory7,082,983,424B are observations, not reservations or peak guarantees. Cgroup capacity is unknown; host memory is shared. Scans/syscalls are not independently interruptible wall-clock bounds. Process absence is namespace-only, and uncatchable controller loss/tiny spawn assignment/repeated signal limitations remain.

The seven fixed inputs total about29KiB; narrow literal ASCII identifier/label rules and current schema references were reviewed before execution. This is not arbitrary-graph scalability or general rendering/escaping certification. Mermaid text was checked by the suite but NOT rendered. SVG output was parsed, not visually/device accepted. No Go1.26.12 repository qualification, full protocol correctness, hosted CPS CI gate, formal proof, economic-policy adoption or activation is established.

RAW14files remain private0600 at local cps-diagram-independent-20261214/execution/raw. Publication includes derived receipts, results, guards, versions, controller and exact source manifest, not RAW/source duplicates/dependency binaries. Local actual-RAW review is not durable RAW reparse proof. All new source/controller/RAW/SVG inputs and evidence were retained; no cleanup or lost-original reconstruction occurred. Only these seven source files and this controller were hash guarded; no whole-host/cache/original-worktree invariance is claimed.

## Coordination and remaining work

Isolated review/execution claim54edbffe65e123c4e4f19fc9a8644375d059e56e, parent0991df047cdc2a342ca679b46280fd5ceba278de. Only owned task/evidence are published on the coordinator branch, which must never merge into main. Independent review is recorded in review.md, not formal approval.

Five open PRs at inventory:167 plus unchanged163/107/85/83. Main29a and GLOBAL foreign integration owner/workers_finished=false remain unchanged; issue157 has no ownership release. Metadata197heads100+97+0; no new/removed names versus last round, only CPS head advance and prior expected coordinator change. This is not all-branch semantic proof;29 inherited historical dispositions/unavailable anchors remain uncertain.

Existing CPS owner retains PR167. Remove missing-independent-execution from this exact diagram slice only. Still required: Mermaid rendering if claimed, required-toolchain Go repository qualification, explicit CPS CI coverage, unified arithmetic/decision work, standalone JS preflight and wider source/model reconciliation per owner. PR description still needs refresh; prior historical no-adapter/no-runner statements and persistent replay harness are already addressed. No takeover or generic merge-permission request.

Core prepared24 repairs remain isolated and CLOSED within original qualification bounds: [814b82ed record](https://github.com/djshellshoxxx/circula/blob/814b82edced2f9950c7c5f8b8864f675bde128ab/reconciliation/2026-12-13-trade-listing-correction/README.md). No old Core proof was rerun or transferred to CPS. Required Core source/integration ownership, exact published combination, formal/protection and actual-main gates remain unresolved. All policy/future-module/SEC026/GOV021 and privacy holds stay intact; Core remains unfinished.
