# PER-013 final publication audit

Reviewed 2026-12-04 UTC. This is an independent, read-only audit of the frozen publication components, reports, source inputs and original native receipts. Only this external review file was written. No Go, formatter, test, build, application, browser, source-proof builder, remote mutation or previous qualification was run again. Python standard-library archive, JSON and hash inspection was used.

## Disposition

No blocking integrity or claim-scope finding in the reviewed bundle. The prepared correction and focused native Linux qualification are consistently represented. Publication may preserve these exact components and this external review; this is not formal project approval, integration approval, a main qualification, or release of any other owner's task or workflow.

The three components are intentionally independent. The code capsule does not contain the original ZIPs or duplicate their extracted payload directories. All three must be durably preserved and read back by the publishing coordinator. This reviewer verified their current local bytes, not future publication or remote readback.

| Component | Bytes | SHA-256 |
|---|---:|---|
| `code-evidence.tar.gz` | 164450 | `793366b0f7527556482fb3119d354512c9e0e30d4462ac4367f0e48758b5b8ba` |
| `attempt1-original.zip` | 485621 | `fb7f866f03a2b26f92fa8238ae4c64a2f4009d77d7f684bb2f7f6bd99cef703a` |
| `attempt2-original.zip` | 612068 | `f0c3cde65cb67466c9f4a182eb7ad32c82f051a88630651f3365f53714cba8b9` |

## Archive and manifest checks

Every component's recalculated size, SHA-256 and Git blob ID matches `component-manifest.json`. The code capsule contains exactly 39 unique regular payload files plus `manifest.json`: 40 members total, with no absolute or parent-traversal paths, directories or links. Its embedded manifest is identical to `checkpoint-manifest.json`; every listed size/hash matches both the archived bytes and current local input. There are no unlisted code-capsule members. The 39 payloads include the final source/runtime/first-attempt reviews, README, current source/QA manifests and integration aid. This final review and the component manifest remain external to avoid changing the frozen capsule's digest.

The first and final original ZIPs pass CRC validation and contain respectively 71 and 98 unique flat ordinary PUBLIC receipt payloads. Every payload's size/hash agrees with its attempt manifest and every extracted copy is byte-identical. Their names and inspected contents contain no private capture, database, session/cookie file, executable, profile or toolchain payload. Preserved provider-response records bind the ZIP digests, byte counts, run IDs and coordinator heads consistently; this audit did not make a fresh provider request. The earlier independent runtime reviews document their own provider reads.

All nine current QA-manifest entries independently match their payload hashes and byte counts. The frozen source test is 5321 bytes, SHA-256 `198f31ba51509e8b818a57b905d27d0682fd78eca74b788f0a029eb7d32714ed`. The retained 5329-byte first-attempt test becomes these exact bytes only by replacing its two ` + tag + ` occurrences with `+tag+`, removing eight spaces. There is no other byte change. The strict formatting gate remains literal empty stdout and stderr.

## Native evidence and reporting

The raw first-attempt RED stream has 46 events: ten named runs, six named passes, four named failures including the parent, one package failure, one package start and 24 output events. Its missing-wording assertions occur only in the three expected zero-credit cases. The first attempt then reaches a formatter gate whose stdout is exactly the new test filename plus newline. No GREEN compilation, test, race or vet command is present. The historical failure is preserved and is not converted into a GREEN success by the later run.

The final RED independently has the same 46-event structure and expected three assertion failures. Final GREEN normal and GREEN race each have 43 events: ten named runs, ten named passes, one package pass, one package start and 21 output events. Each stream is framed for the intended web package. The actual output consists of ordinary test framing and, for RED, the three known assertion lines; no fixture/setup error, unrelated diagnostic, skip, panic, timeout or race warning appears. Stream sizes/hashes match the published results and independent runtime review. Ten named cases means one parent plus nine subcases, not ten separate fixtures or twenty unique tests across two GREEN modes.

The recorded commands and build-info streams support complete `internal/web` test-package compilation, followed by execution selected only by `^TestZeroAvailableCreditHTTP$`. Final compile/test/format/vet exits agree with `results.json` and README: RED compile 0/test 1; GREEN formatting 0 with empty streams; normal compile/test 0; race compile/test 0; package vet 0. Go 1.26.11, native Linux/amd64, CGO enabled, correct GOMOD, GOWORK off, empty GOFLAGS and explicit VCS provenance are recorded. Binary fingerprints are runner-recorded bindings; executables are intentionally not uploaded for independent rehashing.

All 2246-file RED-before/after maps agree exactly, as do GREEN-before/after maps, including modes, sizes, hashes, status, tree and real HEAD/index/config metadata. RED tree is `92f28b851f1db9d6f4b8e1c38fc251ec7105bd69`; GREEN tree is `f1eed0594aae933660876dd8f1b7d1182169a5a4`. Across RED and GREEN, the test hash stays identical and exactly three production paths differ: format.go, dashboard.html and en.json. Their receipts match the reviewed local preimages/candidates. These are sampled source boundaries, not continuous monitoring.

All 32 first-attempt and 45 final command records report owned process-group absence without TERM or KILL. All available public stdout/stderr bindings were rehashed: 62 first-attempt and 84 final streams. Focused captures instead have hash/count bindings and qualified JSONL publication; no private raw capture is included. Private-runtime removal and HOME/Git environment assertions are receipt evidence, not a fresh live-process or deleted-directory inspection.

## Source, integration and scope

The production delta is the exact raw `Available == 0` predicate, one ordinary catalogue span alongside the retained numeric amount, and one new English entry. Independent JSON comparison confirms one added key, no removed keys and no modified prior values. The HTTP fixture checks exact balance/reservation/availability and displayed amounts across nine states, ordinary wording only for zero, and sampled financial fields after GET. It does not prove whole-database invariance, browser computed visibility, screen-reader behavior or the remainder of PER-013 history accessibility.

The sole current consolidated aid has 17 paths, 60879 bytes and SHA-256 `13960b3b404fec6f14afc3e9b7c3a3921b609b188e58826264086b5c14fea0d7`; its path list matches the source proof. The local partial-object content proof expressly uses missing-ok and supplies no runtime/readiness claim. Inspection confirms the hosted composer uses a full source checkout, strict forward/reverse private-index checks, actual tree materialization and unchanged real Git metadata; it has no missing-ok allowance. The pinned practical comparison's 11 exact preimages, five absences and one English whole-blob exception are correctly distinguished. Practical integration must merge the three catalogue-key changes and preserve unrelated catalogue content; the whole English candidate cannot be substituted.

README and source/runtime/attempt-one reports correctly retain these limits: only the local pinned formatter was extracted; no complete local SDK/cache readiness is claimed; full suite, browser, Mac/Windows, exact larger published combination, main and formal/protection gates remain unqualified here. Existing global/source/L9 ownership, held PRs, unrelated dirty work, policy/recovery/future activation holds and disputed later provenance remain outside this task. No fresh census or old-proof rerun is implied. Only the publishing coordinator may retire its own isolated workflow and release its own task after preservation; this audit does neither and releases no global or other-owner hold.

The observed evidence supports the focused zero-credit result and the exact publication-component integrity. Durable publication/readback and owned workflow/task retirement remain the coordinator's final actions, to be recorded separately.
