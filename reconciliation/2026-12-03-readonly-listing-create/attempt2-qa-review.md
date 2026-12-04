# Independent compile-environment retry QA review

2026-12-04 UTC. Task `CORE-readonly-listing-create-20261203`, claim `25bf24aaef549863d00a43e7d873da1a3d8996d9`. **Approved driver delta for one bounded serial retry, conditional on root regenerating the attempt-2 package manifest/final snapshot to bind these actual bytes before invocation. No source/parser/guard blocker found.** No Go, build, tests, controls, composer, browser or remote execution was performed by this review; no source or QA file was changed.

## Exact delta and preserved inputs

Independently recomputed `attempt2-qa/native-check.py` SHA-256 as `22019898cba11f5220d6d35e3a623c8b81f7ea6d9d88fa33c8d0ebc70d40dbb4`, compared its entire textual diff to the original approved driver, and independently compared function ASTs. Only `compile` differs among all 21 functions. The sole change adds three explicit values to `compile_env`:

| Compiler subprocess setting | Original inherited driver value | Attempt 2 |
|---|---|---|
| `GOMAXPROCS` | `2` | `1` |
| `GOMEMLIMIT` | `768MiB` | `384MiB` |
| `GOGC` | Ambient/default | `50` |

The settings apply through the existing per-command environment override to each normal/race compile subprocess. They do not mutate `self.env`: focused runtime settings remain `GOMAXPROCS=2`, `GOMEMLIMIT=768MiB`, with original GOGC inheritance. Git selectors and all compile arguments, complete web-package scope, race mode, exact compiler/package/native CGO/VCS build-info checks, postcompile source snapshots and the 900-second compile deadline are unchanged.

All twelve other files in the copied 13-file attempt-2 QA directory were byte-identical to original QA at inspection, including composer, all five patches, source manifest/proof, frozen source review and original QA report. The source manifest remains SHA-256 `7d7489577e326a5d671036e5deed8488d0e9e680693e3444e3b5e380894e8c10`. It retains exact prior31 `7c898c4131deb486b6374ac14bb32b41dfdae8fc`, RED `b891ea4fed375f87c08261724b6ae14932540b80`, GREEN `157e3aa490f6139feca354d86cbb48b8203d4454`, and new frozen test SHA-256 `1501f4e4748501dde713f637ea42700f16922b6560015108e7499f2663d0c0b0`.

The exact two-top-level anchored selection, 20 named records, seven failed RED records and four single safe assertions are unchanged. All exact framing/count/outcome/diagnostic rejection logic, semantic RED-before-GREEN gate, complete-source/real-Git/frozen-source/QA snapshots, private raw-capture handling, process-group cleanup, overall deadline and public artifact constraints are unchanged. Original source review and QA contract approval remain applicable to those unchanged inputs.

Independently inspected `attempt2-checkout`: actual HEAD is `15733e653554c9d189a1055d4699c44a05ab1b01`, HEAD tree is `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`, and read-only porcelain status is empty. No retry outcome is asserted.

## Packaging condition and evidentiary limit

At inspection, the copied `attempt2-qa/qa-manifest.json` still listed the original driver as 31798 bytes / SHA-256 `2f0837d84d2ce830dbf0e16f07bb9b3b56ba783e7889d2b5d1a7e07e5efe1b9d`. This copied historical binding must be replaced by a fresh attempt-2 package manifest and final snapshot, including the changed driver and this approval, before launching. Preserve original QA, source manifest, patches and first-attempt evidence; the new package record should distinguish historical original reports from this retry approval. A final root comparison can close this packaging condition without further source/parser review if only these expected packaging artifacts change.

The first attempt's compiler was killed before any test; memory pressure is plausible from the postfailure available-memory/no-swap sample, but no OOM counter or peak-use evidence proves the cause. The changed environment is a specific plausible mitigation, not evidence that capacity is sufficient. Go memory-budget settings are not a hard total RSS guarantee. If the retry fails, retain its separate evidence and reassess rather than relaxing assertions, gates or provenance. Any later source, test, parser or additional driver change requires separate review.
