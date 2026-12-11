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
package econ
