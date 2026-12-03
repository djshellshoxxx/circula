# Independent new-head preservation and native-artifact review

Reviewed the captured metadata and original provider artifacts only. **Content classification and binary/result binding are verified within the limits below. No feature/held-policy source review, product writes, build/test execution, CI rerun or source/global ownership transfer occurred. HTTP acceptance is pending separate completed evidence.** Only this review file was written.

## Preservation metadata

Pinned current151 is `84261885b809bd54bfe7bafd21772f9ff40b965f`, tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`. Relative base is `317092029dd9e2de09394a8c009ace28ec381f75`, tree `80bf80d04f4d2411adbcee78ba11aeb7f976ebca`. All four supplied tree responses are nontruncated. QR and QA commit metadata name their matching canonical trees.

Independently reconstructed the complete leaf-entry maps and all base-to-topic changed paths. The saved classification exactly matches:

| Topic | Pinned head | Changed paths | Absent on current151 | Present with different identity |
| --- | --- | ---: | ---: | ---: |
| QR | `4e1abd119e8b49e345ca8faf2289d54aaed9e2d0` | 14 | 3 | 11 |
| QA | `516c2175861de132cb5ab561661fe3a641c93ebf` | 10 | 4 | 6 |

Checked each saved mode/type/blob identity against the supplied trees and searched the complete current151 leaf map for equal source blobs at alternate paths; none exists for these rows. In particular, three QR paths and four QA test paths are absent at their recorded names. This establishes residual distinct bytes, not unique accepted functionality, correctness, textual conflict, runtime gaps or safe wholesale integration. No topic implementation contents were inspected. Broader745 ancestry closure is a root-reported provider comparison, not recomputed from a complete local commit graph in this review; it cannot qualify runtime behavior.

## Exact original Linux test artifact

`linux-evidence.zip`: 143,639 bytes, SHA-256 `80e0c4f5115a2d99a290231e4ee251aeb529628435b1e6582fbadd7f8563ae15`. ZIP CRC checks pass. Parsed the original inner `traceability-results.json`, confirmed semantic equality with the saved extracted JSON, and independently counted 3,457 unique package/test terminal identities:

- 3,433 named passes, six named skips, zero named failure events.
- 15 passing test-bearing packages, one failing package (`internal/service`), and two no-test package skips (`storetest`, `testutil`).
- Command `go test -json -count=1 -race -timeout 30m ./...`; recorded exit1, clean head `11fd5cae08418417310dbef6551ae38ed8696553`, source digest `da2f61ee275051ed8f8531f37cc47c57e4a7f2036759ed4451e9ddb2ce0e55b8`.

The six named skips are the foreign-owner backup-parent case, backup lease child helper, restore crash child helper, opt-in load, opt-in login timing and QA010 crash child helper. Zero named failures does not turn the package failure or incomplete service coverage into a pass. The terminal-summary artifact alone does not establish the timeout mechanism; the root reports the provider log's30-minute service timeout. No full Linux race success is approved.

Captured Core47067666346 job metadata contains seven successes and two failures (lint and Linux). Synthetic commit metadata binds11fd to tree `f7b18076622176cd3231de3097cf6093ecae4843`, parents mainc00 and1491967 in that order. This is the149 source tree, not current151. Mac/Windows package counts, browser605 results and lint diagnostic are root-reported pending any separately inspected raw logs; their successful job conclusions do not erase the two failed jobs or qualify151.

## Distribution binary binding

`ci-dist.zip`: 35,809,372 bytes, SHA-256 `3327c7d6d11381ff057388edea266bf4ea1de4a6216b9c96b5ffc16bf6bb653d`; CRC checks pass. Independently verified all ten inner SHA256SUMS entries, normalizing the manifest's `./` filename prefix. The Linux archive hashes to `ef7bc4971785aab47a07758e15f2f70fcf277b52e861b3888df956e430afaea3`.

Read the binary directly from that nested archive and matched it byte-for-byte to the extracted executable: 18,333,858 bytes, SHA-256 `022c0dd10dc7f83dea79d6424ab5462ef599c9a5429244437d1d77f58b7f14cf`. Its embedded Go build-info record contains Go1.26.11, Linux/amd64, CGO_ENABLED=0, VCS revision11fd and vcs.modified=false, consistent with runtime-binding.json and saved version.txt. I did not execute the binary. Manifest/hash matching establishes artifact consistency, not an independent reproducible rebuild, signing guarantee, new source digest or current151 qualification.

Root may use this exact already-built artifact for bounded actual HTTP checks without cold compilation, preserving its149/synthetic11fd scope. Review of completed HTTP requests/assertions/results remains pending; no expected outcome is inferred from having a usable executable. No browser run, future module, hosted deployment, release or licence choice is part of this lane.

## Completed bounded native HTTP acceptance

Inspected `native_http_acceptance.py`, final results/log and the three preserved interrupted-driver result files. Final report has13 distinct passes, zero failures and server exit0; the final stdout summary matches all result counts and observations. The driver asserts the verified binary hash before spawning the actual localhost server with a new synthetic SQLite fixture, performs real cookie/CSRF-bearing HTTP requests and reads selected business tables through a read-only SQLite connection. Requests are not mocked, redirects are deliberately observable, and business state is not edited directly by this driver.

The assertions cover delivered same-origin connect CSP; real registration/setup/join; fresh and refused terms/departure checkbox IDs, unchecked state, implicit-label association and error ARIA/focus links; terms destination preservation, stale-version refusal and accepted-state rendering; escaped departure reason; malformed-body and invalid-CSRF refusal; actual ordinary departure; last-administrator409 refusal; and real authenticated session-extension POST200 with JSON decoding. This is meaningful bounded acceptance of149/synthetic11fd on the exact bound binary, not a browser enforcing CSP. The local synthetic credentials and fixture remain separate from production data.

State-refusal checks hash selected `networks`, `members`, `transactions`, `entries`, `audit_events` and `terms_acceptances` rows where present. They establish invariance for those observed rows, not a whole-database/no-side-effect proof across every table. The driver accepts valid nested implicit labels; final observations explicitly report all four tested label associations as implicit and no explicit `for` attributes. The earlier prepared Go tests' literal explicit-for compatibility gate therefore remains open; this HTTP driver does not silently weaken or claim execution of those tests. It is not a screen-reader, accessibility/browser geometry, race, full-project or current151 qualification.

The preserved interruptions are separate driver/fixture history: initial registration422, later expected422 versus actual last-admin409, then bare network-route307 before extension. Final driver changes use a valid synthetic password, documented409 expectation and a known200 page for the CSRF token. No product repair or product functional red is inferred from those failures. The root supplied the source-based409 interpretation; this reviewer did not open new product/held implementation source. All final13 assertions reached completion on a fresh fixture. Earlier CI failures and residual preservation work remain unclosed by this bounded run.

## Final original-provider log verification

The five subsequently supplied original logs have now been inspected independently, upgrading the earlier root-reported details above. All five contain synthetic11fd/1491967 checkout identifiers; conclusions remain bound to that historical149 source, not current151 or newly moving aliases.

- Linux: the actual command records the race suite with30-minute package timeout. Log shows `panic: test timed out after 30m0s` while `TestAvailableCreditTable` / `at-limit` were running, then service packageFAIL at1800.102s and process exit1. There is no named assertion-failure event in the original terminal artifact. This is an incomplete timed-out suite, not a successful suite or evidence that the two running assertions passed. The log does not establish a production defect, deadlock cause or performance conclusion by itself.
- Lint: golangci-lint2.15.0 reports one gosecG120 issue at `internal/web/middleware.go:117:29`, `ParseMultipartForm(maxFormBodyBytes)`. This verifies the diagnostic, not a new blanket suppression approval. The prior pinned151 composition preserved its existing bounded-form annotation; a passing new-head lint run is still required.
- macOS Intel: actual `go test -race -count=1 -p 2 -timeout=45m ./...` lists16 passing test-bearing packages and two no-test packages. Service passes at2057.046s under its longer45-minute timeout. That separate platform result does not close the Linux30-minute failure.
- Windows: actual `go test -count=1 -timeout=20m ./...` lists16 passing test-bearing packages and two no-test packages. It is explicitly non-race.
- Browser: counted605 successful test lines and final `605 passed (7.0m)`. The original unstrengthened `csp-sweep` and `session-extend-csp` tests both appear as passing. This qualifies those executed149 test callbacks, not the later two-file response-guard hardening or latest151 suite.

The captured Core run therefore remains seven successful jobs and two failed jobs; no overall green or merge qualification is granted. Full Linux coverage, exact owning-head CI, surviving distinct-topic integration/acceptance, explicit-label test compatibility and standing decision/ownership gates remain separate. Externally advancing QR/QA aliases or newer branches cannot inherit this snapshot's preservation classification without fresh metadata. No current alias/new-feature/held source contents were inspected. This completes the bounded artifact, HTTP and original-provider evidence review; only this review file was written.

## Final report and receipt verdict

Read the final README and receipt against the original artifacts, five provider logs, metadata classification and completed HTTP evidence already reviewed. **No blocking factual/count/scope discrepancy was found.** Exact artifact/binary/source bindings and all recorded counts agree. The report preserves7/9 hosted successes with both actual failures, partial Linux service coverage, three driver interruptions, selected-table limits, implicit-versus-explicit label compatibility, historical149/current151 separation and unqualified advanced aliases. No failed original is replaced by a later synthetic or native pass.

The final census artifact has188 distinct recorded heads in100+88 pages; its stated comparison184 unchanged+3 changed+1 new is arithmetically consistent with the187-head previous snapshot. This is recorded metadata freshness, not semantic review of new/advanced alias code or an independent current remote query by this reviewer. Source/global/L9 authority and applicable later decision provenance remain unresolved in this lane. Any recorded own-task release is separate from product/source authority; no broad integration, merge, release or actual-main acceptance is granted here.

The receipt's explicit-for compatibility flag is a static existing-assertion mismatch, not a new executed Go failure. The README correctly preserves that distinction and avoids claiming a browser or race run from the Python HTTP driver. All prior review limits continue to apply. Only this review file was changed; no commands/tests/builds were re-executed for this final report check.
