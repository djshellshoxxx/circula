# PER016 departure blocker links — verified isolated correction

The leave page now links a disputed transaction to its same-network trade and
links a last administrator to active-member management. An MFA-gated active
administrator instead gets the existing enrollment page. These links navigate;
they do not resolve disputes, grant roles, enroll MFA or authorize departure.
Unknown/malformed blocker text remains escaped, visible and unlinked.

Only the web adapter and leave template change in production. The original
service blocker list still suppresses the departure form, and the transactional
service recheck, consent, CSRF, export and last-administrator policies remain.
The prior explicit checkbox label and all earlier prepared work are retained.
One existing direct-template fixture gains an anonymous structural wrapper and
an extra escaped-list-item assertion; every older assertion and full-fixture
format-marker mask is preserved. The new test remains identical RED→GREEN.

## Actual native acceptance

Actual local Linux 6.18.64/x86_64, Go1.26.11 linux/amd64, CGO1, GOWORKoff, exact
GOMOD and explicit Git/VCS build bindings. HOME and default sum.golang.org are
preserved; task caches/TMP live under HOME. Full internal/web test packages
compiled, then only eight anchored parents/twelve subtests executed.

| Phase | Compile | Selected HTTP/template results | Exit |
|---|---:|---|---:|
| RED ac6733 | 72.064 s | 15 named PASS, 4 missing-link ASSERT failures + parent FAIL; 0 SKIP | 1 expected |
| GREEN normal 5cf4bc | 5.545 s | Same20 named PASS,0FAIL/SKIP;1.873 s runtime | 0 |
| GREEN race 5cf4bc | 76.829 s | Same20 named PASS,0FAIL/SKIP/race warnings;18.105 s runtime | 0 |
| GREEN format/vet | — | gofmt output empty;web vet10.673 s | 0 |

Two hosted runs were discovered later and independently preserved as original
ZIPs. Each repeats the SAME20 named cases, not20 additional unique cases:

| Hosted run/job | QA snapshot | Actual result |
|---|---|---|
|47242012280 /144735089072|03880d0ac4795add92bbabf19ae8f6247a670beb|SUCCESS;RED15PASS5FAIL, GREEN20normal+20racePASS;format/vetPASS|
|47242253279 /144737296733|fa0849d79a10660ff90827170ca2bf08a5bb8387|SUCCESS;same RED/GREEN outcomes;format/vetPASS|

Each hosted controller also records63 owned command groups absent and private
runtime removed. Both original ZIPs contain137 safe public members, each CRC,
hash and extracted byte verified against provider digests. The first QA has15
ordinary files; the second/local snapshot has16. Product source, test postimages
and source-manifest bindings are common; QA bytes are stable within each run.

RED runtime2.180 s genuinely established the missing anchors before composition
of the two production files. Controller final exit0/success=true. All63 owned
command groups absent; private runtime removed. Whole2247-file source manifests,
real HEAD/index/config and QA bytes remain exact within each phase and after
compilation; only two production paths change across phases. Both frozen test
postimages are identical. Binaries carry main15733/modifiedtrue; recorded hashes
are controller observations before deletion, not independent binary rehashes.

The five new HTTP scenarios follow actual links to the matching trade/dispute,
member list/grant confirmation and MFA enrollment; preserve a same-network
nonparty404; refuse stale preview, missing consent and missing CSRF; keep both
self-export downloads and sampled membership/proposal/account state. Six
affected existing parents also pass. Fallback escaping is direct-template
coverage; prefix/UUID mapping is source-reviewed. This is not cross-tenant
execution, whole-database invariance, browser/assistive-technology acceptance,
all offboarding UX, full suite/platform matrix/current-main CI or formal approval.

## Source and composition

| Anchor | Exact value |
|---|---|
| Main HEAD/tree |15733e653554c9d189a1055d4699c44a05ab1b01 / b0ab3d2a7c74dd771083ae2f57dffbf47e959028|
| Previous17 prepared tree |f1eed0594aae933660876dd8f1b7d1182169a5a4|
| RED tree |ac6733b59a8c86a6dbced4eae348e2554de94deb|
| Tested19-path GREEN |5cf4bc82b20b2785723073fb4378f7f7f9a12001|
| Existing practical base/tree |de2887a21769e83e6aa9fbca98e9deb8a8c3d831 / aea33657413e3b23878afc7ae3a3a5ca282900b6|
| Practical isolated combined tree |8fafd06183fd34b547520c3308ebb42d8c599663|

`complete-main-code.patch`:76707B SHA256
4003897c704c2a7c57029b0cb7aa7ba0ed125a103108a4bafd3adc4a7c6668e0.
It supersedes older10/11/12/14/17 complete aids; do not stack overlapping aids.
The alternative `practical-only.patch` is the SAME functional composition bound
to the pinned existing practical base:76707B SHA256
9168f9467d58d22e2d385dc6c30f9612a9cc8fcfdadb6076b434b4025f049955.
Choose the appropriate base, apply ONCE with fresh guards and preserve history.

Native private-index forward/reverse/reapply/diff checks pass. Practical content
composition is now actually proved, beyond older metadata-only evidence: all136
canonical directories and2278 unrelated leaves preserved;19changed paths with
11exact preimages,6required absences and2whole-blob exceptions(EN,h_gov). Only the
two earlier amount-hint values and no-credit entry change in English; every
other catalogue byte/order, including rules.quantity, is preserved. Unrelated
governance prefix is exact; departure tail matches the tested source. This is
CONTENT ONLY. The larger practical combination has not compiled or executed;
the native results above belong to5cf4bc, not8fafd. Partial object repositories
are not full checkouts; --missing-ok appears only in labeled content proofs.

## Execution provenance, review and limits

Initial queries observed no run and workflow lookup404. Those observations did
not establish failed registration or prove no run would start. A later refresh
revealed both successful hosted executions above; their actual records supersede
the earlier no-observed-run disposition. All17 then18 submitted contents read
back exact. Only our workflow was removed at387f8e before local execution, but
that did not cancel the earlier push events. The two hosted execution intervals
overlapped; builds were serial within each controller, not globally. No cause for the earlier
visibility gap is claimed. The second changed trigger and local fallback caused
unnecessary duplicate execution; no completed test was rerun merely to save
evidence. Future rounds should avoid another trigger while first-run disposition
is uncertain and should never infer owner/workers ended from an empty run list.

A fresh public clone and official66999944-byte SDK archive were prepared under
HOME; SDK SHA2569849f4e04ee35303714e34fbc3ac8ab44ea3e448a95aa182f91e3b9b79c710ec
matched the prior official binding, then full SDK extracted. This time complete
web normal/race compilation and vet prove actual readiness for that package.
No whole-project dependency or full-module verification is claimed. An original
read-only lookup confirmed main object absent in the old dirty checkout; it was
preserved. All seven dirty source hashes remain exact, no identity written.

Independent source/QA reviews approved bounded execution. The pre-execution
403→404 fixture correction retained privacy and was not a runtime failure. A
stale review was explicitly stopped and transferred to a fresh bounded final
reviewer; its initial report remains. Parser/privacy helper controls are pure
Python synthetic checks, not native application tests. Unexpected raw fixture
diagnostics stay private; only fully validated focused JSONL is public.

Runtime/final component reviews are linked alongside this checkpoint. Four
separate components preserve code/proof, all137 local native public payloads and
both original hosted ZIPs without duplicating the ZIPs inside code evidence or
including SDK/caches/binaries/SQLite/private captures. Their exact sizes/hashes
are in component-manifest.json. QA manifest belongs to immutable fa084 snapshot
and archived qa/, while this result README supersedes preparation text; no new
execution is implied by later documentation publication.

## Coordination and next action

Own PER016 task only is released after preserving and reviewing work. Global
owner codex-autonomous-01a2318d-20261201 remains recorded active/workers_finished=false;
foreground/source/Windows-localL9 ownership remains unreconciled. No takeover by
age or new invocation. Coordinator never merges main. No own product refs, PR
states or merges; three held PRs83/85/107 remain. Metadata census188heads(100+88),
187unchanged except coordinator/no names added or removed; this is not new
semantic classification of29historical dispositions/unavailable anchors.

Main original Core47109134789 remains7success/WindowsFAIL/MacCANCELLED. Prior
source-bound Windows/Mac/browser/money/focus/zero-credit proof is linked from
[the previous checkpoint](../2026-12-03-zero-available/README.md), not rerun or
transferred to this tree. Main protection403 remains unknown. SEC026/GOV021,
reviewer recovery and15future integration/activation holds, UX047/L9 and manual/
device/external/locale/skipped/bounded-fuzz/load/repro limits remain unchanged.

Recorded source/integration owner must reconcile actual ownership and applicable
decision provenance, refresh the intended existing candidate, apply one reviewed
base-appropriate aid, regenerate its actual inventory/HANDOFF/TODO, qualify the
exact published combination/full required CI/native/formal/protection gates,
merge normally under serialization, then separately qualify resulting main.
No generic merge reapproval is needed. Until ownership is clear, continue only
one concrete unheld isolated Core gap or nonconflicting review, never repeat
completed proof or claim Core exhausted. Reuse the new local SDK/cache/checkout
only after revalidating source/module/Git/disk bindings; browser readiness was
not tested here. Keep enabled/schedule unchanged.
