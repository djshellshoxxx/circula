# PR234 / UI2 source consolidation

Source-only snapshot completed 2026-12-27 05:27 UTC (December 26 Pacific). Worker finished: **true**. No product source, old evidence root, refs, PR, workflow or coordinator state changed. Root remains sole publisher. Python standard library and Git were available; no extra packages were needed. No Go, Node, browser, E2E setup, native qualification or Actions rerun was executed.

**Conclusion:** current PR234 implements the long-delay callback correction already present in UI2, with a distinct new 30-day regression. It remains a partial overlap with the complete UI2 aid. Its latest CI is now API-green; the earlier traceability failure is not the current head's status. Neither redundant closure nor full UI2 preservation is established.

## Exact revisions and current API evidence

| Item | Observed value |
| --- | --- |
| PR | #234, open, draft, unmerged; metadata mergeable=true |
| Head | `6ad5a5153fc7c1960ce6c2a0e548b3ed0255421a` |
| Base and separately read current main | `92e00eb4d805d62d62c84956b86c43b3b71a4350` |
| Compare | ahead 3, behind 0; merge base exactly current main |
| Current main tree | `4257381893b828d1a0e14989bb2c81bd3ca9cfcd` |
| Changed paths | exactly `internal/web/static/app.js` (+1/-1), `scripts/test_app_messages.cjs` (+16/-0) |
| Discussion/review queries | comments=[], reviews=[], review_threads=[] |
| CI | run `52011724477`, pull_request, attempt 1, exact head, completed/success; updated `2026-12-26T22:14:13Z` |
| Checks | all 10 returned with exact head: 8 Actions success, conditional native matrix skipped, Mergify neutral |
| Job steps | API reports traceability current, progressive helper tests and UI message regressions success |

Raw connector responses: `pr_info.json`, `mainBranch.json`, `compare.json`, `changed_files.json`, `comments.json`, `reviews.json`, `threads.json`, `run_full.json`, `runs.json`, `jobs.json`, `checks.json`. The complete returned changed-file list has 2 entries, matching PR metadata. Check total_count=10 matches the 10 returned entries. Empty combined legacy statuses (`status.json`) are not an absence of check-runs.

Exact-head workflow source (`ci_workflow.json`) line 80 invokes `node --test scripts/test_app_messages.cjs scripts/test_e2e_kbd.cjs`. Lines 134–145 make macOS/Windows qualification opt-in for PRs and define the native matrix; the skipped template job is not native passing evidence.

No current job logs/artifacts were read. Thus the job/step results above are provider API metadata, not an independent recount of 19 Node cases, browser assertions, Go results, executed checkout identity or actual-main qualification. PR body still says CI pending, but the newer run API says success. Prior local `circula-backup216-removal-linux-native-20261226/consolidation/pr234-review.json` recorded old head `eec443f9` run `52006054229` traceability failure; that old-head result must stay historical. Latest PR description reports the test relocation and red/green/19-case local results; those execution claims were not rerun here.

## Exact source comparison

The pinned UI2 source is the complete patch at `f9528653194226065376c7b0de2c36865cc1307f/reconciliation/2026-12-25-page-restore/complete-page-restore.patch`, not a claim that `f9528653` is a product commit. Its 9,628 bytes hash to `2aa548bfc011711c7664ea1457a6542c8d4aee2fe17f69e4ca05fa81ed8df08f`. Fresh API content was checked hunk-for-hunk against the exact main blobs using a strict Python patch reader. Resulting UI2 app/test bytes match both patch index blobs and pinned README hashes.

| Path | Main blob | PR234 blob | UI2 intended blob |
| --- | --- | --- | --- |
| app.js | `7df6980fa1e14e6c281361270b48f4256387c854` | `0dc2ab07febd40af9cb4cdaf551a68153e72ea2a` | `60de179602e6bc62fc6873ee981bae636426fb1a` |
| test_app_messages.cjs | `9519b3b426d26dac4825335bcd68bff3ee7f572b` | `ad8e6ecc8d0ede1cec24dc3f6bed948e56d2a7f3` | `fc2c3b6ca5b75a261fe67987f52105724a4738a9` |

PR234 app is byte-identical to main after the one `setTimeout(show, ...)` to `setTimeout(schedule, ...)` replacement. Removing its single added test restores exact main test bytes, proving the inherited 18 test bodies/assertions are preserved. PR234 has 19 test declarations. UI2 has 24 declarations, with `[30,90]` generating two cases: 25 intended cases (18 baseline + 3 timer2 + 4 restoration), consistent with its pinned README. This is source counting, not execution.

Evidence snapshots use `.source.raw`; line numbers below refer to matching `.numbered.txt`. `source-comparison.json` gives all byte counts/SHA256/Git blob hashes. `pr234-to-ui2-*.diff` compares snapshots only and is **not** an integration patch: the tests diff removes PR234's distinct new regression because the UI2 snapshot predates it. Strict exact-preimage application of UI2's complete app patch to PR234 rejects at line 124, so this main-based aid cannot simply be stacked unchanged onto PR234.

| Behavior/assertions | PR234 exact source | UI2 exact source | Finding |
| --- | --- | --- | --- |
| Recheck after capped timer | app line 124 recursively calls schedule, cap `2147483647` | app lines 126–133 recheck remaining and recurse | Implemented overlap; current PR preserves cap fix |
| 30-day regression | tests lines 155–169: hidden at cap, later warning, supplied `later` text, eventual ended/draft retained | tests lines 106–126 cover 30/90 days, repeated chunks, empty message/no requests, extension/ended/draft | Behavioral overlap, assertions differ; PR's new body is not verbatim in UI2 |
| 90-day repeated chunks and near-cap whole-second boundary | absent from added test | tests lines 106–138, including 353ms remainder | Additional UI2 assertions absent PR234 |
| Re-evaluate immediately on persisted restoration | no session pageshow listener; final call only app line 143 | app lines 153–155 call schedule only if event.persisted | Concrete UI2 trigger absent PR234 |
| Direct ended presentation when absolute expiry passed | app lines 123–124 call show for all ms<=0; show lines 108–114 shows warning then queues over with delay0 if expired | app line129 calls over directly; line117 sets safe login return | UI2 immediate ended/safe-return path absent; PR may need another timeout task before ended |
| Restore into final two minutes without delivering old timer | no added assertion | tests lines 483–500: warning state, cancelled old timer, exactly one remaining timer, stale history sentence, no fetch/draft retained | Absent PR234 |
| Restore after expiry without a timeout task | no added assertion | tests lines 502–521: ended, extension hidden, zero timers, safe return and unsafe `//` refusal, no fetch/draft retained | Absent PR234 |
| Backwards clock after warning | schedule only clears warnTimer; no re-hide/reset branch | app lines 123–133 clear both timers/reset handles/hide stale box; tests lines 523–544 prove old endTimer cancellation and rescheduling | Absent PR234 |
| Nonpersisted event control | inherited freshness/loading event tests remain, no session restoration control | tests lines 546–568 retain session timer identities/state in hidden and shown cases | Dedicated UI2 session assertion absent PR234 |
| Existing session/extension/fixed-session/selected-zone/draft contracts | all main bytes preserved except added regression | UI2 patch leaves old bodies unchanged and adds harness listener-list/jumpClock support | Preserved source, not requalified runtime here |

## Hidden tabs and BFCache are related, distinct triggers

Both concern an absolute deadline while timers may deliver later than expected. PR234's recursive callback rechecks the clock whenever the warning timer actually runs, so it overlaps the capped/delayed callback path. It does not run a session recheck merely because a cached document returns. The existing app pageshow listeners at lines 57 and 74 concern loading/freshness only; the session closure has no restoration listener in PR234.

If the warning callback runs after absolute expiry, PR234 goes through show() then schedules over() at zero delay; UI2 goes directly to over(). That is a source call-flow distinction, not a new runtime reproduction. UI2 specifically supplies persisted pageshow rechecking and clock rollback cleanup. Neither snapshot contains a visibilitychange handler. A general hidden-tab-to-visible guarantee, browser throttling ordering, real device behavior or full UX-030 acceptance therefore cannot be inferred from either this diff or API-green CI. Persisted BFCache restoration is not interchangeable with ordinary hidden-tab visibility changes.

## Ownership, historical proof and remaining limits

Live protocol read before review; coordinator ref later resolved to `a1424408b2eacee9dafe1a71a9144efd9a2ac819`. Pinned state at that commit has blob `699096ae7a6dd56f29ba4da423b47147ee9320c4`, matching the entry live read: global status active, owner/integration_owner `codex-autonomous-01a2318d-20261201`, workers_finished=false. Source_workers_finished=true does not release the global owner. xSync remains unreconciled; SEC026/GOV021/privacy/fifteen-future-module and other existing holds are unchanged. This worker has no integration/adoption/policy authority.

Pinned UI2 README records closed Node and selected synthetic native BFCache evidence and detailed limits. Only its README and exact patch were re-read here; original old browser ZIPs, RAW, controllers and assertions were not re-audited or reconstructed. Their source bounds remain inherited. Latest PR234 API-green does not transfer those UI2 proofs to PR234 or prove their adoption. No redundant closure, protection/formal approval, native/device/full UX-030, authenticated Go browser application, actual server expiry or combined candidate acceptance is concluded.

The concrete remaining source consolidation is the broader UI2 restoration/expiry/rollback behavior and assertions above, while preserving the current PR234 work. Choosing an existing candidate and adopting/reconciling once belongs to the recorded source/integration owner; this report creates no new combined product patch and authorizes no merge.

## Reproduction / commands

`python3 compare_sources.py` is the only new analysis script. It uses stdlib JSON/hashlib/pathlib/re/difflib, exact source-context matching, Git blob hashing and byte equality; exit0. It creates only new evidence snapshots/comparisons under this directory. Shell reads used pwd/rg/ls/sed plus Python JSON inspection. One read-only `git --git-dir=.../native-objects.git cat-file -t f9528653...` returned missing object; fresh GitHub API source reads supplied the bytes instead, without fetching/updating refs. No lost RAW reconstruction.

Read-only GitHub commands: get_pr_info, fetch_pr_comments, list_pull_request_reviews, list_pull_request_review_threads, get_pr_diff, fetch_file (exact main/head/UI2 refs and live/pinned protocol/state), fetch_commit_workflow_runs, get_commit_combined_status, fetch_workflow_run_jobs, and fetch GETs for main branch, coordinator ref, exact-head check-runs, exact CI run, PR files and main...head compare. Initial calls using the wrong repo argument key returned explicit binding errors; corrected repo_full_name calls produced the retained final responses. No read error was treated as a pass.

Runtime/product test coverage in this lane: **zero executed**. Coverage is exact two-file source/patch comparison, current PR discussion/review/check metadata and coordinator preservation only. No CI logs/artifact test recount, protection/ruleset assessment, broader PR233 scan review, full repo/Go/browser/runtime/native/device/security/formal validation, adoption, publication or integration.
