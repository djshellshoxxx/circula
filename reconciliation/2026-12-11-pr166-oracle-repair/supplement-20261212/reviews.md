# Independent bounded API oracle and SEC-005 wording review

Review date: 2026-12-12. Review covers `CORE-PR166-API-oracle-mutation-qualification-20261211` and the documentation proposal `CORE-PR166-SEC005-coverage-wording-20261211`. No source integration, publication, or formal combined qualification is asserted.

## Disposition

Approved within the bounds below. The injected API fault demonstrates the repaired oracle's sensitivity to an unknown-baseline raw-token echo. The documentation accurately describes the bounded tests and retains the existing requirement limits. The earlier diff-check attribution finding is resolved by root's later standalone receipt, with its chronology explicitly distinguished below.

This reviewer performed source, JSON, hash, byte-boundary, and artifact checks. The reviewer ran no Go commands, compilation, application tests, or native test reruns, edited no source/controller, and inspected no environment values or proxy values. Private response bodies and test Output records were classified locally without printing them.

## Source identity and preparation history

Pinned baseline HEAD is `29a2a2714bf426e642245fa445b905baaa4a36a9`, tree `82455a3e102d3271d7f1c85d8594437aaa5a4fe6`. The existing qualified two-Go-file proposal remains tree `0a6080f642483e5d403ead69ba5d1f23df007307`. That tree binding is a constructed source identity, not a new commit, merge, or execution identity.

Initial source review found two missing strictness checks: total `"instance":` member cardinality in the mutation precondition and exact package-terminal cardinality in the controller. Preparation was then interrupted after unrelated root tool calls reportedly aborted before dispatch. No automatic approval-review rejection was reported. The preparation writer stopped and supplied a read-only handoff; the hardenings were still unimplemented at that point. Root subsequently reported restored local command capability, became sole writer, added both checks, and removed the private environment-file hash from public bindings while retaining a comparison only in controller memory. The four original hashes remain in `pre-hardening-hashes.json` (SHA-256 `bb2fb2d109c0c5a3f22617889d669d9ec6a0478cbb1389292230eccc3da747ac`).

The reviewer independently reread and approved the hardened sources before the native qualification. Preparation/root handoffs reported that no Go invocation preceded this approval. Final source hashes were verified again after execution.

| Approved artifact | SHA-256 |
| --- | --- |
| `controller.py` | `5721f1ff1e605e833f21ef02ab3a1cc9b56f072251d1c3c791327dad52d66bde` |
| `bindings.json` | `d044a8a91079d7e9e284639b1d23df5c9fad53e47d2fe966237c6a47222e5a8c` |
| Old mutated API variant | `eee92164a1c7f1ed45df8e779b712f590963a573d6579d833503484d91833893` |
| New mutated API variant | `522362466fe1dca6b61e0cf4bd5ce24d00ebacc334944f24ca0070094ad6d4c8` |
| API `receipts.json` | `ff20dd17c227f5b0db5c577a3995ea708380d5c442e28b51c3c1d6e1201cc640` |
| API `result.json` | `c154c60817072368e580fb62235170c4b49a47b68f10d426437c88a54e552d58` |

## API fault qualification

Each variant equals its exact API preimage plus two byte-identical insertion blocks: the once-only cleanup counter and the controlled response mutation. Old preimage Git blob is `222b5467fadb92e5aab40f7aa560dd23fc1be41b`; new preimage is `0df65cf14dddb8aad228abb20dff3496f4ca6890`. There are no other variant edits relative to those respective preimages.

The mutation occurs only after `w.post` and only when `tok == tokens[0].token`. Preconditions require one exact redacted instance member, one total instance key, one redaction marker, no existing raw-token echo, and no preceding mutation. Replacement changes that single instance path to the fixed unknown fixture token. Postconditions require exactly one raw-token occurrence and no redaction marker. A fixed log marker and cleanup assertion enforce one injection. Headers, handler implementation, state transitions, membership checks, and ledger behavior are not mutated.

The selected command runs only `^TestSEC005InvitationRefusalIsUniformInAPI$`, normally, once, with a bounded test timeout. The additional focused helper test is excluded from this selection. Source inspection establishes temporary SQLite and in-process response-recorder fixtures with activity signals default off; the selection performs no policy-change setup, SEC-026 activation, trade, SMTP, or deployed operation.

All 2,274 files in the fresh API checkout matched pinned baseline before execution. During each controlled overlay only the API test differs; the other 2,273 files, including the original web test, remain baseline. The checkout has a real full `.git`, no alternates or shallow marker, and no shared object hardlinks observed. The controller binds Git selectors, real GOMOD, source inventory/modes, prior protected artifacts, module files, and the pinned Go executable. Runtime Git selectors and transport proxies are removed. Raw streams are private; public records omit test Output, bodies, tokens, and environment values.

| Variant | Compile | Run | Named outcomes | Package outcome |
| --- | --- | --- | --- | --- |
| Old oracle plus fault | Exit 0, 14.991 s | Exit 0, 0.342 s | Six PASS | PASS |
| New oracle plus same fault | Exit 0, 4.861 s | Exit 1, 0.163 s | Parent FAIL; five state subtests PASS | FAIL |

Private raw JSON independently confirms exactly seven terminal records per run: six distinct selected named tests and one package terminal, all belonging to `./internal/api`, with no skips. Each run contains one identical fixed marker. Old has only the marker diagnostic; new has that diagnostic plus exactly one expected parent raw-echo assertion. All remaining Output records are expected run/outcome banners. The new assertion body contains only the fixed unknown invitation echo in its instance, with expected 404/not-found fields; it does not reveal random used/revoked/expired invitation tokens.

All eight command receipts and 16 raw-stream byte counts, SHA-256 values, and 0600 modes were verified. Recorded GOMOD is the new checkout's module. Both build-info captures establish Go 1.26.12, pinned revision, modified source, CGO enabled, and no race build. The pinned Go executable SHA-256 matched `1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f`.

Post-run checks confirm all 2,274 baseline files restored, pristine checkout, unchanged bound Git metadata, all 2,295 protected prior source/proposal/evidence files unchanged, deleted test binaries, and empty task temporary directory. Public bindings contain no private environment-file hash. Owned process-group absence is receipt evidence within the current namespace, not a cross-namespace guarantee.

The old result is an observed false green under a synthetic response-only fault. The new result is bounded oracle sensitivity evidence. Neither is a production disclosure finding. No healthy-47 rerun or race fault-variant qualification occurred.

## Documentation and combined source review

The documentation checkout has exactly four changed tracked paths: the two frozen Go overlays and two documentation files. All other 2,270 tracked files match pinned baseline; all 2,272 non-documentation files match the existing qualified GREEN source hashes. The frozen web/API blobs remain `cebe93c84bd2a5c4415e7d0ec046a226bc786b8e` and `0df65cf14dddb8aad228abb20dff3496f4ca6890`. No untracked files, including ignored files, were observed in that checkout.

| Documentation artifact | SHA-256 |
| --- | --- |
| `postimage/docs/specs/09-security-privacy.md` | `c4292cf9a48f1c94e3bf6e66a73c4126cc4c26e19391017acb935635271c7af0` |
| `postimage/docs/TRACEABILITY.md` | `3af04eec23ff362952637a1e03cc38d4273bd3a76b04ed20c6a68d5fbe6f5b5b` |
| `documentation.patch` | `da8d5fca4d78da67a333ed82687171a7a5782248f9c729751cd255a2b3a101d9` |
| Documentation `receipts.json` | `00601743dd6701cf4631e2a3cb15e0f7673db730c3091f561cdabf9a1275f408` |
| Documentation `result.json` | `b7bac2b36c9f39cffd8d6a54a4417e0918d500d4f293122d8c8d3075a9e3000b` |
| Root standalone `diff-check-receipt.json` | `9d0356b3e48fa0f5eff0b7f5d360f2cf463835638938c328d35f419946d906f4` |

The spec changes only its descriptive SEC-005 invitation update clause: preimage byte range `[6594, 6957)` becomes postimage `[6594, 7495)`. Prefix and suffix bytes are identical. This preserves every normative section, other status row/clause, SEC-005 partial status, earlier recovery/sign-up and Argon history, and the timing remainder pending QA-040/DEC-023. `sec005-row.txt` exactly matches the full updated row.

The wording accurately bounds the six-state outsider fixture, selected header and normalized response comparisons, and zero outsider memberships. Exact caller-supplied web form-action/local login/register next-link attributes are the test's exceptions; visible text, comments, and additional attributes remain checked. The API description accurately identifies raw-body checking before comparison masking, including the unknown baseline, and the malformed fixture's problem-instance exception. These describe test behavior and grant no new disclosure permission.

Only two generated inventory lines change: base HEAD metadata `3846fd3` to `29a2a271`, and the SEC-005 row with the updated note and two helper citations. All other lines, counts, and unqualified `not recorded` execution cells are unchanged. The complete documentation diff has three insertions and three deletions.

Generator source inspection confirms the selected path parses source/AST and specs; the optional evidence reader returns before evidence operations when no evidence filename is supplied. The actual individually receipted commands are GOMOD discovery, normal projection generation, and freshness checking, all exit 0. None uses `-record-results`, `-evidence`, or application test arguments. Capture hashes/modes and real GOMOD were independently verified. The generation output reports 531 IDs, 14 built without test citation, zero unknown IDs, zero duplicates, and 895/906 resolving legacy citations; freshness reports up to date. The inherited citation gaps are retained.

The earlier HANDOFF grouped `git diff --check` with commands described as all exit 0. The writer confirmed two earlier grouped shell invocations completed successfully and showed no diff-check diagnostics, but neither separately recorded diff-check's own exit code. Root subsequently supplied a standalone receipt for `git --no-optional-locks diff --check`: exit 0, zero stdout/stderr bytes, both empty-stream hashes. This later root verification resolves the check-evidence gap; it must not be attributed retrospectively as an individually receipted writer command.

Existing native receipts independently support 37 named helper passes plus 10 named compatibility-flow passes in each of normal and race modes. Each of the four same-package helper/flow binary SHA-256 comparisons matches. That establishes the handoff's reused-evidence statement within its recorded runner/build limits. The original proposal and prior evidence remained unchanged in the protected-file check.

The four-path source arrangement was reviewed for byte identity and generated documentation freshness. It was not newly executed as a whole-source application-test qualification. Existing Go evidence is reused, and the normal-only mutation evidence remains separately scoped. No formal or published combination claim, timing-threshold settlement, requirement completion upgrade, source-owner change, or held-work activation is established by this review.
