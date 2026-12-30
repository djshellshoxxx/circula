// Package econapp bridges Circula's SQLite application state to internal/econ's
// pure economic engine modules (composite standing, probation and credit
// policy, Economic Trust Score, circulation diagnostics, debt-only Sponsorship
// Credit, budget-backed promotional grants, participation metrics, and ABU-001
// artificial-activity screening).
//
// Invariants enforced by this package:
//   - Optional mechanisms (sponsorship, probation, guarantees) ship disabled by
//     default in econ_policy_configs and require explicit, attributable,
//     hash-chain-audited governance updates before activation.
//   - Sponsorship Credit donations are strictly atomic (BEGIN IMMEDIATE),
//     double-entry, and debt-only (recipient_balance_after <= 0; zero credit
//     creation).
//   - Promotional grants are strictly funded from econ_policy_configs'
//     promo_budget_minor via econ.Budget conservation checks.
//   - Every posting writes balanced entries, posting_credit_checks witnesses,
//     transaction_status_events, networks.ledger_seq updates, and hash-chained
//     audit_events/audit_heads rows so service.VerifyLedger and
//     integrity.CheckLedger pass with zero findings.
//   - Evaluation outputs are deterministic (independent of SQLite row order),
//     preserve PrivacyModeUsed parity, keep coarse member-safe explanations
//     separate from reviewer abuse codes, and never persist or export raw
//     social graphs.
package econapp
