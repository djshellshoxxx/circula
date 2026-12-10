# Main MFA blocker repair: source preparation — 2026-12-10

A minimal two-path repair is implemented as an isolated, unqualified source proposal for the MFA navigation defect now present on main after the external PR158 merge. Independent connected-source review found no blocker. No formatter, compiler, application test, race run, browser, CI trigger, deployment or runtime acceptance was executed for this preparation.

## Frozen, reviewable proposal

- Baseline main: 34d84068dde5e1b831eddbf4f52243cbcb4f46f2; tree ab788a6f2799d77767ccaa3b65004a6bf3c84ea5.
- Unreferenced proposal commit: 41fb40a1719ed0d9289236dc06d33be0bf5fcd44, sole parent that baseline. No product branch/ref or PR was created or updated.
- Proposed GREEN content tree: d27534119fbcdc5fd7c3a051aebe009d03dcf0ec. Unexecuted RED content tree (baseline plus the same new test only): 0cc64d606314d0165cfda023865871e9b10a63da.
- Exactly two changed paths: internal/web/render.go and new internal/web/mfa_departure_blocker_test.go. render preimage blob3855a78396d9c6380461d6c8cfb38c2bb1ae6c3f, postimage6afac0c848b06157afe796ab669402c14b08d6b8; new test bloba6f149ce56efd3b24de8cb73c506e0651e8a273e.
- repair.patch is3591 characters. Strict JS literal hunk replay forwards and backwards reproduced the exact pre/postimages. This is text application evidence, not native Git apply/tree, formatter or Go execution. Git blob/tree identities and whole UTF8 readbacks bind these files; SHA256 was not computed without a working host and is not invented.

The render-only production change copies the existing c.isAdmin service capability into page.CanAdmin. The exact last-administrator blocker uses the existing admin-members page when that capability is available, and the existing authenticated /account/security/mfa/enrol GET otherwise. GetNetworkAccess already resolves membership, role and required MFA; no new authority calculation, MFA default or authorization bypass is introduced. Normal request rendering supplies the network slug. Strict disputed-record UUID mapping, unknown-text escaping and closure behavior remain unchanged. No service/domain/route/schema/ledger/money/catalogue/policy change.

The new real-HTTP fixture configures required administrator MFA through the existing setting, verifies the members page is403, reads the blocked leave preview and actual link, requires the existing enrolment URL, follows it to its current-password prompt, and verifies the admin gate remains403 afterward. Existing normal last-admin controls still obtain CanAdmin=true during render. Failure messages introduced by the test are fixed text; the shared login/request helpers can still print response bodies on unexpected failures, so future raw streams must remain private until strict expected-output validation.

## What remains unexecuted

Native qualification is pending. The local exec attempt failed before process launch: exec-server transport disconnected and recovery timed out. Filesystem, SDK, cache and prior HOME persistence/readiness are therefore unknown this round. No unchanged retry, download, cold SQLite build or alternative hosted trigger was attempted. This transient limitation does not mean Core is exhausted or complete.

A recovered native lane should verify full-object checkout/import/GOMOD/GOWORK/HOME/default GOSUMDB/SDK/CGO/architecture/capacity, use a real .git directory and explicit Git selectors with -buildvcs=true for compilation, then clear runtime selectors and the denylist child marker. Verify the exact baseline and two frozen postimages before composing RED and GREEN; do not stack older cumulative aids.

Future anchored selection is TestDepartureAdminBlockerMFAEnrolment plus TestDepartureAndClosureBlockersRenderAsLinks. Source-derived expectation: seven named results including five existing subtests; RED should fail only the new top-level test at the fixed wrong-enrolment-href assertion, while the six existing records pass. GREEN must pass the same seven normal/race records with no skips or race warnings, plus gofmt/vet and complete web-package builds/provenance/full-source/Git/QA/privacy/deadline/owned-process/TMP preservation. These expectations are not executed outcomes. If formatting changes bytes, preserve reviewed assertions/fixtures and update frozen hashes/trees before execution. Native strict forward/reverse/reapply checks remain pending too.

Reuse the old PR158 P2 reproduction at 1f445b96 within its original d49f source bounds. Do not repeat that old probe for status or transfer its runtime result to this different main/SQLite composition. This new test and new baseline need their own accepted evidence. No formal approval, full suite, platform, browser/device, full PER016/FR014/SEC007 compliance or main qualification is supplied here.

## Actual consolidation changes

External PR159 merged at2f2624ea4e40da078578573a8db4974bf76674ec and PR158 merged at34d84068dde5e1b831eddbf4f52243cbcb4f46f2. PR153 is actually marked merged, preserving its ce8d3c dependency commit through159; do not close/reopen or redo these completed merges. Fresh latest-job reads show all nine successes for PR159 run48525238627 and PR158 run48523545085. The earlier Linux timeout and partial artifact remain historical failures, not relabeled passes. Remove the stale active PR159 CI blocker from the current queue.

Actual-main CI run48541919611 is pending with no jobs returned in the captured read; that is not a pass, failure, no-execution proof or explanation of visibility. Pre-merge candidate greens do not replace actual combined-main qualification. The confirmed MFA mapping remains in main's unchanged render code, so the defect is not resolved by those green checks.

PR160 is separately owned, head23431d71cbc06e9084a8fe900497788ad87deaf0 on main34d. It contains documentation/consolidation plus Linux CI headroom55m outer/45m package, leaving the intended race workload in place according to its source/body. This lane did not qualify or mutate it. PR154 advanced to2cae52e53efab6eaa595bc56313a19e59d96aa6f; PR156 remains3dee with its separate preserved auth repair proposal. Issue157 records active foreground consolidation, L9 and qualification work; canonical global owner remains ACTIVE/workers_finished=false. No invocation or elapsed-time takeover/inherited integration authority.

Open PR count6 before/after the initial refresh (160,156,154,107,85,83), versus previous8 through external completed merges and new160. Metadata census193 heads100+93 versus prior194. The two old158/159 source branch names are absent and160's branch is present; this lane deleted no refs. A full prior-map rehydration was unavailable without the host, so no exhaustive branch-name delta or fresh historical semantic disposition is claimed. All193 current metadata entries are recorded;29 inherited historical dispositions/unavailable anchors retain uncertainty.

SEC026/GOV021/recovery/closure-policy decisions,15 future activation holds, UX047 manual/device/locale limitations and protection UNKNOWN after prior403 remain. No held/global setup, signal/recovery/purge or future route ran or activated. Original workspace was not edited; no current dirty-file/hash revalidation is claimed while host access is unavailable.

## Handoff

Only own source-preparation claim4cda3679bb884cf9a7d6db610e5194329ed018bd is released after preserving this proposal and independent review. All owned work is complete as preparation; native execution and product integration remain pending. Coordinator evidence must never merge into main.

On changed execution capacity, claim the idle native-qualification scope and validate the exact proposal with private failure handling. The source/integration owner then refreshes actual main/candidate/ownership, preserves newer work, requalifies the actual published combination and required native/formal/protection gates, and performs ordinary serialized integration with separate actual-main checks. Routine merge authority exists; no generic reapproval is missing. Keep engineering enabled and its schedule unchanged.

Prior evidence remains linked at4544de2e (PR159 timeout/preservation),1f445b96 (MFA P2/preservation),d396893 (historical listing20 normal/race),72200276 (isolated PR156 auth13 normal/race+3race), with their own source and platform limits. No completed milestone was reimplemented or rerun.
