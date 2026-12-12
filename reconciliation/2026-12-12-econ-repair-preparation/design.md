# Isolated economic-core repair proposal

Prepared against commit `29a2a2714bf426e642245fa445b905baaa4a36a9`, tree `82455a3e102d3271d7f1c85d8594437aaa5a4fe6`. The detached checkout is a full `--no-hardlinks --no-checkout` local clone, with an ordinary real `.git` directory and no object alternates. The original source checkout and its unrelated dirty files were not edited.

Only the proposed `internal/econ/controller.go` and new `internal/econ/input_identity_regression_test.go` differ from baseline. `frozen/red` retains the original controller; `frozen/green` contains the proposed controller. Both frozen directories contain exactly the same regression-test postimage. The working checkout remains RED: original controller and only the new test untracked.

## Source changes

InputHash changes its domain from `econ.input.v2` to `econ.input.v3` and writes the category count as the same canonical big-endian int64 word used for other sequence counts, immediately before the category sequence. This frames the category sequence before the following breached-name sequence. Every run hash intentionally changes domain; no persisted-run compatibility, activation, migration or integration is asserted.

A private `maxControllerWindows = 2147483647` names the existing Windows saturation ceiling. Policy validation refuses MinWindows above that ceiling, and the existing saturation comparison uses the same constant. The ceiling fits both supported int widths. Default tuning, weight/cap/funding/target policy, state acceptance and calculation behavior remain unchanged for supported tuning.

## Regression design

`TestInputHashCategoryBoundaryRegression` builds the independent review's exact accepted one-category versus two-category fixture. It calls Validate, NewState and Step successfully for each, and checks the expected one/two missing-observation changes before requiring different hashes. On the original serializer both runs should report `5a524bf4d9bb7b7dcedc6702d6187b21a6086e2f95606f6863ba99e36d9a6c4e`; this is a predicted native failure backed by the separately reviewed Python model, not a claimed native result.

`TestWarmupUpperBoundRegression` is guarded by `strconv.IntSize < 64`, because 2147483648 is not representable by a 32-bit int. A variable int64-to-int conversion keeps the source compilable on both widths. On 64-bit, it requires ErrPolicy from Validate, NewState and Step for MinWindows=2147483648; a previously valid state is placed exactly at the existing counter ceiling so the baseline Step's permanent warmup is visible in the failure. On baseline these three calls are predicted to accept; on GREEN they must all refuse.

`TestWarmupMaximumSupportedBoundary` accepts MinWindows=2147483647, starts at 2147483646 and checks two successful moves: reaching the ceiling ends warmup and the next window remains saturated without freezing. It is representable on 32-bit and 64-bit. `TestInputHashMapOrderAndReplayControls` verifies identical candidates for reordered state/observation/breached maps and an identical retry, including preservation of the prior state.

Root's RED selection should require exactly the two named regression failures on 64-bit: `^(TestInputHashCategoryBoundaryRegression|TestWarmupUpperBoundRegression)$`. Following independent source/prelaunch review, root owns any formatting, exact package compilation, native RED/GREEN qualification and normal/race checks for the full `./internal/econ` and `./internal/econ/sim` packages. All newly written Go remains text-only and has not been compiled or formatted by this writer.

## Boundaries

Read CONTRIBUTING, full conventions, the applicable 2026-12-11 HANDOFF and TODO incentive entries, and scanned DECISIONS for relevant economic/incentive policy entries; no additional decision was found. The source package remains pure and unwired. No public/source reference, commit, PR, CI, workflow, module activation, core import or init path was created. PR #163 adoption, funding/caps/targets/weights decisions and integration stay with their existing owners. Stdlib only. No Go, gofmt, compiler, application or native test was executed by this writer.
