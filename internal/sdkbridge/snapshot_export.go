package sdkbridge

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

// AuditEventWire matches Rust circula-crypto::audit::AuditEventRecord and
// circula-wasm's AuditEventInput field-for-field.
type AuditEventWire struct {
	PrevHash      string   `json:"prev_hash"`
	ID            string   `json:"id"`
	NetworkID     string   `json:"network_id"`
	Seq           int64    `json:"seq"`
	OccurredAtMs  int64    `json:"occurred_at_ms"`
	ActorType     string   `json:"actor_type"`
	ActorID       string   `json:"actor_id"`
	Action        string   `json:"action"`
	TargetType    string   `json:"target_type"`
	TargetID      string   `json:"target_id"`
	RequestID     string   `json:"request_id"`
	IdemRef       string   `json:"idem_ref"`
	SummaryBefore string   `json:"summary_before"`
	SummaryAfter  string   `json:"summary_after"`
	Reason        string   `json:"reason"`
	SubjectIDs    []string `json:"subject_ids"`
	Hash          string   `json:"hash"`
}

// AuditHeadWire matches circula-wasm AuditHeadInput.
type AuditHeadWire struct {
	Seq  int64  `json:"seq"`
	Hash string `json:"hash"`
}

// AuditChainEvalRequest matches circula-wasm verify_audit_chain input.
type AuditChainEvalRequest struct {
	Op     string           `json:"op"`
	Events []AuditEventWire `json:"events"`
	Head   *AuditHeadWire   `json:"head,omitempty"`
}

// ExportAuditEvent converts a domain.AuditEvent to AuditEventWire, ensuring
// SubjectIDs is always a non-nil slice so JSON emits [] instead of null.
func ExportAuditEvent(ev *domain.AuditEvent) AuditEventWire {
	subjects := make([]string, len(ev.SubjectIDs))
	copy(subjects, ev.SubjectIDs)
	return AuditEventWire{
		PrevHash:      ev.PrevHash,
		ID:            ev.ID,
		NetworkID:     ev.NetworkID,
		Seq:           ev.Seq,
		OccurredAtMs:  ev.OccurredAt.UnixMilli(),
		ActorType:     string(ev.ActorType),
		ActorID:       ev.ActorID,
		Action:        ev.Action,
		TargetType:    ev.TargetType,
		TargetID:      ev.TargetID,
		RequestID:     ev.RequestID,
		IdemRef:       ev.IdemRef,
		SummaryBefore: ev.SummaryBefore,
		SummaryAfter:  ev.SummaryAfter,
		Reason:        ev.Reason,
		SubjectIDs:    subjects,
		Hash:          ev.Hash,
	}
}

// ExportAuditEventSnapshot converts a verifyevidence.AuditEventSnapshot to AuditEventWire.
func ExportAuditEventSnapshot(ev verifyevidence.AuditEventSnapshot) AuditEventWire {
	subjects := make([]string, len(ev.SubjectIDs))
	copy(subjects, ev.SubjectIDs)
	return AuditEventWire{
		PrevHash:      ev.PrevHash,
		ID:            ev.ID,
		NetworkID:     ev.NetworkID,
		Seq:           ev.Seq,
		OccurredAtMs:  ev.OccurredAtUnixMs,
		ActorType:     ev.ActorType,
		ActorID:       ev.ActorID,
		Action:        ev.Action,
		TargetType:    ev.TargetType,
		TargetID:      ev.TargetID,
		RequestID:     ev.RequestID,
		IdemRef:       ev.IdemRef,
		SummaryBefore: ev.SummaryBefore,
		SummaryAfter:  ev.SummaryAfter,
		Reason:        ev.Reason,
		SubjectIDs:    subjects,
		Hash:          ev.Hash,
	}
}

// AuditEventWireToSnapshot converts AuditEventWire back to verifyevidence.AuditEventSnapshot.
func AuditEventWireToSnapshot(ev AuditEventWire) verifyevidence.AuditEventSnapshot {
	subjects := make([]string, len(ev.SubjectIDs))
	copy(subjects, ev.SubjectIDs)
	return verifyevidence.AuditEventSnapshot{
		ID:               ev.ID,
		NetworkID:        ev.NetworkID,
		Seq:              ev.Seq,
		OccurredAtUnixMs: ev.OccurredAtMs,
		ActorType:        ev.ActorType,
		ActorID:          ev.ActorID,
		Action:           ev.Action,
		TargetType:       ev.TargetType,
		TargetID:         ev.TargetID,
		RequestID:        ev.RequestID,
		IdemRef:          ev.IdemRef,
		SummaryBefore:    ev.SummaryBefore,
		SummaryAfter:     ev.SummaryAfter,
		Reason:           ev.Reason,
		SubjectIDs:       subjects,
		PrevHash:         ev.PrevHash,
		Hash:             ev.Hash,
	}
}

// ExportAuditChainJSON marshals events as the JSON array consumed directly by
// `circula-verify verify-audit-chain --file <path>`.
func ExportAuditChainJSON(events []AuditEventWire) ([]byte, error) {
	if events == nil {
		events = []AuditEventWire{}
	}
	return json.Marshal(events)
}

// ExportAuditChainEvalJSON marshals the request consumed by circula-wasm's
// `verify_audit_chain` operation.
func ExportAuditChainEvalJSON(events []AuditEventWire, headSeq int64, headHash string, includeHead bool) ([]byte, error) {
	if events == nil {
		events = []AuditEventWire{}
	}
	req := AuditChainEvalRequest{
		Op:     "verify_audit_chain",
		Events: events,
	}
	if includeHead {
		req.Head = &AuditHeadWire{Seq: headSeq, Hash: headHash}
	}
	return json.Marshal(req)
}

// ExportSQLiteAuditChain reads one scope's audit events (with sorted
// subject_ids) and recorded audit_heads row in a single read-only SQLite
// transaction. Pass networkID == "" for the platform audit scope.
func ExportSQLiteAuditChain(ctx context.Context, db *sql.DB, networkID string) ([]AuditEventWire, int64, string, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, "", err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `SELECT id, network_id, seq, occurred_at, actor_type, actor_id, action,
		target_type, target_id, request_id, idem_ref, summary_before, summary_after, reason, prev_hash, hash
		FROM audit_events WHERE network_id = ? ORDER BY seq`, networkID)
	if err != nil {
		return nil, 0, "", err
	}
	defer func() { _ = rows.Close() }()

	events := make([]AuditEventWire, 0)
	indexByID := make(map[string]int)
	for rows.Next() {
		var e AuditEventWire
		e.SubjectIDs = []string{}
		if err := rows.Scan(&e.ID, &e.NetworkID, &e.Seq, &e.OccurredAtMs, &e.ActorType, &e.ActorID, &e.Action,
			&e.TargetType, &e.TargetID, &e.RequestID, &e.IdemRef, &e.SummaryBefore, &e.SummaryAfter,
			&e.Reason, &e.PrevHash, &e.Hash); err != nil {
			return nil, 0, "", err
		}
		indexByID[e.ID] = len(events)
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, "", err
	}
	if err := rows.Close(); err != nil {
		return nil, 0, "", err
	}

	srows, err := tx.QueryContext(ctx, `SELECT audit_id, member_id FROM audit_subjects WHERE network_id = ? ORDER BY audit_id, member_id`, networkID)
	if err != nil {
		return nil, 0, "", err
	}
	defer func() { _ = srows.Close() }()
	for srows.Next() {
		var auditID, memberID string
		if err := srows.Scan(&auditID, &memberID); err != nil {
			return nil, 0, "", err
		}
		if idx, ok := indexByID[auditID]; ok {
			events[idx].SubjectIDs = append(events[idx].SubjectIDs, memberID)
		}
	}
	if err := srows.Err(); err != nil {
		return nil, 0, "", err
	}
	if err := srows.Close(); err != nil {
		return nil, 0, "", err
	}

	var headSeq int64
	var headHash string
	err = tx.QueryRowContext(ctx, `SELECT seq, hash FROM audit_heads WHERE network_id = ?`, networkID).Scan(&headSeq, &headHash)
	if err != nil && err != sql.ErrNoRows {
		return nil, 0, "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, "", err
	}
	return events, headSeq, headHash, nil
}

// AuditAnchorV2Wire matches verifyevidence.AuditAnchorV2, cmd/circula/auditanchor.go,
// and Rust circula-crypto::anchor::AuditAnchor field order verbatim so canonical
// JSON HMAC-SHA256 preimages agree byte-for-byte.
type AuditAnchorV2Wire = verifyevidence.AuditAnchorV2

// BuildAuditAnchorV2 constructs a v2 audit anchor with deterministic network
// ordering, a non-nil platform checkpoint, and optional HMAC-SHA256 signature.
func BuildAuditAnchorV2(
	createdAt string,
	dbID string,
	networks []verifyevidence.AnchorNetwork,
	platform verifyevidence.AnchorCheckpoint,
	hmacKey []byte,
) (AuditAnchorV2Wire, error) {
	sortedNets := make([]verifyevidence.AnchorNetwork, len(networks))
	copy(sortedNets, networks)
	sort.Slice(sortedNets, func(i, j int) bool {
		return sortedNets[i].NetworkID < sortedNets[j].NetworkID
	})
	pCopy := platform
	anchor := AuditAnchorV2Wire{
		Version:   AnchorVersionV2,
		CreatedAt: createdAt,
		DBID:      dbID,
		Networks:  sortedNets,
		Platform:  &pCopy,
	}
	if len(hmacKey) > 0 {
		mac, err := verifyevidence.ComputeAnchorMAC(anchor, hmacKey)
		if err != nil {
			return AuditAnchorV2Wire{}, err
		}
		anchor.MAC = mac
	}
	return anchor, nil
}

// BuildAuditAnchorFromEvents derives db_id and head checkpoints from network
// and platform audit-event slices and returns a v2 anchor ready for both
// verifyevidence.VerifyAuditAnchorV2 and Rust `circula-verify verify-anchor`.
func BuildAuditAnchorFromEvents(
	createdAt string,
	networkID, slug string,
	netEvents, platformEvents []verifyevidence.AuditEventSnapshot,
	hmacKey []byte,
) (AuditAnchorV2Wire, error) {
	combined := make([]verifyevidence.AuditEventSnapshot, 0, len(netEvents)+len(platformEvents))
	combined = append(combined, netEvents...)
	combined = append(combined, platformEvents...)
	dbID := verifyevidence.ComputeAnchorDBID(combined)

	var nets []verifyevidence.AnchorNetwork
	if networkID != "" {
		var headSeq int64
		var headHash string
		for _, e := range netEvents {
			if e.Seq > headSeq {
				headSeq = e.Seq
				headHash = e.Hash
			}
		}
		nets = []verifyevidence.AnchorNetwork{{
			NetworkID: networkID,
			Slug:      slug,
			Seq:       headSeq,
			Hash:      headHash,
		}}
	}
	var platform verifyevidence.AnchorCheckpoint
	for _, e := range platformEvents {
		if e.Seq > platform.Seq {
			platform.Seq = e.Seq
			platform.Hash = e.Hash
		}
	}
	return BuildAuditAnchorV2(createdAt, dbID, nets, platform, hmacKey)
}

// ExportAuditAnchorV2JSON marshals anchor as compact canonical JSON accepted by
// `circula-verify verify-anchor --file <path>` and circula-wasm `verify_anchor_v2`.
func ExportAuditAnchorV2JSON(anchor AuditAnchorV2Wire) ([]byte, error) {
	if anchor.Networks == nil {
		anchor.Networks = []verifyevidence.AnchorNetwork{}
	}
	return json.Marshal(anchor)
}

// HistoricalLimitCoverageWire matches cmd/circula/snapshot.go and Rust
// circula-crypto::manifest::HistoricalLimitCoverage verbatim.
type HistoricalLimitCoverageWire struct {
	Status                 string `json:"status"`
	CheckedDebits          int64  `json:"checked_debits"`
	SystemDebits           int64  `json:"system_debits"`
	LegacyUnverifiedDebits int64  `json:"legacy_unverified_debits"`
	UnverifiableDebits     int64  `json:"unverifiable_debits"`
}

// LedgerSummaryWire matches cmd/circula/snapshot.go LedgerSummary and Rust
// circula-crypto::manifest::LedgerSummary field order verbatim.
type LedgerSummaryWire struct {
	Status           string                       `json:"status"`
	Networks         int                          `json:"networks"`
	FailingNetworks  int                          `json:"failing_networks"`
	Reason           string                       `json:"reason,omitempty"`
	PlatformAudit    string                       `json:"platform_audit,omitempty"`
	HistoricalLimits *HistoricalLimitCoverageWire `json:"historical_limit_coverage,omitempty"`
}

// BackupManifestWire matches cmd/circula/snapshot.go Manifest and Rust
// circula-crypto::manifest::BackupManifest field order verbatim so v2 canonical
// JSON HMAC-SHA256 digests agree byte-for-byte.
type BackupManifestWire struct {
	Format          int               `json:"format"`
	CreatedAt       string            `json:"created_at"`
	Reason          string            `json:"reason"`
	AppVersion      string            `json:"app_version"`
	SchemaVersion   int               `json:"schema_version"`
	File            string            `json:"file"`
	Bytes           int64             `json:"bytes"`
	SHA256          string            `json:"sha256"`
	IntegrityCheck  string            `json:"integrity_check"`
	LedgerSummary   LedgerSummaryWire `json:"ledger_verification"`
	Encrypted       bool              `json:"encrypted"`
	Cipher          string            `json:"cipher,omitempty"`
	PlaintextBytes  int64             `json:"plaintext_bytes,omitempty"`
	PlaintextSHA256 string            `json:"plaintext_sha256,omitempty"`
	HMACVersion     int               `json:"hmac_version,omitempty"`
	HMACSHA256      string            `json:"hmac_sha256,omitempty"`
	Plaintext       bool              `json:"plaintext,omitempty"`
	Purpose         string            `json:"purpose,omitempty"`
	BackupSeq       int64             `json:"backup_seq,omitempty"`
}

// SignBackupManifestV2 computes and attaches the CPS-013 / OPS-017 v2 canonical
// JSON HMAC-SHA256 tag over m (with file and hmac_sha256 cleared during signing
// so backup files remain renameable).
func SignBackupManifestV2(m BackupManifestWire, key []byte) (BackupManifestWire, error) {
	if len(key) == 0 {
		return BackupManifestWire{}, fmt.Errorf("%w: manifest HMAC key must not be empty", ErrInvalidEnvelope)
	}
	m.Format = BackupFormatV1
	m.HMACVersion = BackupManifestHMACV2

	savedFile := m.File
	m.File = ""
	m.HMACSHA256 = ""
	canonical, err := json.Marshal(m)
	if err != nil {
		return BackupManifestWire{}, err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(BackupDomainV2))
	_, _ = mac.Write(canonical)
	m.File = savedFile
	m.HMACSHA256 = hex.EncodeToString(mac.Sum(nil))
	return m, nil
}

// ExportBackupManifestJSON marshals m for `circula-verify verify-manifest` or
// circula-wasm `verify_manifest_v2`.
func ExportBackupManifestJSON(m BackupManifestWire) ([]byte, error) {
	return json.Marshal(m)
}

// CIRCBK1 header constants matching cmd/circula/backupcrypt.go and
// circula-crypto::backup.
const (
	CIRCBK1HeaderLen    = 36
	CIRCBK1KDFHKDF      = byte(1)
	CIRCBK1KDFArgon2    = byte(2)
	CIRCBK1MaxChunkSize = uint32(16 * 1024 * 1024)
)

// BuildCIRCBK1Header encodes a 36-byte CIRCBK1 encrypted backup header:
// magic "CIRCBK1" (7) | kdf (1) | chunk_size (4, BE) | salt (16) | nonce_prefix (8).
func BuildCIRCBK1Header(kdf byte, chunkSize uint32, salt [16]byte, noncePrefix [8]byte) ([]byte, error) {
	if kdf != CIRCBK1KDFHKDF && kdf != CIRCBK1KDFArgon2 {
		return nil, fmt.Errorf("%w: unsupported CIRCBK1 kdf %d", ErrInvalidEnvelope, kdf)
	}
	if chunkSize == 0 || chunkSize > CIRCBK1MaxChunkSize {
		return nil, fmt.Errorf("%w: CIRCBK1 chunk_size %d out of range", ErrInvalidEnvelope, chunkSize)
	}
	out := make([]byte, CIRCBK1HeaderLen)
	copy(out[:7], CIRCBK1Magic)
	out[7] = kdf
	binary.BigEndian.PutUint32(out[8:12], chunkSize)
	copy(out[12:28], salt[:])
	copy(out[28:36], noncePrefix[:])
	return out, nil
}

// CIRCBK1HeaderHex encodes BuildCIRCBK1Header as lowercase hexadecimal for
// circula-wasm's `inspect_circbk1_header` operation.
func CIRCBK1HeaderHex(kdf byte, chunkSize uint32, salt [16]byte, noncePrefix [8]byte) (string, error) {
	raw, err := BuildCIRCBK1Header(kdf, chunkSize, salt, noncePrefix)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// ExportSignedCheckpoint converts statecommit.SignedCheckpoint to CheckpointWireRecord.
func ExportSignedCheckpoint(cp statecommit.SignedCheckpoint) CheckpointWireRecord {
	return CheckpointWireRecord{
		Payload: CheckpointPayloadWire{
			NetworkID:   cp.Payload.NetworkID,
			AuditSeq:    cp.Payload.AuditSeq,
			AuditHash:   cp.Payload.AuditHash,
			LedgerSeq:   cp.Payload.LedgerSeq,
			BackupSeq:   cp.Payload.BackupSeq,
			CreatedAtMs: cp.Payload.CreatedAtMs,
		},
		SignerID:     cp.SignerID,
		SignatureHex: cp.SignatureHex,
	}
}

// ExportSignedCheckpointJSON validates and marshals cp for `circula-verify verify-checkpoint`.
func ExportSignedCheckpointJSON(cp statecommit.SignedCheckpoint) ([]byte, error) {
	wire := ExportSignedCheckpoint(cp)
	if err := ValidateSignedCheckpointWire(wire); err != nil {
		return nil, err
	}
	return json.Marshal(wire)
}

// ExportQuorumCheckpoint converts statecommit.QuorumCheckpoint to QuorumCheckpointWireRecord.
func ExportQuorumCheckpoint(qc statecommit.QuorumCheckpoint) QuorumCheckpointWireRecord {
	atts := make([]CheckpointAttestationWire, len(qc.Attestations))
	for i, a := range qc.Attestations {
		atts[i] = CheckpointAttestationWire{
			SignerID:     a.SignerID,
			SignatureHex: a.SignatureHex,
		}
	}
	return QuorumCheckpointWireRecord{
		Payload: CheckpointPayloadWire{
			NetworkID:   qc.Payload.NetworkID,
			AuditSeq:    qc.Payload.AuditSeq,
			AuditHash:   qc.Payload.AuditHash,
			LedgerSeq:   qc.Payload.LedgerSeq,
			BackupSeq:   qc.Payload.BackupSeq,
			CreatedAtMs: qc.Payload.CreatedAtMs,
		},
		Attestations: atts,
	}
}

// ExportQuorumCheckpointJSON validates and marshals qc for `circula-verify verify-checkpoint`.
func ExportQuorumCheckpointJSON(qc statecommit.QuorumCheckpoint) ([]byte, error) {
	wire := ExportQuorumCheckpoint(qc)
	if err := ValidateQuorumCheckpointWire(wire); err != nil {
		return nil, err
	}
	return json.Marshal(wire)
}

// PolicyRowWire mirrors circula-core::snapshot::PolicyRow.
type PolicyRowWire struct {
	NetworkID          string `json:"network_id"`
	Version            int64  `json:"version"`
	DefaultCreditLimit int64  `json:"default_credit_limit"`
}

// AccountRowWire mirrors circula-core::snapshot::AccountRow.
type AccountRowWire struct {
	NetworkID string `json:"network_id"`
	ID        string `json:"id"`
	IsSystem  bool   `json:"is_system"`
	Balance   int64  `json:"balance"`
}

// TransactionRowWire mirrors circula-core::snapshot::TransactionRow.
type TransactionRowWire struct {
	NetworkID     string  `json:"network_id"`
	ID            string  `json:"id"`
	Kind          string  `json:"kind"`
	Status        string  `json:"status"`
	Amount        int64   `json:"amount"`
	ReversedTotal int64   `json:"reversed_total"`
	OriginalTxID  *string `json:"original_tx_id"`
}

// EntryRowWire mirrors circula-core::snapshot::EntryRow.
type EntryRowWire struct {
	NetworkID string `json:"network_id"`
	ID        string `json:"id"`
	TxID      string `json:"tx_id"`
	AccountID string `json:"account_id"`
	Amount    int64  `json:"amount"`
	LedgerSeq int64  `json:"ledger_seq"`
	PostedAt  int64  `json:"posted_at"`
}

// LimitOverrideWire mirrors circula-core::snapshot::LimitOverride.
type LimitOverrideWire struct {
	Limit int64  `json:"limit"`
	Until *int64 `json:"until"`
}

// CreditWitnessWire mirrors circula-core::snapshot::CreditWitness.
type CreditWitnessWire struct {
	CheckedAt      int64              `json:"checked_at"`
	PolicyVersion  int64              `json:"policy_version"`
	BalanceBefore  int64              `json:"balance_before"`
	IsSystem       bool               `json:"is_system"`
	LimitOverride  *LimitOverrideWire `json:"limit_override"`
	EffectiveLimit int64              `json:"effective_limit"`
}

// CreditCheckRowWire mirrors circula-core::snapshot::CreditCheckRow.
type CreditCheckRowWire struct {
	EntryID          string             `json:"entry_id"`
	NetworkID        string             `json:"network_id"`
	LegacyUnverified bool               `json:"legacy_unverified"`
	Witness          *CreditWitnessWire `json:"witness,omitempty"`
}

// LedgerSnapshotWire mirrors circula-core::snapshot::LedgerSnapshot for offline
// cross-language transfer between Go verifyevidence and Rust circula-core.
type LedgerSnapshotWire struct {
	ProtocolVersion string               `json:"protocol_version"`
	NetworkID       string               `json:"network_id"`
	Policies        []PolicyRowWire      `json:"policies"`
	Accounts        []AccountRowWire     `json:"accounts"`
	Transactions    []TransactionRowWire `json:"transactions"`
	Entries         []EntryRowWire       `json:"entries"`
	CreditChecks    []CreditCheckRowWire `json:"credit_checks"`
}

// ExportLedgerSnapshot converts a verifyevidence.LedgerSnapshot into the exact
// row layout expected by Rust circula-core::snapshot::LedgerSnapshot.
func ExportLedgerSnapshot(snap verifyevidence.LedgerSnapshot) (LedgerSnapshotWire, error) {
	if snap.NetworkID == "" {
		return LedgerSnapshotWire{}, fmt.Errorf("%w: snapshot network_id must not be empty", ErrInvalidEnvelope)
	}
	policies := make([]PolicyRowWire, len(snap.Policies))
	for i, p := range snap.Policies {
		policies[i] = PolicyRowWire{
			NetworkID:          snap.NetworkID,
			Version:            int64(p.Version),
			DefaultCreditLimit: p.DefaultCreditLimit,
		}
	}
	accounts := make([]AccountRowWire, len(snap.Accounts))
	for i, a := range snap.Accounts {
		accounts[i] = AccountRowWire{
			NetworkID: a.NetworkID,
			ID:        a.ID,
			IsSystem:  a.IsSystem,
			Balance:   a.Balance,
		}
	}
	txs := make([]TransactionRowWire, len(snap.Transactions))
	for i, tx := range snap.Transactions {
		if domain.TxStatus(tx.Status) == domain.TxAccepted {
			return LedgerSnapshotWire{}, fmt.Errorf("%w: transaction %s has transient status accepted", ErrInvalidEnvelope, tx.ID)
		}
		var orig *string
		if tx.OriginalTxID != "" {
			v := tx.OriginalTxID
			orig = &v
		}
		txs[i] = TransactionRowWire{
			NetworkID:     tx.NetworkID,
			ID:            tx.ID,
			Kind:          tx.Kind,
			Status:        tx.Status,
			Amount:        tx.Amount,
			ReversedTotal: tx.ReversedTotal,
			OriginalTxID:  orig,
		}
	}
	entries := make([]EntryRowWire, len(snap.Entries))
	for i, e := range snap.Entries {
		entries[i] = EntryRowWire{
			NetworkID: e.NetworkID,
			ID:        e.ID,
			TxID:      e.TxID,
			AccountID: e.AccountID,
			Amount:    e.Amount,
			LedgerSeq: e.LedgerSeq,
			PostedAt:  e.PostedAtUnixMs,
		}
	}
	checks := make([]CreditCheckRowWire, len(snap.CreditWitnesses))
	for i, c := range snap.CreditWitnesses {
		row := CreditCheckRowWire{
			EntryID:          c.EntryID,
			NetworkID:        c.NetworkID,
			LegacyUnverified: c.LegacyUnverified,
		}
		if c.LegacyUnverified {
			if c.CheckedAtUnixMs != nil || c.PolicyVersion != nil || c.BalanceBefore != nil || c.IsSystem != nil || c.LimitOverride != nil || c.EffectiveLimit != nil {
				return LedgerSnapshotWire{}, fmt.Errorf("%w: credit check %s mixes legacy_unverified with witness fields", ErrInvalidEnvelope, c.EntryID)
			}
		} else {
			if c.CheckedAtUnixMs == nil || c.PolicyVersion == nil || c.BalanceBefore == nil || c.IsSystem == nil || c.EffectiveLimit == nil {
				return LedgerSnapshotWire{}, fmt.Errorf("%w: credit check %s missing required witness fields", ErrInvalidEnvelope, c.EntryID)
			}
			var override *LimitOverrideWire
			if c.LimitOverride != nil {
				override = &LimitOverrideWire{
					Limit: *c.LimitOverride,
					Until: c.LimitOverrideUntilUnixMs,
				}
			} else if c.LimitOverrideUntilUnixMs != nil {
				return LedgerSnapshotWire{}, fmt.Errorf("%w: credit check %s has limit_override_until without limit_override", ErrInvalidEnvelope, c.EntryID)
			}
			row.Witness = &CreditWitnessWire{
				CheckedAt:      *c.CheckedAtUnixMs,
				PolicyVersion:  int64(*c.PolicyVersion),
				BalanceBefore:  *c.BalanceBefore,
				IsSystem:       *c.IsSystem,
				LimitOverride:  override,
				EffectiveLimit: *c.EffectiveLimit,
			}
		}
		checks[i] = row
	}
	return LedgerSnapshotWire{
		ProtocolVersion: CurrentProtocolVersion.String(),
		NetworkID:       snap.NetworkID,
		Policies:        policies,
		Accounts:        accounts,
		Transactions:    txs,
		Entries:         entries,
		CreditChecks:    checks,
	}, nil
}
