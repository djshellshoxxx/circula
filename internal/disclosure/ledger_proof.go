package disclosure

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/djshellshoxxx/circula/internal/statecommit"
)

// PublicConservationSchemaV1 identifies the schema version of zero-PII
// PublicConservationBundle artifacts.
const PublicConservationSchemaV1 = "circula.conservation.public.v1"

var (
	// ErrDisclosureDenied indicates AuthorizeDisclosure rejected the disclosure request.
	ErrDisclosureDenied = errors.New("disclosure: authorization denied")

	// ErrInvalidCheckpointBinding indicates a missing, ambiguous, mismatched, or
	// invalid checkpoint bound to a selective ledger proof or conservation bundle.
	ErrInvalidCheckpointBinding = errors.New("disclosure: invalid checkpoint binding")

	// ErrEntryNotFound indicates the requested ledger entry_id was not found in the snapshot.
	ErrEntryNotFound = errors.New("disclosure: target ledger entry not found")

	// ErrAccountNotFound indicates the requested account_id was not found in the snapshot.
	ErrAccountNotFound = errors.New("disclosure: target account not found")

	// ErrConservationNotZero indicates a PublicConservationBundle reported non-zero
	// net balance or net entry sums or an unverified conservation flag.
	ErrConservationNotZero = errors.New("disclosure: conservation net sum must be zero")

	// ErrDuplicateFieldSalt indicates a custom salt generator reused a salt across fields.
	ErrDuplicateFieldSalt = errors.New("disclosure: field salts must be unique across fields")
)

// SelectiveEntryRequest configures BuildSelectiveEntryDisclosure.
// Callers must supply server-resolved DisclosureAuthzRequest facts (TA-2) and
// an external checkpoint (either Checkpoint or QuorumCheckpoint, not both).
type SelectiveEntryRequest struct {
	Snapshot               statecommit.LedgerSnapshotInput
	EntryID                string
	Checkpoint             *statecommit.SignedStateCheckpoint
	QuorumCheckpoint       *statecommit.QuorumStateCheckpoint
	Signer                 *BundleSigner
	Authz                  DisclosureAuthzRequest
	Audience               string
	PseudonymScopeMaterial []byte
	NetworkScopeSalt       []byte
	DiscloseFields         []string

	// Optional entry metadata committed into the record's FieldTree.
	// Note is committed only behind FieldsRoot and can never be disclosed.
	Status   string
	UnitCode string
	Note     string

	// Optional deterministic salt generator for testing. When nil, GenerateSalt
	// (crypto/rand) is used.
	SaltFunc func(fieldName string) ([]byte, error)
}

// SelectiveEntryProof binds a selective single_trade_proof DisclosureBundle to
// an RFC 6962 inclusion proof inside StateCommitment.EntriesRoot and an
// externally signed state checkpoint, without exposing any other account,
// balance, or transaction.
type SelectiveEntryProof struct {
	Bundle               DisclosureBundle                   `json:"bundle"`
	EntryInclusionProof  *statecommit.InclusionProof        `json:"entry_inclusion_proof"`
	CommittedEntriesRoot string                             `json:"committed_entries_root"`
	Checkpoint           *statecommit.SignedStateCheckpoint `json:"checkpoint,omitempty"`
	QuorumCheckpoint     *statecommit.QuorumStateCheckpoint `json:"quorum_checkpoint,omitempty"`
}

// SelectiveBalanceRequest configures BuildSelectiveBalanceDisclosure.
type SelectiveBalanceRequest struct {
	Snapshot               statecommit.LedgerSnapshotInput
	AccountID              string
	EffectiveLimit         *int64
	AsOfMs                 int64
	Checkpoint             *statecommit.SignedStateCheckpoint
	QuorumCheckpoint       *statecommit.QuorumStateCheckpoint
	Signer                 *BundleSigner
	Authz                  DisclosureAuthzRequest
	Audience               string
	PseudonymScopeMaterial []byte
	NetworkScopeSalt       []byte
	DiscloseFields         []string

	// Optional deterministic salt generator for testing. When nil, GenerateSalt
	// (crypto/rand) is used.
	SaltFunc func(fieldName string) ([]byte, error)
}

// SelectiveBalanceProof binds a selective balance_attestation DisclosureBundle
// to an RFC 6962 inclusion proof inside StateCommitment.AccountsRoot and an
// externally signed state checkpoint, hiding every other account and the
// member's raw UUIDv7.
type SelectiveBalanceProof struct {
	Bundle                DisclosureBundle                   `json:"bundle"`
	AccountInclusionProof *statecommit.InclusionProof        `json:"account_inclusion_proof"`
	CommittedAccountsRoot string                             `json:"committed_accounts_root"`
	Checkpoint            *statecommit.SignedStateCheckpoint `json:"checkpoint,omitempty"`
	QuorumCheckpoint      *statecommit.QuorumStateCheckpoint `json:"quorum_checkpoint,omitempty"`
}

// VerifySelectiveProofOptions configures VerifySelectiveEntryDisclosure and
// VerifySelectiveBalanceDisclosure.
type VerifySelectiveProofOptions struct {
	BundleOpts            VerifyBundleOptions
	CheckpointVerifier    statecommit.StateCheckpointVerifier
	QuorumVerifier        *statecommit.Ed25519QuorumVerifier
	ExpectedDomainContext *statecommit.DomainContext
}

// PublicConservationBundle is a zero-PII public verification package allowing
// an independent third party to verify network zero-sum conservation and M-of-N
// witness quorum authenticity with zero access to private member or transaction
// data.
type PublicConservationBundle struct {
	SchemaVersion    string                            `json:"schema_version"`
	PublicContext    PublicVerificationContext         `json:"public_context"`
	AccountsRoot     string                            `json:"accounts_root"`
	EntriesRoot      string                            `json:"entries_root"`
	AuditRoot        string                            `json:"audit_root"`
	AccountCount     int64                             `json:"account_count"`
	EntryCount       int64                             `json:"entry_count"`
	NetBalanceSum    int64                             `json:"net_balance_sum"`
	NetEntrySum      int64                             `json:"net_entry_sum"`
	QuorumCheckpoint statecommit.QuorumStateCheckpoint `json:"quorum_checkpoint"`
}

// BuildSelectiveEntryDisclosure builds a SelectiveEntryProof for a single
// target entry inside req.Snapshot, bound to an external state checkpoint.
//
// It enforces AuthorizeDisclosure fail-closed, validates snapshot conservation
// and checkpoint equality via internal/statecommit, derives pairwise
// audience-scoped pseudonyms, commits full entry fields under per-field
// 32-byte salts, and discloses ONLY the requested allowlisted subset.
func BuildSelectiveEntryDisclosure(req SelectiveEntryRequest) (*SelectiveEntryProof, error) {
	if req.Signer == nil {
		return nil, fmt.Errorf("%w: nil signer", ErrInvalidBundle)
	}
	if req.EntryID == "" || hasControlChars(req.EntryID) {
		return nil, fmt.Errorf("%w: invalid entry_id", ErrEntryNotFound)
	}
	cpPayload, err := extractExclusiveCheckpointPayload(req.Checkpoint, req.QuorumCheckpoint)
	if err != nil {
		return nil, err
	}
	if err := validateSelectiveAuthz(req.Authz, PurposeSingleTradeProof, req.Snapshot.Context.NetworkID, req.Audience, req.DiscloseFields); err != nil {
		return nil, err
	}

	netCommit, err := BlindedScopeID(req.Snapshot.Context.NetworkID, req.NetworkScopeSalt)
	if err != nil {
		return nil, err
	}

	commitment, err := statecommit.BuildStateCommitment(req.Snapshot)
	if err != nil {
		return nil, err
	}
	if err := statecommit.ValidateStateCheckpointInvariants(cpPayload); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
	}
	if err := statecommit.VerifyStateCommitment(req.Snapshot, cpPayload.StateCommitment()); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
	}

	// Replicate statecommit's canonical entry ordering: (LedgerSeq, TxID, EntryID).
	sortedEntries := slices.Clone(req.Snapshot.Entries)
	slices.SortFunc(sortedEntries, func(a, b statecommit.EntryRecord) int {
		if c := cmp.Compare(a.LedgerSeq, b.LedgerSeq); c != 0 {
			return c
		}
		if c := cmp.Compare(a.TxID, b.TxID); c != 0 {
			return c
		}
		return cmp.Compare(a.EntryID, b.EntryID)
	})

	entryLeaves := make([][sha256.Size]byte, len(sortedEntries))
	targetIdx := -1
	for i, e := range sortedEntries {
		entryLeaves[i] = statecommit.HashEntryLeaf(e)
		if e.EntryID == req.EntryID {
			targetIdx = i
		}
	}
	if targetIdx < 0 {
		return nil, fmt.Errorf("%w: %q", ErrEntryNotFound, req.EntryID)
	}

	targetEntry := sortedEntries[targetIdx]
	var counterpartyEntry *statecommit.EntryRecord
	for i := range sortedEntries {
		if i != targetIdx && sortedEntries[i].TxID == targetEntry.TxID {
			counterpartyEntry = &sortedEntries[i]
			break
		}
	}
	if counterpartyEntry == nil {
		return nil, fmt.Errorf("%w: counterparty entry missing for tx %q", ErrEntryNotFound, targetEntry.TxID)
	}

	entryProof, err := statecommit.ComputeInclusionProof(entryLeaves, targetIdx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInclusionProof, err)
	}

	pseudonym, err := DeriveScopedPseudonym(
		req.PseudonymScopeMaterial,
		req.Snapshot.Context.NetworkID,
		req.Audience,
		targetEntry.AccountID,
	)
	if err != nil {
		return nil, err
	}
	counterpartyPseudonym, err := DeriveScopedPseudonym(
		req.PseudonymScopeMaterial,
		req.Snapshot.Context.NetworkID,
		req.Audience,
		counterpartyEntry.AccountID,
	)
	if err != nil {
		return nil, err
	}

	status := req.Status
	if status == "" {
		status = "completed"
	}

	// Build committed fields: allowlisted trade fields plus hidden fields
	// committed behind FieldsRoot (counterparty_id, entry_leaf_hash, optional note).
	fieldValues := []struct {
		name  string
		value string
	}{
		{name: "amount", value: strconv.FormatInt(targetEntry.Amount, 10)},
		{name: "completed_at_ms", value: strconv.FormatInt(targetEntry.PostedAtMs, 10)},
		{name: "counterparty_id", value: counterpartyEntry.AccountID},
		{name: "counterparty_pseudonym", value: counterpartyPseudonym},
		{name: "entry_leaf_hash", value: hex.EncodeToString(entryProof.LeafHash[:])},
		{name: "ledger_seq", value: strconv.FormatInt(targetEntry.LedgerSeq, 10)},
		{name: "pseudonym", value: pseudonym},
		{name: "status", value: status},
		{name: "trade_ref", value: targetEntry.TxID},
	}
	if req.UnitCode != "" {
		fieldValues = append(fieldValues, struct {
			name  string
			value string
		}{name: "unit_code", value: req.UnitCode})
	}
	if req.Note != "" {
		fieldValues = append(fieldValues, struct {
			name  string
			value string
		}{name: "note", value: req.Note})
	}

	inputs, err := buildUniqueSaltedInputs(fieldValues, req.SaltFunc)
	if err != nil {
		return nil, err
	}
	tree, err := BuildFieldTree(inputs)
	if err != nil {
		return nil, err
	}
	disclosed, err := tree.SelectDisclosedFields(PurposeSingleTradeProof, req.DiscloseFields)
	if err != nil {
		return nil, err
	}

	unsigned := &DisclosureBundle{
		SchemaVersion:       ProtocolVersionV1,
		ProtocolVersion:     ProtocolVersionV1,
		NetworkCommitmentID: netCommit,
		Purpose:             PurposeSingleTradeProof,
		Audience:            req.Audience,
		IssuedAtMs:          req.Authz.IssuedAtMs,
		ExpiresAtMs:         req.Authz.ExpiresAtMs,
		Nonce:               req.Authz.Nonce,
		PublicContext: PublicVerificationContext{
			ProtocolVersion:      ProtocolVersionV1,
			NetworkCommitmentID:  netCommit,
			LedgerSeq:            commitment.LedgerSeq,
			AuditSeq:             commitment.AuditSeq,
			AuditHash:            commitment.AuditHash,
			StateRoot:            commitment.CommitmentHash,
			ConservationVerified: true,
		},
		FieldsRoot:      tree.Root(),
		DisclosedFields: disclosed,
	}

	signed, err := req.Signer.SignBundle(unsigned)
	if err != nil {
		return nil, err
	}

	return &SelectiveEntryProof{
		Bundle:               *signed,
		EntryInclusionProof:  cloneStatecommitInclusionProof(entryProof),
		CommittedEntriesRoot: commitment.EntriesRoot,
		Checkpoint:           cloneSignedStateCheckpoint(req.Checkpoint),
		QuorumCheckpoint:     cloneQuorumStateCheckpoint(req.QuorumCheckpoint),
	}, nil
}

// VerifySelectiveEntryDisclosure verifies proof fail-closed in strict order:
//  1. External QuorumStateCheckpoint or SignedStateCheckpoint signature FIRST via statecommit.
//  2. DisclosureBundle strict Ed25519 signature, audience, expiry, allowlist/denylist,
//     salted commitments, and field Merkle proofs via VerifyBundle.
//  3. Constant-time binding between Bundle.PublicContext, CommittedEntriesRoot,
//     and checkpoint commitment, plus RFC 6962 EntryInclusionProof verification
//     pinned against checkpoint EntryCount and EntriesRoot.
func VerifySelectiveEntryDisclosure(proof *SelectiveEntryProof, opts VerifySelectiveProofOptions) error {
	if proof == nil {
		return fmt.Errorf("%w: nil selective entry proof", ErrInvalidBundle)
	}
	if proof.EntryInclusionProof == nil {
		return fmt.Errorf("%w: nil entry inclusion proof", ErrInvalidInclusionProof)
	}

	// 1. Verify external checkpoint signature FIRST.
	cpPayload, err := verifyExclusiveCheckpoint(proof.Checkpoint, proof.QuorumCheckpoint, opts)
	if err != nil {
		return err
	}

	// 2. Verify DisclosureBundle strict Ed25519 signature, allowlist, and field proofs.
	if proof.Bundle.Purpose != PurposeSingleTradeProof {
		return fmt.Errorf("%w: expected %q, got %q", ErrInvalidPurpose, PurposeSingleTradeProof, proof.Bundle.Purpose)
	}
	if err := VerifyBundle(&proof.Bundle, opts.BundleOpts); err != nil {
		return err
	}

	// 3. Verify constant-time binding between Bundle.PublicContext and checkpoint.
	if err := verifyPublicContextCheckpointBinding(proof.Bundle.PublicContext, cpPayload); err != nil {
		return err
	}
	if !statecommit.IsLowerHex64(proof.CommittedEntriesRoot) {
		return fmt.Errorf("%w: malformed committed_entries_root", ErrInvalidCheckpointBinding)
	}
	if !statecommit.EqualHexDigestConstantTime(proof.CommittedEntriesRoot, cpPayload.EntriesRoot) {
		return fmt.Errorf("%w: committed_entries_root does not match checkpoint entries_root", ErrInvalidCheckpointBinding)
	}

	// 4. Verify EntryInclusionProof against CommittedEntriesRoot pinned to EntryCount.
	entriesRoot, err := decodeHex32(proof.CommittedEntriesRoot)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
	}
	entryTreeSize, err := checkedPositiveInt(cpPayload.EntryCount)
	if err != nil {
		return fmt.Errorf("%w: invalid checkpoint entry_count %d", ErrInvalidCheckpointBinding, cpPayload.EntryCount)
	}
	if err := statecommit.VerifyInclusionProofAgainst(proof.EntryInclusionProof, entryTreeSize, entriesRoot); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidInclusionProof, err)
	}

	// 5. If ledger_seq is selectively disclosed, confirm it is within 1..checkpoint.LedgerSeq.
	for _, f := range proof.Bundle.DisclosedFields {
		if f.Name == "ledger_seq" {
			seq, parseErr := strconv.ParseInt(f.Value, 10, 64)
			if parseErr != nil || seq < 1 || seq > cpPayload.LedgerSeq {
				return fmt.Errorf("%w: disclosed ledger_seq %q outside 1..%d", ErrInvalidBundle, f.Value, cpPayload.LedgerSeq)
			}
		}
	}
	return nil
}

// BuildSelectiveBalanceDisclosure builds a SelectiveBalanceProof for a single
// member account inside req.Snapshot, proving inclusion in StateCommitment.AccountsRoot
// bound to an external state checkpoint while hiding all other accounts and the
// member's raw UUIDv7.
func BuildSelectiveBalanceDisclosure(req SelectiveBalanceRequest) (*SelectiveBalanceProof, error) {
	if req.Signer == nil {
		return nil, fmt.Errorf("%w: nil signer", ErrInvalidBundle)
	}
	if req.AccountID == "" || hasControlChars(req.AccountID) {
		return nil, fmt.Errorf("%w: invalid account_id", ErrAccountNotFound)
	}
	cpPayload, err := extractExclusiveCheckpointPayload(req.Checkpoint, req.QuorumCheckpoint)
	if err != nil {
		return nil, err
	}
	if err := validateSelectiveAuthz(req.Authz, PurposeBalanceAttestation, req.Snapshot.Context.NetworkID, req.Audience, req.DiscloseFields); err != nil {
		return nil, err
	}

	netCommit, err := BlindedScopeID(req.Snapshot.Context.NetworkID, req.NetworkScopeSalt)
	if err != nil {
		return nil, err
	}

	commitment, err := statecommit.BuildStateCommitment(req.Snapshot)
	if err != nil {
		return nil, err
	}
	if err := statecommit.ValidateStateCheckpointInvariants(cpPayload); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
	}
	if err := statecommit.VerifyStateCommitment(req.Snapshot, cpPayload.StateCommitment()); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
	}

	// Replicate statecommit's canonical account ordering: AccountID ASC.
	sortedAccounts := slices.Clone(req.Snapshot.Accounts)
	slices.SortFunc(sortedAccounts, func(a, b statecommit.AccountState) int {
		return cmp.Compare(a.AccountID, b.AccountID)
	})

	accountLeaves := make([][sha256.Size]byte, len(sortedAccounts))
	targetIdx := -1
	for i, a := range sortedAccounts {
		accountLeaves[i] = statecommit.HashAccountLeaf(a)
		if a.AccountID == req.AccountID {
			targetIdx = i
		}
	}
	if targetIdx < 0 {
		return nil, fmt.Errorf("%w: %q", ErrAccountNotFound, req.AccountID)
	}
	targetAccount := sortedAccounts[targetIdx]

	accountProof, err := statecommit.ComputeInclusionProof(accountLeaves, targetIdx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInclusionProof, err)
	}

	pseudonym, err := DeriveScopedPseudonym(
		req.PseudonymScopeMaterial,
		req.Snapshot.Context.NetworkID,
		req.Audience,
		targetAccount.AccountID,
	)
	if err != nil {
		return nil, err
	}

	asOfMs := req.AsOfMs
	if asOfMs == 0 {
		asOfMs = cpPayload.CreatedAtMs
	}
	if asOfMs <= 0 {
		return nil, fmt.Errorf("%w: as_of_ms must be positive", ErrInvalidBundle)
	}

	fieldValues := []struct {
		name  string
		value string
	}{
		{name: "account_leaf_hash", value: hex.EncodeToString(accountProof.LeafHash[:])},
		{name: "as_of_ms", value: strconv.FormatInt(asOfMs, 10)},
		{name: "balance", value: strconv.FormatInt(targetAccount.Balance, 10)},
		{name: "ledger_seq", value: strconv.FormatInt(commitment.LedgerSeq, 10)},
		{name: "pseudonym", value: pseudonym},
	}
	if req.EffectiveLimit != nil {
		fieldValues = append(fieldValues, struct {
			name  string
			value string
		}{name: "effective_limit", value: strconv.FormatInt(*req.EffectiveLimit, 10)})
	}

	inputs, err := buildUniqueSaltedInputs(fieldValues, req.SaltFunc)
	if err != nil {
		return nil, err
	}
	tree, err := BuildFieldTree(inputs)
	if err != nil {
		return nil, err
	}
	disclosed, err := tree.SelectDisclosedFields(PurposeBalanceAttestation, req.DiscloseFields)
	if err != nil {
		return nil, err
	}

	unsigned := &DisclosureBundle{
		SchemaVersion:       ProtocolVersionV1,
		ProtocolVersion:     ProtocolVersionV1,
		NetworkCommitmentID: netCommit,
		Purpose:             PurposeBalanceAttestation,
		Audience:            req.Audience,
		IssuedAtMs:          req.Authz.IssuedAtMs,
		ExpiresAtMs:         req.Authz.ExpiresAtMs,
		Nonce:               req.Authz.Nonce,
		PublicContext: PublicVerificationContext{
			ProtocolVersion:      ProtocolVersionV1,
			NetworkCommitmentID:  netCommit,
			LedgerSeq:            commitment.LedgerSeq,
			AuditSeq:             commitment.AuditSeq,
			AuditHash:            commitment.AuditHash,
			StateRoot:            commitment.CommitmentHash,
			ConservationVerified: true,
		},
		FieldsRoot:      tree.Root(),
		DisclosedFields: disclosed,
	}

	signed, err := req.Signer.SignBundle(unsigned)
	if err != nil {
		return nil, err
	}

	return &SelectiveBalanceProof{
		Bundle:                *signed,
		AccountInclusionProof: cloneStatecommitInclusionProof(accountProof),
		CommittedAccountsRoot: commitment.AccountsRoot,
		Checkpoint:            cloneSignedStateCheckpoint(req.Checkpoint),
		QuorumCheckpoint:      cloneQuorumStateCheckpoint(req.QuorumCheckpoint),
	}, nil
}

// VerifySelectiveBalanceDisclosure verifies proof fail-closed in strict order:
//  1. External QuorumStateCheckpoint or SignedStateCheckpoint signature FIRST via statecommit.
//  2. DisclosureBundle strict Ed25519 signature, audience, expiry, allowlist/denylist,
//     salted commitments, and field Merkle proofs via VerifyBundle.
//  3. Constant-time binding between Bundle.PublicContext, CommittedAccountsRoot,
//     and checkpoint commitment, plus RFC 6962 AccountInclusionProof verification
//     pinned against checkpoint AccountCount and AccountsRoot.
func VerifySelectiveBalanceDisclosure(proof *SelectiveBalanceProof, opts VerifySelectiveProofOptions) error {
	if proof == nil {
		return fmt.Errorf("%w: nil selective balance proof", ErrInvalidBundle)
	}
	if proof.AccountInclusionProof == nil {
		return fmt.Errorf("%w: nil account inclusion proof", ErrInvalidInclusionProof)
	}

	// 1. Verify external checkpoint signature FIRST.
	cpPayload, err := verifyExclusiveCheckpoint(proof.Checkpoint, proof.QuorumCheckpoint, opts)
	if err != nil {
		return err
	}

	// 2. Verify DisclosureBundle strict Ed25519 signature, allowlist, and field proofs.
	if proof.Bundle.Purpose != PurposeBalanceAttestation {
		return fmt.Errorf("%w: expected %q, got %q", ErrInvalidPurpose, PurposeBalanceAttestation, proof.Bundle.Purpose)
	}
	if err := VerifyBundle(&proof.Bundle, opts.BundleOpts); err != nil {
		return err
	}

	// 3. Verify constant-time binding between Bundle.PublicContext and checkpoint.
	if err := verifyPublicContextCheckpointBinding(proof.Bundle.PublicContext, cpPayload); err != nil {
		return err
	}
	if !statecommit.IsLowerHex64(proof.CommittedAccountsRoot) {
		return fmt.Errorf("%w: malformed committed_accounts_root", ErrInvalidCheckpointBinding)
	}
	if !statecommit.EqualHexDigestConstantTime(proof.CommittedAccountsRoot, cpPayload.AccountsRoot) {
		return fmt.Errorf("%w: committed_accounts_root does not match checkpoint accounts_root", ErrInvalidCheckpointBinding)
	}

	// 4. Verify AccountInclusionProof against CommittedAccountsRoot pinned to AccountCount.
	accountsRoot, err := decodeHex32(proof.CommittedAccountsRoot)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
	}
	accountTreeSize, err := checkedPositiveInt(cpPayload.AccountCount)
	if err != nil {
		return fmt.Errorf("%w: invalid checkpoint account_count %d", ErrInvalidCheckpointBinding, cpPayload.AccountCount)
	}
	if err := statecommit.VerifyInclusionProofAgainst(proof.AccountInclusionProof, accountTreeSize, accountsRoot); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidInclusionProof, err)
	}

	// 5. If ledger_seq is selectively disclosed, confirm it matches checkpoint.LedgerSeq.
	for _, f := range proof.Bundle.DisclosedFields {
		if f.Name == "ledger_seq" {
			seq, parseErr := strconv.ParseInt(f.Value, 10, 64)
			if parseErr != nil || seq != cpPayload.LedgerSeq {
				return fmt.Errorf("%w: disclosed ledger_seq %q != checkpoint %d", ErrInvalidBundle, f.Value, cpPayload.LedgerSeq)
			}
		}
	}
	return nil
}

// BuildPublicConservationBundle builds a zero-PII PublicConservationBundle
// proving exact zero-sum ledger conservation (NetBalanceSum == 0 and
// NetEntrySum == 0) bound to an M-of-N QuorumStateCheckpoint.
func BuildPublicConservationBundle(
	snapshot statecommit.LedgerSnapshotInput,
	quorumCheckpoint statecommit.QuorumStateCheckpoint,
	networkScopeSalt []byte,
) (*PublicConservationBundle, error) {
	netCommit, err := BlindedScopeID(snapshot.Context.NetworkID, networkScopeSalt)
	if err != nil {
		return nil, err
	}

	// BuildStateCommitment enforces exact big.Int zero-sum conservation on
	// Accounts and Entries as well as per-account balance reconciliation.
	commitment, err := statecommit.BuildStateCommitment(snapshot)
	if err != nil {
		return nil, err
	}
	if err := statecommit.ValidateStateCheckpointInvariants(quorumCheckpoint.Payload); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
	}
	if err := statecommit.VerifyStateCommitment(snapshot, quorumCheckpoint.Payload.StateCommitment()); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
	}

	return &PublicConservationBundle{
		SchemaVersion: PublicConservationSchemaV1,
		PublicContext: PublicVerificationContext{
			ProtocolVersion:      ProtocolVersionV1,
			NetworkCommitmentID:  netCommit,
			LedgerSeq:            commitment.LedgerSeq,
			AuditSeq:             commitment.AuditSeq,
			AuditHash:            commitment.AuditHash,
			StateRoot:            commitment.CommitmentHash,
			ConservationVerified: true,
		},
		AccountsRoot:     commitment.AccountsRoot,
		EntriesRoot:      commitment.EntriesRoot,
		AuditRoot:        commitment.AuditRoot,
		AccountCount:     commitment.AccountCount,
		EntryCount:       commitment.EntryCount,
		NetBalanceSum:    0,
		NetEntrySum:      0,
		QuorumCheckpoint: *cloneQuorumStateCheckpoint(&quorumCheckpoint),
	}, nil
}

// VerifyPublicConservationBundle verifies a PublicConservationBundle fail-closed:
//  1. Authenticates QuorumCheckpoint M-of-N Ed25519 quorum FIRST via statecommit.
//  2. Enforces zero-sum NetBalanceSum == 0, NetEntrySum == 0, and ConservationVerified == true.
//  3. Verifies constant-time binding across PublicContext, Merkle roots, counts,
//     recomputed StateCommitment CommitmentHash, and QuorumCheckpoint payload.
func VerifyPublicConservationBundle(
	bundle *PublicConservationBundle,
	quorumVerifier *statecommit.Ed25519QuorumVerifier,
	expectedDomain *statecommit.DomainContext,
) (statecommit.QuorumVerification, error) {
	if bundle == nil {
		return statecommit.QuorumVerification{}, fmt.Errorf("%w: nil public conservation bundle", ErrInvalidBundle)
	}
	if quorumVerifier == nil {
		return statecommit.QuorumVerification{}, fmt.Errorf("%w: nil quorum verifier", ErrInvalidCheckpointBinding)
	}

	// 1. Verify M-of-N witness quorum FIRST.
	qv, err := quorumVerifier.VerifyStateCheckpoint(bundle.QuorumCheckpoint)
	if err != nil {
		return statecommit.QuorumVerification{}, fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
	}
	cp := bundle.QuorumCheckpoint.Payload
	if err := statecommit.ValidateStateCheckpointInvariants(cp); err != nil {
		return statecommit.QuorumVerification{}, fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
	}
	if err := checkExpectedDomainContext(cp.Context, expectedDomain); err != nil {
		return statecommit.QuorumVerification{}, err
	}

	// 2. Verify schema version, public context, and zero-sum conservation assertions.
	if bundle.SchemaVersion != PublicConservationSchemaV1 {
		return statecommit.QuorumVerification{}, fmt.Errorf("%w: unsupported schema_version %q", ErrInvalidBundle, bundle.SchemaVersion)
	}
	if err := bundle.PublicContext.Validate(); err != nil {
		return statecommit.QuorumVerification{}, err
	}
	if !bundle.PublicContext.ConservationVerified || bundle.NetBalanceSum != 0 || bundle.NetEntrySum != 0 {
		return statecommit.QuorumVerification{}, fmt.Errorf(
			"%w: verified=%t net_balance_sum=%d net_entry_sum=%d",
			ErrConservationNotZero, bundle.PublicContext.ConservationVerified, bundle.NetBalanceSum, bundle.NetEntrySum,
		)
	}

	// 3. Verify counts, roots, and constant-time state commitment hash binding.
	if err := verifyPublicContextCheckpointBinding(bundle.PublicContext, cp); err != nil {
		return statecommit.QuorumVerification{}, err
	}
	if bundle.AccountCount != cp.AccountCount || bundle.EntryCount != cp.EntryCount {
		return statecommit.QuorumVerification{}, fmt.Errorf("%w: account/entry count mismatch", ErrInvalidCheckpointBinding)
	}
	if !statecommit.IsLowerHex64(bundle.AccountsRoot) ||
		!statecommit.IsLowerHex64(bundle.EntriesRoot) ||
		!statecommit.IsLowerHex64(bundle.AuditRoot) {
		return statecommit.QuorumVerification{}, fmt.Errorf("%w: malformed Merkle root hex", ErrInvalidCheckpointBinding)
	}
	if !statecommit.EqualHexDigestConstantTime(bundle.AccountsRoot, cp.AccountsRoot) ||
		!statecommit.EqualHexDigestConstantTime(bundle.EntriesRoot, cp.EntriesRoot) ||
		!statecommit.EqualHexDigestConstantTime(bundle.AuditRoot, cp.AuditRoot) {
		return statecommit.QuorumVerification{}, fmt.Errorf("%w: Merkle root mismatch against checkpoint", ErrInvalidCheckpointBinding)
	}

	projected := statecommit.StateCommitment{
		ProtocolVersion: cp.Context.ProtocolVersion,
		InstanceID:      cp.Context.InstanceID,
		NetworkID:       cp.Context.NetworkID,
		LedgerSeq:       bundle.PublicContext.LedgerSeq,
		AuditSeq:        bundle.PublicContext.AuditSeq,
		AuditHash:       bundle.PublicContext.AuditHash,
		AccountCount:    bundle.AccountCount,
		EntryCount:      bundle.EntryCount,
		AccountsRoot:    bundle.AccountsRoot,
		EntriesRoot:     bundle.EntriesRoot,
		AuditRoot:       bundle.AuditRoot,
	}
	recomputed := statecommit.ComputeCommitmentHash(projected)
	if !statecommit.EqualHexDigestConstantTime(recomputed, bundle.PublicContext.StateRoot) ||
		!statecommit.EqualHexDigestConstantTime(recomputed, cp.CommitmentHash) {
		return statecommit.QuorumVerification{}, fmt.Errorf("%w: recomputed commitment hash mismatch", ErrInvalidCheckpointBinding)
	}

	return qv, nil
}

func validateSelectiveAuthz(
	authz DisclosureAuthzRequest,
	expectedPurpose DisclosurePurpose,
	snapshotNetworkID string,
	audience string,
	discloseFields []string,
) error {
	if authz.Purpose != expectedPurpose {
		return fmt.Errorf("%w: authz purpose %q != %q", ErrDisclosureDenied, authz.Purpose, expectedPurpose)
	}
	if !statecommit.ConstantTimeEqualStrings(authz.NetworkID, snapshotNetworkID) {
		return fmt.Errorf("%w: authz network_id does not match snapshot network_id", ErrDisclosureDenied)
	}
	if audience == "" || !statecommit.ConstantTimeEqualStrings(authz.Audience, audience) {
		return fmt.Errorf("%w: authz audience mismatch", ErrDisclosureDenied)
	}
	decision := AuthorizeDisclosure(authz)
	if !decision.Allowed {
		return fmt.Errorf("%w: %s", ErrDisclosureDenied, decision.DenialCode)
	}
	if len(discloseFields) == 0 {
		return ErrEmptyFieldSet
	}
	allowedSet := make(map[string]struct{}, len(decision.AllowedFields))
	for _, f := range decision.AllowedFields {
		allowedSet[f] = struct{}{}
	}
	for _, f := range discloseFields {
		if IsForbiddenField(f) {
			return fmt.Errorf("%w: %q", ErrForbiddenField, f)
		}
		if err := ValidateDisclosedField(expectedPurpose, f); err != nil {
			return err
		}
		if _, ok := allowedSet[f]; !ok {
			return fmt.Errorf("%w: field %q not authorized by DisclosureAuthzRequest", ErrDisclosureDenied, f)
		}
	}
	return nil
}

func extractExclusiveCheckpointPayload(
	single *statecommit.SignedStateCheckpoint,
	quorum *statecommit.QuorumStateCheckpoint,
) (statecommit.StateCheckpointPayload, error) {
	if (single == nil) == (quorum == nil) {
		return statecommit.StateCheckpointPayload{}, fmt.Errorf("%w: exactly one of Checkpoint or QuorumCheckpoint must be provided", ErrInvalidCheckpointBinding)
	}
	if quorum != nil {
		return quorum.Payload, nil
	}
	return single.Payload, nil
}

func verifyExclusiveCheckpoint(
	single *statecommit.SignedStateCheckpoint,
	quorum *statecommit.QuorumStateCheckpoint,
	opts VerifySelectiveProofOptions,
) (statecommit.StateCheckpointPayload, error) {
	if (single == nil) == (quorum == nil) {
		return statecommit.StateCheckpointPayload{}, fmt.Errorf("%w: exactly one of Checkpoint or QuorumCheckpoint must be present", ErrInvalidCheckpointBinding)
	}
	var payload statecommit.StateCheckpointPayload
	if quorum != nil {
		if opts.QuorumVerifier == nil {
			return statecommit.StateCheckpointPayload{}, fmt.Errorf("%w: missing QuorumVerifier for QuorumCheckpoint", ErrInvalidCheckpointBinding)
		}
		if _, err := opts.QuorumVerifier.VerifyStateCheckpoint(*quorum); err != nil {
			return statecommit.StateCheckpointPayload{}, fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
		}
		payload = quorum.Payload
	} else {
		if opts.CheckpointVerifier == nil {
			return statecommit.StateCheckpointPayload{}, fmt.Errorf("%w: missing CheckpointVerifier for Checkpoint", ErrInvalidCheckpointBinding)
		}
		if err := opts.CheckpointVerifier.VerifyStateCheckpoint(*single); err != nil {
			return statecommit.StateCheckpointPayload{}, fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
		}
		payload = single.Payload
	}
	if err := statecommit.ValidateStateCheckpointInvariants(payload); err != nil {
		return statecommit.StateCheckpointPayload{}, fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
	}
	if err := checkExpectedDomainContext(payload.Context, opts.ExpectedDomainContext); err != nil {
		return statecommit.StateCheckpointPayload{}, err
	}
	return payload, nil
}

func checkExpectedDomainContext(got statecommit.DomainContext, want *statecommit.DomainContext) error {
	if want == nil {
		return nil
	}
	if err := want.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCheckpointBinding, err)
	}
	if !statecommit.ConstantTimeEqualStrings(got.ProtocolVersion, want.ProtocolVersion) ||
		!statecommit.ConstantTimeEqualStrings(got.InstanceID, want.InstanceID) ||
		!statecommit.ConstantTimeEqualStrings(got.NetworkID, want.NetworkID) {
		return fmt.Errorf("%w: checkpoint domain context mismatch", ErrInvalidCheckpointBinding)
	}
	return nil
}

func verifyPublicContextCheckpointBinding(ctx PublicVerificationContext, cp statecommit.StateCheckpointPayload) error {
	if !ctx.ConservationVerified {
		return fmt.Errorf("%w: public_context.conservation_verified must be true", ErrConservationNotZero)
	}
	if ctx.LedgerSeq != cp.LedgerSeq {
		return fmt.Errorf("%w: ledger_seq %d != checkpoint %d", ErrInvalidCheckpointBinding, ctx.LedgerSeq, cp.LedgerSeq)
	}
	if ctx.AuditSeq != cp.AuditSeq {
		return fmt.Errorf("%w: audit_seq %d != checkpoint %d", ErrInvalidCheckpointBinding, ctx.AuditSeq, cp.AuditSeq)
	}
	if !statecommit.EqualHexDigestConstantTime(ctx.AuditHash, cp.AuditHash) {
		return fmt.Errorf("%w: audit_hash mismatch against checkpoint", ErrInvalidCheckpointBinding)
	}
	if !statecommit.EqualHexDigestConstantTime(ctx.StateRoot, cp.CommitmentHash) {
		return fmt.Errorf("%w: state_root does not match checkpoint commitment_hash", ErrInvalidCheckpointBinding)
	}
	return nil
}

func buildUniqueSaltedInputs(
	fields []struct {
		name  string
		value string
	},
	saltFunc func(fieldName string) ([]byte, error),
) ([]FieldInput, error) {
	inputs := make([]FieldInput, 0, len(fields))
	seenSalts := make(map[[FieldSaltSize]byte]struct{}, len(fields))
	for _, f := range fields {
		var (
			salt []byte
			err  error
		)
		if saltFunc != nil {
			salt, err = saltFunc(f.name)
		} else {
			salt, err = GenerateSalt()
		}
		if err != nil {
			return nil, err
		}
		if len(salt) != FieldSaltSize {
			return nil, ErrInvalidSaltLength
		}
		if statecommit.IsAllZeroBytes(salt) {
			return nil, ErrWeakSalt
		}
		var saltArr [FieldSaltSize]byte
		copy(saltArr[:], salt)
		if _, dup := seenSalts[saltArr]; dup {
			return nil, fmt.Errorf("%w: reused salt on field %q", ErrDuplicateFieldSalt, f.name)
		}
		seenSalts[saltArr] = struct{}{}
		saltCopy := make([]byte, FieldSaltSize)
		copy(saltCopy, salt)
		inputs = append(inputs, FieldInput{
			Name:  f.name,
			Value: f.value,
			Salt:  saltCopy,
		})
	}
	return inputs, nil
}

func decodeHex32(s string) ([sha256.Size]byte, error) {
	raw, err := statecommit.DecodeStrictLowerHex(s, sha256.Size)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	var out [sha256.Size]byte
	copy(out[:], raw)
	return out, nil
}

func checkedPositiveInt(v int64) (int, error) {
	if v <= 0 || v > int64(math.MaxInt) {
		return 0, fmt.Errorf("value %d out of positive int range", v)
	}
	return int(v), nil
}

func cloneStatecommitInclusionProof(p *statecommit.InclusionProof) *statecommit.InclusionProof {
	if p == nil {
		return nil
	}
	cp := *p
	if p.AuditPath != nil {
		cp.AuditPath = append([][32]byte(nil), p.AuditPath...)
	}
	return &cp
}

func cloneSignedStateCheckpoint(c *statecommit.SignedStateCheckpoint) *statecommit.SignedStateCheckpoint {
	if c == nil {
		return nil
	}
	cp := *c
	return &cp
}

func cloneQuorumStateCheckpoint(q *statecommit.QuorumStateCheckpoint) *statecommit.QuorumStateCheckpoint {
	if q == nil {
		return nil
	}
	cp := *q
	if q.Attestations != nil {
		cp.Attestations = append([]statecommit.CheckpointAttestation(nil), q.Attestations...)
	}
	return &cp
}
