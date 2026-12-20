//! Loopback integration check driven by internal/api/rust_client_live_test.go.
//! The Go test provisions an isolated network and two ephemeral credentials.
use std::io::{self, BufRead};
use std::net::SocketAddr;

use circula_client::{
    BearerToken, CirculaClient, ClientError, CreateListingRequest, CreateTransactionRequest,
    DisputeCategory, Http1Transport, IdempotencyKey, ListingKind, MinorWireAmount, NetworkId,
    OpenDisputeRequest, PatchListingRequest, TradeDirection,
};
use circula_core::{DisputeStatus, TxStatus};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let mut lines = io::stdin().lock().lines();
    let endpoint = lines.next().ok_or("missing endpoint")??;
    let address: SocketAddr = endpoint
        .strip_prefix("http://")
        .ok_or("expected HTTP")?
        .parse()?;
    assert!(address.ip().is_loopback());
    let mut client = || -> Result<_, Box<dyn std::error::Error>> {
        let token = BearerToken::new(lines.next().ok_or("missing fixture token")??)?;
        Ok(CirculaClient::new(Http1Transport::new(&endpoint)?)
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
    let case = alice
        .open_dispute(
            &OpenDisputeRequest {
                transaction_id: id,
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
    Ok(())
}
