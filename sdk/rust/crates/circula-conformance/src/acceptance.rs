//! CPS-002 serialized trade acceptance traces. Only fixture setup and error
//! projection live here. Authorization, replay and posting run in the SDK.
use super::{ensure, read_json_file, ConformanceError};
use circula_core::{
    AcceptTransferRequest, AcceptanceGuards, AccountState, LedgerConfig, LedgerError, LedgerKernel,
    ProposeTransferRequest, TxStatus,
};
use serde::Deserialize;
use std::collections::BTreeMap;
use std::path::Path;

const SUITE: &str = "acceptance-vectors";

#[derive(Deserialize)]
struct Scenario {
    id: String,
    proposer: String,
    limit: String,
    expires_ms: i64,
    steps: Vec<Step>,
    posted: Vec<String>,
}

#[derive(Deserialize)]
struct Step {
    now_ms: i64,
    actor: String,
    key: String,
    tx: String,
    guard: Option<Guard>,
    expected: String,
}

#[derive(Deserialize, PartialEq, Eq)]
#[serde(rename_all = "kebab-case")]
enum Guard {
    Frozen,
    Suspended,
    InactiveActor,
    InactiveCounterparty,
    PayerBlocked,
    AuditFailure,
}

fn setup(
    case: &Scenario,
    limit: i64,
) -> Result<(LedgerKernel, BTreeMap<&'static str, String>), LedgerError> {
    let mut kernel = LedgerKernel::with_idempotency_ttl(
        LedgerConfig {
            default_credit_limit: 120,
            decimals: 0,
            max_tx_amount: None,
        },
        604_800_000,
    )?;
    for account in ["A", "B", "C"] {
        kernel.create_account(account, false, AccountState::Active)?;
    }
    let mut ids = BTreeMap::new();
    for name in ["T", "U"] {
        let tx = kernel.propose_transfer(ProposeTransferRequest {
            proposer_account_id: case.proposer.clone(),
            payer_account_id: "A".into(),
            payee_account_id: "B".into(),
            amount: 60,
            idempotency_key: name.into(),
            now: 0,
            expires_at: Some(case.expires_ms),
            note: None,
        })?;
        ids.insert(name, tx.id);
    }
    kernel.set_limit_override("A", Some(limit), None)?;
    Ok((kernel, ids))
}

/// Verify the CPS-002 service layer acceptance, rollback and replay traces.
pub fn verify_acceptance_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    let doc = read_json_file(SUITE, &protocols_dir.join("acceptance-vectors.json"))?;
    let cases: Vec<Scenario> = serde_json::from_value(doc["scenarios"].clone())
        .map_err(|e| ConformanceError::new(SUITE, e.to_string()))?;
    let mut total = 0;
    for case in cases {
        let limit = case
            .limit
            .parse()
            .map_err(|_| ConformanceError::new(SUITE, "invalid limit"))?;
        let (mut kernel, ids) = setup(&case, limit)
            .map_err(|e| ConformanceError::new(SUITE, format!("{}: {e}", case.id)))?;
        let mut posted = Vec::new();
        for (index, step) in case.steps.iter().enumerate() {
            let tx_id = ids.get(step.tx.as_str()).unwrap_or(&step.tx);
            let before = kernel.clone();
            let mut staged = None;
            let result = kernel.accept_transfer_guarded(
                AcceptTransferRequest {
                    tx_id: tx_id.clone(),
                    actor_account_id: step.actor.clone(),
                    idempotency_key: step.key.clone(),
                    now: step.now_ms,
                },
                AcceptanceGuards {
                    network_frozen: step.guard == Some(Guard::Frozen),
                    terms_accepted: true,
                    actor_authorized: step.guard != Some(Guard::InactiveActor),
                    trading_enabled: step.guard != Some(Guard::Suspended),
                    counterparty_active: step.guard != Some(Guard::InactiveCounterparty),
                    payer_blocked: step.guard == Some(Guard::PayerBlocked),
                },
                |tx| {
                    staged = Some(tx.clone());
                    if step.guard == Some(Guard::AuditFailure) {
                        return Err(LedgerError::AuditFailed);
                    }
                    Ok(())
                },
            );
            let actual = match result {
                Ok(tx) => {
                    ensure(
                        SUITE,
                        tx.id == *tx_id
                            && tx.status == TxStatus::Completed
                            && tx.accepted_by.as_ref() == Some(&step.actor)
                            && kernel.transaction(tx_id) == Some(&tx),
                        || format!("{} step {index}: incorrect transaction", case.id),
                    )?;
                    if let Some(event) = staged {
                        ensure(
                            SUITE,
                            event == tx && tx.completed_at == Some(step.now_ms),
                            || format!("{} step {index}: audit mismatch", case.id),
                        )?;
                        posted.push(step.tx.clone());
                        "posted"
                    } else {
                        "replayed"
                    }
                }
                Err(LedgerError::NetworkFrozen) => "network-frozen",
                Err(LedgerError::AccountInactive(_)) => "counterparty-not-active",
                Err(LedgerError::TransactionNotFound(_)) => "not-found",
                Err(LedgerError::Forbidden(_)) => "forbidden",
                Err(LedgerError::IdempotencyKeyRequired) => "idempotency-key-required",
                Err(LedgerError::IdempotencyKeyReused) => "idempotency-key-reused",
                Err(
                    LedgerError::InvalidState(_)
                    | LedgerError::TradingSuspended
                    | LedgerError::ProposalExpired,
                ) => "invalid-transaction-state",
                Err(LedgerError::InsufficientCredit { .. }) => "insufficient-available-credit",
                Err(LedgerError::AuditFailed) => "rolled-back",
                Err(LedgerError::Validation(_)) => "validation-failed",
                Err(e) => {
                    return Err(ConformanceError::new(
                        SUITE,
                        format!("{} step {index}: {e}", case.id),
                    ))
                }
            };
            ensure(SUITE, actual == step.expected, || {
                format!(
                    "{} step {index}: got {actual}, want {}",
                    case.id, step.expected
                )
            })?;
            ensure(
                SUITE,
                (actual == "posted" || before == kernel)
                    && kernel.ledger_seq() == posted.len() as u64
                    && kernel.entries().len() == 2 * posted.len()
                    && kernel.credit_checks().len() == posted.len()
                    && kernel.account("A").map(|a| a.balance) == Some(-60 * posted.len() as i64)
                    && kernel.account("B").map(|a| a.balance) == Some(60 * posted.len() as i64)
                    && kernel.verify_ledger().ok,
                || {
                    format!(
                        "{} step {index}: ledger or replay invariant violation",
                        case.id
                    )
                },
            )?;
            total += 1;
        }
        ensure(SUITE, posted == case.posted, || {
            format!("{}: posting order mismatch", case.id)
        })?;
    }
    ensure(SUITE, total == 34, || {
        format!("expected 34 acceptance steps, got {total}")
    })?;
    Ok(total)
}
