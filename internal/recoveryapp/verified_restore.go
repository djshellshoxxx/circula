package recoveryapp

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/djshellshoxxx/circula/internal/integrity"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/store"
)

const (
	restoreMarkerSuffix = ".restore-in-progress"
	preSwapSuffix       = ".pre-restore-swap"
	partialSuffix       = ".restore-partial"
)

var restoreSidecars = []string{"", "-wal", "-shm", "-journal"}

var (
	// ErrCheckpointMismatch indicates a candidate database diverged from an
	// authenticated external StateCommitment checkpoint.
	ErrCheckpointMismatch = errors.New("recoveryapp: state commitment diverges from external checkpoint")
	// ErrHistoryRollbackRefused indicates a candidate database regressed behind
	// an external checkpoint without an authorized rollback_override ceremony.
	ErrHistoryRollbackRefused = errors.New("recoveryapp: candidate regresses behind external checkpoint (refused without 2-of-3 rollback_override ceremony)")
	// ErrCandidateIntegrityFailed indicates a candidate backup failed SQLite,
	// schema, ledger, or audit verification.
	ErrCandidateIntegrityFailed = errors.New("recoveryapp: candidate database failed integrity verification")
)

// NetworkStateVerification holds read-only integrity and StateCommitment output
// for one network inside a SQLite database.
type NetworkStateVerification struct {
	NetworkID       string                       `json:"network_id"`
	Slug            string                       `json:"slug"`
	LedgerSeq       int64                        `json:"ledger_seq"`
	AuditEvents     int64                        `json:"audit_events"`
	Findings        []string                     `json:"findings,omitempty"`
	Commitment      *statecommit.StateCommitment `json:"commitment,omitempty"`
	CommitmentError string                       `json:"commitment_error,omitempty"`
}

// DBStateReport summarizes read-only integrity, schema, audit chain, and
// per-network StateCommitments for a SQLite file.
type DBStateReport struct {
	DBPath              string                     `json:"db_path"`
	InstanceID          string                     `json:"instance_id"`
	IntegrityCheck      string                     `json:"integrity_check"`
	IntegrityOK         bool                       `json:"integrity_ok"`
	SchemaVersion       int                        `json:"schema_version"`
	BinarySchema        int                        `json:"binary_schema_version"`
	PlatformAuditOK     bool                       `json:"platform_audit_ok"`
	PlatformAuditEvents int64                      `json:"platform_audit_events"`
	PlatformAuditSeq    int64                      `json:"platform_audit_seq"`
	PlatformAuditHash   string                     `json:"platform_audit_hash,omitempty"`
	PlatformFindings    []string                   `json:"platform_findings,omitempty"`
	Networks            []NetworkStateVerification `json:"networks"`
	CommitmentsRoot     string                     `json:"commitments_root"`
	AllOK               bool                       `json:"all_ok"`
}

// CheckpointBundle is the portable JSON format for external checkpoints files.
type CheckpointBundle struct {
	SingleCheckpoints []statecommit.SignedStateCheckpoint `json:"single_checkpoints,omitempty"`
	QuorumCheckpoints []statecommit.QuorumStateCheckpoint `json:"quorum_checkpoints,omitempty"`
}

// CheckpointPubKeysBundle is the portable JSON format for trusted checkpoint
// signer public keys.
type CheckpointPubKeysBundle struct {
	Signers []CheckpointPubKeyEntry `json:"signers"`
}

// CheckpointPubKeyEntry pairs a signer_id with its canonical 64-hex Ed25519 key.
type CheckpointPubKeyEntry struct {
	SignerID  string `json:"signer_id"`
	PubKeyHex string `json:"pubkey_hex"`
}

// LoadCheckpointBundle reads and strictly parses a CheckpointBundle JSON file.
func LoadCheckpointBundle(path string) (*CheckpointBundle, error) {
	var b CheckpointBundle
	if err := readBoundedRegularJSON(path, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// LoadCheckpointPubKeysFile reads and validates trusted checkpoint Ed25519 keys.
func LoadCheckpointPubKeysFile(path string) ([]statecommit.QuorumSigner, error) {
	var b CheckpointPubKeysBundle
	if err := readBoundedRegularJSON(path, &b); err != nil {
		return nil, err
	}
	out := make([]statecommit.QuorumSigner, 0, len(b.Signers))
	for _, s := range b.Signers {
		pub, err := validateStrictPubKeyHex(s.PubKeyHex)
		if err != nil {
			return nil, fmt.Errorf("checkpoint signer %q: %w", s.SignerID, err)
		}
		if s.SignerID == "" {
			return nil, statecommit.ErrEmptySignerID
		}
		out = append(out, statecommit.QuorumSigner{SignerID: s.SignerID, PublicKey: pub})
	}
	return out, nil
}

// CheckpointDivergence records the comparison outcome between one authenticated
// external checkpoint and a candidate database's computed state.
type CheckpointDivergence struct {
	NetworkID              string `json:"network_id"`
	Kind                   string `json:"kind"`   // single or quorum
	Status                 string `json:"status"` // matched, advanced_verified, regressed, equivocated, missing_network, invalid_signature
	ExpectedLedgerSeq      int64  `json:"expected_ledger_seq"`
	ActualLedgerSeq        int64  `json:"actual_ledger_seq"`
	ExpectedAuditSeq       int64  `json:"expected_audit_seq"`
	ActualAuditSeq         int64  `json:"actual_audit_seq"`
	ExpectedCommitmentHash string `json:"expected_commitment_hash"`
	ActualCommitmentHash   string `json:"actual_commitment_hash,omitempty"`
	Detail                 string `json:"detail,omitempty"`
}

// VerifyRestoreOptions configures candidate backup verification against schema
// compatibility, SQLite integrity, double-entry ledger invariants, audit chains,
// and external Ed25519-signed checkpoints.
type VerifyRestoreOptions struct {
	InstanceID        string
	TargetDBID        string
	BackupSHA256      string
	SingleCheckpoints []statecommit.SignedStateCheckpoint
	QuorumCheckpoints []statecommit.QuorumStateCheckpoint
	CheckpointPubKeys []statecommit.QuorumSigner
	CheckpointQuorum  int
	AllowRollback     bool
	OverrideCeremony  *PortableRecoveryCeremony
	OperatorKeys      []OperatorSigningKey
	Now               time.Time
}

// CandidateVerificationResult details the outcome of verifying a candidate DB.
type CandidateVerificationResult struct {
	State                   *DBStateReport         `json:"state"`
	MigrationCompatible     bool                   `json:"migration_compatible"`
	CheckpointVerified      bool                   `json:"checkpoint_verified"`
	RollbackOverrideApplied bool                   `json:"rollback_override_applied"`
	OverrideCeremonyID      string                 `json:"override_ceremony_id,omitempty"`
	Divergences             []CheckpointDivergence `json:"divergences,omitempty"`
}

// AuthorizedRestoreOptions configures ExecuteAuthorizedRestore.
type AuthorizedRestoreOptions struct {
	BackupPath          string
	BackupEncryptionKey []byte
	TargetDBPath        string
	TargetDBID          string
	InstanceID          string
	Ceremony            *PortableRecoveryCeremony
	CeremonyDBPath      string
	OperatorKeys        []OperatorSigningKey
	SingleCheckpoints   []statecommit.SignedStateCheckpoint
	QuorumCheckpoints   []statecommit.QuorumStateCheckpoint
	CheckpointPubKeys   []statecommit.QuorumSigner
	CheckpointQuorum    int
	OperatorExecutor    string
	ReceiptPath         string
	Now                 time.Time
}

// RestoreReceipt is the attributable, privacy-safe record of an executed restore.
type RestoreReceipt struct {
	CeremonyID               string                 `json:"ceremony_id"`
	Operation                string                 `json:"operation"`
	NonceHex                 string                 `json:"nonce_hex"`
	VerifiedOperators        []string               `json:"verified_operators"`
	BackupSHA256             string                 `json:"backup_sha256"`
	EncryptedBackup          bool                   `json:"encrypted_backup"`
	TargetDBID               string                 `json:"target_db_id"`
	InstanceID               string                 `json:"instance_id"`
	ExecutedBy               string                 `json:"executed_by"`
	ExecutedAt               time.Time              `json:"executed_at"`
	LiveDBExisted            bool                   `json:"live_db_existed"`
	LiveDBTamperedDetected   bool                   `json:"live_db_tampered_detected"`
	LiveDBFindings           []string               `json:"live_db_findings,omitempty"`
	CandidateCommitmentsRoot string                 `json:"candidate_commitments_root"`
	RestoredCommitmentsRoot  string                 `json:"restored_commitments_root"`
	SchemaVersion            int                    `json:"schema_version"`
	BinarySchemaVersion      int                    `json:"binary_schema_version"`
	CheckpointVerified       bool                   `json:"checkpoint_verified"`
	RollbackOverrideApplied  bool                   `json:"rollback_override_applied"`
	Divergences              []CheckpointDivergence `json:"divergences,omitempty"`
}

// ComputeDBStateCommitments opens dbPath strictly read-only (mode=ro,
// trusted_schema=0, query_only=ON) and computes PRAGMA integrity_check,
// integrity.CheckLedger, integrity.CheckAudit, and canonical
// statecommit.StateCommitment for every network.
func ComputeDBStateCommitments(ctx context.Context, dbPath, instanceID string) (*DBStateReport, error) {
	if instanceID == "" {
		return nil, fmt.Errorf("%w: instance_id must not be empty", statecommit.ErrInvalidDomainContext)
	}
	ro, err := openReadOnlyDB(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = ro.Close() }()
	return computeDBStateCommitmentsRO(ctx, ro, dbPath, instanceID)
}

func computeDBStateCommitmentsRO(ctx context.Context, ro *readOnlyDB, dbPath, instanceID string) (*DBStateReport, error) {
	rep := &DBStateReport{
		DBPath:       dbPath,
		InstanceID:   instanceID,
		BinarySchema: store.SchemaVersion(),
		Networks:     []NetworkStateVerification{},
		AllOK:        true,
	}

	ic, icOK, err := ro.integrityCheck(ctx)
	if err != nil {
		return nil, err
	}
	rep.IntegrityCheck = ic
	rep.IntegrityOK = icOK
	if !icOK {
		rep.AllOK = false
		return rep, nil
	}

	applied, err := ro.appliedVersion(ctx)
	if err != nil {
		return nil, err
	}
	rep.SchemaVersion = applied

	hasAuditEvents, err := ro.tableExists(ctx, "audit_events")
	if err != nil {
		return nil, err
	}
	hasAuditHeads, err := ro.tableExists(ctx, "audit_heads")
	if err != nil {
		return nil, err
	}
	hasCreditChecks, err := ro.tableExists(ctx, "posting_credit_checks")
	if err != nil {
		return nil, err
	}
	opts := integrity.Options{
		LegacyAuditWithoutHead:           !hasAuditHeads,
		LegacyCreditLimitsWithoutWitness: !hasCreditChecks,
	}
	reader := &sqliteLedgerReader{ctx: ctx, ro: ro}

	if hasAuditEvents {
		paRep, err := integrity.CheckAudit(reader, "", opts)
		if err != nil {
			return nil, err
		}
		rep.PlatformAuditEvents = paRep.AuditEvents
		rep.PlatformFindings = paRep.Findings
		rep.PlatformAuditOK = len(paRep.Findings) == 0
		if !rep.PlatformAuditOK {
			rep.AllOK = false
		}
		var seq int64
		var hash string
		err = ro.conn.QueryRowContext(ctx, `SELECT seq, hash FROM audit_events WHERE network_id = '' ORDER BY seq DESC LIMIT 1`).Scan(&seq, &hash)
		if err == nil {
			rep.PlatformAuditSeq = seq
			rep.PlatformAuditHash = hash
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	} else {
		rep.PlatformAuditOK = true
	}

	hasNetworks, err := ro.tableExists(ctx, "networks")
	if err != nil {
		return nil, err
	}
	if !hasNetworks {
		rep.CommitmentsRoot = ComputeCommitmentsRoot(nil)
		return rep, nil
	}

	nets, err := listNetworksRO(ctx, ro)
	if err != nil {
		return nil, err
	}
	commitMap := make(map[string]*statecommit.StateCommitment, len(nets))
	for _, n := range nets {
		nv := NetworkStateVerification{
			NetworkID: n.ID,
			Slug:      n.Slug,
		}
		lrep, err := integrity.CheckLedger(reader, n.ID, opts)
		if err != nil {
			nv.Findings = append(nv.Findings, fmt.Sprintf("ledger check error: %v", err))
			rep.AllOK = false
			rep.Networks = append(rep.Networks, nv)
			continue
		}
		nv.LedgerSeq = lrep.LedgerSeq
		nv.AuditEvents = lrep.AuditEvents
		nv.Findings = append(nv.Findings, lrep.Findings...)

		snap, err := loadSnapshotInputRO(ctx, ro, instanceID, n.ID, lrep.LedgerSeq)
		if err != nil {
			nv.CommitmentError = err.Error()
			rep.AllOK = false
		} else {
			c, err := statecommit.BuildStateCommitment(snap)
			if err != nil {
				nv.CommitmentError = err.Error()
				rep.AllOK = false
			} else {
				nv.Commitment = c
				commitMap[n.ID] = c
			}
		}
		if len(nv.Findings) > 0 {
			rep.AllOK = false
		}
		rep.Networks = append(rep.Networks, nv)
	}
	rep.CommitmentsRoot = ComputeCommitmentsRoot(commitMap)
	return rep, nil
}

type netRef struct {
	ID   string
	Slug string
}

func listNetworksRO(ctx context.Context, ro *readOnlyDB) ([]netRef, error) {
	rows, err := ro.conn.QueryContext(ctx, `SELECT id, slug FROM networks ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []netRef
	for rows.Next() {
		var n netRef
		if err := rows.Scan(&n.ID, &n.Slug); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func loadSnapshotInputRO(ctx context.Context, ro *readOnlyDB, instanceID, netID string, ledgerSeq int64) (statecommit.LedgerSnapshotInput, error) {
	in := statecommit.LedgerSnapshotInput{
		Context: statecommit.DomainContext{
			ProtocolVersion: statecommit.ProtocolVersionV1,
			InstanceID:      instanceID,
			NetworkID:       netID,
		},
		LedgerSeq: ledgerSeq,
	}

	arows, err := ro.conn.QueryContext(ctx, `SELECT id, is_system, balance FROM accounts WHERE network_id = ? ORDER BY id`, netID)
	if err != nil {
		return in, err
	}
	for arows.Next() {
		var a statecommit.AccountState
		var isSys int
		if err := arows.Scan(&a.AccountID, &isSys, &a.Balance); err != nil {
			_ = arows.Close()
			return in, err
		}
		a.IsSystem = isSys == 1
		in.Accounts = append(in.Accounts, a)
	}
	if err := arows.Close(); err != nil {
		return in, err
	}
	if err := arows.Err(); err != nil {
		return in, err
	}

	erows, err := ro.conn.QueryContext(ctx, `SELECT id, tx_id, account_id, ledger_seq, amount, posted_at
		FROM entries WHERE network_id = ? ORDER BY ledger_seq, tx_id, id`, netID)
	if err != nil {
		return in, err
	}
	for erows.Next() {
		var e statecommit.EntryRecord
		if err := erows.Scan(&e.EntryID, &e.TxID, &e.AccountID, &e.LedgerSeq, &e.Amount, &e.PostedAtMs); err != nil {
			_ = erows.Close()
			return in, err
		}
		in.Entries = append(in.Entries, e)
	}
	if err := erows.Close(); err != nil {
		return in, err
	}
	if err := erows.Err(); err != nil {
		return in, err
	}

	aurows, err := ro.conn.QueryContext(ctx, `SELECT seq, hash FROM audit_events WHERE network_id = ? ORDER BY seq`, netID)
	if err != nil {
		return in, err
	}
	for aurows.Next() {
		var p statecommit.AuditAnchorPoint
		if err := aurows.Scan(&p.Seq, &p.Hash); err != nil {
			_ = aurows.Close()
			return in, err
		}
		in.Audit = append(in.Audit, p)
	}
	if err := aurows.Close(); err != nil {
		return in, err
	}
	if err := aurows.Err(); err != nil {
		return in, err
	}
	return in, nil
}

// VerifyBackupCandidateAgainstCheckpoints verifies schema forward-compatibility,
// PRAGMA integrity_check, exact double-entry conservation + credit witnesses +
// audit hash-chain continuity, and strict Ed25519 external StateCheckpoint
// parity or forward extension without history rewrites.
func VerifyBackupCandidateAgainstCheckpoints(ctx context.Context, stagedDBPath string, opts VerifyRestoreOptions) (*CandidateVerificationResult, error) {
	if opts.InstanceID == "" {
		return nil, fmt.Errorf("%w: instance_id must not be empty", statecommit.ErrInvalidDomainContext)
	}
	migRep, err := VerifyMigrationCompatibility(ctx, stagedDBPath)
	if err != nil {
		return nil, fmt.Errorf("%w: migration compatibility check failed: %w", ErrCandidateIntegrityFailed, err)
	}
	if !migRep.Compatible {
		return nil, fmt.Errorf("%w: schema incompatible (applied=%d known=%d newer=%v mismatches=%v)",
			ErrCandidateIntegrityFailed, migRep.Applied, migRep.Known, migRep.NewerThanBinary, migRep.Mismatches)
	}

	state, err := ComputeDBStateCommitments(ctx, stagedDBPath, opts.InstanceID)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCandidateIntegrityFailed, err)
	}
	if !state.IntegrityOK {
		return nil, fmt.Errorf("%w: PRAGMA integrity_check=%q", ErrCandidateIntegrityFailed, state.IntegrityCheck)
	}
	if !state.PlatformAuditOK {
		return nil, fmt.Errorf("%w: platform audit findings: %v", ErrCandidateIntegrityFailed, state.PlatformFindings)
	}
	if !state.AllOK {
		return nil, fmt.Errorf("%w: ledger or commitment verification failed for candidate database", ErrCandidateIntegrityFailed)
	}

	res := &CandidateVerificationResult{
		State:               state,
		MigrationCompatible: true,
	}

	totalCP := len(opts.SingleCheckpoints) + len(opts.QuorumCheckpoints)
	if totalCP == 0 {
		return res, nil
	}

	divs, hasProblem, err := verifyExternalCheckpoints(ctx, stagedDBPath, state, opts)
	res.Divergences = divs
	if err != nil {
		return res, err
	}
	if !hasProblem {
		res.CheckpointVerified = true
		return res, nil
	}

	// Refuse silent history rewrite or regression unless an explicit verified
	// 2-of-3 rollback_override or tamper_recovery ceremony is supplied.
	if !opts.AllowRollback || opts.OverrideCeremony == nil {
		return res, fmt.Errorf("%w: %v", ErrHistoryRollbackRefused, summarizeDivergences(divs))
	}
	if len(opts.OperatorKeys) == 0 {
		return res, fmt.Errorf("%w: operator keys required to verify rollback_override ceremony", ErrInsufficientQuorum)
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Unix(0, 0).UTC()
	}
	qv, err := VerifyCeremonyQuorum(opts.OverrideCeremony, opts.OperatorKeys, VerifyCeremonyExpectation{
		AllowedOperations: []string{OpRollbackOverride, OpTamperRecovery},
		BackupSHA256:      opts.BackupSHA256,
		TargetDBID:        opts.TargetDBID,
		MinQuorum:         DefaultRequiredQuorum,
	}, now)
	if err != nil {
		return res, fmt.Errorf("%w: override ceremony rejected: %w", ErrHistoryRollbackRefused, err)
	}
	res.RollbackOverrideApplied = true
	res.OverrideCeremonyID = qv.CeremonyID
	return res, nil
}

func verifyExternalCheckpoints(ctx context.Context, dbPath string, state *DBStateReport, opts VerifyRestoreOptions) ([]CheckpointDivergence, bool, error) {
	if len(opts.CheckpointPubKeys) == 0 {
		return nil, true, errors.New("recoveryapp: external checkpoints supplied without trusted checkpoint public keys")
	}

	singleVerifier := statecommit.NewMultiKeyCheckpointVerifier()
	for _, s := range opts.CheckpointPubKeys {
		if err := singleVerifier.TryInsert(s.SignerID, s.PublicKey); err != nil {
			return nil, true, err
		}
	}

	var quorumVerifier *statecommit.Ed25519QuorumVerifier
	if len(opts.QuorumCheckpoints) > 0 {
		qThresh := opts.CheckpointQuorum
		if qThresh <= 0 {
			qThresh = DefaultRequiredQuorum
		}
		var err error
		quorumVerifier, err = statecommit.NewEd25519QuorumVerifier(opts.CheckpointPubKeys, qThresh)
		if err != nil {
			return nil, true, err
		}
	}

	byNet := make(map[string]*statecommit.StateCommitment, len(state.Networks))
	for _, n := range state.Networks {
		if n.Commitment != nil {
			byNet[n.NetworkID] = n.Commitment
		}
	}

	ro, err := openReadOnlyDB(ctx, dbPath)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = ro.Close() }()

	divs := make([]CheckpointDivergence, 0, len(opts.SingleCheckpoints)+len(opts.QuorumCheckpoints))
	hasProblem := false

	checkOne := func(kind string, p statecommit.StateCheckpointPayload, sigErr error) {
		div := CheckpointDivergence{
			NetworkID:              p.Context.NetworkID,
			Kind:                   kind,
			ExpectedLedgerSeq:      p.LedgerSeq,
			ExpectedAuditSeq:       p.AuditSeq,
			ExpectedCommitmentHash: p.CommitmentHash,
		}
		if sigErr != nil {
			div.Status = "invalid_signature"
			div.Detail = sigErr.Error()
			divs = append(divs, div)
			hasProblem = true
			return
		}
		if err := statecommit.ValidateStateCheckpointInvariants(p); err != nil {
			div.Status = "invalid_signature"
			div.Detail = err.Error()
			divs = append(divs, div)
			hasProblem = true
			return
		}
		if p.Context.ProtocolVersion != statecommit.ProtocolVersionV1 || p.Context.InstanceID != opts.InstanceID {
			div.Status = "equivocated"
			div.Detail = fmt.Sprintf("domain context mismatch: got (%s,%s)", p.Context.ProtocolVersion, p.Context.InstanceID)
			divs = append(divs, div)
			hasProblem = true
			return
		}
		actual, ok := byNet[p.Context.NetworkID]
		if !ok {
			div.Status = "missing_network"
			div.Detail = "network absent from candidate database"
			divs = append(divs, div)
			hasProblem = true
			return
		}
		div.ActualLedgerSeq = actual.LedgerSeq
		div.ActualAuditSeq = actual.AuditSeq
		div.ActualCommitmentHash = actual.CommitmentHash

		switch {
		case actual.LedgerSeq < p.LedgerSeq || actual.AuditSeq < p.AuditSeq || actual.EntryCount < p.EntryCount:
			div.Status = "regressed"
			div.Detail = fmt.Sprintf("candidate regressed behind checkpoint (ledger %d<%d or audit %d<%d or entries %d<%d)",
				actual.LedgerSeq, p.LedgerSeq, actual.AuditSeq, p.AuditSeq, actual.EntryCount, p.EntryCount)
			hasProblem = true
		case actual.LedgerSeq == p.LedgerSeq && actual.AuditSeq == p.AuditSeq:
			if actual.AccountCount == p.AccountCount &&
				actual.EntryCount == p.EntryCount &&
				statecommit.EqualHexDigestConstantTime(actual.AuditHash, p.AuditHash) &&
				statecommit.EqualHexDigestConstantTime(actual.AccountsRoot, p.AccountsRoot) &&
				statecommit.EqualHexDigestConstantTime(actual.EntriesRoot, p.EntriesRoot) &&
				statecommit.EqualHexDigestConstantTime(actual.AuditRoot, p.AuditRoot) &&
				statecommit.EqualHexDigestConstantTime(actual.CommitmentHash, p.CommitmentHash) {
				div.Status = "matched"
			} else {
				div.Status = "equivocated"
				div.Detail = "commitment roots or hash differ at identical ledger_seq and audit_seq"
				hasProblem = true
			}
		default:
			// Candidate is ahead of checkpoint; verify prefix integrity so history
			// up to the checkpoint was NOT silently rewritten!
			if err := verifyForwardPrefixRO(ctx, ro, p); err != nil {
				div.Status = "equivocated"
				div.Detail = err.Error()
				hasProblem = true
			} else {
				div.Status = "advanced_verified"
			}
		}
		divs = append(divs, div)
	}

	for _, sc := range opts.SingleCheckpoints {
		checkOne("single", sc.Payload, singleVerifier.VerifyStateCheckpoint(sc))
	}
	for _, qc := range opts.QuorumCheckpoints {
		_, err := quorumVerifier.VerifyStateCheckpoint(qc)
		checkOne("quorum", qc.Payload, err)
	}

	// Signature failures fail immediately even if an override ceremony exists.
	for _, d := range divs {
		if d.Status == "invalid_signature" {
			return divs, true, fmt.Errorf("%w: %s", statecommit.ErrInvalidSignature, d.Detail)
		}
	}
	return divs, hasProblem, nil
}

func verifyForwardPrefixRO(ctx context.Context, ro *readOnlyDB, cp statecommit.StateCheckpointPayload) error {
	// Verify historical audit point at cp.AuditSeq matches cp.AuditHash.
	if cp.AuditSeq > 0 {
		var gotHash string
		err := ro.conn.QueryRowContext(ctx, `SELECT hash FROM audit_events WHERE network_id = ? AND seq = ?`,
			cp.Context.NetworkID, cp.AuditSeq).Scan(&gotHash)
		if err != nil {
			return fmt.Errorf("missing audit event at checkpoint seq %d: %w", cp.AuditSeq, err)
		}
		if !statecommit.EqualHexDigestConstantTime(gotHash, cp.AuditHash) {
			return fmt.Errorf("audit hash diverged at checkpoint seq %d", cp.AuditSeq)
		}
	}
	// Verify historical entries prefix [1..cp.LedgerSeq] matches cp.EntriesRoot.
	rows, err := ro.conn.QueryContext(ctx, `SELECT id, tx_id, account_id, ledger_seq, amount, posted_at
		FROM entries WHERE network_id = ? AND ledger_seq <= ? ORDER BY ledger_seq, tx_id, id`,
		cp.Context.NetworkID, cp.LedgerSeq)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var entries []statecommit.EntryRecord
	for rows.Next() {
		var e statecommit.EntryRecord
		if err := rows.Scan(&e.EntryID, &e.TxID, &e.AccountID, &e.LedgerSeq, &e.Amount, &e.PostedAtMs); err != nil {
			return err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if int64(len(entries)) != cp.EntryCount {
		return fmt.Errorf("historical entry count at ledger_seq<=%d is %d, checkpoint expects %d",
			cp.LedgerSeq, len(entries), cp.EntryCount)
	}
	slices.SortFunc(entries, func(a, b statecommit.EntryRecord) int {
		if c := cmp.Compare(a.LedgerSeq, b.LedgerSeq); c != 0 {
			return c
		}
		if c := cmp.Compare(a.TxID, b.TxID); c != 0 {
			return c
		}
		return cmp.Compare(a.EntryID, b.EntryID)
	})
	leaves := make([][32]byte, len(entries))
	for i, e := range entries {
		leaves[i] = statecommit.HashEntryLeaf(e)
	}
	root := statecommit.MerkleRoot(leaves)
	if !statecommit.EqualHexDigestConstantTime(hex.EncodeToString(root[:]), cp.EntriesRoot) {
		return fmt.Errorf("historical entries root diverged at checkpoint ledger_seq %d", cp.LedgerSeq)
	}
	return nil
}

func summarizeDivergences(divs []CheckpointDivergence) string {
	var out []string
	for _, d := range divs {
		if d.Status != "matched" && d.Status != "advanced_verified" {
			out = append(out, fmt.Sprintf("%s:%s(%s)", d.NetworkID, d.Status, d.Detail))
		}
	}
	return fmt.Sprintf("%v", out)
}

func hasInterruptedArtifacts(dbPath string) (bool, error) {
	candidates := []string{dbPath + restoreMarkerSuffix}
	for _, suffix := range restoreSidecars {
		candidates = append(candidates, dbPath+preSwapSuffix+suffix)
	}
	for _, c := range candidates {
		if _, err := os.Lstat(c); err == nil {
			return true, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

// ExecuteAuthorizedRestore enforces a valid 2-of-3 Ed25519 recovery ceremony
// bound to the backup's SHA-256 and target_db_id, decrypts (if CIRCBK1) into a
// private staging directory, verifies schema compatibility, SQLite integrity,
// exact double-entry ledger conservation, audit chain, and external checkpoints,
// and atomically swaps the verified DB into TargetDBPath with post-swap verification.
func ExecuteAuthorizedRestore(ctx context.Context, opts AuthorizedRestoreOptions) (*RestoreReceipt, error) {
	if opts.Ceremony == nil {
		return nil, fmt.Errorf("%w: restore requires a verified 2-of-3 recovery ceremony", ErrInsufficientQuorum)
	}
	if opts.BackupPath == "" || opts.TargetDBPath == "" || opts.TargetDBID == "" || opts.InstanceID == "" {
		return nil, errors.New("recoveryapp: backup path, target path, target_db_id, and instance_id are required")
	}
	executor, err := validateOperatorLabel(opts.OperatorExecutor)
	if err != nil {
		return nil, err
	}
	if len(opts.OperatorKeys) == 0 {
		return nil, fmt.Errorf("%w: trusted operator keys are required", ErrUnknownOperatorKey)
	}
	ts := time.UnixMilli(opts.Now.UTC().UnixMilli()).UTC()

	interrupted, err := hasInterruptedArtifacts(opts.TargetDBPath)
	if err != nil {
		return nil, err
	}
	if interrupted {
		return nil, fmt.Errorf("recoveryapp: interrupted restore detected for %s; run recovery-resume first", opts.TargetDBPath)
	}

	backupSHA, _, err := sha256RegularFile(opts.BackupPath)
	if err != nil {
		return nil, fmt.Errorf("recoveryapp: hash backup artifact: %w", err)
	}

	qv, err := VerifyCeremonyQuorum(opts.Ceremony, opts.OperatorKeys, VerifyCeremonyExpectation{
		AllowedOperations: []string{OpBackupRestore, OpTamperRecovery, OpRollbackOverride},
		BackupSHA256:      backupSHA,
		TargetDBID:        opts.TargetDBID,
		MinQuorum:         DefaultRequiredQuorum,
	}, ts)
	if err != nil {
		return nil, err
	}

	// Best-effort read-only check of existing live DB to detect tampering before swap.
	receipt := &RestoreReceipt{
		CeremonyID:        qv.CeremonyID,
		Operation:         qv.Operation,
		NonceHex:          qv.NonceHex,
		VerifiedOperators: qv.VerifiedOperators,
		BackupSHA256:      backupSHA,
		TargetDBID:        opts.TargetDBID,
		InstanceID:        opts.InstanceID,
		ExecutedBy:        executor,
		ExecutedAt:        ts,
	}
	if _, err := os.Lstat(opts.TargetDBPath); err == nil {
		receipt.LiveDBExisted = true
		liveState, lerr := ComputeDBStateCommitments(ctx, opts.TargetDBPath, opts.InstanceID)
		if lerr != nil {
			receipt.LiveDBTamperedDetected = true
			receipt.LiveDBFindings = append(receipt.LiveDBFindings, fmt.Sprintf("live DB inspection error: %v", lerr))
		} else if !liveState.AllOK {
			receipt.LiveDBTamperedDetected = true
			if !liveState.IntegrityOK {
				receipt.LiveDBFindings = append(receipt.LiveDBFindings, "PRAGMA integrity_check: "+liveState.IntegrityCheck)
			}
			receipt.LiveDBFindings = append(receipt.LiveDBFindings, liveState.PlatformFindings...)
			for _, n := range liveState.Networks {
				receipt.LiveDBFindings = append(receipt.LiveDBFindings, n.Findings...)
				if n.CommitmentError != "" {
					receipt.LiveDBFindings = append(receipt.LiveDBFindings, n.NetworkID+": "+n.CommitmentError)
				}
			}
		} else if len(opts.SingleCheckpoints)+len(opts.QuorumCheckpoints) > 0 {
			liveDivs, hasProblem, cerr := verifyExternalCheckpoints(ctx, opts.TargetDBPath, liveState, VerifyRestoreOptions{
				InstanceID:        opts.InstanceID,
				SingleCheckpoints: opts.SingleCheckpoints,
				QuorumCheckpoints: opts.QuorumCheckpoints,
				CheckpointPubKeys: opts.CheckpointPubKeys,
				CheckpointQuorum:  opts.CheckpointQuorum,
			})
			if cerr != nil || hasProblem {
				receipt.LiveDBTamperedDetected = true
				receipt.LiveDBFindings = append(receipt.LiveDBFindings, "live DB diverges from external checkpoint: "+summarizeDivergences(liveDivs))
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	targetDir := filepath.Dir(opts.TargetDBPath)
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		return nil, err
	}
	stageDir, err := os.MkdirTemp(targetDir, ".circula-recovery-stage-*")
	if err != nil {
		return nil, err
	}
	defer secureRemoveDir(stageDir)
	stagedDB := filepath.Join(stageDir, "candidate.db")

	if IsEncryptedBackup(opts.BackupPath) {
		receipt.EncryptedBackup = true
		if len(opts.BackupEncryptionKey) == 0 {
			return nil, errors.New("recoveryapp: backup is CIRCBK1 encrypted but no backup encryption key was supplied")
		}
		if _, _, err := DecryptCIRCBK1File(ctx, opts.BackupPath, stagedDB, opts.BackupEncryptionKey); err != nil {
			return nil, err
		}
	} else {
		if err := copyFileSyncExclusive(opts.BackupPath, stagedDB); err != nil {
			return nil, err
		}
	}

	// Verify candidate backup BEFORE touching the live database.
	allowRollback := qv.Operation == OpRollbackOverride
	candRes, err := VerifyBackupCandidateAgainstCheckpoints(ctx, stagedDB, VerifyRestoreOptions{
		InstanceID:        opts.InstanceID,
		TargetDBID:        opts.TargetDBID,
		BackupSHA256:      backupSHA,
		SingleCheckpoints: opts.SingleCheckpoints,
		QuorumCheckpoints: opts.QuorumCheckpoints,
		CheckpointPubKeys: opts.CheckpointPubKeys,
		CheckpointQuorum:  opts.CheckpointQuorum,
		AllowRollback:     allowRollback,
		OverrideCeremony:  opts.Ceremony,
		OperatorKeys:      opts.OperatorKeys,
		Now:               ts,
	})
	if err != nil {
		return nil, err
	}
	if opts.Ceremony.Ceremony.ExpectedCheckpointRoot != "" &&
		!statecommit.EqualHexDigestConstantTime(candRes.State.CommitmentsRoot, opts.Ceremony.Ceremony.ExpectedCheckpointRoot) {
		return nil, fmt.Errorf("%w: candidate commitments_root %s != ceremony expected_checkpoint_root %s",
			ErrCheckpointMismatch, candRes.State.CommitmentsRoot, opts.Ceremony.Ceremony.ExpectedCheckpointRoot)
	}

	// If an external ceremony DB is configured (distinct from TargetDBPath),
	// check & record execution nonce BEFORE completing swap so replay fails closed.
	var ceremonyDB *store.SQLite
	if opts.CeremonyDBPath != "" && filepath.Clean(opts.CeremonyDBPath) != filepath.Clean(opts.TargetDBPath) {
		ceremonyDB, err = store.Open(ctx, opts.CeremonyDBPath)
		if err != nil {
			return nil, fmt.Errorf("recoveryapp: open ceremony DB: %w", err)
		}
		defer func() { _ = ceremonyDB.Close() }()
		if err := recordExecutedInDB(ctx, ceremonyDB.DB(), opts.Ceremony, qv.VerifiedOperators, executor, ts); err != nil {
			return nil, err
		}
	}

	// Atomic temp+fsync+marker+rename swap preserving .pre-restore-swap until post-swap verification passes.
	if err := atomicSwapDB(ctx, opts.TargetDBPath, stagedDB, receipt.LiveDBExisted, func() error {
		post, perr := ComputeDBStateCommitments(ctx, opts.TargetDBPath, opts.InstanceID)
		if perr != nil {
			return perr
		}
		if !post.AllOK || !post.IntegrityOK || !post.PlatformAuditOK {
			return fmt.Errorf("%w: post-swap verification failed", ErrCandidateIntegrityFailed)
		}
		if !statecommit.EqualHexDigestConstantTime(post.CommitmentsRoot, candRes.State.CommitmentsRoot) {
			return fmt.Errorf("%w: post-swap commitments_root mismatch", ErrCheckpointMismatch)
		}
		receipt.RestoredCommitmentsRoot = post.CommitmentsRoot
		return nil
	}); err != nil {
		return nil, err
	}

	receipt.CandidateCommitmentsRoot = candRes.State.CommitmentsRoot
	receipt.SchemaVersion = candRes.State.SchemaVersion
	receipt.BinarySchemaVersion = candRes.State.BinarySchema
	receipt.CheckpointVerified = candRes.CheckpointVerified
	receipt.RollbackOverrideApplied = candRes.RollbackOverrideApplied
	receipt.Divergences = candRes.Divergences

	if opts.ReceiptPath != "" {
		if err := writeAtomicPrivateJSON(opts.ReceiptPath, receipt); err != nil {
			return receipt, fmt.Errorf("recoveryapp: restore succeeded but failed writing receipt: %w", err)
		}
	}
	return receipt, nil
}

func recordExecutedInDB(ctx context.Context, db *sql.DB, bundle *PortableRecoveryCeremony, verifiedOps []string, executor string, ts time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := recordExecutedCeremonyTx(ctx, tx, bundle, verifiedOps, executor, ts); err != nil {
		return err
	}
	return tx.Commit()
}

type restoreMarkerFile struct {
	Version     int    `json:"version"`
	Database    string `json:"database"`
	Staged      string `json:"staged"`
	Previous    string `json:"previous"`
	HadDatabase bool   `json:"had_database"`
}

func writeSwapMarker(dbPath, stagedPath string, hadDB bool) error {
	target, _ := filepath.Abs(dbPath)
	staged, _ := filepath.Abs(stagedPath)
	b, err := json.MarshalIndent(restoreMarkerFile{
		Version:     1,
		Database:    target,
		Staged:      staged,
		Previous:    target + preSwapSuffix,
		HadDatabase: hadDB,
	}, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(dbPath+restoreMarkerSuffix, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(append(b, '\n'))
	if werr == nil {
		werr = f.Sync()
	}
	if err := errors.Join(werr, f.Close()); err != nil {
		return err
	}
	return syncDirPath(filepath.Dir(dbPath))
}

func atomicSwapDB(ctx context.Context, targetPath, stagedPath string, hadDB bool, postVerify func() error) error {
	_ = ctx
	if err := syncRegularFile(stagedPath); err != nil {
		return fmt.Errorf("recoveryapp: sync staged db: %w", err)
	}
	if err := writeSwapMarker(targetPath, stagedPath, hadDB); err != nil {
		return fmt.Errorf("recoveryapp: write restore marker: %w", err)
	}
	aside := targetPath + preSwapSuffix
	var moved []string
	installed := false
	rollback := func(cause error) error {
		if installed {
			for _, suffix := range restoreSidecars {
				if err := os.Remove(targetPath + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return errors.Join(cause, err)
				}
			}
		}
		for _, suffix := range moved {
			if err := os.Rename(aside+suffix, targetPath+suffix); err != nil {
				return errors.Join(cause, err)
			}
		}
		_ = syncDirPath(filepath.Dir(targetPath))
		if err := os.Remove(targetPath + restoreMarkerSuffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return errors.Join(cause, err)
		}
		_ = syncDirPath(filepath.Dir(targetPath))
		return fmt.Errorf("%w (rolled back to previous database)", cause)
	}
	if hadDB {
		for _, suffix := range restoreSidecars {
			err := os.Rename(targetPath+suffix, aside+suffix)
			if err != nil {
				if suffix != "" && errors.Is(err, fs.ErrNotExist) {
					continue
				}
				return rollback(fmt.Errorf("recoveryapp: move live db aside: %w", err))
			}
			moved = append(moved, suffix)
			_ = syncDirPath(filepath.Dir(targetPath))
		}
	}
	if err := os.Rename(stagedPath, targetPath); err != nil {
		return rollback(fmt.Errorf("recoveryapp: install staged db: %w", err))
	}
	installed = true
	_ = syncDirPath(filepath.Dir(targetPath))
	if err := postVerify(); err != nil {
		return rollback(err)
	}
	if err := syncRegularFile(targetPath); err != nil {
		return rollback(err)
	}
	if hadDB {
		for _, suffix := range restoreSidecars {
			if err := os.Remove(aside + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		_ = syncDirPath(filepath.Dir(targetPath))
	}
	if err := os.Remove(targetPath + restoreMarkerSuffix); err != nil {
		return fmt.Errorf("recoveryapp: remove restore marker: %w", err)
	}
	return syncDirPath(filepath.Dir(targetPath))
}
