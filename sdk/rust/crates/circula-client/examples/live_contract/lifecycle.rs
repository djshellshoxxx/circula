use circula_client::{
    AdminAuditFilter, CirculaClient, ClientError, CreateListingRequest, DepartureSettlement,
    ExportFormat, ExportScope, Http1Transport, IdempotencyKey, ListingKind, MemberRole,
    NetworkStatus,
};
use circula_core::{AccountState, MemberStatus};

pub(super) fn exercise(
    admin: &CirculaClient<Http1Transport>,
    second: &CirculaClient<Http1Transport>,
    guest: &CirculaClient<Http1Transport>,
) -> Result<(), Box<dyn std::error::Error>> {
    let guest_id = guest.get_me()?.data.memberships.remove(0).member_id;
    assert!(matches!(
        guest.grant_role(&guest_id, MemberRole::Admin),
        Err(ClientError::Problem(p)) if p.status == 403 && p.code.as_str() == "forbidden"
    ));
    for role in [MemberRole::Reviewer, MemberRole::Admin] {
        let granted = admin.grant_role(&guest_id, role)?.data;
        assert_eq!(granted.id, guest_id);
        assert!(granted.roles.contains(&role));
        let retained = if role == MemberRole::Admin {
            guest.get_policy()?;
            let job = guest
                .create_export(
                    ExportScope::Ledger,
                    ExportFormat::Csv,
                    &IdempotencyKey::new("guest-ledger")?,
                )?
                .data;
            let size = usize::try_from(job.bytes)?;
            assert!(size > 0 && size <= 1 << 20);
            assert!(matches!(
                guest.download_export(&job, size - 1),
                Err(ClientError::InvalidRequest(_))
            ));
            let archive = guest.download_export(&job, size)?;
            assert_eq!(archive.as_bytes().len(), size);
            assert!(archive.as_bytes().starts_with(b"PK"));
            Some(job)
        } else {
            None
        };
        let revoked = second.revoke_role(&guest_id, role)?.data;
        assert_eq!(revoked.id, guest_id);
        assert!(!revoked.roles.contains(&role));
        // SA2-17 reauthorizes a retained job on every download.
        if let Some(job) = retained {
            assert!(matches!(guest.download_export(&job,1 << 20),
                Err(ClientError::Problem(p)) if p.status == 403 && p.code.as_str() == "forbidden"));
        }
    }
    assert!(matches!(
        guest.get_policy(),
        Err(ClientError::Problem(p)) if p.status == 403 && p.code.as_str() == "forbidden"
    ));

    let balance = guest.get_balance()?.data;
    let flag_reason = "Account governance review";
    for (flag, action) in [
        (true, "member.default_flag_set"),
        (false, "member.default_flag_cleared"),
    ] {
        let member = admin.set_default_flag(&guest_id, flag, flag_reason)?.data;
        assert_eq!(member.id, guest_id);
        assert_eq!(member.default_flag, flag);
        let audit = second
            .list_admin_audit_events(
                &AdminAuditFilter {
                    action: Some(action),
                    target_id: Some(&guest_id),
                    ..Default::default()
                },
                None,
                Some(2),
            )?
            .data;
        assert_eq!(audit.items.len(), 1);
        assert_eq!(audit.items[0].action, action);
        assert_eq!(audit.items[0].target_id, guest_id);
        assert_eq!(audit.items[0].reason, flag_reason);
    }
    assert_eq!(guest.get_balance()?.data, balance);

    let pause_reason = "Pause for network review";
    assert!(matches!(
        guest.suspend_network(pause_reason),
        Err(ClientError::Problem(p)) if p.status == 403 && p.code.as_str() == "forbidden"
    ));
    admin.suspend_network(pause_reason)?;
    let suspended = guest.get_network()?.data;
    assert_eq!(suspended.status, NetworkStatus::Active);
    assert!(suspended.suspended && !suspended.is_writable());
    assert!(suspended
        .suspensions
        .iter()
        .any(|s| s.kind == "admin" && s.reason == pause_reason));
    assert_eq!(guest.get_balance()?.data, balance);
    let listing = CreateListingRequest {
        kind: ListingKind::Offer,
        title: "Bicycle inspection".into(),
        description: None,
        price_minor: None,
    };
    let list_key = IdempotencyKey::new("lifecycle-listing")?;
    assert!(matches!(
        guest.create_listing(&listing, &list_key),
        Err(ClientError::Problem(p)) if p.status == 409 && p.code.as_str() == "invalid-transaction-state"
    ));
    second.resume_network("Network review complete")?;
    let resumed = guest.get_network()?.data;
    assert!(resumed.is_writable() && resumed.suspensions.is_empty());
    assert_eq!(
        guest.create_listing(&listing, &list_key)?.data.title,
        listing.title
    );

    let initial = admin.preview_closure()?.data;
    assert!(initial.closure.is_none() && initial.blockers.is_empty());
    let close_reason = "Plan the end of this network";
    let scheduled = admin.schedule_closure(close_reason, Some(45))?.data;
    assert_eq!(scheduled.notice_days, 45);
    assert_eq!(scheduled.reason, close_reason);
    assert!(scheduled.final_export.is_none());
    assert_eq!(second.preview_closure()?.data.closure, Some(scheduled));
    assert!(guest.get_network()?.data.is_writable());
    assert!(matches!(
        admin.verify_closure_export(),
        Err(ClientError::Problem(p)) if p.status == 409 && p.code.as_str() == "invalid-transaction-state"
    ));
    second.cancel_closure("Continue operating the network")?;
    assert!(admin.preview_closure()?.data.closure.is_none());

    let leave_reason = "Leaving the network";
    let leave_key = IdempotencyKey::new("lifecycle-departure")?;
    let departure = guest.depart_member(leave_reason, &leave_key)?;
    assert!(!departure.idempotent_replayed);
    assert_eq!(departure.data.member_id, guest_id);
    assert_eq!(departure.data.status, MemberStatus::Departed);
    assert_eq!(departure.data.settlement, DepartureSettlement::Settled);
    let account = departure.data.account.ok_or("missing departure account")?;
    assert_eq!(account.account_state, AccountState::Closed);
    assert_eq!(account.balance_minor, balance.balance_minor);
    assert_eq!(account.ledger_seq, balance.ledger_seq);
    let replay = guest.depart_member(leave_reason, &leave_key)?;
    assert!(replay.idempotent_replayed);
    assert_eq!(replay.data.member_id, guest_id);
    assert_eq!(replay.data.status, MemberStatus::Departed);
    assert_eq!(replay.data.settlement, departure.data.settlement);
    assert_eq!(replay.data.account, Some(account));
    assert_eq!(
        admin.get_member(&guest_id)?.data.status,
        MemberStatus::Departed
    );
    Ok(())
}

pub(super) fn exercise_finalized(
    admin: &CirculaClient<Http1Transport>,
) -> Result<(), Box<dyn std::error::Error>> {
    let network = admin.get_network()?.data;
    assert_eq!(network.status, NetworkStatus::Closed);
    assert!(!network.is_writable());
    let preview = admin.preview_closure()?.data;
    assert_eq!(preview.closure, network.closure);
    let closure = preview.closure.ok_or("missing completed closure")?;
    assert!(closure.closed_at.is_some() && closure.read_only_until.is_some());
    let checkpoint = closure.final_export.ok_or("missing closure checkpoint")?;
    let verified = admin.verify_closure_export()?.data;
    assert!(verified.matches && !verified.erased);
    assert_eq!(i64::from(verified.checkpoint_version), checkpoint.version);
    assert_eq!(verified.ledger_seq, checkpoint.ledger_seq);
    assert_eq!(verified.entries_sum_minor, checkpoint.entries_sum_minor);
    assert_eq!(verified.balance_total_minor, checkpoint.balance_total_minor);
    assert_eq!(verified.stored_sha256, checkpoint.sha256);
    assert_eq!(verified.recomputed_sha256, checkpoint.sha256);
    Ok(())
}
