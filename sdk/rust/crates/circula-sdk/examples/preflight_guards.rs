//! Offline protocol preflight guards across `protocol` and `econ`:
//! capacity (CPS-004), dual-control routing (CPS-011), dispute decisions (CPS-012),
//! export admission (CPS-014), network access (CPS-015), and SEC-026 signals (CPS-010).
//!
//! Run from `sdk/rust`: `cargo run --locked -p circula-sdk --example preflight_guards`.
//! Every check uses synthetic non-PII facts and demonstrates both allow and fail-closed paths.

use circula_sdk::econ::signal::{
    preflight as signal_preflight, Event as SignalEvent, Party, Rule as SignalRule, Trigger,
};
use circula_sdk::protocol::capacity::{check_capacity, effective_limit, CapacityError};
use circula_sdk::protocol::dispute::{
    plan_decision, Decision, DecisionError, Participation, Reviewer, Role,
};
use circula_sdk::protocol::dual_control::{
    independent_decider, Command, DualControl, Grant, Route,
};
use circula_sdk::protocol::export::{
    Authority, ExportError, ExportScope, Identity, Principal, Projection,
};
use circula_sdk::protocol::network_access::{
    preflight as network_preflight, Binding, Refusal, Scope,
};
use circula_sdk::protocol::state::{DisputeOutcome, DisputeStatus, MemberStatus};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    // 1. CPS-004: effective credit limit expiry and LED-5 capacity check.
    let active_limit = effective_limit(10_000, Some(25_000), Some(2_000), 1_000);
    assert_eq!(active_limit, 25_000);
    check_capacity(-5_000, active_limit, 15_000, false)?;

    // At expiry equality (now == expiry), limit falls back to the network default.
    let expired_limit = effective_limit(10_000, Some(25_000), Some(2_000), 2_000);
    assert_eq!(expired_limit, 10_000);
    assert_eq!(
        check_capacity(-5_000, expired_limit, 15_000, false),
        Err(CapacityError::InsufficientCredit { available: 5_000 })
    );
    println!(
        "capacity preflight: before_expiry={} (allow), at_expiry={} (rejected: insufficient credit)",
        active_limit, expired_limit
    );

    // 2. CPS-011: dual-control adjustment routing and approver independence.
    let dc = DualControl {
        threshold: 5_000,
        active_admins: 2,
    };
    assert_eq!(dc.route(Command::Direct, 4_000, &[])?, Route::Pass);
    assert_eq!(dc.route(Command::Request, 6_000, &[])?, Route::Pending);
    assert_eq!(
        dc.route(Command::Direct, 6_000, &[])?,
        Route::ApprovalRequired
    );

    let grant_chain = [Grant {
        member: "admin-2",
        granted_by: None,
        age_ms: 90_000_000,
    }];
    assert!(independent_decider(
        "admin-2",
        "admin-1",
        "member-a",
        86_400_000,
        &grant_chain
    ));
    assert!(!independent_decider(
        "admin-1",
        "admin-1",
        "member-a",
        86_400_000,
        &grant_chain
    ));
    println!("dual-control preflight: below_threshold=pass, above_threshold=pending/approval-required, independent_decider=ok");

    // 3. CPS-012: dispute decision guard (independence + outcome/amount validation).
    let independent_reviewer = Reviewer {
        roles: &[Role::Reviewer],
        active: true,
        mfa_satisfied: true,
        recovery_age_ms: None,
        participation: &[],
        resetter_participation: &[],
    };
    let decision_plan = plan_decision(
        &independent_reviewer,
        Decision::Resolve {
            status: DisputeStatus::UnderReview,
            responded: true,
            response_due_ms: 0,
            waive_reason: None,
            outcome: DisputeOutcome::Upheld,
        },
        "Verified supporting trade record.",
        1_500,
        0,
    )?;
    assert_eq!(decision_plan.reversal, 1_500);
    assert_eq!(decision_plan.waiver_used, None);

    let conflicted_reviewer = Reviewer {
        participation: &[Participation::Party],
        ..independent_reviewer
    };
    assert_eq!(
        plan_decision(
            &conflicted_reviewer,
            Decision::Resolve {
                status: DisputeStatus::UnderReview,
                responded: true,
                response_due_ms: 0,
                waive_reason: None,
                outcome: DisputeOutcome::Upheld,
            },
            "Verified supporting trade record.",
            1_500,
            0,
        )
        .err(),
        Some(DecisionError::Forbidden)
    );
    println!(
        "dispute preflight: independent reversal={} (allow), conflicted party=forbidden",
        decision_plan.reversal
    );

    // 4. CPS-014: two-phase export admission and snapshot reauthorization.
    let admin_authority = Authority {
        identity: Identity {
            network_id: "net-1",
            actor_id: "actor-admin-1",
            member_id: Some("admin-1"),
        },
        actor: Principal::Member(MemberStatus::Active),
        read: true,
        network_visible: true,
        admin: true,
        mfa_missing: false,
        erased: false,
        report_conflict: false,
    };
    let admission = ExportScope::Full.admit(&admin_authority, 5, 1)?;
    let snapshot = admission.authorize_snapshot(&admin_authority)?;
    assert_eq!(snapshot.projection(), Projection::ExcludeViewerSignals);
    assert!(snapshot.includes_signal("net-1", "member-a", Some("member-b")));
    assert!(!snapshot.includes_signal("net-1", "admin-1", Some("member-b")));

    let conflicted_admin = Authority {
        report_conflict: true,
        ..admin_authority
    };
    assert_eq!(
        ExportScope::Audit.admit(&conflicted_admin, 5, 0).err(),
        Some(ExportError::Forbidden)
    );
    println!(
        "export preflight: full_projection={:?}, viewer_signal_excluded=true, report_conflict=forbidden",
        snapshot.projection()
    );

    // 5. CPS-015: network access preflight (SEC-008 password reset, scope, binding).
    network_preflight(
        &[Scope::Read, Scope::Write],
        false,
        Binding::Only("net-1"),
        "net-1",
        Scope::Write,
        |net| net == "net-1",
    )?;
    assert_eq!(
        network_preflight(
            &[Scope::Read, Scope::Write],
            true,
            Binding::Only("net-1"),
            "net-1",
            Scope::Write,
            |_| true,
        ),
        Err(Refusal::PasswordChangeRequired)
    );
    assert_eq!(
        network_preflight(
            &[Scope::Read],
            false,
            Binding::Only("net-2"),
            "net-1",
            Scope::Read,
            |_| true,
        ),
        Err(Refusal::NotFound)
    );
    println!("network-access preflight: bound write=allow, reset_required=refused, cross_network=not-found");

    // 6. CPS-010 / SEC-026: reciprocal trade activity signal preflight and deduplication.
    let rule = SignalRule {
        enabled: true,
        threshold: 2,
        window_ms: 86_400_000,
    };
    let history = [
        SignalEvent {
            network: "net-1",
            trade: true,
            creator: "member-a",
            payer: "acct-1",
            payee: "acct-2",
            completed: true,
            age_ms: 10_000,
        },
        SignalEvent {
            network: "net-1",
            trade: true,
            creator: "member-a",
            payer: "acct-1",
            payee: "acct-2",
            completed: true,
            age_ms: 5_000,
        },
        SignalEvent {
            network: "net-1",
            trade: true,
            creator: "member-b",
            payer: "acct-2",
            payee: "acct-1",
            completed: true,
            age_ms: 1_000,
        },
    ];
    let trigger = Trigger::Completion(
        Party {
            member: "member-a",
            account: "acct-1",
        },
        Party {
            member: "member-b",
            account: "acct-2",
        },
    );
    let eval = signal_preflight("net-1", 1_700_000_000_000, rule, trigger, &history, &[])?;
    assert_eq!(eval.observed, 3);
    assert!(eval.candidate);

    let dedup = signal_preflight(
        "net-1",
        1_700_000_000_000,
        rule,
        trigger,
        &history,
        &[eval.key],
    )?;
    assert!(!dedup.candidate);
    println!(
        "signal preflight: observed={} candidate={} deduplicated_candidate={}",
        eval.observed, eval.candidate, dedup.candidate
    );

    println!("preflight guards ok");
    Ok(())
}
