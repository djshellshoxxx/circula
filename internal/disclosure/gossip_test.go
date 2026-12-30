package disclosure

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/statecommit"
)

func setupGossipRoster(t *testing.T) ([]*Ed25519WitnessCosigner, *QuorumWitnessCoordinator, map[string]statecommit.Ed25519PublicKey) {
	t.Helper()
	ws, coord := setupThreeWitnesses(t)
	pubMap := make(map[string]statecommit.Ed25519PublicKey, len(ws))
	for _, w := range ws {
		raw := w.PublicKey()
		pk, err := statecommit.ParseEd25519PublicKey(raw[:])
		if err != nil {
			t.Fatalf("ParseEd25519PublicKey(%s): %v", w.WitnessID(), err)
		}
		pubMap[w.WitnessID()] = pk
	}
	return ws, coord, pubMap
}

func closeWitnesses(ws []*Ed25519WitnessCosigner) {
	for _, w := range ws {
		w.Close()
	}
}

func TestGossipDomainDisjointness(t *testing.T) {
	domains := []string{
		DomainWitnessGossipV1,
		WitnessAnchorDomainV1,
		WitnessScopeDomainV1,
		BundleDomainV1,
		FieldCommitDomainV1,
		LeafDomainV1,
		PseudonymDomainV1,
		statecommit.DomainCheckpointV1,
		statecommit.DomainStateCheckpointV1,
		statecommit.DomainStateCommitmentV1,
		statecommit.DomainLedgerTransitionV1,
	}
	seen := make(map[string]struct{}, len(domains))
	for _, d := range domains {
		if _, dup := seen[d]; dup {
			t.Fatalf("duplicate domain separation tag %q", d)
		}
		seen[d] = struct{}{}
	}
}

func TestSignAndVerifyGossipObservation(t *testing.T) {
	ws, coord, pubMap := setupGossipRoster(t)
	defer closeWitnesses(ws)

	netID := "01950000-0000-7000-8000-000000000010"
	scope, err := BlindedScopeID(netID, detSalt("gossip-scope-1"))
	if err != nil {
		t.Fatalf("BlindedScopeID: %v", err)
	}
	summary := makeSummary(scope, 42, 17, 5, "g-audit-42", "g-state-17")
	rec, err := coord.Collect(summary, []WitnessCosigner{ws[2], ws[0]})
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}

	obs, err := SignGossipObservation(ws[0], rec, 1765886500000)
	if err != nil {
		t.Fatalf("SignGossipObservation: %v", err)
	}
	if err := VerifyGossipObservation(obs, pubMap, 2); err != nil {
		t.Fatalf("VerifyGossipObservation: %v", err)
	}

	// Verify serialized observation contains ZERO raw network UUIDv7.
	raw, err := json.Marshal(obs)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(raw), netID) {
		t.Fatalf("gossip observation leaked raw network UUIDv7")
	}

	// Cross-domain replay: signing WitnessAnchorDomainV1 summary cannot verify as gossip signature.
	crossDomain := obs
	crossDomain.GossipSignatureHex = rec.Attestations[0].SignatureHex
	if err := VerifyGossipObservation(crossDomain, pubMap, 2); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature for cross-domain anchor->gossip replay, got %v", err)
	}

	// Unknown peer witness rejected.
	unknownPeer := obs
	unknownPeer.PeerWitnessID = "witness-unknown-99"
	if err := VerifyGossipObservation(unknownPeer, pubMap, 2); !errors.Is(err, ErrUnknownWitness) {
		t.Fatalf("expected ErrUnknownWitness, got %v", err)
	}

	// Tampered gossip signature rejected.
	badSig := obs
	b := []byte(badSig.GossipSignatureHex)
	if b[0] == 'a' {
		b[0] = 'b'
	} else {
		b[0] = 'a'
	}
	badSig.GossipSignatureHex = string(b)
	if err := VerifyGossipObservation(badSig, pubMap, 2); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature for tampered gossip signature, got %v", err)
	}

	// Valid peer gossip signature wrapping an under-quorum record (1 of 2) MUST be rejected.
	singleAtt, err := ws[0].Cosign(summary)
	if err != nil {
		t.Fatalf("Cosign: %v", err)
	}
	underQuorumRec := WitnessRecord{
		Summary:      summary,
		Attestations: []WitnessAttestation{singleAtt},
	}
	underObs, err := SignGossipObservation(ws[0], underQuorumRec, 1765886500000)
	if err != nil {
		t.Fatalf("SignGossipObservation under-quorum: %v", err)
	}
	if err := VerifyGossipObservation(underObs, pubMap, 2); !errors.Is(err, ErrInsufficientQuorum) {
		t.Fatalf("expected ErrInsufficientQuorum, got %v", err)
	}

	// Unsorted attestations fail canonical check.
	unsorted := obs
	unsorted.Record = cloneWitnessRecord(obs.Record)
	unsorted.Record.Attestations[0], unsorted.Record.Attestations[1] = unsorted.Record.Attestations[1], unsorted.Record.Attestations[0]
	if err := VerifyGossipObservation(unsorted, pubMap, 2); !errors.Is(err, ErrInvalidGossipObservation) {
		t.Fatalf("expected ErrInvalidGossipObservation for unsorted attestations, got %v", err)
	}

	// Duplicate public key across two witness IDs in roster fails closed.
	dupRoster := map[string]statecommit.Ed25519PublicKey{
		"w-a": pubMap[ws[0].WitnessID()],
		"w-b": pubMap[ws[0].WitnessID()],
	}
	if err := VerifyGossipObservation(obs, dupRoster, 2); !errors.Is(err, ErrInvalidQuorumConfig) {
		t.Fatalf("expected ErrInvalidQuorumConfig for duplicate pubkey roster, got %v", err)
	}

	// Closed signer cannot sign gossip observations.
	closedW, err := NewEd25519WitnessCosigner("witness-temp-04", detSalt("temp-witness"))
	if err != nil {
		t.Fatalf("NewEd25519WitnessCosigner: %v", err)
	}
	closedW.Close()
	if _, err := SignGossipObservation(closedW, rec, 1765886500000); !errors.Is(err, ErrSignerClosed) {
		t.Fatalf("expected ErrSignerClosed, got %v", err)
	}
}

func TestReconcileWitnessGossipConsistentAndEquivocations(t *testing.T) {
	ws, coord, pubMap := setupGossipRoster(t)
	defer closeWitnesses(ws)

	scope1, _ := BlindedScopeID("01950000-0000-7000-8000-000000000010", detSalt("rec-scope-1"))
	scope2, _ := BlindedScopeID("01950000-0000-7000-8000-000000000020", detSalt("rec-scope-2"))

	// 1. Consistent monotonic gossip across two peers and two scopes (older + newer must NOT false-positive).
	s1v1 := makeSummary(scope1, 42, 17, 5, "s1-a42", "s1-st17")
	s1v2 := makeSummary(scope1, 43, 18, 6, "s1-a43", "s1-st18")
	s2v1 := makeSummary(scope2, 10, 4, 1, "s2-a10", "s2-st4")

	r1v1, _ := coord.Collect(s1v1, []WitnessCosigner{ws[0], ws[1]})
	r1v2, _ := coord.Collect(s1v2, []WitnessCosigner{ws[1], ws[2]})
	r2v1, _ := coord.Collect(s2v1, []WitnessCosigner{ws[0], ws[2]})

	o1, _ := SignGossipObservation(ws[0], r1v1, 1765886500000)
	o2, _ := SignGossipObservation(ws[1], r1v2, 1765886510000)
	o3, _ := SignGossipObservation(ws[2], r2v1, 1765886520000)

	res, err := ReconcileWitnessGossip([]WitnessGossipObservation{o2, o1, o3}, pubMap, 2)
	if err != nil {
		t.Fatalf("ReconcileWitnessGossip consistent: %v", err)
	}
	if !res.Consistent || len(res.Equivocations) != 0 || res.VerifiedObservations != 3 {
		t.Fatalf("expected consistent reconciliation, got %+v", res)
	}
	if res.Scopes[scope1] == nil || res.Scopes[scope1].Summary.AuditSeq != 43 {
		t.Fatalf("expected latest scope1 audit_seq 43, got %+v", res.Scopes[scope1])
	}
	if res.Scopes[scope2] == nil || res.Scopes[scope2].Summary.AuditSeq != 10 {
		t.Fatalf("expected latest scope2 audit_seq 10, got %+v", res.Scopes[scope2])
	}

	// 2. Audit-hash split-view equivocation at equal audit_seq=42.
	s1ForkAudit := s1v1
	s1ForkAudit.AuditHash = detHex64("s1-a42-FORK")
	r1ForkAudit, _ := coord.Collect(s1ForkAudit, []WitnessCosigner{ws[1], ws[2]})
	oForkAudit, _ := SignGossipObservation(ws[2], r1ForkAudit, 1765886530000)

	resAudit, err := ReconcileWitnessGossip([]WitnessGossipObservation{o1, oForkAudit}, pubMap, 2)
	if err != nil {
		t.Fatalf("ReconcileWitnessGossip audit fork: %v", err)
	}
	if resAudit.Consistent || len(resAudit.Equivocations) != 1 || resAudit.Equivocations[0].Kind != EquivocationKindAuditHash {
		t.Fatalf("expected 1 audit_hash_equivocation, got %+v", resAudit)
	}
	if err := VerifyEquivocationProof(resAudit.Equivocations[0], pubMap, 2); err != nil {
		t.Fatalf("VerifyEquivocationProof (audit_hash): %v", err)
	}

	// 3. State-root split-view equivocation at equal (audit_seq=42, ledger_seq=17) with matching audit_hash.
	s1ForkState := s1v1
	s1ForkState.StateRoot = detHex64("s1-st17-FORK")
	r1ForkState, _ := coord.Collect(s1ForkState, []WitnessCosigner{ws[0], ws[2]})
	oForkState, _ := SignGossipObservation(ws[1], r1ForkState, 1765886540000)

	resState, err := ReconcileWitnessGossip([]WitnessGossipObservation{o1, oForkState}, pubMap, 2)
	if err != nil {
		t.Fatalf("ReconcileWitnessGossip state fork: %v", err)
	}
	if resState.Consistent || len(resState.Equivocations) != 1 || resState.Equivocations[0].Kind != EquivocationKindStateRoot {
		t.Fatalf("expected 1 state_root_equivocation, got %+v", resState)
	}
	if err := VerifyEquivocationProof(resState.Equivocations[0], pubMap, 2); err != nil {
		t.Fatalf("VerifyEquivocationProof (state_root): %v", err)
	}

	// 4a. Rollback regression via cross-counter inversion (audit_seq=44, ledger_seq=17 vs audit_seq=42, ledger_seq=18).
	s1InvA := makeSummary(scope1, 44, 17, 5, "s1-inv-a44", "s1-inv-st17")
	s1InvB := makeSummary(scope1, 42, 18, 5, "s1-inv-a42", "s1-inv-st18")
	rInvA, _ := coord.Collect(s1InvA, []WitnessCosigner{ws[0], ws[1]})
	rInvB, _ := coord.Collect(s1InvB, []WitnessCosigner{ws[1], ws[2]})
	oInvA, _ := SignGossipObservation(ws[0], rInvA, 1765886550000)
	oInvB, _ := SignGossipObservation(ws[2], rInvB, 1765886560000)

	resRollbackInv, err := ReconcileWitnessGossip([]WitnessGossipObservation{oInvA, oInvB}, pubMap, 2)
	if err != nil {
		t.Fatalf("ReconcileWitnessGossip rollback inversion: %v", err)
	}
	if resRollbackInv.Consistent || len(resRollbackInv.Equivocations) != 1 || resRollbackInv.Equivocations[0].Kind != EquivocationKindRollback {
		t.Fatalf("expected 1 rollback_regression (inversion), got %+v", resRollbackInv)
	}
	if err := VerifyEquivocationProof(resRollbackInv.Equivocations[0], pubMap, 2); err != nil {
		t.Fatalf("VerifyEquivocationProof (rollback inversion): %v", err)
	}

	// 4b. Rollback regression via strictly later signed CreatedAtMs with regressed sequence counters.
	s1RolledBack := makeSummary(scope1, 40, 15, 4, "s1-rb-a40", "s1-rb-st15")
	s1RolledBack.CreatedAtMs = s1v2.CreatedAtMs + 60000
	rRolledBack, _ := coord.Collect(s1RolledBack, []WitnessCosigner{ws[0], ws[2]})
	oRolledBack, _ := SignGossipObservation(ws[0], rRolledBack, 1765886600000)

	resRollbackTS, err := ReconcileWitnessGossip([]WitnessGossipObservation{o2, oRolledBack}, pubMap, 2)
	if err != nil {
		t.Fatalf("ReconcileWitnessGossip rollback ts: %v", err)
	}
	if resRollbackTS.Consistent || len(resRollbackTS.Equivocations) != 1 || resRollbackTS.Equivocations[0].Kind != EquivocationKindRollback {
		t.Fatalf("expected 1 rollback_regression (timestamp), got %+v", resRollbackTS)
	}
	if err := VerifyEquivocationProof(resRollbackTS.Equivocations[0], pubMap, 2); err != nil {
		t.Fatalf("VerifyEquivocationProof (rollback ts): %v", err)
	}

	// 5. Fail-closed verification-first: forged gossip signature rejects entire batch.
	forged := o2
	forged.GossipSignatureHex = strings.Repeat("00", 64)
	if _, err := ReconcileWitnessGossip([]WitnessGossipObservation{o1, forged}, pubMap, 2); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature on forged gossip in batch, got %v", err)
	}
}

func TestVerifyEquivocationProofNegativeControls(t *testing.T) {
	ws, coord, pubMap := setupGossipRoster(t)
	defer closeWitnesses(ws)

	scope1, _ := BlindedScopeID("01950000-0000-7000-8000-000000000010", detSalt("neg-eq-scope-1"))
	scope2, _ := BlindedScopeID("01950000-0000-7000-8000-000000000020", detSalt("neg-eq-scope-2"))

	sA := makeSummary(scope1, 42, 17, 5, "neg-a42", "neg-st17")
	sB := makeSummary(scope1, 43, 18, 6, "neg-a43", "neg-st18")
	sOtherScope := makeSummary(scope2, 42, 17, 5, "neg-a42-other", "neg-st17-other")

	rA, _ := coord.Collect(sA, []WitnessCosigner{ws[0], ws[1]})
	rB, _ := coord.Collect(sB, []WitnessCosigner{ws[1], ws[2]})
	rOther, _ := coord.Collect(sOtherScope, []WitnessCosigner{ws[0], ws[2]})

	// False accusation with honest monotonic progression MUST fail for every kind.
	for _, kind := range []string{EquivocationKindAuditHash, EquivocationKindStateRoot, EquivocationKindRollback} {
		falseProof := EquivocationProof{
			SchemaVersion:  WitnessEquivocationSchemaV1,
			BlindedScopeID: scope1,
			Kind:           kind,
			RecordA:        rA,
			RecordB:        rB,
			DetectedAtMs:   1765886700000,
		}
		if err := VerifyEquivocationProof(falseProof, pubMap, 2); !errors.Is(err, ErrNoEquivocationContradiction) {
			t.Fatalf("expected ErrNoEquivocationContradiction for kind %q, got %v", kind, err)
		}
	}

	// False accusation with identical records MUST fail.
	identProof := EquivocationProof{
		SchemaVersion:  WitnessEquivocationSchemaV1,
		BlindedScopeID: scope1,
		Kind:           EquivocationKindAuditHash,
		RecordA:        rA,
		RecordB:        rA,
		DetectedAtMs:   1765886700000,
	}
	if err := VerifyEquivocationProof(identProof, pubMap, 2); !errors.Is(err, ErrNoEquivocationContradiction) {
		t.Fatalf("expected ErrNoEquivocationContradiction for identical records, got %v", err)
	}

	// Cross-scope records MUST fail with ErrScopeMismatch.
	crossScope := EquivocationProof{
		SchemaVersion:  WitnessEquivocationSchemaV1,
		BlindedScopeID: scope1,
		Kind:           EquivocationKindAuditHash,
		RecordA:        rA,
		RecordB:        rOther,
		DetectedAtMs:   1765886700000,
	}
	if err := VerifyEquivocationProof(crossScope, pubMap, 2); !errors.Is(err, ErrScopeMismatch) {
		t.Fatalf("expected ErrScopeMismatch, got %v", err)
	}

	// Under-quorum RecordB MUST fail with ErrInsufficientQuorum.
	sFork := sA
	sFork.AuditHash = detHex64("neg-a42-fork")
	rFork, _ := coord.Collect(sFork, []WitnessCosigner{ws[0], ws[1]})
	rForkWeak := cloneWitnessRecord(rFork)
	rForkWeak.Attestations = rForkWeak.Attestations[:1]
	weakProof := EquivocationProof{
		SchemaVersion:  WitnessEquivocationSchemaV1,
		BlindedScopeID: scope1,
		Kind:           EquivocationKindAuditHash,
		RecordA:        rA,
		RecordB:        rForkWeak,
		DetectedAtMs:   1765886700000,
	}
	if err := VerifyEquivocationProof(weakProof, pubMap, 2); !errors.Is(err, ErrInsufficientQuorum) {
		t.Fatalf("expected ErrInsufficientQuorum, got %v", err)
	}

	// Unknown kind rejected.
	badKind := EquivocationProof{
		SchemaVersion:  WitnessEquivocationSchemaV1,
		BlindedScopeID: scope1,
		Kind:           "unknown_kind",
		RecordA:        rA,
		RecordB:        rFork,
		DetectedAtMs:   1765886700000,
	}
	if err := VerifyEquivocationProof(badKind, pubMap, 2); !errors.Is(err, ErrInvalidEquivocationProof) {
		t.Fatalf("expected ErrInvalidEquivocationProof for unknown kind, got %v", err)
	}
}

// --- Deterministic Cross-Language Conformance Vectors (`witness-gossip-v1-vectors.json`) ---

type gossipVectorFile struct {
	Protocol                string                      `json:"protocol"`
	Version                 string                      `json:"version"`
	DomainTags              gossipDomainTagsVector      `json:"domain_tags"`
	NetworkID               string                      `json:"network_id"`
	ScopeSaltHex            string                      `json:"scope_salt_hex"`
	BlindedScopeID          string                      `json:"blinded_scope_id"`
	QuorumThreshold         int                         `json:"quorum_threshold"`
	WitnessRoster           []gossipWitnessRosterVector `json:"witness_roster"`
	ValidReconciliation     gossipReconcileVector       `json:"valid_reconciliation"`
	ValidEquivocationProofs []gossipEquivocationVector  `json:"valid_equivocation_proofs"`
	NegativeControls        []gossipNegativeControl     `json:"negative_controls"`
}

type gossipDomainTagsVector struct {
	Gossip string `json:"gossip"`
	Anchor string `json:"anchor"`
	Scope  string `json:"scope"`
}

type gossipWitnessRosterVector struct {
	WitnessID        string `json:"witness_id"`
	WitnessSeedHex   string `json:"witness_seed_hex"`
	WitnessPublicHex string `json:"witness_public_hex"`
}

type gossipAnnotatedObservation struct {
	SummaryPreimageSHA256 string                   `json:"summary_preimage_sha256"`
	GossipPreimageSHA256  string                   `json:"gossip_preimage_sha256"`
	Observation           WitnessGossipObservation `json:"observation"`
}

type gossipReconcileVector struct {
	ID                     string                       `json:"id"`
	Description            string                       `json:"description"`
	Observations           []gossipAnnotatedObservation `json:"observations"`
	ExpectedConsistent     bool                         `json:"expected_consistent"`
	ExpectedLatestAuditSeq int64                        `json:"expected_latest_audit_seq"`
}

type gossipEquivocationVector struct {
	ID           string                       `json:"id"`
	Description  string                       `json:"description"`
	Observations []gossipAnnotatedObservation `json:"observations"`
	Proof        EquivocationProof            `json:"proof"`
}

type gossipNegativeControl struct {
	ID                string                    `json:"id"`
	Description       string                    `json:"description"`
	TargetType        string                    `json:"target_type"`
	ExpectSchemaValid bool                      `json:"expect_schema_valid"`
	ExpectedError     string                    `json:"expected_error"`
	Observation       *WitnessGossipObservation `json:"observation,omitempty"`
	Proof             *EquivocationProof        `json:"proof,omitempty"`
}

func fixedGossipBytes(label string) []byte {
	sum := sha256.Sum256([]byte("circula-witness-gossip-vector-v1:" + label))
	return sum[:]
}

func fixedGossipHex(label string) string {
	return hex.EncodeToString(fixedGossipBytes(label))
}

func annotateObservation(t *testing.T, obs WitnessGossipObservation) gossipAnnotatedObservation {
	t.Helper()
	sumPre, err := CanonicalWitnessBytes(obs.Record.Summary)
	if err != nil {
		t.Fatalf("CanonicalWitnessBytes: %v", err)
	}
	gosPre, err := CanonicalGossipObservationBytes(obs)
	if err != nil {
		t.Fatalf("CanonicalGossipObservationBytes: %v", err)
	}
	sumHash := sha256.Sum256(sumPre)
	gosHash := sha256.Sum256(gosPre)
	return gossipAnnotatedObservation{
		SummaryPreimageSHA256: hex.EncodeToString(sumHash[:]),
		GossipPreimageSHA256:  hex.EncodeToString(gosHash[:]),
		Observation:           obs,
	}
}

func buildDeterministicGossipVectors(t *testing.T) gossipVectorFile {
	t.Helper()

	w1Seed := fixedGossipBytes("witness-01-seed")
	w2Seed := fixedGossipBytes("witness-02-seed")
	w3Seed := fixedGossipBytes("witness-03-seed")
	w1, err := NewEd25519WitnessCosigner("witness-alpha-01", w1Seed)
	if err != nil {
		t.Fatalf("w1: %v", err)
	}
	w2, err := NewEd25519WitnessCosigner("witness-beta-02", w2Seed)
	if err != nil {
		t.Fatalf("w2: %v", err)
	}
	w3, err := NewEd25519WitnessCosigner("witness-gamma-03", w3Seed)
	if err != nil {
		t.Fatalf("w3: %v", err)
	}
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

	pubMap := make(map[string]statecommit.Ed25519PublicKey, 3)
	for _, w := range []*Ed25519WitnessCosigner{w1, w2, w3} {
		raw := w.PublicKey()
		pk, err := statecommit.ParseEd25519PublicKey(raw[:])
		if err != nil {
			t.Fatalf("ParseEd25519PublicKey: %v", err)
		}
		pubMap[w.WitnessID()] = pk
	}

	netID := "01950000-0000-7000-8000-000000000010"
	scopeSalt := fixedGossipBytes("witness-gossip-scope-salt-01")
	scopeID, err := BlindedScopeID(netID, scopeSalt)
	if err != nil {
		t.Fatalf("BlindedScopeID: %v", err)
	}

	sum42 := WitnessCheckpointSummary{
		SchemaVersion:  WitnessAnchorSchemaV1,
		BlindedScopeID: scopeID,
		AuditSeq:       42,
		AuditHash:      fixedGossipHex("audit-head-42"),
		LedgerSeq:      17,
		BackupSeq:      12,
		StateRoot:      fixedGossipHex("state-root-17"),
		CreatedAtMs:    1765886400000,
	}
	sum43 := WitnessCheckpointSummary{
		SchemaVersion:  WitnessAnchorSchemaV1,
		BlindedScopeID: scopeID,
		AuditSeq:       43,
		AuditHash:      fixedGossipHex("audit-head-43"),
		LedgerSeq:      18,
		BackupSeq:      13,
		StateRoot:      fixedGossipHex("state-root-18"),
		CreatedAtMs:    1765886460000,
	}

	rec42, err := coord.Collect(sum42, []WitnessCosigner{w1, w2})
	if err != nil {
		t.Fatalf("Collect rec42: %v", err)
	}
	rec43, err := coord.Collect(sum43, []WitnessCosigner{w2, w3})
	if err != nil {
		t.Fatalf("Collect rec43: %v", err)
	}

	obs42, err := SignGossipObservation(w1, rec42, 1765886405000)
	if err != nil {
		t.Fatalf("Sign obs42: %v", err)
	}
	obs43, err := SignGossipObservation(w3, rec43, 1765886465000)
	if err != nil {
		t.Fatalf("Sign obs43: %v", err)
	}

	// Equivocation 1: Audit-hash split-view at audit_seq=42.
	sum42AuditFork := sum42
	sum42AuditFork.AuditHash = fixedGossipHex("audit-head-42-conflicting-fork")
	rec42AuditFork, err := coord.Collect(sum42AuditFork, []WitnessCosigner{w2, w3})
	if err != nil {
		t.Fatalf("Collect audit fork: %v", err)
	}
	obs42AuditFork, err := SignGossipObservation(w2, rec42AuditFork, 1765886415000)
	if err != nil {
		t.Fatalf("Sign audit fork: %v", err)
	}
	reconcileAudit, err := ReconcileWitnessGossip([]WitnessGossipObservation{obs42, obs42AuditFork}, pubMap, 2)
	if err != nil || len(reconcileAudit.Equivocations) != 1 {
		t.Fatalf("Reconcile audit fork failed: res=%+v err=%v", reconcileAudit, err)
	}

	// Equivocation 2: State-root split-view at equal (audit_seq=42, ledger_seq=17).
	sum42StateFork := sum42
	sum42StateFork.StateRoot = fixedGossipHex("state-root-17-conflicting-fork")
	rec42StateFork, err := coord.Collect(sum42StateFork, []WitnessCosigner{w1, w3})
	if err != nil {
		t.Fatalf("Collect state fork: %v", err)
	}
	obs42StateFork, err := SignGossipObservation(w3, rec42StateFork, 1765886425000)
	if err != nil {
		t.Fatalf("Sign state fork: %v", err)
	}
	reconcileState, err := ReconcileWitnessGossip([]WitnessGossipObservation{obs42, obs42StateFork}, pubMap, 2)
	if err != nil || len(reconcileState.Equivocations) != 1 {
		t.Fatalf("Reconcile state fork failed: res=%+v err=%v", reconcileState, err)
	}

	// Equivocation 3: Rollback regression via cross-counter inversion.
	sumInvA := WitnessCheckpointSummary{
		SchemaVersion:  WitnessAnchorSchemaV1,
		BlindedScopeID: scopeID,
		AuditSeq:       44,
		AuditHash:      fixedGossipHex("audit-head-44-inv"),
		LedgerSeq:      17,
		BackupSeq:      12,
		StateRoot:      fixedGossipHex("state-root-17-inv"),
		CreatedAtMs:    1765886430000,
	}
	sumInvB := WitnessCheckpointSummary{
		SchemaVersion:  WitnessAnchorSchemaV1,
		BlindedScopeID: scopeID,
		AuditSeq:       42,
		AuditHash:      fixedGossipHex("audit-head-42-inv"),
		LedgerSeq:      18,
		BackupSeq:      12,
		StateRoot:      fixedGossipHex("state-root-18-inv"),
		CreatedAtMs:    1765886435000,
	}
	recInvA, err := coord.Collect(sumInvA, []WitnessCosigner{w1, w2})
	if err != nil {
		t.Fatalf("Collect invA: %v", err)
	}
	recInvB, err := coord.Collect(sumInvB, []WitnessCosigner{w2, w3})
	if err != nil {
		t.Fatalf("Collect invB: %v", err)
	}
	obsInvA, err := SignGossipObservation(w1, recInvA, 1765886440000)
	if err != nil {
		t.Fatalf("Sign invA: %v", err)
	}
	obsInvB, err := SignGossipObservation(w3, recInvB, 1765886445000)
	if err != nil {
		t.Fatalf("Sign invB: %v", err)
	}
	reconcileRollback, err := ReconcileWitnessGossip([]WitnessGossipObservation{obsInvA, obsInvB}, pubMap, 2)
	if err != nil || len(reconcileRollback.Equivocations) != 1 {
		t.Fatalf("Reconcile rollback failed: res=%+v err=%v", reconcileRollback, err)
	}

	// Negative controls.
	forgedFalseEquiv := EquivocationProof{
		SchemaVersion:  WitnessEquivocationSchemaV1,
		BlindedScopeID: scopeID,
		Kind:           EquivocationKindAuditHash,
		RecordA:        rec42,
		RecordB:        rec43,
		DetectedAtMs:   1765886500000,
	}

	tamperedGossipObs := obs42
	sigChars := []byte(tamperedGossipObs.GossipSignatureHex)
	if sigChars[0] == 'a' {
		sigChars[0] = 'b'
	} else {
		sigChars[0] = 'a'
	}
	tamperedGossipObs.GossipSignatureHex = string(sigChars)

	singleAtt, err := w1.Cosign(sum42)
	if err != nil {
		t.Fatalf("w1.Cosign: %v", err)
	}
	underQuorumObs, err := SignGossipObservation(w1, WitnessRecord{
		Summary:      sum42,
		Attestations: []WitnessAttestation{singleAtt},
	}, 1765886510000)
	if err != nil {
		t.Fatalf("Sign underQuorumObs: %v", err)
	}

	w1Pub := w1.PublicKey()
	w2Pub := w2.PublicKey()
	w3Pub := w3.PublicKey()

	return gossipVectorFile{
		Protocol: WitnessGossipSchemaV1,
		Version:  "1.0.0",
		DomainTags: gossipDomainTagsVector{
			Gossip: DomainWitnessGossipV1,
			Anchor: WitnessAnchorDomainV1,
			Scope:  WitnessScopeDomainV1,
		},
		NetworkID:       netID,
		ScopeSaltHex:    hex.EncodeToString(scopeSalt),
		BlindedScopeID:  scopeID,
		QuorumThreshold: 2,
		WitnessRoster: []gossipWitnessRosterVector{
			{WitnessID: w1.WitnessID(), WitnessSeedHex: hex.EncodeToString(w1Seed), WitnessPublicHex: hex.EncodeToString(w1Pub[:])},
			{WitnessID: w2.WitnessID(), WitnessSeedHex: hex.EncodeToString(w2Seed), WitnessPublicHex: hex.EncodeToString(w2Pub[:])},
			{WitnessID: w3.WitnessID(), WitnessSeedHex: hex.EncodeToString(w3Seed), WitnessPublicHex: hex.EncodeToString(w3Pub[:])},
		},
		ValidReconciliation: gossipReconcileVector{
			ID:          "gossip-reconcile-consistent-2of3",
			Description: "Consistent 2-of-3 blinded witness gossip progression across two distinct peer witnesses (audit_seq 42 -> 43).",
			Observations: []gossipAnnotatedObservation{
				annotateObservation(t, obs42),
				annotateObservation(t, obs43),
			},
			ExpectedConsistent:     true,
			ExpectedLatestAuditSeq: 43,
		},
		ValidEquivocationProofs: []gossipEquivocationVector{
			{
				ID:          "equiv-audit-hash-split-view",
				Description: "Portable EquivocationProof for conflicting audit_hash digests at equal audit_seq=42.",
				Observations: []gossipAnnotatedObservation{
					annotateObservation(t, obs42),
					annotateObservation(t, obs42AuditFork),
				},
				Proof: reconcileAudit.Equivocations[0],
			},
			{
				ID:          "equiv-state-root-split-view",
				Description: "Portable EquivocationProof for conflicting state_root digests at equal (audit_seq=42, ledger_seq=17).",
				Observations: []gossipAnnotatedObservation{
					annotateObservation(t, obs42),
					annotateObservation(t, obs42StateFork),
				},
				Proof: reconcileState.Equivocations[0],
			},
			{
				ID:          "equiv-rollback-regression",
				Description: "Portable EquivocationProof for cross-counter sequence rollback inversion (audit_seq=44, ledger_seq=17 vs audit_seq=42, ledger_seq=18).",
				Observations: []gossipAnnotatedObservation{
					annotateObservation(t, obsInvA),
					annotateObservation(t, obsInvB),
				},
				Proof: reconcileRollback.Equivocations[0],
			},
		},
		NegativeControls: []gossipNegativeControl{
			{
				ID:                "neg-forged-equivocation-non-conflicting",
				Description:       "False-accusation EquivocationProof pairing two monotonically consistent 2-of-3 records (audit_seq 42 and 43) must be rejected.",
				TargetType:        "equivocation_proof",
				ExpectSchemaValid: true,
				ExpectedError:     "no_equivocation_contradiction",
				Proof:             &forgedFalseEquiv,
			},
			{
				ID:                "neg-invalid-gossip-signature",
				Description:       "WitnessGossipObservation with a modified gossip_signature_hex must fail strict Ed25519 verification.",
				TargetType:        "gossip_observation",
				ExpectSchemaValid: true,
				ExpectedError:     "invalid_gossip_signature",
				Observation:       &tamperedGossipObs,
			},
			{
				ID:                "neg-insufficient-underlying-quorum",
				Description:       "Validly peer-signed WitnessGossipObservation whose underlying WitnessRecord carries only 1 of 2 required witness attestations must be rejected.",
				TargetType:        "gossip_observation",
				ExpectSchemaValid: true,
				ExpectedError:     "insufficient_quorum",
				Observation:       &underQuorumObs,
			},
		},
	}
}

func TestWitnessGossipVectorsByteExactConformance(t *testing.T) {
	generated := buildDeterministicGossipVectors(t)
	encoded, err := json.MarshalIndent(generated, "", "  ")
	if err != nil {
		t.Fatalf("MarshalIndent: %v", err)
	}
	encoded = append(encoded, '\n')

	vectorPath := filepath.Join("..", "..", "docs", "protocols", "witness-gossip-v1-vectors.json")
	if os.Getenv("CIRCULA_UPDATE_GOSSIP_VECTORS") == "1" {
		if err := os.WriteFile(vectorPath, encoded, 0o644); err != nil {
			t.Fatalf("write vectors: %v", err)
		}
	}

	onDisk, err := os.ReadFile(vectorPath)
	if err != nil {
		t.Fatalf("read %s: %v", vectorPath, err)
	}
	if !bytes.Equal(onDisk, encoded) {
		t.Fatalf("docs/protocols/witness-gossip-v1-vectors.json does not match deterministic Go vectors (re-run with CIRCULA_UPDATE_GOSSIP_VECTORS=1)")
	}

	var parsed gossipVectorFile
	dec := json.NewDecoder(bytes.NewReader(onDisk))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&parsed); err != nil {
		t.Fatalf("strict decode gossip vectors: %v", err)
	}

	pubMap := make(map[string]statecommit.Ed25519PublicKey, len(parsed.WitnessRoster))
	for _, w := range parsed.WitnessRoster {
		pk, err := statecommit.ParseEd25519PublicKeyHex(w.WitnessPublicHex)
		if err != nil {
			t.Fatalf("ParseEd25519PublicKeyHex(%s): %v", w.WitnessID, err)
		}
		pubMap[w.WitnessID] = pk
	}

	// 1. Verify valid reconciliation vector.
	reconcileObs := make([]WitnessGossipObservation, len(parsed.ValidReconciliation.Observations))
	for i, ao := range parsed.ValidReconciliation.Observations {
		reconcileObs[i] = ao.Observation
	}
	recRes, err := ReconcileWitnessGossip(reconcileObs, pubMap, parsed.QuorumThreshold)
	if err != nil {
		t.Fatalf("ReconcileWitnessGossip valid vector: %v", err)
	}
	if recRes.Consistent != parsed.ValidReconciliation.ExpectedConsistent {
		t.Fatalf("consistent = %v, want %v", recRes.Consistent, parsed.ValidReconciliation.ExpectedConsistent)
	}
	if recRes.Scopes[parsed.BlindedScopeID].Summary.AuditSeq != parsed.ValidReconciliation.ExpectedLatestAuditSeq {
		t.Fatalf("latest audit_seq = %d, want %d", recRes.Scopes[parsed.BlindedScopeID].Summary.AuditSeq, parsed.ValidReconciliation.ExpectedLatestAuditSeq)
	}

	// 2. Verify every valid equivocation proof vector (both reconciliation and standalone verification).
	for _, ev := range parsed.ValidEquivocationProofs {
		t.Run(ev.ID, func(t *testing.T) {
			obs := make([]WitnessGossipObservation, len(ev.Observations))
			for i, ao := range ev.Observations {
				obs[i] = ao.Observation
			}
			r, err := ReconcileWitnessGossip(obs, pubMap, parsed.QuorumThreshold)
			if err != nil {
				t.Fatalf("ReconcileWitnessGossip: %v", err)
			}
			if r.Consistent || len(r.Equivocations) != 1 {
				t.Fatalf("expected 1 equivocation, got %+v", r)
			}
			if r.Equivocations[0].Kind != ev.Proof.Kind {
				t.Fatalf("kind = %q, want %q", r.Equivocations[0].Kind, ev.Proof.Kind)
			}
			if err := VerifyEquivocationProof(ev.Proof, pubMap, parsed.QuorumThreshold); err != nil {
				t.Fatalf("VerifyEquivocationProof: %v", err)
			}
		})
	}

	// 3. Verify every negative control fails with the exact expected error.
	for _, nc := range parsed.NegativeControls {
		t.Run(nc.ID, func(t *testing.T) {
			switch nc.ExpectedError {
			case "no_equivocation_contradiction":
				if nc.Proof == nil {
					t.Fatalf("missing proof in negative control")
				}
				if err := VerifyEquivocationProof(*nc.Proof, pubMap, parsed.QuorumThreshold); !errors.Is(err, ErrNoEquivocationContradiction) {
					t.Fatalf("got %v, want ErrNoEquivocationContradiction", err)
				}
			case "invalid_gossip_signature":
				if nc.Observation == nil {
					t.Fatalf("missing observation in negative control")
				}
				if err := VerifyGossipObservation(*nc.Observation, pubMap, parsed.QuorumThreshold); !errors.Is(err, ErrInvalidSignature) {
					t.Fatalf("got %v, want ErrInvalidSignature", err)
				}
			case "insufficient_quorum":
				if nc.Observation == nil {
					t.Fatalf("missing observation in negative control")
				}
				if err := VerifyGossipObservation(*nc.Observation, pubMap, parsed.QuorumThreshold); !errors.Is(err, ErrInsufficientQuorum) {
					t.Fatalf("got %v, want ErrInsufficientQuorum", err)
				}
			default:
				t.Fatalf("unknown expected_error %q", nc.ExpectedError)
			}
		})
	}
}
