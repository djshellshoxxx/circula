//! Loopback integration check driven by internal/api/rust_client_live_test.go.
//! The Go test provisions an isolated network and ephemeral credentials.
use std::io::{self, BufRead};
use std::net::SocketAddr;

use circula_client::{
    BearerToken, CirculaClient, ClientError, CreateListingRequest, CreateTransactionRequest,
    CreditLimitRequest, DisputeCategory, Http1Transport, IdempotencyKey, ListingKind, MemberAction,
    MemberFilter, MinorWireAmount, NetworkId, OpenDisputeRequest, PatchListingRequest, PolicyPatch,
    RemovalReason, RemoveMemberRequest, TradeDirection,
};
use circula_core::{DisputeStatus, MemberStatus, TxStatus};

#[path = "live_contract/community.rs"]
mod community;
#[path = "live_contract/lifecycle.rs"]
mod lifecycle;
#[path = "live_contract/session.rs"]
mod session;
#[path = "live_contract/trades.rs"]
mod trades;

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let mut lines = io::stdin().lock().lines();
    let endpoint = lines.next().ok_or("missing endpoint")??;
    let mut client = || -> Result<_, Box<dyn std::error::Error>> {
        let token = BearerToken::new(lines.next().ok_or("missing fixture token")??)?;
        Ok(CirculaClient::new(loopback(&endpoint)?)
            .with_network(NetworkId::new("acme")?)
            .with_bearer_token(token))
    };
    let alice = client()?;
    let bob = client()?;
    let bob_id = bob.get_me()?.data.memberships.remove(0).member_id;
    assert_eq!(alice.get_member(&bob_id)?.data.id, bob_id);
    assert!(alice.get_network()?.data.is_writable());
    let price = MinorWireAmount::new(1250)?;
    let offer = bob.create_listing(
        &CreateListingRequest {
            kind: ListingKind::Offer,
            title: "Bicycle service".into(),
            description: None,
            price_minor: Some(price),
        },
        &IdempotencyKey::new("bike-listing")?,
    )?;
    let listing_id = offer.data.id;
    let tag = offer.etag.ok_or("listing revision missing")?;
    let change = PatchListingRequest {
        title: Some("Bicycle repair".into()),
        ..Default::default()
    };
    bob.patch_listing(&listing_id, &change, &tag)?;
    assert!(
        matches!(bob.patch_listing(&listing_id,&change,&tag), Err(ClientError::Problem(p)) if p.status == 412)
    );
    let listing = alice.get_listing(&listing_id)?.data;
    assert_eq!(listing.title, "Bicycle repair");
    let proposal = alice.propose_transaction(
        &CreateTransactionRequest {
            counterparty_member_id: bob_id,
            direction: TradeDirection::Pay,
            amount_minor: price,
            listing_id: Some(listing_id),
            description: Some(listing.title),
        },
        &IdempotencyKey::new("bike-proposal")?,
    )?;
    let id = proposal.data.id;
    assert_eq!(alice.get_balance()?.data.reserved_minor, price);
    let key = IdempotencyKey::new("bike-accept")?;
    let settled = bob.accept_transaction(&id, &key, None)?;
    assert_eq!(settled.data.transaction.status, TxStatus::Completed);
    let replay = bob.accept_transaction(&id, &key, None)?;
    assert!(replay.idempotent_replayed);
    assert_eq!(replay.data, settled.data);
    let debit = alice.get_balance()?.data;
    assert_eq!(debit.reserved_minor, MinorWireAmount::ZERO);
    assert_eq!(debit.balance_minor.value(), -1250);
    assert_eq!(bob.get_balance()?.data.balance_minor.value(), 1250);
    let postings = alice.list_account_entries(None, None)?.data.items;
    assert_eq!(postings.len(), 1);
    assert_eq!(postings[0].amount_minor.value(), -1250);
    assert_eq!(postings[0].transaction_id, id);
    let tx = alice.get_transaction(&id)?.data.transaction;
    assert_eq!(tx.posted_ledger_seq, Some(postings[0].ledger_seq));
    let events = alice.list_transaction_events(&id, None, None)?.data.items;
    assert_eq!(
        events
            .iter()
            .filter(|e| e.to == TxStatus::Completed)
            .count(),
        1
    );
    trades::exercise(&alice, &bob, &id)?;
    let case = alice
        .open_dispute(
            &OpenDisputeRequest {
                transaction_id: id.clone(),
                category: DisputeCategory::Quality,
                statement: "Brakes still rubbing".into(),
            },
            &IdempotencyKey::new("bike-dispute")?,
        )?
        .data;
    assert_eq!(case.status, DisputeStatus::Open);
    assert!(alice
        .get_dispute(&case.id)?
        .data
        .transaction_reports_url
        .is_none());
    assert_eq!(
        alice.withdraw_dispute(&case.id)?.data.status,
        DisputeStatus::Withdrawn
    );

    use circula_client::{ExportFormat, ExportScope};
    let job = alice
        .create_export(
            ExportScope::Mine,
            ExportFormat::Json,
            &IdempotencyKey::new("my-export")?,
        )?
        .data;
    assert!(matches!(bob.get_export(&job.id), Err(ClientError::Problem(p)) if p.status == 404));
    let ready = alice.get_export(&job.id)?.data;
    let archive = alice.download_export(&ready, 1 << 20)?;
    assert!(archive.as_bytes().starts_with(b"PK"));
    assert!(
        matches!(bob.download_export(&ready, 1 << 20), Err(ClientError::Problem(p)) if p.status == 404)
    );

    let admin = client()?;
    let guest = client()?;
    assert!(matches!(alice.get_policy(), Err(ClientError::Problem(p)) if p.status == 403));
    let check = admin
        .run_consistency_check(&IdempotencyKey::new("verify-ledger")?)?
        .data;
    assert!(check.ok && admin.get_consistency_check(&check.id)?.data.ok);
    assert!(!admin
        .list_admin_audit_events(&Default::default(), None, Some(1))?
        .data
        .items
        .is_empty());
    admin.preview_closure()?;
    let item = admin
        .create_announcement(
            &circula_client::CreateAnnouncementRequest {
                title: "New opening hours".into(),
                body: "The office opens on Saturdays.".into(),
                effective_at: None,
                supersedes_id: None,
            },
            &IdempotencyKey::new("hours")?,
        )?
        .data;
    assert!(admin
        .list_admin_announcements(None, None)?
        .data
        .items
        .iter()
        .any(|a| a.id == item.id));
    assert!(alice
        .list_announcements(None, None)?
        .data
        .items
        .iter()
        .any(|a| a.id == item.id));
    admin.delete_announcement(&item.id)?;
    let inbox = alice.list_notifications(true, None, None)?.data;
    let notification = inbox.items.first().ok_or("missing trade notification")?;
    let unread = alice.unread_count()?.data.unread;
    assert_eq!(
        alice
            .mark_notifications_read(&[&notification.id])?
            .data
            .marked,
        1
    );
    assert_eq!(alice.unread_count()?.data.unread + 1, unread);
    alice.mark_all_notifications_read()?;
    assert_eq!(alice.unread_count()?.data.unread, 0);
    assert_eq!(
        alice
            .set_time_zone("Europe/Amsterdam")?
            .data
            .time_zone
            .as_deref(),
        Some("Europe/Amsterdam")
    );
    alice.list_challenges(None, None, None)?;
    alice.list_admin_recovery_events(None, None)?;
    alice.list_admin_recovery_requests(None, None)?;
    let second = client()?;
    let policy = admin.get_policy()?;
    let tag = policy.etag.ok_or("missing policy revision")?;
    let patch = PolicyPatch {
        limit_warning_percent: Some(75),
        dual_control_threshold_minor: Some(MinorWireAmount::new(1000)?),
        ..Default::default()
    };
    let changed = admin.patch_policy(&patch, "Earlier credit warning", &tag, None)?;
    assert_eq!(changed.data.policy.limit_warning_percent, 75);
    assert!(
        matches!(admin.patch_policy(&patch,"Stale change",&tag,None),Err(ClientError::Problem(p)) if p.status==412)
    );
    assert!(!alice.list_policy_log(None, None)?.data.items.is_empty());

    use circula_client::{
        AdjustmentDirection, AdjustmentRequest, AdjustmentResult, AdjustmentStatus, ReversalRequest,
    };
    let partial = ReversalRequest {
        amount_minor: Some(MinorWireAmount::new(50)?),
        reason: "Partial refund agreed".into(),
    };
    let key = IdempotencyKey::new("refund")?;
    let refund = admin.reverse_transaction(&id, &partial, &key)?.data;
    assert_eq!(
        admin.reverse_transaction(&id, &partial, &key)?.data.id,
        refund.id
    );
    assert_eq!(alice.get_balance()?.data.balance_minor.value(), -1200);
    let alice_id = alice.get_me()?.data.memberships.remove(0).member_id;
    let correction = AdjustmentRequest {
        member_id: alice_id,
        direction: AdjustmentDirection::Credit,
        amount_minor: MinorWireAmount::new(1200)?,
        reason: "Independent credit review".into(),
        related_transaction_id: Some(id),
    };
    for action in ["cancel", "reject", "approve"] {
        let key = IdempotencyKey::new(format!("correction-{action}"))?;
        let AdjustmentResult::Request(pending) = admin.create_adjustment(&correction, &key)?.data
        else {
            return Err("expected dual control".into());
        };
        let request = &pending.id;
        assert_eq!(
            second.get_pending_adjustment(request)?.data.status,
            AdjustmentStatus::Pending
        );
        assert!(second
            .list_pending_adjustments(Some(AdjustmentStatus::Pending), None, None)?
            .data
            .items
            .iter()
            .any(|a| &a.id == request));
        assert_eq!(alice.get_balance()?.data.balance_minor.value(), -1200);
        match action {
            "cancel" => assert_eq!(
                admin.cancel_adjustment(request)?.data.status,
                AdjustmentStatus::Cancelled
            ),
            "reject" => assert_eq!(
                second.reject_adjustment(request)?.data.status,
                AdjustmentStatus::Rejected
            ),
            _ => {
                assert!(
                    matches!(admin.approve_adjustment(request), Err(ClientError::Problem(p)) if p.status==403)
                );
                second.approve_adjustment(request)?;
            }
        }
    }
    assert_eq!(alice.get_balance()?.data.balance_minor.value(), 0);
    let invite = admin
        .create_invitation(0, &IdempotencyKey::new("invite-guest")?)?
        .data;
    let member = guest
        .accept_invitation(
            &invite.token,
            "Guest",
            None,
            &IdempotencyKey::new("guest-join")?,
        )?
        .data;
    let id = &member.member_id;
    assert_eq!(member.status, MemberStatus::Active);
    let active =
        admin.list_admin_members(Some(MemberFilter::Status(MemberStatus::Active)), None, None)?;
    assert!(active.data.items.iter().any(|m| &m.id == id));
    let account = admin.get_admin_account(id)?;
    let tag = account.etag.ok_or("missing credit revision")?;
    let limit = CreditLimitRequest {
        credit_limit_minor: Some(MinorWireAmount::ZERO),
        reason: "No initial borrowing".into(),
        expires_at: None,
    };
    let updated = admin.put_credit_limit(id, &limit, &tag)?;
    assert_eq!(updated.data.credit_limit_minor, MinorWireAmount::ZERO);
    let clear = CreditLimitRequest {
        credit_limit_minor: None,
        reason: "Restore network limit".into(),
        expires_at: None,
    };
    assert!(
        matches!(admin.put_credit_limit(id,&clear,&tag),Err(ClientError::Problem(p)) if p.status==412)
    );
    // Even with a fresh revision, restoring the entire default exceeds the
    // active dual-control threshold and needs the operator workflow.
    let credit_tag = updated.etag.ok_or("missing new credit revision")?;
    assert!(
        matches!(admin.put_credit_limit(id,&clear,&credit_tag),Err(ClientError::Problem(p)) if p.status==403 && p.code.as_str()=="approval-required")
    );
    assert_eq!(
        admin.get_admin_account(id)?.data.credit_limit_minor,
        MinorWireAmount::ZERO
    );
    let modest = CreditLimitRequest {
        credit_limit_minor: Some(MinorWireAmount::new(500)?),
        reason: "Small initial allowance".into(),
        expires_at: None,
    };
    assert_eq!(
        admin
            .put_credit_limit(id, &modest, &credit_tag)?
            .data
            .credit_limit_minor
            .value(),
        500
    );

    let member_tag = admin
        .get_member(id)?
        .etag
        .ok_or("missing membership revision")?;
    let paused = admin.update_member(
        id,
        MemberAction::Suspend,
        "Pause for review",
        &member_tag,
        &IdempotencyKey::new("pause-guest")?,
    )?;
    assert_eq!(paused.data.status, MemberStatus::Suspended);
    let active = admin.update_member(
        id,
        MemberAction::Reinstate,
        "Completed review",
        &paused.etag.ok_or("missing suspension revision")?,
        &IdempotencyKey::new("resume-guest")?,
    )?;
    assert_eq!(active.data.status, MemberStatus::Active);
    community::exercise(&alice, &bob, &admin, &second)?;
    let terms = admin.publish_terms(
        "Network terms for this local test",
        &IdempotencyKey::new("publish-terms")?,
    )?;
    assert!(guest.get_terms()?.data.needs_acceptance);
    let state = guest.accept_terms(terms.data.version, &IdempotencyKey::new("guest-terms")?)?;
    assert!(!state.data.needs_acceptance);
    let approvals = client()?.with_network(NetworkId::new("approvals")?);
    let requests = approvals
        .list_admin_members(
            Some(MemberFilter::Status(MemberStatus::Pending)),
            None,
            None,
        )?
        .data
        .items;
    assert_eq!(requests.len(), 2);
    let accepted = &requests[0].id;
    let rejected = &requests[1].id;
    let revision = |id: &str| -> Result<_, Box<dyn std::error::Error>> {
        Ok(approvals
            .get_member(id)?
            .etag
            .ok_or("missing member revision")?)
    };
    let approved = approvals.update_member(
        accepted,
        MemberAction::Approve,
        "Approved membership",
        &revision(accepted)?,
        &IdempotencyKey::new("approve-member")?,
    )?;
    assert_eq!(approved.data.status, MemberStatus::Active);
    let denied = approvals.update_member(
        rejected,
        MemberAction::Deny,
        "Ineligible membership",
        &revision(rejected)?,
        &IdempotencyKey::new("deny-member")?,
    )?;
    assert_eq!(denied.data.status, MemberStatus::Departed);
    let removed = approvals.remove_member(
        accepted,
        &RemoveMemberRequest {
            reason_code: RemovalReason::RuleBreach,
            reason: Some("Documented rule breach".into()),
            transaction_id: None,
        },
        &approved.etag.ok_or("missing approval revision")?,
        &IdempotencyKey::new("remove-member")?,
    )?;
    assert_eq!(removed.data.status, MemberStatus::Departed);
    lifecycle::exercise(&admin, &second, &guest)?;
    let closed_endpoint = lines.next().ok_or("missing closure endpoint")??;
    let closed_token = BearerToken::new(lines.next().ok_or("missing closure token")??)?;
    let closed = CirculaClient::new(loopback(&closed_endpoint)?)
        .with_network(NetworkId::new("acme")?)
        .with_bearer_token(closed_token);
    lifecycle::exercise_finalized(&closed)?;
    session::exercise(lines)?;
    Ok(())
}

fn loopback(endpoint: &str) -> Result<Http1Transport, Box<dyn std::error::Error>> {
    let address: SocketAddr = endpoint
        .strip_prefix("http://")
        .ok_or("expected HTTP")?
        .parse()?;
    assert!(address.ip().is_loopback());
    Ok(Http1Transport::new(endpoint)?)
}
