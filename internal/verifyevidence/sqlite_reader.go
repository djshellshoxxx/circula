package verifyevidence

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	_ "modernc.org/sqlite" // pure-Go SQLite driver (already a direct dependency in go.mod)
)

// sqliteURIEscaper matches internal/store/uri.go: percent-encodes '?', '#', '%'
// so SQLite URI query pragmas cannot be hijacked by special filename characters.
var sqliteURIEscaper = strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23")

// SQLiteSnapshotData holds all read-only data extracted from a Circula SQLite
// database snapshot for a single network scope.
type SQLiteSnapshotData struct {
	DBPath         string
	DBSHA256       string
	DBID           string
	NetworkID      string
	NetworkSlug    string
	NetworkStatus  string
	Snapshot       LedgerSnapshot
	AdminEvidence  AdminTransitionEvidence
	StateInput     statecommit.LedgerSnapshotInput
	AllAuditEvents []AuditEventSnapshot
	RowAnomalies   []VerificationFailure
}

// SQLiteVerifyOptions configures strictly read-only offline verification of a
// copied Circula SQLite database file.
type SQLiteVerifyOptions struct {
	NetworkID      string
	InstanceID     string
	CheckAdmin     bool
	EmitCommitment bool
	AnchorJSON     []byte
	AnchorHMACKey  []byte
	Checkpoints    []CheckpointObservation
	SigVerifier    CheckpointSignatureVerifier
}

func sqliteReadOnlyDSN(dbPath string) string {
	return "file:" + sqliteURIEscaper.Replace(dbPath) + "?mode=ro&_pragma=query_only(ON)&_pragma=trusted_schema(0)"
}

// hashRegularNonSymlinkFile enforces regular-file non-symlink safety and
// computes the streaming SHA-256 hex digest of path without mutating it.
func hashRegularNonSymlinkFile(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("sqlite database path is required")
	}
	linfo, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("stat %s: %w", filepath.Base(path), err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%s must not be a symlink", filepath.Base(path))
	}
	if !linfo.Mode().IsRegular() {
		return "", fmt.Errorf("%s must be a regular file", filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", filepath.Base(path), err)
	}
	defer func() { _ = f.Close() }()

	finfo, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("fstat %s: %w", filepath.Base(path), err)
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		return "", fmt.Errorf("%s changed during open or is not a regular file", filepath.Base(path))
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash %s: %w", filepath.Base(path), err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// LoadSQLiteSnapshot opens dbPath strictly read-only (mode=ro, query_only=ON,
// trusted_schema=0), never creates a database file or runs migrations, and
// extracts LedgerSnapshot, AdminTransitionEvidence, statecommit.LedgerSnapshotInput,
// CPS-013 §4.1 DBID, and all-scope audit events for networkID.
func LoadSQLiteSnapshot(dbPath string, networkID string) (*SQLiteSnapshotData, error) {
	if strings.TrimSpace(networkID) == "" {
		return nil, fmt.Errorf("network_id is required")
	}
	dbHash, err := hashRegularNonSymlinkFile(dbPath)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", sqliteReadOnlyDSN(dbPath))
	if err != nil {
		return nil, fmt.Errorf("open sqlite read-only: %w", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)

	ctx := context.Background()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("begin read-only snapshot transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	tables, err := loadSQLiteTableSet(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("inspect sqlite schema: %w", err)
	}
	for _, req := range []string{
		"networks", "network_policies", "accounts", "transactions",
		"entries", "audit_events", "audit_subjects", "members", "role_assignments",
	} {
		if !tables[req] {
			return nil, fmt.Errorf("sqlite database is missing required table %q", req)
		}
	}

	out := &SQLiteSnapshotData{
		DBPath:    dbPath,
		DBSHA256:  dbHash,
		NetworkID: networkID,
		Snapshot: LedgerSnapshot{
			SchemaVersion:                    EvidenceSchemaVersion,
			NetworkID:                        networkID,
			LegacyAuditWithoutHead:           !tables["audit_heads"],
			LegacyCreditLimitsWithoutWitness: !tables["posting_credit_checks"],
		},
		AdminEvidence: AdminTransitionEvidence{
			SchemaVersion: EvidenceSchemaVersion,
			NetworkID:     networkID,
		},
	}

	// 1. Network row.
	var netID, slug, status string
	var ledgerSeq int64
	err = tx.QueryRowContext(ctx, `SELECT id, slug, status, ledger_seq FROM networks WHERE id = ?`, networkID).
		Scan(&netID, &slug, &status, &ledgerSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("network %q not found in sqlite database", networkID)
	}
	if err != nil {
		return nil, fmt.Errorf("query network %q: %w", networkID, err)
	}
	out.NetworkSlug = slug
	out.NetworkStatus = status
	out.Snapshot.NetworkLedgerSeq = ledgerSeq

	// 2. DBID per CPS-013 §4.1: hex(SHA-256("circula-db-id:" || first_audit_id)[:8]).
	var firstAuditID string
	err = tx.QueryRowContext(ctx, `SELECT id FROM audit_events ORDER BY occurred_at, network_id, seq LIMIT 1`).Scan(&firstAuditID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("query first audit event for db_id: %w", err)
	}
	if firstAuditID != "" {
		sum := sha256.Sum256([]byte("circula-db-id:" + firstAuditID))
		out.DBID = hex.EncodeToString(sum[:8])
	}

	// 3. Policies (network_policies).
	type rawPolicyRow struct {
		version     int
		changedBy   string
		reason      string
		effectiveAt int64
		policy      domain.Policy
	}
	var rawPolicies []rawPolicyRow
	polRows, err := tx.QueryContext(ctx, `SELECT version, policy_json, changed_by, reason, effective_at
		FROM network_policies WHERE network_id = ? ORDER BY version`, networkID)
	if err != nil {
		return nil, fmt.Errorf("query network_policies: %w", err)
	}
	for polRows.Next() {
		var ver64, eff int64
		var pJSON, changedBy, reason string
		if err := polRows.Scan(&ver64, &pJSON, &changedBy, &reason, &eff); err != nil {
			_ = polRows.Close()
			return nil, fmt.Errorf("scan network_policies: %w", err)
		}
		if ver64 < 0 || ver64 > math.MaxInt {
			out.RowAnomalies = append(out.RowAnomalies, VerificationFailure{
				Code: ErrAdminPolicyViolation, Category: "policy", Severity: "critical",
				Scope: scopeLabel(networkID), EntityType: "policy", EntityID: fmt.Sprintf("v%d", ver64),
				Invariant: "DOM-030", Message: fmt.Sprintf("policy version %d outside valid int range", ver64),
			})
			continue
		}
		ver := int(ver64)
		pol, err := decodePolicyJSONStrictObject(pJSON)
		if err != nil {
			out.RowAnomalies = append(out.RowAnomalies, VerificationFailure{
				Code: ErrAdminPolicyViolation, Category: "policy", Severity: "critical",
				Scope: scopeLabel(networkID), EntityType: "policy", EntityID: fmt.Sprintf("v%d", ver),
				Invariant: "DOM-030", Message: fmt.Sprintf("policy v%d has invalid policy_json: %v", ver, err),
			})
			continue
		}
		if ver > out.Snapshot.PolicyVersion {
			out.Snapshot.PolicyVersion = ver
		}
		out.Snapshot.Policies = append(out.Snapshot.Policies, PolicySnapshot{
			Version:              ver,
			Decimals:             pol.Decimals,
			DefaultCreditLimit:   pol.DefaultCreditLimit,
			MaxTxAmount:          pol.MaxTxAmount,
			SignupGrant:          pol.SignupGrant,
			DualControlThreshold: pol.DualControlThreshold,
			EffectiveAtUnixMs:    eff,
		})
		rawPolicies = append(rawPolicies, rawPolicyRow{
			version: ver, changedBy: changedBy, reason: reason, effectiveAt: eff, policy: pol,
		})
	}
	if err := polRows.Err(); err != nil {
		_ = polRows.Close()
		return nil, fmt.Errorf("iterate network_policies: %w", err)
	}
	if err := polRows.Close(); err != nil {
		return nil, fmt.Errorf("close network_policies: %w", err)
	}

	// 4. Accounts.
	accountToMember := make(map[string]string)
	acctRows, err := tx.QueryContext(ctx, `SELECT id, network_id, COALESCE(member_id,''), is_system, balance,
		limit_override, limit_override_until
		FROM accounts WHERE network_id = ? ORDER BY id`, networkID)
	if err != nil {
		return nil, fmt.Errorf("query accounts: %w", err)
	}
	for acctRows.Next() {
		var id, acctNet, memberID string
		var isSys, balance int64
		var limOver, limUntil sql.NullInt64
		if err := acctRows.Scan(&id, &acctNet, &memberID, &isSys, &balance, &limOver, &limUntil); err != nil {
			_ = acctRows.Close()
			return nil, fmt.Errorf("scan accounts: %w", err)
		}
		if isSys != 0 && isSys != 1 {
			out.RowAnomalies = append(out.RowAnomalies, VerificationFailure{
				Code: ErrSystemAccountViolation, Category: "ledger", Severity: "critical",
				Scope: scopeLabel(networkID), EntityType: "account", EntityID: id,
				Invariant: "DOM-026", Message: fmt.Sprintf("account %s has invalid is_system value %d", id, isSys),
			})
		}
		acct := AccountSnapshot{
			ID:                       id,
			NetworkID:                acctNet,
			MemberID:                 memberID,
			IsSystem:                 isSys == 1,
			Balance:                  balance,
			LimitOverride:            nullInt64Ptr(limOver),
			LimitOverrideUntilUnixMs: nullInt64Ptr(limUntil),
		}
		out.Snapshot.Accounts = append(out.Snapshot.Accounts, acct)
		out.StateInput.Accounts = append(out.StateInput.Accounts, statecommit.AccountState{
			AccountID: id,
			IsSystem:  isSys == 1,
			Balance:   balance,
		})
		if memberID != "" {
			accountToMember[id] = memberID
		}
	}
	if err := acctRows.Err(); err != nil {
		_ = acctRows.Close()
		return nil, fmt.Errorf("iterate accounts: %w", err)
	}
	if err := acctRows.Close(); err != nil {
		return nil, fmt.Errorf("close accounts: %w", err)
	}

	// 5. Transactions.
	type txMeta struct {
		snap       TransactionSnapshot
		createdBy  string
		acceptedBy string
	}
	txMetaByID := make(map[string]txMeta)
	txRows, err := tx.QueryContext(ctx, `SELECT id, network_id, kind, status, payer_account_id, payee_account_id, amount,
		COALESCE(original_tx_id,''), COALESCE(created_by,''), COALESCE(accepted_by,''),
		reversed_total, completed_at, COALESCE(ledger_seq,0)
		FROM transactions WHERE network_id = ? ORDER BY id`, networkID)
	if err != nil {
		return nil, fmt.Errorf("query transactions: %w", err)
	}
	for txRows.Next() {
		var ts TransactionSnapshot
		var createdBy, acceptedBy string
		var completedAt sql.NullInt64
		if err := txRows.Scan(&ts.ID, &ts.NetworkID, &ts.Kind, &ts.Status, &ts.PayerAccountID, &ts.PayeeAccountID,
			&ts.Amount, &ts.OriginalTxID, &createdBy, &acceptedBy, &ts.ReversedTotal, &completedAt, &ts.LedgerSeq); err != nil {
			_ = txRows.Close()
			return nil, fmt.Errorf("scan transactions: %w", err)
		}
		ts.CompletedAtUnixMs = nullInt64Ptr(completedAt)
		out.Snapshot.Transactions = append(out.Snapshot.Transactions, ts)
		txMetaByID[ts.ID] = txMeta{snap: ts, createdBy: createdBy, acceptedBy: acceptedBy}
	}
	if err := txRows.Err(); err != nil {
		_ = txRows.Close()
		return nil, fmt.Errorf("iterate transactions: %w", err)
	}
	if err := txRows.Close(); err != nil {
		return nil, fmt.Errorf("close transactions: %w", err)
	}

	// 6. Entries (include any entry referencing this network OR accounts/txs of this network
	// so cross-network entry injection is detected in both directions).
	entryPostedAtByTx := make(map[string]int64)
	entRows, err := tx.QueryContext(ctx, `SELECT id, network_id, tx_id, account_id, amount, ledger_seq, posted_at
		FROM entries
		WHERE network_id = ?
		   OR account_id IN (SELECT id FROM accounts WHERE network_id = ?)
		   OR tx_id IN (SELECT id FROM transactions WHERE network_id = ?)
		ORDER BY ledger_seq, id`, networkID, networkID, networkID)
	if err != nil {
		return nil, fmt.Errorf("query entries: %w", err)
	}
	for entRows.Next() {
		var e EntrySnapshot
		if err := entRows.Scan(&e.ID, &e.NetworkID, &e.TxID, &e.AccountID, &e.Amount, &e.LedgerSeq, &e.PostedAtUnixMs); err != nil {
			_ = entRows.Close()
			return nil, fmt.Errorf("scan entries: %w", err)
		}
		out.Snapshot.Entries = append(out.Snapshot.Entries, e)
		out.StateInput.Entries = append(out.StateInput.Entries, statecommit.EntryRecord{
			EntryID:    e.ID,
			TxID:       e.TxID,
			AccountID:  e.AccountID,
			LedgerSeq:  e.LedgerSeq,
			Amount:     e.Amount,
			PostedAtMs: e.PostedAtUnixMs,
		})
		if _, exists := entryPostedAtByTx[e.TxID]; !exists {
			entryPostedAtByTx[e.TxID] = e.PostedAtUnixMs
		}
	}
	if err := entRows.Err(); err != nil {
		_ = entRows.Close()
		return nil, fmt.Errorf("iterate entries: %w", err)
	}
	if err := entRows.Close(); err != nil {
		return nil, fmt.Errorf("close entries: %w", err)
	}

	// 7. Credit-limit witnesses (posting_credit_checks).
	if tables["posting_credit_checks"] {
		wRows, err := tx.QueryContext(ctx, `SELECT entry_id, network_id, legacy_unverified, checked_at, policy_version,
			balance_before, is_system, limit_override, limit_override_until, effective_limit
			FROM posting_credit_checks
			WHERE network_id = ?
			   OR entry_id IN (SELECT id FROM entries WHERE network_id = ?)
			ORDER BY entry_id`, networkID, networkID)
		if err != nil {
			return nil, fmt.Errorf("query posting_credit_checks: %w", err)
		}
		for wRows.Next() {
			var entryID, wNetID string
			var legacy, checked, polVer, balBefore, isSys, limOver, limUntil, effLim sql.NullInt64
			if err := wRows.Scan(&entryID, &wNetID, &legacy, &checked, &polVer, &balBefore, &isSys, &limOver, &limUntil, &effLim); err != nil {
				_ = wRows.Close()
				return nil, fmt.Errorf("scan posting_credit_checks: %w", err)
			}
			w := CreditWitnessSnapshot{
				EntryID:                  entryID,
				NetworkID:                wNetID,
				CheckedAtUnixMs:          nullInt64Ptr(checked),
				BalanceBefore:            nullInt64Ptr(balBefore),
				LimitOverride:            nullInt64Ptr(limOver),
				LimitOverrideUntilUnixMs: nullInt64Ptr(limUntil),
				EffectiveLimit:           nullInt64Ptr(effLim),
			}
			if !legacy.Valid || (legacy.Int64 != 0 && legacy.Int64 != 1) {
				out.RowAnomalies = append(out.RowAnomalies, VerificationFailure{
					Code: ErrCreditWitnessInvalid, Category: "ledger", Severity: "critical",
					Scope: scopeLabel(networkID), EntityType: "credit_witness", EntityID: entryID,
					Invariant: "LED-5", Message: fmt.Sprintf("credit witness for %s has invalid legacy_unverified value", entryID),
				})
			} else {
				w.LegacyUnverified = legacy.Int64 == 1
			}
			if polVer.Valid {
				if polVer.Int64 < 0 || polVer.Int64 > math.MaxInt {
					out.RowAnomalies = append(out.RowAnomalies, VerificationFailure{
						Code: ErrCreditWitnessInvalid, Category: "ledger", Severity: "critical",
						Scope: scopeLabel(networkID), EntityType: "credit_witness", EntityID: entryID,
						Invariant: "LED-5", Message: fmt.Sprintf("credit witness for %s has out-of-range policy_version %d", entryID, polVer.Int64),
					})
				} else {
					v := int(polVer.Int64)
					w.PolicyVersion = &v
				}
			}
			if isSys.Valid {
				if isSys.Int64 != 0 && isSys.Int64 != 1 {
					out.RowAnomalies = append(out.RowAnomalies, VerificationFailure{
						Code: ErrCreditWitnessInvalid, Category: "ledger", Severity: "critical",
						Scope: scopeLabel(networkID), EntityType: "credit_witness", EntityID: entryID,
						Invariant: "LED-5", Message: fmt.Sprintf("credit witness for %s has invalid is_system %d", entryID, isSys.Int64),
					})
				} else {
					b := isSys.Int64 == 1
					w.IsSystem = &b
				}
			}
			out.Snapshot.CreditWitnesses = append(out.Snapshot.CreditWitnesses, w)
		}
		if err := wRows.Err(); err != nil {
			_ = wRows.Close()
			return nil, fmt.Errorf("iterate posting_credit_checks: %w", err)
		}
		if err := wRows.Close(); err != nil {
			return nil, fmt.Errorf("close posting_credit_checks: %w", err)
		}
	}

	// 8. Audit events + audit_subjects for networkID.
	auditIdx := make(map[string]int)
	aRows, err := tx.QueryContext(ctx, `SELECT id, network_id, seq, occurred_at, actor_type, actor_id, action,
		target_type, target_id, request_id, idem_ref, summary_before, summary_after, reason, prev_hash, hash
		FROM audit_events WHERE network_id = ? ORDER BY seq, id`, networkID)
	if err != nil {
		return nil, fmt.Errorf("query audit_events: %w", err)
	}
	for aRows.Next() {
		var ev AuditEventSnapshot
		if err := aRows.Scan(&ev.ID, &ev.NetworkID, &ev.Seq, &ev.OccurredAtUnixMs, &ev.ActorType, &ev.ActorID,
			&ev.Action, &ev.TargetType, &ev.TargetID, &ev.RequestID, &ev.IdemRef, &ev.SummaryBefore,
			&ev.SummaryAfter, &ev.Reason, &ev.PrevHash, &ev.Hash); err != nil {
			_ = aRows.Close()
			return nil, fmt.Errorf("scan audit_events: %w", err)
		}
		auditIdx[ev.ID] = len(out.Snapshot.AuditEvents)
		out.Snapshot.AuditEvents = append(out.Snapshot.AuditEvents, ev)
		out.StateInput.Audit = append(out.StateInput.Audit, statecommit.AuditAnchorPoint{
			Seq:  ev.Seq,
			Hash: ev.Hash,
		})
	}
	if err := aRows.Err(); err != nil {
		_ = aRows.Close()
		return nil, fmt.Errorf("iterate audit_events: %w", err)
	}
	if err := aRows.Close(); err != nil {
		return nil, fmt.Errorf("close audit_events: %w", err)
	}

	if len(out.Snapshot.AuditEvents) > 0 {
		sRows, err := tx.QueryContext(ctx, `SELECT audit_id, member_id FROM audit_subjects
			WHERE audit_id IN (SELECT id FROM audit_events WHERE network_id = ?)
			ORDER BY audit_id, member_id`, networkID)
		if err != nil {
			return nil, fmt.Errorf("query audit_subjects: %w", err)
		}
		for sRows.Next() {
			var aid, mid string
			if err := sRows.Scan(&aid, &mid); err != nil {
				_ = sRows.Close()
				return nil, fmt.Errorf("scan audit_subjects: %w", err)
			}
			if idx, ok := auditIdx[aid]; ok {
				out.Snapshot.AuditEvents[idx].SubjectIDs = append(out.Snapshot.AuditEvents[idx].SubjectIDs, mid)
			}
		}
		if err := sRows.Err(); err != nil {
			_ = sRows.Close()
			return nil, fmt.Errorf("iterate audit_subjects: %w", err)
		}
		if err := sRows.Close(); err != nil {
			return nil, fmt.Errorf("close audit_subjects: %w", err)
		}
	}

	// 9. Audit head (audit_heads) for networkID.
	if tables["audit_heads"] {
		var hNet, hHash string
		var hSeq int64
		err = tx.QueryRowContext(ctx, `SELECT network_id, seq, hash FROM audit_heads WHERE network_id = ?`, networkID).
			Scan(&hNet, &hSeq, &hHash)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("query audit_heads: %w", err)
		}
		if err == nil {
			out.Snapshot.AuditHead = &AuditHeadSnapshot{NetworkID: hNet, Seq: hSeq, Hash: hHash}
		}
	}

	// 10. All-scope audit events (lightweight fields for audit-anchor v2 and multi-scope checkpoints).
	allRows, err := tx.QueryContext(ctx, `SELECT id, network_id, seq, occurred_at, hash
		FROM audit_events ORDER BY network_id, seq, id`)
	if err != nil {
		return nil, fmt.Errorf("query all audit_events: %w", err)
	}
	for allRows.Next() {
		var ev AuditEventSnapshot
		if err := allRows.Scan(&ev.ID, &ev.NetworkID, &ev.Seq, &ev.OccurredAtUnixMs, &ev.Hash); err != nil {
			_ = allRows.Close()
			return nil, fmt.Errorf("scan all audit_events: %w", err)
		}
		out.AllAuditEvents = append(out.AllAuditEvents, ev)
	}
	if err := allRows.Err(); err != nil {
		_ = allRows.Close()
		return nil, fmt.Errorf("iterate all audit_events: %w", err)
	}
	if err := allRows.Close(); err != nil {
		return nil, fmt.Errorf("close all audit_events: %w", err)
	}

	// 11. Build StateCommitment input context.
	instanceID := out.DBID
	if instanceID == "" {
		instanceID = "circula-db-empty"
	}
	out.StateInput.Context = statecommit.DomainContext{
		ProtocolVersion: statecommit.ProtocolVersionV1,
		InstanceID:      instanceID,
		NetworkID:       networkID,
	}
	out.StateInput.LedgerSeq = out.Snapshot.NetworkLedgerSeq

	// 12. Build AdminTransitionEvidence from governance tables.
	if err := populateAdminTransitionEvidence(ctx, tx, networkID, tables, out, rawPolicies, accountToMember, txMetaByID, entryPostedAtByTx); err != nil {
		return nil, err
	}

	return out, nil
}

func loadSQLiteTableSet(ctx context.Context, tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	tables := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tables[name] = true
	}
	return tables, rows.Err()
}

func populateAdminTransitionEvidence[P interface {
	~struct {
		version     int
		changedBy   string
		reason      string
		effectiveAt int64
		policy      domain.Policy
	}
}, M interface {
	~struct {
		snap       TransactionSnapshot
		createdBy  string
		acceptedBy string
	}
}](
	ctx context.Context,
	tx *sql.Tx,
	networkID string,
	tables map[string]bool,
	out *SQLiteSnapshotData,
	rawPolicies []P,
	accountToMember map[string]string,
	txMetaByID map[string]M,
	entryPostedAtByTx map[string]int64,
) error {
	out.AdminEvidence.AuditEvents = append([]AuditEventSnapshot(nil), out.Snapshot.AuditEvents...)

	// Members lookup maps.
	memberToPerson := make(map[string]string)
	personToMember := make(map[string]string)
	mRows, err := tx.QueryContext(ctx, `SELECT id, person_id FROM members WHERE network_id = ? ORDER BY id`, networkID)
	if err != nil {
		return fmt.Errorf("query members: %w", err)
	}
	for mRows.Next() {
		var mid, pid string
		if err := mRows.Scan(&mid, &pid); err != nil {
			_ = mRows.Close()
			return fmt.Errorf("scan members: %w", err)
		}
		memberToPerson[mid] = pid
		personToMember[pid] = mid
	}
	if err := mRows.Err(); err != nil {
		_ = mRows.Close()
		return fmt.Errorf("iterate members: %w", err)
	}
	if err := mRows.Close(); err != nil {
		return fmt.Errorf("close members: %w", err)
	}

	// Temporary admin recovery role assignments (migration 0030).
	tempRecoveryRoleIDs := make(map[string]bool)
	if tables["admin_recovery_terms"] {
		trRows, err := tx.QueryContext(ctx, `SELECT role_assignment_id FROM admin_recovery_terms WHERE network_id = ?`, networkID)
		if err != nil {
			return fmt.Errorf("query admin_recovery_terms: %w", err)
		}
		for trRows.Next() {
			var rid string
			if err := trRows.Scan(&rid); err != nil {
				_ = trRows.Close()
				return fmt.Errorf("scan admin_recovery_terms: %w", err)
			}
			tempRecoveryRoleIDs[rid] = true
		}
		if err := trRows.Err(); err != nil {
			_ = trRows.Close()
			return fmt.Errorf("iterate admin_recovery_terms: %w", err)
		}
		if err := trRows.Close(); err != nil {
			return fmt.Errorf("close admin_recovery_terms: %w", err)
		}
	}

	// Admin role grants and tenures.
	rRows, err := tx.QueryContext(ctx, `SELECT r.id, r.member_id, r.granted_at, r.revoked_at, m.status, m.departed_at
		FROM role_assignments r
		JOIN members m ON m.id = r.member_id AND m.network_id = r.network_id
		WHERE r.network_id = ? AND r.role = 'admin'
		ORDER BY r.granted_at, r.id`, networkID)
	if err != nil {
		return fmt.Errorf("query role_assignments: %w", err)
	}
	for rRows.Next() {
		var rid, mid, status string
		var grantedAt int64
		var revokedAt, departedAt sql.NullInt64
		if err := rRows.Scan(&rid, &mid, &grantedAt, &revokedAt, &status, &departedAt); err != nil {
			_ = rRows.Close()
			return fmt.Errorf("scan role_assignments: %w", err)
		}
		revPtr := nullInt64Ptr(revokedAt)
		if departedAt.Valid && (revPtr == nil || departedAt.Int64 < *revPtr) {
			v := departedAt.Int64
			revPtr = &v
		}
		var activePtr *bool
		if status == string(domain.MemberActive) {
			v := true
			activePtr = &v
		} else if status == string(domain.MemberPending) {
			v := false
			activePtr = &v
		}
		out.AdminEvidence.AdminGrants = append(out.AdminEvidence.AdminGrants, AdminRoleRecord{
			MemberID:            mid,
			GrantedAtUnixMs:     grantedAt,
			RevokedAtUnixMs:     revPtr,
			IsTemporaryRecovery: tempRecoveryRoleIDs[rid],
			MemberActive:        activePtr,
		})
	}
	if err := rRows.Err(); err != nil {
		_ = rRows.Close()
		return fmt.Errorf("iterate role_assignments: %w", err)
	}
	if err := rRows.Close(); err != nil {
		return fmt.Errorf("close role_assignments: %w", err)
	}

	// Policies: map operator-authored empty changed_by when backed by an operator/system policy audit event.
	hasOperatorPolicyAudit := false
	for _, ev := range out.Snapshot.AuditEvents {
		if strings.HasPrefix(ev.Action, "policy.") &&
			(ev.ActorType == string(domain.ActorOperator) || ev.ActorType == string(domain.ActorSystem)) {
			hasOperatorPolicyAudit = true
			break
		}
	}
	for _, rp := range rawPolicies {
		p := struct {
			version     int
			changedBy   string
			reason      string
			effectiveAt int64
			policy      domain.Policy
		}(rp)
		changedBy := p.changedBy
		if p.version > 1 && strings.TrimSpace(changedBy) == "" &&
			(hasOperatorPolicyAudit || strings.HasPrefix(p.reason, "operator:")) {
			changedBy = "platform_operator"
		}
		dec := p.policy.Decimals
		out.AdminEvidence.Policies = append(out.AdminEvidence.Policies, PolicyVersionRecord{
			Version:              p.version,
			EffectiveAtUnixMs:    p.effectiveAt,
			ChangedBy:            changedBy,
			Decimals:             &dec,
			DefaultCreditLimit:   p.policy.DefaultCreditLimit,
			MaxTxAmount:          p.policy.MaxTxAmount,
			ProposalExpiryDays:   p.policy.ProposalExpiryDays,
			DisputeWindowDays:    p.policy.DisputeWindowDays,
			SignupGrant:          p.policy.SignupGrant,
			DualControlThreshold: p.policy.DualControlThreshold,
		})
	}

	// Break-glass sessions + second_operator recovered from platform/network break_glass.opened audit events.
	if tables["break_glass_sessions"] {
		secondOps := make(map[string]string)
		bgAudRows, err := tx.QueryContext(ctx, `SELECT target_id, summary_after FROM audit_events
			WHERE (network_id = '' OR network_id = ?) AND action = ? ORDER BY seq`, networkID, domain.ActBreakGlassOpened)
		if err != nil {
			return fmt.Errorf("query break_glass.opened audit events: %w", err)
		}
		for bgAudRows.Next() {
			var targetID, summaryAfter string
			if err := bgAudRows.Scan(&targetID, &summaryAfter); err != nil {
				_ = bgAudRows.Close()
				return fmt.Errorf("scan break_glass.opened audit event: %w", err)
			}
			var parsed struct {
				SecondOperator string `json:"second_operator"`
			}
			if json.Unmarshal([]byte(summaryAfter), &parsed) == nil && parsed.SecondOperator != "" {
				secondOps[targetID] = parsed.SecondOperator
			}
		}
		if err := bgAudRows.Err(); err != nil {
			_ = bgAudRows.Close()
			return fmt.Errorf("iterate break_glass.opened audit events: %w", err)
		}
		if err := bgAudRows.Close(); err != nil {
			return fmt.Errorf("close break_glass.opened audit events: %w", err)
		}

		bgRows, err := tx.QueryContext(ctx, `SELECT id, network_id, operator_label, reason, opened_at, expires_at, closed_at
			FROM break_glass_sessions WHERE network_id = ? ORDER BY opened_at, id`, networkID)
		if err != nil {
			return fmt.Errorf("query break_glass_sessions: %w", err)
		}
		for bgRows.Next() {
			var bg BreakGlassRecord
			var closedAt sql.NullInt64
			if err := bgRows.Scan(&bg.ID, &bg.NetworkID, &bg.OperatorLabel, &bg.Reason,
				&bg.OpenedAtUnixMs, &bg.ExpiresAtUnixMs, &closedAt); err != nil {
				_ = bgRows.Close()
				return fmt.Errorf("scan break_glass_sessions: %w", err)
			}
			bg.ClosedAtUnixMs = nullInt64Ptr(closedAt)
			bg.SecondOperator = secondOps[bg.ID]
			out.AdminEvidence.BreakGlassSessions = append(out.AdminEvidence.BreakGlassSessions, bg)
		}
		if err := bgRows.Err(); err != nil {
			_ = bgRows.Close()
			return fmt.Errorf("iterate break_glass_sessions: %w", err)
		}
		if err := bgRows.Close(); err != nil {
			return fmt.Errorf("close break_glass_sessions: %w", err)
		}
	}

	if tables["break_glass_grants"] {
		bgGrantRows, err := tx.QueryContext(ctx, `SELECT session_id, member_id, role, granted_at
			FROM break_glass_grants WHERE network_id = ? ORDER BY granted_at, id`, networkID)
		if err != nil {
			return fmt.Errorf("query break_glass_grants: %w", err)
		}
		for bgGrantRows.Next() {
			var g BreakGlassGrantRecord
			if err := bgGrantRows.Scan(&g.SessionID, &g.MemberID, &g.Role, &g.GrantedAtUnixMs); err != nil {
				_ = bgGrantRows.Close()
				return fmt.Errorf("scan break_glass_grants: %w", err)
			}
			out.AdminEvidence.BreakGlassGrants = append(out.AdminEvidence.BreakGlassGrants, g)
		}
		if err := bgGrantRows.Err(); err != nil {
			_ = bgGrantRows.Close()
			return fmt.Errorf("iterate break_glass_grants: %w", err)
		}
		if err := bgGrantRows.Close(); err != nil {
			return fmt.Errorf("close break_glass_grants: %w", err)
		}
	}

	// Pending adjustments and posted adjustments / adjustment reversals (CPS-011).
	pendingByTxID := make(map[string]string)
	if tables["pending_adjustments"] {
		paRows, err := tx.QueryContext(ctx, `SELECT id, proposer_member_id, COALESCE(decided_by,''), amount, status,
			created_at, COALESCE(decided_at,0), COALESCE(tx_id,'')
			FROM pending_adjustments WHERE network_id = ? ORDER BY created_at, id`, networkID)
		if err != nil {
			return fmt.Errorf("query pending_adjustments: %w", err)
		}
		for paRows.Next() {
			var pa PendingAdjustmentRecord
			var linkedTxID string
			if err := paRows.Scan(&pa.ID, &pa.ProposerID, &pa.ApproverID, &pa.Amount, &pa.Status,
				&pa.ProposedAtUnixMs, &pa.DecidedAtUnixMs, &linkedTxID); err != nil {
				_ = paRows.Close()
				return fmt.Errorf("scan pending_adjustments: %w", err)
			}
			out.AdminEvidence.PendingAdjustments = append(out.AdminEvidence.PendingAdjustments, pa)
			if linkedTxID != "" {
				pendingByTxID[linkedTxID] = pa.ID
			}
		}
		if err := paRows.Err(); err != nil {
			_ = paRows.Close()
			return fmt.Errorf("iterate pending_adjustments: %w", err)
		}
		if err := paRows.Close(); err != nil {
			return fmt.Errorf("close pending_adjustments: %w", err)
		}
	}

	for _, t := range out.Snapshot.Transactions {
		if !isSnapshotPostedStatus(t.Status) {
			continue
		}
		meta := struct {
			snap       TransactionSnapshot
			createdBy  string
			acceptedBy string
		}(txMetaByID[t.ID])
		var origKind string
		if t.Kind == string(domain.KindReversal) {
			if origMeta, ok := txMetaByID[t.OriginalTxID]; ok {
				orig := struct {
					snap       TransactionSnapshot
					createdBy  string
					acceptedBy string
				}(origMeta)
				origKind = orig.snap.Kind
			}
		}
		isAdj := t.Kind == string(domain.KindAdjustment)
		isAdjRev := t.Kind == string(domain.KindReversal) && origKind == string(domain.KindAdjustment)
		if !isAdj && !isAdjRev {
			continue
		}
		var postedAt int64
		if t.CompletedAtUnixMs != nil {
			postedAt = *t.CompletedAtUnixMs
		} else {
			postedAt = entryPostedAtByTx[t.ID]
		}
		out.AdminEvidence.Adjustments = append(out.AdminEvidence.Adjustments, AdjustmentRecord{
			TxID:                t.ID,
			Kind:                t.Kind,
			OriginalKind:        origKind,
			ActorID:             meta.createdBy,
			Amount:              t.Amount,
			PostedAtUnixMs:      postedAt,
			PendingAdjustmentID: pendingByTxID[t.ID],
		})
	}

	// Credential resets & person credential recovery cooldowns (AUD4-F02).
	recoveredAtByPerson := make(map[string]int64)
	if tables["person_credential_recovery"] {
		prRows, err := tx.QueryContext(ctx, `SELECT person_id, recovered_at FROM person_credential_recovery`)
		if err != nil {
			return fmt.Errorf("query person_credential_recovery: %w", err)
		}
		for prRows.Next() {
			var pid string
			var at int64
			if err := prRows.Scan(&pid, &at); err != nil {
				_ = prRows.Close()
				return fmt.Errorf("scan person_credential_recovery: %w", err)
			}
			recoveredAtByPerson[pid] = at
		}
		if err := prRows.Err(); err != nil {
			_ = prRows.Close()
			return fmt.Errorf("iterate person_credential_recovery: %w", err)
		}
		if err := prRows.Close(); err != nil {
			return fmt.Errorf("close person_credential_recovery: %w", err)
		}
	}

	if tables["credential_reset_log"] {
		crRows, err := tx.QueryContext(ctx, `SELECT person_id, COALESCE(performed_by,''), kind, reset_at
			FROM credential_reset_log ORDER BY seq`)
		if err != nil {
			return fmt.Errorf("query credential_reset_log: %w", err)
		}
		for crRows.Next() {
			var targetPID, byPID, kind string
			var resetAt int64
			if err := crRows.Scan(&targetPID, &byPID, &kind, &resetAt); err != nil {
				_ = crRows.Close()
				return fmt.Errorf("scan credential_reset_log: %w", err)
			}
			out.AdminEvidence.CredentialResets = append(out.AdminEvidence.CredentialResets, CredentialResetRecord{
				TargetPersonID:      targetPID,
				TargetMemberID:      personToMember[targetPID],
				PerformedByPersonID: byPID,
				PerformedByMemberID: personToMember[byPID],
				Kind:                kind,
				OccurredAtUnixMs:    resetAt,
			})
		}
		if err := crRows.Err(); err != nil {
			_ = crRows.Close()
			return fmt.Errorf("iterate credential_reset_log: %w", err)
		}
		if err := crRows.Close(); err != nil {
			return fmt.Errorf("close credential_reset_log: %w", err)
		}
	}

	// Disputes and re-reviews (CPS-012).
	if tables["disputes"] {
		// Pre-index completed reversals per original_tx_id for PriorReverserIDs.
		type revActor struct {
			actorID     string
			completedAt int64
		}
		reversersByOrigTx := make(map[string][]revActor)
		for _, t := range out.Snapshot.Transactions {
			if t.Kind != string(domain.KindReversal) || t.Status != string(domain.TxCompleted) || t.OriginalTxID == "" {
				continue
			}
			meta := struct {
				snap       TransactionSnapshot
				createdBy  string
				acceptedBy string
			}(txMetaByID[t.ID])
			var compAt int64
			if t.CompletedAtUnixMs != nil {
				compAt = *t.CompletedAtUnixMs
			}
			if meta.createdBy != "" {
				reversersByOrigTx[t.OriginalTxID] = append(reversersByOrigTx[t.OriginalTxID], revActor{
					actorID: meta.createdBy, completedAt: compAt,
				})
			}
		}

		buildDisputeDecision := func(disputeID, txID, openedBy, reviewerID, outcome, origReviewerID string, decidedAt int64, isReReview bool) DisputeDecisionRecord {
			rec := DisputeDecisionRecord{
				DisputeID:          disputeID,
				TxID:               txID,
				ReviewerID:         reviewerID,
				ReviewerPersonID:   memberToPerson[reviewerID],
				DecidedAtUnixMs:    decidedAt,
				Outcome:            outcome,
				OpenerID:           openedBy,
				OriginalReviewerID: origReviewerID,
				IsReReview:         isReReview,
			}
			if metaRaw, ok := txMetaByID[txID]; ok {
				meta := struct {
					snap       TransactionSnapshot
					createdBy  string
					acceptedBy string
				}(metaRaw)
				rec.PayerID = accountToMember[meta.snap.PayerAccountID]
				rec.PayeeID = accountToMember[meta.snap.PayeeAccountID]
				rec.ProposerID = meta.createdBy
				rec.AcceptorID = meta.acceptedBy
			}
			for _, rv := range reversersByOrigTx[txID] {
				if rv.completedAt > 0 && rv.completedAt < decidedAt {
					rec.PriorReverserIDs = append(rec.PriorReverserIDs, rv.actorID)
				}
			}
			if recAt, ok := recoveredAtByPerson[rec.ReviewerPersonID]; ok && recAt <= decidedAt {
				v := recAt
				rec.ReviewerLastRecoveredAtUnixMs = &v
			}
			return rec
		}

		dRows, err := tx.QueryContext(ctx, `SELECT id, tx_id, opened_by, COALESCE(outcome,''), COALESCE(reviewer_id,''), decided_at
			FROM disputes
			WHERE network_id = ? AND decided_at IS NOT NULL AND COALESCE(reviewer_id,'') <> ''
			ORDER BY decided_at, id`, networkID)
		if err != nil {
			return fmt.Errorf("query disputes: %w", err)
		}
		for dRows.Next() {
			var id, txID, openedBy, outcome, reviewerID string
			var decidedAt int64
			if err := dRows.Scan(&id, &txID, &openedBy, &outcome, &reviewerID, &decidedAt); err != nil {
				_ = dRows.Close()
				return fmt.Errorf("scan disputes: %w", err)
			}
			out.AdminEvidence.DisputeDecisions = append(out.AdminEvidence.DisputeDecisions,
				buildDisputeDecision(id, txID, openedBy, reviewerID, outcome, "", decidedAt, false))
		}
		if err := dRows.Err(); err != nil {
			_ = dRows.Close()
			return fmt.Errorf("iterate disputes: %w", err)
		}
		if err := dRows.Close(); err != nil {
			return fmt.Errorf("close disputes: %w", err)
		}

		if tables["dispute_rereviews"] {
			rrRows, err := tx.QueryContext(ctx, `SELECT r.id, d.tx_id, d.opened_by, COALESCE(d.reviewer_id,''),
				COALESCE(r.reviewer_id,''), COALESCE(r.outcome,''), r.decided_at
				FROM dispute_rereviews r
				JOIN disputes d ON d.id = r.dispute_id AND d.network_id = r.network_id
				WHERE r.network_id = ? AND r.decided_at IS NOT NULL AND COALESCE(r.reviewer_id,'') <> ''
				ORDER BY r.decided_at, r.id`, networkID)
			if err != nil {
				return fmt.Errorf("query dispute_rereviews: %w", err)
			}
			for rrRows.Next() {
				var id, txID, openedBy, origRev, reviewerID, outcome string
				var decidedAt int64
				if err := rrRows.Scan(&id, &txID, &openedBy, &origRev, &reviewerID, &outcome, &decidedAt); err != nil {
					_ = rrRows.Close()
					return fmt.Errorf("scan dispute_rereviews: %w", err)
				}
				out.AdminEvidence.DisputeDecisions = append(out.AdminEvidence.DisputeDecisions,
					buildDisputeDecision(id, txID, openedBy, reviewerID, outcome, origRev, decidedAt, true))
			}
			if err := rrRows.Err(); err != nil {
				_ = rrRows.Close()
				return fmt.Errorf("iterate dispute_rereviews: %w", err)
			}
			if err := rrRows.Close(); err != nil {
				return fmt.Errorf("close dispute_rereviews: %w", err)
			}
		}
	}

	return nil
}

// VerifySQLiteSnapshot verifies a copied Circula SQLite database strictly
// read-only, ensures the database file digest is unchanged after reading, runs
// full LedgerSnapshot verification, optionally runs VerifyAdminTransitions and
// statecommit.BuildStateCommitment, and optionally cross-checks external
// audit-anchor v2 or Ed25519/quorum checkpoints.
func VerifySQLiteSnapshot(dbPath string, opts SQLiteVerifyOptions) *VerificationResult {
	res, _ := VerifySQLiteSnapshotDetailed(dbPath, opts)
	return res
}

// VerifySQLiteSnapshotDetailed performs VerifySQLiteSnapshot and additionally
// returns the derived statecommit.StateCommitment when opts.EmitCommitment is
// true and commitment construction succeeded.
func VerifySQLiteSnapshotDetailed(dbPath string, opts SQLiteVerifyOptions) (*VerificationResult, *statecommit.StateCommitment) {
	res := newResult()
	scope := scopeLabel(opts.NetworkID)
	res.addCheck("sqlite.readonly_open_and_extract")
	res.addTrustAssumption(WarnLocalHashChainOnly)
	res.addTrustAssumption("offline SQLite verification reads the database strictly read-only (mode=ro, query_only=ON, trusted_schema=0) without running migrations or modifying WAL/file contents")

	if strings.TrimSpace(opts.NetworkID) == "" {
		res.addFailure(ErrInputInvalid, "input", "critical", "sqlite", "sqlite_db", filepath.Base(dbPath), "ARC-007",
			"network_id is required to verify a SQLite snapshot")
		return res.finalize(GuaranteeFailed), nil
	}

	beforeHash, err := hashRegularNonSymlinkFile(dbPath)
	if err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "sqlite_db", filepath.Base(dbPath), "CPS-013", err.Error())
		return res.finalize(GuaranteeFailed), nil
	}

	data, err := LoadSQLiteSnapshot(dbPath, opts.NetworkID)
	if err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "sqlite_db", filepath.Base(dbPath), "CPS-013", err.Error())
		return res.finalize(GuaranteeFailed), nil
	}

	res.addCheck("sqlite.readonly_non_mutation")
	afterHash, err := hashRegularNonSymlinkFile(dbPath)
	if err != nil {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "sqlite_db", filepath.Base(dbPath), "CPS-013",
			fmt.Sprintf("failed to re-hash database file after read-only extraction: %v", err))
		return res.finalize(GuaranteeFailed), nil
	}
	if !ctEqualString(beforeHash, afterHash) {
		res.addFailure(ErrInputInvalid, "input", "critical", scope, "sqlite_db", filepath.Base(dbPath), "DEC-032",
			"sqlite database file digest changed during read-only verification")
	}

	for _, anom := range data.RowAnomalies {
		res.addFailure(anom.Code, anom.Category, anom.Severity, anom.Scope, anom.EntityType, anom.EntityID, anom.Invariant, anom.Message)
	}

	// 1. Full offline LedgerSnapshot verification.
	snapRes := VerifySnapshot(data.Snapshot)
	res.merge(snapRes)

	// 2. Optional governance / admin transition verification.
	if opts.CheckAdmin {
		admRes := VerifyAdminTransitions(data.AdminEvidence)
		res.merge(admRes)
	}

	// 3. Optional canonical statecommit.StateCommitment construction.
	var commitment *statecommit.StateCommitment
	if opts.EmitCommitment {
		res.addCheck("sqlite.state_commitment")
		in := data.StateInput
		if opts.InstanceID != "" {
			in.Context.InstanceID = opts.InstanceID
		}
		c, cErr := statecommit.BuildStateCommitment(in)
		if cErr != nil {
			res.addFailure(ErrStateCommitmentInvalid, "state_checkpoint", "critical", scope, "state_commitment", opts.NetworkID, "CPS-013", cErr.Error())
		} else {
			commitment = c
			res.Stats["commitment_accounts"] = c.AccountCount
			res.Stats["commitment_entries"] = c.EntryCount
			res.Stats["commitment_audit_seq"] = c.AuditSeq
			res.Stats["commitment_ledger_seq"] = c.LedgerSeq
		}
	}

	// 4. Optional external trust binding: audit-anchor v2 and/or checkpoints.
	bestLevel := GuaranteeSelfConsistentOnly

	if len(opts.AnchorJSON) > 0 {
		aRes := VerifyAuditAnchorV2(opts.AnchorJSON, opts.AnchorHMACKey, data.DBID, data.AllAuditEvents)
		res.merge(aRes)
		// Only elevate guarantee level if the anchor authenticated and actually covers opts.NetworkID.
		if aRes.OK && aRes.GuaranteeLevel == GuaranteeHMACAnchored {
			var parsed AnchorNetwork
			var anchorDoc AuditAnchorV2
			covered := false
			if decodeStrictJSON(opts.AnchorJSON, &anchorDoc) == nil {
				for _, n := range anchorDoc.Networks {
					if n.NetworkID == opts.NetworkID && n.Seq > 0 {
						parsed = n
						covered = true
						break
					}
				}
			}
			if covered && parsed.Seq > 0 && guaranteeRank(GuaranteeHMACAnchored) > guaranteeRank(bestLevel) {
				bestLevel = GuaranteeHMACAnchored
			} else if !covered {
				res.addResidualRisk(fmt.Sprintf("verified audit-anchor v2 did not contain a non-empty checkpoint for target network %s", opts.NetworkID))
			}
		}
	}

	if len(opts.Checkpoints) > 0 {
		res.addCheck("sqlite.external_checkpoints")
		hRes := DetectInconsistentHistoriesWithChain(opts.Checkpoints, data.AllAuditEvents, opts.SigVerifier)
		res.merge(hRes)

		var maxNetAuditSeq int64
		for _, ev := range data.Snapshot.AuditEvents {
			if ev.Seq > maxNetAuditSeq {
				maxNetAuditSeq = ev.Seq
			}
		}
		coveredTargetNet := false
		for i, cp := range opts.Checkpoints {
			p := cp.Payload
			if p.NetworkID != opts.NetworkID {
				continue
			}
			id := checkpointLabel(cp, i)
			if p.LedgerSeq > data.Snapshot.NetworkLedgerSeq {
				res.addFailure(ErrRollbackDetected, "history", "critical", scope, "checkpoint", id, "CPS-013§6.4",
					fmt.Sprintf("database network ledger_seq %d is behind checkpoint %s ledger_seq %d", data.Snapshot.NetworkLedgerSeq, id, p.LedgerSeq))
				continue
			}
			if p.AuditSeq == maxNetAuditSeq && p.LedgerSeq != data.Snapshot.NetworkLedgerSeq {
				res.addFailure(ErrEquivocationDetected, "history", "critical", scope, "checkpoint", id, "LED-6",
					fmt.Sprintf("database ledger_seq %d disagrees with checkpoint %s ledger_seq %d at identical audit_seq %d",
						data.Snapshot.NetworkLedgerSeq, id, p.LedgerSeq, p.AuditSeq))
				continue
			}
			if p.AuditSeq > 0 || (p.AuditSeq == 0 && maxNetAuditSeq == 0) {
				coveredTargetNet = true
			}
		}
		if hRes.OK && coveredTargetNet && guaranteeRank(hRes.GuaranteeLevel) > guaranteeRank(bestLevel) {
			bestLevel = hRes.GuaranteeLevel
		} else if !coveredTargetNet {
			res.addResidualRisk(fmt.Sprintf("supplied external checkpoints did not cover target network %s", opts.NetworkID))
		}
	}

	if bestLevel == GuaranteeSelfConsistentOnly {
		res.addResidualRisk("database snapshot was verified without externally anchored or cryptographically signed checkpoints; an operator with write access could rewrite the entire database and audit chain consistently")
	}

	return res.finalize(bestLevel), commitment
}

func nullInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	out := v.Int64
	return &out
}
