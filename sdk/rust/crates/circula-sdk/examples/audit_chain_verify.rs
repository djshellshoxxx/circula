//! Offline audit-chain verification with `circula-crypto` (CPS-013).
//!
//! Run from `sdk/rust`: `cargo run --locked -p circula-sdk --example audit_chain_verify`.
//! The example builds a three-event chain with synthetic data, verifies it
//! against its recorded head, then shows what verification reports after an
//! edited event and after a truncated tail. No network, key or file is used.

use circula_sdk::crypto::audit::{audit_hash, verify_audit_chain, AuditEventRecord, AuditFinding};

/// Builds one chained event: `prev_hash` is the previous event's `hash`.
fn chained_event(prev_hash: &str, seq: i64, action: &str) -> AuditEventRecord {
    let mut event = AuditEventRecord {
        prev_hash: prev_hash.to_string(),
        id: format!("evt-{seq:03}"),
        network_id: "demo-network".to_string(),
        seq,
        occurred_at_ms: 1_700_000_000_000 + seq * 1_000,
        actor_type: "system".to_string(),
        action: action.to_string(),
        target_type: "transaction".to_string(),
        target_id: format!("tx-{seq:06}"),
        ..AuditEventRecord::default()
    };
    event.hash = audit_hash(&event);
    event
}

fn main() {
    let first = chained_event("", 1, "transaction.proposed");
    let second = chained_event(&first.hash, 2, "transaction.completed");
    let third = chained_event(&second.hash, 3, "transaction.reversed");
    let events = vec![first, second, third];

    // The head (sequence and hash) is recorded separately from the event rows.
    let head_seq = events[2].seq;
    let head_hash = events[2].hash.clone();

    let report = verify_audit_chain(&events, Some((head_seq, &head_hash)));
    println!(
        "intact chain: valid={} events={} last_seq={}",
        report.is_valid(),
        report.events_checked,
        report.last_seq
    );
    assert!(report.is_valid());
    assert_eq!(report.events_checked, 3);

    // Editing an event after the fact breaks its content hash.
    let mut edited = events.clone();
    edited[1].action = "transaction.cancelled".to_string();
    let report = verify_audit_chain(&edited, Some((head_seq, &head_hash)));
    for finding in &report.findings {
        println!("edited chain: {finding}");
    }
    assert_eq!(
        report.findings,
        vec![AuditFinding::ContentHashMismatch { seq: 2 }]
    );

    // Dropping the tail is caught by comparing against the recorded head.
    let truncated = &events[..2];
    let report = verify_audit_chain(truncated, Some((head_seq, &head_hash)));
    for finding in &report.findings {
        println!("truncated chain: {finding}");
    }
    assert_eq!(
        report.findings,
        vec![AuditFinding::HeadMismatch {
            chain_end_seq: 2,
            head_seq: 3
        }]
    );

    println!("audit chain verification ok");
}
