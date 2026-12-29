//! Verify read models and both ways to end an unposted proposal.
use circula_client::client::filters::{AuditFilter, ListingFilter, TransactionFilter};
use circula_client::{
    CirculaClient, CreateTransactionRequest, Http1Transport, IdempotencyKey, ListingKind,
    MinorWireAmount, TradeDirection,
};
use circula_core::TxStatus;

pub(super) fn exercise(
    alice: &CirculaClient<Http1Transport>,
    bob: &CirculaClient<Http1Transport>,
    settled_id: &str,
) -> Result<(), Box<dyn std::error::Error>> {
    let bob_id = bob.get_me()?.data.memberships.remove(0).member_id;
    let page = alice.list_members(None, Some(1))?.data;
    let cursor = page.next_cursor.ok_or("missing member cursor")?;
    let next = alice.list_members(Some(&cursor), Some(1))?.data;
    assert_ne!(page.items[0].id, next.items[0].id);
    let listing = alice.list_listings(None, None)?.data.items.remove(0);
    let found = alice
        .list_listings_filtered(
            ListingFilter {
                kind: Some(ListingKind::Offer),
                query: Some("Bicycle"),
                member_id: Some(&bob_id),
                ..Default::default()
            },
            None,
            None,
        )?
        .data;
    assert_eq!(found.items[0].id, listing.id);
    let tag = alice
        .get_listing(&listing.id)?
        .etag
        .ok_or("missing listing revision")?;
    assert!(alice
        .get_listing_if_changed(&listing.id, &tag)?
        .data
        .is_none());
    let history = alice.list_transactions(None, None)?.data;
    let posted = &history.items[0];
    assert_eq!(posted.id, settled_id);
    let at = posted
        .completed_at
        .as_deref()
        .ok_or("missing completion time")?;
    let snapshot = alice.get_balance_at(at)?.data;
    assert_eq!(snapshot.balance_minor.value(), -1250);
    assert_eq!(Some(snapshot.ledger_seq), posted.posted_ledger_seq);
    let amount = MinorWireAmount::new(75)?;
    for (label, direction, terminal) in [
        ("decline", TradeDirection::Receive, TxStatus::Declined),
        ("cancel", TradeDirection::Pay, TxStatus::Cancelled),
    ] {
        let proposal = alice.propose_transaction(
            &CreateTransactionRequest {
                counterparty_member_id: bob_id.clone(),
                direction,
                amount_minor: amount,
                listing_id: None,
                description: Some("Return trip".into()),
            },
            &IdempotencyKey::new(format!("offer-{label}"))?,
        )?;
        let id = &proposal.data.id;
        let key = IdempotencyKey::new(format!("finish-{label}"))?;
        let result = if terminal == TxStatus::Declined {
            bob.decline_transaction(id, &key, None)?
        } else {
            assert_eq!(alice.get_balance()?.data.reserved_minor, amount);
            alice.cancel_transaction_with_reason(id, "No longer needed", &key)?
        };
        assert_eq!(result.data.status, terminal);
        assert_eq!(result.data.posted_ledger_seq, None);
        let filtered = alice
            .list_transactions_filtered(
                TransactionFilter {
                    statuses: &[terminal],
                    role: None,
                },
                None,
                None,
            )?
            .data;
        assert_eq!(filtered.items.len(), 1);
        assert_eq!(filtered.items[0].id, *id);
        let events = alice.list_audit_events(None, None)?.data;
        let expected = if terminal == TxStatus::Declined {
            "transaction.declined"
        } else {
            "transaction.cancelled"
        };
        let event = events
            .items
            .iter()
            .find(|e| e.target_id == *id && e.action == expected)
            .ok_or("missing proposal audit")?;
        let matching = alice
            .list_audit_events_filtered(
                AuditFilter {
                    action: Some(&event.action),
                    ..Default::default()
                },
                None,
                None,
            )?
            .data;
        assert!(matching.items.iter().any(|e| e.id == event.id));
    }
    for client in [alice, bob] {
        assert_eq!(
            client.get_balance()?.data.reserved_minor,
            MinorWireAmount::ZERO
        );
        assert_eq!(client.list_account_entries(None, None)?.data.items.len(), 1);
    }
    Ok(())
}
