# Native qualification: isolated economic-controller repair

Completed 2026-12-12. The [reviewed two-file proposal](../2026-12-12-econ-repair-preparation/README.md) is now locally qualified on Linux for the pure econ/sim scope. It remains unapplied to product refs and unwired; PR163's specification adoption, economic values and activation holds remain unresolved.

## Source identity

Baseline commit29a2a2714bf426e642245fa445b905baaa4a36a9/tree82455a3e102d3271d7f1c85d8594437aaa5a4fe6. Native Git reconstructed GREEN tree **0b9918c02ae1add18314a930cb2bc76b91deb3db**, equal to the previously created unreferenced GitHub proposal tree. Exactly two changes: category-count framing/econ.input.v3 plus consistent warmup ceiling in controller.go, and the regression/control test file. Defaults and the pure/unwired boundary are preserved.

Exact controller postimage SHA2561e4717ecd07c135a74dc48cf5c59f3528d52cb851e94b08268ab70b8c26e2bcd; regression file SHA256afb374911423f52b76497bcb309faac41bde7ddb9ddb7b966e1cbc2af2377683; [complete patch](../2026-12-12-econ-repair-preparation/proposal.patch)7723 bytes/SHA256c3eb8739477ec2a79c798b8098289bafd56c383bb5c233a5243b89b466767c40. [Native tree binding](native-tree-binding.json) and complete2275-file source map in the capsule bind actual content. No source commit/ref was created; binary buildinfo identifies baseline29a/modifiedtrue, not execution of a committed proposal identity.

## Actual RED and GREEN

Restored execution was demonstrated by successful official SDK version and isolated GOMOD commands before the fresh claim/approval. Original files, SDK manifest, full Git checkout and empty native output directory were recovered exactly. Fresh binding review reused the unchanged source/controller approval. Root then executed the approved serial controller **once**, session34113, exit0.

| Phase | Actual outcome |
|---|---|
| Original controller + new regressions | Full econ binary compiled1.097s; two named tests FAIL at intended assertions, run exit1/.085s |
| Repaired full econ, normal | 27 named PASS, exit0/.177s |
| Repaired full sim, normal | 17 named PASS, exit0/.192s |
| Repaired full econ, race | Same27 named PASS, exit0/1.877s |
| Repaired full sim, race | Same17 named PASS, exit0/1.649s |
| gofmt / vet | Both exit0, empty output |

The native RED includes the accepted category-boundary fixture's identical old hash5a524bf4d9bb7b7dcedc6702d6187b21a6086e2f95606f6863ba99e36d9a6c4e and all three erroneous nil results for the unsupported2147483648 warmup (Validate/NewState/Step). No unrelated fixture refusal was accepted as RED.

GREEN has **44 unique named identities per mode:42 top-level functions plus2 FuzzStep seed cases**, and2 passing package terminals. Both normal and race sets match;88 named passing execution outcomes do not mean88 distinct tests. Full package runs were unrestricted/count1. No skips, unexpected failures or race warnings. Four new regression/control functions passed in both modes. Fuzz seeds ran; no continuous fuzz campaign, new stress benchmark or adoption experiment was executed.

All five full package test-binary compiles passed with official Go1.26.12 Linux/amd64 CGO1, correct GOMOD, default sumdb/locked source files, GOWORKoff/GOENVoff/empty GOFLAGS, -p1/GOMAXPROCS2/GOMEMLIMIT1GiB/GOGC50 and explicit Git bindings/-buildvcs=true. All buildinfos identify29a/modifiedtrue; exactly two binaries have race enabled. Runtime clears Git/transport selectors. No service/store/SQLite setup/global step12/SMTP/deployed target/policy activation ran.

## Evidence, review and cleanup

[Native evidence](native-evidence.tar.xz): **695344 bytes**, SHA256 **2c054b07c203e502452501112c43dc051816752a1abda8d3ebd7371008cbf92e**. Forty-four payloads plus manifest,45 safe unique regular members. Includes all18 receipts and36 complete raw synthetic stdout/stderr streams, controller, result, full15066-file SDK hash manifest, full GREEN source map, preflight and tree bindings. No private environment values, actual SDK binaries/archive, caches, database, Git index or test binaries. Full SDK/source identities can now be recovered from durable manifests without claiming lost originals were reconstructed.

[Receipts](receipts.json) and [result](result.json) retain exact commands, timings, stream hashes and expected outcomes. Unlike earlier selected-test evidence whose private streams were excluded, these pure synthetic raw streams are durably archived and independently parsed. All36 stream lengths/hashes match; every stderr is empty. This does not retroactively change any older evidence gap.

The controller hash is5c66cc0a7e912c204df32c16c3ee753eb36e35d2a8f3406f1aa2c96337bcf4d3. Baseline2274 files plus the test, HEAD/index/config, prior dirty oracle checkout bytes, and SDK15066-file identities were guarded. The reviewer independently checked SDK file membership/hashes after completion. TMP and binary directories are empty; all five binaries were deleted. Binary hashes are runner-recorded bindings, not later independent rehashes. Eighteen owned-group absence receipts are scoped to the controller's PID namespace; no global/cross-namespace worker-liveness claim.

[Independent review](review.md) separately covers resumed prelaunch bindings, complete native results and capsule preservation. It is not formal approval, integration authorization or final Git publication-byte verification; root verifies publication. Earlier erroneous ownership wording was corrected before publication: existing global/source owners retain integration, and this invocation owns only isolated qualification.

The previous launch genuinely aborted before dispatch and produced no native directory/results. It remains an historical dispatch interruption. Actual restored SDK/GOMOD dispatch, a new own claim and independent binding approval distinguish this successful attempt; no failed compile/application result was relabeled or unchanged launch bypassed.

## Coordination and limits

Own CORE-econ-native-resume-20261212 claimed atdd5ab4cfc1a865fcb5f2ed5c91f9bf2e5f88d918. All assigned reviewer turns and native commands ended before own release. Foreign/global raw state is unchanged. Coordinator must never enter main.

Main29a, four open PRs163/107/85/83, and latest actual-main CI48858266442 remain unchanged. That run has8successful jobs and macOS hosted-runner communication failure/causeunknown; no rerun or local pass transfer. Census covered196 metadata heads in100+96+0 pages, not a semantic all-branch census;29 historical dispositions/unavailable anchors remain uncertain. Zero own product branches/PRs/closures/merges/deletions.

This completes the isolated ECON-IR01/02 qualification; do not repeat it for status. It does not establish full-project/CLI/browser/device/Windows/macOS/formal/current-main or future published-combination acceptance. Existing source owner should apply the unique proposal once after fresh ownership/base/head guards, preserve newer history, qualify the exact published combination and required protections/formal/native gates, then ordinary serialized merge and separate actual-main checks. No generic merge-permission request is needed; foreign ownership and substantive policy holds remain real. Prior oracle/auth/MFA/mail proofs keep their bounds. Global owner remains ACTIVE/workers_finished=false; SEC026/GOV021/recovery/closure/fifteen future holds and UX047partial remain. Whole Core unfinished.
