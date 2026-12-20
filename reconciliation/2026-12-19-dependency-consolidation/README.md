# Dependency consolidation: PR #169 preserved by #170

December 19, 2026 Pacific. Exact #169 head 92d8271df74aec5f1845a6b93c2cb320941a426f is source-superseded by open #170 head c36d2744202163f387240d8f55cef2c18f33a3ee. This is status-only consolidation, with no product integration or source-ref ownership transfer.

All three changed paths were read in full. Both Go manifests pin x/text v0.45.0 and both approved licence catalogs contain the same v0.45.0 / BSD-3-Clause row. All six checksum additions (x/mod .43, x/text .45, x/tools .53 pairs) match byte-for-byte in #170; all six obsolete checksum lines are absent. The only difference between the head files is #170's additional x/crypto .61 and x/sys .51 updates. All eight intended source additions are preserved; no distinct #169 requirement was found. Git ancestry diverges, so this conclusion comes from content.

Independent review confirmed full source preservation, exact heads, no human hold, empty reviews/inline threads, only unchecked queue comments and no dependent base among all 13 open PRs. Claim 299eb6969c528a23fb8edeb325bfece6a56e1384 owns this otherwise unowned status action. Global product integration remains assigned to its recorded owner.

## Qualification bounds

Both exact heads have eight ordinary successful checks, conditional native matrix skipped and Mergify neutral. The PR metadata reports older base29a; these checks do not qualify the current main 81ffa combination. Main still has x/text .44. #170 remains unmerged and must retain .45; preserve source refs and reopen/reconcile #169 if the successor drops its intent. No ignore command, source ref, test, workflow, protection or licence selection changes occur here.

#171 and #173 have successful ordinary recorded jobs, but their check lists lack the protocol-conformance job present in the current main workflow. Do not count that missing gate or native skips as passes on a refreshed candidate. #169/#170/#172 each have eight ordinary successes including protocol; #171/#173 each seven. [Exact snapshots](evidence.json).

## Next integration order

Continue #170 as the candidate containing the x/text intent; do not merge #169 separately. #172 libc/memory and #173 OpenAPI overlap module/checksum data: compose the intended graph, lockfile and licence catalog once, then qualify the actual combination. #171's scorecard action update is disjoint but still needs current workflow/base qualification. This is a dependency plan, not merge approval.

The [seven-file audit aid](https://github.com/djshellshoxxx/circula/blob/ae15f61740fed8bf4ac62aeaf58d473b67c76603/reconciliation/2026-12-19-gov018-preservation/README.md) remains pending owner adoption. No completed native profile was rerun. Global ownership, xSync uncertainty and substantive privacy/future holds remain unchanged. The coordinator must never merge into main.

## Completed disposition

PR #169 was closed unmerged at 2026-12-20T04:51:48Z (December 19 Pacific), after fresh exact-head/main/coordinator/dependent-base checks. Its body records preserving successor #170 and the limitations above. Postread and independent postverification confirmed the source head and branch retained, successor still open at its exact head, no dependent open bases and accurate evidence. No source branch or history was deleted or rewritten.

Open PRs decreased **13→12**. Main remains81ffa; no new product branch, source-ref update, merge, CI trigger, test execution, activation or deployment occurred. Census [inventory](inventory.json) covered 210 heads in pages 100 + 100 + 10 + 0, no name changes and only this coordinator advancing. Metadata does not newly prove 29 inherited historical dispositions. Final Actions inspection reports zero active/queued runs, not worker termination.

The owned consolidation task is released with independent reviewer finished. Global integration owner remains codex-autonomous-01a2318d-20261201 active/workers_finished=false; issue #157 still has two comments and no release and unpublished xSync remains unreconciled. Protection configuration remains unknown after prior 403, not queried again here. Product integration and all policy/privacy/future holds remain with their recorded owners.

A local JavaScript publication-assembly syntax error occurred before any nested tool executed; it was corrected before the validated guarded publication. No tests or ref updates were affected.
