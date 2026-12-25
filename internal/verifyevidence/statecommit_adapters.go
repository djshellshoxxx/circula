package verifyevidence

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"sort"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/statecommit"
)

func toStatecommitPayload(p CheckpointPayload) statecommit.CheckpointPayload {
	return statecommit.CheckpointPayload{
		NetworkID:   p.NetworkID,
		AuditSeq:    p.AuditSeq,
		AuditHash:   p.AuditHash,
		LedgerSeq:   p.LedgerSeq,
		BackupSeq:   p.BackupSeq,
		CreatedAtMs: p.CreatedAtMs,
	}
}

type singleKeyCheckpointAdapter struct {
	signerID string
	verifier *statecommit.Ed25519CheckpointVerifier
}

// NewSingleKeyCheckpointVerifier builds a strict RFC 8032 Ed25519
// CheckpointSignatureVerifier backed by internal/statecommit for a single
// trusted witness key.
func NewSingleKeyCheckpointVerifier(signerID string, pubHex string) (CheckpointSignatureVerifier, error) {
	if !statecommit.IsLowerHex64(pubHex) {
		return nil, fmt.Errorf("%w: public key must be 64 lowercase hex characters", statecommit.ErrInvalidPublicKey)
	}
	pub, err := statecommit.ParseEd25519PublicKeyHex(pubHex)
	if err != nil {
		return nil, err
	}
	v, err := statecommit.NewEd25519CheckpointVerifierWithID(pub, signerID)
	if err != nil {
		return nil, err
	}
	return &singleKeyCheckpointAdapter{
		signerID: signerID,
		verifier: v,
	}, nil
}

func (a *singleKeyCheckpointAdapter) VerifyCheckpoint(obs CheckpointObservation) (CheckpointSignatureResult, error) {
	if obs.SignatureHex != "" && len(obs.Attestations) > 0 {
		return CheckpointSignatureResult{Verified: false, Detail: "ambiguous checkpoint carries both signature_hex and attestations"},
			errors.New("verifyevidence: ambiguous checkpoint envelope")
	}
	var sc statecommit.SignedCheckpoint
	switch {
	case obs.SignatureHex != "":
		if _, err := statecommit.DecodeStrictLowerHex(obs.SignatureHex, ed25519.SignatureSize); err != nil {
			return CheckpointSignatureResult{Verified: false, Detail: err.Error()}, statecommit.ErrInvalidSignatureEncoding
		}
		sc = statecommit.SignedCheckpoint{
			Payload:      toStatecommitPayload(obs.Payload),
			SignerID:     obs.SignerID,
			SignatureHex: obs.SignatureHex,
		}
	case len(obs.Attestations) == 1:
		att := obs.Attestations[0]
		if _, err := statecommit.DecodeStrictLowerHex(att.SignatureHex, ed25519.SignatureSize); err != nil {
			return CheckpointSignatureResult{Verified: false, Detail: err.Error()}, statecommit.ErrInvalidSignatureEncoding
		}
		sc = statecommit.SignedCheckpoint{
			Payload:      toStatecommitPayload(obs.Payload),
			SignerID:     att.SignerID,
			SignatureHex: att.SignatureHex,
		}
	default:
		return CheckpointSignatureResult{Verified: false, Detail: "missing checkpoint signature"}, statecommit.ErrInvalidSignature
	}
	if err := a.verifier.VerifyCheckpoint(sc); err != nil {
		return CheckpointSignatureResult{Verified: false, Detail: err.Error()}, err
	}
	return CheckpointSignatureResult{
		Verified:        true,
		Quorum:          false,
		VerifiedSigners: 1,
		Threshold:       1,
		Detail:          "verified single Ed25519 checkpoint signer " + a.signerID,
	}, nil
}

type quorumCheckpointAdapter struct {
	quorum    *statecommit.Ed25519QuorumVerifier
	threshold int
}

// NewQuorumCheckpointVerifier builds a fail-closed M-of-N Ed25519 quorum
// CheckpointSignatureVerifier backed by internal/statecommit. Thresholds >= 2
// report Quorum=true (GuaranteeQuorumAttested); threshold == 1 reports
// Quorum=false (GuaranteeExternallyCheckpointed).
func NewQuorumCheckpointVerifier(threshold int, signers map[string]string) (CheckpointSignatureVerifier, error) {
	ids := make([]string, 0, len(signers))
	for id := range signers {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	qSigners := make([]statecommit.QuorumSigner, 0, len(ids))
	for _, id := range ids {
		pubHex := signers[id]
		if !statecommit.IsLowerHex64(pubHex) {
			return nil, fmt.Errorf("%w: signer %q public key must be 64 lowercase hex characters", statecommit.ErrInvalidPublicKey, id)
		}
		pub, err := statecommit.ParseEd25519PublicKeyHex(pubHex)
		if err != nil {
			return nil, fmt.Errorf("signer %q: %w", id, err)
		}
		qSigners = append(qSigners, statecommit.QuorumSigner{
			SignerID:  id,
			PublicKey: pub,
		})
	}
	q, err := statecommit.NewEd25519QuorumVerifier(qSigners, threshold)
	if err != nil {
		return nil, err
	}
	return &quorumCheckpointAdapter{
		quorum:    q,
		threshold: threshold,
	}, nil
}

func (a *quorumCheckpointAdapter) VerifyCheckpoint(obs CheckpointObservation) (CheckpointSignatureResult, error) {
	if obs.SignatureHex != "" && len(obs.Attestations) > 0 {
		return CheckpointSignatureResult{Verified: false, Detail: "ambiguous checkpoint carries both signature_hex and attestations"},
			errors.New("verifyevidence: ambiguous checkpoint envelope")
	}
	qc := statecommit.QuorumCheckpoint{
		Payload: toStatecommitPayload(obs.Payload),
	}
	switch {
	case len(obs.Attestations) > 0:
		qc.Attestations = make([]statecommit.CheckpointAttestation, len(obs.Attestations))
		for i, att := range obs.Attestations {
			if _, err := statecommit.DecodeStrictLowerHex(att.SignatureHex, ed25519.SignatureSize); err != nil {
				return CheckpointSignatureResult{Verified: false, Detail: err.Error()}, statecommit.ErrInvalidSignatureEncoding
			}
			qc.Attestations[i] = statecommit.CheckpointAttestation{
				SignerID:     att.SignerID,
				SignatureHex: att.SignatureHex,
			}
		}
	case obs.SignatureHex != "":
		if _, err := statecommit.DecodeStrictLowerHex(obs.SignatureHex, ed25519.SignatureSize); err != nil {
			return CheckpointSignatureResult{Verified: false, Detail: err.Error()}, statecommit.ErrInvalidSignatureEncoding
		}
		qc.Attestations = []statecommit.CheckpointAttestation{{
			SignerID:     obs.SignerID,
			SignatureHex: obs.SignatureHex,
		}}
	default:
		return CheckpointSignatureResult{Verified: false, Detail: "missing checkpoint attestations"}, statecommit.ErrInsufficientQuorum
	}

	qv, err := a.quorum.Verify(qc)
	if err != nil {
		return CheckpointSignatureResult{Verified: false, Detail: err.Error()}, err
	}
	return CheckpointSignatureResult{
		Verified:        true,
		Quorum:          qv.Threshold >= 2,
		VerifiedSigners: len(qv.VerifiedSigners),
		Threshold:       qv.Threshold,
		Detail:          fmt.Sprintf("verified %d/%d quorum checkpoint attestations", len(qv.VerifiedSigners), qv.TotalTrusted),
	}, nil
}

type statecommitInclusionAdapter struct{}

// NewStatecommitInclusionVerifier returns an InclusionProofVerifier backed by
// internal/statecommit's RFC 6962 Merkle verification primitives.
func NewStatecommitInclusionVerifier() InclusionProofVerifier {
	return statecommitInclusionAdapter{}
}

func (statecommitInclusionAdapter) VerifyInclusion(bundle SelectiveInclusionBundle) error {
	return verifyRFC6962Inclusion(bundle)
}

func classifyStateCheckpointError(err error) FailureCode {
	switch {
	case errors.Is(err, statecommit.ErrInvalidPublicKey),
		errors.Is(err, statecommit.ErrInvalidSignature),
		errors.Is(err, statecommit.ErrInvalidSignatureEncoding),
		errors.Is(err, statecommit.ErrSignerIDMismatch),
		errors.Is(err, statecommit.ErrUnknownSigner),
		errors.Is(err, statecommit.ErrDuplicateSigner),
		errors.Is(err, statecommit.ErrInsufficientQuorum),
		errors.Is(err, statecommit.ErrInvalidThreshold),
		errors.Is(err, statecommit.ErrInvalidPreviousSignature),
		errors.Is(err, statecommit.ErrInvalidCandidateSignature),
		errors.Is(err, statecommit.ErrInvalidPreviousQuorum),
		errors.Is(err, statecommit.ErrInvalidCandidateQuorum):
		return ErrCheckpointSignatureInvalid
	case errors.Is(err, statecommit.ErrAuditSeqRollback),
		errors.Is(err, statecommit.ErrLedgerSeqRollback),
		errors.Is(err, statecommit.ErrBackupSeqRollback),
		errors.Is(err, statecommit.ErrEntryCountRollback):
		return ErrRollbackDetected
	case errors.Is(err, statecommit.ErrAuditHashEquivocation),
		errors.Is(err, statecommit.ErrCommitmentEquivocation):
		return ErrEquivocationDetected
	default:
		return ErrStateCommitmentInvalid
	}
}

// VerifySignedStateCheckpoints verifies one or more single-signer
// statecommit.SignedStateCheckpoints, enforces monotonic non-equivocating
// progression across consecutive checkpoints, and optionally verifies a
// LedgerSnapshotInput against the final checkpoint.
func VerifySignedStateCheckpoints(
	checkpoints []statecommit.SignedStateCheckpoint,
	verifier statecommit.StateCheckpointVerifier,
	snapshot *statecommit.LedgerSnapshotInput,
) *VerificationResult {
	res := newResult()
	res.addCheck("state_checkpoint.signatures_and_invariants")
	res.addTrustAssumption("state checkpoint signatures were verified via internal/statecommit strict RFC 8032 Ed25519 verification; security assumes witness keys are independent of the database operator")
	res.addResidualRisk("single-witness state checkpoints trust that the witness key was not compromised alongside the operator; use an M-of-N quorum for stronger trust minimization")

	if len(checkpoints) == 0 {
		res.addFailure(ErrInputInvalid, "state_checkpoint", "critical", "state_checkpoint", "state_checkpoint", "", "CPS-013§6",
			"at least one signed state checkpoint is required")
		return res.finalize(GuaranteeFailed)
	}
	if verifier == nil {
		res.addFailure(ErrCheckpointSignatureInvalid, "state_checkpoint", "critical", "state_checkpoint", "state_checkpoint", "", "CPS-013§6.3",
			"state checkpoint verifier is required")
		return res.finalize(GuaranteeFailed)
	}

	for i, cp := range checkpoints {
		scope := scopeLabel(cp.Payload.Context.NetworkID)
		id := fmt.Sprintf("%s#%d", cp.SignerID, i)
		if _, err := statecommit.DecodeStrictLowerHex(cp.SignatureHex, ed25519.SignatureSize); err != nil {
			res.addFailure(ErrCheckpointSignatureInvalid, "state_checkpoint", "critical", scope, "state_checkpoint", id, "CPS-013§6.3",
				fmt.Sprintf("state checkpoint %s signature_hex is not canonical 128 lowercase hex", id))
			continue
		}
		if err := verifier.VerifyStateCheckpoint(cp); err != nil {
			res.addFailure(classifyStateCheckpointError(err), "state_checkpoint", "critical", scope, "state_checkpoint", id, "CPS-013§6.3", err.Error())
		}
		if err := statecommit.ValidateStateCheckpointInvariants(cp.Payload); err != nil {
			res.addFailure(classifyStateCheckpointError(err), "state_checkpoint", "critical", scope, "state_checkpoint", id, "CPS-013§6.4", err.Error())
		}
	}

	if len(checkpoints) > 1 {
		res.addCheck("state_checkpoint.monotonic_progression")
		for i := 1; i < len(checkpoints); i++ {
			scope := scopeLabel(checkpoints[i].Payload.Context.NetworkID)
			id := fmt.Sprintf("progression#%d->%d", i-1, i)
			if err := statecommit.VerifyStateCheckpointProgression(checkpoints[i-1], checkpoints[i], verifier); err != nil {
				res.addFailure(classifyStateCheckpointError(err), "state_checkpoint", "critical", scope, "state_checkpoint", id, "CPS-013§6.4", err.Error())
			}
		}
	}

	if snapshot != nil {
		res.addCheck("state_checkpoint.snapshot_commitment_binding")
		last := checkpoints[len(checkpoints)-1]
		scope := scopeLabel(last.Payload.Context.NetworkID)
		if err := statecommit.VerifySnapshotAgainstStateCheckpoint(*snapshot, last, verifier); err != nil {
			res.addFailure(classifyStateCheckpointError(err), "state_checkpoint", "critical", scope, "state_commitment", last.Payload.CommitmentHash, "CPS-013", err.Error())
		}
	}

	res.Stats["state_checkpoints"] = int64(len(checkpoints))
	return res.finalize(GuaranteeExternallyCheckpointed)
}

// VerifyQuorumStateCheckpoints verifies one or more M-of-N
// statecommit.QuorumStateCheckpoints, enforces monotonic non-equivocating
// progression across consecutive checkpoints, and optionally verifies a
// LedgerSnapshotInput against the final quorum checkpoint.
func VerifyQuorumStateCheckpoints(
	checkpoints []statecommit.QuorumStateCheckpoint,
	quorum *statecommit.Ed25519QuorumVerifier,
	threshold int,
	snapshot *statecommit.LedgerSnapshotInput,
) *VerificationResult {
	res := newResult()
	res.addCheck("state_checkpoint.quorum_signatures_and_invariants")

	okLevel := GuaranteeExternallyCheckpointed
	if threshold >= 2 {
		okLevel = GuaranteeQuorumAttested
		res.addTrustAssumption("quorum state checkpoint attestations were verified via internal/statecommit M-of-N strict Ed25519 verification; security assumes fewer than M witnesses collude with the operator")
	} else {
		res.addTrustAssumption("state checkpoint attestations were verified via internal/statecommit strict Ed25519 verification; security assumes witness keys are independent of the operator")
		res.addResidualRisk("threshold-1 checkpointing trusts a single witness key; configure threshold >= 2 for M-of-N quorum trust minimization")
	}

	if len(checkpoints) == 0 {
		res.addFailure(ErrInputInvalid, "state_checkpoint", "critical", "state_checkpoint", "state_checkpoint", "", "CPS-013§6",
			"at least one quorum state checkpoint is required")
		return res.finalize(GuaranteeFailed)
	}
	if quorum == nil {
		res.addFailure(ErrCheckpointSignatureInvalid, "state_checkpoint", "critical", "state_checkpoint", "state_checkpoint", "", "CPS-013§6.3",
			"quorum verifier is required")
		return res.finalize(GuaranteeFailed)
	}

	for i, cp := range checkpoints {
		scope := scopeLabel(cp.Payload.Context.NetworkID)
		id := fmt.Sprintf("quorum#%d", i)
		sigFormatBad := false
		for _, att := range cp.Attestations {
			if _, err := statecommit.DecodeStrictLowerHex(att.SignatureHex, ed25519.SignatureSize); err != nil {
				res.addFailure(ErrCheckpointSignatureInvalid, "state_checkpoint", "critical", scope, "state_checkpoint", id, "CPS-013§6.3",
					fmt.Sprintf("attestation for signer %q signature_hex is not canonical 128 lowercase hex", att.SignerID))
				sigFormatBad = true
			}
		}
		if !sigFormatBad {
			if _, err := quorum.VerifyStateCheckpoint(cp); err != nil {
				res.addFailure(classifyStateCheckpointError(err), "state_checkpoint", "critical", scope, "state_checkpoint", id, "CPS-013§6.3", err.Error())
			}
		}
		if err := statecommit.ValidateStateCheckpointInvariants(cp.Payload); err != nil {
			res.addFailure(classifyStateCheckpointError(err), "state_checkpoint", "critical", scope, "state_checkpoint", id, "CPS-013§6.4", err.Error())
		}
	}

	if len(checkpoints) > 1 {
		res.addCheck("state_checkpoint.monotonic_progression")
		for i := 1; i < len(checkpoints); i++ {
			scope := scopeLabel(checkpoints[i].Payload.Context.NetworkID)
			id := fmt.Sprintf("progression#%d->%d", i-1, i)
			if err := statecommit.VerifyQuorumStateCheckpointProgression(checkpoints[i-1], checkpoints[i], quorum); err != nil {
				res.addFailure(classifyStateCheckpointError(err), "state_checkpoint", "critical", scope, "state_checkpoint", id, "CPS-013§6.4", err.Error())
			}
		}
	}

	if snapshot != nil {
		res.addCheck("state_checkpoint.snapshot_commitment_binding")
		last := checkpoints[len(checkpoints)-1]
		scope := scopeLabel(last.Payload.Context.NetworkID)
		if _, err := statecommit.VerifySnapshotAgainstQuorumStateCheckpoint(*snapshot, last, quorum); err != nil {
			res.addFailure(classifyStateCheckpointError(err), "state_checkpoint", "critical", scope, "state_commitment", last.Payload.CommitmentHash, "CPS-013", err.Error())
		}
	}

	res.Stats["state_checkpoints"] = int64(len(checkpoints))
	return res.finalize(okLevel)
}

// VerifyDisclosureBundle verifies a circula.disclosure.v1 DisclosureBundle via
// internal/disclosure.VerifyBundle and returns a schema-valid
// circula.verification.result.v1 VerificationResult.
func VerifyDisclosureBundle(bundle *disclosure.DisclosureBundle, opts disclosure.VerifyBundleOptions) *VerificationResult {
	res := newResult()
	res.addCheck("disclosure.bundle_policy_commitments_merkle_and_signature")
	res.addTrustAssumption("selective disclosure bundle was verified via strict RFC 8032 Ed25519 against the caller-supplied issuer public key; security assumes the issuer key is trusted and uncompromised")
	res.addResidualRisk("single-issuer disclosure authentication does not independently guarantee global history non-equivocation unless public_context.state_root and audit_hash are cross-checked against externally witnessed checkpoints")

	scope := "disclosure"
	entityID := ""
	if bundle != nil {
		if bundle.NetworkCommitmentID != "" {
			scope = bundle.NetworkCommitmentID
		}
		entityID = bundle.IssuerID
		res.Stats["disclosed_fields"] = int64(len(bundle.DisclosedFields))
	}

	if err := disclosure.VerifyBundle(bundle, opts); err != nil {
		res.addFailure(ErrDisclosureInvalid, "disclosure", "critical", scope, "disclosure_bundle", entityID, "CPS-014", err.Error())
		return res.finalize(GuaranteeFailed)
	}

	return res.finalize(GuaranteeExternallyCheckpointed)
}
