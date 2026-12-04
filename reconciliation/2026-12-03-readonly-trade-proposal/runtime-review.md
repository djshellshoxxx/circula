# Independent bounded native runtime review

2026-12-04 UTC. Claim `0ebbd3e8eb7b7a57ae2adde913e2c4b7f3f5c6ec`. **Accepted: the recorded first serial native RED → GREEN normal/race run satisfies the frozen bounded contract. No blocking runtime finding.** Root's controller receipt identifies session 74033 with exit 0; actual native summary reports success. This review executed no Go, build, test, control, composer, browser or remote operation and wrote only this report.

## Independently verified results

Read and independently parsed all three public test JSONL streams, compared their result receipts and summary copies, and checked exact package framing, complete known-name run/final counters, per-name outcomes, package finals, output-line allowlist and complete assertion markers/counts against the frozen manifest. No parser relaxation or assertion adjustment was used.

| Phase | Named cases | Pass | Fail | Skip | Fixed assertion messages |
|---|---:|---:|---:|---:|---:|
| RED normal | 35 | 20 | 15 | 0 | 36 across exactly 12 declared leaves |
| GREEN normal | 35 | 35 | 0 | 0 | 0 |
| GREEN race | 35 | 35 | 0 | 0 | 0 |

All three runs use the same exact 35-name set under the five frozen top-level selections. GREEN normal/race repeats those cases; it is not 70 unique cases. RED has the exact expected root/two phase-parent/12 leaf failures. Four list/history leaves emit one link marker each; eight inactive GET/stale-form leaves emit four refusal-boundary markers each. No additional diagnostic text, panic, incomplete-test marker, skip or race warning appeared. All test stderr receipts bind empty output. GREEN gofmt and web-package vet both exit 0 with empty stdout/stderr.

| Recorded operation | Seconds |
|---|---:|
| RED complete web-package compile / focused test | 114.074 / 1.926 |
| GREEN complete web-package compile / focused test | 11.096 / 1.947 |
| GREEN complete race web-package compile / focused test | 180.246 / 21.561 |
| GREEN web-package vet | 28.167 |

Rehashed published streams: RED `563895a163749f8cf713935638807e43c45a15bba6f012c5d2bdc829875f80bb`; GREEN normal `a02a8c75c6a710305da5546097c1caab9c20a8d295762e8e70e2163a8b7d5ee2`; GREEN race `652c3cd637cd3afb700d81d30b30048d684e99524a2126247d1387d38339a172`.

## Source, environment and process binding

Recomputed source manifest SHA-256 `26195184fa9f0678ae21e827dfe8d70095bfdfd15861df18a8c9835ddf590f70` and final QA manifest `f57e9b4bb67b9b659c73b426df1c0cd21fb053b03a564880fc655b04fe651085`. All 14 actual QA files match both before/after runtime snapshots; each non-self manifest entry matches its frozen bytes/hash, including both prior independent approval reports.

The main snapshot has 2241 files at main tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`. All RED snapshots bind tree `be30ff101615f6b4103661d33b568c5ca85062bd`; all GREEN snapshots bind `7c898c4131deb486b6374ac14bb32b41dfdae8fc`, each with 2250 files. Independently compared complete per-file type/mode/length/hash maps within each phase, including every post-compilation snapshot, then rehashed all 2250 final source entries from the current checkout. They agree. HEAD remains `15733e653554c9d189a1055d4699c44a05ab1b01`; real index/config/HEAD bytes agree across every snapshot and current checkout. Module files are unchanged from main. Both frozen regression files retain identical reviewed hashes in RED, GREEN and current source.

Actual Go env output agrees with the summary: official Go 1.26.11, Linux/amd64 matching host architecture, CGO=1, correct checkout GOMOD, GOWORK=off, empty GOFLAGS, local toolchain, caller cache paths and default `sum.golang.org`. HOME-preserved and denylist-marker-absent receipts are true. Only inherited `GIT_PAGER` was removed; reviewed driver code clears all inherited Git selectors for fixtures and supplies explicit checkout selectors for builds. All three binary build-info logs independently bind the expected web test package, compiler, OS/architecture, CGO, main revision and modified=true; only the race binary has race instrumentation. Compile/test argv pairs bind each executed child to its just-built binary. Binary hashes are execution receipts; the private binaries have been deleted and are not uploaded artifacts.

All 63 command labels are unique, all expected exits match, none timed out, and all 63 owned process-group cleanup receipts report absence. Rehashed every available public command stdout/stderr against its command receipt, including the three validated test streams; private test stderr is represented by its empty-byte/hash receipt. The exact recorded private runtime directory and its normal/race binaries are actually absent. All 137 evidence entries are ordinary nonsymlink files with permitted PUBLIC names. Native summary SHA-256 is `d39d54478ea3d3a523d3345df5065d2e19417850a9640097ee9d1f82361e53d9`.

## Behavioral meaning and limits

The passing reviewed HTTP regression exercises one authenticated browser through active, suspended, restored and departed membership; current Trades/History proposal affordances; direct proposal GET; valid cached review/back/confirm submissions; active/restored counterparties and forms; readable own history and real empty own-scope ZIP exports. Selected existing named-empty-state, template, navigation and solo-member guidance assertions pass unchanged. These are in-process real HTTP fixtures, not browser or assistive-technology execution.

Read/refusal state comparisons sample both parties' balances/reservations/transaction counts and network ledger sequence, transactions, entries, status events, audit and notifications after each legitimate transition. Exports are checked separately and allow exactly their expected one audit event. This demonstrates the frozen sampled invariants, not whole-database or concurrent snapshot invariance.

Approval covers this exact recovered source correction and these focused native Linux checks after complete web-package compilation. It does not qualify larger practical candidates, the whole suite, other platforms, browser behavior, current main, deployment, formal requirements or integration/publication. The independently anchored recovered source/QA preparation remains distinct from regenerated unanchored metadata; this new runtime evidence does not retroactively establish byte-exact historical metadata or an earlier native result. Ownership and held-work boundaries remain unchanged.
