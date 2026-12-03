# Independent final archive audit

Disposition: APPROVED for publication as the bounded UX-026 correction/evidence checkpoint described by its README. No blocking archive or claim mismatch found. This approval is not integration authority or product/browser/screen-reader qualification.

Audited archive: `/home/agent/circula-session-focus-20261203/evidence/checkpoint.tar.gz`.

- Actual bytes: 45457.
- Actual SHA-256: `fcc513eae9326675db409a4cd58a5cdbd2e147865012d249b3f80a7a9f883577`.
- Exactly 23 unique members: 22 payload files and `manifest.json`.
- Every member is a regular file with a single root-level relative name; no absolute paths, parent traversal, nested paths, duplicate names, symlinks or hard links.
- Independently recomputed every payload byte count and SHA-256 and matched all 22 manifest entries. No missing or unmanifested payloads. Embedded manifest matches the external manifest exactly. All embedded payloads match their frozen external copies.
- Archive content includes the intended source snapshots, immutable phase-one test, raw RED/GREEN logs and receipts, source proof, both patches, syntax receipt, classification, census/protocol/README and prior independent review. The private index and final-review.md are not archived.

Revalidated source/evidence links from archive bytes: the phase-one and final tests are byte-identical; original-to-final app bytes differ by exactly one deletion of `    box.focus();` plus its newline; original/final source hashes match RED/GREEN receipts; before/after hashes are unchanged within both runs; stdout/stderr hashes match their receipts; final source and patch hashes match source-proof.json. The archive retains the exact sources and raw evidence reviewed earlier.

README runtime counts match raw summaries and receipts: RED exit 1, 20 tests, 16 pass, 4 fail and zero skipped; GREEN exit 0, 20 tests, 20 pass, zero failures/skips. The four RED failures are actual focus assertion mismatches. The syntax receipt records two `node --check` commands with exit 0 and empty output. Syntax checks and tests were not rerun for this audit. The classification correctly distinguishes earlier orchestration errors from product assertion failures.

README source claims match the inspected source proof and previously independently verified Git objects: final tree `ebb6efd520d43aa0224870eb000a921f0b7c6974` changes exactly two paths over prepared tree `d2d5d7299845c5de23ba5bf8202d91949d82a0e0`; the prior twelve paths remain intact. Focus-only patch is 9695 bytes with SHA-256 `a4c1b9ec3a7857e0e4bf9e10a374a5f57293b63c73eeb625067dc10adc73bd6a`; consolidated patch is 53206 bytes with SHA-256 `f307a42b25b1a8509981cbe5790b7d2cecc84a40665e77e5dda0183332af6f12`. The latter spans fourteen paths from its explicitly recorded historical main base `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`; README requires fresh preimages/guarded composition rather than claiming direct qualification of current main.

Main15733 app bytes were independently checked through an available local Git object and match original-app.js. Practicalde288 is not available as a local object in the reviewed checkout, so its byte-identity statement remains coordinator-supplied provenance, not newly independently established by this reviewer. This does not affect the validated two-file prepared-tree fix or archive hash chain. Likewise external ownership, PR, CI and protection statements are contextual provenance rather than newly checked remote facts in this audit.

README census counts agree with census.json: pages 100 plus 88, 188 heads, 187 unchanged, one changed coordinator branch, no added/removed names. Its limit of inherited semantic dispositions not re-proven is explicit.

The README accurately limits this to real production script execution in Node VM with synthetic DOM/timers/fetch. It disclaims native-browser, HTTP, screen-reader and full UX-026 acceptance and explains that previous native results do not qualify the changed script. It does not claim an integrated supported checkout, generated inventory, full CI, current-main qualification, permission takeover or completed Core/manual gates. The existing interaction assertions are retained except the explicit required timer-focus expectation reversal, as established in independent-review.md.

No runtime, browser, global setup or proof-generator rerun occurred. No prior review, source, patch, manifest or archive was changed. This final-review.md is an external audit note and deliberately does not alter the already-frozen archive.
