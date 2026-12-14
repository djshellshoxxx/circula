# CPS-005–010 — Circulation, adaptive incentives, rewards, sponsorship, trust and abuse
Version 0.1-draft; computational recovery only. No activation. PR #163 proposals remain subject to adoption.

## Adaptive controller (CPS-006)
Inputs: versioned policy, prior category state, closed-window snapshot. Output: candidate changes, next state and canonical input hash. No mutation of prior state. For direction d in {-1,+1}, error e=d*(target-observed). Smooth with EWMA: truncate toward zero ((alphaNum*e+(alphaDen-alphaNum)*previous)/alphaDen); first observation uses e. Compute delta=truncate(gainBP*smoothed/10000), clamp to +/-truncate(weightBP*stepCapBP/10000). Hold within deadband, during warmup or absent/thin observations; guardrail or pause blocks positive delta. Clamp resulting weight to category bounds. Missing/thin data leaves memory unchanged. Candidate defaults: alpha 2/15, deadband 200 bp, step cap 500 bp, seven windows, cohort 20. Not approved production values. InputHash canonical framing and validation must be fully recovered before cross-language claims.
Worked source test: warmup overridden to 1, prior 10000, target 7000, observed 4000, gain 2000, cohort 50 -> delta 500, next 10500.

## Reward arithmetic (CPS-007)
Base B nonnegative int64; factors W,P,Q each 0..50000 bp. U=floor(B*W*P*Q/10000^3) using exact wide arithmetic. If U exceeds int64 return overflow before applying caps. R=min(U,max(0,memberRemaining),max(0,categoryRemaining),max(0,budgetRemaining)). Binding reason is first strictly reducing cap in member/category/budget order, updated if later cap is smaller. Zero uncapped reward has no binding. No balance writes. See reward-vectors.json.
Budget model: nonnegative committed and spent, sum <= limit. Reserve positive amount within remaining; settle moves committed to spent; release reduces committed. In-memory only, not concurrent or durable. Production rewards require atomic posting, budget and audit, idempotency, crash recovery and authorization.

## CPS-005,008,009,010 recovery queue
Circulation metrics, Sponsorship Credit, Economic Trust Score and expanded abuse eligibility require source/owner-decision reconciliation. Do not invent formulas, claim completion or enable incentives. Existing SEC-026 activity signals are distinct from reward eligibility. Simulator rolling pair window is experimental; thresholds are not production defaults. Establish genuine activity metrics, uniqueness, diminishing returns, sponsorship funding and debt constraints, privacy and anti-collusion before adoption.

Sources: internal/econ/controller.go, reward.go, budget.go, controller_test.go, reward_test.go; docs/TODO.md; PRs #163 and #165. No new economic design disclosed here.
