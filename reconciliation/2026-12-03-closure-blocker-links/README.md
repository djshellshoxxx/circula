# PER-017 closure blocker text links — verified isolated correction

The closure preview now renders each recognized disputed-transaction blocker as a text link to that same network's existing trade page. An administrator can follow it to the matching dispute. Unknown or malformed blocker strings remain escaped, visible and unlinked. Existing raw service blockers still gate the close form and refusal. Production changes are confined to the web view in `h_admin_network.go` and `templates/admin_network.html`; no service, domain, API, route, schema, authorization, closure scheduling, notice, consent, CSRF, ledger or default policy changes.

The isolated source is **not merged, enabled on main, deployed or a fully qualified integration candidate**. Global source/L9/foreground ownership remains unreconciled and is not inherited by this lane. This checkpoint closes only the focused blocker-link correction, not whole PER-017 or Core.

## Actual native results

Official installed Go1.26.11, Linux6.18.64 x86_64/amd64, CGO1, correct GOMOD, GOWORK off, inherited HOME/default GOSUMDB and reused caches. Builds explicitly bound Git directory/worktree with `-buildvcs=true`; runtime Git selectors and denylist child marker were absent. Complete `internal/web` package compiles preceded the anchored focused selection.

| Changed attempt2 phase | Actual result | Compile / execution seconds |
|---|---|---|
| RED7496d6c | Exactly32 named:27PASS,5FAIL (four missing-link assertions plus parent),0SKIP | 9.710 / 2.131 |
| GREEN2b624ae normal | Same32 names:32PASS,0FAIL/SKIP | 5.285 / 2.321 |
| GREEN2b624ae race | Same32 names:32PASS,0FAIL/SKIP/race warnings | 12.487 / 26.552 |
| Formatting / web vet | Both exit0; formatter output empty | 0.009 / 1.173 |

These are10 parents and22 subtests, repeated normally/under race, not64 unique tests. Actual HTTP fixtures verify linked open/under-review/posting-pending disputes for a nonparty administrator, stale and blocked closure refusal, sampled network/transaction/dispute/balance/side-effect state preservation, exports in both formats, typed slug/reason/notice/CSRF guards, existing ordinary-member/nonmember/cross-network/missing-target/anonymous/MFA authorization boundaries, escaping and existing catalogue/form isolation. Sampled state is not whole-database byte invariance. Fallback mapping validation is also source reviewed; fallback markup checks are not browser computed-style or assistive-technology acceptance.

Controller session59993 exited0. All63 owned command groups were recorded absent, exclusive0700 private runtime removed, full2248-source manifests and real HEAD/index/config/module files unchanged within each phase and after compiles, both frozen tests and all13 QA files exact. Binaries were ephemeral and removed; SHA bindings are native child receipts, not outside-host binary rehashes. No browser/default global setup/shared seed/held signal, recovery, purge or future-module route ran. No hosted workflow or trigger was created.

## Preserve the actual initial failure and diagnostic

The original C7 test attempt is retained separately. RED8435213 compiled and yielded the same32-name27PASS/5FAIL/four-marker result. GREEN2905099 compiled then exited1. The safe failure extractor observed four known failed records and source coordinates56/63/94; it does not preserve or prove arbitrary original assertion text. No original race/vet execution occurred. The unexpected GREEN capture28276bytes SHA256 `a702142fc418d201e7bac62cacab32c6157e3a58201ccbda620a349feda168f8` remained private and was removed with runtime cleanup; it is not byte-recoverable. Public records bind hashes/counts/known names/coordinates only. All47 owned groups absent.

A separately reviewed, single native diagnostic then compiled the whole web package and ran only `TestClosureLinkDiagnosticOracle` once across three fresh open/under_review/posting_pending contexts. Each trade and case returned200 at the exact expected URLs with the matching case anchor and exact trade backlink; raw transaction UUID presence in the nonparty trade body was false in all three. All37 command groups absent; probe removed and original failed GREEN restored exactly; private runtime removed. This is diagnostic evidence, not the32-case qualification.

That evidence justified a test-only identity-oracle correction: retain exact trade URL and case anchor, replace the inapplicable raw-ID body condition with exact case backlink and the actual escaped fixture statement. All other fixtures, names and assertions remained unchanged. Production2 and catalogue fixture bytes were unchanged from the failed attempt. Current test15201bytes SHA256 `db6838816ec2ae5199e700ff7ce6849761b048441292b583807ada817fc0b593`; original C7 and the unexecuted earlier anonymous-next oracle draft are preserved. No assertions or output gates were relaxed to accept an unexplained failure. Driver/composer are byte-identical between attempts; same32-name/five-failure/four-marker contracts remain.

## One composition, preserving newer content

Qualified private main source tree: `2b624ae9d31b2fe9b9551af53db4a8f28afebfbf` (main15733 plus prior19 unchanged plus four closure paths). Main aid: `complete-main-code.patch`,96397bytes SHA256 `fa90ffb45b2b62555c7a782709adafcb1c825d0d41e6422bc1856cc3b6a54e97`. Current closure-only delta19690bytes SHA256 `f9a20af81dbf87106745a81f07668294b98ccfb7577ffc4db5a9de006f78c50c` is an alternative over prior19, not a second stacked aid.

Existing practical base `de2887a21769e83e6aa9fbca98e9deb8a8c3d831` / tree `aea33657413e3b23878afc7ae3a3a5ca282900b6` has a strict full-object private-index content proof to `a6b326322eb7fc87a1c59ee3a65c31224beafdc0`. Practical aid: `complete-practical-code.patch`,96397bytes SHA256 `653dce0fb19f96694c904f647fd7aa9df333ab3726f6cb605cbe7802bbc1475e`. All54 Git commands exit0; strict forward/reverse/reapply/diff checks passed.23 paths:14 exact preimages,7 required absences,2 intentional EN/h_gov whole-blob exceptions;2275 unrelated leaves and all prior19 practical postimages exact.21 owned postimages match qualified main source; only the corrected test differs from the preceding historical23-path composition. No missing-ok used. **This larger practical tree was not compiled or executed.**

Choose the base-appropriate aid and apply once through the recorded source owner after fresh exact guards, preserving source history/concurrent work. Never stack older19/17/14/12 aids. Practical EN/h_gov whole blobs differ from main: only the existing three catalogue key hunks and departure-tail hunk are composed, preserving all unrelated catalogue bytes/order/rules.quantity and governance prefix. Do not overwrite either whole file. Actual candidate inventory/HANDOFF/TODO must be regenerated and policy claims reconciled there; no inventory freshness pass for the larger candidate is claimed here.

## Scope, census and next action

Full incremental head metadata pages100+88:188 heads,187 unchanged except coordinator, no names added/removed; open PRs3→3 (#83/#85/#107 remain held). No own product branch, PR-state change or merge. This is metadata reuse, not fresh semantic classification of every branch;29 historical dispositions/unavailable old anchors retain uncertainty. Previously completed external merges149/150/151 and closures86/94 remain done. Prior native/browser/platform results retain their original source-tree bounds and are not transferred to current23 source.

Main remains `15733e653554c9d189a1055d4699c44a05ab1b01` / `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`; original Core47109134789 remains7success/WindowsFAIL/MacCANCELLED. Protection read403 remains UNKNOWN. Global owner codex-autonomous-01a2318d-20261201 recorded ACTIVE/workers_finished=false; completed local jobs/reviews do not prove it ended. SEC026/GOV021/recovery authority,15 future-module integration/activation HOLD, UX047/L9partial and manual/device/external-locale/bounded-fuzz-load limits remain. No generic merge permission is missing.

Next source/integration owner reconciles actual ownership and applicable decision provenance, composes one appropriate current23 aid in the existing candidate, regenerates actual inventory/handoffs/TODO, qualifies the exact published combination through all required full Go/race/security/browser/native/formal/protection gates, performs an ordinary serialized qualified merge, then qualifies resulting actual main separately. Preserve the service-policy discrepancy around pending proposals/GOV025; this link correction adopts no new closure policy. Continue only another proved unheld isolated gap while ownership is unclear; no Core-exhaustion claim or finished-test reruns.

## Evidence

Four separate components avoid duplicating native captures in code: code-evidence.tar.gz plus original public attempt1, diagnostic and changed attempt2 capsules. `component-manifest.json` binds every component; each contains a complete per-member manifest. Independent source, QA, diagnostic runtime, final runtime and artifact reviews record their exact bounded dispositions. Agent reviews are not formal PR approval. Final artifact review is external to the immutable code capsule.

Prior completed milestone and its linked historical archives: [PER016 departure links](https://github.com/djshellshoxxx/circula/blob/47668dd7b22ae02c581e0f70cca2b427bd1842d0/reconciliation/2026-12-03-departure-blocker-links/README.md). Coordinator evidence tree is not the product tree and must never merge main.
