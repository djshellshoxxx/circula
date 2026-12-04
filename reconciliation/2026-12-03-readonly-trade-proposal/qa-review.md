# Independent readonly proposal QA contract review

2026-12-04 UTC. Claim `0ebbd3e8eb7b7a57ae2adde913e2c4b7f3f5c6ec`. **Approved for one serial native Linux RED → GREEN normal/race qualification, subject to root's final packaged snapshot check before invocation. No blocking QA contract finding.** This approves the frozen qualification procedure, not any native result, compile readiness, integration, publication or broader completion claim. No Go/build/test/control/composer/native/browser/remote operation was performed by this review; only this report was written.

## Independently checked bindings

Recomputed the current manifest SHA-256 as `26195184fa9f0678ae21e827dfe8d70095bfdfd15861df18a8c9835ddf590f70`. Its HEAD/main/prepared/RED/GREEN bindings agree with the canonical source proof:

| Binding | Full object ID |
|---|---|
| HEAD | `15733e653554c9d189a1055d4699c44a05ab1b01` |
| Main | `b0ab3d2a7c74dd771083ae2f57dffbf47e959028` |
| Prepared | `14903ba9043d7a650a1591624c580de4c15119a9` |
| RED | `be30ff101615f6b4103661d33b568c5ca85062bd` |
| GREEN | `7c898c4131deb486b6374ac14bb32b41dfdae8fc` |

Actual checkout HEAD/main matched and porcelain status was empty. All five manifest patch byte lengths and SHA-256 values were recomputed and matched, including base 102079 bytes, role-only 17163 bytes and complete-main-code 117539 bytes. Read the canonical strict-tree source proof; this review did not rerun composition.

Both test objects were independently read from RED and GREEN and are byte-identical across stages: readonly regression 10318 bytes / SHA-256 `b099a597ea0cc797a74c1e1909fe1c25efb400ee06722843858a76e60d2c6aac`; catalogue 17388 bytes / SHA-256 `e8a6889b98cda9dfe99b7dddd48f63eb6214b97a995eb2303b5d64e268a96e72`. Both separate frozen copies have mode 0444. The source approval report is present and its recomputed SHA-256 is `0679b2f9213fe3b8864f93d3e8870df1a8b4e156077a3a36decc6d77cd2c72b5`.

## Exact case and assertion contract

Read the actual readonly regression and all four selected preservation tests from the GREEN Git tree. Independently enumerated their top-level names and dynamic subtest loops, obtaining exactly the manifest's 35 names: five top-level tests, four membership phases and 22 readonly leaves, plus four navigation phases. Template population/name loops do not introduce extra named subtests. The anchored five-test selection excludes held tests and global setup.

The frozen source predicts RED with 20 passes and 15 failures: the readonly root, suspended/departed phase parents, and 12 leaves. Four inactive Trades/History leaves each emit one exact link marker; eight inactive GET/stale review/back/confirm leaves each emit four identical exact refusal-boundary markers. Thus the declared 12 assertion leaves and 36 total fixed messages match source structure. These remain predictions until execution. GREEN must run the same 35 names once each, all passing, in both normal and race modes.

The driver requires exact named run/final counters, expected per-name outcomes, one matching package final, exact package framing, no skip/unknown action, no undeclared diagnostic text, and exact complete assertion text/counts. GREEN permits no assertion diagnostics. A valid complete semantic RED must finish before GREEN composition becomes reachable. No parser or assertion relaxation is approved.

## Driver, privacy and resource guards

Recomputed driver SHA-256 `0c2b46beed69ff0c7f119e850247fc1239a377f8e25687dc5e568baaa0c1d7d6`, composer `a39446abc5d25afb5f929db2d9668ed3fa9235094100fba5dd153fa11099a034`, and README `b299fa45a935a9a2d11b2bcc86e7356d33707a2978fd9d660320e6950178e61d`. Compared actual recovered base driver bytes against the adapted driver: only the prepared-tree literal, owned test/format paths and runtime prefix differ. Independently compared all 21 function bodies; only `read_contract` and `main` differ as documented. Composer bytes equal the recovered base exactly. Neither script was imported or run.

The reviewed code preserves complete-source snapshots after every compilation, real index/config/HEAD invariance, frozen test hashes and before/after QA snapshots. Build commands compile the complete web package with explicit Git selectors, `-buildvcs=true`, one package lane, and exact compiler/package/native CGO/race/VCS provenance checks. Runtime fixture environments remove inherited Git selectors and denylist marker; HOME and checksum configuration are inherited. The current SDK-install receipt records Go 1.26.11 Linux/amd64, CGO=1, correct module, workspace off and `sum.golang.org`; new caches do not prove compile readiness.

Focused raw stdout/stderr stays inside the exclusive 0700 runtime until the entire exact stream validates. Unexpected focused outcomes publish only hashes/counts and bounded known-test actions/coordinates, never raw assertion/body text. Only validated safe streams become public JSONL. Private cleanup checks directory type/mode/device/inode. Each subprocess uses its own new session, fixed deadline and owned process-group TERM/KILL/absence checks; overall deadline remains 50 minutes. Public artifact names/types are constrained. No change weakened these controls.

## Final preexecution condition and scope

Root must copy the approved source and QA reports, regenerate the final QA snapshot/manifest, and verify that final packaged snapshot plus pristine checkout and caller SDK/cache environment immediately before the single invocation. This report cannot bind files created after it; root's independent final snapshot check closes that condition without circular report hashing. If any pin changes, stop for review rather than relaxing parsing or rerunning unchanged controls.

A successful run could qualify only this exact reviewed presentation/refusal correction and selected preserved behavior after complete web-package compilation. Formal/main/practical/full-suite, browser, assistive-technology, other-platform, deployment and global-owner scope remain unchanged. No current-task native result is asserted here.
