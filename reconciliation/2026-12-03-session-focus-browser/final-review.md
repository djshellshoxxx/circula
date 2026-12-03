# Independent final artifact and evidence audit

Decision: **APPROVED for preservation/publication of this bounded native focus evidence, followed by retirement of only the owned QA workflow and release of only the owned native task.** No blocking inconsistency remains in the audited checkpoint. This approval does not authorize product integration, main mutation, broader ownership release, formal acceptance, full CORE completion or a new runtime attempt. Root alone publishes and changes task/workflow state.

This review inspected existing artifacts, source text and metadata, parsed receipts/events, recomputed archive/member hashes and reconstructed metadata-only Git tree hashes. No application, Go build/test, npm, browser, network request, source application, old proof or runtime probe was executed. No archive or payload was modified. Only this report was written; it is intentionally outside the checkpoint archive.

## Checkpoint identity and complete payload verification

| Object | Bytes | SHA-256 |
| --- | ---: | --- |
| evidence/checkpoint.tar.gz | 724356 | 67021df45cd42c772f896200de157aac006d34858becd95bcacc733928496759 |
| Original native artifact ZIP | 220181 | 94477be963caed2b2b5bfed39daf3899294a1025567b2dcc706dc9b9261e228e |
| Exact safe native events JSONL | 43598 | 4c7383621236f338625fae4208701ff701bac67121a3ff3f1ee8248184be44fb |
| Archived independent runtime review | 12622 | a57b259c6287901ee8c98a9c8af129a4933fa46aa33df398afe927bd43ce1004 |

Independently verified all **40** tar members: exactly **39 payloads** listed in `evidence/checkpoint-manifest.json`, plus the archive's root `manifest.json`. The embedded manifest is byte-identical to the external checkpoint manifest. Every payload's size/SHA-256 matches, and every archived payload is byte-identical to its current local counterpart. Names are unique, relative and free of parent traversal; all members are ordinary files, with no symlink/hardlink/device member. `evidence/final-review.md` is absent from the archive as required. `archive-proof.json` agrees with the independently measured archive.

All nine restored QA payloads match their frozen `qa/manifest.json` entries; the manifest itself is also covered by the checkpoint payload manifest. Driver/callback/controller/workflow identities agree with the prior frozen review and native receipts. Archive scope contains QA, public evidence, the original ZIP and its exact extracted files; it contains no application binary, database, browser profile/storage, SDK/cache/prepared checkout, raw private native log, screenshot, trace or video.

## Original native evidence and publication claims

The original ZIP has exactly **12** unique, safe, ordinary file members. Every member passes CRC verification, matches its byte count/hash in `native-original-manifest.json`, and is byte-identical to its extracted counterpart. Its digest matches the provider artifact snapshot for artifact **15781592250**, run **47221912659**, job **144666084099**, QA commit **9613a00885f6d5323e12ef26391424836cd7d7f7**. The archived provider snapshot records the single job and every listed step completed successfully. This audit checked that snapshot; it did not perform a fresh provider-status request.

Read the complete independent runtime review and checked the original receipts and event bytes against the published summary. Outer exit is0/acceptedtrue, inner exit code0/null signal, and both recorded source snapshots are equal. The outer map contains all2245 source entries. Both recorded owned process-group absence/private-root cleanup conditions pass. These are historical runner measurements, not a claim that lost checkouts or executable files exist in the replacement environment.

Exact embedded JSONL matches `native-events.jsonl`: **188 events**, including78 requests,83 responses,8 milestones,3 each case-start/context/document-overlay/served-script/case-complete, and1 each callback-module/browser/expected-focus-assertion-failure/all-cases-complete. There is no failure event. The three terminal case records match `results.json`: one qualified original-script semantic RED, one delayed candidate PASS, and one immediate fixed candidate PASS, each once and with zero recorded page errors. This is two positive passes plus a qualified negative, not three ordinary passing cases.

`browser/process.log` is198 bytes and explicitly labeled redacted-derived in its original receipt; its own digest matches. It is not represented as a raw private process log. Event and original-artifact identities remain distinct from derived summaries. Build/browser hashes bind runner receipts; this audit did not independently rebuild or remeasure the unavailable original executables.

README accurately restricts acceptance to native Chrome153/Playwright1.63/real Go HTTP focus/draft journeys on the frozen composed tree. Initial fixed-warning focus is BODY/default, followed by actual editable draft focus through client expiry. Only browser clock and the two rendered attributes are overlaid, plus the expressly identified original-script control. Server authentication expiry, extension POST, comprehensive CSP audit, screen-reader/manual/device/full-suite/formal/main qualification and global absence of every detached Chromium process are not claimed.

## Recovery and metadata provenance

Recovery labels distinguish exact recovery from reconstruction. Frozen QA, already-published local composition receipts and prior QA review were restored from remote-bound content. Original native ZIP recovery is byte-exact to the original/provider digest and all12 payload identities. Original full preimage JSON1703827bytes/SHA7a0af4caf2cf7f7fce03b897e8ab39c1246aa5a00484acd9e70ec02193db98c4 and MD4468bytes/SHA7e0b61d4566cba95e38321e10973c12c65b63b3a91cd11042722ed29845ed30a are explicitly lost; neither their byte-exact recovery nor inclusion is claimed. The syntax receipt is explicitly reconstructed from prior reported checks and says they were not rerun for recovery.

Recovered immutable metadata is separately named and hashed. Independently reconstructed **every directory tree hash** from its entries:135 main directory objects and136 practical directory objects, including the exact roots below. This validates the completeness/integrity of the2375/2426-entry recursive metadata rather than merely trusting a count.

| Immutable commit | Reconstructed root tree |
| --- | --- |
| main15733e653554c9d189a1055d4699c44a05ab1b01 | b0ab3d2a7c74dd771083ae2f57dffbf47e959028 |
| practicalde2887a21769e83e6aa9fbca98e9deb8a8c3d831 | aea33657413e3b23878afc7ae3a3a5ca282900b6 |

All14 recovered comparison rows match those full metadata entries: **9 exact existing blobs/modes,4 new paths absent in both,1 English whole-blob exception**. English main3f18dc8dc25a26844adc36d319f7e2e403498de7 differs from practicalde74a02a4e90f436c334b790d3cf66fd96bcf810. Compatibility of only `listing.price_hint_edit` and `setup.grant.hint` is inherited from the previously read immutable aaaebc35 review at unchanged heads/blobs. No whole practical English replacement, held-source review, other-key compatibility, semantic branch equivalence or actual integration is inferred.

README and recovery record explicitly state prior SDK/caches/prepared checkouts are absent and require fresh source/module/Git/SDK/cache/disk validation before new execution. Original workspace preservation/current broader census are coordinator-recorded boundaries; this artifact audit did not mutate or requalify that workspace. Recorded7success/WindowsFAIL/MacCANCELLED main status and unresolved owner/source/foreground/global/protection/manual/future gates remain unresolved. The checkpoint does not turn private focused proof into whole CORE or resulting-main acceptance.

Preserve this exact checkpoint and publish the outside-archive final review before retiring only this owned QA workflow and releasing only this native task. No broader task/owner state is covered by this approval.
