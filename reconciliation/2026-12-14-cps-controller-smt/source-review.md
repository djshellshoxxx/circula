# Independent Standards and Spec source review

Review target: repository commit `9822317baf89ea08f2c1d6e3ed1f4a5d1a43d1a8`, supplied export `source/docs/protocols/controller-invariants.smt2` (the task's new controller SMT artifact). Scope: static source and mathematical inspection of the five supplied exports. No solver, Go execution, fault reproduction, owner contact, PR/ref change, or source mutation was performed. This review writes only this qualification record.

Disposition: no blocking discrepancy found in the represented **successful, single-category transition slice**. The 12 UNSAT and 4 SAT expectations are mathematically consistent with the text. They are expectations established here by manual reasoning, not observed solver results. The mapping to Go is a manual abstraction argument; this is neither compiled-Go equivalence nor formal approval of controller policy or activation.

## Standards findings

1. **Source anchors match the supplied bytes.** Read-only `git hash-object` of the controller, arithmetic helper, math JSON, and decisions JSON produced respectively `71e5c6640a94c1d88ad536ce3935429320ba2e51`, `bba67ca416d59693d0d5795cfbe0375ca6fe613f`, `34975284c7e8caaa05528e807351b4d7875d2e00`, and `7e40343d6739d0aba9a8a88f838ac933d73c02ec`, matching SMT header lines 3–6. The supplied SMT blob is `df9b420994d61471e06b02b7889f59445a643ec8`. The baseline string agrees with both JSON exports. This verifies export/header consistency; repository ancestry and commit membership rely on the parent's provenance qualification.
2. **Static SMT structure is suitable for QF_LIA.** Integer/Boolean declarations, linear addition/negation/comparison, `ite`, and nonrecursive definitions introduce no multiplication of symbolic integers, quantified formulas, or integer division. Chained comparisons and Boolean equality in check 12 have the intended SMT-LIB meanings. Each query is isolated by push/pop; there are exactly twelve negated safety/property queries followed by four positive witness queries. No parser or solver conformance result is claimed.
3. **Header limits are appropriate but need the accompanying interpretation.** Header lines 1, 7–8 distinguish successful arithmetic, policy approval, activation, multi-category, and hash limitations. It does not encode EWMA/truncation or derive the cap. Those omissions are intentional abstraction boundaries, not proved arithmetic behavior. In particular, the manual argument below is necessary to justify exclusion of the minimum signed smoothed value.
4. **Witness checks have bounded meaning.** Checks 13–15 assert consequences of hypothetical omitted stages; they do not replace the actual transition definition with a complete alternate implementation. Check 16 refutes an overbroad suppression property. SAT supports sensitivity/nonvacuity of these abstract queries, not mutation-test execution, reachability over histories, or a concrete defect in the supplied controller.

## Spec findings

### Manual abstraction soundness

The natural mapping is `lo/hi/w` to validated governance bounds/current weight, `raw` to the successfully calculated gain-times-smoothed quotient, `cap` to the relative step quotient, `smooth` to the successful smoothing result, `old-error/has-prev/windows` to prior category memory, `warm/dead` to tuning, `seen/cohort-ok` to observation eligibility, and `suppressed` to pause OR any configured breached signal. An unconstrained Boolean can represent this last disjunction because pause alone can realize either value.

`Policy.Validate` and `Step` (`controller.go:76,201,224`) imply `1 <= lo <= w <= hi <= 50000`, nonnegative windows, positive warmup, and deadband in `[0,1000000]`. `StepCapBP` lies in `[0,10000]`; with positive weight, its successful truncated quotient is in `[0,w]`. Thus the SMT's independent `cap` is a relaxation of the concrete quotient. `raw` has the full signed-int64 range, covering every successful `mulDivTrunc` result (`arith.go:17`). The validated minimum-lower-bound/nonzero-step condition and gain/direction/error correlations are omitted; omission enlarges the abstract domain.

`raw`, `cap`, and `smooth` are deliberately independent. A source execution supplies correlated values, but every such successful value triple fits this larger domain. Consequently a universal safety result on this abstraction transfers through the manual mapping; an abstract SAT assignment alone need not be source-realizable. No gain sign, gain rounding accuracy, exact cap formula, or EWMA accuracy theorem is established by these queries.

**Excluding smoothed MinInt64 is justified even for arbitrary accepted prior error.** When `HasPrev` is false, `smooth=e`, with validated direction ±1 and target/observation each in `[0,1000000]`, hence `|e| <= 1000000`. When it is true, successful helper calls produce checked int64 `sum`, then `smooth=sum/den` with truncation toward zero and `1 <= alpha <= den <= 1000` (`controller.go:237–252`). If `den >= 2`, an int64 numerator divided by den cannot produce MinInt64. If `den=1`, validation forces `alpha=1`, so the old coefficient is zero and `sum=e`. This also cannot produce MinInt64. The bound at SMT line 28 therefore covers every successful smoothing result and makes mathematical `abs` agree with `abs64` on represented smoothed values. The prior error itself correctly retains the full int64 range. This is a manual lemma, not an SMT check of EWMA or helper overflow handling.

After clipping, `|delta| <= cap <= w`, and `w <= 50000`, so the modeled ready-path target lies in `[0,100000]`; its addition cannot overflow int64. Failed EWMA/raw arithmetic paths are outside the slice, as advertised. For missing, small-cohort, or warmup cases, symbolic raw/cap can be chosen arbitrarily within their domain because movement is unobserved and next weight is explicitly frozen.

### Transition correspondence

| Area | Static correspondence and limit |
| --- | --- |
| Missing/small cohort | `eligible=seen AND cohort-ok`; SMT lines 33–36 and 42 preserve all modeled memory and weight when false. Go leaves `cs` unchanged and selects missing before small cohort. |
| Eligible memory | Error is set to smooth and previous-present to true even during warmup, matching `controller.go:253`. SMT does not model the `Change.SmoothBP` output field separately. |
| Window counter | Ceiling is exactly `int(^uint32(0)>>1)=2147483647`, matching SMT line 33. It increments below that ceiling and otherwise retains its old value. Valid prior values above the ceiling are retained, not clamped. The model's int64 maxima include all accepted 64-bit Go int values and conservatively overapproximate 32-bit int values. |
| Warmup | Readiness uses the updated counter. A newly reached threshold can move immediately; otherwise weight freezes while eligible memory updates. |
| Deadband | Strict `abs(smooth) < dead` matches Go; equality is outside the deadband. Deadband precedes suppression. |
| Suppression | A positive clipped delta is zeroed on pause/breach; a negative delta may continue. The SMT's `not held` guard is equivalent to Go first setting delta to zero in the held case. |
| Bounds | Final clip uses governance bounds, which contain current weight; clipping cannot enlarge the proposed movement magnitude. |
| Reasons | Ordering is missing, small cohort, warmup, then ready-path bounded override, held, blocked, zero-actual fallback to held, otherwise moved. This matches Go and the decisions JSON. No bound can override held/blocked in a valid state because those paths have target=current weight, already in bounds. |

The JSON math stages agree with the represented movement/bounds sequencing. Smoothing JSON describes the EWMA branch; the decisions JSON separately selects fresh error when no prior value exists. The SMT abstracts both rather than proving either expression.

### Expected twelve UNSAT results: manual rationale

| Check | Why its asserted counterexample is impossible in the abstraction |
| --- | --- |
| 01 | Inactive next is in-range current weight; active next is clipped into bounds. |
| 02 | Delta magnitude is at most cap; projection into an interval containing current weight cannot increase distance from current weight. |
| 03 | Under suppression an active positive clipped delta is zeroed (or already held); a nonpositive delta plus final bounds cannot yield an increase. Inactive weight freezes. |
| 04 | Held sets delta to zero; current weight already satisfies bounds. |
| 05 | All four outputs explicitly retain old values when ineligible. |
| 06 | Next is explicitly current weight when not ready. |
| 07 | Eligibility explicitly sets prior-present true and error to smooth. |
| 08 | Counter either increments once below 2147483647 or is retained; neither branch exceeds its declared int64 input bound. Ineligibility also retains it. |
| 09 | Zero cap forces clipped delta to zero. |
| 10 | Reason 6 is selected only after excluding zero actual movement. |
| 11 | Reason 4 implies ready and blocked; delta is zero and current weight is in bounds. |
| 12 | Reason 5 is precisely the ready-path `next != target` branch; all other reasons differ from 5. |

Several properties are direct consequences of the definitions. They check the abstraction's internal consistency and the manually reviewed mapping, rather than independently verifying its extraction from Go. In particular, checks 10–12 do not alone prove the full reason-selection equivalence.

### Manual witnesses and nonvacuity

The following shared assignment is satisfiable by direct substitution: `lo=1000, hi=20000, w=10000, cap=500, smooth=1000, raw=1000, old-error=0, dead=200, windows=0, warm=1, seen=true, cohort-ok=true, has-prev=false`. It has `windows2=1`, eligible and ready true, held false. Set suppression as shown:

| Check | Overrides | Hand-calculated witness |
| --- | --- | --- |
| 13 | `suppressed=true` | Actual base transition holds at 10000; hypothetical omission yields `clip(10000+500)=10500`, an increase of 500. |
| 14 | `suppressed=false` | Base move is 500; hypothetical uncapped raw move is 1000, exceeding cap 500. |
| 15 | `suppressed=false, hi=10000` | Target is 10500, outside bounds; base next is 10000 with reason bounded. |
| 16 | `suppressed=true, smooth=-1000, raw=-1000` | Clipped delta is -500 and next is 9500: suppression allows a decrease. |

These assignments can also be instantiated by valid successful one-category Go inputs, without executing them: step cap 500, deadband 200, alpha 2/15, warmup 1, cohort floor 20, gain 10000, direction +1, prior weight/windows/presence as above, observation cohort 20, target 1000 and observed 0 for positive witnesses (target 0 and observed 1000 for negative witness). Use a nonempty ID, equal policy versions, a nonempty window string, and pause equal to suppression. The lower bound 1000 exceeds the nonzero-step minimum 20. All arithmetic is small and exact. This concretization establishes that the four examples are not merely artifacts of independent symbolic raw and cap.

Other antecedents are also feasible by direct substitution into the shared assignment: missing (`seen=false`), small cohort (`cohort-ok=false` with seen true), eligible warmup (`warm=2`), held (`smooth=raw=0`), moved (suppression false), and guardrail (suppression true). Zero cap is feasible with step tuning 0; a nonzero smooth/raw with zero cap holds. Counter examples at `windows=2147483646` and `2147483647` demonstrate increment-to-ceiling and retain-at-ceiling; on 64-bit Go an accepted `windows=2147483648` also retains. `smooth=dead=200` is feasible and lies outside the deadband. These are manual feasibility examples, not additional solver queries.

## Qualification limits

This record supports source/model correspondence for the stated local safety slice, conditional on reviewed manual lemmas and provenance. It does not prove exact EWMA or movement arithmetic, all error returns, compiled implementation behavior, hash/canonicalization correctness, category-map/global atomic behavior, multi-window reachability/liveness/convergence/oscillation, architecture equivalence, or policy activation/governance approval. The supplied header expressly excludes activation and multi-category/hash proof. Observed solver output, if collected by the parent in a separately authorized task, should be reported separately from this static review.
