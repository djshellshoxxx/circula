# Independent CPS-007 SMT qualification

The unchanged budget and reward SMT models at PR167 head `1f4227d41501771d0b7f7bf5fceeb7e0c0f42638` passed independent native execution and source review on 2026-12-14. All eight exported model/source inputs were fully read and matched their connector-reported Git blob SHA1, with SHA256/byte commitments in inputs.json. Six Go/JSON anchors match the model headers; the retained baseline Git tree independently confirms the three Go blobs. The source reviewer did not possess the new PR-head Git object locally; exact-head export provenance rests on the root connector receipts, not solely on hashing copied files.

| Model | Expected and observed UNSAT | Expected and observed SAT |
| --- | --- | --- |
| Budget | 9 | 5 |
| Reward | 8 | 3 |

These are labeled solver queries, not named Go tests. Strict ordered parsing required exact labels/statuses; unknown/error/extra/missing results would fail. Negative parser cases were not executed. Both controlled Python solver children and the root controller exited zero; native stderr was empty. No Go build/test, application, database, network target or activation ran. Earlier native adapter qualification was reused within its original bounds and was not repeated.

Execution used existing libz3 **4.13.3.0**, SHA256 `7accc397d4ac387468b09489bdaff9d82bfac4ca6a7e339b8fbb2167edf9c1c0` (27,751,664B), through explicit ctypes function signatures. This is the same solver version reported by the source owner, not second-solver corroboration. No certificate or independently checked proof object was produced. SAT statuses were checked; no solver-generated model witnesses were requested. Source-review witnesses are manual examples, separate from native output.

## Source review findings

Separate Standards and Spec findings are in source-review.md. No material transcription or precondition defect was found. Budget validity matches checked addition over nonnegative int64 fields; invalid-state Release remains deliberately distinct from Reserve/Settle. Reward quotient overflow precedes caps, negative caps normalize to zero, and strict comparison preserves tie precedence. Reachability examples address vacuity concerns.

One optional low-priority traceability improvement remains for the CPS owner: budget-invariants.smt2 omits the arith.go header anchor, despite Budget.Valid calling addChecked. The independent inputs receipt includes that anchor. This is not a logical-result failure or a source change made by this qualification.

The models are manual transcriptions, not verified extraction or compiled-Go equivalence. Some properties follow directly from their definitions. Reward abstracts the exact nonnegative product as an arbitrary integer and does not prove input-validation or multiplication implementation correctness; abstract SAT witnesses must not automatically be called realizable Go inputs. Budget single-step preservation can support mathematical induction within the model, not concurrency, persistence, arbitrary application behavior, policy adoption or end-to-end implementation proof. Coverage remains partial.

## Preservation and controls

Eight exported files, inputs/library/controller/child hashes, retained 2,335 source files, 15,066 SDK files, own HEAD/index/clean status and original checkout HEAD/index/status/seven dirty hashes matched before/after and independent current review. This preserves the measured original baseline, not pre-first-status/all-original-clean-file or whole-host invariance. No foreign source or ownership changed. The SDK was guarded, not executed in this qualification.

Per-child admission requires 1GiB disk/3.5GiB host available memory; one-second samples abort below 512MiB disk/2GiB host. Z3 timeout10s per check and controlled child deadline30s. No abort occurred. Minimum observations: disk2,721,595,392B/host6,037,078,016B, not future readiness. Go memory settings do not cap Z3; no hard memory limit is claimed. Shared host/cgroup visibility, soft/absent memory limits, noninterruptible scans/syscalls, namespace-only process-group observations, uncatchable controller loss and spawn/repeated-signal intervals remain limitations.

Independent prelaunch and actual-output review verified four private raw files, receipts/results/controller/library identities and preservation guards. Raw/full manifests are retained locally with restrictive permissions and excluded. Local actual review is not durable raw reparse or formal approval. All source/cache/evidence remains retained; no cleanup or lost-original reconstruction.

This closes independent execution and manual source review only for these two exact models. Whole CPS/current-candidate CI, broader model suites, unified controller/JS work, independent formal code equivalence and product integration remain separate. Existing CPS implementation and Core integration owners retain their scopes. See the [prior Core and qualification checkpoint](../2026-12-14-cps-controller-go12612/checkpoint.md) and [reward evidence](../2026-12-14-cps-reward-go12612/README.md) for closed evidence and unchanged holds.
