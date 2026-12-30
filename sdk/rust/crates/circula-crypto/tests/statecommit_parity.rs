//! Cross-language Go `internal/statecommit` <-> Rust `circula-crypto` bit-for-bit
//! parity suite, 28-vector CPS-013 `checkpoint-v1-vectors.json` conformance suite,
//! and adversarial negative controls.

use circula_crypto::checkpoint::{
    canonical_checkpoint_bytes, verify_monotonic_progression, CheckpointError, CheckpointPayload,
    CheckpointSigner, CheckpointVerifier, Ed25519CheckpointSigner, Ed25519PublicKey,
    Ed25519QuorumVerifier, MultiKeyCheckpointVerifier, QuorumCheckpoint, QuorumError,
    RollbackError, SignedCheckpoint,
};
use circula_crypto::commitment::{
    canonical_state_checkpoint_bytes, canonical_state_commitment_bytes, canonical_transition_bytes,
    compute_commitment_hash, compute_state_commitment, compute_transition_entries_digest,
    compute_transition_hash, sign_quorum_state_checkpoint, sign_state_checkpoint,
    verify_quorum_state_checkpoint, verify_quorum_state_checkpoint_progression,
    verify_snapshot_against_quorum_state_checkpoint, verify_snapshot_against_state_checkpoint,
    verify_state_checkpoint, verify_state_checkpoint_progression, verify_state_commitment,
    verify_transition, verify_transition_chain, AccountState, AuditAnchorPoint, CommitmentError,
    DomainContext, Ed25519StateCheckpointSigner, Ed25519StateCheckpointVerifier,
    Ed25519StateQuorumVerifier, EntryRecord, LedgerSnapshotInput, LedgerTransition,
    MultiKeyStateCheckpointVerifier, QuorumStateCheckpoint, SignedStateCheckpoint,
    StateCheckpointPayload, StateCheckpointVerifier, MAX_BALANCE, PROTOCOL_VERSION_V1,
};
use circula_crypto::merkle::{
    compute_consistency_proof, compute_inclusion_proof, hash_merkle_leaf, hash_merkle_node,
    merkle_root, verify_consistency_proof, verify_consistency_proof_against,
    verify_inclusion_proof, verify_inclusion_proof_against, EMPTY_MERKLE_ROOT,
    MERKLE_DOMAIN_ACCOUNT_V1, MERKLE_DOMAIN_AUDIT_V1, MERKLE_DOMAIN_ENTRY_V1,
};
use circula_crypto::secret::SecretKey32;
use serde::Deserialize;
use sha2::{Digest, Sha256};
use std::collections::BTreeMap;

/// Ed25519 prime subgroup order `L` (RFC 8032 §5.1), little-endian.
const ED25519_ORDER_L: [u8; 32] = [
    0xed, 0xd3, 0xf5, 0x5c, 0x1a, 0x63, 0x12, 0x58, 0xd6, 0x9c, 0xf7, 0xa2, 0xde, 0xf9, 0xde, 0x14,
    0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10,
];

fn audit_hash(tag: &str) -> String {
    let mut h = Sha256::new();
    h.update(b"audit:");
    h.update(tag.as_bytes());
    hex::encode(h.finalize())
}

fn go_test_leaves(n: usize) -> Vec<[u8; 32]> {
    (0..n)
        .map(|i| hash_merkle_leaf(MERKLE_DOMAIN_ENTRY_V1, &(i as u64).to_be_bytes()))
        .collect()
}

fn go_test_context() -> DomainContext {
    DomainContext {
        protocol_version: PROTOCOL_VERSION_V1.to_string(),
        instance_id: "inst-alpha.example.test".to_string(),
        network_id: "net-alpha".to_string(),
    }
}

fn go_active_snapshot() -> LedgerSnapshotInput {
    LedgerSnapshotInput {
        context: go_test_context(),
        ledger_seq: 2,
        accounts: vec![
            AccountState {
                account_id: "acct-sys".to_string(),
                is_system: true,
                balance: -500,
            },
            AccountState {
                account_id: "acct-alice".to_string(),
                is_system: false,
                balance: 300,
            },
            AccountState {
                account_id: "acct-bob".to_string(),
                is_system: false,
                balance: 200,
            },
        ],
        entries: vec![
            EntryRecord {
                entry_id: "ent-1d".to_string(),
                tx_id: "tx-1".to_string(),
                account_id: "acct-sys".to_string(),
                ledger_seq: 1,
                amount: -500,
                posted_at_ms: 1_700_000_001_000,
            },
            EntryRecord {
                entry_id: "ent-1c".to_string(),
                tx_id: "tx-1".to_string(),
                account_id: "acct-alice".to_string(),
                ledger_seq: 1,
                amount: 500,
                posted_at_ms: 1_700_000_001_000,
            },
            EntryRecord {
                entry_id: "ent-2d".to_string(),
                tx_id: "tx-2".to_string(),
                account_id: "acct-alice".to_string(),
                ledger_seq: 2,
                amount: -200,
                posted_at_ms: 1_700_000_002_000,
            },
            EntryRecord {
                entry_id: "ent-2c".to_string(),
                tx_id: "tx-2".to_string(),
                account_id: "acct-bob".to_string(),
                ledger_seq: 2,
                amount: 200,
                posted_at_ms: 1_700_000_002_000,
            },
        ],
        audit: vec![
            AuditAnchorPoint {
                seq: 1,
                hash: audit_hash("1"),
            },
            AuditAnchorPoint {
                seq: 2,
                hash: audit_hash("2"),
            },
            AuditAnchorPoint {
                seq: 3,
                hash: audit_hash("3"),
            },
        ],
    }
}

fn go_snap1() -> LedgerSnapshotInput {
    LedgerSnapshotInput {
        context: go_test_context(),
        ledger_seq: 1,
        accounts: vec![
            AccountState {
                account_id: "acct-sys".to_string(),
                is_system: true,
                balance: -500,
            },
            AccountState {
                account_id: "acct-alice".to_string(),
                is_system: false,
                balance: 500,
            },
            AccountState {
                account_id: "acct-bob".to_string(),
                is_system: false,
                balance: 0,
            },
        ],
        entries: vec![
            EntryRecord {
                entry_id: "ent-1d".to_string(),
                tx_id: "tx-1".to_string(),
                account_id: "acct-sys".to_string(),
                ledger_seq: 1,
                amount: -500,
                posted_at_ms: 1_700_000_001_000,
            },
            EntryRecord {
                entry_id: "ent-1c".to_string(),
                tx_id: "tx-1".to_string(),
                account_id: "acct-alice".to_string(),
                ledger_seq: 1,
                amount: 500,
                posted_at_ms: 1_700_000_001_000,
            },
        ],
        audit: vec![AuditAnchorPoint {
            seq: 1,
            hash: audit_hash("1"),
        }],
    }
}

// ============================================================================
// 1. Go internal/statecommit Merkle Parity
// ============================================================================

#[test]
fn go_parity_merkle_roots_and_domain_hashes() {
    assert_eq!(
        hex::encode(EMPTY_MERKLE_ROOT),
        "6b5abea95896564dac01f1b9affba1384ebc461a51f7378c07ad3f79384afcc1"
    );
    assert_eq!(
        hex::encode(hash_merkle_leaf(
            MERKLE_DOMAIN_ACCOUNT_V1,
            b"identical-payload"
        )),
        "55852bf4b37c6d3c0d91558108c4900da7b81dfec055c5cc7a7dc578ecd609d8"
    );
    assert_eq!(
        hex::encode(hash_merkle_leaf(
            MERKLE_DOMAIN_ENTRY_V1,
            b"identical-payload"
        )),
        "24ec2259e7c2a550f6581a1ea09dedd4a072d9625afe3488373878a4f55c6d49"
    );
    assert_eq!(
        hex::encode(hash_merkle_leaf(
            MERKLE_DOMAIN_AUDIT_V1,
            b"identical-payload"
        )),
        "7372fdb8b91c4f1adbe6876a00d25e535ee1fa90532107c99b1fa92376ea34e3"
    );
    let left: [u8; 32] = Sha256::digest(b"left").into();
    let right: [u8; 32] = Sha256::digest(b"right").into();
    assert_eq!(
        hex::encode(hash_merkle_node(&left, &right)),
        "09bda0c49344a4274d2202b56814924b5a20542fa05d321b5476b1cff86e4f1e"
    );

    let leaves33 = go_test_leaves(33);
    let expected_roots: &[(usize, &str)] = &[
        (
            0,
            "6b5abea95896564dac01f1b9affba1384ebc461a51f7378c07ad3f79384afcc1",
        ),
        (
            1,
            "bd4426f3da68c594b66ae72d656141f046ef9da903c24e6a0daa0198adc96887",
        ),
        (
            2,
            "1b47ef82dc787233a67cce6a8b1ce0f98a197f8d82f28d7281482a197ac9f674",
        ),
        (
            3,
            "358e674f03a6966f5b76a5c29282d0dcb50d52105a8fa3b8267d26ae334ba202",
        ),
        (
            4,
            "6757b839008f2714e1c77904e7a186f76b934ab64a8921ad591f85a7c23765cb",
        ),
        (
            5,
            "05bbf78785190b0d7af8a453ce97b8993cf0bf7bfd71544312473adbe15a5472",
        ),
        (
            6,
            "c714ca77a420afe43a6d71fc312da1289a07a3324795c67a7fade82ce79eadc1",
        ),
        (
            7,
            "fe0cfbb727a78e6aa3f139f1b0d4ae8ff76af99f8b3364ebefaf2d4c3d7b0b0c",
        ),
        (
            8,
            "8f85ac5e34bc337fe6e2d9746492e755a2af0c7b622d216757feafe9a63bf450",
        ),
        (
            9,
            "6da8748c7f820c1f80d6b113818c318d7e5cc670fa0b4112a176f10be8e22b6e",
        ),
        (
            11,
            "008f9685d9bcadbf971c048460b9b384d83f72f1a8864dabe860874b988241fc",
        ),
        (
            16,
            "6644d0adaa84bbacd4d03d1c73c78be848b027ee98b8ff18e5860135daef72d6",
        ),
        (
            17,
            "8dda2ff3adb292e0cf15f57caaa62fd9b7414a6bab6ff4eceab29adefa4d52c6",
        ),
        (
            33,
            "cde09ab72248c24609da11b126ce1caf027f5e4bffda4d78465a01e0b027d2af",
        ),
    ];
    for &(size, want) in expected_roots {
        assert_eq!(
            hex::encode(merkle_root(&leaves33[..size])),
            want,
            "merkle_root mismatch for size {size}"
        );
    }
}

#[test]
fn go_parity_merkle_inclusion_and_consistency_proofs() {
    let leaves33 = go_test_leaves(33);

    let inc_vectors: &[(usize, usize, &str, &str, &[&str])] = &[
        (
            1,
            0,
            "bd4426f3da68c594b66ae72d656141f046ef9da903c24e6a0daa0198adc96887",
            "bd4426f3da68c594b66ae72d656141f046ef9da903c24e6a0daa0198adc96887",
            &[],
        ),
        (
            7,
            0,
            "bd4426f3da68c594b66ae72d656141f046ef9da903c24e6a0daa0198adc96887",
            "fe0cfbb727a78e6aa3f139f1b0d4ae8ff76af99f8b3364ebefaf2d4c3d7b0b0c",
            &[
                "ca7cb9506d2c0dcd3bf8c0182afff35ee77f4a2de37ea0a97c2beb7d04382f99",
                "98d94f91f0c7845b5cdf91eb776664cfa51721c8380143b4407eef03db3b2e91",
                "8544bc84b9f188bd0abdf0746b13908955e695135fe8c5d75fc418fb9b66077b",
            ],
        ),
        (
            7,
            3,
            "c2999b52026d77b86c6e2ffcc389c52a0f46eed13c039e636d178dc0e6131fd5",
            "fe0cfbb727a78e6aa3f139f1b0d4ae8ff76af99f8b3364ebefaf2d4c3d7b0b0c",
            &[
                "af375cb3fbe40f2a5787595a93c43a9bfc43fa2f3188ffebc4a97d63b30b8172",
                "1b47ef82dc787233a67cce6a8b1ce0f98a197f8d82f28d7281482a197ac9f674",
                "8544bc84b9f188bd0abdf0746b13908955e695135fe8c5d75fc418fb9b66077b",
            ],
        ),
        (
            7,
            6,
            "e9b0aaae0888b642a5637c96c8454b75fa5811a41775f09999ead8da4c1ce7c0",
            "fe0cfbb727a78e6aa3f139f1b0d4ae8ff76af99f8b3364ebefaf2d4c3d7b0b0c",
            &[
                "851aec643737d7892e9966213cd0f5ca2f33bba42915142cabb7beccf06914c8",
                "6757b839008f2714e1c77904e7a186f76b934ab64a8921ad591f85a7c23765cb",
            ],
        ),
        (
            11,
            5,
            "477e7334be1d621fa4b60a292d63b7a621140d1c0baa19c38e3414cd5eca29e3",
            "008f9685d9bcadbf971c048460b9b384d83f72f1a8864dabe860874b988241fc",
            &[
                "540f785371bf69087a656a2188641f68e9f1b09f2763b3491faa20ccf32e3860",
                "2283e0694bc893fb3e524445acb9f2738b02bcb18bf606e3246348fc574f1d1a",
                "6757b839008f2714e1c77904e7a186f76b934ab64a8921ad591f85a7c23765cb",
                "53058df4cfea05aaa1dabf6e308a8d7c0125adec897f20d0029e110eabd528b8",
            ],
        ),
        (
            11,
            10,
            "67f65cb4f7bd2352cbfe3340796342f22318cac8883b87fccb6df212bdfc77bf",
            "008f9685d9bcadbf971c048460b9b384d83f72f1a8864dabe860874b988241fc",
            &[
                "66808446c9a89c54847c8fab19d080ed344463a6f3146a6ac58537165946c456",
                "8f85ac5e34bc337fe6e2d9746492e755a2af0c7b622d216757feafe9a63bf450",
            ],
        ),
    ];

    for &(size, idx, want_leaf, want_root, want_path) in inc_vectors {
        let proof = compute_inclusion_proof(&leaves33[..size], idx).expect("inclusion");
        assert_eq!(proof.tree_size, size as u64);
        assert_eq!(proof.leaf_index, idx as u64);
        assert_eq!(hex::encode(proof.leaf_hash), want_leaf);
        let got_path: Vec<String> = proof.audit_path.iter().map(hex::encode).collect();
        let expected_path: Vec<String> = want_path.iter().map(|s| (*s).to_string()).collect();
        assert_eq!(got_path, expected_path, "audit_path ({size}, {idx})");
        let root = merkle_root(&leaves33[..size]);
        assert_eq!(hex::encode(root), want_root);
        assert_eq!(verify_inclusion_proof(&proof, &root), Ok(()));
        assert_eq!(
            verify_inclusion_proof_against(&proof, size as u64, &root),
            Ok(())
        );
    }

    let cons_vectors: &[(usize, usize, &str, &str, &[&str])] = &[
        (
            0,
            0,
            "6b5abea95896564dac01f1b9affba1384ebc461a51f7378c07ad3f79384afcc1",
            "6b5abea95896564dac01f1b9affba1384ebc461a51f7378c07ad3f79384afcc1",
            &[],
        ),
        (
            0,
            7,
            "6b5abea95896564dac01f1b9affba1384ebc461a51f7378c07ad3f79384afcc1",
            "fe0cfbb727a78e6aa3f139f1b0d4ae8ff76af99f8b3364ebefaf2d4c3d7b0b0c",
            &[],
        ),
        (
            3,
            7,
            "358e674f03a6966f5b76a5c29282d0dcb50d52105a8fa3b8267d26ae334ba202",
            "fe0cfbb727a78e6aa3f139f1b0d4ae8ff76af99f8b3364ebefaf2d4c3d7b0b0c",
            &[
                "af375cb3fbe40f2a5787595a93c43a9bfc43fa2f3188ffebc4a97d63b30b8172",
                "c2999b52026d77b86c6e2ffcc389c52a0f46eed13c039e636d178dc0e6131fd5",
                "1b47ef82dc787233a67cce6a8b1ce0f98a197f8d82f28d7281482a197ac9f674",
                "8544bc84b9f188bd0abdf0746b13908955e695135fe8c5d75fc418fb9b66077b",
            ],
        ),
        (
            4,
            7,
            "6757b839008f2714e1c77904e7a186f76b934ab64a8921ad591f85a7c23765cb",
            "fe0cfbb727a78e6aa3f139f1b0d4ae8ff76af99f8b3364ebefaf2d4c3d7b0b0c",
            &["8544bc84b9f188bd0abdf0746b13908955e695135fe8c5d75fc418fb9b66077b"],
        ),
        (
            6,
            7,
            "c714ca77a420afe43a6d71fc312da1289a07a3324795c67a7fade82ce79eadc1",
            "fe0cfbb727a78e6aa3f139f1b0d4ae8ff76af99f8b3364ebefaf2d4c3d7b0b0c",
            &[
                "851aec643737d7892e9966213cd0f5ca2f33bba42915142cabb7beccf06914c8",
                "e9b0aaae0888b642a5637c96c8454b75fa5811a41775f09999ead8da4c1ce7c0",
                "6757b839008f2714e1c77904e7a186f76b934ab64a8921ad591f85a7c23765cb",
            ],
        ),
        (
            7,
            7,
            "fe0cfbb727a78e6aa3f139f1b0d4ae8ff76af99f8b3364ebefaf2d4c3d7b0b0c",
            "fe0cfbb727a78e6aa3f139f1b0d4ae8ff76af99f8b3364ebefaf2d4c3d7b0b0c",
            &[],
        ),
        (
            6,
            10,
            "c714ca77a420afe43a6d71fc312da1289a07a3324795c67a7fade82ce79eadc1",
            "cd0d26fe52af094d29b4b71ab14e8af0436267662acb54c1f8a827abc0845d21",
            &[
                "851aec643737d7892e9966213cd0f5ca2f33bba42915142cabb7beccf06914c8",
                "2283e0694bc893fb3e524445acb9f2738b02bcb18bf606e3246348fc574f1d1a",
                "6757b839008f2714e1c77904e7a186f76b934ab64a8921ad591f85a7c23765cb",
                "66808446c9a89c54847c8fab19d080ed344463a6f3146a6ac58537165946c456",
            ],
        ),
        (
            9,
            17,
            "6da8748c7f820c1f80d6b113818c318d7e5cc670fa0b4112a176f10be8e22b6e",
            "8dda2ff3adb292e0cf15f57caaa62fd9b7414a6bab6ff4eceab29adefa4d52c6",
            &[
                "402df90f6b49cee71c51594f65d192290008bb0a7e6ee6c494846ceea26a4a6b",
                "b757b4436c9966d8a306efa3e8d9b96a7e46861674ba97a4fb34c01d1cd94ee3",
                "0709d2536c1ced82a7a0005840300bf0c416458ad8adb2e976d9e600e130e83d",
                "f57bd00f623ac17f8babc592535c4dcbb1e3358333837a690681343cb321cf78",
                "8f85ac5e34bc337fe6e2d9746492e755a2af0c7b622d216757feafe9a63bf450",
                "cd587fe345e778066422a4d755d083e755c49df74d5e03179349cd38a5cbb7a3",
            ],
        ),
    ];

    for &(old_size, new_size, want_old, want_new, want_path) in cons_vectors {
        let proof = compute_consistency_proof(&leaves33[..new_size], old_size).expect("cons");
        assert_eq!(hex::encode(proof.old_root), want_old);
        assert_eq!(hex::encode(proof.new_root), want_new);
        let got_path: Vec<String> = proof.proof_path.iter().map(hex::encode).collect();
        let expected_path: Vec<String> = want_path.iter().map(|s| (*s).to_string()).collect();
        assert_eq!(
            got_path, expected_path,
            "proof_path ({old_size} -> {new_size})"
        );
        assert_eq!(verify_consistency_proof(&proof), Ok(()));
        assert_eq!(
            verify_consistency_proof_against(
                &proof,
                old_size as u64,
                new_size as u64,
                &proof.old_root,
                &proof.new_root,
            ),
            Ok(())
        );
    }
}

// ============================================================================
// 2. Go internal/statecommit StateCommitment & Leaf Hash Parity
// ============================================================================

#[test]
fn go_parity_leaf_hashes_and_state_commitments() {
    let active = go_active_snapshot();

    // Leaf hashes & order-independent transition entries digest.
    assert_eq!(
        hex::encode(circula_crypto::commitment::hash_account_leaf(
            &active.accounts[0]
        )),
        "175a2ad16ca1ff214d6d6662360a98c35cd51bbcecf11c341628f9a13e752957"
    );
    assert_eq!(
        hex::encode(circula_crypto::commitment::hash_account_leaf(
            &active.accounts[1]
        )),
        "398ad0d1866d3340f6bb7208e8dfe46d73290de702f0ddb280a2810eefa33dfc"
    );
    assert_eq!(
        hex::encode(circula_crypto::commitment::hash_entry_leaf(
            &active.entries[0]
        )),
        "50ade40456fcfba510b1a35926efd67fbe514c63b0debdb925c19c176dd3ec47"
    );
    assert_eq!(
        hex::encode(circula_crypto::commitment::hash_entry_leaf(
            &active.entries[1]
        )),
        "cc406156d04ff8795aa946c53e517bc4e02ea0f00587c093bd0ba61df0e453ea"
    );
    assert_eq!(
        hex::encode(circula_crypto::commitment::hash_audit_leaf(
            &active.audit[0]
        )),
        "c280b69c9bf57ba6733477e87f4dfb647dd421e066dd99eb5ab52ca5d7649822"
    );
    let tx1_digest =
        compute_transition_entries_digest(&active.entries[0], &active.entries[1]).unwrap();
    let tx1_digest_rev =
        compute_transition_entries_digest(&active.entries[1], &active.entries[0]).unwrap();
    assert_eq!(tx1_digest, tx1_digest_rev);
    assert_eq!(
        tx1_digest,
        "54584b3e8162445fef985d49b8bb694df04e4b05b90bb8d0a4e789a9fa1eaada"
    );

    // Genesis empty commitment.
    let genesis = LedgerSnapshotInput {
        context: go_test_context(),
        ledger_seq: 0,
        accounts: Vec::new(),
        entries: Vec::new(),
        audit: Vec::new(),
    };
    let gen_c = compute_state_commitment(&genesis).unwrap();
    assert_eq!(
        hex::encode(canonical_state_commitment_bytes(&gen_c)),
        "63697263756c612e73746174652e636f6d6d69746d656e742e76310a\
         0000000000000005312e302e30\
         0000000000000017696e73742d616c7068612e6578616d706c652e74657374\
         00000000000000096e65742d616c706861\
         00000000000000000000000000000000000000000000000000000000000000000000000000000000\
         000000000000004036623561626561393538393635363464616330316631623961666662613133383465626334363161353166373337386330376164336637393338346166636331\
         000000000000004036623561626561393538393635363464616330316631623961666662613133383465626334363161353166373337386330376164336637393338346166636331\
         000000000000004036623561626561393538393635363464616330316631623961666662613133383465626334363161353166373337386330376164336637393338346166636331"
    );
    assert_eq!(
        gen_c.commitment_hash,
        "3071b8010f7c1243478d1ead2836987d40d548d3565bbb9394110d7d10b09372"
    );

    // Active snapshot commitment.
    let active_c = compute_state_commitment(&active).unwrap();
    assert_eq!(
        active_c.audit_hash,
        "26b63c1451e512204d0530061cb0ae400d4013fabe7e535c88688c583a84d705"
    );
    assert_eq!(
        active_c.accounts_root,
        "a891d8f066e18410a2a469670284af1da656997d51390bc13a9a1c39af2d42a1"
    );
    assert_eq!(
        active_c.entries_root,
        "a95c216e7bcc34496986c4c401d1aefb864d736c20d9670ccb48af5fb28f383b"
    );
    assert_eq!(
        active_c.audit_root,
        "0015caa32d7d35d714ea071f33b592e5c574e6331edff10428347063d3e71aef"
    );
    assert_eq!(
        active_c.commitment_hash,
        "7b507ea4b1633fe856fefd408e3a17b71ff98d4e498db8398a1735a0bd64fd5b"
    );
    assert_eq!(
        hex::encode(canonical_state_commitment_bytes(&active_c)),
        "63697263756c612e73746174652e636f6d6d69746d656e742e76310a\
         0000000000000005312e302e30\
         0000000000000017696e73742d616c7068612e6578616d706c652e74657374\
         00000000000000096e65742d616c706861\
         00000000000000020000000000000003\
         000000000000004032366236336331343531653531323230346430353330303631636230616534303064343031336661626537653533356338383638386335383361383464373035\
         00000000000000030000000000000004\
         000000000000004061383931643866303636653138343130613261343639363730323834616631646136353639393764353133393062633133613961316333396166326434326131\
         000000000000004061393563323136653762636333343439363938366334633430316431616566623836346437333663323064393637306363623438616635666232386633383362\
         000000000000004030303135636161333264376433356437313465613037316633336235393265356335373465363333316564666631303432383334373036336433653731616566"
    );

    // Large-balance snapshot (sum of positive balances > i64::MAX, exact i128 == Go big.Int).
    let half_max = MAX_BALANCE / 2;
    let large = LedgerSnapshotInput {
        context: go_test_context(),
        ledger_seq: 4,
        accounts: vec![
            AccountState {
                account_id: "acct-sys".to_string(),
                is_system: true,
                balance: -MAX_BALANCE,
            },
            AccountState {
                account_id: "acct-neg".to_string(),
                is_system: false,
                balance: -MAX_BALANCE,
            },
            AccountState {
                account_id: "acct-pos-1".to_string(),
                is_system: false,
                balance: MAX_BALANCE,
            },
            AccountState {
                account_id: "acct-pos-2".to_string(),
                is_system: false,
                balance: MAX_BALANCE,
            },
        ],
        entries: vec![
            EntryRecord {
                entry_id: "e1a".to_string(),
                tx_id: "t1".to_string(),
                account_id: "acct-sys".to_string(),
                ledger_seq: 1,
                amount: -half_max,
                posted_at_ms: 1,
            },
            EntryRecord {
                entry_id: "e1b".to_string(),
                tx_id: "t1".to_string(),
                account_id: "acct-pos-1".to_string(),
                ledger_seq: 1,
                amount: half_max,
                posted_at_ms: 1,
            },
            EntryRecord {
                entry_id: "e2a".to_string(),
                tx_id: "t2".to_string(),
                account_id: "acct-sys".to_string(),
                ledger_seq: 2,
                amount: -half_max,
                posted_at_ms: 2,
            },
            EntryRecord {
                entry_id: "e2b".to_string(),
                tx_id: "t2".to_string(),
                account_id: "acct-pos-1".to_string(),
                ledger_seq: 2,
                amount: half_max,
                posted_at_ms: 2,
            },
            EntryRecord {
                entry_id: "e3a".to_string(),
                tx_id: "t3".to_string(),
                account_id: "acct-neg".to_string(),
                ledger_seq: 3,
                amount: -half_max,
                posted_at_ms: 3,
            },
            EntryRecord {
                entry_id: "e3b".to_string(),
                tx_id: "t3".to_string(),
                account_id: "acct-pos-2".to_string(),
                ledger_seq: 3,
                amount: half_max,
                posted_at_ms: 3,
            },
            EntryRecord {
                entry_id: "e4a".to_string(),
                tx_id: "t4".to_string(),
                account_id: "acct-neg".to_string(),
                ledger_seq: 4,
                amount: -half_max,
                posted_at_ms: 4,
            },
            EntryRecord {
                entry_id: "e4b".to_string(),
                tx_id: "t4".to_string(),
                account_id: "acct-pos-2".to_string(),
                ledger_seq: 4,
                amount: half_max,
                posted_at_ms: 4,
            },
        ],
        audit: Vec::new(),
    };
    let large_c = compute_state_commitment(&large).unwrap();
    assert_eq!(
        large_c.accounts_root,
        "eaf650cec93324409b2bba082511020f21a62ec077da82e1e29c8831bc18159b"
    );
    assert_eq!(
        large_c.entries_root,
        "ecab2788a19f13395fb87c8959a759aeec402470c6a94f9d4fb12b801455b441"
    );
    assert_eq!(
        large_c.commitment_hash,
        "d86ff78efd2f2f13145e40da46f5bac35a228cb748f24e7375ee52d1da661b8a"
    );

    // Platform-wide scope (network_id = "").
    let platform = LedgerSnapshotInput {
        context: DomainContext {
            protocol_version: PROTOCOL_VERSION_V1.to_string(),
            instance_id: "inst-alpha.example.test".to_string(),
            network_id: String::new(),
        },
        ledger_seq: 0,
        accounts: Vec::new(),
        entries: Vec::new(),
        audit: vec![AuditAnchorPoint {
            seq: 1,
            hash: audit_hash("p1"),
        }],
    };
    let plat_c = compute_state_commitment(&platform).unwrap();
    assert_eq!(
        plat_c.audit_root,
        "38f7898d2d53105f16660837ea2972e825b226237589f0d1e47cc07c1e1fb4ed"
    );
    assert_eq!(
        plat_c.commitment_hash,
        "5959562b04615ab3c3e278bf4e1fd88878634ea9d22e123f0f77afc8e7f57e14"
    );
}

// ============================================================================
// 3. Go internal/statecommit LedgerTransition Chain Parity
// ============================================================================

fn build_go_transition_chain() -> (String, DomainContext, Vec<LedgerTransition>) {
    let ctx = go_test_context();
    let mut accounts = vec![
        AccountState {
            account_id: "acct-sys".to_string(),
            is_system: true,
            balance: 0,
        },
        AccountState {
            account_id: "acct-alice".to_string(),
            is_system: false,
            balance: 0,
        },
        AccountState {
            account_id: "acct-bob".to_string(),
            is_system: false,
            balance: 0,
        },
    ];
    let mut entries = Vec::new();
    let mut audit = Vec::new();

    let mut prev = compute_state_commitment(&LedgerSnapshotInput {
        context: ctx.clone(),
        ledger_seq: 0,
        accounts: accounts.clone(),
        entries: Vec::new(),
        audit: Vec::new(),
    })
    .unwrap();
    let genesis_hash = prev.commitment_hash.clone();

    let steps = [
        ("tx-1", "grant", "acct-sys", "acct-alice", 1000i64, true),
        ("tx-2", "trade", "acct-alice", "acct-bob", 250i64, true),
        ("tx-3", "trade", "acct-bob", "acct-alice", 100i64, false),
        ("tx-4", "trade", "acct-alice", "acct-bob", 50i64, true),
    ];

    let mut chain = Vec::new();
    for (idx, &(tx_id, tx_kind, payer, payee, amount, add_audit)) in steps.iter().enumerate() {
        let seq = (idx as i64) + 1;
        let e1 = EntryRecord {
            entry_id: format!("e-{seq}-d"),
            tx_id: tx_id.to_string(),
            account_id: payer.to_string(),
            ledger_seq: seq,
            amount: -amount,
            posted_at_ms: 1_700_000_000_000 + seq * 1_000,
        };
        let e2 = EntryRecord {
            entry_id: format!("e-{seq}-c"),
            tx_id: tx_id.to_string(),
            account_id: payee.to_string(),
            ledger_seq: seq,
            amount,
            posted_at_ms: 1_700_000_000_000 + seq * 1_000,
        };
        entries.push(e1.clone());
        entries.push(e2.clone());
        for a in &mut accounts {
            if a.account_id == payer {
                a.balance -= amount;
            }
            if a.account_id == payee {
                a.balance += amount;
            }
        }
        if add_audit {
            audit.push(AuditAnchorPoint {
                seq: (audit.len() as i64) + 1,
                hash: audit_hash(&format!("step-{seq}")),
            });
        }

        let next = compute_state_commitment(&LedgerSnapshotInput {
            context: ctx.clone(),
            ledger_seq: seq,
            accounts: accounts.clone(),
            entries: entries.clone(),
            audit: audit.clone(),
        })
        .unwrap();
        let entries_digest = compute_transition_entries_digest(&e1, &e2).unwrap();

        let mut tr = LedgerTransition {
            context: ctx.clone(),
            prev_commitment_hash: prev.commitment_hash.clone(),
            next_commitment_hash: next.commitment_hash.clone(),
            tx_id: tx_id.to_string(),
            tx_kind: tx_kind.to_string(),
            ledger_seq: seq,
            payer_account_id: payer.to_string(),
            payee_account_id: payee.to_string(),
            amount,
            entries_digest,
            audit_seq: next.audit_seq,
            audit_hash: next.audit_hash.clone(),
            transition_hash: String::new(),
        };
        tr.transition_hash = compute_transition_hash(&tr);
        chain.push(tr);
        prev = next;
    }

    (genesis_hash, ctx, chain)
}

#[test]
fn go_parity_transition_chain_hashes_and_canonical_bytes() {
    let (genesis_hash, ctx, chain) = build_go_transition_chain();
    assert_eq!(
        genesis_hash,
        "bc0869b219149f962cddfeaa31ad9896672c144b9a5d70c9b14d6236959e8ba1"
    );

    let expected: &[(&str, &str, &str, &str)] = &[
        (
            "bc0869b219149f962cddfeaa31ad9896672c144b9a5d70c9b14d6236959e8ba1",
            "3cb4d54a2c32994c78a5d7144024e474e57448ff32157c8fde4e1f26127473df",
            "e493a47a89e6d6d170b2bfcc6f8ddb4e3064f4a6d13f39955cc5fa57e9c9dbeb",
            "b7e145006ebadfcac56f93d677a4300d6caa2a13f69ad80588e65d7c10d21e61",
        ),
        (
            "3cb4d54a2c32994c78a5d7144024e474e57448ff32157c8fde4e1f26127473df",
            "4879cc076243ff4d668cf3d558b19d0cf7439afb3c18556c525cb3339d4234d9",
            "dfa3682a36b5e879fdb39729e9f3913f48bddb028ff217da4bab2a664f107565",
            "09a2862c80f0824b0ec6fa6ea0167dde3197c6d04679709960e5bb3df039462e",
        ),
        (
            "4879cc076243ff4d668cf3d558b19d0cf7439afb3c18556c525cb3339d4234d9",
            "1afa317ca425a75896fb8178d24a9dd1de57e446d67d3ebb0b50937eb919685b",
            "18959ec80ed7117ff37d96a226cc4bbd8384b88ee06bf6aa54e907ba2d9e3e44",
            "33958892a98fa8196b78e749369eae787c3ad6b2dd3c6f4d9658dfe92d511556",
        ),
        (
            "1afa317ca425a75896fb8178d24a9dd1de57e446d67d3ebb0b50937eb919685b",
            "956cc60c2486b625416ffe853b042852d26c6fb6bcb5446a9b5f0580b256e49e",
            "d6196f4affacba5709fb62ed8ee827575987bc5acdfe22c76cff172dd91a6df9",
            "df6bde2af2855aa9b0932ce99490ad115de6700dd07aceb36c3f467d496e1383",
        ),
    ];

    for (i, (tr, &(prev_h, next_h, ent_d, tr_h))) in chain.iter().zip(expected).enumerate() {
        assert_eq!(tr.prev_commitment_hash, prev_h, "step {i} prev");
        assert_eq!(tr.next_commitment_hash, next_h, "step {i} next");
        assert_eq!(tr.entries_digest, ent_d, "step {i} entries_digest");
        assert_eq!(tr.transition_hash, tr_h, "step {i} transition_hash");
        assert_eq!(verify_transition(tr, &ctx, prev_h), Ok(()));
    }

    assert_eq!(
        hex::encode(canonical_transition_bytes(&chain[0])),
        "63697263756c612e6c65646765722e7472616e736974696f6e2e76310a\
         0000000000000005312e302e30\
         0000000000000017696e73742d616c7068612e6578616d706c652e74657374\
         00000000000000096e65742d616c706861\
         000000000000004062633038363962323139313439663936326364646665616133316164393839363637326331343462396135643730633962313464363233363935396538626131\
         000000000000004033636234643534613263333239393463373861356437313434303234653437346535373434386666333231353763386664653465316632363132373437336466\
         000000000000000474782d31\
         00000000000000056772616e74\
         0000000000000001\
         0000000000000008616363742d737973\
         000000000000000a616363742d616c696365\
         00000000000003e8\
         000000000000004065343933613437613839653664366431373062326266636336663864646234653330363466346136643133663339393535636335666135376539633964626562\
         0000000000000001\
         000000000000004033363530323366333433613638653734656138306662356431333535646266356165616433336166356264373363306234363363396634623132646534336562"
    );

    assert_eq!(verify_transition_chain(&genesis_hash, &ctx, &[]), Ok(()));
    assert_eq!(verify_transition_chain(&genesis_hash, &ctx, &chain), Ok(()));
}

// ============================================================================
// 4. Go internal/statecommit StateCheckpoint Ed25519 & Quorum Parity
// ============================================================================

#[test]
fn go_parity_state_checkpoints_ed25519_and_quorum() {
    let w1 = Ed25519StateCheckpointSigner::from_seed_with_id(
        SecretKey32::from_bytes([0x11; 32]),
        "witness-1",
    )
    .unwrap();
    let w2 = Ed25519StateCheckpointSigner::from_seed_with_id(
        SecretKey32::from_bytes([0x22; 32]),
        "witness-2",
    )
    .unwrap();
    let w3 = Ed25519StateCheckpointSigner::from_seed_with_id(
        SecretKey32::from_bytes([0x33; 32]),
        "witness-3",
    )
    .unwrap();

    assert_eq!(
        w1.public_key().to_hex(),
        "d04ab232742bb4ab3a1368bd4615e4e6d0224ab71a016baf8520a332c9778737"
    );
    assert_eq!(
        w2.public_key().to_hex(),
        "a09aa5f47a6759802ff955f8dc2d2a14a5c99d23be97f864127ff9383455a4f0"
    );
    assert_eq!(
        w3.public_key().to_hex(),
        "17cb79fb2b4120f2b1ec65e4198d6e08b28e813feb01e4a400839b85e18080ce"
    );

    let snap1 = go_snap1();
    let snap2 = go_active_snapshot();
    let c1 = compute_state_commitment(&snap1).unwrap();
    let c2 = compute_state_commitment(&snap2).unwrap();
    let sp1 = StateCheckpointPayload::new(&c1, 1, 1_700_000_001_000).unwrap();
    let sp2 = StateCheckpointPayload::new(&c2, 2, 1_700_000_002_000).unwrap();

    assert_eq!(
        hex::encode(canonical_state_checkpoint_bytes(&sp1)),
        "63697263756c612e73746174652e636865636b706f696e742e76310a\
         0000000000000005312e302e30\
         0000000000000017696e73742d616c7068612e6578616d706c652e74657374\
         00000000000000096e65742d616c706861\
         00000000000000010000000000000001\
         000000000000004038383238393933623237616465613933343634383863366634336665616633356433306562383365633536306635366238316334343336633661653564303937\
         00000000000000010000018bcfe56be800000000000000030000000000000002\
         000000000000004065373465353431386634633432623738363062333234616361616163306531393866346537383330636238653936633537313436313635316630393132353739\
         000000000000004035343538346233653831363234343566656639383564343962386262363934646630346534623035623930626238643061346537383961396661316561616461\
         000000000000004063323830623639633962663537626136373333343737653837663464666236343764643432316530363664643939656235616235326361356437363439383232\
         000000000000004066653563653733653765306363313563303866363337313935313733646134353561613531623936326631363737323761306134383130373431623730313961"
    );
    assert_eq!(
        hex::encode(canonical_state_checkpoint_bytes(&sp2)),
        "63697263756c612e73746174652e636865636b706f696e742e76310a\
         0000000000000005312e302e30\
         0000000000000017696e73742d616c7068612e6578616d706c652e74657374\
         00000000000000096e65742d616c706861\
         00000000000000020000000000000003\
         000000000000004032366236336331343531653531323230346430353330303631636230616534303064343031336661626537653533356338383638386335383361383464373035\
         00000000000000020000018bcfe56fd000000000000000030000000000000004\
         000000000000004061383931643866303636653138343130613261343639363730323834616631646136353639393764353133393062633133613961316333396166326434326131\
         000000000000004061393563323136653762636333343439363938366334633430316431616566623836346437333663323064393637306363623438616635666232386633383362\
         000000000000004030303135636161333264376433356437313465613037316633336235393265356335373465363333316564666631303432383334373036336433653731616566\
         000000000000004037623530376561346231363333666538353666656664343038653361313762373166663938643465343938646238333938613137333561306264363466643562"
    );

    // Exact RFC 8032 Ed25519 signature hexes produced by Go statecommit.
    let s1w1 = sign_state_checkpoint(&w1, &sp1).unwrap();
    let s1w2 = sign_state_checkpoint(&w2, &sp1).unwrap();
    let s2w1 = sign_state_checkpoint(&w1, &sp2).unwrap();
    let s2w2 = sign_state_checkpoint(&w2, &sp2).unwrap();
    let s2w3 = sign_state_checkpoint(&w3, &sp2).unwrap();

    assert_eq!(
        s1w1.signature_hex,
        "414858d85a9d54538f1c1ac75358c7e60e4a67d9ea481796ac54d5f9c57fd92c5226784538065a53bea29cb09a1dbd190eec08ff34ec4881714146e3c4c97d04"
    );
    assert_eq!(
        s1w2.signature_hex,
        "e2ee8781d522a82354fa590531c8e5ec1c3a0adfd0eb40cdddb26047f06f6831ee992834c2d2f421117ec46ccf2c252a2cafa102b5ac81d1742b5468459b8202"
    );
    assert_eq!(
        s2w1.signature_hex,
        "c1cadb6f8ea79dbbd91302376f72c2669bbffcbfdc28cd793bcd51d3bd9d18cae7854495eb0047bd6a1b1ccc1fc00f42e903fd6e617c10f1acad9f189d2c510d"
    );
    assert_eq!(
        s2w2.signature_hex,
        "adc307e1ba8f22226a2298ae6ee044b0adbc8221e451862da7aa979894a394dbda53eb66bd25fe1d64a565bcd672ea642c17b66bff2d061af5b679e6861c1b0f"
    );
    assert_eq!(
        s2w3.signature_hex,
        "01f160cf306944ea4d8793f04807151ad0cd00d1d3c5c47a947605f1700b6417a473b1c7460f7c0cbf58cbd074aa7f4569f6cafafb313d46b1be3d4ecf537500"
    );

    // JSON wire compatibility with Go SignedStateCheckpoint JSON output.
    let go_json = r#"{
      "payload": {
        "context": {
          "protocol_version": "1.0.0",
          "instance_id": "inst-alpha.example.test",
          "network_id": "net-alpha"
        },
        "ledger_seq": 1,
        "audit_seq": 1,
        "audit_hash": "8828993b27adea9346488c6f43feaf35d30eb83ec560f56b81c4436c6ae5d097",
        "backup_seq": 1,
        "created_at_ms": 1700000001000,
        "account_count": 3,
        "entry_count": 2,
        "accounts_root": "e74e5418f4c42b7860b324acaaac0e198f4e7830cb8e96c571461651f0912579",
        "entries_root": "54584b3e8162445fef985d49b8bb694df04e4b05b90bb8d0a4e789a9fa1eaada",
        "audit_root": "c280b69c9bf57ba6733477e87f4dfb647dd421e066dd99eb5ab52ca5d7649822",
        "commitment_hash": "fe5ce73e7e0cc15c08f637195173da455aa51b962f167727a0a4810741b7019a"
      },
      "signer_id": "witness-1",
      "signature_hex": "414858d85a9d54538f1c1ac75358c7e60e4a67d9ea481796ac54d5f9c57fd92c5226784538065a53bea29cb09a1dbd190eec08ff34ec4881714146e3c4c97d04"
    }"#;
    let parsed_go: SignedStateCheckpoint = serde_json::from_str(go_json).expect("parse Go JSON");
    assert_eq!(parsed_go, s1w1);
    assert_eq!(verify_state_checkpoint(&parsed_go, &w1.verifier()), Ok(()));
    assert_eq!(
        verify_snapshot_against_state_checkpoint(&snap1, &parsed_go, &w1.verifier()),
        Ok(())
    );
    assert_eq!(
        verify_state_checkpoint_progression(&parsed_go, &s2w1, &w1.verifier()),
        Ok(())
    );

    // Multi-key rotation verifier & 2-of-3 quorum verifier.
    let mut ring = MultiKeyStateCheckpointVerifier::new();
    ring.try_insert("witness-1", w1.public_key()).unwrap();
    ring.try_insert("witness-2", w2.public_key()).unwrap();
    assert_eq!(
        verify_state_checkpoint_progression(&s1w1, &s2w2, &ring),
        Ok(())
    );

    let quorum = Ed25519StateQuorumVerifier::new(
        [
            ("witness-1".to_string(), w1.public_key()),
            ("witness-2".to_string(), w2.public_key()),
            ("witness-3".to_string(), w3.public_key()),
        ],
        2,
    )
    .unwrap();
    let mut q1 = QuorumStateCheckpoint::new(sp1.clone());
    q1.push_signed(&s1w1).unwrap();
    q1.push_signed(&s1w2).unwrap();
    let q2 = sign_quorum_state_checkpoint(&[&w2, &w3], &sp2).unwrap();
    assert_eq!(
        verify_quorum_state_checkpoint(&q1, &quorum)
            .unwrap()
            .verified_signers,
        vec!["witness-1", "witness-2"]
    );
    assert_eq!(
        verify_quorum_state_checkpoint_progression(&q1, &q2, &quorum),
        Ok(())
    );
    assert!(verify_snapshot_against_quorum_state_checkpoint(&snap2, &q2, &quorum).is_ok());

    // Cross-domain separation: a valid circula.checkpoint.v1 signature cannot verify
    // as a circula.state.checkpoint.v1 SignedStateCheckpoint.
    let cp_signer = Ed25519CheckpointSigner::from_seed_with_id(
        SecretKey32::from_bytes([0x11; 32]),
        "witness-1",
    )
    .unwrap();
    let cp_sig = cp_signer
        .sign_checkpoint(&CheckpointPayload {
            network_id: sp1.context.network_id.clone(),
            audit_seq: sp1.audit_seq,
            audit_hash: sp1.audit_hash.clone(),
            ledger_seq: sp1.ledger_seq,
            backup_seq: sp1.backup_seq,
            created_at_ms: sp1.created_at_ms,
        })
        .unwrap();
    let cross_domain = SignedStateCheckpoint {
        payload: sp1,
        signer_id: cp_sig.signer_id,
        signature_hex: cp_sig.signature_hex,
    };
    assert_eq!(
        verify_state_checkpoint(&cross_domain, &w1.verifier()),
        Err(CommitmentError::SignatureFailed(
            CheckpointError::InvalidSignature
        ))
    );
}

// ============================================================================
// 5. All 28 Vectors from docs/protocols/checkpoint-v1-vectors.json (inline)
// ============================================================================

const CHECKPOINT_V1_VECTORS_JSON: &str = r#"{
  "signers": [
    {
      "signer_id": "witness-01",
      "trusted": true,
      "seed_hex": "0101010101010101010101010101010101010101010101010101010101010101",
      "public_key_hex": "8a88e3dd7409f195fd52db2d3cba5d72ca6709bf1d94121bf3748801b40f6f5c"
    },
    {
      "signer_id": "witness-02",
      "trusted": true,
      "seed_hex": "0202020202020202020202020202020202020202020202020202020202020202",
      "public_key_hex": "8139770ea87d175f56a35466c34c7ecccb8d8a91b4ee37a25df60f5b8fc9b394"
    },
    {
      "signer_id": "witness-03",
      "trusted": true,
      "seed_hex": "0303030303030303030303030303030303030303030303030303030303030303",
      "public_key_hex": "ed4928c628d1c2c6eae90338905995612959273a5c63f93636c14614ac8737d1"
    },
    {
      "signer_id": "rogue-witness",
      "trusted": false,
      "seed_hex": "9999999999999999999999999999999999999999999999999999999999999999",
      "public_key_hex": "332ebe8d27cb7323b3a401c1c13b5dd64bccc0e10ecda1c2b5d11a03779a85e5"
    }
  ],
  "preimage_vectors": [
    {
      "id": "preimage-genesis-network",
      "payload": {
        "network_id": "01950000-0000-7000-8000-000000000010",
        "audit_seq": 0,
        "audit_hash": "",
        "ledger_seq": 0,
        "backup_seq": 0,
        "created_at_ms": 1765843200000
      },
      "canonical_preimage_hex": "63697263756c612e636865636b706f696e742e76310a000000000000002430313935303030302d303030302d373030302d383030302d30303030303030303030313000000000000000000000000000000000000000000000000000000000000000000000019b2474e800"
    },
    {
      "id": "preimage-network-seq42",
      "payload": {
        "network_id": "01950000-0000-7000-8000-000000000010",
        "audit_seq": 42,
        "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
        "ledger_seq": 17,
        "backup_seq": 12,
        "created_at_ms": 1765886400000
      },
      "canonical_preimage_hex": "63697263756c612e636865636b706f696e742e76310a000000000000002430313935303030302d303030302d373030302d383030302d303030303030303030303130000000000000002a0000000000000040333463653864393866623338623831643532376237343537393461353635373662653265616637376234653233636539333936316231333239313137636532630000000000000011000000000000000c0000019b27081600"
    },
    {
      "id": "preimage-platform-scope",
      "payload": {
        "network_id": "",
        "audit_seq": 5,
        "audit_hash": "1111111111111111111111111111111111111111111111111111111111111111",
        "ledger_seq": 0,
        "backup_seq": 3,
        "created_at_ms": 1765886500000
      },
      "canonical_preimage_hex": "63697263756c612e636865636b706f696e742e76310a00000000000000000000000000000005000000000000004031313131313131313131313131313131313131313131313131313131313131313131313131313131313131313131313131313131313131313131313131313131000000000000000000000000000000030000019b27099ca0"
    }
  ],
  "public_key_vectors": [
    {
      "id": "pubkey-valid-canonical-y3",
      "public_key_hex": "0300000000000000000000000000000000000000000000000000000000000000",
      "expected_valid": true,
      "expected_error": null
    },
    {
      "id": "pubkey-reject-identity-point",
      "public_key_hex": "0100000000000000000000000000000000000000000000000000000000000000",
      "expected_valid": false,
      "expected_error": "InvalidPublicKey"
    },
    {
      "id": "pubkey-reject-order8-torsion",
      "public_key_hex": "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a",
      "expected_valid": false,
      "expected_error": "InvalidPublicKey"
    },
    {
      "id": "pubkey-reject-noncanonical-y-ge-p",
      "public_key_hex": "f0ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
      "expected_valid": false,
      "expected_error": "InvalidPublicKey"
    }
  ],
  "single_signer_vectors": [
    {
      "id": "single-valid-net42",
      "trusted_signers": ["witness-01"],
      "checkpoint": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "witness-01",
        "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
      },
      "expected_valid": true,
      "expected_error": null
    },
    {
      "id": "single-valid-genesis",
      "trusted_signers": ["witness-01"],
      "checkpoint": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 0,
          "audit_hash": "",
          "ledger_seq": 0,
          "backup_seq": 0,
          "created_at_ms": 1765843200000
        },
        "signer_id": "witness-01",
        "signature_hex": "9bdb37b1b43dd950f90c48534235aab1ff1311df738439cb69743e51f98f8174c24bfc1159e9ac327c25095faa04831503f8f5a37803f82ae716b6fae2cb6703"
      },
      "expected_valid": true,
      "expected_error": null
    },
    {
      "id": "single-valid-platform",
      "trusted_signers": ["witness-01"],
      "checkpoint": {
        "payload": {
          "network_id": "",
          "audit_seq": 5,
          "audit_hash": "1111111111111111111111111111111111111111111111111111111111111111",
          "ledger_seq": 0,
          "backup_seq": 3,
          "created_at_ms": 1765886500000
        },
        "signer_id": "witness-01",
        "signature_hex": "4fd0e38d4349f266f081556eda963889591c8273acc2be71d07b1aedfa6b165fdd927e4accc3bc73062d0d11cbd764615a44856125fa4f9d79f21f6a9d86860a"
      },
      "expected_valid": true,
      "expected_error": null
    },
    {
      "id": "single-reject-bad-signature-byte-flip",
      "trusted_signers": ["witness-01"],
      "checkpoint": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "witness-01",
        "signature_hex": "abb0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
      },
      "expected_valid": false,
      "expected_error": "InvalidSignature"
    },
    {
      "id": "single-reject-malleable-s-plus-l",
      "trusted_signers": ["witness-01"],
      "checkpoint": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "witness-01",
        "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce4ef8baf7fd1faf43ba37d784bfcd8410ad367a3d2012b1c91961a3eeace81719"
      },
      "expected_valid": false,
      "expected_error": "InvalidSignature"
    },
    {
      "id": "single-reject-unknown-signer",
      "trusted_signers": ["witness-01", "witness-02", "witness-03"],
      "checkpoint": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "rogue-witness",
        "signature_hex": "f58b4957ad555ae9870ae2f47e6bf9770f391af89d2855a4d42b89c78ad0e63ca70a13c64be37d276f203e7a9c7488aafca56ab4167873bec8fb6d497df40e0f"
      },
      "expected_valid": false,
      "expected_error": "UnknownSigner"
    }
  ],
  "quorum_vectors": [
    {
      "id": "quorum-valid-2-of-3",
      "trusted_signers": ["witness-01", "witness-02", "witness-03"],
      "threshold": 2,
      "checkpoint": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "attestations": [
          {
            "signer_id": "witness-01",
            "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
          },
          {
            "signer_id": "witness-03",
            "signature_hex": "dabfd0e526ba32491c1ca31bf84a1541532649bc91ec5a073c959b4224cac31a6fd51144a741a1d166434ed7c7ff337460e49314f417f0251b932ac54851aa04"
          }
        ]
      },
      "expected_valid": true,
      "expected_verified_signers": ["witness-01", "witness-03"],
      "expected_error": null
    },
    {
      "id": "quorum-reject-duplicate-signer",
      "trusted_signers": ["witness-01", "witness-02", "witness-03"],
      "threshold": 2,
      "checkpoint": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "attestations": [
          {
            "signer_id": "witness-01",
            "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
          },
          {
            "signer_id": "witness-01",
            "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
          }
        ]
      },
      "expected_valid": false,
      "expected_verified_signers": null,
      "expected_error": "DuplicateSigner"
    },
    {
      "id": "quorum-reject-insufficient-1-of-2",
      "trusted_signers": ["witness-01", "witness-02", "witness-03"],
      "threshold": 2,
      "checkpoint": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "attestations": [
          {
            "signer_id": "witness-02",
            "signature_hex": "a73abf050e3e589f7e77eecd6a759fc55ea597f96d19078c802ede9ef52f8b3c0aaa4f1a14c1cadeb6277c604e8b42c9676f5267c50a8aab36dfc0db5ce9780f"
          }
        ]
      },
      "expected_valid": false,
      "expected_verified_signers": null,
      "expected_error": "InsufficientQuorum"
    },
    {
      "id": "quorum-reject-unknown-signer",
      "trusted_signers": ["witness-01", "witness-02", "witness-03"],
      "threshold": 2,
      "checkpoint": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "attestations": [
          {
            "signer_id": "witness-01",
            "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
          },
          {
            "signer_id": "rogue-witness",
            "signature_hex": "f58b4957ad555ae9870ae2f47e6bf9770f391af89d2855a4d42b89c78ad0e63ca70a13c64be37d276f203e7a9c7488aafca56ab4167873bec8fb6d497df40e0f"
          }
        ]
      },
      "expected_valid": false,
      "expected_verified_signers": null,
      "expected_error": "UnknownSigner"
    },
    {
      "id": "quorum-reject-forged-third-sig",
      "trusted_signers": ["witness-01", "witness-02", "witness-03"],
      "threshold": 2,
      "checkpoint": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "attestations": [
          {
            "signer_id": "witness-01",
            "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
          },
          {
            "signer_id": "witness-02",
            "signature_hex": "a73abf050e3e589f7e77eecd6a759fc55ea597f96d19078c802ede9ef52f8b3c0aaa4f1a14c1cadeb6277c604e8b42c9676f5267c50a8aab36dfc0db5ce9780f"
          },
          {
            "signer_id": "witness-03",
            "signature_hex": "00000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000"
          }
        ]
      },
      "expected_valid": false,
      "expected_verified_signers": null,
      "expected_error": "InvalidSignature"
    }
  ],
  "progression_vectors": [
    {
      "id": "prog-valid-advance-all-sequences",
      "trusted_signers": ["witness-01"],
      "previous": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "witness-01",
        "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
      },
      "candidate": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 43,
          "audit_hash": "4a38299574b6f455f1d98277a2417a89132cfe4d000000000000000000000043",
          "ledger_seq": 18,
          "backup_seq": 13,
          "created_at_ms": 1765886399500
        },
        "signer_id": "witness-01",
        "signature_hex": "14a1ba3e6b301bc07b9847beffc42b72ae78bfbf0c9a327532764f29fcea5596583f4decd69ec4fcca94aa81565b5564481c3b88b9eca9e2f5fff9f667aef609"
      },
      "expected_valid": true,
      "expected_error": null
    },
    {
      "id": "prog-valid-same-audit-seq-matching-hash",
      "trusted_signers": ["witness-01"],
      "previous": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "witness-01",
        "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
      },
      "candidate": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 13,
          "created_at_ms": 1765886410000
        },
        "signer_id": "witness-01",
        "signature_hex": "f450d09671d03702ae89977c92d7142d294964674167828faeb801dbadf9e552f0db063ac087bca15c596f25861b4de19f09f53468cba28a49a0d36dd5d06201"
      },
      "expected_valid": true,
      "expected_error": null
    },
    {
      "id": "prog-reject-audit-seq-rollback",
      "trusted_signers": ["witness-01"],
      "previous": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "witness-01",
        "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
      },
      "candidate": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 41,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 13,
          "created_at_ms": 1765886500000
        },
        "signer_id": "witness-01",
        "signature_hex": "c6c090e61bac9806e7394c27919ed69ff1f3e20b6c55fe9485dabdca3d8695580e06e32c93cd2c6ceb8328ec8bf9c1495fdde408e33828b89125146069bce506"
      },
      "expected_valid": false,
      "expected_error": "AuditSeqRollback"
    },
    {
      "id": "prog-reject-ledger-seq-rollback",
      "trusted_signers": ["witness-01"],
      "previous": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "witness-01",
        "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
      },
      "candidate": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 16,
          "backup_seq": 13,
          "created_at_ms": 1765886500000
        },
        "signer_id": "witness-01",
        "signature_hex": "663d68695047c62e4e112dd6d215c806b4a2bac153f8d1fcaddc83a0689cac5dbdd81d6334bff35dd31d815afad37d995b3001162972c10039684f10460aa10f"
      },
      "expected_valid": false,
      "expected_error": "LedgerSeqRollback"
    },
    {
      "id": "prog-reject-backup-seq-rollback",
      "trusted_signers": ["witness-01"],
      "previous": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "witness-01",
        "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
      },
      "candidate": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 11,
          "created_at_ms": 1765886500000
        },
        "signer_id": "witness-01",
        "signature_hex": "3b5805f5415f9b06a51b92659aa7f1f35e6a17ea68458eac9c59bf22cc8764b24923966c0b1d27b4f39588b6545b998f82f4980827db5de901d5818e8325380c"
      },
      "expected_valid": false,
      "expected_error": "BackupSeqRollback"
    },
    {
      "id": "prog-reject-audit-hash-equivocation",
      "trusted_signers": ["witness-01"],
      "previous": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "witness-01",
        "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
      },
      "candidate": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
          "ledger_seq": 17,
          "backup_seq": 13,
          "created_at_ms": 1765886500000
        },
        "signer_id": "witness-01",
        "signature_hex": "4ec982eca75c5709b0b4e7c7511eb7c29b2f6ccccf7e72711b7ea4f0fceacbf2e3396a83d3c9717c6d20af7014ebab37f0e8985cfc462d918e5b0347b6904c06"
      },
      "expected_valid": false,
      "expected_error": "AuditHashEquivocation"
    },
    {
      "id": "prog-reject-cross-network-mismatch",
      "trusted_signers": ["witness-01"],
      "previous": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "witness-01",
        "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
      },
      "candidate": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000099",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 13,
          "created_at_ms": 1765886500000
        },
        "signer_id": "witness-01",
        "signature_hex": "73af2ac23897cca76f2889e5aedf3d67552392eabf65acfb34d56cd4d290eb3c3b4eaed46c26526630f400db76f2c599b9b9b5612ba826316cc10d23741c140b"
      },
      "expected_valid": false,
      "expected_error": "NetworkIdMismatch"
    },
    {
      "id": "prog-reject-negative-sequence",
      "trusted_signers": ["witness-01"],
      "previous": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "witness-01",
        "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
      },
      "candidate": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": -1,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 13,
          "created_at_ms": 1765886500000
        },
        "signer_id": "witness-01",
        "signature_hex": "60d8bd104402540217eb14bd4ada270834397da22878636fdee3410fe4750efaf7eb706c8a2961064b873ca8ab6a05011c41cefb40c54f1159a29f36795e1004"
      },
      "expected_valid": false,
      "expected_error": "NegativeSequence"
    },
    {
      "id": "prog-reject-nonempty-hash-at-genesis",
      "trusted_signers": ["witness-01"],
      "previous": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 0,
          "audit_hash": "",
          "ledger_seq": 0,
          "backup_seq": 0,
          "created_at_ms": 1765843200000
        },
        "signer_id": "witness-01",
        "signature_hex": "9bdb37b1b43dd950f90c48534235aab1ff1311df738439cb69743e51f98f8174c24bfc1159e9ac327c25095faa04831503f8f5a37803f82ae716b6fae2cb6703"
      },
      "candidate": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 0,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 0,
          "backup_seq": 1,
          "created_at_ms": 1765886500000
        },
        "signer_id": "witness-01",
        "signature_hex": "d2c0aa561943547924b4d6c959849d39b431a855e42dc7d7d1c7d1bdeeb5feb2021dba5f911bc153a77fe16488115553f95fdd6aa4dd07e1e27753a49ea05e07"
      },
      "expected_valid": false,
      "expected_error": "InvalidAuditHashState"
    },
    {
      "id": "prog-reject-empty-hash-at-nonzero-seq",
      "trusted_signers": ["witness-01"],
      "previous": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c",
          "ledger_seq": 17,
          "backup_seq": 12,
          "created_at_ms": 1765886400000
        },
        "signer_id": "witness-01",
        "signature_hex": "aab0462c562fad019da17984a8736045eb591e82bc7cd1f9e80882f089e463ce6124c59ae3bc9cebe39adfe1e0d3a5fbac367a3d2012b1c91961a3eeace81709"
      },
      "candidate": {
        "payload": {
          "network_id": "01950000-0000-7000-8000-000000000010",
          "audit_seq": 42,
          "audit_hash": "",
          "ledger_seq": 17,
          "backup_seq": 13,
          "created_at_ms": 1765886500000
        },
        "signer_id": "witness-01",
        "signature_hex": "b7c71f8fabe1ab4e4c2fe8e7e234a250b3dafdfccfae55c22dc09f9e375cdf6968cc79ca64f6b827c185289a6c9900560de3e0b2a4f3afe823e024c94346b005"
      },
      "expected_valid": false,
      "expected_error": "InvalidAuditHashState"
    }
  ]
}"#;

#[derive(Deserialize)]
struct SignerVec {
    signer_id: String,
    seed_hex: String,
    public_key_hex: String,
}

#[derive(Deserialize)]
struct PreimageVec {
    id: String,
    payload: CheckpointPayload,
    canonical_preimage_hex: String,
}

#[derive(Deserialize)]
struct PubKeyVec {
    id: String,
    public_key_hex: String,
    expected_valid: bool,
    expected_error: Option<String>,
}

#[derive(Deserialize)]
struct SingleVec {
    id: String,
    trusted_signers: Vec<String>,
    checkpoint: SignedCheckpoint,
    expected_valid: bool,
    expected_error: Option<String>,
}

#[derive(Deserialize)]
struct QuorumVec {
    id: String,
    trusted_signers: Vec<String>,
    threshold: usize,
    checkpoint: QuorumCheckpoint,
    expected_valid: bool,
    expected_verified_signers: Option<Vec<String>>,
    expected_error: Option<String>,
}

#[derive(Deserialize)]
struct ProgVec {
    id: String,
    trusted_signers: Vec<String>,
    previous: SignedCheckpoint,
    candidate: SignedCheckpoint,
    expected_valid: bool,
    expected_error: Option<String>,
}

#[derive(Deserialize)]
struct CheckpointV1Suite {
    signers: Vec<SignerVec>,
    preimage_vectors: Vec<PreimageVec>,
    public_key_vectors: Vec<PubKeyVec>,
    single_signer_vectors: Vec<SingleVec>,
    quorum_vectors: Vec<QuorumVec>,
    progression_vectors: Vec<ProgVec>,
}

#[test]
fn checkpoint_v1_all_28_protocol_vectors_pass_against_circula_crypto() {
    let suite: CheckpointV1Suite =
        serde_json::from_str(CHECKPOINT_V1_VECTORS_JSON).expect("parse 28-vector suite");

    let total = suite.preimage_vectors.len()
        + suite.public_key_vectors.len()
        + suite.single_signer_vectors.len()
        + suite.quorum_vectors.len()
        + suite.progression_vectors.len();
    assert_eq!(total, 28, "must pin all 28 checkpoint-v1 vectors");

    // Verify signer seed -> public_key derivation parity.
    let mut keys_by_id: BTreeMap<String, Ed25519PublicKey> = BTreeMap::new();
    for s in &suite.signers {
        let seed = SecretKey32::from_hex(&s.seed_hex).expect("seed hex");
        let signer =
            Ed25519CheckpointSigner::from_seed_with_id(seed, &s.signer_id).expect("signer");
        assert_eq!(signer.public_key().to_hex(), s.public_key_hex);
        keys_by_id.insert(s.signer_id.clone(), signer.public_key());
    }

    // 1. Preimage vectors (3).
    for v in &suite.preimage_vectors {
        let got = hex::encode(canonical_checkpoint_bytes(&v.payload));
        assert_eq!(got, v.canonical_preimage_hex, "preimage vector {}", v.id);
    }

    // 2. Public key vectors (4).
    for v in &suite.public_key_vectors {
        let res = Ed25519PublicKey::from_hex(&v.public_key_hex);
        if v.expected_valid {
            assert!(res.is_ok(), "pubkey vector {} should succeed", v.id);
        } else {
            assert_eq!(
                res,
                Err(CheckpointError::InvalidPublicKey),
                "pubkey vector {} expected {:?}",
                v.id,
                v.expected_error
            );
        }
    }

    // 3. Single-signer vectors (6).
    for v in &suite.single_signer_vectors {
        let mut ring = MultiKeyCheckpointVerifier::new();
        for id in &v.trusted_signers {
            ring.try_insert(id, keys_by_id[id]).expect("insert trusted");
        }
        let res = ring.verify_checkpoint(&v.checkpoint);
        if v.expected_valid {
            assert_eq!(res, Ok(()), "single vector {} should succeed", v.id);
        } else {
            match v.expected_error.as_deref() {
                Some("InvalidSignature") => assert_eq!(
                    res,
                    Err(CheckpointError::InvalidSignature),
                    "single vector {}",
                    v.id
                ),
                Some("UnknownSigner") => assert!(
                    matches!(res, Err(CheckpointError::UnknownSigner(_))),
                    "single vector {} got {res:?}",
                    v.id
                ),
                other => panic!("unexpected expected_error {other:?}"),
            }
        }
    }

    // 4. Quorum vectors (5).
    for v in &suite.quorum_vectors {
        let signers = v
            .trusted_signers
            .iter()
            .map(|id| (id.clone(), keys_by_id[id]));
        let quorum = Ed25519QuorumVerifier::new(signers, v.threshold).expect("quorum verifier");
        let res = quorum.verify(&v.checkpoint);
        if v.expected_valid {
            let qv = res.unwrap_or_else(|e| panic!("quorum vector {} failed: {e}", v.id));
            assert_eq!(
                Some(qv.verified_signers),
                v.expected_verified_signers,
                "quorum vector {}",
                v.id
            );
        } else {
            match v.expected_error.as_deref() {
                Some("DuplicateSigner") => assert!(
                    matches!(res, Err(QuorumError::DuplicateSigner(_))),
                    "quorum vector {} got {res:?}",
                    v.id
                ),
                Some("InsufficientQuorum") => assert!(
                    matches!(res, Err(QuorumError::InsufficientQuorum { .. })),
                    "quorum vector {} got {res:?}",
                    v.id
                ),
                Some("UnknownSigner") => assert!(
                    matches!(res, Err(QuorumError::UnknownSigner(_))),
                    "quorum vector {} got {res:?}",
                    v.id
                ),
                Some("InvalidSignature") => assert!(
                    matches!(
                        res,
                        Err(QuorumError::InvalidSignature {
                            source: CheckpointError::InvalidSignature,
                            ..
                        })
                    ),
                    "quorum vector {} got {res:?}",
                    v.id
                ),
                other => panic!("unexpected quorum expected_error {other:?}"),
            }
        }
    }

    // 5. Progression vectors (10).
    for v in &suite.progression_vectors {
        let mut ring = MultiKeyCheckpointVerifier::new();
        for id in &v.trusted_signers {
            ring.try_insert(id, keys_by_id[id]).expect("insert trusted");
        }
        let res = verify_monotonic_progression(&v.previous, &v.candidate, &ring);
        if v.expected_valid {
            assert_eq!(res, Ok(()), "progression vector {} should succeed", v.id);
        } else {
            match v.expected_error.as_deref() {
                Some("AuditSeqRollback") => assert!(
                    matches!(res, Err(RollbackError::AuditSeqRollback { .. })),
                    "progression vector {} got {res:?}",
                    v.id
                ),
                Some("LedgerSeqRollback") => assert!(
                    matches!(res, Err(RollbackError::LedgerSeqRollback { .. })),
                    "progression vector {} got {res:?}",
                    v.id
                ),
                Some("BackupSeqRollback") => assert!(
                    matches!(res, Err(RollbackError::BackupSeqRollback { .. })),
                    "progression vector {} got {res:?}",
                    v.id
                ),
                Some("AuditHashEquivocation") => assert!(
                    matches!(res, Err(RollbackError::AuditHashEquivocation { .. })),
                    "progression vector {} got {res:?}",
                    v.id
                ),
                Some("NetworkIdMismatch") => assert!(
                    matches!(res, Err(RollbackError::NetworkIdMismatch { .. })),
                    "progression vector {} got {res:?}",
                    v.id
                ),
                Some("NegativeSequence") => assert!(
                    matches!(res, Err(RollbackError::NegativeSequence { .. })),
                    "progression vector {} got {res:?}",
                    v.id
                ),
                Some("InvalidAuditHashState") => assert_eq!(
                    res,
                    Err(RollbackError::InvalidAuditHashState),
                    "progression vector {}",
                    v.id
                ),
                other => panic!("unexpected progression expected_error {other:?}"),
            }
        }
    }
}

// ============================================================================
// 6. Comprehensive Adversarial Negative Controls
// ============================================================================

#[test]
fn negative_controls_state_commitment_invariants_and_replay() {
    let base = go_active_snapshot();
    let valid = compute_state_commitment(&base).unwrap();

    // Invalid context (empty protocol_version / instance_id).
    let mut s = base.clone();
    s.context.protocol_version.clear();
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::InvalidContext(_))
    ));
    let mut s = base.clone();
    s.context.instance_id.clear();
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::InvalidContext(_))
    ));

    // Negative ledger_seq.
    let mut s = base.clone();
    s.ledger_seq = -1;
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::SequenceViolation(_))
    ));

    // Empty & duplicate account.
    let mut s = base.clone();
    s.accounts[1].account_id.clear();
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::InvalidAccount(_))
    ));
    let mut s = base.clone();
    s.accounts.push(AccountState {
        account_id: "acct-alice".to_string(),
        is_system: false,
        balance: 0,
    });
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::DuplicateAccount(_))
    ));

    // Missing (0) & multiple (2) system accounts.
    let mut s = base.clone();
    s.accounts[0].is_system = false;
    assert_eq!(
        compute_state_commitment(&s),
        Err(CommitmentError::InvalidSystemAccount { found: 0 })
    );
    let mut s = base.clone();
    s.accounts[1].is_system = true;
    assert_eq!(
        compute_state_commitment(&s),
        Err(CommitmentError::InvalidSystemAccount { found: 2 })
    );

    // Balance out of bounds (> MAX_BALANCE and < -MAX_BALANCE).
    let mut s = base.clone();
    s.accounts[1].balance = MAX_BALANCE + 1;
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::BalanceOutOfBounds { .. })
    ));
    let mut s = base.clone();
    s.accounts[0].balance = -MAX_BALANCE - 1;
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::BalanceOutOfBounds { .. })
    ));

    // Single-account & zero-sum-preserving paired unauthorized balance adjustments.
    let mut s = base.clone();
    s.accounts[1].balance += 1;
    assert!(matches!(
        verify_state_commitment(&s, &valid),
        Err(CommitmentError::BalanceAdjustment { .. })
    ));
    let mut s = base.clone();
    s.accounts[1].balance += 50;
    s.accounts[2].balance -= 50;
    assert!(matches!(
        verify_state_commitment(&s, &valid),
        Err(CommitmentError::BalanceAdjustment { .. })
    ));

    // Entry tampering: deleted single entry, unbalanced, self-loop, zero-amount, duplicate entry_id, empty IDs.
    let mut s = base.clone();
    s.entries.pop();
    assert!(matches!(
        verify_state_commitment(&s, &valid),
        Err(CommitmentError::EntryTampered(_))
    ));
    let mut s = base.clone();
    s.entries[3].amount = 201;
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::EntryTampered(_))
    ));
    let mut s = base.clone();
    s.entries[3].account_id = s.entries[2].account_id.clone();
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::EntryTampered(_))
    ));
    let mut s = base.clone();
    s.entries[0].amount = 0;
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::EntryTampered(_))
    ));
    let mut s = base.clone();
    s.entries.push(s.entries[0].clone());
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::EntryTampered(_))
    ));

    // Unknown account reference.
    let mut s = base.clone();
    s.entries[0].account_id = "acct-ghost".to_string();
    assert_eq!(
        compute_state_commitment(&s),
        Err(CommitmentError::UnknownAccount("acct-ghost".to_string()))
    );

    // Sequence violations: gap, duplicate ledger_seq across txs, mismatched tx ledger_seq,
    // unordered/duplicate/gapped audit points.
    let mut s = base.clone();
    s.entries = s.entries[2..].to_vec();
    s.accounts[0].balance = 0;
    s.accounts[1].balance = -200;
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::SequenceViolation(_))
    ));
    let mut s = base.clone();
    s.entries[2].ledger_seq = 1;
    s.entries[3].ledger_seq = 1;
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::SequenceViolation(_))
    ));
    let mut s = base.clone();
    s.entries[3].ledger_seq = 1;
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::SequenceViolation(_))
    ));
    let mut s = base.clone();
    s.audit.swap(0, 1);
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::SequenceViolation(_))
    ));
    let mut s = base.clone();
    s.audit[2].seq = 4;
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::SequenceViolation(_))
    ));

    // Invalid audit hashes (uppercase rejected by ct_decode_hex_lower_slice, short rejected).
    let mut s = base.clone();
    s.audit[0].hash = s.audit[0].hash.to_uppercase();
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::InvalidAuditHash(_))
    ));
    let mut s = base.clone();
    s.audit[0].hash = "abcd".to_string();
    assert!(matches!(
        compute_state_commitment(&s),
        Err(CommitmentError::InvalidAuditHash(_))
    ));

    // Cross-network, cross-instance, and protocol-version replay.
    let mut s = base.clone();
    s.context.network_id = "net-other".to_string();
    assert!(matches!(
        verify_state_commitment(&s, &valid),
        Err(CommitmentError::CrossNetworkReplay { .. })
    ));
    let mut s = base.clone();
    s.context.instance_id = "inst-other.example.test".to_string();
    assert!(matches!(
        verify_state_commitment(&s, &valid),
        Err(CommitmentError::CrossInstanceReplay { .. })
    ));
    let mut s = base.clone();
    s.context.protocol_version = "2.0.0".to_string();
    assert!(matches!(
        verify_state_commitment(&s, &valid),
        Err(CommitmentError::ProtocolVersionMismatch { .. })
    ));

    // Tampered expected commitment & substituted entry timestamp.
    let mut forged = valid.clone();
    forged.accounts_root = audit_hash("forged-root");
    assert!(matches!(
        verify_state_commitment(&base, &forged),
        Err(CommitmentError::CommitmentMismatch(_))
    ));
    let mut s = base.clone();
    s.entries[0].posted_at_ms += 1;
    assert!(matches!(
        verify_state_commitment(&s, &valid),
        Err(CommitmentError::CommitmentMismatch(_))
    ));

    // Direct append-only consistency across snap1 -> snap2 canonical entries_root & audit_root.
    let snap1 = go_snap1();
    let c1 = compute_state_commitment(&snap1).unwrap();
    let mut canonical_entries = base.entries.clone();
    canonical_entries.sort_by(|a, b| {
        a.ledger_seq
            .cmp(&b.ledger_seq)
            .then_with(|| a.tx_id.cmp(&b.tx_id))
            .then_with(|| a.entry_id.cmp(&b.entry_id))
    });
    let leaves2: Vec<[u8; 32]> = canonical_entries
        .iter()
        .map(circula_crypto::commitment::hash_entry_leaf)
        .collect();
    let cp = compute_consistency_proof(&leaves2, snap1.entries.len()).unwrap();
    assert_eq!(hex::encode(cp.old_root), c1.entries_root);
    assert_eq!(hex::encode(cp.new_root), valid.entries_root);
    assert_eq!(verify_consistency_proof(&cp), Ok(()));
    let ip = compute_inclusion_proof(&leaves2, 1).unwrap();
    assert_eq!(
        verify_inclusion_proof_against(&ip, leaves2.len() as u64, &cp.new_root),
        Ok(())
    );

    let audit_leaves2: Vec<[u8; 32]> = base
        .audit
        .iter()
        .map(circula_crypto::commitment::hash_audit_leaf)
        .collect();
    let audit_cp = compute_consistency_proof(&audit_leaves2, snap1.audit.len()).unwrap();
    assert_eq!(hex::encode(audit_cp.old_root), c1.audit_root);
    assert_eq!(hex::encode(audit_cp.new_root), valid.audit_root);
    assert_eq!(verify_consistency_proof(&audit_cp), Ok(()));
}

#[test]
fn negative_controls_transition_chain_and_state_checkpoints() {
    let (genesis_hash, ctx, chain) = build_go_transition_chain();

    // Deleted middle transition -> TransitionChainBroken.
    let deleted = vec![chain[0].clone(), chain[2].clone(), chain[3].clone()];
    assert!(matches!(
        verify_transition_chain(&genesis_hash, &ctx, &deleted),
        Err(CommitmentError::TransitionChainBroken(_))
    ));

    // Reordered transitions -> TransitionChainBroken.
    let mut reordered = chain.clone();
    reordered.swap(0, 1);
    assert!(matches!(
        verify_transition_chain(&genesis_hash, &ctx, &reordered),
        Err(CommitmentError::TransitionChainBroken(_))
    ));

    // Duplicated / replayed transition -> DuplicateTransition.
    let mut dup = vec![chain[0].clone()];
    dup.extend(chain.clone());
    assert!(matches!(
        verify_transition_chain(&genesis_hash, &ctx, &dup),
        Err(CommitmentError::DuplicateTransition(_))
    ));

    // Substituted field without recomputing hash -> TransitionHashMismatch.
    let mut sub = chain.clone();
    sub[1].amount += 1;
    assert_eq!(
        verify_transition_chain(&genesis_hash, &ctx, &sub),
        Err(CommitmentError::TransitionHashMismatch)
    );

    // Cross-network / cross-instance / protocol version replay on transitions.
    let mut wrong_net = chain.clone();
    wrong_net[2].context.network_id = "net-other".to_string();
    assert!(matches!(
        verify_transition_chain(&genesis_hash, &ctx, &wrong_net),
        Err(CommitmentError::CrossNetworkReplay { .. })
    ));
    let mut wrong_inst = chain.clone();
    wrong_inst[2].context.instance_id = "inst-other.example.test".to_string();
    assert!(matches!(
        verify_transition_chain(&genesis_hash, &ctx, &wrong_inst),
        Err(CommitmentError::CrossInstanceReplay { .. })
    ));
    let mut wrong_proto = chain.clone();
    wrong_proto[2].context.protocol_version = "2.0.0".to_string();
    assert!(matches!(
        verify_transition_chain(&genesis_hash, &ctx, &wrong_proto),
        Err(CommitmentError::ProtocolVersionMismatch { .. })
    ));

    // Stagnant commitment (prev == next) -> TransitionChainBroken.
    let mut stagnant = vec![chain[0].clone()];
    stagnant[0].next_commitment_hash = stagnant[0].prev_commitment_hash.clone();
    stagnant[0].transition_hash = compute_transition_hash(&stagnant[0]);
    assert!(matches!(
        verify_transition_chain(&genesis_hash, &ctx, &stagnant),
        Err(CommitmentError::TransitionChainBroken(_))
    ));

    // LedgerSeq rollback, AuditSeq rollback, and AuditHash equivocation on transitions.
    let mut rb_ledger = chain[..2].to_vec();
    rb_ledger[1].ledger_seq = 1;
    rb_ledger[1].transition_hash = compute_transition_hash(&rb_ledger[1]);
    assert!(matches!(
        verify_transition_chain(&genesis_hash, &ctx, &rb_ledger),
        Err(CommitmentError::SequenceViolation(_))
    ));
    let mut rb_audit = chain[..2].to_vec();
    rb_audit[1].audit_seq = 0;
    rb_audit[1].audit_hash.clear();
    rb_audit[1].transition_hash = compute_transition_hash(&rb_audit[1]);
    assert!(matches!(
        verify_transition_chain(&genesis_hash, &ctx, &rb_audit),
        Err(CommitmentError::SequenceViolation(_))
    ));
    let mut equiv_audit = chain[..3].to_vec();
    equiv_audit[2].audit_hash = audit_hash("equivocated");
    equiv_audit[2].transition_hash = compute_transition_hash(&equiv_audit[2]);
    assert_eq!(
        verify_transition_chain(&genesis_hash, &ctx, &equiv_audit),
        Err(CommitmentError::AuditHashEquivocation { seq: 2 })
    );

    // State checkpoint negative controls: malleable S+L, small-order R, forged sig,
    // quorum policy rejections, rollback, and equivocation.
    let w1 = Ed25519StateCheckpointSigner::from_seed_with_id(
        SecretKey32::from_bytes([0x11; 32]),
        "witness-1",
    )
    .unwrap();
    let w2 = Ed25519StateCheckpointSigner::from_seed_with_id(
        SecretKey32::from_bytes([0x22; 32]),
        "witness-2",
    )
    .unwrap();
    let w3 = Ed25519StateCheckpointSigner::from_seed_with_id(
        SecretKey32::from_bytes([0x33; 32]),
        "witness-3",
    )
    .unwrap();
    let rogue = Ed25519StateCheckpointSigner::from_seed_with_id(
        SecretKey32::from_bytes([0x99; 32]),
        "rogue",
    )
    .unwrap();

    let snap1 = go_snap1();
    let snap2 = go_active_snapshot();
    let c1 = compute_state_commitment(&snap1).unwrap();
    let c2 = compute_state_commitment(&snap2).unwrap();
    let sp1 = StateCheckpointPayload::new(&c1, 1, 1_700_000_001_000).unwrap();
    let sp2 = StateCheckpointPayload::new(&c2, 2, 1_700_000_002_000).unwrap();

    let s1 = sign_state_checkpoint(&w1, &sp1).unwrap();
    let s2 = sign_state_checkpoint(&w1, &sp2).unwrap();

    // Malleable S + L rejected strictly.
    let mut raw_sig = [0u8; 64];
    hex::decode_to_slice(&s1.signature_hex, &mut raw_sig).unwrap();
    let mut carry: u16 = 0;
    for i in 0..32 {
        let sum = u16::from(raw_sig[32 + i]) + u16::from(ED25519_ORDER_L[i]) + carry;
        raw_sig[32 + i] = (sum & 0xff) as u8;
        carry = sum >> 8;
    }
    assert_eq!(carry, 0);
    let mut malleable = s1.clone();
    malleable.signature_hex = hex::encode(raw_sig);
    assert_eq!(
        verify_state_checkpoint(&malleable, &w1.verifier()),
        Err(CommitmentError::SignatureFailed(
            CheckpointError::InvalidSignature
        ))
    );

    // Real small-order R (order-2 torsion) rejected strictly via Ed25519PublicKey + verify_strict.
    let small_r_pub = Ed25519PublicKey::from_hex(
        "359dbf604a3b3bedc20d5408b9d4770fbe52c922979b3178d02ab8d41c9c3a4e",
    )
    .expect("A = [7]B + T is a valid non-weak key");
    let small_r_verifier = Ed25519StateCheckpointVerifier::any_signer_id(small_r_pub);
    let small_r_cp = SignedStateCheckpoint {
        payload: sp1.clone(),
        signer_id: "small-r".to_string(),
        signature_hex: "ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f2562f31c3a969c053dfcfcea9a2d9f7077085ec390ab2f8bbb20faf339900a03".to_string(),
    };
    assert_eq!(
        small_r_verifier.verify_state_checkpoint(&small_r_cp),
        Err(CommitmentError::SignatureFailed(
            CheckpointError::InvalidSignature
        ))
    );

    // Rollback (2 -> 1) -> AuditSeqRollback.
    assert_eq!(
        verify_state_checkpoint_progression(&s2, &s1, &w1.verifier()),
        Err(CommitmentError::AuditSeqRollback {
            previous: 3,
            candidate: 1
        })
    );

    // State commitment equivocation at same ledger_seq & audit_seq.
    let mut equiv_snap = snap1.clone();
    equiv_snap.accounts[2].account_id = "acct-carol".to_string();
    let equiv_c = compute_state_commitment(&equiv_snap).unwrap();
    let equiv_p = StateCheckpointPayload::new(&equiv_c, 2, 1_700_000_003_000).unwrap();
    let signed_equiv = sign_state_checkpoint(&w1, &equiv_p).unwrap();
    assert!(matches!(
        verify_state_checkpoint_progression(&s1, &signed_equiv, &w1.verifier()),
        Err(CommitmentError::CommitmentEquivocation(_))
    ));

    // Forged commitment_hash even when validly signed -> CommitmentMismatch.
    let mut bad_commit_p = sp2.clone();
    bad_commit_p.commitment_hash = audit_hash("forged-commit");
    let signed_bad_commit = sign_state_checkpoint(&w1, &bad_commit_p).unwrap();
    assert!(matches!(
        verify_state_checkpoint_progression(&s1, &signed_bad_commit, &w1.verifier()),
        Err(CommitmentError::CommitmentMismatch(_))
    ));
    assert_eq!(
        compute_commitment_hash(&bad_commit_p.state_commitment()),
        c2.commitment_hash
    );

    // Quorum configuration and runtime rejections.
    assert!(matches!(
        Ed25519StateQuorumVerifier::new(
            [
                ("op-1".to_string(), w1.public_key()),
                ("op-1-alias".to_string(), w1.public_key()),
            ],
            2
        ),
        Err(CommitmentError::QuorumFailed(
            QuorumError::DuplicateTrustedPublicKey
        ))
    ));
    assert!(matches!(
        Ed25519StateQuorumVerifier::new([("op-1".to_string(), w1.public_key())], 0),
        Err(CommitmentError::QuorumFailed(
            QuorumError::InvalidThreshold { .. }
        ))
    ));

    let quorum = Ed25519StateQuorumVerifier::new(
        [
            ("witness-1".to_string(), w1.public_key()),
            ("witness-2".to_string(), w2.public_key()),
            ("witness-3".to_string(), w3.public_key()),
        ],
        2,
    )
    .unwrap();

    // Insufficient quorum (1 of 2).
    let q_short = sign_quorum_state_checkpoint(&[&w1], &sp1).unwrap();
    assert!(matches!(
        verify_quorum_state_checkpoint(&q_short, &quorum),
        Err(CommitmentError::QuorumFailed(
            QuorumError::InsufficientQuorum {
                verified: 1,
                required: 2
            }
        ))
    ));

    // Duplicate signer attestation.
    let mut q_dup = QuorumStateCheckpoint::new(sp1.clone());
    q_dup.push_signed(&s1).unwrap();
    q_dup.push_signed(&s1).unwrap();
    assert!(matches!(
        verify_quorum_state_checkpoint(&q_dup, &quorum),
        Err(CommitmentError::QuorumFailed(QuorumError::DuplicateSigner(
            _
        )))
    ));

    // Unknown rogue signer.
    let q_rogue = sign_quorum_state_checkpoint(&[&w1, &rogue], &sp1).unwrap();
    assert!(matches!(
        verify_quorum_state_checkpoint(&q_rogue, &quorum),
        Err(CommitmentError::QuorumFailed(QuorumError::UnknownSigner(_)))
    ));

    // 2 valid + 1 forged attestation MUST fail closed (no silent skipping).
    let mut q_forged = sign_quorum_state_checkpoint(&[&w1, &w2], &sp1).unwrap();
    let mut bad_w3 = sign_state_checkpoint(&w3, &sp1).unwrap();
    bad_w3.signature_hex = "00".repeat(64);
    q_forged.push_signed(&bad_w3).unwrap();
    assert!(matches!(
        verify_quorum_state_checkpoint(&q_forged, &quorum),
        Err(CommitmentError::QuorumFailed(
            QuorumError::InvalidSignature {
                source: CheckpointError::InvalidSignature,
                ..
            }
        ))
    ));

    // Quorum payload mismatch on push_signed.
    assert_eq!(
        q_forged.push_signed(&s2),
        Err(CommitmentError::SignatureFailed(
            CheckpointError::PayloadMismatch
        ))
    );

    // Quorum progression auth-first & rollback.
    let q1 = sign_quorum_state_checkpoint(&[&w1, &w2], &sp1).unwrap();
    let q2 = sign_quorum_state_checkpoint(&[&w2, &w3], &sp2).unwrap();
    assert!(matches!(
        verify_quorum_state_checkpoint_progression(&q_short, &q2, &quorum),
        Err(CommitmentError::InvalidPreviousQuorum(
            QuorumError::InsufficientQuorum { .. }
        ))
    ));
    assert!(matches!(
        verify_quorum_state_checkpoint_progression(&q1, &q_short, &quorum),
        Err(CommitmentError::InvalidCandidateQuorum(
            QuorumError::InsufficientQuorum { .. }
        ))
    ));
    assert_eq!(
        quorum.verify_state_checkpoint_progression(&q2, &q1),
        Err(CommitmentError::AuditSeqRollback {
            previous: 3,
            candidate: 1
        })
    );

    // Cross-instance, cross-network, and protocol-version replay on state checkpoints.
    let mut other_inst_snap = snap2.clone();
    other_inst_snap.context.instance_id = "inst-other.example.test".to_string();
    let other_inst_c = compute_state_commitment(&other_inst_snap).unwrap();
    let other_inst_p = StateCheckpointPayload::new(&other_inst_c, 3, 1_700_000_004_000).unwrap();
    let signed_other_inst = sign_state_checkpoint(&w1, &other_inst_p).unwrap();
    assert!(matches!(
        verify_state_checkpoint_progression(&s1, &signed_other_inst, &w1.verifier()),
        Err(CommitmentError::CrossInstanceReplay { .. })
    ));

    let mut other_net_snap = snap2.clone();
    other_net_snap.context.network_id = "net-other".to_string();
    let other_net_c = compute_state_commitment(&other_net_snap).unwrap();
    let other_net_p = StateCheckpointPayload::new(&other_net_c, 3, 1_700_000_004_000).unwrap();
    let signed_other_net = sign_state_checkpoint(&w1, &other_net_p).unwrap();
    assert!(matches!(
        verify_state_checkpoint_progression(&s1, &signed_other_net, &w1.verifier()),
        Err(CommitmentError::CrossNetworkReplay { .. })
    ));

    let mut other_proto_snap = snap2.clone();
    other_proto_snap.context.protocol_version = "2.0.0".to_string();
    let other_proto_c = compute_state_commitment(&other_proto_snap).unwrap();
    let other_proto_p = StateCheckpointPayload::new(&other_proto_c, 3, 1_700_000_004_000).unwrap();
    let signed_other_proto = sign_state_checkpoint(&w1, &other_proto_p).unwrap();
    assert!(matches!(
        verify_state_checkpoint_progression(&s1, &signed_other_proto, &w1.verifier()),
        Err(CommitmentError::ProtocolVersionMismatch { .. })
    ));

    // Tampered snapshot rejected against validly signed state checkpoint.
    let mut tampered_snap = snap2.clone();
    tampered_snap.accounts[1].balance += 1;
    assert!(matches!(
        verify_snapshot_against_state_checkpoint(&tampered_snap, &s2, &w1.verifier()),
        Err(CommitmentError::BalanceAdjustment { .. })
    ));

    // Auth-first on forged previous checkpoint.
    let mut forged_prev = s1.clone();
    forged_prev.payload.backup_seq = -5;
    assert!(matches!(
        verify_state_checkpoint_progression(&forged_prev, &s2, &w1.verifier()),
        Err(CommitmentError::InvalidPreviousSignature(
            CheckpointError::InvalidSignature
        ))
    ));

    // Multi-key duplicate try_insert fails closed without overwriting existing key,
    // and unknown signer fails with UnknownSigner.
    let mut ring = MultiKeyStateCheckpointVerifier::new();
    ring.try_insert("witness-1", w1.public_key()).unwrap();
    assert_eq!(
        ring.try_insert("witness-1", w2.public_key()),
        Err(CommitmentError::SignatureFailed(
            CheckpointError::DuplicateTrustedSigner("witness-1".to_string())
        ))
    );
    assert_eq!(ring.verify_state_checkpoint(&s1), Ok(()));
    let s_rogue = sign_state_checkpoint(&rogue, &sp1).unwrap();
    assert_eq!(
        ring.verify_state_checkpoint(&s_rogue),
        Err(CommitmentError::SignatureFailed(
            CheckpointError::UnknownSigner("rogue".to_string())
        ))
    );
}
