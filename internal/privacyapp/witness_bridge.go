package privacyapp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/statecommit"
)

const (
	// DefaultWitnessQuorum is the default M-of-N witness cosigning threshold (2-of-3).
	DefaultWitnessQuorum = 2
)

// ErrNoWitnessRecords indicates VerifyBlindedWitnessStore found no anchored
// checkpoint records for the requested blinded scope.
var ErrNoWitnessRecords = errors.New("privacyapp: no witness records found for blinded scope")

// CreateBlindedWitnessSummary builds a privacy-minimized
// disclosure.WitnessCheckpointSummary identified solely by
// disclosure.BlindedScopeID(networkID, scopeSalt). External witnesses never see
// networkID, slugs, member names, or balances.
//
// When ledgerSeq == 0 and stateRootHex == "", live values are derived from
// SQLite inside a read-only transaction. Explicit non-negative ledgerSeq or
// canonical 64-hex stateRootHex values override those fields directly.
func CreateBlindedWitnessSummary(
	ctx context.Context,
	db *sql.DB,
	networkID string,
	scopeSalt []byte,
	ledgerSeq int64,
	stateRootHex string,
	now time.Time,
) (disclosure.WitnessCheckpointSummary, error) {
	if db == nil {
		return disclosure.WitnessCheckpointSummary{}, fmt.Errorf("%w: nil database handle", ErrInvalidRequest)
	}
	if ledgerSeq < 0 {
		return disclosure.WitnessCheckpointSummary{}, fmt.Errorf("%w: negative ledger_seq", ErrInvalidRequest)
	}
	if stateRootHex != "" && !statecommit.IsLowerHex64(stateRootHex) {
		return disclosure.WitnessCheckpointSummary{}, fmt.Errorf("%w: state_root must be 64 lowercase hex", ErrInvalidRequest)
	}
	nowMs := now.UTC().UnixMilli()
	if nowMs <= 0 {
		return disclosure.WitnessCheckpointSummary{}, fmt.Errorf("%w: timestamp must be positive UTC", ErrInvalidRequest)
	}

	blindedScope, err := disclosure.BlindedScopeID(networkID, scopeSalt)
	if err != nil {
		return disclosure.WitnessCheckpointSummary{}, err
	}

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return disclosure.WitnessCheckpointSummary{}, err
	}
	defer func() { _ = tx.Rollback() }()

	state, err := computeNetworkStateSummary(ctx, tx, networkID, nowMs)
	if err != nil {
		return disclosure.WitnessCheckpointSummary{}, err
	}
	if err := tx.Commit(); err != nil {
		return disclosure.WitnessCheckpointSummary{}, err
	}

	resolvedLedgerSeq := ledgerSeq
	if resolvedLedgerSeq == 0 {
		resolvedLedgerSeq = state.ledgerSeq
	}
	resolvedStateRoot := stateRootHex
	if resolvedStateRoot == "" {
		resolvedStateRoot = state.stateRootHex
	}

	summary := disclosure.WitnessCheckpointSummary{
		SchemaVersion:  disclosure.WitnessAnchorSchemaV1,
		BlindedScopeID: blindedScope,
		AuditSeq:       state.auditSeq,
		AuditHash:      state.auditHash,
		LedgerSeq:      resolvedLedgerSeq,
		BackupSeq:      0,
		StateRoot:      resolvedStateRoot,
		CreatedAtMs:    nowMs,
	}
	if err := summary.Validate(); err != nil {
		return disclosure.WitnessCheckpointSummary{}, err
	}
	return summary, nil
}

// AnchorWithWitnessQuorum collects M-of-N blinded witness cosignatures via
// coordinator and appends the verified WitnessRecord to store (enforcing
// monotonic progression, rollback detection, and split-view equivocation
// resistance).
func AnchorWithWitnessQuorum(
	ctx context.Context,
	summary disclosure.WitnessCheckpointSummary,
	coordinator *disclosure.QuorumWitnessCoordinator,
	cosigners []disclosure.WitnessCosigner,
	store disclosure.CheckpointAnchorStore,
) (disclosure.WitnessRecord, error) {
	if coordinator == nil {
		return disclosure.WitnessRecord{}, fmt.Errorf("%w: nil witness coordinator", ErrInvalidRequest)
	}
	if store == nil {
		return disclosure.WitnessRecord{}, fmt.Errorf("%w: nil anchor store", ErrInvalidRequest)
	}
	if len(cosigners) == 0 {
		return disclosure.WitnessRecord{}, disclosure.ErrInsufficientQuorum
	}
	record, err := coordinator.Collect(summary, cosigners)
	if err != nil {
		return disclosure.WitnessRecord{}, err
	}
	if err := store.Publish(ctx, record); err != nil {
		return disclosure.WitnessRecord{}, err
	}
	return record, nil
}

// VerifyBlindedWitnessStore validates every persisted WitnessRecord inside a
// FileAnchorStore (symlink safety, bounded regular file, strict JSON, M-of-N
// strict Ed25519 quorum, rollback and equivocation resistance) and fails
// closed if no records exist for expectedBlindedScopeID.
func VerifyBlindedWitnessStore(
	ctx context.Context,
	storePath string,
	coordinator *disclosure.QuorumWitnessCoordinator,
	expectedBlindedScopeID string,
) ([]disclosure.WitnessRecord, error) {
	if coordinator == nil {
		return nil, fmt.Errorf("%w: nil witness coordinator", ErrInvalidRequest)
	}
	store, err := disclosure.NewFileAnchorStore(storePath, coordinator, 0)
	if err != nil {
		return nil, err
	}
	hist, err := store.History(ctx, expectedBlindedScopeID)
	if err != nil {
		return nil, err
	}
	if len(hist) == 0 {
		return nil, ErrNoWitnessRecords
	}
	return hist, nil
}
