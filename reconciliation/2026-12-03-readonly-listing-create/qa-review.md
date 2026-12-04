# Independent listing-create QA/source-contract review

2026-12-04 UTC. Task `CORE-readonly-listing-create-20261203`, claim `25bf24aaef549863d00a43e7d873da1a3d8996d9`. **Approved for the bounded serial native RED → GREEN normal/race qualification. No blocking QA/source-contract finding.** This approves the inspected frozen inputs and procedure; native execution and compile readiness remain unproved. Only this report was written. No Go, build, tests, controls, composer, browser, remote operation, or QA/source mutation was performed by this review.

## Independent bindings

Read the prior approved QA review, both current scripts, adapter reports, source manifest, source proofs, writer manifest/test, and production diff. Recomputed manifest SHA-256 `7d7489577e326a5d671036e5deed8488d0e9e680693e3444e3b5e380894e8c10` and QA source-proof SHA-256 `638cb9b82ba17b5d279181b5f6e6ca9b309c5f9086075e6cca68ecb1ab80e863`.

| Binding | Full object ID |
|---|---|
| HEAD | `15733e653554c9d189a1055d4699c44a05ab1b01` |
| Main | `b0ab3d2a7c74dd771083ae2f57dffbf47e959028` |
| Exact prior31 baseline | `7c898c4131deb486b6374ac14bb32b41dfdae8fc` |
| RED | `b891ea4fed375f87c08261724b6ae14932540b80` |
| GREEN | `157e3aa490f6139feca354d86cbb48b8203d4454` |

Actual checkout HEAD/main match; read-only porcelain status is empty. Independently recomputed all five patch byte lengths and hashes against the manifest. Each patch's complete bytes equal the corresponding full binary Git tree diff. Base is byte-identical to the prior task's complete-main-code patch (117539 bytes, SHA-256 `2a536265e9265621043db95525567d89611f1502206d60e7ee433f612894980d`). RED adds only the new regression test to the exact prior31 tree; GREEN changes only `internal/web/h_home.go` from RED. The production patch adds precisely the two eight-line-total membership guards at the start of `listingForm` and `listingCreate`, with the latter before form extraction/price parsing.

Verified availability of 2364 distinct tree/blob objects reachable through the four source trees using ordinary full-object Git queries, without missing-object tolerance. Read the corrected canonical strict forward/reverse/reapply proof and preparation script; this review did not execute composition or repeat private-index mutation. The initially uninitialized private-index attempt reported by root does not weaken the final exact-tree bindings: all current generated patch bytes independently match the pinned objects.

The new test is identical in writer source, RED, and GREEN, SHA-256 `1501f4e4748501dde713f637ea42700f16922b6560015108e7499f2663d0c0b0`. `internal/web/listing_validation_catalog_test.go` is identical in prior31, RED, and GREEN, SHA-256 `b0d700d5963d0f1fd34421c5bdb829ec4699870b77c3b1008642a02a2b7612c1`. GREEN's production file equals the writer postimage.

## Exact execution and assertion contract

The anchored selection contains only `TestReadonlyMembershipListingCreateHTTP` and `TestReadonlyListingCreateActiveFrozenFormHTTP`. Independently enumerating the source yields exactly 20 named records: two top-level tests, four lifecycle stage parents, and fourteen nested leaves. The standalone frozen-network top-level test is also a terminal case; no catalogue or prior regression top-level test is selected. Complete web-package compilation is retained.

The predicted RED has seven failed records: four leaves, suspended/departed stage parents, and the membership root. The other thirteen named records must pass. The four leaves each emit one exact safe marker:

| Leaf under membership root | Marker | Count |
|---|---|---:|
| `suspended/direct_get` | `RL_CREATE_GET_MEMBERSHIP` | 1 |
| `suspended/stale_malformed_price` | `RL_CREATE_POST_PRICE_MEMBERSHIP` | 1 |
| `departed/direct_get` | `RL_CREATE_GET_MEMBERSHIP` | 1 |
| `departed/stale_malformed_price` | `RL_CREATE_POST_PRICE_MEMBERSHIP` | 1 |

This prediction agrees with inspected baseline handlers: GET immediately renders 200; malformed price renders 422 before service membership authorization; valid-price creation reaches unchanged service authorization before idempotency/mutations. The combined refusal assertion emits only once per failed leaf. Stage/root failure propagation adds no diagnostic assertion. The refreshed membership middleware and unchanged edit paths support the preservation controls. No baseline runtime outcome is asserted here.

The immutable regression retains the same cookie-jar browser across active/suspended/restored/departed transitions, cached real forms, same-origin POSTs and real CSRF/idempotency values. Positive controls cover active/restored forms and exact successful persisted creates, frozen-network active GET, existing edit refusals, and network-scoped no-write snapshots around reads/refusals. Snapshot coverage has the stated limit: listings/accounts are compared as ordered rows; other event/idempotency tables are represented by counts; this is not whole-database immutability. GREEN normal and race must each run the same 20 names once, all passing.

## Adapter and safeguards

Independently recomputed current driver SHA-256 `2f0837d84d2ce830dbf0e16f07bb9b3b56ba783e7889d2b5d1a7e07e5efe1b9d`. Full textual comparison shows only the prescribed prepared-tree, new regression/catalogue path, and format-path literal substitutions. Independent AST comparison finds all 21 function bodies identical except `read_contract`. Composer is byte-identical to the prior reviewed composer, SHA-256 `a39446abc5d25afb5f929db2d9668ed3fa9235094100fba5dd153fa11099a034`. The existing `circula-readonly-proposal-native-` temporary prefix is unchanged as accurately disclosed by the adapter report.

Unchanged safeguards include exact full-source trees, real index/config/HEAD preservation, frozen source and QA snapshots, clean native Linux/CGO/toolchain checks, complete package builds, explicit Git build selectors and exact compiler/package/VCS/race provenance, and postcompile source snapshots. HOME/checksum behavior and removal of inherited Git selectors/denylist marker are retained.

Focused raw diagnostics remain private until the entire expected stream validates. Exact per-name run/final counts, seven expected RED failures, four exact marker counts, package result, safe framing and rejection of undeclared diagnostic text remain enforced. Unexpected captures publish hashes/byte counts and bounded known-name coordinates only. Complete validated semantic RED is required before GREEN composition. Per-command/overall deadlines, process-group cleanup, private-directory identity/mode checks, runtime removal and public artifact constraints are unchanged.

Root should bind this report and the final packaged QA snapshot and verify the pristine checkout plus intended SDK/cache environment immediately before the single invocation. This closes the ordinary report-after-snapshot gap without changing approved inputs or relaxing parsing. Runtime evidence requires separate review. No current-main/practical/global-owner, full-suite, browser, publication, or completion claim is approved by this source-only review.
