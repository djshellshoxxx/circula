//! 2-of-3 Ed25519 quorum checkpoint signing, monotonic progression, and
//! rollback / equivocation detection (CPS-013).
//!
//! Run from `sdk/rust`: `cargo run --locked -p circula-sdk --example checkpoint_quorum_rollback`.
//! Uses synthetic in-memory Ed25519 seeds; no disk or network I/O is performed.

use circula_sdk::crypto::checkpoint::{
    verify_monotonic_progression, CheckpointPayload, CheckpointSigner, Ed25519CheckpointSigner,
    Ed25519QuorumVerifier, QuorumCheckpoint, QuorumError, QuorumRollbackError, RollbackError,
};
use circula_sdk::crypto::secret::SecretKey32;

fn synthetic_signer(seed_byte: u8, id: &str) -> Ed25519CheckpointSigner {
    Ed25519CheckpointSigner::from_seed_with_id(SecretKey32::from_bytes([seed_byte; 32]), id)
        .expect("non-empty signer id")
}

fn sign_quorum(
    payload: &CheckpointPayload,
    signers: &[&Ed25519CheckpointSigner],
) -> Result<QuorumCheckpoint, Box<dyn std::error::Error>> {
    let mut bundle = QuorumCheckpoint::new(payload.clone());
    for signer in signers {
        let signed = signer.sign_checkpoint(payload)?;
        bundle.push_signed(&signed)?;
    }
    Ok(bundle)
}

fn main() -> Result<(), Box<dyn std::error::Error>> {
    // 1. Provision three synthetic witnesses and a 2-of-3 Ed25519 quorum verifier.
    let witness_1 = synthetic_signer(0x11, "witness-1");
    let witness_2 = synthetic_signer(0x22, "witness-2");
    let witness_3 = synthetic_signer(0x33, "witness-3");

    let quorum_verifier = Ed25519QuorumVerifier::new(
        [
            (witness_1.signer_id().to_string(), witness_1.public_key()),
            (witness_2.signer_id().to_string(), witness_2.public_key()),
            (witness_3.signer_id().to_string(), witness_3.public_key()),
        ],
        2,
    )?;

    // 2. Sign checkpoint 1 with 1 witness (rejected) then 2-of-3 witnesses (accepted).
    let payload_1 = CheckpointPayload {
        network_id: "net-1".into(),
        audit_seq: 10,
        audit_hash: "a".repeat(64),
        ledger_seq: 25,
        backup_seq: 1,
        created_at_ms: 1_700_000_001_000,
    };

    let partial = sign_quorum(&payload_1, &[&witness_1])?;
    assert_eq!(
        quorum_verifier.verify(&partial),
        Err(QuorumError::InsufficientQuorum {
            verified: 1,
            required: 2,
        })
    );
    println!("1-of-3 checkpoint rejected: insufficient quorum");

    let cp_1 = sign_quorum(&payload_1, &[&witness_1, &witness_2])?;
    let v1 = quorum_verifier.verify(&cp_1)?;
    println!(
        "checkpoint 1 verified ({}/{}): signers={:?}",
        v1.verified_signers.len(),
        v1.total_trusted,
        v1.verified_signers
    );

    // 3. Advance to checkpoint 2 signed by a different 2-of-3 subset and check monotonicity.
    let payload_2 = CheckpointPayload {
        network_id: "net-1".into(),
        audit_seq: 12,
        audit_hash: "b".repeat(64),
        ledger_seq: 30,
        backup_seq: 2,
        created_at_ms: 1_700_000_002_000,
    };
    let cp_2 = sign_quorum(&payload_2, &[&witness_2, &witness_3])?;
    quorum_verifier.verify_monotonic_progression(&cp_1, &cp_2)?;

    // Single-signer monotonic progression agrees on the shared witness.
    let single_1 = witness_2.sign_checkpoint(&payload_1)?;
    let single_2 = witness_2.sign_checkpoint(&payload_2)?;
    verify_monotonic_progression(&single_1, &single_2, &witness_2.verifier())?;
    println!(
        "monotonic progression ok: audit_seq {} -> {}, backup_seq {} -> {}",
        payload_1.audit_seq, payload_2.audit_seq, payload_1.backup_seq, payload_2.backup_seq
    );

    // 4. Detect audit_seq rollback even when signed by a valid 2-of-3 quorum.
    let regressed_payload = CheckpointPayload {
        audit_seq: 11,
        audit_hash: "d".repeat(64),
        ..payload_2.clone()
    };
    let cp_rollback = sign_quorum(&regressed_payload, &[&witness_1, &witness_3])?;
    let rollback_err = quorum_verifier
        .verify_monotonic_progression(&cp_2, &cp_rollback)
        .expect_err("audit_seq rollback must fail");
    assert_eq!(
        rollback_err,
        QuorumRollbackError::Progression(RollbackError::AuditSeqRollback {
            previous: 12,
            candidate: 11,
        })
    );
    println!("rollback detected: {rollback_err}");

    // 5. Detect audit_hash equivocation at the same audit_seq.
    let equiv_payload = CheckpointPayload {
        audit_hash: "c".repeat(64),
        ..payload_2.clone()
    };
    let cp_equiv = sign_quorum(&equiv_payload, &[&witness_1, &witness_2])?;
    let equiv_err = quorum_verifier
        .verify_monotonic_progression(&cp_2, &cp_equiv)
        .expect_err("equivocation must fail");
    assert_eq!(
        equiv_err,
        QuorumRollbackError::Progression(RollbackError::AuditHashEquivocation { seq: 12 })
    );
    println!("equivocation detected: {equiv_err}");

    println!("checkpoint quorum rollback ok");
    Ok(())
}
