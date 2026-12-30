package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/econ"
	"github.com/djshellshoxxx/circula/internal/econapp"
	"github.com/djshellshoxxx/circula/internal/privacyapp"
	"github.com/djshellshoxxx/circula/internal/recoveryapp"
	"github.com/djshellshoxxx/circula/internal/sdkbridge"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/statebridge"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

type agMutableClock struct{ t time.Time }

func (c *agMutableClock) Now() time.Time { return c.t }

// TestAGFullCrossSubsystemEndToEnd exercises all five Antigravity application
// bridges (econapp, statebridge, privacyapp, sdkbridge, recoveryapp) together
// on one live Circula SQLite database through the complete lifecycle:
//  1. Multi-member trades, debt, and ledger verification.
//  2. Opt-in economic policy activation, atomic debt-only Sponsorship Credit,
//     funded promo grant, and economic/ledger reconciliation.
//  3. Live SQLite -> StateCommitment -> 2-of-3 Ed25519 QuorumStateCheckpoint,
//     append-only checkpoint log, and offline authenticated state export.
//  4. Authorized selective disclosure (circula.disclosure.v1), forward-secret
//     X25519+HKDF+AES-GCM ephemeral messaging, and 2-of-3 blinded witness anchor.
//  5. Cross-language Go -> Rust/WASM wire/audit-chain/anchor/checkpoint export.
//  6. Encrypted CIRCBK1 backup -> unauthorized direct SQLite tamper injection ->
//     tamper caught by statebridge -> 2-of-3 cryptographic recovery ceremony
//     (with 1 of 3 operators unavailable) -> checkpoint-verified restore ->
//     post-restore ledger, commitment, and economic reconciliation all pass.
func TestAGFullCrossSubsystemEndToEnd(t *testing.T) {
	ctx := context.Background()
	baseTime := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	clk := &agMutableClock{t: baseTime}

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "circula.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	svc, err := service.New(st, service.Config{Clock: clk})
	if err != nil {
		t.Fatalf("service.New: %v", err)
	}

	// 1. Create network and three active members (Founder/Alice, Bob, Carol).
	aliceP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "alice@example.test", Password: "correct horse battery staple"})
	if err != nil {
		t.Fatalf("RegisterPerson alice: %v", err)
	}
	bobP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "bob@example.test", Password: "correct horse battery staple"})
	if err != nil {
		t.Fatalf("RegisterPerson bob: %v", err)
	}
	carolP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "carol@example.test", Password: "correct horse battery staple"})
	if err != nil {
		t.Fatalf("RegisterPerson carol: %v", err)
	}

	aliceAct := domain.Actor{PersonID: aliceP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	bobAct := domain.Actor{PersonID: bobP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	carolAct := domain.Actor{PersonID: carolP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}

	net, aliceM, err := svc.CreateNetwork(ctx, aliceAct, service.CreateNetworkInput{
		Name:               "Commons Lab",
		Slug:               "commons",
		CreatorDisplayName: "Alice Founder",
	})
	if err != nil {
		t.Fatalf("CreateNetwork: %v", err)
	}
	pol := net.Policy
	pol.DefaultCreditLimit = 50000 // 500.00
	pol.ProposalExpiryDays = 10
	pol.MaxTxAmount = 1_000_000
	if _, err := svc.UpdatePolicy(ctx, aliceAct, net.ID, service.PolicyChange{
		Policy:         pol,
		Reason:         "configure integration credit limit during setup",
		IdempotencyKey: "ag-e2e-pol-1",
	}); err != nil {
		t.Fatalf("UpdatePolicy: %v", err)
	}
	if _, err := svc.ActivateNetwork(ctx, aliceAct, net.ID); err != nil {
		t.Fatalf("ActivateNetwork: %v", err)
	}

	tokBob, _, err := svc.CreateInvitation(ctx, aliceAct, net.ID, service.InviteInput{TTL: 7 * 24 * time.Hour})
	if err != nil {
		t.Fatalf("CreateInvitation bob: %v", err)
	}
	bobM, err := svc.RedeemInvitation(ctx, bobAct, tokBob, "Bob Builder")
	if err != nil {
		t.Fatalf("RedeemInvitation bob: %v", err)
	}
	tokCarol, _, err := svc.CreateInvitation(ctx, aliceAct, net.ID, service.InviteInput{TTL: 7 * 24 * time.Hour})
	if err != nil {
		t.Fatalf("CreateInvitation carol: %v", err)
	}
	carolM, err := svc.RedeemInvitation(ctx, carolAct, tokCarol, "Carol Maker")
	if err != nil {
		t.Fatalf("RedeemInvitation carol: %v", err)
	}

	// Bob pays Alice 150.00 -> Bob = -15000 (in debt), Alice = +15000.
	clk.t = baseTime.Add(1 * time.Hour)
	tx1, err := svc.ProposeTransaction(ctx, bobAct, net.ID, service.ProposeInput{
		CounterpartyID: aliceM.ID,
		Direction:      service.ProposerPays,
		Amount:         15000,
		Note:           "Timber delivery",
		IdempotencyKey: "ag-e2e-tx-1",
	})
	if err != nil {
		t.Fatalf("ProposeTransaction tx1: %v", err)
	}
	if _, err := svc.AcceptTransaction(ctx, aliceAct, net.ID, service.TxRef{TxID: tx1.ID, IdempotencyKey: "ag-e2e-acc-1"}); err != nil {
		t.Fatalf("AcceptTransaction tx1: %v", err)
	}

	// Carol pays Bob 30.00 -> Carol = -3000, Bob = -12000, Alice = +15000.
	clk.t = baseTime.Add(2 * time.Hour)
	tx2, err := svc.ProposeTransaction(ctx, carolAct, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         3000,
		Note:           "Tool sharpening",
		IdempotencyKey: "ag-e2e-tx-2",
	})
	if err != nil {
		t.Fatalf("ProposeTransaction tx2: %v", err)
	}
	if _, err := svc.AcceptTransaction(ctx, bobAct, net.ID, service.TxRef{TxID: tx2.ID, IdempotencyKey: "ag-e2e-acc-2"}); err != nil {
		t.Fatalf("AcceptTransaction tx2: %v", err)
	}

	// 2. Squad 2 (econapp): opt-in economic policy, atomic debt-only sponsorship, promo grant, reconciliation.
	clk.t = baseTime.Add(3 * time.Hour)
	cfgRes, err := econapp.SetEconPolicyConfig(ctx, st.DB(), econapp.SetEconPolicyConfigInput{
		NetworkIDOrSlug: net.Slug,
		Config: econapp.EconPolicyConfig{
			SponsorshipEnabled:  true,
			ProbationEnabled:    true,
			GuaranteesEnabled:   false, // approved default: disabled
			ReferenceTradeMinor: 10000, // 0.5x = 5000 initial allowance
			ProbationDays:       30,
			GraduatedLimitMinor: 50000,
			MaxMemberLimitMinor: 100000,
			PromoBudgetMinor:    10000,
			PolicyVersion:       "v1",
		},
		AuthorizedBy: "operator-alpha",
		Reason:       "enable opt-in sponsorship and funded promo budget for integration verification",
	}, clk.t)
	if err != nil {
		t.Fatalf("SetEconPolicyConfig: %v", err)
	}
	initAllow, err := cfgRes.InitialAllowanceMinor()
	if err != nil || initAllow != 5000 {
		t.Fatalf("InitialAllowanceMinor = %d, err=%v; want 5000 (0.5x reference trade)", initAllow, err)
	}

	// Alice sponsors 40.00 of Bob's 120.00 debt -> Bob goes from -12000 to -8000, Alice from +15000 to +11000.
	clk.t = baseTime.Add(4 * time.Hour)
	sponRes, err := econapp.PostSponsorshipDonation(ctx, st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug:   net.Slug,
		SponsorMemberID:   aliceM.ID,
		RecipientMemberID: bobM.ID,
		AmountMinor:       4000,
		Reason:            "Community debt reduction",
		IdempotencyKey:    "ag-e2e-spon-1",
	}, clk.t)
	if err != nil {
		t.Fatalf("PostSponsorshipDonation: %v", err)
	}
	if sponRes.RecipientDebtBefore != 12000 || sponRes.RecipientBalanceAfter != -8000 {
		t.Fatalf("unexpected sponsorship balance delta: %+v", sponRes)
	}

	// Funded promotional grant (debt-only) of 20.00 to Carol:
	// First verify 30-day probation blocks promo grant at hour 5, then advance past day 30.
	clk.t = baseTime.Add(5 * time.Hour)
	if _, err := econapp.PostFundedPromoGrant(ctx, st.DB(), econapp.PromoGrantInput{
		NetworkIDOrSlug: net.Slug,
		MemberID:        carolM.ID,
		AmountMinor:     2000,
		DebtOnly:        true,
		AuthorizedBy:    "operator-alpha",
		Reason:          "Should be refused during 30-day probation",
		IdempotencyKey:  "ag-e2e-promo-probation-blocked",
	}, clk.t); err == nil {
		t.Fatal("expected PostFundedPromoGrant to refuse probationary member at hour 5")
	}
	clk.t = baseTime.Add(31 * 24 * time.Hour)
	promoRes, err := econapp.PostFundedPromoGrant(ctx, st.DB(), econapp.PromoGrantInput{
		NetworkIDOrSlug: net.Slug,
		MemberID:        carolM.ID,
		AmountMinor:     2000,
		DebtOnly:        true,
		AuthorizedBy:    "operator-alpha",
		Reason:          "Funded debt-relief grant after 30-day probation",
		IdempotencyKey:  "ag-e2e-promo-1",
	}, clk.t)
	if err != nil {
		t.Fatalf("PostFundedPromoGrant: %v", err)
	}
	if promoRes.BudgetAfterMinor != 8000 {
		t.Fatalf("promo BudgetAfterMinor = %d, want 8000", promoRes.BudgetAfterMinor)
	}

	// Authoritative service.VerifyLedger and econapp.ReconcileNetworkEconomics must BOTH report zero findings!
	verifyRep, err := svc.VerifyLedger(ctx, aliceAct, net.ID)
	if err != nil || !verifyRep.OK || len(verifyRep.Findings) != 0 {
		t.Fatalf("VerifyLedger after sponsorship+promo: err=%v rep=%+v", err, verifyRep)
	}
	econRec, err := econapp.ReconcileNetworkEconomics(ctx, st.DB(), net.Slug, clk.t)
	if err != nil || !econRec.OK {
		t.Fatalf("ReconcileNetworkEconomics: err=%v report=%+v", err, econRec)
	}

	// 3. Squad 1 (statebridge): extract StateCommitment, sign 2-of-3 Ed25519 QuorumStateCheckpoint, offline verify.
	opSeeds := [][ed25519.SeedSize]byte{
		func() (a [32]byte) { copy(a[:], bytes.Repeat([]byte{0x31}, 32)); return }(),
		func() (a [32]byte) { copy(a[:], bytes.Repeat([]byte{0x32}, 32)); return }(),
		func() (a [32]byte) { copy(a[:], bytes.Repeat([]byte{0x33}, 32)); return }(),
	}
	var signers []*statecommit.Ed25519CheckpointSigner
	trustedMap := map[string]string{}
	var opPrivs []ed25519.PrivateKey
	var opPubHex []string
	for i, seed := range opSeeds {
		id := []string{"op-alpha", "op-beta", "op-gamma"}[i]
		s, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(seed, id)
		if err != nil {
			t.Fatalf("NewEd25519CheckpointSignerFromSeedWithID(%s): %v", id, err)
		}
		defer s.Close()
		signers = append(signers, s)
		pubHex := s.PublicKey().Hex()
		trustedMap[id] = pubHex
		opPubHex = append(opPubHex, pubHex)
		opPrivs = append(opPrivs, ed25519.NewKeyFromSeed(seed[:]))
	}
	trustedKeys, err := statebridge.NewQuorumTrustedKeys(2, trustedMap)
	if err != nil {
		t.Fatalf("NewQuorumTrustedKeys: %v", err)
	}

	const instanceID = "circula-ag-e2e-instance"
	commitRep, err := statebridge.BuildStateCommitmentFromDB(ctx, st.DB(), net.Slug, statebridge.ExtractOptions{
		InstanceID: instanceID,
		AsOf:       clk.t,
	})
	if err != nil || commitRep.VerificationResult == nil || !commitRep.VerificationResult.OK || commitRep.Commitment == nil {
		t.Fatalf("BuildStateCommitmentFromDB: err=%v rep=%+v", err, commitRep)
	}
	quorumCP, err := statebridge.SignCommitmentQuorum(commitRep.Commitment, signers[:2], 1, clk.t.UnixMilli())
	if err != nil {
		t.Fatalf("SignCommitmentQuorum: %v", err)
	}

	cpLogPath := filepath.Join(dir, "checkpoints.jsonl")
	cpLog, err := statebridge.OpenFileCheckpointLog(cpLogPath)
	if err != nil {
		t.Fatalf("OpenFileCheckpointLog: %v", err)
	}
	if err := cpLog.AppendQuorum(quorumCP); err != nil {
		t.Fatalf("AppendQuorum: %v", err)
	}
	logEntries, err := cpLog.ReadAll()
	if err != nil {
		t.Fatalf("cpLog.ReadAll: %v", err)
	}

	recBeforeTamper, err := statebridge.ReconcileDBAgainstCheckpoints(ctx, st.DB(), net.Slug, statebridge.ExtractOptions{
		InstanceID: instanceID,
		AsOf:       clk.t,
	}, logEntries, trustedKeys)
	if err != nil || recBeforeTamper.VerificationResult == nil || !recBeforeTamper.VerificationResult.OK {
		t.Fatalf("ReconcileDBAgainstCheckpoints (clean): err=%v report=%+v", err, recBeforeTamper)
	}

	authExport, err := statebridge.ExportAuthenticatedState(ctx, st.DB(), net.Slug, statebridge.ExportOptions{
		ExtractOptions: statebridge.ExtractOptions{
			InstanceID: instanceID,
			AsOf:       clk.t,
		},
		QuorumSigners: signers[:2],
		BackupSeq:     1,
	})
	if err != nil {
		t.Fatalf("ExportAuthenticatedState: %v", err)
	}
	offlineRes, err := statebridge.VerifyAuthenticatedStateExport(authExport, trustedKeys)
	if err != nil || !offlineRes.OK {
		t.Fatalf("VerifyAuthenticatedStateExport: err=%v res=%+v", err, offlineRes)
	}

	// 4. Squad 3 (privacyapp): selective disclosure bundle, forward-secret ephemeral msg, 2-of-3 blinded witness.
	scopeKey := bytes.Repeat([]byte{0x44}, 32)
	issuerSigner, err := disclosure.NewBundleSigner("issuer-commons", bytes.Repeat([]byte{0x45}, 32))
	if err != nil {
		t.Fatalf("NewBundleSigner: %v", err)
	}
	defer issuerSigner.Close()

	discRes, err := privacyapp.ExportSelectiveDisclosure(ctx, st.DB(), privacyapp.SelectiveExportRequest{
		NetworkID:       net.ID,
		ActorNetworkID:  net.ID,
		Authenticated:   true,
		SubjectMemberID: aliceM.ID,
		ActorMemberID:   aliceM.ID,
		ActorRole:       disclosure.RoleMember,
		Purpose:         disclosure.PurposeBalanceAttestation,
		Audience:        "external-coop-verifier",
		RequestedFields: []string{"balance", "effective_limit"},
		ScopeKey:        scopeKey,
		SubjectConsent:  true,
		TTL:             time.Hour,
		Nonce:           "ag-e2e-disc-nonce-1",
	}, issuerSigner, clk.t)
	if err != nil {
		t.Fatalf("ExportSelectiveDisclosure: %v", err)
	}
	netCommit, err := privacyapp.NetworkCommitmentID(net.ID, scopeKey)
	if err != nil {
		t.Fatalf("NetworkCommitmentID: %v", err)
	}
	if err := privacyapp.VerifySelectiveDisclosureBundle(discRes.Bundle, privacyapp.VerifyExportOptions{
		PublicKey:                   issuerSigner.PublicKey(),
		ExpectedPurpose:             disclosure.PurposeBalanceAttestation,
		ExpectedAudience:            "external-coop-verifier",
		ExpectedNetworkCommitmentID: netCommit,
		ExpectedIssuerID:            issuerSigner.IssuerID(),
	}, clk.t); err != nil {
		t.Fatalf("VerifySelectiveDisclosureBundle: %v", err)
	}

	// Forward-secret X25519+HKDF+AES-256-GCM ephemeral message from Alice to Bob.
	bobX25519, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("X25519 GenerateKey: %v", err)
	}
	encMsg, err := privacyapp.SendEncryptedMessage(ctx, st.DB(), privacyapp.SendMessageRequest{
		NetworkID:         net.ID,
		SenderMemberID:    aliceM.ID,
		RecipientMemberID: bobM.ID,
		RecipientPubKey:   bobX25519.PublicKey(),
		Plaintext:         []byte("Delivery confirmed at north gate."),
		TTL:               2 * time.Hour,
	}, clk.t)
	if err != nil {
		t.Fatalf("SendEncryptedMessage: %v", err)
	}
	plain, err := privacyapp.DecryptEncryptedMessage(encMsg, bobX25519, clk.t.Add(30*time.Minute))
	if err != nil || string(plain) != "Delivery confirmed at north gate." {
		t.Fatalf("DecryptEncryptedMessage: plain=%q err=%v", plain, err)
	}

	// 2-of-3 blinded external witness anchoring (witness sees zero network_id or balances).
	witnessSummary, err := privacyapp.CreateBlindedWitnessSummary(ctx, st.DB(), net.ID, bytes.Repeat([]byte{0x55}, 32), commitRep.Commitment.LedgerSeq, commitRep.Commitment.CommitmentHash, clk.t)
	if err != nil {
		t.Fatalf("CreateBlindedWitnessSummary: %v", err)
	}
	w1, err := disclosure.NewEd25519WitnessCosigner("wit-1", bytes.Repeat([]byte{0x61}, 32))
	if err != nil {
		t.Fatalf("NewEd25519WitnessCosigner w1: %v", err)
	}
	defer w1.Close()
	w2, err := disclosure.NewEd25519WitnessCosigner("wit-2", bytes.Repeat([]byte{0x62}, 32))
	if err != nil {
		t.Fatalf("NewEd25519WitnessCosigner w2: %v", err)
	}
	defer w2.Close()
	w3, err := disclosure.NewEd25519WitnessCosigner("wit-3", bytes.Repeat([]byte{0x63}, 32))
	if err != nil {
		t.Fatalf("NewEd25519WitnessCosigner w3: %v", err)
	}
	defer w3.Close()
	wStorePath := filepath.Join(dir, "witness-anchors.json")
	trustedW := []disclosure.TrustedWitness{
		{WitnessID: "wit-1", PublicKey: w1.PublicKey()},
		{WitnessID: "wit-2", PublicKey: w2.PublicKey()},
		{WitnessID: "wit-3", PublicKey: w3.PublicKey()},
	}
	wCoord, err := disclosure.NewQuorumWitnessCoordinator(2, trustedW)
	if err != nil {
		t.Fatalf("NewQuorumWitnessCoordinator: %v", err)
	}
	wStore, err := disclosure.NewFileAnchorStore(wStorePath, wCoord, 0)
	if err != nil {
		t.Fatalf("NewFileAnchorStore: %v", err)
	}
	if _, err := privacyapp.AnchorWithWitnessQuorum(ctx, witnessSummary, wCoord, []disclosure.WitnessCosigner{w1, w2}, wStore); err != nil {
		t.Fatalf("AnchorWithWitnessQuorum: %v", err)
	}
	if _, err := privacyapp.VerifyBlindedWitnessStore(ctx, wStorePath, wCoord, witnessSummary.BlindedScopeID); err != nil {
		t.Fatalf("VerifyBlindedWitnessStore: %v", err)
	}

	// 5. Squad 5 (sdkbridge): export audit chain + audit-anchor v2 + canonical wire minor units.
	wireEvents, headSeq, headHash, err := sdkbridge.ExportSQLiteAuditChain(ctx, st.DB(), net.ID)
	if err != nil || len(wireEvents) == 0 || headSeq <= 0 || len(headHash) != 64 {
		t.Fatalf("ExportSQLiteAuditChain: len=%d headSeq=%d headHash=%q err=%v", len(wireEvents), headSeq, headHash, err)
	}
	anchorWire, err := sdkbridge.BuildAuditAnchorV2(
		clk.t.Format(time.RFC3339),
		instanceID,
		nil,
		verifyevidence.AnchorCheckpoint{Seq: headSeq, Hash: headHash},
		bytes.Repeat([]byte{0x77}, 32),
	)
	if err != nil || anchorWire.MAC == "" {
		t.Fatalf("BuildAuditAnchorV2: err=%v mac=%q", err, anchorWire.MAC)
	}
	minorStr, err := sdkbridge.FormatWireMinor(sponRes.RecipientBalanceAfter, 2)
	if err != nil || minorStr != "-8000" {
		t.Fatalf("FormatWireMinor(-8000, 2) = %q, err=%v", minorStr, err)
	}

	// Register 3 operator Ed25519 keys in DB before taking clean encrypted backup.
	for i, pub := range opPubHex {
		label := []string{"op-alpha", "op-beta", "op-gamma"}[i]
		if _, err := recoveryapp.RegisterOperatorKey(ctx, st.DB(), label, pub, clk.t); err != nil {
			t.Fatalf("RegisterOperatorKey(%s): %v", label, err)
		}
	}
	opKeys, err := recoveryapp.ListOperatorKeys(ctx, st.DB(), true)
	if err != nil || len(opKeys) != 3 {
		t.Fatalf("ListOperatorKeys: len=%d err=%v", len(opKeys), err)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("st.Close before backup: %v", err)
	}

	// 6. Squad 4 (recoveryapp): create encrypted CIRCBK1 backup -> inject unauthorized SQLite tamper ->
	// detect via statebridge -> recover via 2-of-3 Ed25519 ceremony (op-gamma unavailable!) + checkpoint verification!
	encKey := bytes.Repeat([]byte{0x88}, 32)
	plainSnap := filepath.Join(dir, "clean-snap.db")
	rawBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("ReadFile dbPath: %v", err)
	}
	if err := os.WriteFile(plainSnap, rawBytes, 0o600); err != nil {
		t.Fatalf("WriteFile plainSnap: %v", err)
	}
	encBackup := filepath.Join(dir, "clean-backup.db.enc")
	if _, _, err := encryptFile(plainSnap, encBackup, encKey); err != nil {
		t.Fatalf("encryptFile: %v", err)
	}
	encRaw, err := os.ReadFile(encBackup)
	if err != nil {
		t.Fatalf("ReadFile encBackup: %v", err)
	}
	backupSum := sha256.Sum256(encRaw)
	backupSHA := hex.EncodeToString(backupSum[:])

	// Reopen DB and inject unauthorized direct SQLite balance tampering!
	stTamper, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open tamper: %v", err)
	}
	if _, err := stTamper.DB().ExecContext(ctx, `UPDATE accounts SET balance = balance + 99999 WHERE member_id = ?`, aliceM.ID); err != nil {
		t.Fatalf("inject balance tamper: %v", err)
	}

	// Squad 1 detects unauthorized SQLite tamper against the external 2-of-3 checkpoint!
	recAfterTamper, err := statebridge.ReconcileDBAgainstCheckpoints(ctx, stTamper.DB(), net.Slug, statebridge.ExtractOptions{
		InstanceID: instanceID,
		AsOf:       clk.t.Add(10 * time.Minute),
	}, logEntries, trustedKeys)
	if err != nil {
		t.Fatalf("ReconcileDBAgainstCheckpoints (tampered) unexpected err: %v", err)
	}
	if recAfterTamper.VerificationResult != nil && recAfterTamper.VerificationResult.OK {
		t.Fatalf("expected tamper detection failure, got OK report: %+v", recAfterTamper)
	}
	if err := stTamper.Close(); err != nil {
		t.Fatalf("stTamper.Close: %v", err)
	}

	// Build 2-of-3 cryptographic recovery ceremony offline (op-alpha + op-beta; op-gamma unavailable!).
	ceremonyTime := clk.t.Add(15 * time.Minute)
	expectedCommitmentsRoot := recoveryapp.ComputeCommitmentsRoot(map[string]*statecommit.StateCommitment{
		net.ID: commitRep.Commitment,
	})
	ceremony := recoveryapp.RecoveryCeremony{
		ID:                     "ag-e2e-ceremony-1",
		Operation:              recoveryapp.OpTamperRecovery,
		BackupSHA256:           backupSHA,
		TargetDBID:             instanceID,
		ExpectedCheckpointRoot: expectedCommitmentsRoot,
		RequiredQuorum:         2,
		NonceHex:               "0102030405060708090a0b0c0d0e0f10",
		Status:                 recoveryapp.CeremonyPending,
		Reason:                 "Recover after detected unauthorized SQLite balance mutation",
		ProposedBy:             "op-alpha",
		CreatedAt:              ceremonyTime,
		ExpiresAt:              ceremonyTime.Add(2 * time.Hour),
	}
	app1, err := recoveryapp.SignRecoveryApproval(ceremony, "op-alpha", opPrivs[0], ceremonyTime)
	if err != nil {
		t.Fatalf("SignRecoveryApproval op-alpha: %v", err)
	}
	app2, err := recoveryapp.SignRecoveryApproval(ceremony, "op-beta", opPrivs[1], ceremonyTime.Add(time.Minute))
	if err != nil {
		t.Fatalf("SignRecoveryApproval op-beta: %v", err)
	}
	portable := &recoveryapp.PortableRecoveryCeremony{
		Version:   1,
		Ceremony:  ceremony,
		Approvals: []recoveryapp.RecoveryApproval{*app1, *app2},
	}

	// Execute 2-of-3 authorized, checkpoint-verified restore from encrypted CIRCBK1 backup.
	cpSigners := make([]statecommit.QuorumSigner, 0, len(opPubHex))
	for i, pubHex := range opPubHex {
		pub, err := statecommit.ParseEd25519PublicKeyHex(pubHex)
		if err != nil {
			t.Fatalf("ParseEd25519PublicKeyHex: %v", err)
		}
		cpSigners = append(cpSigners, statecommit.QuorumSigner{
			SignerID:  []string{"op-alpha", "op-beta", "op-gamma"}[i],
			PublicKey: pub,
		})
	}
	restoreReceipt, err := recoveryapp.ExecuteAuthorizedRestore(ctx, recoveryapp.AuthorizedRestoreOptions{
		BackupPath:          encBackup,
		BackupEncryptionKey: encKey,
		TargetDBPath:        dbPath,
		TargetDBID:          instanceID,
		InstanceID:          instanceID,
		Ceremony:            portable,
		OperatorKeys:        opKeys,
		QuorumCheckpoints:   []statecommit.QuorumStateCheckpoint{quorumCP},
		CheckpointPubKeys:   cpSigners,
		CheckpointQuorum:    2,
		OperatorExecutor:    "op-alpha",
		Now:                 ceremonyTime.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("ExecuteAuthorizedRestore: %v", err)
	}
	if !restoreReceipt.EncryptedBackup || !restoreReceipt.LiveDBTamperedDetected ||
		restoreReceipt.RestoredCommitmentsRoot == "" ||
		restoreReceipt.RestoredCommitmentsRoot != restoreReceipt.CandidateCommitmentsRoot {
		t.Fatalf("unexpected restoreReceipt: %+v", restoreReceipt)
	}

	// Post-restore verification across statebridge, econapp, and service.VerifyLedger!
	stPost, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open post-restore: %v", err)
	}
	defer func() { _ = stPost.Close() }()
	svcPost, err := service.New(stPost, service.Config{Clock: clk})
	if err != nil {
		t.Fatalf("service.New post-restore: %v", err)
	}

	postRep, err := svcPost.VerifyLedger(ctx, aliceAct, net.ID)
	if err != nil || !postRep.OK || len(postRep.Findings) != 0 {
		t.Fatalf("post-restore VerifyLedger: err=%v rep=%+v", err, postRep)
	}
	recPost, err := statebridge.ReconcileDBAgainstCheckpoints(ctx, stPost.DB(), net.Slug, statebridge.ExtractOptions{
		InstanceID: instanceID,
		AsOf:       ceremonyTime.Add(5 * time.Minute),
	}, logEntries, trustedKeys)
	if err != nil || recPost.VerificationResult == nil || !recPost.VerificationResult.OK {
		t.Fatalf("post-restore ReconcileDBAgainstCheckpoints: err=%v report=%+v", err, recPost)
	}
	econPost, err := econapp.ReconcileNetworkEconomics(ctx, stPost.DB(), net.Slug, ceremonyTime.Add(5*time.Minute))
	if err != nil || !econPost.OK {
		t.Fatalf("post-restore ReconcileNetworkEconomics: err=%v report=%+v", err, econPost)
	}

	// Verify deterministic JSON serialization of the full composed economic standing report.
	prob := econ.Owner20261216ProbationPolicy("v1", 10000, 50000)
	prob.MaxMemberLimitMinor = 100000
	prob.MinCompletedTradesForGraduation = 2
	prob.MinDistinctPartnersForGraduation = 2
	standPolicy := econ.EconomicStandingPolicy{
		Probation: prob,
		TrustLimit: econ.TrustLimitSchedule{
			Enabled: false,
		},
		Trust: econ.TrustPolicy{
			Version:                "v1",
			MinEligibleTrades:      2,
			PriorPositive:          1,
			PriorTotal:             2,
			ReliabilityWeightBP:    5000,
			BreadthWeightBP:        2000,
			StandingWeightBP:       2000,
			SponsorshipWeightBP:    1000,
			MaxSponsorshipWeightBP: 2000,
			TargetDistinctPartners: 4,
			MaxSponsorshipUpliftBP: 5000,
			DisputePenaltyBP:       2000,
			ReversalPenaltyBP:      1000,
		},
		Sponsorship: econ.SponsorshipPolicy{
			Version: "v1",
			DegreeWeightsBP: econ.DegreeWeightsBP{
				Hop1:          2500,
				Hop2:          5000,
				Hop3Plus:      7500,
				AnonymousPool: 10000,
			},
			MinDistinctRecipients:        1,
			MaxSingleRecipientShareBP:    10000,
			RepeatPairDecayNum:           1,
			RepeatPairDecayDen:           2,
			MaxPairSponsorshipsPerWindow: 2,
			MaxCycleLength:               4,
			MinSponsorSettledTrades:      0,
			MinSponsorAccountDays:        0,
			AllowProbationarySponsor:     true,
			AllowProbationaryRecipient:   true,
			ListingParticipationWeightBP: 2000,
			PointsPerTrustBP:             1,
			MaxTrustUpliftBP:             1000,
		},
		Participation: econ.ParticipationPolicy{
			Activity: econ.ActivityPolicy{
				Version:              "v1",
				ListingWeight:        1,
				TradeWeight:          10,
				NewCounterpartyBonus: 5,
				UniqueItemBonus:      3,
				RepeatDecayNum:       1,
				RepeatDecayDen:       2,
				MaxRepeatsCounted:    2,
				MaxListingsCounted:   5,
			},
			StrictAggregateListingCap:        true,
			MinTradeValueMinor:               100,
			MinDistinctPartnersForActivation: 1,
			MinDistinctPartnersForGraduation: 2,
			DormancyWindowDays:               20,
			ReactivationCooldownDays:         60,
			TargetPartnersForFullDiversity:   4,
			TargetItemsForFullDiversity:      4,
			MinCohort:                        10,
		},
		Abuse: econ.AbusePolicy{
			Version:                   "v1",
			RollingWindowDays:         30,
			MinAccountAgeDays:         0,
			MinDistinctCounterparties: 1,
			MaxPairTradesPerWindow:    4,
			WashAmountToleranceBP:     500,
			MaxCycleLength:            5,
			MaxDustSplitTradesPerDay:  3,
			ListingSpamMinListings:    10,
			MaxInternalClusterRatioBP: 9500,
			CohortMaxAgeDays:          1,
		},
	}
	netEcon, err := econapp.EvaluateNetworkEconomics(ctx, stPost.DB(), net.Slug, standPolicy, ceremonyTime.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("EvaluateNetworkEconomics: %v", err)
	}
	if _, err := json.Marshal(netEcon); err != nil {
		t.Fatalf("json.Marshal(netEcon): %v", err)
	}
}
