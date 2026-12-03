# Independent UX-023 hint RED/GREEN evidence review

Outcome: approved as bounded evidence that the two missing associated-hint format explanations caused the intended normal RED, and that exactly two existing English hint-value changes satisfy the same strengthened tests in normal/race execution with web vet passing. No material evidence inconsistency or remaining runtime finding identified. Final source tree: `d2d5d7299845c5de23ba5bf8202d91949d82a0e0`.

The reviewer used only already produced source/proof/command/stream/receipt reads, Python hash/JSON/byte/tree analysis and retained executable rehashes. No Go command, compilation, test, vet, browser, probe, remote request, source mutation, baseline-report edit or publication was executed. Only this separate hint-evidence runtime report was written. Prior accepted UX-023 evidence/archive remains separately frozen and this result does not relabel it as the strengthened hint acceptance.

## Exact source and execution binding

HEAD remains `15733e653554c9d189a1055d4699c44a05ab1b01`. Independently reconstructed source states are accepted baseline `05979b5ea81739e8be403203536f5a12fa2a7ac0`, expectation-only RED `78ddf75575d9d33cea71b9f5058e0ac48f6bf3d4`, and final GREEN `d2d5d7299845c5de23ba5bf8202d91949d82a0e0`. RED differs from baseline only in the new test-file expectation literals; GREEN differs from RED only in `internal/web/messages/en.json`. Test bytes remain identical from RED to GREEN: 10666 bytes, blob `d82640fd8a9227a4f0864770d3677d4f05de0f61`, SHA-256 `8ef0986ac982763c5587c7d858d4e16a495570aa698edb15a5b2fe9edf1e10df`.

Independent exact-byte transforms prove that only the two expected hint strings changed from accepted test92c to test8ef, and only these keyed existing English other-value strings changed from RED to GREEN:

| Existing English key | Final value |
| --- | --- |
| `setup.grant.hint` | Credits given to each new member. Amount in credits, using the decimal places chosen above. Use 0 for none. |
| `listing.price_hint_edit` | Amount in credits, up to the network's decimal places. Empty removes the price. |

Old English SHA is `4b8249efc31b7bf6d26305bfb7242f8c7952a810cd2f02c143b99bd9f0628fa6`; final145354-byte English SHA is `63fd514583acec63393a856ae352997661bfeaf8008044ddb9cf8730384e2c83`. Duplicate-key-rejecting JSON analysis independently confirms identical key/order and per-key schema/order; only those two other strings differ. Exact byte transformation preserves every unrelated byte. Parsing, money/precision arithmetic, policy/defaults, optional-price behavior, keys, placeholders, schema and locale settings are unchanged. This is accepted-format UI copy coverage, not a money or policy behavior change.

Each phase has byte-identical full before/after snapshots of2245 source entries. All current GREEN source bytes/sizes/modes/blob hashes independently match its snapshot, whose tree was independently reconstructed. All ten earlier EA9 entries match the frozen confirmation manifest. Real HEAD/config/index and go.mod/go.sum remain unchanged within and across both phases. Current Git metadata matches GREEN's snapshot. Separate source approval SHA is `75eb727fe6865a54f4b04b682b44af3038a25fe059fa97e076d7c367dcd7f943` (7460 bytes).

## Actual RED cause and preserved history

RED actually compiles the complete normal web test package successfully (29.069 wall seconds), then selected runtime exits1 in1.323 seconds. Its51 valid JSON events contain exactly eight named runs, one named pass (`TestListingMoneyControlAcceptanceHTTP/create`), seven named failures and a separate package failure. Failed names are setup0/1/2/4, listing/edit and their two parent rollups. No skip or race-warning marker occurs; every event uses the expected web package, with package framing start then fail.

Independent extraction finds exactly16 source assertion messages and matches the classification receipt's message list byte-for-byte:12 setup signup-grant associated-hint mismatches and four listing-edit price associated-hint mismatches. Actual rendered hint text is the original text; expected text adds decimal-format guidance. No other assertion, compile, environment, fixture, storage or amount error is present in the raw output. This is direct semantic failure evidence, not merely attribution from a nonzero exit.

The raw RED summary's `normal named run/pass mismatch` is the audit's final error after actual failed test execution. Its receipt still accurately records test exit1; the separate classification explains the cause without rewriting the raw summary. RED performed no race compile/runtime or vet. Its seven command receipts have only the expected normal-runtime exit1; every command avoids timeout and records its known own process group absent, with no cleanup signals needed.

The retained pre-GREEN preservation map has SHA `6ae409da76b91a91fae0e21757b63582d153b6ccf35065a3039c5a4c30b5d517`. The reviewer independently rehashed all29 mapped files against its historical captured values: zero mismatches. Provenance is explicitly the executor's retained functions.store capture after RED classification and before GREEN preparation; no original wall-clock timestamp was stored, and none is inferred. The independently performed present comparison verifies preservation against that supplied historical map, not reviewer observation of the original capture itself. All RED source snapshots, raw summary, receipts, logs, JSONL, runner and classification remain retained.

## Actual GREEN stages and exact named framing

All eleven GREEN command receipts independently equal their standalone files and every stdout/stderr SHA matches actual bytes. All seven RED receipts and their fourteen streams likewise match. Both phases use actual Go1.26.11 Linux/amd64 host and target, CGO1, GOWORK off, GOTOOLCHAIN local, the exact hint-checkout GOMOD, GOPROXY off, default sum.golang.org and inherited HOME `/home/agent`. Compilation uses explicit checkout Git selectors and `-buildvcs=true`; runtime clears Git selectors and the child-test marker. Existing warm caches/SDK are reused, with no download/module-verify command or retry.

| Actual stage | Exit | Wall seconds |
| --- | ---: | ---: |
| RED complete normal web compile | 0 | 29.069 |
| RED selected normal runtime | 1 | 1.323 |
| GREEN complete normal web compile | 0 | 22.592 |
| GREEN selected normal runtime | 0 | 1.168 |
| GREEN complete race web compile | 0 | 46.906 |
| GREEN selected race runtime | 0 | 12.011 |
| GREEN web vet | 0 | 2.131 |

GREEN completes in86.508 seconds. Every GREEN command exits0 without timeout and records its known own process group absent; no cleanup signals were needed. This is bounded known-group cleanup, not universal process absence or temporary-directory-deletion proof.

Both GREEN test streams contain35 valid events, all for `github.com/djshellshoxxx/circula/internal/web`, with package start/pass framing and no package/named failures, skips or race warnings. Independent reviewer-defined exact-name Counters require the same two parents and six subtests, each run/pass exactly once:

| Parent | Exact subtests | Named passes per mode |
| --- | --- | ---: |
| `TestSetupMoneyControlAcceptanceHTTP` | `0`, `1`, `2`, `4` | 5 |
| `TestListingMoneyControlAcceptanceHTTP` | `create`, `edit` | 3 |

Actual commands use the same anchored two-parent selector, direct test binary, count1 and four-minute timeout. Both modes pass the same eight named cases, not sixteen unique cases. Complete web-package compilation is distinct from execution of the full test package.

The unchanged strict tests still verify the actual associated control/hint, fresh/refused inputs, correction, retained escaped values, exact minor units and optional nil-price behavior. Their nonvolatile snapshot scope still excludes sessions, api_tokens, person_activity and SQLite internal tables as previously documented; those checks and helper are unchanged. This result establishes the bounded HTTP rendering/behavior assertions, not mobile keyboard or native browser observations.

## Retained binary and evidence identities

The reviewer independently rehashed the retained SDK and all three retained test binaries, matching recorded sizes/digests. Raw build-info records have exactly the expected library test path, Go1.26.11, Linux/amd64, CGO1, exact main15733 VCS and modified true; GREEN race additionally has race=true.

| Retained binary | Bytes | Independently verified SHA-256 |
| --- | ---: | --- |
| RED normal | 31235367 | `79a71b4ea4f4119b1b9a51b4d8b4d61b7f99776e54aa5e8cbc80c7092ddc97b7` |
| GREEN normal | 31235359 | `de91217d9d85b83f1480ddd9b53a54d9774b0e733116d6414978a232c160cf3a` |
| GREEN race | 45772599 | `420f707aaf1dafe2eec7e5b8e9d3ecbc74067bdf4888780d73a9a47f7153704f` |

SDK SHA independently matches `95499375c24b610cdc9e3684cec920174ec4c4f3f66d35b4332107f0f7d3d27d`.

| Core evidence | SHA-256 |
| --- | --- |
| RED raw summary | `3720d1086d93554ecf1cc734ed6a7ead2e55511f406d0a8528c2f02ca4eb3239` |
| RED JSONL | `d5f620197692a46801afe087d4e12948677d2cb307ae19008336a75e477698f6` |
| RED classification | `3afa1b3cbf8a6e07dddb9d204b05ef04e22d937e4a6bfaff2d426558f2e30693` |
| GREEN raw summary | `fa08b3e999056661ccdb3669d462e3e97d4c720484e7a132f0f1f4fcda9c859d` |
| GREEN normal JSONL | `8b5a6e4406be2a36be97016032598d13076f4a5ba651e79ada70f34c06e0e4b0` |
| GREEN race JSONL | `088282e668c3c95d776072cafa22f57f717a8b5b555e4428e86a19449aadfbb4` |
| Hint-only patch | `3f5282db546c40d60a218e9678ee16e7c688940ee089d1fb5fbba4c8c7deea5d` |
| Complete main-code patch | `3c9cde6140b28515339cb58fe1cd7b6ac7637094566b8fc73539ab2623546c43` |

## Inventory, preimages and qualification limits

The supplied external `TRACEABILITY.preview.md` check receipt reports exit0 against the final hint checkout; reviewer read its argv/output and did not rerun the checker. Root reports committed inventory still stale/exit1. An external preview or earlier native documentation preview is not a committed-inventory/CI pass, and neither is included in the runtime acceptance claim.

Separate source review records exact old-key compatibility at immutable main and practical, while their whole English blobs differ. This runtime review performed no remote preimage query and grants no whole-file overwrite or later integration authority. A larger owner-controlled candidate needs its own current key/preimage guards and independent qualification with unrelated English edits preserved.

No browser/CSP/axe/global setup, mobile/device/screen-reader behavior, native-Mac rerun, held/future feature test execution, full web suite, whole UX-023 completion, whole-Core/project qualification, actual new-main/larger-practical-candidate acceptance, formal PR approval or product publication is established. The accepted scope is exactly two existing English format-guidance values with unchanged strengthened HTTP tests and the actual normal RED followed by bounded normal/race/vet GREEN recorded here.
