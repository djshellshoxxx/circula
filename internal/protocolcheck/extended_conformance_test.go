package protocolcheck

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
	"github.com/djshellshoxxx/circula/internal/repository"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// ---------------------------------------------------------------------------
// 1. Additive SHA-256 Protocol Integrity Manifest Verification
// ---------------------------------------------------------------------------

type protocolIntegrityManifest struct {
	ManifestVersion string `json:"manifest_version"`
	SchemaVersion   string `json:"schema_version"`
	ProtocolFamily  string `json:"protocol_family"`
	Status          string `json:"status"`
	Baseline        string `json:"baseline"`
	ContractScope   struct {
		AdditiveTo                     string `json:"additive_to"`
		PreservesInterfaceContractPins int    `json:"preserves_interface_contract_pins"`
	} `json:"contract_scope"`
	Artifacts []struct {
		Path       string   `json:"path"`
		Kind       string   `json:"kind"`
		CPSVolumes []string `json:"cps_volumes"`
		Schema     string   `json:"schema"`
		SHA256     string   `json:"sha256"`
	} `json:"artifacts"`
	PinnedSHA256 map[string]string `json:"pinned_sha256"`
}

func verifySHA256Bytes(raw []byte, wantHex string) error {
	sum := sha256.Sum256(raw)
	gotHex := hex.EncodeToString(sum[:])
	if gotHex != wantHex {
		return fmt.Errorf("sha256 = %s, want %s", gotHex, wantHex)
	}
	return nil
}

func TestProtocolIntegrityManifestPins(t *testing.T) {
	var manifest protocolIntegrityManifest
	loadProtocolJSON(t, "protocol-integrity-manifest.json", &manifest)

	if manifest.ManifestVersion != "1.0.0" {
		t.Fatalf("manifest_version = %q, want 1.0.0", manifest.ManifestVersion)
	}
	if manifest.SchemaVersion != "circula.protocol-integrity-manifest.v1" {
		t.Fatalf("schema_version = %q, want circula.protocol-integrity-manifest.v1", manifest.SchemaVersion)
	}
	if manifest.ContractScope.PreservesInterfaceContractPins != 90 {
		t.Fatalf("preserves_interface_contract_pins = %d, want 90", manifest.ContractScope.PreservesInterfaceContractPins)
	}
	if len(manifest.Artifacts) == 0 || len(manifest.Artifacts) != len(manifest.PinnedSHA256) {
		t.Fatalf("artifact count (%d) must equal pinned_sha256 count (%d)", len(manifest.Artifacts), len(manifest.PinnedSHA256))
	}

	// Ensure strict disjointness from interface-contract.json's 90 immutable pins.
	var contract interfaceContract
	loadProtocolJSON(t, "interface-contract.json", &contract)
	icPins := make(map[string]bool)
	icTotal := 0
	for _, mod := range contract.Modules {
		icTotal += len(mod.PinnedSHA256)
		for rel := range mod.PinnedSHA256 {
			icPins[rel] = true
		}
	}
	if icTotal != 90 {
		t.Fatalf("interface-contract.json pin count = %d, want 90", icTotal)
	}

	seen := make(map[string]bool, len(manifest.Artifacts))
	for _, art := range manifest.Artifacts {
		if art.Path == "" || strings.Contains(art.Path, "..") || filepath.IsAbs(art.Path) {
			t.Fatalf("invalid artifact path %q", art.Path)
		}
		if seen[art.Path] {
			t.Fatalf("duplicate artifact path %q", art.Path)
		}
		seen[art.Path] = true
		if icPins[art.Path] {
			t.Errorf("manifest path %q overlaps immutable interface-contract.json pins", art.Path)
		}
		if manifest.PinnedSHA256[art.Path] != art.SHA256 {
			t.Errorf("artifact %q digest mismatch between artifacts and pinned_sha256", art.Path)
		}
		raw, err := os.ReadFile(protocolPath(art.Path))
		if err != nil {
			t.Errorf("read pinned artifact %q: %v", art.Path, err)
			continue
		}
		if err := verifySHA256Bytes(raw, art.SHA256); err != nil {
			t.Errorf("pinned artifact %q: %v", art.Path, err)
		}
	}

	// Negative tamper control: flipping 1 byte of the first pinned artifact must fail verification.
	sample := manifest.Artifacts[0]
	raw, err := os.ReadFile(protocolPath(sample.Path))
	if err != nil {
		t.Fatalf("read sample %s: %v", sample.Path, err)
	}
	tampered := append([]byte(nil), raw...)
	tampered[0] ^= 0x01
	if err := verifySHA256Bytes(tampered, sample.SHA256); err == nil {
		t.Fatal("1-byte tamper unexpectedly passed SHA-256 verification")
	}
}

// ---------------------------------------------------------------------------
// 2. Formal State Machines Conformance Against internal/domain
// ---------------------------------------------------------------------------

type stateMachinesDoc struct {
	SchemaVersion string `json:"schema_version"`
	Machines      []struct {
		ID            string            `json:"id"`
		States        []string          `json:"states"`
		Initial       string            `json:"initial"`
		Terminal      []string          `json:"terminal"`
		Aliases       map[string]string `json:"aliases"`
		Constants     map[string]any    `json:"constants"`
		DomainBinding struct {
			PersistedStatuses      []string            `json:"persisted_statuses"`
			DomainTransitionMatrix map[string][]string `json:"domain_transition_matrix"`
			AccountStateFor        map[string]string   `json:"account_state_for"`
		} `json:"domain_binding"`
		Transitions []struct {
			From        string `json:"from"`
			Command     string `json:"command"`
			To          string `json:"to"`
			AuditAction string `json:"audit_action"`
		} `json:"transitions"`
	} `json:"machines"`
}

func TestExtendedStateMachinesAgainstDomain(t *testing.T) {
	var doc stateMachinesDoc
	loadProtocolJSON(t, "state-machines.json", &doc)

	byID := make(map[string]int, len(doc.Machines))
	for i, m := range doc.Machines {
		byID[m.ID] = i
	}

	// 2a. member_lifecycle: exhaustive CheckMemberTransition + AccountStateFor
	t.Run("member_lifecycle", func(t *testing.T) {
		m := doc.Machines[byID["member_lifecycle"]]
		wantPersisted := make(map[string]bool, len(m.DomainBinding.PersistedStatuses))
		for _, s := range m.DomainBinding.PersistedStatuses {
			wantPersisted[s] = true
		}
		if len(wantPersisted) != len(domain.AllMemberStatuses) {
			t.Fatalf("persisted_statuses len = %d, want %d", len(wantPersisted), len(domain.AllMemberStatuses))
		}
		for _, s := range domain.AllMemberStatuses {
			if !wantPersisted[string(s)] {
				t.Errorf("domain.MemberStatus %q missing from state-machines.json persisted_statuses", s)
			}
			gotAcct := string(domain.AccountStateFor(s))
			wantAcct := m.DomainBinding.AccountStateFor[string(s)]
			if gotAcct != wantAcct {
				t.Errorf("AccountStateFor(%q) = %q, want %q", s, gotAcct, wantAcct)
			}
		}

		// Exhaustive 4x4 matrix over domain.AllMemberStatuses.
		for _, from := range domain.AllMemberStatuses {
			allowed := m.DomainBinding.DomainTransitionMatrix[string(from)]
			for _, to := range domain.AllMemberStatuses {
				err := domain.CheckMemberTransition(from, to)
				wantOK := slices.Contains(allowed, string(to))
				if wantOK && err != nil {
					t.Errorf("CheckMemberTransition(%s, %s) failed: %v", from, to, err)
				}
				if !wantOK {
					if err == nil {
						t.Errorf("CheckMemberTransition(%s, %s) succeeded, want CodeInvalidState", from, to)
					} else if domain.CodeOf(err) != domain.CodeInvalidState {
						t.Errorf("CheckMemberTransition(%s, %s) code = %q, want %q", from, to, domain.CodeOf(err), domain.CodeInvalidState)
					}
				}
			}
		}
	})

	// 2b. dispute_lifecycle: exhaustive 25-pair NextDisputeStatus cross-product
	t.Run("dispute_lifecycle", func(t *testing.T) {
		m := doc.Machines[byID["dispute_lifecycle"]]
		if len(m.States) != len(domain.AllDisputeStatuses) {
			t.Fatalf("dispute states len = %d, want %d", len(m.States), len(domain.AllDisputeStatuses))
		}
		for _, s := range domain.AllDisputeStatuses {
			if !slices.Contains(m.States, string(s)) {
				t.Errorf("domain.DisputeStatus %q missing from state-machines.json", s)
			}
		}
		permitted := make(map[domain.DisputeStatus]map[domain.DisputeCommand]domain.DisputeStatus)
		for _, tr := range m.Transitions {
			from := domain.DisputeStatus(tr.From)
			cmd := domain.DisputeCommand(tr.Command)
			to := domain.DisputeStatus(tr.To)
			if permitted[from] == nil {
				permitted[from] = make(map[domain.DisputeCommand]domain.DisputeStatus)
			}
			permitted[from][cmd] = to
		}
		for _, from := range domain.AllDisputeStatuses {
			for _, cmd := range domain.AllDisputeCommands {
				got, err := domain.NextDisputeStatus(from, cmd)
				if want, ok := permitted[from][cmd]; ok {
					if err != nil || got != want {
						t.Errorf("NextDisputeStatus(%s, %s) = (%s, %v), want (%s, nil)", from, cmd, got, err, want)
					}
				} else {
					if err == nil {
						t.Errorf("NextDisputeStatus(%s, %s) = %s, want CodeInvalidState", from, cmd, got)
					} else if domain.CodeOf(err) != domain.CodeInvalidState || !errors.Is(err, domain.ErrInvalidState) {
						t.Errorf("NextDisputeStatus(%s, %s) err = %v, want ErrInvalidState", from, cmd, err)
					}
					if got != from {
						t.Errorf("NextDisputeStatus(%s, %s) mutated state to %s", from, cmd, got)
					}
				}
			}
		}
	})

	// 2c. pending_adjustment_lifecycle constants
	t.Run("pending_adjustment_lifecycle", func(t *testing.T) {
		m := doc.Machines[byID["pending_adjustment_lifecycle"]]
		wantStatuses := []domain.PendingStatus{
			domain.PendingOpen,
			domain.PendingApproved,
			domain.PendingRejected,
			domain.PendingExpired,
			domain.PendingCancelled,
		}
		for _, s := range wantStatuses {
			if !slices.Contains(m.States, string(s)) {
				t.Errorf("domain.PendingStatus %q missing from pending_adjustment_lifecycle", s)
			}
		}
		if len(m.States) != len(wantStatuses) {
			t.Errorf("pending_adjustment_lifecycle has %d states, want %d", len(m.States), len(wantStatuses))
		}
	})

	// 2d. break_glass_lifecycle Status(t) and 4h max TTL
	t.Run("break_glass_lifecycle", func(t *testing.T) {
		m := doc.Machines[byID["break_glass_lifecycle"]]
		base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
		exp := base.Add(domain.BreakGlassMaxTTL)
		openSess := &domain.BreakGlassSession{OpenedAt: base, ExpiresAt: exp}
		closedAt := base.Add(time.Hour)
		closedSess := &domain.BreakGlassSession{OpenedAt: base, ExpiresAt: exp, ClosedAt: &closedAt, ClosedReason: domain.BreakGlassClosedByOperator}
		expiredSess := &domain.BreakGlassSession{OpenedAt: base, ExpiresAt: exp}

		gotStates := []string{
			openSess.Status(base.Add(time.Minute)),
			closedSess.Status(base.Add(2 * time.Hour)),
			expiredSess.Status(exp),
		}
		for _, st := range gotStates {
			if !slices.Contains(m.States, st) {
				t.Errorf("BreakGlassSession.Status returned %q, missing from state-machines.json", st)
			}
		}
		if openSess.LiveAt(exp) {
			t.Error("BreakGlassSession.LiveAt(ExpiresAt) = true, want false at exact boundary")
		}
		if domain.BreakGlassMaxTTL != 120*time.Minute {
			t.Errorf("BreakGlassMaxTTL = %v, want 120m (approved 2026-12-16 parameter, DECISIONS.md §6)", domain.BreakGlassMaxTTL)
		}
	})

	// 2e. network_lifecycle persisted/derived states
	t.Run("network_lifecycle", func(t *testing.T) {
		m := doc.Machines[byID["network_lifecycle"]]
		for _, s := range []domain.NetworkStatus{domain.NetworkSetup, domain.NetworkActive, domain.NetworkClosing, domain.NetworkClosed} {
			if !slices.Contains(m.States, string(s)) {
				t.Errorf("domain.NetworkStatus %q missing from network_lifecycle", s)
			}
		}
		if !slices.Contains(m.States, "frozen") {
			t.Error("frozen overlay state missing from network_lifecycle")
		}
	})

	// 2f. erasure_deferral_lifecycle audit actions and constants
	t.Run("erasure_deferral_lifecycle", func(t *testing.T) {
		m := doc.Machines[byID["erasure_deferral_lifecycle"]]
		if domain.DeferralOpenDispute != "open_dispute" {
			t.Errorf("DeferralOpenDispute = %q", domain.DeferralOpenDispute)
		}
		actions := make(map[string]bool)
		for _, tr := range m.Transitions {
			actions[tr.AuditAction] = true
		}
		for _, want := range []string{domain.ActErasureDeferralSuperseded, domain.ActErasureDeferralDone} {
			if !actions[want] {
				t.Errorf("audit action %q missing from erasure_deferral_lifecycle transitions", want)
			}
		}
	})
}

// ---------------------------------------------------------------------------
// 3. Canonical Serialization Service Idempotency Payload Parity
// ---------------------------------------------------------------------------

type canonicalSerializationDoc struct {
	ServiceIdempotencyPayloads struct {
		Operations []struct {
			Operation            string `json:"operation"`
			ExampleCanonicalJSON string `json:"example_canonical_json"`
			ExampleSHA256        string `json:"example_sha256"`
		} `json:"operations"`
	} `json:"service_idempotency_payloads"`
}

func TestCanonicalSerializationServiceIdempotencyParity(t *testing.T) {
	var doc canonicalSerializationDoc
	loadProtocolJSON(t, "canonical-serialization.json", &doc)

	byOp := make(map[string]struct{ json, sha string })
	for _, op := range doc.ServiceIdempotencyPayloads.Operations {
		byOp[op.Operation] = struct{ json, sha string }{op.ExampleCanonicalJSON, op.ExampleSHA256}
	}

	type declineWire struct {
		service.TxRef
		Reason string
	}
	type inviteWire struct {
		TTL int64
	}

	checks := []struct {
		op  string
		val any
	}{
		{
			op: "tx.propose",
			val: service.ProposeInput{
				CounterpartyID: "member-b",
				Direction:      service.ProposerPays,
				Amount:         60,
				ListingID:      "",
				Note:           "",
				IdempotencyKey: "ignored-key",
			},
		},
		{
			op: "tx.accept",
			val: service.TxRef{
				TxID:           "tx-000001",
				IdempotencyKey: "ignored-key",
			},
		},
		{
			op: "tx.decline",
			val: declineWire{
				TxRef:  service.TxRef{TxID: "tx-000001", IdempotencyKey: "ignored-key"},
				Reason: "",
			},
		},
		{
			op: "tx.cancel",
			val: service.CancelInput{
				TxID:           "tx-000001",
				Reason:         "admin cancel reason",
				IdempotencyKey: "ignored-key",
			},
		},
		{
			op: "tx.reverse",
			val: service.ReverseInput{
				TxID:           "tx-000001",
				Amount:         15,
				Reason:         "partial\trefund",
				IdempotencyKey: "ignored-key",
			},
		},
		{
			op: "adjustment.create",
			val: service.AdjustInput{
				MemberID:       "mem-1",
				Amount:         500,
				Direction:      service.AdjustCredit,
				Reason:         "correction",
				RelatedTxID:    "",
				IdempotencyKey: "ignored-key",
			},
		},
		{
			op: "dispute.open",
			val: service.OpenDisputeInput{
				TxID:           "tx-1",
				Category:       "not_delivered",
				Statement:      "item missing",
				IdempotencyKey: "ignored-key",
			},
		},
		{
			op: "dispute.respond",
			val: service.RespondInput{
				DisputeID:      "disp-1",
				Response:       "delivered on Tuesday",
				IdempotencyKey: "ignored-key",
			},
		},
		{
			op: "dispute.resolve",
			val: service.ResolveInput{
				DisputeID:      "disp-1",
				Outcome:        domain.OutcomeDismissed,
				Amount:         0,
				Rationale:      "evidence confirms delivery",
				WaiveResponse:  false,
				WaiveReason:    "",
				IdempotencyKey: "ignored-key",
			},
		},
		{
			op: "dispute.rereview",
			val: service.ReReviewRequestInput{
				DisputeID:      "disp-1",
				Reason:         "new receipt",
				IdempotencyKey: "ignored-key",
			},
		},
		{
			op: "dispute.rereview.decide",
			val: service.ReReviewDecideInput{
				DisputeID:      "disp-1",
				Outcome:        "confirmed",
				Amount:         0,
				Rationale:      "original decision stands",
				IdempotencyKey: "ignored-key",
			},
		},
		{
			op:  "invitation.create",
			val: inviteWire{TTL: int64(7 * 24 * time.Hour)},
		},
	}

	if len(checks) != len(doc.ServiceIdempotencyPayloads.Operations) {
		t.Fatalf("checked %d operations, canonical-serialization.json lists %d", len(checks), len(doc.ServiceIdempotencyPayloads.Operations))
	}

	for _, tc := range checks {
		t.Run(tc.op, func(t *testing.T) {
			want, ok := byOp[tc.op]
			if !ok {
				t.Fatalf("operation %q missing from canonical-serialization.json", tc.op)
			}
			gotBytes, err := json.Marshal(tc.val)
			if err != nil {
				t.Fatalf("marshal %s: %v", tc.op, err)
			}
			if string(gotBytes) != want.json {
				t.Errorf("%s canonical JSON =\n  %s\nwant:\n  %s", tc.op, string(gotBytes), want.json)
			}
			if want.sha != "" {
				if err := verifySHA256Bytes(gotBytes, want.sha); err != nil {
					t.Errorf("%s digest: %v", tc.op, err)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 4. Executable Checkpoint v1 Vectors (Preimage, Ed25519, Quorum, Progression)
// ---------------------------------------------------------------------------

type checkpointPayload struct {
	NetworkID   string `json:"network_id"`
	AuditSeq    int64  `json:"audit_seq"`
	AuditHash   string `json:"audit_hash"`
	LedgerSeq   int64  `json:"ledger_seq"`
	BackupSeq   int64  `json:"backup_seq"`
	CreatedAtMs int64  `json:"created_at_ms"`
}

type signedCheckpoint struct {
	Payload      checkpointPayload `json:"payload"`
	SignerID     string            `json:"signer_id"`
	SignatureHex string            `json:"signature_hex"`
}

type checkpointV1VectorsDoc struct {
	DomainPrefix    string `json:"domain_prefix"`
	DomainPrefixHex string `json:"domain_prefix_hex"`
	Signers         []struct {
		SignerID     string `json:"signer_id"`
		Trusted      bool   `json:"trusted"`
		SeedHex      string `json:"seed_hex"`
		PublicKeyHex string `json:"public_key_hex"`
	} `json:"signers"`
	PreimageVectors []struct {
		ID                   string            `json:"id"`
		Payload              checkpointPayload `json:"payload"`
		CanonicalPreimageHex string            `json:"canonical_preimage_hex"`
	} `json:"preimage_vectors"`
	PublicKeyVectors []struct {
		ID            string `json:"id"`
		PublicKeyHex  string `json:"public_key_hex"`
		ExpectedValid bool   `json:"expected_valid"`
		ExpectedError string `json:"expected_error"`
	} `json:"public_key_vectors"`
	SingleSignerVectors []struct {
		ID             string           `json:"id"`
		TrustedSigners []string         `json:"trusted_signers"`
		Checkpoint     signedCheckpoint `json:"checkpoint"`
		ExpectedValid  bool             `json:"expected_valid"`
		ExpectedError  string           `json:"expected_error"`
	} `json:"single_signer_vectors"`
	QuorumVectors []struct {
		ID             string   `json:"id"`
		TrustedSigners []string `json:"trusted_signers"`
		Threshold      int      `json:"threshold"`
		Checkpoint     struct {
			Payload      checkpointPayload `json:"payload"`
			Attestations []struct {
				SignerID     string `json:"signer_id"`
				SignatureHex string `json:"signature_hex"`
			} `json:"attestations"`
		} `json:"checkpoint"`
		ExpectedValid           bool     `json:"expected_valid"`
		ExpectedVerifiedSigners []string `json:"expected_verified_signers"`
		ExpectedError           string   `json:"expected_error"`
	} `json:"quorum_vectors"`
	ProgressionVectors []struct {
		ID             string           `json:"id"`
		TrustedSigners []string         `json:"trusted_signers"`
		Previous       signedCheckpoint `json:"previous"`
		Candidate      signedCheckpoint `json:"candidate"`
		ExpectedValid  bool             `json:"expected_valid"`
		ExpectedError  string           `json:"expected_error"`
	} `json:"progression_vectors"`
}

func encodeCheckpointPreimage(p checkpointPayload) []byte {
	var buf bytes.Buffer
	buf.WriteString("circula.checkpoint.v1\n")
	writeLenStr := func(s string) {
		var lenBuf [8]byte
		binary.BigEndian.PutUint64(lenBuf[:], uint64(len(s)))
		buf.Write(lenBuf[:])
		buf.WriteString(s)
	}
	writeI64 := func(v int64) {
		var iBuf [8]byte
		binary.BigEndian.PutUint64(iBuf[:], uint64(v))
		buf.Write(iBuf[:])
	}
	writeLenStr(p.NetworkID)
	writeI64(p.AuditSeq)
	writeLenStr(p.AuditHash)
	writeI64(p.LedgerSeq)
	writeI64(p.BackupSeq)
	writeI64(p.CreatedAtMs)
	return buf.Bytes()
}

// validateStrictEd25519PubKey rejects non-canonical y >= 2^255-19 and small-order
// Edwards25519 torsion points (all 8 points of order dividing 8), matching
// ed25519-dalek strict verification in sdk/rust/crates/circula-crypto/src/checkpoint.rs.
func validateStrictEd25519PubKey(pub []byte) bool {
	if len(pub) != ed25519.PublicKeySize {
		return false
	}
	// Check canonical y < p = 2^255 - 19.
	p := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(19))
	yBE := make([]byte, 32)
	for i := 0; i < 32; i++ {
		yBE[31-i] = pub[i]
	}
	yBE[0] &= 0x7f
	y := new(big.Int).SetBytes(yBE)
	if y.Cmp(p) >= 0 {
		return false
	}
	// Known 8 small-order torsion points on Ed25519 (order 1, 2, 4, 8).
	weakHex := []string{
		"0100000000000000000000000000000000000000000000000000000000000000", // order 1 (identity)
		"ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f", // order 2
		"0000000000000000000000000000000000000000000000000000000000000000", // order 4 (+x)
		"0000000000000000000000000000000000000000000000000000000000000080", // order 4 (-x)
		"c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a", // order 8
		"c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac03fa", // order 8
		"26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05", // order 8
		"26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc85", // order 8
	}
	h := hex.EncodeToString(pub)
	return !slices.Contains(weakHex, h)
}

func checkCheckpointPayload(p checkpointPayload) string {
	if p.AuditSeq < 0 || p.LedgerSeq < 0 || p.BackupSeq < 0 {
		return "NegativeSequence"
	}
	if (p.AuditSeq == 0) != (p.AuditHash == "") {
		return "InvalidAuditHashState"
	}
	return ""
}

func TestCheckpointV1Vectors(t *testing.T) {
	var doc checkpointV1VectorsDoc
	loadProtocolJSON(t, "checkpoint-v1-vectors.json", &doc)

	pubKeys := make(map[string]ed25519.PublicKey, len(doc.Signers))
	for _, s := range doc.Signers {
		seed, err := hex.DecodeString(s.SeedHex)
		if err != nil {
			t.Fatalf("signer %s seed hex: %v", s.SignerID, err)
		}
		priv := ed25519.NewKeyFromSeed(seed)
		pub := priv.Public().(ed25519.PublicKey)
		if hex.EncodeToString(pub) != s.PublicKeyHex {
			t.Fatalf("signer %s pubkey = %x, want %s", s.SignerID, pub, s.PublicKeyHex)
		}
		pubKeys[s.SignerID] = pub
	}

	verifySingle := func(trusted []string, cp signedCheckpoint) string {
		if !slices.Contains(trusted, cp.SignerID) {
			return "UnknownSigner"
		}
		pub, ok := pubKeys[cp.SignerID]
		if !ok {
			return "UnknownSigner"
		}
		sig, err := hex.DecodeString(cp.SignatureHex)
		if err != nil || len(sig) != ed25519.SignatureSize {
			return "InvalidSignatureEncoding"
		}
		if !ed25519.Verify(pub, encodeCheckpointPreimage(cp.Payload), sig) {
			return "InvalidSignature"
		}
		return ""
	}

	for _, vec := range doc.PreimageVectors {
		t.Run("preimage/"+vec.ID, func(t *testing.T) {
			got := hex.EncodeToString(encodeCheckpointPreimage(vec.Payload))
			if got != vec.CanonicalPreimageHex {
				t.Errorf("preimage = %s, want %s", got, vec.CanonicalPreimageHex)
			}
		})
	}

	for _, vec := range doc.PublicKeyVectors {
		t.Run("pubkey/"+vec.ID, func(t *testing.T) {
			raw, err := hex.DecodeString(vec.PublicKeyHex)
			if err != nil {
				t.Fatalf("decode hex: %v", err)
			}
			gotValid := validateStrictEd25519PubKey(raw)
			if gotValid != vec.ExpectedValid {
				t.Errorf("validateStrictEd25519PubKey = %t, want %t", gotValid, vec.ExpectedValid)
			}
		})
	}

	for _, vec := range doc.SingleSignerVectors {
		t.Run("single/"+vec.ID, func(t *testing.T) {
			gotErr := verifySingle(vec.TrustedSigners, vec.Checkpoint)
			if (gotErr == "") != vec.ExpectedValid || gotErr != vec.ExpectedError {
				t.Errorf("verifySingle = %q, want valid=%t err=%q", gotErr, vec.ExpectedValid, vec.ExpectedError)
			}
		})
	}

	for _, vec := range doc.QuorumVectors {
		t.Run("quorum/"+vec.ID, func(t *testing.T) {
			seen := make(map[string]bool)
			var verified []string
			var gotErr string
			preimage := encodeCheckpointPreimage(vec.Checkpoint.Payload)
			for _, att := range vec.Checkpoint.Attestations {
				if seen[att.SignerID] {
					gotErr = "DuplicateSigner"
					break
				}
				seen[att.SignerID] = true
				if !slices.Contains(vec.TrustedSigners, att.SignerID) {
					gotErr = "UnknownSigner"
					break
				}
				sig, err := hex.DecodeString(att.SignatureHex)
				if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(pubKeys[att.SignerID], preimage, sig) {
					gotErr = "InvalidSignature"
					break
				}
				verified = append(verified, att.SignerID)
			}
			if gotErr == "" && len(verified) < vec.Threshold {
				gotErr = "InsufficientQuorum"
			}
			if (gotErr == "") != vec.ExpectedValid || gotErr != vec.ExpectedError {
				t.Errorf("quorum = %q, want valid=%t err=%q", gotErr, vec.ExpectedValid, vec.ExpectedError)
			}
			if vec.ExpectedValid && !slices.Equal(verified, vec.ExpectedVerifiedSigners) {
				t.Errorf("verified signers = %v, want %v", verified, vec.ExpectedVerifiedSigners)
			}
		})
	}

	for _, vec := range doc.ProgressionVectors {
		t.Run("progression/"+vec.ID, func(t *testing.T) {
			var gotErr string
			if err := verifySingle(vec.TrustedSigners, vec.Previous); err != "" {
				gotErr = "InvalidPreviousSignature"
			} else if err := verifySingle(vec.TrustedSigners, vec.Candidate); err != "" {
				gotErr = "InvalidCandidateSignature"
			} else if err := checkCheckpointPayload(vec.Previous.Payload); err != "" {
				gotErr = err
			} else if err := checkCheckpointPayload(vec.Candidate.Payload); err != "" {
				gotErr = err
			} else if vec.Previous.Payload.NetworkID != vec.Candidate.Payload.NetworkID {
				gotErr = "NetworkIdMismatch"
			} else if vec.Candidate.Payload.AuditSeq < vec.Previous.Payload.AuditSeq {
				gotErr = "AuditSeqRollback"
			} else if vec.Candidate.Payload.LedgerSeq < vec.Previous.Payload.LedgerSeq {
				gotErr = "LedgerSeqRollback"
			} else if vec.Candidate.Payload.BackupSeq < vec.Previous.Payload.BackupSeq {
				gotErr = "BackupSeqRollback"
			} else if vec.Candidate.Payload.AuditSeq == vec.Previous.Payload.AuditSeq &&
				vec.Candidate.Payload.AuditHash != vec.Previous.Payload.AuditHash {
				gotErr = "AuditHashEquivocation"
			}
			if (gotErr == "") != vec.ExpectedValid || gotErr != vec.ExpectedError {
				t.Errorf("progression = %q, want valid=%t err=%q", gotErr, vec.ExpectedValid, vec.ExpectedError)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 5. Extended Mutual-Credit Conformance Vectors Against Live Go Service + Store + Integrity
// ---------------------------------------------------------------------------

type extendedMutualCreditDoc struct {
	ProposalGates []struct {
		ID     string `json:"id"`
		Policy struct {
			DefaultCreditLimit        string `json:"default_credit_limit"`
			DefaultFlagBlocksPayer    bool   `json:"default_flag_blocks_payer"`
			TermsPublished            bool   `json:"terms_published"`
			MaxOpenProposalsPerMember int    `json:"max_open_proposals_per_member"`
			MaxOpenRequestsPerPair    int    `json:"max_open_requests_per_pair"`
		} `json:"policy"`
		Setup struct {
			ProposerAcceptedTerms     bool     `json:"proposer_accepted_terms"`
			DefaultFlaggedMembers     []string `json:"default_flagged_members"`
			PriorOpenPayByProposer    int      `json:"prior_open_pay_by_proposer"`
			PriorOpenRequestsSamePair int      `json:"prior_open_requests_same_pair"`
			PriorOpenRequestAmtEach   string   `json:"prior_open_request_amount_each"`
		} `json:"setup"`
		Proposal struct {
			Proposer     string `json:"proposer"`
			Counterparty string `json:"counterparty"`
			Direction    string `json:"direction"`
			Amount       string `json:"amount"`
		} `json:"proposal"`
		Expected struct {
			Outcome            string `json:"outcome"`
			PayerReservedAfter string `json:"payer_reserved_after"`
		} `json:"expected"`
	} `json:"proposal_gates"`

	DeclineCancelReplay []struct {
		ID               string   `json:"id"`
		SuspendedMembers []string `json:"suspended_members"`
		AdminMembers     []string `json:"admin_members"`
		Proposals        []struct {
			Name         string `json:"name"`
			Proposer     string `json:"proposer"`
			Counterparty string `json:"counterparty"`
			Direction    string `json:"direction"`
			Amount       string `json:"amount"`
		} `json:"proposals"`
		Steps []struct {
			AdvanceMs        int64  `json:"advance_ms"`
			Op               string `json:"op"`
			Actor            string `json:"actor"`
			Tx               string `json:"tx"`
			IdempotencyKey   string `json:"idempotency_key"`
			Reason           string `json:"reason"`
			Expected         string `json:"expected"`
			ExpectedTxStatus string `json:"expected_tx_status"`
		} `json:"steps"`
	} `json:"decline_cancel_replay"`

	ReversalGuards []struct {
		ID                string `json:"id"`
		InitialTradeState string `json:"initial_trade_state"`
		TradeAmount       string `json:"trade_amount"`
		PayeeCreditLimit  string `json:"payee_credit_limit"`
		PayeeExtraDebit   string `json:"payee_extra_debit"`
		Steps             []struct {
			Actor                  string `json:"actor"`
			Target                 string `json:"target"`
			Amount                 string `json:"amount"`
			Reason                 string `json:"reason"`
			Expected               string `json:"expected"`
			ExpectedOriginalStatus string `json:"expected_original_status"`
			ExpectedReversedTotal  string `json:"expected_reversed_total"`
		} `json:"steps"`
	} `json:"reversal_guards"`

	SnapshotWitnessTampering []struct {
		ID                 string `json:"id"`
		PolicyDefaultLimit string `json:"policy_default_limit"`
		PostedAtMs         int64  `json:"posted_at_ms"`
		DebitAmount        string `json:"debit_amount"`
		TamperKind         string `json:"tamper_kind"`
		Witness            *struct {
			TargetLeg            string  `json:"target_leg"`
			CheckedAtMs          int64   `json:"checked_at_ms"`
			PolicyVersion        int     `json:"policy_version"`
			BalanceBefore        string  `json:"balance_before"`
			IsSystem             bool    `json:"is_system"`
			LimitOverride        *string `json:"limit_override"`
			LimitOverrideUntilMs *int64  `json:"limit_override_until_ms"`
			EffectiveLimit       string  `json:"effective_limit"`
		} `json:"witness"`
		ExpectedOK                 bool   `json:"expected_ok"`
		ExpectedFailureCode        string `json:"expected_failure_code"`
		ExpectedGoFindingSubstring string `json:"expected_go_finding_substring"`
		ExpectedCoverage           struct {
			Status             string `json:"status"`
			CheckedDebits      int64  `json:"checked_debits"`
			UnverifiableDebits int64  `json:"unverifiable_debits"`
		} `json:"expected_coverage"`
	} `json:"snapshot_witness_tampering"`
}

func mustParseI64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parse int64 %q: %v", s, err)
	}
	return n
}

func parseDir(t *testing.T, s string) service.Direction {
	t.Helper()
	switch s {
	case "pay":
		return service.ProposerPays
	case "request":
		return service.ProposerIsPaid
	default:
		t.Fatalf("unknown trade direction %q", s)
		return ""
	}
}

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func TestMutualCreditExtendedVectorsLiveGo(t *testing.T) {
	var doc extendedMutualCreditDoc
	loadProtocolJSON(t, "mutual-credit-extended-vectors.json", &doc)

	// 5a. Proposal gates (CPS-002 §5.3)
	t.Run("proposal_gates", func(t *testing.T) {
		for _, tc := range doc.ProposalGates {
			t.Run(tc.ID, func(t *testing.T) {
				e := tu.NewEnvConfig(t, nil, func(cfg *service.Config) {
					cfg.MaxOpenProposalsPerMember = tc.Policy.MaxOpenProposalsPerMember
					cfg.MaxOpenRequestsPerPair = tc.Policy.MaxOpenRequestsPerPair
				})
				admin := e.Person("admin@example.org")
				net, _ := e.Network(admin, "gates", func(p *domain.Policy) {
					p.DefaultCreditLimit = mustParseI64(t, tc.Policy.DefaultCreditLimit)
					p.DefaultFlagBlocksPayer = tc.Policy.DefaultFlagBlocksPayer
				})
				a, ma := e.Member(admin, net, "member-a@example.org")
				b, mb := e.Member(admin, net, "member-b@example.org")
				c, mc := e.Member(admin, net, "member-c@example.org")
				actors := map[string]domain.Actor{"A": a, "B": b, "C": c}
				members := map[string]*domain.Member{"A": ma, "B": mb, "C": mc}

				if tc.Policy.TermsPublished {
					terms := tu.Must(e.Svc.PublishTerms(e.Ctx, admin, net.ID, "Synthetic test network terms v1."))
					for _, key := range []string{"A", "B", "C"} {
						if key == tc.Proposal.Proposer && !tc.Setup.ProposerAcceptedTerms {
							continue
						}
						if err := e.Svc.AcceptTerms(e.Ctx, actors[key], net.ID, terms.Version); err != nil {
							t.Fatalf("accept terms %s: %v", key, err)
						}
					}
				}

				for i := 0; i < tc.Setup.PriorOpenPayByProposer; i++ {
					tu.Must(e.Svc.ProposeTransaction(e.Ctx, actors[tc.Proposal.Proposer], net.ID, service.ProposeInput{
						CounterpartyID: members[tc.Proposal.Counterparty].ID,
						Direction:      service.ProposerPays,
						Amount:         1,
						IdempotencyKey: e.Key(),
					}))
				}

				reqAmt := mustParseI64(t, tc.Setup.PriorOpenRequestAmtEach)
				for i := 0; i < tc.Setup.PriorOpenRequestsSamePair; i++ {
					tu.Must(e.Svc.ProposeTransaction(e.Ctx, actors[tc.Proposal.Proposer], net.ID, service.ProposeInput{
						CounterpartyID: members[tc.Proposal.Counterparty].ID,
						Direction:      service.ProposerIsPaid,
						Amount:         reqAmt,
						IdempotencyKey: e.Key(),
					}))
				}

				for _, flagged := range tc.Setup.DefaultFlaggedMembers {
					if err := e.Svc.SetDefaultFlag(e.Ctx, admin, net.ID, members[flagged].ID, true, "test flag"); err != nil {
						t.Fatalf("set default flag %s: %v", flagged, err)
					}
				}

				tx, err := e.Svc.ProposeTransaction(e.Ctx, actors[tc.Proposal.Proposer], net.ID, service.ProposeInput{
					CounterpartyID: members[tc.Proposal.Counterparty].ID,
					Direction:      parseDir(t, tc.Proposal.Direction),
					Amount:         mustParseI64(t, tc.Proposal.Amount),
					IdempotencyKey: e.Key(),
				})
				var got string
				if err == nil {
					got = string(tx.Status)
				} else {
					got = string(domain.CodeOf(err))
				}
				if got != tc.Expected.Outcome {
					t.Fatalf("outcome = %q (%v), want %q", got, err, tc.Expected.Outcome)
				}

				if tc.Expected.PayerReservedAfter != "" {
					payerKey := tc.Proposal.Proposer
					if tc.Proposal.Direction == "request" {
						payerKey = tc.Proposal.Counterparty
					}
					bal := tu.Must(e.Svc.GetBalance(e.Ctx, actors[payerKey], net.ID))
					wantRes := mustParseI64(t, tc.Expected.PayerReservedAfter)
					if bal.ReservedOutgoing != wantRes {
						t.Errorf("payer %s reserved_outgoing = %d, want %d", payerKey, bal.ReservedOutgoing, wantRes)
					}
				}
			})
		}
	})

	// 5b. Decline & cancel replay, conflicts, expiry, non-party SA-01, wrong-party, admin reason, suspended
	t.Run("decline_cancel_replay", func(t *testing.T) {
		for _, sc := range doc.DeclineCancelReplay {
			t.Run(sc.ID, func(t *testing.T) {
				e := tu.NewEnv(t)
				admin := e.Person("admin@example.org")
				net, _ := e.Network(admin, "exit", func(p *domain.Policy) {
					p.DefaultCreditLimit = 500
					p.ProposalExpiryDays = 14
				})
				a, ma := e.Member(admin, net, "member-a@example.org")
				b, mb := e.Member(admin, net, "member-b@example.org")
				c, mc := e.Member(admin, net, "member-c@example.org")
				actors := map[string]domain.Actor{"A": a, "B": b, "C": c, "ADMIN": admin}
				members := map[string]*domain.Member{"A": ma, "B": mb, "C": mc}

				for _, adm := range sc.AdminMembers {
					if adm == "ADMIN" {
						continue
					}
					if err := e.Svc.AssignRole(e.Ctx, admin, net.ID, members[adm].ID, domain.RoleAdmin); err != nil {
						t.Fatalf("assign admin to %s: %v", adm, err)
					}
				}

				txIDs := make(map[string]string, len(sc.Proposals))
				for _, p := range sc.Proposals {
					tx := tu.Must(e.Svc.ProposeTransaction(e.Ctx, actors[p.Proposer], net.ID, service.ProposeInput{
						CounterpartyID: members[p.Counterparty].ID,
						Direction:      parseDir(t, p.Direction),
						Amount:         mustParseI64(t, p.Amount),
						IdempotencyKey: e.Key(),
					}))
					txIDs[p.Name] = tx.ID
				}

				for _, susp := range sc.SuspendedMembers {
					if err := e.Svc.SuspendMember(e.Ctx, admin, net.ID, members[susp].ID, "suspended fixture"); err != nil {
						t.Fatalf("suspend %s: %v", susp, err)
					}
				}

				exited := make(map[string]bool)
				for i, step := range sc.Steps {
					if step.AdvanceMs > 0 {
						e.Clock.Advance(time.Duration(step.AdvanceMs) * time.Millisecond)
					}
					var beforeEvents int
					if err := e.Store.DB().QueryRow("SELECT COUNT(*) FROM transaction_status_events").Scan(&beforeEvents); err != nil {
						t.Fatal(err)
					}

					var tx *domain.Transaction
					var err error
					switch step.Op {
					case "tx.decline":
						tx, err = e.Svc.DeclineTransaction(e.Ctx, actors[step.Actor], net.ID, service.TxRef{
							TxID:           txIDs[step.Tx],
							IdempotencyKey: step.IdempotencyKey,
						})
					case "tx.cancel":
						tx, err = e.Svc.CancelTransaction(e.Ctx, actors[step.Actor], net.ID, service.CancelInput{
							TxID:           txIDs[step.Tx],
							Reason:         step.Reason,
							IdempotencyKey: step.IdempotencyKey,
						})
					default:
						t.Fatalf("step %d: unknown op %q", i, step.Op)
					}

					var got string
					if err != nil {
						got = string(domain.CodeOf(err))
					} else if exited[step.Tx] {
						got = "replayed"
					} else {
						exited[step.Tx] = true
						got = string(tx.Status)
					}
					if got != step.Expected {
						t.Fatalf("step %d (%s by %s on %s): got %q (%v), want %q",
							i, step.Op, step.Actor, step.Tx, got, err, step.Expected)
					}
					if got == "replayed" {
						var afterEvents int
						if err := e.Store.DB().QueryRow("SELECT COUNT(*) FROM transaction_status_events").Scan(&afterEvents); err != nil {
							t.Fatal(err)
						}
						if afterEvents != beforeEvents {
							t.Errorf("step %d: replay wrote extra status event (%d -> %d)", i, beforeEvents, afterEvents)
						}
					}
					if step.ExpectedTxStatus != "" {
						var st string
						if err := e.Store.DB().QueryRow("SELECT status FROM transactions WHERE id = ?", txIDs[step.Tx]).Scan(&st); err != nil {
							t.Fatal(err)
						}
						if st != step.ExpectedTxStatus {
							t.Errorf("step %d: tx %s status = %q, want %q", i, step.Tx, st, step.ExpectedTxStatus)
						}
					}
				}
			})
		}
	})

	// 5c. Reversal guards (DEC-052, DOM-037, DEC-040, A3-F02 break-glass, LED-5)
	t.Run("reversal_guards", func(t *testing.T) {
		for _, sc := range doc.ReversalGuards {
			t.Run(sc.ID, func(t *testing.T) {
				e := tu.NewEnv(t)
				admin := e.Person("admin@example.org")
				net, _ := e.Network(admin, "rev", func(p *domain.Policy) {
					p.DefaultCreditLimit = 500
				})
				payer, payerM := e.Member(admin, net, "payer@example.org")
				payee, payeeM := e.Member(admin, net, "payee@example.org")
				bgActor, _ := e.Member(admin, net, "bg-member@example.org")
				other, otherM := e.Member(admin, net, "other@example.org")

				// Give payer and payee lasting admin roles so DOM-037 party-admin checks apply.
				tu.Must(0, e.Svc.AssignRole(e.Ctx, admin, net.ID, payerM.ID, domain.RoleAdmin))
				tu.Must(0, e.Svc.AssignRole(e.Ctx, admin, net.ID, payeeM.ID, domain.RoleAdmin))

				// Grant break-glass temporary admin role to bgActor (no lasting admin role).
				sys := domain.SystemActor("op-one")
				sess := tu.Must(e.Svc.OpenBreakGlass(e.Ctx, sys, service.OpenBreakGlassInput{
					Network:        net.ID,
					Operator:       "op-one",
					SecondOperator: "op-two",
					Reason:         "incident read-only stabilisation",
					TTL:            time.Hour,
				}))
				tu.Must(e.Svc.GrantBreakGlassAdmin(e.Ctx, sys, service.GrantBreakGlassInput{
					Network:   net.ID,
					SessionID: sess.ID,
					Login:     "bg-member@example.org",
					Reason:    "temporary diagnostic access",
				}))

				actors := map[string]domain.Actor{
					"ADMIN":             admin,
					"PAYER_ADMIN":       payer,
					"PAYEE_ADMIN":       payee,
					"BREAK_GLASS_ADMIN": bgActor,
				}

				tradeAmt := mustParseI64(t, sc.TradeAmount)
				prop := tu.Must(e.Svc.ProposeTransaction(e.Ctx, payer, net.ID, service.ProposeInput{
					CounterpartyID: payeeM.ID,
					Direction:      service.ProposerPays,
					Amount:         tradeAmt,
					IdempotencyKey: e.Key(),
				}))
				origID := prop.ID
				if sc.InitialTradeState == "completed" || sc.InitialTradeState == "disputed" {
					tu.Must(e.Svc.AcceptTransaction(e.Ctx, payee, net.ID, service.TxRef{TxID: origID, IdempotencyKey: e.Key()}))
				}
				if sc.InitialTradeState == "disputed" {
					tu.Must(e.Svc.OpenDispute(e.Ctx, payer, net.ID, service.OpenDisputeInput{
						TxID:           origID,
						Category:       "other",
						Statement:      "disputed test trade",
						IdempotencyKey: e.Key(),
					}))
				}

				payeeLimit := mustParseI64(t, sc.PayeeCreditLimit)
				if err := e.Svc.SetCreditLimit(e.Ctx, admin, net.ID, service.SetLimitInput{
					MemberID: payeeM.ID,
					Limit:    &payeeLimit,
					Reason:   "fixture limit",
				}); err != nil {
					t.Fatalf("set payee credit limit: %v", err)
				}

				extraDebit := mustParseI64(t, sc.PayeeExtraDebit)
				if extraDebit > 0 {
					p2 := tu.Must(e.Svc.ProposeTransaction(e.Ctx, payee, net.ID, service.ProposeInput{
						CounterpartyID: otherM.ID,
						Direction:      service.ProposerPays,
						Amount:         extraDebit,
						IdempotencyKey: e.Key(),
					}))
					tu.Must(e.Svc.AcceptTransaction(e.Ctx, other, net.ID, service.TxRef{TxID: p2.ID, IdempotencyKey: e.Key()}))
				}

				lastRevID := ""
				for i, step := range sc.Steps {
					targetID := origID
					if step.Target == "last_reversal" {
						targetID = lastRevID
					}
					rev, err := e.Svc.ReverseTransaction(e.Ctx, actors[step.Actor], net.ID, service.ReverseInput{
						TxID:           targetID,
						Amount:         mustParseI64(t, step.Amount),
						Reason:         step.Reason,
						IdempotencyKey: e.Key(),
					})
					var got string
					if err != nil {
						got = string(domain.CodeOf(err))
					} else {
						got = string(rev.Status)
						lastRevID = rev.ID
					}
					if got != step.Expected {
						t.Fatalf("step %d: got %q (%v), want %q", i, got, err, step.Expected)
					}

					var origStatus string
					var revTotal int64
					if err := e.Store.DB().QueryRow(
						"SELECT status, COALESCE((SELECT SUM(amount) FROM transactions WHERE original_tx_id = ?), 0) FROM transactions WHERE id = ?",
						origID, origID,
					).Scan(&origStatus, &revTotal); err != nil {
						t.Fatal(err)
					}
					if step.ExpectedOriginalStatus != "" && origStatus != step.ExpectedOriginalStatus {
						t.Errorf("step %d: original status = %q, want %q", i, origStatus, step.ExpectedOriginalStatus)
					}
					if step.ExpectedReversedTotal != "" {
						wantTotal := mustParseI64(t, step.ExpectedReversedTotal)
						if revTotal != wantTotal {
							t.Errorf("step %d: reversed_total = %d, want %d", i, revTotal, wantTotal)
						}
					}
				}
			})
		}
	})

	// 5d. Snapshot witness tampering (CPS-002 §9.1(5) against live SQLite + integrity.CheckLedger)
	t.Run("snapshot_witness_tampering", func(t *testing.T) {
		for _, tc := range doc.SnapshotWitnessTampering {
			t.Run(tc.ID, func(t *testing.T) {
				postedAt := time.UnixMilli(tc.PostedAtMs).UTC()
				e := tu.NewEnvConfig(t, nil, func(cfg *service.Config) {
					cfg.Clock = fixedClock{t: postedAt}
				})
				admin := e.Person("admin@example.org")
				policyLimit := mustParseI64(t, tc.PolicyDefaultLimit)
				net, _ := e.Network(admin, "witness", func(p *domain.Policy) {
					p.DefaultCreditLimit = policyLimit
				})
				a, ma := e.Member(admin, net, "payer@example.org")
				b, mb := e.Member(admin, net, "payee@example.org")

				debitAmt := mustParseI64(t, tc.DebitAmount)
				if debitAmt > policyLimit {
					// Grant a temporarily valid override so the real trade posts cleanly
					// before we apply the offline witness tamper for expired_override_over_limit_debit.
					ovr := int64(200)
					until := postedAt.Add(time.Hour)
					tu.Must(0, e.Svc.SetCreditLimit(e.Ctx, admin, net.ID, service.SetLimitInput{
						MemberID: ma.ID, Limit: &ovr, ExpiresAt: &until, Reason: "pre-tamper setup",
					}))
				}

				prop := tu.Must(e.Svc.ProposeTransaction(e.Ctx, a, net.ID, service.ProposeInput{
					CounterpartyID: mb.ID,
					Direction:      service.ProposerPays,
					Amount:         debitAmt,
					IdempotencyKey: e.Key(),
				}))
				txRow := tu.Must(e.Svc.AcceptTransaction(e.Ctx, b, net.ID, service.TxRef{
					TxID:           prop.ID,
					IdempotencyKey: e.Key(),
				}))

				var debitEntryID, creditEntryID string
				if err := e.Store.DB().QueryRow(
					"SELECT id FROM entries WHERE tx_id = ? AND amount < 0", txRow.ID,
				).Scan(&debitEntryID); err != nil {
					t.Fatalf("locate debit entry: %v", err)
				}
				if err := e.Store.DB().QueryRow(
					"SELECT id FROM entries WHERE tx_id = ? AND amount > 0", txRow.ID,
				).Scan(&creditEntryID); err != nil {
					t.Fatalf("locate credit entry: %v", err)
				}

				if tc.TamperKind != "none" {
					db := e.Store.DB()
					for _, stmt := range []string{
						"DROP TRIGGER posting_credit_checks_new_witness",
						"DROP TRIGGER posting_credit_checks_entry",
						"DROP TRIGGER posting_credit_checks_no_update",
						"DROP TRIGGER posting_credit_checks_no_delete",
					} {
						if _, err := db.Exec(stmt); err != nil {
							t.Fatalf("%s: %v", stmt, err)
						}
					}

					switch tc.TamperKind {
					case "delete_debit_witness":
						if _, err := db.Exec("DELETE FROM posting_credit_checks WHERE entry_id = ?", debitEntryID); err != nil {
							t.Fatal(err)
						}
					case "attach_witness_to_credit":
						w := tc.Witness
						if _, err := db.Exec(
							`INSERT INTO posting_credit_checks(entry_id,network_id,legacy_unverified,checked_at,policy_version,balance_before,is_system,limit_override,limit_override_until,effective_limit)
							 VALUES(?,?,0,?,?,?,?,NULL,NULL,?)`,
							creditEntryID, net.ID, w.CheckedAtMs, w.PolicyVersion, mustParseI64(t, w.BalanceBefore), 0, mustParseI64(t, w.EffectiveLimit),
						); err != nil {
							t.Fatal(err)
						}
					default:
						w := tc.Witness
						var ovr any
						if w.LimitOverride != nil {
							ovr = mustParseI64(t, *w.LimitOverride)
						}
						var until any
						if w.LimitOverrideUntilMs != nil {
							until = *w.LimitOverrideUntilMs
						}
						isSys := 0
						if w.IsSystem {
							isSys = 1
						}
						if tc.TamperKind == "tamper_missing_policy_version" {
							if _, err := db.Exec("PRAGMA foreign_keys = OFF"); err != nil {
								t.Fatal(err)
							}
							defer func() { _, _ = db.Exec("PRAGMA foreign_keys = ON") }()
						}
						if _, err := db.Exec(
							`UPDATE posting_credit_checks
							 SET checked_at = ?, policy_version = ?, balance_before = ?, is_system = ?,
							     limit_override = ?, limit_override_until = ?, effective_limit = ?
							 WHERE entry_id = ?`,
							w.CheckedAtMs, w.PolicyVersion, mustParseI64(t, w.BalanceBefore), isSys,
							ovr, until, mustParseI64(t, w.EffectiveLimit), debitEntryID,
						); err != nil {
							t.Fatalf("tamper update (%s): %v", tc.TamperKind, err)
						}
					}
				}

				var report *integrity.Report
				if err := e.Store.View(e.Ctx, func(tx repository.Tx) error {
					var err error
					report, err = integrity.CheckLedger(tx, net.ID, integrity.Options{})
					return err
				}); err != nil {
					t.Fatalf("CheckLedger error: %v", err)
				}

				gotOK := len(report.Findings) == 0
				if gotOK != tc.ExpectedOK {
					t.Fatalf("CheckLedger OK = %t, want %t (findings=%v)", gotOK, tc.ExpectedOK, report.Findings)
				}
				if tc.ExpectedGoFindingSubstring != "" {
					joined := strings.Join(report.Findings, "\n")
					if !strings.Contains(joined, tc.ExpectedGoFindingSubstring) {
						t.Errorf("findings %v do not contain %q", report.Findings, tc.ExpectedGoFindingSubstring)
					}
				}
				if report.HistoricalLimits == nil {
					t.Fatal("HistoricalLimits is nil")
				}
				cov := report.HistoricalLimits
				if cov.Status != tc.ExpectedCoverage.Status ||
					cov.CheckedDebits != tc.ExpectedCoverage.CheckedDebits ||
					cov.UnverifiableDebits != tc.ExpectedCoverage.UnverifiableDebits {
					t.Errorf("coverage = %+v, want %+v", cov, tc.ExpectedCoverage)
				}
			})
		}
	})
}
