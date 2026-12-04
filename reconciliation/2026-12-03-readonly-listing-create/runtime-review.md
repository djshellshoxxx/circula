# Independent bounded runtime evidence review

2026-12-04 UTC. Task `CORE-readonly-listing-create-20261203`, claim `25bf24aaef549863d00a43e7d873da1a3d8996d9`. **Exact semantic RED is independently accepted. The GREEN correction and integration candidate are not qualified: GREEN compilation was killed before any GREEN test, race check or vet. Stop native attempts in the present capacity.** No Go, build, tests, controls, browser, remote, source or QA mutation was performed by this review. Only this report was written.

## Audited evidence and chronology

Reviewed `attempt2-native-evidence`, including all 39 command receipts, validated RED JSONL/results, build information, composers and complete source snapshots. Independently checked recorded stdout/stderr byte counts and SHA-256 values; the focused RED stdout maps to its published validated JSONL, and its stderr receipt is empty. Final summary SHA-256 is `bed43949d456789a9db2c8f3e3926f08d3d73a7fcedb1ebdde39c420c5170eeb`; validated RED JSONL SHA-256 is `c39ebfaf7e3122bc00eb9bd4920dd5c986c914c29d6b2b3adf8c4c8caeb4f00e`.

| Observed operation | Exit | Elapsed seconds | Interpretation |
|---|---:|---:|---|
| RED composition | 0 | 0.515 | Exact RED established |
| Complete web-package RED normal compilation | 0 | 22.762 | Full package compiled |
| RED binary build-info inspection | 0 | 0.017 | Expected native compiler/package/Git provenance |
| Exact focused RED execution | 1 | 0.522 | Expected semantic assertion RED accepted |
| GREEN composition | 0 | 0.570 | Exact correction applied only after RED gate |
| GREEN owned-path `gofmt -l` | 0 | 0.016 | Empty stdout and stderr |
| Complete web-package GREEN normal compilation | 1 | 11.151 | Compiler killed; qualification stops |

The RED binary receipt records 31615692 bytes / SHA-256 `7ff5ea96ee65e889e381b632796b9971141ecb88319b76894609c7d39401ffb5`. Independently read build-info output: Go 1.26.11, package `github.com/djshellshoxxx/circula/internal/web.test`, Linux/amd64, CGO=1, Git revision `15733e653554c9d189a1055d4699c44a05ab1b01`, modified=true, no race setting. Execution environment records native host/target equality, workspace off, empty GOFLAGS, local toolchain and `sum.golang.org`. The reviewed compilation-only resource override was active in the frozen attempt-2 driver; focused runtime defaults and all guards were unchanged.

## Exact semantic RED

Independently parsed the 87 JSONL events without executing the driver or tests. Named run counters and named final counters exactly equal all 20 manifest entries once each. There are thirteen named passes and seven named failures, one failing package final, no skip/extra named case and no unexpected action. Package elapsed is 0.372 seconds. The stream contains only Go framing and the four declared single safe assertion messages; no undeclared diagnostic text, panic, fatal runtime marker, race warning or incomplete-test marker appears.

In the following exact mapping, `M` expands to `TestReadonlyMembershipListingCreateHTTP`; `F` expands to `TestReadonlyListingCreateActiveFrozenFormHTTP`.

| Named record | Observed final | Assertion message |
|---|---|---|
| `M` | FAIL | None; descendant propagation |
| `M/active` | PASS | None |
| `M/active/direct_get` | PASS | None |
| `M/active/successful_create` | PASS | None |
| `M/suspended` | FAIL | None; descendant propagation |
| `M/suspended/direct_get` | FAIL | `RL_CREATE_GET_MEMBERSHIP`, exactly 1 |
| `M/suspended/stale_valid_price` | PASS | None |
| `M/suspended/stale_malformed_price` | FAIL | `RL_CREATE_POST_PRICE_MEMBERSHIP`, exactly 1 |
| `M/suspended/edit_get_preserved` | PASS | None |
| `M/suspended/stale_edit_preserved` | PASS | None |
| `M/restored` | PASS | None |
| `M/restored/direct_get` | PASS | None |
| `M/restored/successful_create` | PASS | None |
| `M/departed` | FAIL | None; descendant propagation |
| `M/departed/direct_get` | FAIL | `RL_CREATE_GET_MEMBERSHIP`, exactly 1 |
| `M/departed/stale_valid_price` | PASS | None |
| `M/departed/stale_malformed_price` | FAIL | `RL_CREATE_POST_PRICE_MEMBERSHIP`, exactly 1 |
| `M/departed/edit_get_preserved` | PASS | None |
| `M/departed/stale_edit_preserved` | PASS | None |
| `F` | PASS | None |

The seven failure records are precisely four expected leaves, two inactive stage parents and the membership root. Two GET markers and two malformed-price markers occur in total. These establish the intended baseline presentation/refusal regression under the frozen test. They do not establish that the correction passes. Existing active/restored create behavior, valid-price refusal, edit preservation and frozen-network GET passed on RED. Network-scoped read/refusal snapshot comparisons emitted no failure; their coverage remains the reviewed row/count scope, not whole-database immutability.

## Source, QA, privacy and cleanup

All main/RED-compiled/RED-after/GREEN-before snapshots preserve the same real Git HEAD/index/config metadata. RED-before, postcompile and RED-after file snapshots are exactly equal. RED is `b891ea4fed375f87c08261724b6ae14932540b80`; GREEN-before is `157e3aa490f6139feca354d86cbb48b8203d4454`.

Independently compared all 2251 current `attempt2-checkout` files, modes, lengths and SHA-256 values to GREEN-before: exact equality. Current real Git metadata still equals the initial main metadata. Both frozen sources match their manifest hashes, including new test `1501f4e4748501dde713f637ea42700f16922b6560015108e7499f2663d0c0b0` and unchanged catalogue `b0d700d5963d0f1fd34421c5bdb829ec4699870b77c3b1008642a02a2b7612c1`. All fourteen current attempt-2 QA files match the driver's `qa_before` exactly, including changed driver `22019898cba11f5220d6d35e3a623c8b81f7ea6d9d88fa33c8d0ebc70d40dbb4` and source manifest `7d7489577e326a5d671036e5deed8488d0e9e680693e3444e3b5e380894e8c10`.

The driver did not reach its final successful source/QA checks, because compilation failed. The independent current comparisons above close the postfailure source/QA check without inventing a successful terminal driver receipt. All 39 owned process groups report absent; none required TERM/KILL cleanup and none timed out. The private runtime path from compilation argv is absent, agreeing with `private_runtime_removed=true`; the RED binary and original private captures were removed. Only the completely validated expected RED stream was made public. No GREEN focused stream exists.

## Unresolved qualification and closure

GREEN compile stderr is 152 bytes, SHA-256 `3a6eba024b5a2554aec1fbb7982fd31ae30303d4ba339d69bb9f523060423586`, exactly the first attempt's compiler diagnostic ending `compile: signal: killed`. It occurred after 11.151 seconds within a 900-second compile deadline. The evidence does not identify the signal sender, prove OOM, establish compiler peak use, or show adequate effective memory capacity. The postfailure low-available-memory/no-swap receipt makes resource pressure plausible only. The mitigation allowed RED compilation in this attempt but demonstrably did not complete GREEN compilation; it is not proven to resolve the environment problem.

No GREEN build-info/binary provenance, GREEN normal test, GREEN race compile/test, or vet command ran. Summary success=false is accurate. No corrected-runtime, race-clean, vet-clean, full-suite, current-main/practical/formal approval, integration or publication claim follows. Preserve both attempts and stop further native retries in this capacity.

Future closure needs changed, demonstrably adequate capacity and a reviewed GREEN continuation bound to this accepted RED receipt, the same exact GREEN tree, two frozen sources, twenty expected names and all existing privacy/provenance/source/metadata/deadline guards. Complete GREEN normal compilation/build-info, all twenty normal passes, complete race compilation/build-info, all twenty race passes without race warnings, and vet must still succeed, with final unchanged-source/QA/frozen-source and cleanup evidence. The accepted immutable RED does not need repeating solely because capacity changes; source/test/semantic-contract changes require reassessment. The original serial driver's entry point cannot simply be relabeled a successful continuation: any continuation procedure and its distinct evidence must be reviewed explicitly.
