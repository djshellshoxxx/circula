// SPDX-License-Identifier: AGPL-3.0-only

use circula_client::{
    ChallengeDecision, ChallengeKind, ChallengeOutcome, ChallengeStatus, CirculaClient,
    ClientError, CreateTransactionRequest, CreditLimitRequest, DisputeCategory, FileReportRequest,
    Http1Transport, IdempotencyKey, MinorWireAmount, OpenChallengeRequest, OpenDisputeRequest,
    PolicyPatch, ReReviewDecision, ReReviewOutcome, ReReviewStatus, ReportCategory, ReportStatus,
    ReportTarget, ResolveDisputeRequest, SignalKind, SignalOutcome, SignalStatus, TradeDirection,
};
use circula_core::{DisputeOutcome, DisputeStatus, TxStatus};

type Client = CirculaClient<Http1Transport>;

pub(super) fn exercise(
    alice: &Client,
    bob: &Client,
    admin: &Client,
    second: &Client,
) -> Result<(), Box<dyn std::error::Error>> {
    let alice_id = alice.get_me()?.data.memberships.remove(0).member_id;
    let bob_id = bob.get_me()?.data.memberships.remove(0).member_id;
    let second_id = second.get_me()?.data.memberships.remove(0).member_id;
    let amount = MinorWireAmount::new(25)?;
    let opening_balance = alice.get_balance()?.data.balance_minor;
    let tx = alice
        .propose_transaction(
            &CreateTransactionRequest {
                counterparty_member_id: bob_id.clone(),
                amount_minor: amount,
                direction: TradeDirection::Pay,
                listing_id: None,
                description: Some("Delivered bicycle part".into()),
            },
            &IdempotencyKey::new("community-trade")?,
        )?
        .data;
    bob.accept_transaction(&tx.id, &IdempotencyKey::new("community-accept")?, None)?;
    let case = alice
        .open_dispute(
            &OpenDisputeRequest {
                transaction_id: tx.id.clone(),
                category: DisputeCategory::Quality,
                statement: "The part did not fit.".into(),
            },
            &IdempotencyKey::new("community-dispute")?,
        )?
        .data;
    assert_eq!(case.status, DisputeStatus::Open);
    let filtered = admin.list_disputes(&[DisputeStatus::Open], Some(&tx.id), None, Some(1))?;
    assert_eq!(filtered.data.items.len(), 1);
    assert_eq!(filtered.data.items[0].id, case.id);
    assert_eq!(
        admin.review_dispute(&case.id)?.data.status,
        DisputeStatus::UnderReview
    );

    exercise_reports(alice, bob, admin, second, &case.id, &tx.id, &alice_id)?;

    let reply = "The part matched the agreed measurements.";
    let response = bob
        .respond_dispute(&case.id, reply, &IdempotencyKey::new("community-reply")?)?
        .data;
    assert_eq!(response.responder_member_id, bob_id);
    let detail = alice.get_dispute(&case.id)?.data;
    assert_eq!(
        detail.response.ok_or("missing dispute response")?.response,
        reply
    );
    let resolved = admin
        .resolve_dispute(
            &case.id,
            &ResolveDisputeRequest {
                outcome: DisputeOutcome::Dismissed,
                reason: "The original measurements agree.".into(),
                amount_minor: None,
                waiver: None,
            },
            &IdempotencyKey::new("community-resolve")?,
        )?
        .data;
    assert_eq!(resolved.status, DisputeStatus::Resolved);
    assert_eq!(resolved.outcome, Some(DisputeOutcome::Dismissed));
    assert!(matches!(
        admin.retry_dispute_posting(&case.id),
        Err(ClientError::Problem(p)) if p.status == 409
    ));

    let request = alice
        .request_re_review(
            &case.id,
            "The listing contained a different measurement.",
            &IdempotencyKey::new("community-re-review")?,
        )?
        .data;
    assert_eq!(request.status, ReReviewStatus::Requested);
    assert_eq!(request.requested_by, alice_id);
    let decision = ReReviewDecision {
        outcome: ReReviewOutcome::Upheld,
        reason: "The listing confirms the discrepancy.".into(),
        amount_minor: None,
    };
    let decision_key = IdempotencyKey::new("community-re-review-decision")?;
    assert!(matches!(
        admin.decide_re_review(&case.id, &decision, &decision_key),
        Err(ClientError::Problem(p)) if p.status == 403
    ));
    let decided = second
        .decide_re_review(&case.id, &decision, &decision_key)?
        .data;
    assert_eq!(decided.id, request.id);
    assert_eq!(decided.status, ReReviewStatus::Decided);
    assert_eq!(decided.outcome, Some(ReReviewOutcome::Upheld));
    assert_eq!(decided.reviewer_id.as_deref(), Some(second_id.as_str()));
    assert_eq!(decided.reversal_amount_minor, amount);
    let detail = bob.get_dispute(&case.id)?.data;
    assert_eq!(detail.dispute.outcome, Some(DisputeOutcome::Dismissed));
    assert_eq!(detail.re_review.ok_or("missing re-review")?.id, decided.id);
    assert_eq!(alice.get_balance()?.data.balance_minor, opening_balance);

    exercise_challenge(alice, bob, admin, second, &alice_id, &second_id)?;
    exercise_signal(alice, bob, admin, &alice_id, &bob_id)?;
    exercise_posting_retry(alice, bob, admin, second, &alice_id, &bob_id)?;
    Ok(())
}

fn exercise_posting_retry(
    alice: &Client,
    bob: &Client,
    admin: &Client,
    second: &Client,
    alice_id: &str,
    bob_id: &str,
) -> Result<(), Box<dyn std::error::Error>> {
    let settle = |payer: &Client,
                  payee: &Client,
                  payee_id: &str,
                  amount_minor: MinorWireAmount,
                  trade: &str|
     -> Result<_, Box<dyn std::error::Error>> {
        let proposal = payer.propose_transaction(
            &CreateTransactionRequest {
                counterparty_member_id: payee_id.into(),
                amount_minor,
                direction: TradeDirection::Pay,
                listing_id: None,
                description: None,
            },
            &IdempotencyKey::new(format!("community-retry-{trade}-propose"))?,
        )?;
        let id = proposal.data.id;
        let accepted = payee.accept_transaction(
            &id,
            &IdempotencyKey::new(format!("community-retry-{trade}-accept"))?,
            None,
        )?;
        assert_eq!(accepted.data.transaction.status, TxStatus::Completed);
        Ok(id)
    };
    let alice_before = alice.get_balance()?.data.balance_minor;
    let bob_before = bob.get_balance()?.data.balance_minor;
    let amount = MinorWireAmount::new(25)?;
    let tx_id = settle(alice, bob, bob_id, amount, "disputed")?;
    let bob_capacity = MinorWireAmount::new(bob.get_balance()?.data.available_minor.value())?;
    settle(bob, alice, alice_id, bob_capacity, "spend")?;
    let at_limit = bob.get_balance()?.data;
    assert_eq!(at_limit.available_minor.value(), 0);

    let case = alice
        .open_dispute(
            &OpenDisputeRequest {
                transaction_id: tx_id.clone(),
                category: DisputeCategory::NotDelivered,
                statement: "The agreed part never arrived.".into(),
            },
            &IdempotencyKey::new("community-retry-dispute")?,
        )?
        .data;
    bob.respond_dispute(
        &case.id,
        "I was unable to deliver the part.",
        &IdempotencyKey::new("community-retry-response")?,
    )?;
    let pending = admin
        .resolve_dispute(
            &case.id,
            &ResolveDisputeRequest {
                outcome: DisputeOutcome::Upheld,
                reason: "Both parties confirmed non-delivery.".into(),
                amount_minor: None,
                waiver: None,
            },
            &IdempotencyKey::new("community-retry-resolve")?,
        )?
        .data;
    assert_eq!(pending.status, DisputeStatus::PostingPending);
    assert_eq!(pending.outcome, Some(DisputeOutcome::Upheld));
    assert_eq!(pending.reversal_amount_minor, amount);
    assert!(matches!(
        admin.retry_dispute_posting(&case.id),
        Err(ClientError::Problem(p)) if p.status == 422 && p.code.as_str() == "insufficient-available-credit"
    ));
    assert_eq!(bob.get_balance()?.data, at_limit);
    let held = alice.get_dispute(&case.id)?.data;
    assert_eq!(held.dispute.status, DisputeStatus::PostingPending);
    assert_eq!(held.transaction.status, TxStatus::Disputed);
    assert_eq!(held.transaction.reversed_total_minor, MinorWireAmount::ZERO);

    // A separate settled trade restores the account capacity needed to post.
    settle(alice, bob, bob_id, bob_capacity, "restore")?;
    let before_retry = bob.get_balance()?.data.ledger_seq;
    let posted = admin.retry_dispute_posting(&case.id)?.data;
    assert_eq!(posted.status, DisputeStatus::Resolved);
    assert_eq!(posted.reversal_amount_minor, amount);
    let reversed = alice.get_transaction(&tx_id)?.data.transaction;
    assert_eq!(reversed.status, TxStatus::Reversed);
    assert_eq!(reversed.reversed_total_minor, amount);
    let after_retry = bob.get_balance()?.data;
    assert_eq!(after_retry.ledger_seq, before_retry + 1);
    assert_eq!(after_retry.balance_minor, bob_before);
    assert_eq!(alice.get_balance()?.data.balance_minor, alice_before);
    assert!(matches!(
        second.retry_dispute_posting(&case.id),
        Err(ClientError::Problem(p)) if p.status == 409
    ));
    assert_eq!(bob.get_balance()?.data, after_retry);
    Ok(())
}

fn exercise_reports(
    alice: &Client,
    bob: &Client,
    admin: &Client,
    reviewer: &Client,
    case_id: &str,
    tx_id: &str,
    alice_id: &str,
) -> Result<(), Box<dyn std::error::Error>> {
    let report = FileReportRequest {
        target_type: ReportTarget::Transaction,
        target_id: tx_id.into(),
        category: ReportCategory::Other,
        description: "Private note for the moderation queue.".into(),
        dispute_id: None,
    };
    let key = IdempotencyKey::new("community-report-a")?;
    let filed = alice.file_report(&report, &key)?.data;
    assert_eq!(filed.status, ReportStatus::Open);
    let replay = alice.file_report(&report, &key)?;
    assert!(replay.idempotent_replayed);
    assert_eq!(replay.data.id, filed.id);
    let other = bob
        .file_report(
            &FileReportRequest {
                category: ReportCategory::Harassment,
                description: "Separate moderation concern.".into(),
                ..report
            },
            &IdempotencyKey::new("community-report-b")?,
        )?
        .data;

    assert!(matches!(
        alice.list_admin_reports(None, None, None),
        Err(ClientError::Problem(p)) if p.status == 403
    ));
    let queue = admin.list_admin_reports(Some(ReportStatus::Open), None, None)?;
    let queued = queue
        .data
        .items
        .iter()
        .find(|item| item.receipt.id == filed.id)
        .ok_or("report missing from admin queue")?;
    assert_eq!(queued.reporter_member_id, alice_id);
    assert_eq!(queued.target_type, ReportTarget::Transaction);
    assert_eq!(queued.target_id, tx_id);
    assert_eq!(queued.description, "Private note for the moderation queue.");
    let handled = admin
        .handle_report(
            &filed.id,
            "Reviewed the reported conduct.",
            &IdempotencyKey::new("community-handle-report")?,
        )?
        .data;
    assert_eq!(handled.receipt.status, ReportStatus::Handled);
    assert_eq!(handled.handling_note, "Reviewed the reported conduct.");
    assert!(handled.handled_at.is_some());

    assert!(alice
        .get_dispute(case_id)?
        .data
        .transaction_reports_url
        .is_none());
    assert!(matches!(
        alice.list_dispute_reports(case_id, None, None),
        Err(ClientError::Problem(p)) if p.status == 403
    ));
    let capability = format!("/api/v1/disputes/{case_id}/reports");
    assert_eq!(
        reviewer
            .get_dispute(case_id)?
            .data
            .transaction_reports_url
            .as_deref(),
        Some(capability.as_str())
    );
    let first = reviewer.list_dispute_reports(case_id, None, Some(1))?.data;
    assert_eq!(first.items.len(), 1);
    let cursor = first.next_cursor.as_ref().ok_or("missing report cursor")?;
    let last = reviewer
        .list_dispute_reports(case_id, Some(cursor), Some(1))?
        .data;
    assert_eq!(last.items.len(), 1);
    assert!(last.next_cursor.is_none());
    let reports = first.items.iter().chain(&last.items);
    assert!(reports
        .clone()
        .any(|r| r.id == filed.id && r.status == "handled"));
    assert!(reports
        .clone()
        .any(|r| r.id == other.id && r.status == "open" && r.category == "harassment"));
    Ok(())
}

fn exercise_challenge(
    alice: &Client,
    bob: &Client,
    admin: &Client,
    second: &Client,
    alice_id: &str,
    second_id: &str,
) -> Result<(), Box<dyn std::error::Error>> {
    let account = admin.get_admin_account(alice_id)?;
    let limit = MinorWireAmount::new(account.data.credit_limit_minor.value() - 1)?;
    admin.put_credit_limit(
        alice_id,
        &CreditLimitRequest {
            credit_limit_minor: Some(limit),
            reason: "Review the member credit limit.".into(),
            expires_at: None,
        },
        &account
            .etag
            .ok_or("missing credit revision for challenge")?,
    )?;
    let challenge = alice
        .open_challenge(
            &OpenChallengeRequest::CreditLimit {
                reason: "Please review the limit adjustment.".into(),
            },
            &IdempotencyKey::new("community-challenge")?,
        )?
        .data;
    assert_eq!(challenge.kind, ChallengeKind::CreditLimit);
    assert_eq!(challenge.status, ChallengeStatus::Requested);
    assert_eq!(challenge.member_id, alice_id);
    assert!(bob.list_challenges(None, None, None)?.data.items.is_empty());
    let decision = ChallengeDecision {
        outcome: ChallengeOutcome::Rejected,
        reason: "The limit remains within the documented mandate.".into(),
    };
    let key = IdempotencyKey::new("community-challenge-decision")?;
    assert!(matches!(
        admin.decide_challenge(&challenge.id, &decision, &key),
        Err(ClientError::Problem(p)) if p.status == 403
    ));
    let decided = second
        .decide_challenge(&challenge.id, &decision, &key)?
        .data;
    assert_eq!(decided.status, ChallengeStatus::Decided);
    assert_eq!(decided.outcome, Some(ChallengeOutcome::Rejected));
    assert_eq!(decided.decided_by.as_deref(), Some(second_id));
    let history = alice.list_challenges(Some(ChallengeStatus::Decided), None, None)?;
    assert!(history
        .data
        .items
        .iter()
        .any(|item| item.id == challenge.id));
    Ok(())
}

fn exercise_signal(
    alice: &Client,
    bob: &Client,
    admin: &Client,
    alice_id: &str,
    bob_id: &str,
) -> Result<(), Box<dyn std::error::Error>> {
    let policy = admin.get_policy()?;
    admin.patch_policy(
        &PolicyPatch {
            activity_signals_enabled: Some(true),
            velocity_signal_proposals: Some(1),
            ..Default::default()
        },
        "Enable velocity signals in the live fixture.",
        &policy.etag.ok_or("missing credit policy revision")?,
        None,
    )?;
    for index in 0..2 {
        let proposal = bob.propose_transaction(
            &CreateTransactionRequest {
                counterparty_member_id: alice_id.into(),
                amount_minor: MinorWireAmount::new(1)?,
                direction: TradeDirection::Pay,
                listing_id: None,
                description: None,
            },
            &IdempotencyKey::new(format!("community-signal-proposal-{index}"))?,
        )?;
        let cancelled = bob.cancel_transaction(
            &proposal.data.id,
            &IdempotencyKey::new(format!("community-signal-cancel-{index}"))?,
            None,
        )?;
        assert_eq!(cancelled.data.status, TxStatus::Cancelled);
    }
    assert!(matches!(
        alice.list_activity_signals(None, None, None, None),
        Err(ClientError::Problem(p)) if p.status == 403
    ));
    let signals = admin
        .list_activity_signals(
            Some(SignalKind::Velocity),
            Some(SignalStatus::Open),
            None,
            None,
        )?
        .data;
    let signal = signals
        .items
        .iter()
        .find(|item| item.member_id == bob_id)
        .ok_or("missing velocity signal")?;
    assert_eq!(signal.kind, SignalKind::Velocity);
    assert_eq!(signal.observed_count, 2);
    assert_eq!(signal.threshold, 1);
    let key = IdempotencyKey::new("community-resolve-signal")?;
    let reason = "The two proposals were reviewed.";
    assert!(matches!(
        bob.resolve_activity_signal(&signal.id, SignalOutcome::NoAction, reason, &key),
        Err(ClientError::Problem(p)) if p.status == 403
    ));
    let resolved =
        admin.resolve_activity_signal(&signal.id, SignalOutcome::NoAction, reason, &key)?;
    assert_eq!(resolved.data.status, SignalStatus::Resolved);
    assert_eq!(resolved.data.outcome, Some(SignalOutcome::NoAction));
    assert_eq!(resolved.data.resolution_reason.as_deref(), Some(reason));
    let replay =
        admin.resolve_activity_signal(&signal.id, SignalOutcome::NoAction, reason, &key)?;
    assert!(replay.idempotent_replayed);
    assert_eq!(replay.data.id, resolved.data.id);
    let listed = admin.list_activity_signals(
        Some(SignalKind::Velocity),
        Some(SignalStatus::Resolved),
        None,
        None,
    )?;
    assert!(listed.data.items.iter().any(|item| item.id == signal.id));
    Ok(())
}
