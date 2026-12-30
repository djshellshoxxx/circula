package protocolcheck

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/statecommit"
)

// Parity vectors pinned directly against CPS-013 §6 and
// sdk/rust/crates/circula-crypto/src/checkpoint.rs (deterministically verified
// across RFC 8032 Ed25519 implementations: Go crypto/ed25519, Rust ed25519-dalek,
// and OpenSSL node:crypto).

func paritySeed(b byte) [32]byte {
	var out [32]byte
	for i := range out {
		out[i] = b
	}
	return out
}

func parityBasePayload() statecommit.CheckpointPayload {
	return statecommit.CheckpointPayload{
		NetworkID:   "net-alpha",
		AuditSeq:    10,
		AuditHash:   strings.Repeat("a", 64),
		LedgerSeq:   42,
		BackupSeq:   7,
		CreatedAtMs: 1700000000000,
	}
}

func TestCheckpointCanonicalPreimageParityWithRustCPS013(t *testing.T) {
	// Exact layout test from sdk/rust/crates/circula-crypto/src/checkpoint.rs
	// (canonical_checkpoint_bytes_matches_cps013_layout_exactly).
	cases := []struct {
		name    string
		payload statecommit.CheckpointPayload
		wantHex string
	}{
		{
			name: "cps013_layout_vector",
			payload: statecommit.CheckpointPayload{
				NetworkID:   "net-1",
				AuditSeq:    5,
				AuditHash:   "abc",
				LedgerSeq:   6,
				BackupSeq:   7,
				CreatedAtMs: -8,
			},
			wantHex: "63697263756c612e636865636b706f696e742e76310a" +
				"0000000000000005" + "6e65742d31" +
				"0000000000000005" +
				"0000000000000003" + "616263" +
				"0000000000000006" +
				"0000000000000007" +
				"fffffffffffffff8",
		},
		{
			name:    "rust_base_payload",
			payload: parityBasePayload(),
			wantHex: "63697263756c612e636865636b706f696e742e76310a" +
				"0000000000000009" + "6e65742d616c706861" +
				"000000000000000a" +
				"0000000000000040" + strings.Repeat("61", 64) +
				"000000000000002a" +
				"0000000000000007" +
				"0000018bcfe56800",
		},
		{
			name: "rust_genesis_platform_payload",
			payload: statecommit.CheckpointPayload{
				NetworkID:   "",
				AuditSeq:    0,
				AuditHash:   "",
				LedgerSeq:   0,
				BackupSeq:   1,
				CreatedAtMs: 1700000000000,
			},
			wantHex: "63697263756c612e636865636b706f696e742e76310a" +
				"0000000000000000" +
				"0000000000000000" +
				"0000000000000000" +
				"0000000000000000" +
				"0000000000000001" +
				"0000018bcfe56800",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := statecommit.CanonicalCheckpointBytes(tc.payload)
			if gotHex := hex.EncodeToString(got); gotHex != tc.wantHex {
				t.Fatalf("CanonicalCheckpointBytes = %s, want %s", gotHex, tc.wantHex)
			}
		})
	}

	// Boundary-collision test from Rust checkpoint.rs: ("ab","c") != ("a","bc").
	p1 := statecommit.CheckpointPayload{NetworkID: "ab", AuditSeq: 1, AuditHash: "c", LedgerSeq: 2, BackupSeq: 3, CreatedAtMs: 4}
	p2 := statecommit.CheckpointPayload{NetworkID: "a", AuditSeq: 1, AuditHash: "bc", LedgerSeq: 2, BackupSeq: 3, CreatedAtMs: 4}
	b1 := statecommit.CanonicalCheckpointBytes(p1)
	b2 := statecommit.CanonicalCheckpointBytes(p2)
	if hex.EncodeToString(b1) == hex.EncodeToString(b2) {
		t.Fatalf("boundary collision between %+v and %+v", p1, p2)
	}
}

func TestCheckpointEd25519SignatureParityWithRustVectors(t *testing.T) {
	cpsPayload := statecommit.CheckpointPayload{
		NetworkID:   "net-1",
		AuditSeq:    5,
		AuditHash:   "abc",
		LedgerSeq:   6,
		BackupSeq:   7,
		CreatedAtMs: -8,
	}
	basePayload := parityBasePayload()
	genesisPayload := statecommit.CheckpointPayload{
		NetworkID:   "",
		AuditSeq:    0,
		AuditHash:   "",
		LedgerSeq:   0,
		BackupSeq:   1,
		CreatedAtMs: 1700000000000,
	}

	// Exact deterministic RFC 8032 outputs for the seed bytes used in Rust
	// sdk/rust/crates/circula-crypto/src/checkpoint.rs unit tests.
	vectors := []struct {
		name     string
		seedByte byte
		signerID string
		wantPub  string
		sigBase  string
		sigCPS   string
		sigGen   string
	}{
		{
			name:     "seed_0x01_operator_1",
			seedByte: 0x01,
			signerID: "operator-1",
			wantPub:  "8a88e3dd7409f195fd52db2d3cba5d72ca6709bf1d94121bf3748801b40f6f5c",
			sigBase:  "323f2ef93360479732fcabf6173cf92704bda57b33c9d2a665aa654288904a9823ff65f8c596e9e08e8438deb4e913ccc857ee009c78e4ab92c9c453471eea0a",
			sigCPS:   "fa46b5a1bb65881eac42bab3eaba0aabcbfe2c7342193c77cb96e9e684bfd4f9ec9fdde752e90177e599922ecb3cabeb8fa00ec2b3cce77f49751685fcfa1801",
			sigGen:   "2716834f97ab87007e1c149440b9a11f554d10e14d7f72ed4323c6f51e890ec181cf011be8fa6d7dc7dc95921fa745085915a81b8cf744a9a14e1e696b0b6a00",
		},
		{
			name:     "seed_0x02_operator_2",
			seedByte: 0x02,
			signerID: "operator-2",
			wantPub:  "8139770ea87d175f56a35466c34c7ecccb8d8a91b4ee37a25df60f5b8fc9b394",
			sigBase:  "b7e7c83af18e6aa33c5601f628efca2bd1fdb1906d289b652267db1807a084d542253657baea440e6dfcdc26185f3c29617dcfae7569ae350f5b5046d1326200",
			sigCPS:   "a2f0aac858c1eab8af50f48e9008e059a896c813b804dadf9c33b365863e3a725418f4a2f0723eceb20fd600e8ebbc725044226b069b301347c09b93b94b870f",
			sigGen:   "5b1c8dbfbe4afd1df6956e261479f782f8ad0171728c68d713308b9ae3774dad76be49fc1f7b98c280b9146bb1a18a7b31d94b8555adc073954d4a5a5b399c03",
		},
		{
			name:     "seed_0x03_operator_3",
			seedByte: 0x03,
			signerID: "operator-3",
			wantPub:  "ed4928c628d1c2c6eae90338905995612959273a5c63f93636c14614ac8737d1",
			sigBase:  "3bc37d1f89b7fd32a33a4d5525ab29dc11ba647f1d1f5dfd2c534efe176d4e4c6e09e3413c3a0093e734188f04c94096883885bd6c49589f0a498c9bc96b090a",
			sigCPS:   "e23811b351031023909885ad30919ba04b99dcfaa9e0b4946db9884e9dd56a99be623af0222652ba442d572422f1035d6920fb2903a7538612d0c25a62d2050e",
			sigGen:   "038d7a15b6efdb2d36a0d053436727bf65d315ea005e82a11a622c05c3e85bdf549d74d4277fe448929b4e9dc17d5dc471b3049cb7517e6fff46f11caf918408",
		},
		{
			name:     "seed_0x11_witness_1",
			seedByte: 0x11,
			signerID: "witness-1",
			wantPub:  "d04ab232742bb4ab3a1368bd4615e4e6d0224ab71a016baf8520a332c9778737",
			sigBase:  "4e11592dfa0be129a3602124c3807a08a0741eca3d8b2a7e19d923bcae8c8ff809101d03b1f1bf97b37cafe3d5d18a7c32ddef902c4a843a2c0a417dadc85b0d",
			sigCPS:   "3e391f8c4facd8b9b64d063b5ef9f27d1ac4f76743c00bc74af8d1ab3523c0a3c89b6902786d2c4093fd0358ff52b0fc90e6652eaaf2666cd4a2f47bc192320d",
			sigGen:   "7a60537dedfa1d35cab206d0ad4835f3859ca14ebd518c1a880ae72ec9e4639f86c2513669e92638f757ac8dc83b72f3a13bccd664a73a0285dc82a6beaf4102",
		},
		{
			name:     "seed_0x22_witness_2",
			seedByte: 0x22,
			signerID: "witness-2",
			wantPub:  "a09aa5f47a6759802ff955f8dc2d2a14a5c99d23be97f864127ff9383455a4f0",
			sigBase:  "742f6a555e24e2c109e29224cf8d88035aa432e850945beef3d63de191c444556890274110d7778524e47a6e6bb05b34ba92d28f43952a9fbf6670db7bab6e00",
			sigCPS:   "a12e762cb53aa672e13643b35984a018cfc7b92704c30ead8ed45c6a1d47e15e1789a5556da2de557cc7acb9e8e20978409f0fb831d4c7367eb813d7ab370605",
			sigGen:   "2def562a4853674581ddb0f7f98f09c874a4576424dc667d132cbf113b69824b0906fd11f7994cb100d254ba1110c9751d1f1910caa623f3d341940f27cf6008",
		},
		{
			name:     "seed_0x88_malleability_key",
			seedByte: 0x88,
			signerID: "b2491d9502ae28630a2bacb2e0c74510ffcdd328c334ff3e1393e75b2d31e7dc",
			wantPub:  "b2491d9502ae28630a2bacb2e0c74510ffcdd328c334ff3e1393e75b2d31e7dc",
			sigBase:  "d0be937f3c38c29b3b2469d4a5cbf025c60df4ab75d63512f6701a5bb96740a6e8e5997b6e6be6775d65e389d7dd8c8a3582d3062b447d075325860329c64001",
			sigCPS:   "72ff83b7e70316f3b61e2f6d7a2e3ffe80835bf0c61f842ed69fa076be505d91de4ee593ddccce67ff7e6addb5946edca0ed1a2001d69be162cdf0f485d9fd03",
			sigGen:   "e6ffc859280985cb86b5a83c6b59a46774220650ecf51f5a21d5921680e6c42bcf7da7f59c0166ac7f2f868a7b6c7c79a7f1a477bdb9ae9a22529566b78be805",
		},
		{
			name:     "seed_0x91_genesis_op",
			seedByte: 0x91,
			signerID: "genesis-op",
			wantPub:  "8ca63145907a2e6c5fb3dc0791c0189b8252da3e4143704b3b2ca4e526f25dd1",
			sigBase:  "1fe143301594a8d0a21edf657eab73d9942df53a4fe6f55f4b2feae288eb35a8dc15df251f5c63ab3d6b6df6f4cb5531e3d2620221698d52cbf7dec16d2fd108",
			sigCPS:   "1e57959f9ceb57aa8b5517b4e047c8ecb317f5e5db896e35bd20f53d2c32e0cffac7aeede77b2d0712f18443c9bcf1d5acebb503f21d5f20b5a9e7a2a20c3b08",
			sigGen:   "3a11ccd9c1421bd28e7ec2f0ceac8dca5b68fef40319302355206fbc277b223405401865981a2ea62d0ce9e6d32e7fb565e3ffd260326ca049d676450006360d",
		},
	}

	for _, tc := range vectors {
		t.Run(tc.name, func(t *testing.T) {
			signer, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(tc.seedByte), tc.signerID)
			if err != nil {
				t.Fatalf("signer: %v", err)
			}
			defer signer.Close()

			if got := signer.PublicKey().Hex(); got != tc.wantPub {
				t.Fatalf("public key = %s, want %s", got, tc.wantPub)
			}

			verifier, err := statecommit.NewEd25519CheckpointVerifierWithID(signer.PublicKey(), tc.signerID)
			if err != nil {
				t.Fatalf("verifier: %v", err)
			}

			gotBase, err := signer.SignCheckpoint(basePayload)
			if err != nil {
				t.Fatal(err)
			}
			if gotBase.SignatureHex != tc.sigBase {
				t.Fatalf("base sig = %s, want %s", gotBase.SignatureHex, tc.sigBase)
			}
			if err := verifier.VerifyCheckpoint(gotBase); err != nil {
				t.Fatalf("verify base: %v", err)
			}

			gotCPS, err := signer.SignCheckpoint(cpsPayload)
			if err != nil {
				t.Fatal(err)
			}
			if gotCPS.SignatureHex != tc.sigCPS {
				t.Fatalf("cps sig = %s, want %s", gotCPS.SignatureHex, tc.sigCPS)
			}
			if err := verifier.VerifyCheckpoint(gotCPS); err != nil {
				t.Fatalf("verify cps: %v", err)
			}

			gotGen, err := signer.SignCheckpoint(genesisPayload)
			if err != nil {
				t.Fatal(err)
			}
			if gotGen.SignatureHex != tc.sigGen {
				t.Fatalf("genesis sig = %s, want %s", gotGen.SignatureHex, tc.sigGen)
			}
			if err := verifier.VerifyCheckpoint(gotGen); err != nil {
				t.Fatalf("verify genesis: %v", err)
			}
		})
	}
}

func TestCheckpointParityQuorumProgressionAndStrictRejections(t *testing.T) {
	// Mirrors Rust checkpoint.rs tests:
	// - quorum_2_of_3_verifies_valid_pairs_and_rejects_duplicates_forgeries_and_shortfalls
	// - verify_monotonic_progression_rejects_forgery_substitution_rollbacks_and_equivocation
	// - strict_ed25519_rejects_weak_public_keys_and_malleable_non_canonical_signatures
	// - non_canonical_ed25519_public_key_is_rejected_and_cannot_bypass_quorum_uniqueness
	op1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x01), "operator-1")
	op2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x02), "operator-2")
	op3, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x03), "operator-3")
	defer op1.Close()
	defer op2.Close()
	defer op3.Close()

	quorum, err := statecommit.NewEd25519QuorumVerifier([]statecommit.QuorumSigner{
		{SignerID: "operator-1", PublicKey: op1.PublicKey()},
		{SignerID: "operator-2", PublicKey: op2.PublicKey()},
		{SignerID: "operator-3", PublicKey: op3.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatalf("quorum: %v", err)
	}

	p1 := parityBasePayload()
	s1, _ := op1.SignCheckpoint(p1)
	s3, _ := op3.SignCheckpoint(p1)
	q1 := statecommit.NewQuorumCheckpoint(p1)
	if err := q1.PushSigned(s1); err != nil {
		t.Fatal(err)
	}
	if err := q1.PushSigned(s3); err != nil {
		t.Fatal(err)
	}

	p2 := p1
	p2.AuditSeq = 12
	p2.AuditHash = strings.Repeat("d", 64)
	p2.BackupSeq = 8
	s2Next, _ := op2.SignCheckpoint(p2)
	s3Next, _ := op3.SignCheckpoint(p2)
	q2 := statecommit.NewQuorumCheckpoint(p2)
	_ = q2.PushSigned(s2Next)
	_ = q2.PushSigned(s3Next)

	if err := statecommit.VerifyQuorumProgression(q1, q2, quorum); err != nil {
		t.Fatalf("VerifyQuorumProgression(q1->q2): %v", err)
	}
	if err := statecommit.VerifyQuorumProgression(q2, q1, quorum); !errors.Is(err, statecommit.ErrAuditSeqRollback) {
		t.Fatalf("VerifyQuorumProgression(q2->q1) err = %v, want ErrAuditSeqRollback", err)
	}

	// Single-signer monotonic progression parity: rollback + equivocation + network substitution.
	v1 := op1.Verifier()
	equivPayload := p1
	equivPayload.AuditHash = strings.Repeat("c", 64)
	equivPayload.BackupSeq = 8
	s1Equiv, _ := op1.SignCheckpoint(equivPayload)
	if err := statecommit.VerifyMonotonicProgression(s1, s1Equiv, v1); !errors.Is(err, statecommit.ErrAuditHashEquivocation) {
		t.Fatalf("equivocation err = %v, want ErrAuditHashEquivocation", err)
	}

	wrongNetPayload := p1
	wrongNetPayload.NetworkID = "net-other"
	wrongNetPayload.BackupSeq = 8
	s1WrongNet, _ := op1.SignCheckpoint(wrongNetPayload)
	if err := statecommit.VerifyMonotonicProgression(s1, s1WrongNet, v1); !errors.Is(err, statecommit.ErrNetworkIDMismatch) {
		t.Fatalf("network mismatch err = %v, want ErrNetworkIDMismatch", err)
	}

	// Rust parity: weak small-order keys rejected.
	weakKeys := []string{
		"0100000000000000000000000000000000000000000000000000000000000000", // identity (order 1)
		"ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f", // order 2
		"0000000000000000000000000000000000000000000000000000000000000000", // order 4
		"0000000000000000000000000000000000000000000000000000000000000080", // order 4
		"26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05", // order 8
		"26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc85", // order 8
		"c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a", // order 8
		"c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac03fa", // order 8
	}
	for _, wk := range weakKeys {
		if _, err := statecommit.ParseEd25519PublicKeyHex(wk); !errors.Is(err, statecommit.ErrInvalidPublicKey) {
			t.Fatalf("weak key %s err = %v, want ErrInvalidPublicKey", wk, err)
		}
	}

	// Rust parity: non-canonical y + p (y=3) rejected, cannot alias quorum key.
	canonY3, err := statecommit.ParseEd25519PublicKeyHex("0300000000000000000000000000000000000000000000000000000000000000")
	if err != nil {
		t.Fatalf("canonical y=3 failed: %v", err)
	}
	if _, err := statecommit.ParseEd25519PublicKeyHex("f0ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f"); !errors.Is(err, statecommit.ErrInvalidPublicKey) {
		t.Fatalf("non-canonical y=3+p err = %v, want ErrInvalidPublicKey", err)
	}
	if _, err := statecommit.NewEd25519QuorumVerifier([]statecommit.QuorumSigner{
		{SignerID: "witness-a", PublicKey: canonY3},
		{SignerID: "witness-b", PublicKey: canonY3},
	}, 2); !errors.Is(err, statecommit.ErrDuplicateTrustedPublicKey) {
		t.Fatalf("aliased quorum key err = %v, want ErrDuplicateTrustedPublicKey", err)
	}

	// Rust parity: malleable S + L signature rejected (seed 0x88, exact Rust test).
	ed25519L := [32]byte{
		0xed, 0xd3, 0xf5, 0x5c, 0x1a, 0x63, 0x12, 0x58,
		0xd6, 0x9c, 0xf7, 0xa2, 0xde, 0xf9, 0xde, 0x14,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10,
	}
	s88 := statecommit.NewEd25519CheckpointSignerFromSeed(paritySeed(0x88))
	defer s88.Close()
	signed88, err := s88.SignCheckpoint(p1)
	if err != nil {
		t.Fatal(err)
	}
	rawSig, _ := hex.DecodeString(signed88.SignatureHex)
	var carry uint16
	for i := 0; i < 32; i++ {
		sum := uint16(rawSig[32+i]) + uint16(ed25519L[i]) + carry
		rawSig[32+i] = byte(sum & 0xff)
		carry = sum >> 8
	}
	malleable := signed88
	malleable.SignatureHex = hex.EncodeToString(rawSig)
	if err := s88.Verifier().VerifyCheckpoint(malleable); !errors.Is(err, statecommit.ErrInvalidSignature) {
		t.Fatalf("malleable S+L err = %v, want ErrInvalidSignature", err)
	}

	// Small-order R parity with ed25519-dalek verify_strict (rejected even when
	// stdlib crypto/ed25519.Verify accepts the cofactorless equation).
	smallRPub, _ := hex.DecodeString("359dbf604a3b3bedc20d5408b9d4770fbe52c922979b3178d02ab8d41c9c3a4e")
	smallRSig, _ := hex.DecodeString("ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f2562f31c3a969c053dfcfcea9a2d9f7077085ec390ab2f8bbb20faf339900a03")
	smallRMsg := []byte("circula-small-order-r-vector-2")
	if !ed25519.Verify(ed25519.PublicKey(smallRPub), smallRMsg, smallRSig) {
		t.Fatalf("expected stdlib ed25519.Verify to accept small-order-R vector")
	}
	pkSmallR, err := statecommit.ParseEd25519PublicKey(smallRPub)
	if err != nil {
		t.Fatalf("ParseEd25519PublicKey(smallRPub): %v", err)
	}
	if err := statecommit.VerifyStrict(pkSmallR, smallRMsg, smallRSig); !errors.Is(err, statecommit.ErrInvalidSignature) {
		t.Fatalf("VerifyStrict(small-order R) err = %v, want ErrInvalidSignature", err)
	}
}
