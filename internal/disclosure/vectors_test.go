package disclosure

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/djshellshoxxx/circula/internal/statecommit"
)

type disclosureVectorFile struct {
	Protocol                      string                     `json:"protocol"`
	Version                       string                     `json:"version"`
	IssuerSeedHex                 string                     `json:"issuer_seed_hex"`
	IssuerPublicKeyHex            string                     `json:"issuer_public_key_hex"`
	IssuerID                      string                     `json:"issuer_id"`
	ScopeKeyHex                   string                     `json:"pseudonym_scope_seed_hex"`
	WitnessScopeSaltHex           string                     `json:"witness_scope_salt_hex"`
	NetworkID                     string                     `json:"network_id"`
	NetworkCommitmentID           string                     `json:"network_commitment_id"`
	PseudonymUnlinkabilityVectors []pseudonymVector          `json:"pseudonym_unlinkability_vectors"`
	ValidBundles                  []validBundleVector        `json:"valid_bundles"`
	NegativeBundleControls        []negativeBundleControl    `json:"negative_bundle_controls"`
	AuthzVectors                  []authzConformanceVector   `json:"authz_vectors"`
	WitnessVectors                []witnessConformanceVector `json:"witness_vectors"`
}

type committedFieldVector struct {
	Name       string `json:"name"`
	Value      string `json:"value"`
	SaltHex    string `json:"salt_hex"`
	Commitment string `json:"commitment"`
}

type pseudonymVector struct {
	ID         string `json:"id"`
	SubjectID  string `json:"subject_id"`
	AudienceA  string `json:"audience_a"`
	AudienceB  string `json:"audience_b"`
	PseudonymA string `json:"pseudonym_a"`
	PseudonymB string `json:"pseudonym_b"`
}

type validBundleVector struct {
	ID                    string                 `json:"id"`
	Description           string                 `json:"description"`
	AllCommittedFields    []committedFieldVector `json:"all_committed_fields"`
	OmittedFields         []string               `json:"omitted_fields"`
	NowMs                 int64                  `json:"now_ms"`
	SigningPreimageSHA256 string                 `json:"signing_preimage_sha256"`
	Bundle                DisclosureBundle       `json:"bundle"`
}

type negativeBundleControl struct {
	ID                string           `json:"id"`
	Description       string           `json:"description"`
	ExpectSchemaValid bool             `json:"expect_schema_valid"`
	ExpectedError     string           `json:"expected_error"`
	NowMs             int64            `json:"now_ms"`
	ExpectedAudience  string           `json:"expected_audience"`
	Bundle            DisclosureBundle `json:"bundle"`
}

type authzConformanceVector struct {
	ID       string                 `json:"id"`
	Input    DisclosureAuthzRequest `json:"input"`
	Expected AuthorizationDecision  `json:"expected"`
}

type witnessConformanceVector struct {
	ID                      string                   `json:"id"`
	NetworkID               string                   `json:"network_id"`
	ScopeSaltHex            string                   `json:"scope_salt_hex"`
	BlindedScopeID          string                   `json:"blinded_scope_id"`
	CanonicalPreimageSHA256 string                   `json:"canonical_preimage_sha256"`
	Summary                 WitnessCheckpointSummary `json:"summary"`
	Witnesses               []witnessKeyVector       `json:"witnesses"`
	Threshold               int                      `json:"threshold"`
	Attestations            []WitnessAttestation     `json:"attestations"`
}

type witnessKeyVector struct {
	WitnessID    string `json:"witness_id"`
	SeedHex      string `json:"seed_hex"`
	PublicKeyHex string `json:"public_key_hex"`
}

func fixedVectorBytes(label string) []byte {
	sum := sha256.Sum256([]byte("circula-disclosure-vector-v1:" + label))
	return sum[:]
}

func fixedVectorHex(label string) string {
	return hex.EncodeToString(fixedVectorBytes(label))
}

func buildDeterministicVectors(t *testing.T) disclosureVectorFile {
	t.Helper()

	issuerSeed := fixedVectorBytes("issuer-seed-01")
	signer, err := NewBundleSigner("issuer-example-01", issuerSeed)
	if err != nil {
		t.Fatalf("NewBundleSigner: %v", err)
	}
	defer signer.Close()

	scopeKey := fixedVectorBytes("pseudonym-scope-key-01")
	witnessSalt := fixedVectorBytes("witness-scope-salt-01")
	networkID := "01950000-0000-7000-8000-000000000010"
	subjectID := "01950000-0000-7000-8000-000000000101"
	counterpartyID := "01950000-0000-7000-8000-000000000102"
	tradeRef := "01950000-0000-7000-8000-000000000201"
	admin1 := "01950000-0000-7000-8000-000000000190"
	admin2 := "01950000-0000-7000-8000-000000000191"

	netCommit, err := BlindedScopeID(networkID, witnessSalt)
	if err != nil {
		t.Fatalf("BlindedScopeID: %v", err)
	}

	audAlpha := "auditor-alpha.example.test"
	audBeta := "cooperative-beta.example.test"
	pseudoAlpha, err := DeriveScopedPseudonym(scopeKey, networkID, audAlpha, subjectID)
	if err != nil {
		t.Fatalf("DeriveScopedPseudonym alpha: %v", err)
	}
	pseudoBeta, err := DeriveScopedPseudonym(scopeKey, networkID, audBeta, subjectID)
	if err != nil {
		t.Fatalf("DeriveScopedPseudonym beta: %v", err)
	}

	pubCtx := PublicVerificationContext{
		ProtocolVersion:      ProtocolVersionV1,
		NetworkCommitmentID:  netCommit,
		LedgerSeq:            17,
		AuditSeq:             42,
		AuditHash:            fixedVectorHex("audit-head-42"),
		StateRoot:            fixedVectorHex("state-root-17"),
		ConservationVerified: true,
	}

	// Helper to convert FieldInputs to committedFieldVector list (sorted by name).
	buildValid := func(
		id, desc string,
		purpose DisclosurePurpose,
		audience, nonce string,
		inputs []FieldInput,
		discloseNames, omittedNames []string,
	) validBundleVector {
		tree, err := BuildFieldTree(inputs)
		if err != nil {
			t.Fatalf("%s BuildFieldTree: %v", id, err)
		}
		disclosed, err := tree.SelectDisclosedFields(purpose, discloseNames)
		if err != nil {
			t.Fatalf("%s SelectDisclosedFields: %v", id, err)
		}
		unsigned := &DisclosureBundle{
			SchemaVersion:       ProtocolVersionV1,
			ProtocolVersion:     ProtocolVersionV1,
			NetworkCommitmentID: netCommit,
			Purpose:             purpose,
			Audience:            audience,
			IssuedAtMs:          1765886400000,
			ExpiresAtMs:         1765890000000,
			Nonce:               nonce,
			PublicContext:       pubCtx,
			FieldsRoot:          tree.Root(),
			DisclosedFields:     disclosed,
		}
		signed, err := signer.SignBundle(unsigned)
		if err != nil {
			t.Fatalf("%s SignBundle: %v", id, err)
		}
		preimage, err := CanonicalBundleSigningBytes(signed)
		if err != nil {
			t.Fatalf("%s CanonicalBundleSigningBytes: %v", id, err)
		}
		preHash := sha256.Sum256(preimage)

		allCommitted := make([]committedFieldVector, len(tree.leaves))
		for i, l := range tree.leaves {
			allCommitted[i] = committedFieldVector{
				Name:       l.name,
				Value:      l.value,
				SaltHex:    l.saltHex,
				Commitment: l.commitmentHex,
			}
		}
		if omittedNames == nil {
			omittedNames = []string{}
		}
		return validBundleVector{
			ID:                    id,
			Description:           desc,
			AllCommittedFields:    allCommitted,
			OmittedFields:         omittedNames,
			NowMs:                 1765886500000,
			SigningPreimageSHA256: hex.EncodeToString(preHash[:]),
			Bundle:                *signed,
		}
	}

	// 1. Valid balance_attestation (selectively omits effective_limit and as_of_ms).
	vBalance := buildValid(
		"valid-balance-attestation",
		"Selective balance attestation disclosing pseudonym, balance, and ledger_seq while omitting effective_limit and as_of_ms.",
		PurposeBalanceAttestation,
		audAlpha,
		"nonce-bal-0123456789abcdef",
		[]FieldInput{
			{Name: "pseudonym", Value: pseudoAlpha, Salt: fixedVectorBytes("bal-pseudonym")},
			{Name: "balance", Value: "1250", Salt: fixedVectorBytes("bal-balance")},
			{Name: "effective_limit", Value: "5000", Salt: fixedVectorBytes("bal-limit")},
			{Name: "ledger_seq", Value: "17", Salt: fixedVectorBytes("bal-ledger-seq")},
			{Name: "as_of_ms", Value: "1765886400000", Salt: fixedVectorBytes("bal-as-of")},
		},
		[]string{"pseudonym", "balance", "ledger_seq"},
		[]string{"as_of_ms", "effective_limit"},
	)

	// 2. Valid single_trade_proof (selectively reveals ONLY amount and status, hiding counterparty_id, note, trade_ref, ledger_seq).
	vTrade := buildValid(
		"valid-single-trade-proof",
		"Selective trade proof revealing only amount and status while keeping counterparty_id, note, ledger_seq, and trade_ref hidden behind FieldsRoot.",
		PurposeSingleTradeProof,
		audBeta,
		"nonce-trd-0123456789abcdef",
		[]FieldInput{
			{Name: "amount", Value: "2500", Salt: fixedVectorBytes("trd-amount")},
			{Name: "status", Value: "completed", Salt: fixedVectorBytes("trd-status")},
			{Name: "counterparty_id", Value: counterpartyID, Salt: fixedVectorBytes("trd-counterparty")},
			{Name: "note", Value: "community tool repair", Salt: fixedVectorBytes("trd-note")},
			{Name: "trade_ref", Value: tradeRef, Salt: fixedVectorBytes("trd-ref")},
			{Name: "ledger_seq", Value: "17", Salt: fixedVectorBytes("trd-seq")},
		},
		[]string{"amount", "status"},
		[]string{"counterparty_id", "ledger_seq", "note", "trade_ref"},
	)

	// 3. Valid conservation_proof (aggregate flags & counts only, ZERO member IDs or balances).
	vConservation := buildValid(
		"valid-conservation-proof",
		"Aggregate zero-sum ledger conservation proof exposing only aggregate flags and counts with zero member IDs or individual balances.",
		PurposeConservationProof,
		"public-observer.example.test",
		"nonce-cns-0123456789abcdef",
		[]FieldInput{
			{Name: "network_commitment_id", Value: netCommit, Salt: fixedVectorBytes("cns-net")},
			{Name: "ledger_seq", Value: "17", Salt: fixedVectorBytes("cns-seq")},
			{Name: "account_count", Value: "24", Salt: fixedVectorBytes("cns-accounts")},
			{Name: "entry_count", Value: "84", Salt: fixedVectorBytes("cns-entries")},
			{Name: "net_sum_zero", Value: "true", Salt: fixedVectorBytes("cns-zero")},
			{Name: "limits_verified", Value: "true", Salt: fixedVectorBytes("cns-limits")},
			{Name: "audit_chain_verified", Value: "true", Salt: fixedVectorBytes("cns-audit")},
			{Name: "as_of_ms", Value: "1765886400000", Salt: fixedVectorBytes("cns-asof")},
		},
		[]string{"account_count", "audit_chain_verified", "limits_verified", "net_sum_zero"},
		[]string{"as_of_ms", "entry_count", "ledger_seq", "network_commitment_id"},
	)

	// Negative bundle controls (each isolates a single policy or cryptographic violation).
	negReqID := cloneBundle(&vBalance.Bundle)
	negReqID.DisclosedFields[2].Name = "request_id"
	negReqID.DisclosedFields[2].Value = "req-00000042"

	negEmail := cloneBundle(&vBalance.Bundle)
	negEmail.DisclosedFields[0].Name = "email"
	negEmail.DisclosedFields[0].Value = "alice@example.test"

	negUnallowlisted := cloneBundle(&vConservation.Bundle)
	negUnallowlisted.DisclosedFields[1].Name = "balance"
	negUnallowlisted.DisclosedFields[1].Value = "1250"

	negWrongAud := cloneBundle(&vBalance.Bundle)

	negTamperedSalt := cloneBundle(&vBalance.Bundle)
	saltBytes, _ := hex.DecodeString(negTamperedSalt.DisclosedFields[0].SaltHex)
	saltBytes[0] ^= 0x01
	negTamperedSalt.DisclosedFields[0].SaltHex = hex.EncodeToString(saltBytes)

	negExpired := cloneBundle(&vBalance.Bundle)

	negControls := []negativeBundleControl{
		{
			ID:                "neg-forbidden-request-id",
			Description:       "Bundle attempting to disclose globally forbidden correlation field request_id must be rejected by both schema and verifier.",
			ExpectSchemaValid: false,
			ExpectedError:     "forbidden_field",
			NowMs:             1765886500000,
			ExpectedAudience:  audAlpha,
			Bundle:            *negReqID,
		},
		{
			ID:                "neg-forbidden-email",
			Description:       "Bundle attempting to disclose globally forbidden PII field email must be rejected by both schema and verifier.",
			ExpectSchemaValid: false,
			ExpectedError:     "forbidden_field",
			NowMs:             1765886500000,
			ExpectedAudience:  audAlpha,
			Bundle:            *negEmail,
		},
		{
			ID:                "neg-unallowlisted-balance-in-conservation",
			Description:       "Conservation proof attempting to disclose private balance field must be rejected by both schema and verifier.",
			ExpectSchemaValid: false,
			ExpectedError:     "field_not_allowlisted",
			NowMs:             1765886500000,
			ExpectedAudience:  "public-observer.example.test",
			Bundle:            *negUnallowlisted,
		},
		{
			ID:                "neg-wrong-audience",
			Description:       "Structurally valid bundle replayed to an unintended verifier audience must be rejected.",
			ExpectSchemaValid: true,
			ExpectedError:     "audience_mismatch",
			NowMs:             1765886500000,
			ExpectedAudience:  "wrong-verifier.example.test",
			Bundle:            *negWrongAud,
		},
		{
			ID:                "neg-tampered-salt",
			Description:       "Structurally valid bundle with a 1-bit salt flip must fail commitment recomputation.",
			ExpectSchemaValid: true,
			ExpectedError:     "commitment_mismatch",
			NowMs:             1765886500000,
			ExpectedAudience:  audAlpha,
			Bundle:            *negTamperedSalt,
		},
		{
			ID:                "neg-expired-timestamp",
			Description:       "Structurally valid bundle verified after expires_at_ms must be rejected as expired.",
			ExpectSchemaValid: true,
			ExpectedError:     "bundle_expired",
			NowMs:             1765999999000,
			ExpectedAudience:  audAlpha,
			Bundle:            *negExpired,
		},
	}

	// Deterministic authorization vectors.
	makeAuthz := func(id string, req DisclosureAuthzRequest) authzConformanceVector {
		return authzConformanceVector{
			ID:       id,
			Input:    req,
			Expected: AuthorizeDisclosure(req),
		}
	}

	baseSelf := DisclosureAuthzRequest{
		Purpose:         PurposeBalanceAttestation,
		NetworkID:       networkID,
		Audience:        audAlpha,
		IssuedAtMs:      1765886400000,
		ExpiresAtMs:     1765890000000,
		NowMs:           1765886500000,
		Nonce:           "nonce-authz-0123456789ab",
		RequestedFields: []string{"balance", "pseudonym", "ledger_seq"},
		Authenticated:   true,
		ActorRole:       RoleMember,
		ActorStatus:     StatusActive,
		ActorMemberID:   subjectID,
		ActorNetworkID:  networkID,
		SubjectMemberID: subjectID,
		SubjectConsent:  true,
	}
	breakGlassReq := baseSelf
	breakGlassReq.ActorIsBreakGlass = true

	noConsentReq := baseSelf
	noConsentReq.SubjectConsent = false

	thirdPartyReq := baseSelf
	thirdPartyReq.SubjectMemberID = counterpartyID

	suspendedReq := baseSelf
	suspendedReq.ActorStatus = StatusSuspended

	erasedReq := baseSelf
	erasedReq.ActorStatus = StatusErased

	forbiddenFieldReq := baseSelf
	forbiddenFieldReq.RequestedFields = []string{"balance", "email"}

	purposeMismatchReq := baseSelf
	purposeMismatchReq.Purpose = PurposeConservationProof
	purposeMismatchReq.RequestedFields = []string{"net_sum_zero", "balance"}

	expiredWinReq := baseSelf
	expiredWinReq.NowMs = 1765999999000

	baseComp := DisclosureAuthzRequest{
		Purpose:                  PurposeAuthorizedComplianceMinimal,
		NetworkID:                networkID,
		Audience:                 "compliance-review.example.test",
		IssuedAtMs:               1765886400000,
		ExpiresAtMs:              1765890000000,
		NowMs:                    1765886500000,
		Nonce:                    "nonce-comp-0123456789abc",
		RequestedFields:          []string{"pseudonym", "amount", "status", "audit_seq"},
		Authenticated:            true,
		ActorRole:                RoleNetworkAdministrator,
		ActorStatus:              StatusActive,
		ActorMemberID:            admin1,
		ActorNetworkID:           networkID,
		MFACompliant:             true,
		SubjectMemberID:          subjectID,
		ConflictWithSubject:      false,
		Reason:                   "Authorized cooperative audit verification #2026-01",
		MultiAdminNetwork:        true,
		SecondaryApproverID:      admin2,
		SecondaryApproverTenured: true,
	}
	noMFAReq := baseComp
	noMFAReq.MFACompliant = false

	conflictReq := baseComp
	conflictReq.ConflictWithSubject = true

	noDualReq := baseComp
	noDualReq.SecondaryApproverTenured = false

	authzVecs := []authzConformanceVector{
		makeAuthz("authz-allow-member-self-balance", baseSelf),
		makeAuthz("authz-deny-break-glass", breakGlassReq),
		makeAuthz("authz-deny-missing-consent", noConsentReq),
		makeAuthz("authz-deny-third-party-self-disclosure", thirdPartyReq),
		makeAuthz("authz-deny-suspended-actor", suspendedReq),
		makeAuthz("authz-deny-erased-actor", erasedReq),
		makeAuthz("authz-deny-forbidden-field-email", forbiddenFieldReq),
		makeAuthz("authz-deny-conservation-private-balance", purposeMismatchReq),
		makeAuthz("authz-deny-expired-window", expiredWinReq),
		makeAuthz("authz-deny-compliance-no-mfa", noMFAReq),
		makeAuthz("authz-deny-compliance-conflict", conflictReq),
		makeAuthz("authz-deny-compliance-untenured-second-approver", noDualReq),
		makeAuthz("authz-allow-compliance-dual-control", baseComp),
	}

	// Deterministic 2-of-3 blinded witness vector.
	w1Seed := fixedVectorBytes("witness-01-seed")
	w2Seed := fixedVectorBytes("witness-02-seed")
	w3Seed := fixedVectorBytes("witness-03-seed")
	w1, _ := NewEd25519WitnessCosigner("witness-alpha-01", w1Seed)
	w2, _ := NewEd25519WitnessCosigner("witness-beta-02", w2Seed)
	w3, _ := NewEd25519WitnessCosigner("witness-gamma-03", w3Seed)
	defer w1.Close()
	defer w2.Close()
	defer w3.Close()

	coord, err := NewQuorumWitnessCoordinator(2, []TrustedWitness{
		{WitnessID: w1.WitnessID(), PublicKey: w1.PublicKey()},
		{WitnessID: w2.WitnessID(), PublicKey: w2.PublicKey()},
		{WitnessID: w3.WitnessID(), PublicKey: w3.PublicKey()},
	})
	if err != nil {
		t.Fatalf("NewQuorumWitnessCoordinator: %v", err)
	}
	wSummary := WitnessCheckpointSummary{
		SchemaVersion:  WitnessAnchorSchemaV1,
		BlindedScopeID: netCommit,
		AuditSeq:       42,
		AuditHash:      fixedVectorHex("audit-head-42"),
		LedgerSeq:      17,
		BackupSeq:      12,
		StateRoot:      fixedVectorHex("state-root-17"),
		CreatedAtMs:    1765886400000,
	}
	wRec, err := coord.Collect(wSummary, []WitnessCosigner{w1, w2})
	if err != nil {
		t.Fatalf("coord.Collect: %v", err)
	}
	wPreimage, err := CanonicalWitnessBytes(wSummary)
	if err != nil {
		t.Fatalf("CanonicalWitnessBytes: %v", err)
	}
	wPreHash := sha256.Sum256(wPreimage)

	w1Pub := w1.PublicKey()
	w2Pub := w2.PublicKey()
	w3Pub := w3.PublicKey()

	return disclosureVectorFile{
		Protocol:            ProtocolVersionV1,
		Version:             "1.0.0",
		IssuerSeedHex:       hex.EncodeToString(issuerSeed),
		IssuerPublicKeyHex:  signer.PublicKeyHex(),
		IssuerID:            signer.IssuerID(),
		ScopeKeyHex:         hex.EncodeToString(scopeKey),
		WitnessScopeSaltHex: hex.EncodeToString(witnessSalt),
		NetworkID:           networkID,
		NetworkCommitmentID: netCommit,
		PseudonymUnlinkabilityVectors: []pseudonymVector{
			{
				ID:         "pseudonym-pairwise-unlinkable",
				SubjectID:  subjectID,
				AudienceA:  audAlpha,
				AudienceB:  audBeta,
				PseudonymA: pseudoAlpha,
				PseudonymB: pseudoBeta,
			},
		},
		ValidBundles:           []validBundleVector{vBalance, vTrade, vConservation},
		NegativeBundleControls: negControls,
		AuthzVectors:           authzVecs,
		WitnessVectors: []witnessConformanceVector{
			{
				ID:                      "witness-blinded-anchor-quorum-2of3",
				NetworkID:               networkID,
				ScopeSaltHex:            hex.EncodeToString(witnessSalt),
				BlindedScopeID:          netCommit,
				CanonicalPreimageSHA256: hex.EncodeToString(wPreHash[:]),
				Summary:                 wSummary,
				Witnesses: []witnessKeyVector{
					{WitnessID: w1.WitnessID(), SeedHex: hex.EncodeToString(w1Seed), PublicKeyHex: hex.EncodeToString(w1Pub[:])},
					{WitnessID: w2.WitnessID(), SeedHex: hex.EncodeToString(w2Seed), PublicKeyHex: hex.EncodeToString(w2Pub[:])},
					{WitnessID: w3.WitnessID(), SeedHex: hex.EncodeToString(w3Seed), PublicKeyHex: hex.EncodeToString(w3Pub[:])},
				},
				Threshold:    2,
				Attestations: wRec.Attestations,
			},
		},
	}
}

func TestDisclosureVectorsByteExactConformance(t *testing.T) {
	generated := buildDeterministicVectors(t)
	encoded, err := json.MarshalIndent(generated, "", "  ")
	if err != nil {
		t.Fatalf("MarshalIndent: %v", err)
	}
	encoded = append(encoded, '\n')

	vectorPath := filepath.Join("..", "..", "docs", "protocols", "disclosure-vectors.json")
	if os.Getenv("CIRCULA_UPDATE_DISCLOSURE_VECTORS") == "1" {
		if err := os.WriteFile(vectorPath, encoded, 0o644); err != nil {
			t.Fatalf("write vectors: %v", err)
		}
	}

	onDisk, err := os.ReadFile(vectorPath)
	if err != nil {
		t.Fatalf("read %s: %v", vectorPath, err)
	}
	if !bytes.Equal(onDisk, encoded) {
		t.Fatalf("docs/protocols/disclosure-vectors.json does not match deterministic Go vectors (re-run with CIRCULA_UPDATE_DISCLOSURE_VECTORS=1)")
	}

	// Independently parse on-disk vectors and execute every positive and negative control.
	var parsed disclosureVectorFile
	dec := json.NewDecoder(bytes.NewReader(onDisk))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&parsed); err != nil {
		t.Fatalf("strict decode vectors: %v", err)
	}

	pubBytes, err := statecommit.DecodeStrictLowerHex(parsed.IssuerPublicKeyHex, 32)
	if err != nil {
		t.Fatalf("decode issuer pubkey: %v", err)
	}
	var pubArr [32]byte
	copy(pubArr[:], pubBytes)

	// 1. Verify pairwise pseudonym unlinkability vectors.
	scopeKey, err := statecommit.DecodeStrictLowerHex(parsed.ScopeKeyHex, 32)
	if err != nil {
		t.Fatalf("decode scope_key: %v", err)
	}
	for _, pv := range parsed.PseudonymUnlinkabilityVectors {
		gotA, err := DeriveScopedPseudonym(scopeKey, parsed.NetworkID, pv.AudienceA, pv.SubjectID)
		if err != nil || gotA != pv.PseudonymA {
			t.Fatalf("%s pseudonym A mismatch: got=%s err=%v", pv.ID, gotA, err)
		}
		gotB, err := DeriveScopedPseudonym(scopeKey, parsed.NetworkID, pv.AudienceB, pv.SubjectID)
		if err != nil || gotB != pv.PseudonymB {
			t.Fatalf("%s pseudonym B mismatch: got=%s err=%v", pv.ID, gotB, err)
		}
		if gotA == gotB {
			t.Fatalf("%s pairwise pseudonyms collided across audiences", pv.ID)
		}
	}

	// 2. Verify every valid bundle vector.
	for _, vb := range parsed.ValidBundles {
		t.Run(vb.ID, func(t *testing.T) {
			opts := VerifyBundleOptions{
				ExpectedAudience:            vb.Bundle.Audience,
				ExpectedNetworkCommitmentID: parsed.NetworkCommitmentID,
				ExpectedIssuerID:            parsed.IssuerID,
				NowMs:                       vb.NowMs,
				PublicKey:                   pubArr,
			}
			if err := VerifyBundle(&vb.Bundle, opts); err != nil {
				t.Fatalf("VerifyBundle failed: %v", err)
			}
			// Verify omitted fields are truly absent from disclosed_fields.
			disclosedSet := make(map[string]struct{}, len(vb.Bundle.DisclosedFields))
			for _, f := range vb.Bundle.DisclosedFields {
				disclosedSet[f.Name] = struct{}{}
			}
			for _, omitted := range vb.OmittedFields {
				if _, present := disclosedSet[omitted]; present {
					t.Fatalf("omitted field %q leaked into disclosed_fields", omitted)
				}
			}
		})
	}

	// 3. Verify every negative bundle control fails with the exact expected error.
	errorMap := map[string]error{
		"forbidden_field":       ErrForbiddenField,
		"field_not_allowlisted": ErrFieldNotAllowlisted,
		"audience_mismatch":     ErrAudienceMismatch,
		"commitment_mismatch":   ErrCommitmentMismatch,
		"bundle_expired":        ErrExpiredBundle,
	}
	for _, nc := range parsed.NegativeBundleControls {
		t.Run(nc.ID, func(t *testing.T) {
			wantErr, ok := errorMap[nc.ExpectedError]
			if !ok {
				t.Fatalf("unknown expected_error %q", nc.ExpectedError)
			}
			opts := VerifyBundleOptions{
				ExpectedAudience:            nc.ExpectedAudience,
				ExpectedNetworkCommitmentID: parsed.NetworkCommitmentID,
				ExpectedIssuerID:            parsed.IssuerID,
				NowMs:                       nc.NowMs,
				PublicKey:                   pubArr,
			}
			err := VerifyBundle(&nc.Bundle, opts)
			if !errors.Is(err, wantErr) {
				t.Fatalf("got error %v, want %v", err, wantErr)
			}
		})
	}

	// 4. Verify every authorization vector.
	for _, av := range parsed.AuthzVectors {
		t.Run(av.ID, func(t *testing.T) {
			got := AuthorizeDisclosure(av.Input)
			if got.Allowed != av.Expected.Allowed ||
				got.DenialCode != av.Expected.DenialCode ||
				got.DualControlMet != av.Expected.DualControlMet ||
				len(got.AllowedFields) != len(av.Expected.AllowedFields) {
				t.Fatalf("authz mismatch: got %+v, want %+v", got, av.Expected)
			}
			for i := range got.AllowedFields {
				if got.AllowedFields[i] != av.Expected.AllowedFields[i] {
					t.Fatalf("authz allowed_fields[%d] = %q, want %q", i, got.AllowedFields[i], av.Expected.AllowedFields[i])
				}
			}
		})
	}

	// 5. Verify every witness quorum vector.
	for _, wv := range parsed.WitnessVectors {
		t.Run(wv.ID, func(t *testing.T) {
			salt, err := statecommit.DecodeStrictLowerHex(wv.ScopeSaltHex, 32)
			if err != nil {
				t.Fatalf("decode witness salt: %v", err)
			}
			gotScope, err := BlindedScopeID(wv.NetworkID, salt)
			if err != nil || gotScope != wv.BlindedScopeID {
				t.Fatalf("BlindedScopeID mismatch: got=%s err=%v", gotScope, err)
			}
			trusted := make([]TrustedWitness, len(wv.Witnesses))
			for i, wk := range wv.Witnesses {
				pk, err := statecommit.DecodeStrictLowerHex(wk.PublicKeyHex, 32)
				if err != nil {
					t.Fatalf("decode witness pubkey: %v", err)
				}
				copy(trusted[i].PublicKey[:], pk)
				trusted[i].WitnessID = wk.WitnessID
			}
			coord, err := NewQuorumWitnessCoordinator(wv.Threshold, trusted)
			if err != nil {
				t.Fatalf("NewQuorumWitnessCoordinator: %v", err)
			}
			if err := coord.VerifyRecord(WitnessRecord{
				Summary:      wv.Summary,
				Attestations: wv.Attestations,
			}); err != nil {
				t.Fatalf("VerifyRecord failed: %v", err)
			}
		})
	}
}
