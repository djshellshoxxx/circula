// Package econ holds the pure arithmetic of the proposed adaptive incentive
// engine (draft specifications ECO, RWD and SIM, docs/specs/expanded in
// PR #163): a bounded weight controller, reward calculation with caps, and an
// in-memory budget model.
//
// Status: proposed and NOT wired. Nothing here reads or writes a database, the
// ledger, the clock or the network, and no service, API or page calls it.
// Production use needs the owner decisions listed in docs/specs/expanded
// (funding, caps, targets) and a feature gate that is off by default.
//
// Rules this package keeps:
//   - integer arithmetic only; intermediate products use arbitrary precision
//     and results that do not fit int64 are refused with ErrOverflow;
//   - rounding is toward zero, so every fraction favours the budget;
//   - the same inputs always give the same output (replay safe);
//   - weights stay inside governance bounds and move by at most a capped
//     relative step per closed window;
//   - missing or thin data freezes a weight; a guardrail breach or pause can
//     only hold or lower it.
//
// Activity weighting (activity.go, draft, NOT wired): a pure scorer for member
// activity. The owner approved the relative direction on 2026-12-16 only:
// listings weigh less than purchases and sales, which weigh the same; new
// counterparties and new items add bonuses (items only from purchases and
// sales); repeats with one counterparty show diminishing returns; listing points
// are capped per window by MaxListingsCounted. No numeric parameter has been
// approved, so ActivityPolicy has no defaults and Validate checks only the
// ordinal rules and bounds. Score can return ErrOverflow, but under Validate
// bounds that needs more events than any slice can hold (see
// TestOverflowUnreachableWithinValidateBounds), so the check is defence in depth.
// Activation needs owner-supplied values, sybil and wash-trade resistance (the
// scorer does not defend against fake counterparties), a feature gate that is
// off by default, and a decision on whether the score feeds rewards. See
// docs/dev/econ-activity-weighting.md.
package econ
