# Independent CPS wire decoder and canonical encoder qualification

2026-12-15 Pacific. Exact PR167 source `a7319e072015dc916f9bbf5feed1345b83d541d5`; actual main `29a2a2714bf426e642245fa445b905baaa4a36a9`. This is independent qualification of two isolated offline tooling profiles. The existing CPS owner retains implementation and PR167. No product source/ref/PR/comment/CI/merge/activation/deployment changed.

## Decoder

Actual Node v24.24.0, binary SHA256 `564f3d4289b0ce68b048c6ec3555e7b37154ff4419409c7f1319ab211609d9cd`; Python3.12.16 with explicit local `reference.py` import. No new dependencies were required. The four retrieved complete files match their Git blob IDs in inputs.json. Decoder blob `fe7dd3cde0cac0aa9f0f3e90dd46070c82351b8e`.

Five controlled children exited zero, root controller exited zero:

1. Node version metadata.
2. Existing standalone decoder: reported18 accepted/34 rejected/3 prototype assertions, 2000 generated positives and2000 generated duplicate-key refusals (seed167711). The prototype fixture adds a separate successful parse; there are19 nongenerated accepted parse calls, not18 total accepted calls.
3. Independent Node corpus replay:696 cases,565 accepted/131 rejected.
4. Python reference comparison:693 profile agreements and exactly3 declared differences. Python accepts raw integers -9007199254740992,9007199254740992,9223372036854775807; JavaScript rejects them under its documented safe-integer profile. Accepted decoded values agree. Cases include scalar boundaries, invalid UTF-8, control bytes, surrogate escapes, decoded duplicate keys, special property names, depth63/64/65, exact1MiB/over-limit and500 seeded generated positives plus50 generated duplicates (seed167715).
5. Silent ESM import with required strictJSON export.

Corpus2864434B/SHA256 `c4e3ceb8ff8e24bc17e4457db005ce9e8b1e8c0f6342deafe649073785900699`; deterministic generator is preserved. Controller4786B/SHA256 `510f73daa8f3817c95014cbcaa80a370c3fee05a21bc9d51d706b0d6cafb2369`. All12 frozen-input/runtime guards passed. Ten private RAW files total43851B were actually inspected independently; hashes/sizes are in receipts. RAW is excluded from publication; this is not durable RAW reparse.

## Encoder

Six complete encoder/fixture/Go/Python anchor exports match exact Git blobs. Encoder blob `92d06a425b4d0b97a9fce6e15df618d8e28d4cda`. Reused actual Node version evidence only after checking the identical pinned binary hash; no repeated version child. Three controlled children exited0/0/expected1; root exited zero:

1. Standalone encoder:8 fixed expected digests,77 prior-map permutations,16 preservation controls,28 change controls,9 invalid-profile refusals. The77 permutations are5 single-category orders plus3 four-category fixtures×24; observation/breach maps are reversed, not exhaustively permuted. Mutation controls establish relationships, not independent expected digests for every mutation.
2. Silent ESM import with required inputHash export.
3. Isolated fixture copy with exactly one trailing ASCII space: JSON value unchanged, Git blob pin rejected with specific AssertionError/“unqualified fixture blob”, expected exit1. Original source copies stayed unchanged.

Controller4935B/SHA256 `536a01f96c97b514e2decec349e3df4c74e0601f3f08892c862157e0a500a276`. All13 frozen source/negative/anchor/controller/input/prior-result/Node guards passed. Six private RAW files total1235B were actually independently reviewed; hashes/sizes retained, RAW excluded.

## Review and limits

Separate Standards and Spec reviewers found no blocking discrepancy in either profile. A third reviewer approved both exact controllers before execution and inspected actual RAW, results, receipts, source/runtime hashes and guards afterward. See source-review.md and execution-review.md. Agent reviews are not formal repository approval.

Encoder source relation is manual, within prevalidated portable inputs: econ.input.v2, big-endian64-bit patterns, UTF-8 lengths/order, policy-order categories, signed memory, observation-presence bit and sorted true breach names. Unknown observations/false breaches/unlisted memory/prior policy_version remain recovered exclusions. Missing-memory rejection and safe ordinary integers narrow the JavaScript profile. This is not unrestricted Go equivalence, full-input identity or an authorization/security digest. Go/Python encoder anchors were read only, not executed. Unmerged Core v3 repairs are separate.

Neither isolated decoder nor encoder provides integrated strict fixture/schema/semantic validation or full hash-inclusive composition. No full-CPS/project/CI/concurrent/browser/device/native-platform/formal/adoption/activation acceptance is inferred. No new Go/compiler/app/DB/network-target execution occurred. Older closed proofs were not rerun or aggregated into new gates.

Same admission floors1GiB disk/3.5GiB host MemAvailable, sampled stop floors512MiB/2GiB, .2s sampling. Decoder child deadlines30/60/60/60/30s and sampled root300s; encoder children30s each/root120s. No admission rejection, abort, retry or lowered floor. Minimum observations: decoder disk2003050496B/host6193709056B; encoder disk1395523584B/host6495145984B. These are observations, not future readiness or reservations. No hard Node memory/output cap; host shared/cgroup unknown, scans/syscalls not externally wall-clock bounded, process-group scope limited to namespace/session cooperation, and uncatchable controller/host loss or repeated signals can defeat cleanup/receipts. No all-host, old dirty-source or SDK invariance audit is claimed; those locations were not written.

Reproduction requires a NEW owned directory, fresh resource admission, exact manifest-pinned exports in each controller's source layout and fresh independent prelaunch review. Do not blindly rerun these completed output directories. `decoder/make_cases.py` regenerates the committed corpus bytes; Node and Python use standard libraries. Preserve all local source, corpus, controllers, private RAW and caches.

## Integration status

Five draft PRs before/after;0 new product branches/PRs/closures/merges. Main29a and all five heads remained unchanged during qualification. PR167 has seven ordinary application jobs successful, native conditional job skipped and Mergify neutral; these are not explicit CPS conformance/formal/protection acceptance. PR163 security failure remains classified by the prior repair record, not fixed by this qualification. PR107 has failing checks/feature base;85 has no checks;83 remains held. No eligible ordinary merge established.

GLOBAL integration owner codex-autonomous-01a2318d-20261201 remains active/workers_finished=false; issue157 still has two unchanged comments and no release. Preserve unresolved unpublished xSync successors; no takeover based on age/quiet CI/local agent completion. Branch protections returned403 and remain unknown. Final direct Actions query0 active/0 queued, firstpage100 each, is not worker termination evidence.

Full metadata census197 heads paginated100+97+0. Against durable5204 snapshot: one known foreign CPS branch added, no removed names, only expected coordinator advance among old names. Metadata does not prove all branch semantics;29 inherited historical dispositions/unavailable anchors remain uncertain. Next actions and prior evidence links are in checkpoint.md. Coordinator is evidence/coordination only and must never merge into main.
