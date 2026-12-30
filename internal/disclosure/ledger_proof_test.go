package disclosure

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/statecommit"
)

type ledgerProofFixture struct {
	netID          string
	instanceID     string
	systemAcctID   string
	aliceAcctID    string
	bobAcctID      string
	carolAcctID    string
	tx1ID          string
	tx2ID          string
	aliceEntry1ID  string
	bobEntry1ID    string
	bobEntry2ID    string
	carolEntry2ID  string
	snapshot       statecommit.LedgerSnapshotInput
	commitment     *statecommit.StateCommitment
	singleCP       statecommit.SignedStateCheckpoint
	quorumCP       statecommit.QuorumStateCheckpoint
	singleVerifier statecommit.StateCheckpointVerifier
	quorumVerifier *statecommit.Ed25519QuorumVerifier
	bundleSigner   *BundleSigner
	scopeMaterial  []byte
	netScopeSalt   []byte
	netCommitID    string
	cleanup        func()
}

func setupLedgerProofFixture(t *testing.T) *ledgerProofFixture {
	t.Helper()

	netID := "01950000-0000-7000-8000-000000000010"
	instanceID := "circula-instance-test-01"
	sysAcct := "01950000-0000-7000-8000-000000000100"
	aliceAcct := "01950000-0000-7000-8000-000000000101"
	bobAcct := "01950000-0000-7000-8000-000000000102"
	carolAcct := "01950000-0000-7000-8000-000000000103"
	tx1 := "01950000-0000-7000-8000-000000000201"
	tx2 := "01950000-0000-7000-8000-000000000202"
	e1Alice := "01950000-0000-7000-8000-000000000301"
	e1Bob := "01950000-0000-7000-8000-000000000302"
	e2Bob := "01950000-0000-7000-8000-000000000303"
	e2Carol := "01950000-0000-7000-8000-000000000304"

	// Balanced double-entry snapshot:
	//   tx1 (seq 1): Alice -250000017, Bob +250000017
	//   tx2 (seq 2): Bob -110000006, Carol +110000006
	// Final balances: System 0, Alice -250000017, Bob +140000011, Carol +110000006 (sum == 0).
	snapshot := statecommit.LedgerSnapshotInput{
		Context: statecommit.DomainContext{
			ProtocolVersion: statecommit.ProtocolVersionV1,
			InstanceID:      instanceID,
			NetworkID:       netID,
		},
		LedgerSeq: 2,
		Accounts: []statecommit.AccountState{
			{AccountID: sysAcct, IsSystem: true, Balance: 0},
			{AccountID: aliceAcct, IsSystem: false, Balance: -250000017},
			{AccountID: bobAcct, IsSystem: false, Balance: 140000011},
			{AccountID: carolAcct, IsSystem: false, Balance: 110000006},
		},
		Entries: []statecommit.EntryRecord{
			{EntryID: e1Alice, TxID: tx1, AccountID: aliceAcct, LedgerSeq: 1, Amount: -250000017, PostedAtMs: 1765886000000},
			{EntryID: e1Bob, TxID: tx1, AccountID: bobAcct, LedgerSeq: 1, Amount: 250000017, PostedAtMs: 1765886000000},
			{EntryID: e2Bob, TxID: tx2, AccountID: bobAcct, LedgerSeq: 2, Amount: -110000006, PostedAtMs: 1765886100000},
			{EntryID: e2Carol, TxID: tx2, AccountID: carolAcct, LedgerSeq: 2, Amount: 110000006, PostedAtMs: 1765886100000},
		},
		Audit: []statecommit.AuditAnchorPoint{
			{Seq: 1, Hash: detHex64("lp-audit-1")},
			{Seq: 2, Hash: detHex64("lp-audit-2")},
			{Seq: 3, Hash: detHex64("lp-audit-3")},
		},
	}

	commitment, err := statecommit.BuildStateCommitment(snapshot)
	if err != nil {
		t.Fatalf("BuildStateCommitment: %v", err)
	}
	payload, err := statecommit.NewStateCheckpointPayload(commitment, 4, 1765886400000)
	if err != nil {
		t.Fatalf("NewStateCheckpointPayload: %v", err)
	}

	seed1 := sha256.Sum256([]byte("lp-cp-signer-1"))
	seed2 := sha256.Sum256([]byte("lp-cp-signer-2"))
	seed3 := sha256.Sum256([]byte("lp-cp-signer-3"))
	s1, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(seed1, "witness-cp-01")
	if err != nil {
		t.Fatalf("signer 1: %v", err)
	}
	s2, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(seed2, "witness-cp-02")
	if err != nil {
		t.Fatalf("signer 2: %v", err)
	}
	s3, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(seed3, "witness-cp-03")
	if err != nil {
		t.Fatalf("signer 3: %v", err)
	}

	signed1, err := s1.SignStateCheckpoint(payload)
	if err != nil {
		t.Fatalf("s1 sign: %v", err)
	}
	signed2, err := s2.SignStateCheckpoint(payload)
	if err != nil {
		t.Fatalf("s2 sign: %v", err)
	}

	qcp := statecommit.NewQuorumStateCheckpoint(payload)
	if err := qcp.PushSigned(signed1); err != nil {
		t.Fatalf("PushSigned 1: %v", err)
	}
	if err := qcp.PushSigned(signed2); err != nil {
		t.Fatalf("PushSigned 2: %v", err)
	}

	qVerifier, err := statecommit.NewEd25519QuorumVerifier([]statecommit.QuorumSigner{
		{SignerID: s1.SignerID(), PublicKey: s1.PublicKey()},
		{SignerID: s2.SignerID(), PublicKey: s2.PublicKey()},
		{SignerID: s3.SignerID(), PublicKey: s3.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatalf("NewEd25519QuorumVerifier: %v", err)
	}

	bSigner, err := NewBundleSigner("issuer-ledger-proof-01", detSalt("lp-bundle-signer"))
	if err != nil {
		t.Fatalf("NewBundleSigner: %v", err)
	}
	scopeMat := detSalt("lp-pseudonym-scope")
	netSalt := detSalt("lp-net-scope-salt")
	netCommit, err := BlindedScopeID(netID, netSalt)
	if err != nil {
		t.Fatalf("BlindedScopeID: %v", err)
	}

	return &ledgerProofFixture{
		netID:          netID,
		instanceID:     instanceID,
		systemAcctID:   sysAcct,
		aliceAcctID:    aliceAcct,
		bobAcctID:      bobAcct,
		carolAcctID:    carolAcct,
		tx1ID:          tx1,
		tx2ID:          tx2,
		aliceEntry1ID:  e1Alice,
		bobEntry1ID:    e1Bob,
		bobEntry2ID:    e2Bob,
		carolEntry2ID:  e2Carol,
		snapshot:       snapshot,
		commitment:     commitment,
		singleCP:       signed1,
		quorumCP:       qcp,
		singleVerifier: s1.Verifier(),
		quorumVerifier: qVerifier,
		bundleSigner:   bSigner,
		scopeMaterial:  scopeMat,
		netScopeSalt:   netSalt,
		netCommitID:    netCommit,
		cleanup: func() {
			s1.Close()
			s2.Close()
			s3.Close()
			bSigner.Close()
		},
	}
}

func makeValidTradeAuthz(f *ledgerProofFixture, memberID, audience, nonce string, fields []string) DisclosureAuthzRequest {
	return DisclosureAuthzRequest{
		Purpose:         PurposeSingleTradeProof,
		NetworkID:       f.netID,
		Audience:        audience,
		IssuedAtMs:      1765886400000,
		ExpiresAtMs:     1765890000000,
		NowMs:           1765886500000,
		Nonce:           nonce,
		RequestedFields: fields,
		Authenticated:   true,
		ActorRole:       RoleMember,
		ActorStatus:     StatusActive,
		ActorMemberID:   memberID,
		ActorNetworkID:  f.netID,
		SubjectMemberID: memberID,
		SubjectConsent:  true,
	}
}

func makeValidBalanceAuthz(f *ledgerProofFixture, memberID, audience, nonce string, fields []string) DisclosureAuthzRequest {
	req := makeValidTradeAuthz(f, memberID, audience, nonce, fields)
	req.Purpose = PurposeBalanceAttestation
	return req
}

func TestSelectiveEntryDisclosureEndToEndAndPrivacy(t *testing.T) {
	f := setupLedgerProofFixture(t)
	defer f.cleanup()

	audAlpha := "auditor-alpha.example.test"
	audBeta := "cooperative-beta.example.test"
	disclose := []string{"pseudonym", "amount", "status", "ledger_seq"}
	privateNote := "private-bicycle-repair-settlement-note"

	// 1. QuorumStateCheckpoint proof for Alice's entry in tx1.
	proofQuorum, err := BuildSelectiveEntryDisclosure(SelectiveEntryRequest{
		Snapshot:               f.snapshot,
		EntryID:                f.aliceEntry1ID,
		QuorumCheckpoint:       &f.quorumCP,
		Signer:                 f.bundleSigner,
		Authz:                  makeValidTradeAuthz(f, f.aliceAcctID, audAlpha, "nonce-entry-quorum-01", disclose),
		Audience:               audAlpha,
		PseudonymScopeMaterial: f.scopeMaterial,
		NetworkScopeSalt:       f.netScopeSalt,
		DiscloseFields:         disclose,
		Status:                 "completed",
		UnitCode:               "CRED",
		Note:                   privateNote,
	})
	if err != nil {
		t.Fatalf("BuildSelectiveEntryDisclosure (quorum): %v", err)
	}

	opts := VerifySelectiveProofOptions{
		BundleOpts: VerifyBundleOptions{
			ExpectedAudience:            audAlpha,
			ExpectedNetworkCommitmentID: f.netCommitID,
			ExpectedIssuerID:            f.bundleSigner.IssuerID(),
			NowMs:                       1765886500000,
			PublicKey:                   f.bundleSigner.PublicKey(),
		},
		QuorumVerifier:        f.quorumVerifier,
		ExpectedDomainContext: &f.snapshot.Context,
	}
	if err := VerifySelectiveEntryDisclosure(proofQuorum, opts); err != nil {
		t.Fatalf("VerifySelectiveEntryDisclosure (quorum): %v", err)
	}

	// Verify serialized JSON contains ZERO unrelated accounts, entries, counterparty IDs, or private notes.
	rawBytes, err := json.Marshal(proofQuorum)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	serialized := string(rawBytes)
	forbiddenSubstrings := []string{
		f.systemAcctID,
		f.aliceAcctID,
		f.bobAcctID,
		f.carolAcctID,
		f.tx1ID,
		f.tx2ID,
		f.aliceEntry1ID,
		f.bobEntry1ID,
		f.bobEntry2ID,
		f.carolEntry2ID,
		privateNote,
		"140000011",
		"110000006",
	}
	for _, sub := range forbiddenSubstrings {
		if strings.Contains(serialized, sub) {
			t.Fatalf("serialized SelectiveEntryProof leaked private/unrelated value %q", sub)
		}
	}

	// Verify only the 4 requested fields were disclosed.
	if len(proofQuorum.Bundle.DisclosedFields) != 4 {
		t.Fatalf("expected 4 disclosed fields, got %d", len(proofQuorum.Bundle.DisclosedFields))
	}

	// 2. Single SignedStateCheckpoint proof for a second audience -> unlinkable pairwise pseudonym!
	proofSingle, err := BuildSelectiveEntryDisclosure(SelectiveEntryRequest{
		Snapshot:               f.snapshot,
		EntryID:                f.aliceEntry1ID,
		Checkpoint:             &f.singleCP,
		Signer:                 f.bundleSigner,
		Authz:                  makeValidTradeAuthz(f, f.aliceAcctID, audBeta, "nonce-entry-single-02", disclose),
		Audience:               audBeta,
		PseudonymScopeMaterial: f.scopeMaterial,
		NetworkScopeSalt:       f.netScopeSalt,
		DiscloseFields:         disclose,
	})
	if err != nil {
		t.Fatalf("BuildSelectiveEntryDisclosure (single): %v", err)
	}
	optsSingle := VerifySelectiveProofOptions{
		BundleOpts: VerifyBundleOptions{
			ExpectedAudience:            audBeta,
			ExpectedNetworkCommitmentID: f.netCommitID,
			ExpectedIssuerID:            f.bundleSigner.IssuerID(),
			NowMs:                       1765886500000,
			PublicKey:                   f.bundleSigner.PublicKey(),
		},
		CheckpointVerifier:    f.singleVerifier,
		ExpectedDomainContext: &f.snapshot.Context,
	}
	if err := VerifySelectiveEntryDisclosure(proofSingle, optsSingle); err != nil {
		t.Fatalf("VerifySelectiveEntryDisclosure (single): %v", err)
	}

	var pseudoAlpha, pseudoBeta string
	for _, df := range proofQuorum.Bundle.DisclosedFields {
		if df.Name == "pseudonym" {
			pseudoAlpha = df.Value
		}
	}
	for _, df := range proofSingle.Bundle.DisclosedFields {
		if df.Name == "pseudonym" {
			pseudoBeta = df.Value
		}
	}
	if pseudoAlpha == "" || pseudoBeta == "" || pseudoAlpha == pseudoBeta {
		t.Fatalf("pairwise pseudonyms across audiences must be non-empty and distinct: %q vs %q", pseudoAlpha, pseudoBeta)
	}
}

func TestSelectiveEntryDisclosureNegativeControls(t *testing.T) {
	f := setupLedgerProofFixture(t)
	defer f.cleanup()

	aud := "verifier.example.test"
	disclose := []string{"pseudonym", "amount", "status", "ledger_seq"}

	// Fail-closed authz: break-glass denied.
	bgAuthz := makeValidTradeAuthz(f, f.aliceAcctID, aud, "nonce-neg-bg-0123456", disclose)
	bgAuthz.ActorIsBreakGlass = true
	if _, err := BuildSelectiveEntryDisclosure(SelectiveEntryRequest{
		Snapshot:               f.snapshot,
		EntryID:                f.aliceEntry1ID,
		QuorumCheckpoint:       &f.quorumCP,
		Signer:                 f.bundleSigner,
		Authz:                  bgAuthz,
		Audience:               aud,
		PseudonymScopeMaterial: f.scopeMaterial,
		NetworkScopeSalt:       f.netScopeSalt,
		DiscloseFields:         disclose,
	}); !errors.Is(err, ErrDisclosureDenied) {
		t.Fatalf("expected ErrDisclosureDenied for break-glass, got %v", err)
	}

	// Fail-closed authz: missing consent denied.
	noConsent := makeValidTradeAuthz(f, f.aliceAcctID, aud, "nonce-neg-nc-0123456", disclose)
	noConsent.SubjectConsent = false
	if _, err := BuildSelectiveEntryDisclosure(SelectiveEntryRequest{
		Snapshot:               f.snapshot,
		EntryID:                f.aliceEntry1ID,
		QuorumCheckpoint:       &f.quorumCP,
		Signer:                 f.bundleSigner,
		Authz:                  noConsent,
		Audience:               aud,
		PseudonymScopeMaterial: f.scopeMaterial,
		NetworkScopeSalt:       f.netScopeSalt,
		DiscloseFields:         disclose,
	}); !errors.Is(err, ErrDisclosureDenied) {
		t.Fatalf("expected ErrDisclosureDenied for missing consent, got %v", err)
	}

	// Fail-closed: requesting a field not approved in Authz.RequestedFields.
	narrowAuthz := makeValidTradeAuthz(f, f.aliceAcctID, aud, "nonce-neg-nr-0123456", []string{"amount", "status"})
	if _, err := BuildSelectiveEntryDisclosure(SelectiveEntryRequest{
		Snapshot:               f.snapshot,
		EntryID:                f.aliceEntry1ID,
		QuorumCheckpoint:       &f.quorumCP,
		Signer:                 f.bundleSigner,
		Authz:                  narrowAuthz,
		Audience:               aud,
		PseudonymScopeMaterial: f.scopeMaterial,
		NetworkScopeSalt:       f.netScopeSalt,
		DiscloseFields:         []string{"amount", "status", "pseudonym"},
	}); !errors.Is(err, ErrDisclosureDenied) {
		t.Fatalf("expected ErrDisclosureDenied when disclose exceeds authz fields, got %v", err)
	}

	// Fail-closed: reused salt via custom SaltFunc rejected.
	if _, err := BuildSelectiveEntryDisclosure(SelectiveEntryRequest{
		Snapshot:               f.snapshot,
		EntryID:                f.aliceEntry1ID,
		QuorumCheckpoint:       &f.quorumCP,
		Signer:                 f.bundleSigner,
		Authz:                  makeValidTradeAuthz(f, f.aliceAcctID, aud, "nonce-neg-sr-0123456", disclose),
		Audience:               aud,
		PseudonymScopeMaterial: f.scopeMaterial,
		NetworkScopeSalt:       f.netScopeSalt,
		DiscloseFields:         disclose,
		SaltFunc: func(string) ([]byte, error) {
			return detSalt("constant-reused-salt"), nil
		},
	}); !errors.Is(err, ErrDuplicateFieldSalt) {
		t.Fatalf("expected ErrDuplicateFieldSalt, got %v", err)
	}

	// Build a valid proof to mutate for verifier negative tests.
	validProof, err := BuildSelectiveEntryDisclosure(SelectiveEntryRequest{
		Snapshot:               f.snapshot,
		EntryID:                f.aliceEntry1ID,
		QuorumCheckpoint:       &f.quorumCP,
		Signer:                 f.bundleSigner,
		Authz:                  makeValidTradeAuthz(f, f.aliceAcctID, aud, "nonce-neg-ok-0123456", disclose),
		Audience:               aud,
		PseudonymScopeMaterial: f.scopeMaterial,
		NetworkScopeSalt:       f.netScopeSalt,
		DiscloseFields:         disclose,
	})
	if err != nil {
		t.Fatalf("valid build: %v", err)
	}
	baseOpts := VerifySelectiveProofOptions{
		BundleOpts: VerifyBundleOptions{
			ExpectedAudience:            aud,
			ExpectedNetworkCommitmentID: f.netCommitID,
			ExpectedIssuerID:            f.bundleSigner.IssuerID(),
			NowMs:                       1765886500000,
			PublicKey:                   f.bundleSigner.PublicKey(),
		},
		QuorumVerifier:        f.quorumVerifier,
		ExpectedDomainContext: &f.snapshot.Context,
	}

	// 1. Forged checkpoint signature MUST fail FIRST with ErrInvalidCheckpointBinding (even if bundle is also expired!).
	forgedCP := *validProof
	forgedQCP := cloneQuorumStateCheckpoint(validProof.QuorumCheckpoint)
	sigChars := []byte(forgedQCP.Attestations[0].SignatureHex)
	if sigChars[0] == 'a' {
		sigChars[0] = 'b'
	} else {
		sigChars[0] = 'a'
	}
	forgedQCP.Attestations[0].SignatureHex = string(sigChars)
	forgedCP.QuorumCheckpoint = forgedQCP
	expiredOpts := baseOpts
	expiredOpts.BundleOpts.NowMs = 1765999999000
	if err := VerifySelectiveEntryDisclosure(&forgedCP, expiredOpts); !errors.Is(err, ErrInvalidCheckpointBinding) {
		t.Fatalf("checkpoint verification must execute FIRST and fail with ErrInvalidCheckpointBinding, got %v", err)
	}

	// 2. Ambiguous both checkpoints set fails closed.
	bothCP := *validProof
	bothCP.Checkpoint = cloneSignedStateCheckpoint(&f.singleCP)
	if err := VerifySelectiveEntryDisclosure(&bothCP, baseOpts); !errors.Is(err, ErrInvalidCheckpointBinding) {
		t.Fatalf("expected ErrInvalidCheckpointBinding when both checkpoints set, got %v", err)
	}

	// 3. Tampered EntryInclusionProof leaf hash fails.
	tamperedLeaf := *validProof
	tamperedLeaf.EntryInclusionProof = cloneStatecommitInclusionProof(validProof.EntryInclusionProof)
	tamperedLeaf.EntryInclusionProof.LeafHash[0] ^= 0xff
	if err := VerifySelectiveEntryDisclosure(&tamperedLeaf, baseOpts); !errors.Is(err, ErrInvalidInclusionProof) {
		t.Fatalf("expected ErrInvalidInclusionProof for tampered leaf hash, got %v", err)
	}

	// 4. Tampered CommittedEntriesRoot fails binding check.
	tamperedRoot := *validProof
	tamperedRoot.CommittedEntriesRoot = detHex64("wrong-entries-root")
	if err := VerifySelectiveEntryDisclosure(&tamperedRoot, baseOpts); !errors.Is(err, ErrInvalidCheckpointBinding) {
		t.Fatalf("expected ErrInvalidCheckpointBinding for tampered committed_entries_root, got %v", err)
	}

	// 5. Wrong expected audience fails bundle check.
	wrongAudOpts := baseOpts
	wrongAudOpts.BundleOpts.ExpectedAudience = "other-aud.example.test"
	if err := VerifySelectiveEntryDisclosure(validProof, wrongAudOpts); !errors.Is(err, ErrAudienceMismatch) {
		t.Fatalf("expected ErrAudienceMismatch, got %v", err)
	}

	// 6. Wrong ExpectedDomainContext (cross-network replay) fails checkpoint binding.
	wrongDomain := f.snapshot.Context
	wrongDomain.NetworkID = "01950000-0000-7000-8000-000000000099"
	wrongDomainOpts := baseOpts
	wrongDomainOpts.ExpectedDomainContext = &wrongDomain
	if err := VerifySelectiveEntryDisclosure(validProof, wrongDomainOpts); !errors.Is(err, ErrInvalidCheckpointBinding) {
		t.Fatalf("expected ErrInvalidCheckpointBinding for cross-network domain, got %v", err)
	}
}

func TestSelectiveBalanceDisclosureEndToEndAndPrivacy(t *testing.T) {
	f := setupLedgerProofFixture(t)
	defer f.cleanup()

	aud := "credit-verifier.example.test"
	disclose := []string{"pseudonym", "balance", "effective_limit", "ledger_seq"}
	limit := int64(5000)

	proof, err := BuildSelectiveBalanceDisclosure(SelectiveBalanceRequest{
		Snapshot:               f.snapshot,
		AccountID:              f.bobAcctID,
		EffectiveLimit:         &limit,
		Checkpoint:             nil,
		QuorumCheckpoint:       &f.quorumCP,
		Signer:                 f.bundleSigner,
		Authz:                  makeValidBalanceAuthz(f, f.bobAcctID, aud, "nonce-bal-quorum-012", disclose),
		Audience:               aud,
		PseudonymScopeMaterial: f.scopeMaterial,
		NetworkScopeSalt:       f.netScopeSalt,
		DiscloseFields:         disclose,
	})
	if err != nil {
		t.Fatalf("BuildSelectiveBalanceDisclosure: %v", err)
	}

	opts := VerifySelectiveProofOptions{
		BundleOpts: VerifyBundleOptions{
			ExpectedAudience:            aud,
			ExpectedNetworkCommitmentID: f.netCommitID,
			ExpectedIssuerID:            f.bundleSigner.IssuerID(),
			NowMs:                       1765886500000,
			PublicKey:                   f.bundleSigner.PublicKey(),
		},
		QuorumVerifier:        f.quorumVerifier,
		ExpectedDomainContext: &f.snapshot.Context,
	}
	if err := VerifySelectiveBalanceDisclosure(proof, opts); err != nil {
		t.Fatalf("VerifySelectiveBalanceDisclosure: %v", err)
	}

	// Verify zero leakage of raw member UUIDv7s, other accounts, other balances, or transactions.
	raw, err := json.Marshal(proof)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	s := string(raw)
	for _, hidden := range []string{
		f.systemAcctID, f.aliceAcctID, f.bobAcctID, f.carolAcctID,
		f.tx1ID, f.tx2ID, "-250000017", "110000006",
	} {
		if strings.Contains(s, hidden) {
			t.Fatalf("SelectiveBalanceProof leaked hidden value %q", hidden)
		}
	}

	// Single-checkpoint mode also verifies cleanly.
	proofSingle, err := BuildSelectiveBalanceDisclosure(SelectiveBalanceRequest{
		Snapshot:               f.snapshot,
		AccountID:              f.bobAcctID,
		EffectiveLimit:         &limit,
		Checkpoint:             &f.singleCP,
		Signer:                 f.bundleSigner,
		Authz:                  makeValidBalanceAuthz(f, f.bobAcctID, aud, "nonce-bal-single-013", []string{"pseudonym", "balance"}),
		Audience:               aud,
		PseudonymScopeMaterial: f.scopeMaterial,
		NetworkScopeSalt:       f.netScopeSalt,
		DiscloseFields:         []string{"pseudonym", "balance"},
	})
	if err != nil {
		t.Fatalf("BuildSelectiveBalanceDisclosure (single): %v", err)
	}
	singleOpts := opts
	singleOpts.QuorumVerifier = nil
	singleOpts.CheckpointVerifier = f.singleVerifier
	if err := VerifySelectiveBalanceDisclosure(proofSingle, singleOpts); err != nil {
		t.Fatalf("VerifySelectiveBalanceDisclosure (single): %v", err)
	}

	// Tampered AccountInclusionProof rejected.
	badProof := *proof
	badProof.AccountInclusionProof = cloneStatecommitInclusionProof(proof.AccountInclusionProof)
	badProof.AccountInclusionProof.AuditPath[0][0] ^= 0x01
	if err := VerifySelectiveBalanceDisclosure(&badProof, opts); !errors.Is(err, ErrInvalidInclusionProof) {
		t.Fatalf("expected ErrInvalidInclusionProof for tampered audit path, got %v", err)
	}

	// Unknown account ID rejected at build time.
	if _, err := BuildSelectiveBalanceDisclosure(SelectiveBalanceRequest{
		Snapshot:               f.snapshot,
		AccountID:              "01950000-0000-7000-8000-000000009999",
		QuorumCheckpoint:       &f.quorumCP,
		Signer:                 f.bundleSigner,
		Authz:                  makeValidBalanceAuthz(f, "01950000-0000-7000-8000-000000009999", aud, "nonce-bal-miss-014", []string{"balance"}),
		Audience:               aud,
		PseudonymScopeMaterial: f.scopeMaterial,
		NetworkScopeSalt:       f.netScopeSalt,
		DiscloseFields:         []string{"balance"},
	}); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("expected ErrAccountNotFound, got %v", err)
	}
}

func TestPublicConservationBundleEndToEndAndNegativeControls(t *testing.T) {
	f := setupLedgerProofFixture(t)
	defer f.cleanup()

	bundle, err := BuildPublicConservationBundle(f.snapshot, f.quorumCP, f.netScopeSalt)
	if err != nil {
		t.Fatalf("BuildPublicConservationBundle: %v", err)
	}

	qv, err := VerifyPublicConservationBundle(bundle, f.quorumVerifier, &f.snapshot.Context)
	if err != nil {
		t.Fatalf("VerifyPublicConservationBundle: %v", err)
	}
	if len(qv.VerifiedSigners) != 2 || qv.Threshold != 2 {
		t.Fatalf("unexpected quorum verification: %+v", qv)
	}

	// Confirm ZERO private member/account/transaction data exists in serialized PublicConservationBundle.
	raw, err := json.Marshal(bundle)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	s := string(raw)
	for _, privateData := range []string{
		f.systemAcctID, f.aliceAcctID, f.bobAcctID, f.carolAcctID,
		f.tx1ID, f.tx2ID, f.aliceEntry1ID, f.bobEntry1ID, f.bobEntry2ID, f.carolEntry2ID,
		"-250000017", "250000017", "140000011", "110000006",
	} {
		if strings.Contains(s, privateData) {
			t.Fatalf("PublicConservationBundle leaked private data %q", privateData)
		}
	}

	// Reject unbalanced snapshot at build time.
	unbalanced := f.snapshot
	unbalanced.Accounts = append([]statecommit.AccountState(nil), f.snapshot.Accounts...)
	unbalanced.Accounts[1].Balance += 100
	if _, err := BuildPublicConservationBundle(unbalanced, f.quorumCP, f.netScopeSalt); err == nil {
		t.Fatalf("expected error for unbalanced snapshot")
	}

	// Reject non-zero NetBalanceSum.
	badBalSum := *bundle
	badBalSum.NetBalanceSum = 1
	if _, err := VerifyPublicConservationBundle(&badBalSum, f.quorumVerifier, &f.snapshot.Context); !errors.Is(err, ErrConservationNotZero) {
		t.Fatalf("expected ErrConservationNotZero for net_balance_sum=1, got %v", err)
	}

	// Reject non-zero NetEntrySum.
	badEntrySum := *bundle
	badEntrySum.NetEntrySum = -1
	if _, err := VerifyPublicConservationBundle(&badEntrySum, f.quorumVerifier, &f.snapshot.Context); !errors.Is(err, ErrConservationNotZero) {
		t.Fatalf("expected ErrConservationNotZero for net_entry_sum=-1, got %v", err)
	}

	// Reject ConservationVerified == false.
	badFlag := *bundle
	badFlag.PublicContext.ConservationVerified = false
	if _, err := VerifyPublicConservationBundle(&badFlag, f.quorumVerifier, &f.snapshot.Context); !errors.Is(err, ErrConservationNotZero) {
		t.Fatalf("expected ErrConservationNotZero for conservation_verified=false, got %v", err)
	}

	// Reject tampered AccountsRoot.
	badRoot := *bundle
	badRoot.AccountsRoot = detHex64("tampered-accounts-root")
	if _, err := VerifyPublicConservationBundle(&badRoot, f.quorumVerifier, &f.snapshot.Context); !errors.Is(err, ErrInvalidCheckpointBinding) {
		t.Fatalf("expected ErrInvalidCheckpointBinding for tampered accounts_root, got %v", err)
	}

	// Reject insufficient quorum (only 1 attestation when threshold is 2).
	weakQuorum := *bundle
	weakQuorum.QuorumCheckpoint = *cloneQuorumStateCheckpoint(&bundle.QuorumCheckpoint)
	weakQuorum.QuorumCheckpoint.Attestations = weakQuorum.QuorumCheckpoint.Attestations[:1]
	if _, err := VerifyPublicConservationBundle(&weakQuorum, f.quorumVerifier, &f.snapshot.Context); !errors.Is(err, ErrInvalidCheckpointBinding) {
		t.Fatalf("expected ErrInvalidCheckpointBinding for insufficient quorum, got %v", err)
	}
}
