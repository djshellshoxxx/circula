use circula_core::dispute::{
    plan_decision, Decision, DecisionError, Participation, Reviewer, Role,
};
use circula_core::DisputeStatus;
use serde::Deserialize;
use serde_json::{json, Value};

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Input {
    command: String,
    roles: Vec<Role>,
    #[serde(default)]
    inactive: bool,
    #[serde(default)]
    mfa_missing: bool,
    recovery_age_ms: Option<i64>,
    #[serde(default)]
    conflicts: Vec<Participation>,
    #[serde(default)]
    resetter_conflicts: Vec<Participation>,
    rationale: Option<String>,
    #[serde(default)]
    response_due_ms: i64,
    #[serde(default)]
    responded: bool,
    waive_reason: Option<String>,
    #[serde(default)]
    network_inactive: bool,
    #[serde(default)]
    competing_dispute: bool,
    outcome: String,
    amount: String,
    remaining: String,
}

fn evaluate(input: Input) -> Result<Value, DecisionError> {
    let reviewer = Reviewer {
        roles: &input.roles,
        active: !input.inactive,
        mfa_satisfied: !input.mfa_missing,
        recovery_age_ms: input.recovery_age_ms,
        participation: &input.conflicts,
        resetter_participation: &input.resetter_conflicts,
    };
    let outcome = Value::String(input.outcome);
    let decision = match input.command.as_str() {
        "resolve" => Decision::Resolve {
            status: DisputeStatus::UnderReview,
            responded: input.responded,
            response_due_ms: input.response_due_ms,
            waive_reason: input.waive_reason.as_deref(),
            outcome: serde_json::from_value(outcome)
                .map_err(|_| DecisionError::ValidationFailed)?,
        },
        "rereview" => Decision::ReReview {
            requested: true,
            network_active: !input.network_inactive,
            competing_dispute: input.competing_dispute,
            outcome: serde_json::from_value(outcome)
                .map_err(|_| DecisionError::ValidationFailed)?,
        },
        other => panic!("unexpected decision {other}"),
    };
    let plan = plan_decision(
        &reviewer,
        decision,
        input.rationale.as_deref().unwrap_or("ok"),
        input.remaining.parse().unwrap(),
        input.amount.parse().unwrap(),
    )?;
    if let Some(reason) = plan.waiver_used {
        assert_eq!(Some(reason), input.waive_reason.as_deref().map(str::trim));
    }
    Ok(
        json!({"result":"allowed","reversal":plan.reversal.to_string(),"waived":plan.waiver_used.is_some()}),
    )
}

#[test]
fn cps012_decision_guards() {
    let suite: Value = serde_json::from_str(include_str!(
        "../../../../../docs/protocols/dispute-vectors.json"
    ))
    .unwrap();
    assert_eq!(suite["protocol"], "CPS-012");
    let cases = suite["vectors"].as_array().unwrap();
    assert_eq!(cases.len(), 46);
    for case in cases {
        let actual = evaluate(serde_json::from_value(case["input"].clone()).unwrap())
            .unwrap_or_else(|e| json!({"result":e.code()}));
        assert_eq!(actual, case["expected"], "{}", case["id"]);
    }
}

#[test]
fn closed_cases_and_unrequested_reviews_cannot_be_decided() {
    let reviewer = Reviewer {
        roles: &[Role::Reviewer],
        active: true,
        mfa_satisfied: true,
        recovery_age_ms: None,
        participation: &[],
        resetter_participation: &[],
    };
    let decisions = [
        Decision::Resolve {
            status: DisputeStatus::PostingPending,
            responded: true,
            response_due_ms: 0,
            waive_reason: None,
            outcome: circula_core::DisputeOutcome::Dismissed,
        },
        Decision::ReReview {
            requested: false,
            network_active: true,
            competing_dispute: false,
            outcome: circula_core::dispute::ReReviewOutcome::Confirmed,
        },
    ];
    for decision in decisions {
        assert!(matches!(
            plan_decision(&reviewer, decision, "decision", 60, 0),
            Err(DecisionError::InvalidState)
        ));
    }
}
