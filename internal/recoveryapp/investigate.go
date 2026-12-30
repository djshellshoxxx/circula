package recoveryapp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/store"
)

const (
	// BreakGlassReportOverdueWindow is the 24-hour window after a break-glass
	// session closes/expires before an absent report is flagged overdue.
	BreakGlassReportOverdueWindow = 24 * time.Hour

	// PrivacyNoticeText documents what IncidentReport intentionally excludes.
	PrivacyNoticeText = "read-only privacy-preserving incident report; excludes passwords, MFA secrets, recovery codes, emails, logins, and member personal data"
)

// InvestigateOptions configures InvestigateIncident.
type InvestigateOptions struct {
	InstanceID        string
	SingleCheckpoints []statecommit.SignedStateCheckpoint
	QuorumCheckpoints []statecommit.QuorumStateCheckpoint
	CheckpointPubKeys []statecommit.QuorumSigner
	CheckpointQuorum  int
	CheckMigrations   bool
	Now               time.Time
}

// MigrationCompatibilityReport summarizes schema_migrations validation and
// optional dry-run upgrade testing on an isolated copy (source DB untouched).
type MigrationCompatibilityReport struct {
	DBPath                string    `json:"db_path"`
	Exists                bool      `json:"exists"`
	Applied               int       `json:"applied"`
	Known                 int       `json:"known"`
	Compatible            bool      `json:"compatible"`
	NewerThanBinary       bool      `json:"newer_than_binary"`
	Contiguous            bool      `json:"contiguous"`
	Pending               []string  `json:"pending,omitempty"`
	Mismatches            []string  `json:"mismatches,omitempty"`
	DryRunTested          bool      `json:"dry_run_tested"`
	DryRunOK              bool      `json:"dry_run_ok"`
	DryRunError           string    `json:"dry_run_error,omitempty"`
	SourceUnchangedSHA256 string    `json:"source_unchanged_sha256,omitempty"`
	CheckedAt             time.Time `json:"checked_at"`
}

// BreakGlassSummary holds non-PII accountability metadata for one session.
type BreakGlassSummary struct {
	ID            string     `json:"id"`
	NetworkID     string     `json:"network_id"`
	OperatorLabel string     `json:"operator_label"`
	OpenedAt      time.Time  `json:"opened_at"`
	ExpiresAt     time.Time  `json:"expires_at"`
	ClosedAt      *time.Time `json:"closed_at,omitempty"`
	Live          bool       `json:"live"`
	HasReport     bool       `json:"has_report"`
	ReportStatus  string     `json:"report_status,omitempty"`
	OverdueReport bool       `json:"overdue_report"`
	ReviewCount   int        `json:"review_count"`
}

// BreakGlassIncidentSection aggregates break-glass accountability findings.
type BreakGlassIncidentSection struct {
	TotalSessions         int                 `json:"total_sessions"`
	LiveSessions          int                 `json:"live_sessions"`
	OverdueReports        int                 `json:"overdue_reports"`
	SessionsWithoutReview int                 `json:"sessions_without_review"`
	PendingNotices        int                 `json:"pending_notices"`
	Sessions              []BreakGlassSummary `json:"sessions,omitempty"`
}

// OperatorAuthSummary holds non-PII metadata from operator_auth_requests (0035).
type OperatorAuthSummary struct {
	ID                 string    `json:"id"`
	NetworkID          string    `json:"network_id"`
	Operation          string    `json:"operation"`
	Status             string    `json:"status"`
	RequiredApprovals  int       `json:"required_approvals"`
	TotalOperators     int       `json:"total_operators"`
	ApprovalCount      int       `json:"approval_count"`
	SingleOperatorMode bool      `json:"single_operator_mode"`
	ProposedBy         string    `json:"proposed_by"`
	CreatedAt          time.Time `json:"created_at"`
	ExpiresAt          time.Time `json:"expires_at"`
}

// OperatorAuthIncidentSection aggregates migration 0035 operator auth records.
type OperatorAuthIncidentSection struct {
	PendingCount  int                   `json:"pending_count"`
	ApprovedCount int                   `json:"approved_count"`
	ConsumedCount int                   `json:"consumed_count"`
	RejectedCount int                   `json:"rejected_count"`
	ExpiredCount  int                   `json:"expired_count"`
	Requests      []OperatorAuthSummary `json:"requests,omitempty"`
}

// RecoveryCeremonySummary holds non-PII metadata from recovery_ceremonies (0040).
type RecoveryCeremonySummary struct {
	ID             string     `json:"id"`
	Operation      string     `json:"operation"`
	TargetDBID     string     `json:"target_db_id"`
	RequiredQuorum int        `json:"required_quorum"`
	ApprovalCount  int        `json:"approval_count"`
	Status         string     `json:"status"`
	ProposedBy     string     `json:"proposed_by"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	ExecutedAt     *time.Time `json:"executed_at,omitempty"`
	ExecutedBy     string     `json:"executed_by,omitempty"`
}

// RecoveryQuorumIncidentSection aggregates migration 0040 keys and ceremonies.
type RecoveryQuorumIncidentSection struct {
	ActiveKeys         int                       `json:"active_keys"`
	RevokedKeys        int                       `json:"revoked_keys"`
	PendingCeremonies  int                       `json:"pending_ceremonies"`
	ApprovedCeremonies int                       `json:"approved_ceremonies"`
	ExecutedCeremonies int                       `json:"executed_ceremonies"`
	Ceremonies         []RecoveryCeremonySummary `json:"ceremonies,omitempty"`
}

// LedgerAnomalySummary holds strictly non-PII per-network integrity results.
type LedgerAnomalySummary struct {
	NetworkID       string   `json:"network_id"`
	Slug            string   `json:"slug"`
	LedgerSeq       int64    `json:"ledger_seq"`
	AuditEvents     int64    `json:"audit_events"`
	Findings        []string `json:"findings,omitempty"`
	CommitmentHash  string   `json:"commitment_hash,omitempty"`
	CommitmentError string   `json:"commitment_error,omitempty"`
}

// IncidentReport is a strictly read-only, privacy-preserving forensic report.
type IncidentReport struct {
	DBPath                string                        `json:"db_path"`
	InstanceID            string                        `json:"instance_id"`
	InspectedAt           time.Time                     `json:"inspected_at"`
	PrivacyNotice         string                        `json:"privacy_notice"`
	Clean                 bool                          `json:"clean"`
	IntegrityOK           bool                          `json:"integrity_ok"`
	IntegrityCheck        string                        `json:"integrity_check"`
	ForeignKeyViolations  int64                         `json:"foreign_key_violations"`
	SchemaVersion         int                           `json:"schema_version"`
	BinarySchemaVersion   int                           `json:"binary_schema_version"`
	MigrationReport       *MigrationCompatibilityReport `json:"migration_report,omitempty"`
	PlatformAuditOK       bool                          `json:"platform_audit_ok"`
	PlatformAuditEvents   int64                         `json:"platform_audit_events"`
	PlatformAuditFindings []string                      `json:"platform_audit_findings,omitempty"`
	CommitmentsRoot       string                        `json:"commitments_root,omitempty"`
	LedgerAnomalies       []LedgerAnomalySummary        `json:"ledger_anomalies"`
	BreakGlass            BreakGlassIncidentSection     `json:"break_glass"`
	OperatorAuth          OperatorAuthIncidentSection   `json:"operator_auth"`
	RecoveryQuorum        RecoveryQuorumIncidentSection `json:"recovery_quorum"`
	CheckpointDivergences []CheckpointDivergence        `json:"checkpoint_divergences,omitempty"`
}

// InvestigateIncident produces a strictly read-only, privacy-preserving
// forensic report combining SQLite integrity, double-entry ledger anomalies,
// break-glass accountability (0037), operator auth requests (0035), recovery
// quorum ceremonies (0040), optional migration dry-run verification, and
// external StateCheckpoint divergence checks.
//
// It NEVER queries password hashes, MFA secrets, recovery codes, sessions,
// API tokens, logins, member display names, or email addresses.
func InvestigateIncident(ctx context.Context, dbPath string, opts InvestigateOptions) (*IncidentReport, error) {
	if dbPath == "" {
		return nil, errors.New("recoveryapp: db_path is required")
	}
	instanceID := opts.InstanceID
	if instanceID == "" {
		instanceID = "default"
	}
	ts := opts.Now.UTC()
	rep := &IncidentReport{
		DBPath:              dbPath,
		InstanceID:          instanceID,
		InspectedAt:         ts,
		PrivacyNotice:       PrivacyNoticeText,
		BinarySchemaVersion: store.SchemaVersion(),
		LedgerAnomalies:     []LedgerAnomalySummary{},
		Clean:               true,
	}

	ro, err := openReadOnlyDB(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = ro.Close() }()

	state, err := computeDBStateCommitmentsRO(ctx, ro, dbPath, instanceID)
	if err != nil {
		return nil, err
	}
	rep.IntegrityOK = state.IntegrityOK
	rep.IntegrityCheck = state.IntegrityCheck
	rep.SchemaVersion = state.SchemaVersion
	rep.PlatformAuditOK = state.PlatformAuditOK
	rep.PlatformAuditEvents = state.PlatformAuditEvents
	rep.PlatformAuditFindings = state.PlatformFindings
	rep.CommitmentsRoot = state.CommitmentsRoot

	if !state.IntegrityOK || !state.PlatformAuditOK || !state.AllOK {
		rep.Clean = false
	}
	if state.IntegrityOK {
		fk, err := ro.foreignKeyViolations(ctx)
		if err != nil {
			return nil, err
		}
		rep.ForeignKeyViolations = fk
		if fk > 0 {
			rep.Clean = false
		}
	}

	for _, n := range state.Networks {
		la := LedgerAnomalySummary{
			NetworkID:       n.NetworkID,
			Slug:            n.Slug,
			LedgerSeq:       n.LedgerSeq,
			AuditEvents:     n.AuditEvents,
			Findings:        n.Findings,
			CommitmentError: n.CommitmentError,
		}
		if n.Commitment != nil {
			la.CommitmentHash = n.Commitment.CommitmentHash
		}
		if len(la.Findings) > 0 || la.CommitmentError != "" {
			rep.Clean = false
		}
		rep.LedgerAnomalies = append(rep.LedgerAnomalies, la)
	}

	if err := loadBreakGlassSummaryRO(ctx, ro, ts, &rep.BreakGlass); err != nil {
		return nil, err
	}
	if rep.BreakGlass.OverdueReports > 0 {
		rep.Clean = false
	}
	if err := loadOperatorAuthSummaryRO(ctx, ro, &rep.OperatorAuth); err != nil {
		return nil, err
	}
	if err := loadRecoveryQuorumSummaryRO(ctx, ro, &rep.RecoveryQuorum); err != nil {
		return nil, err
	}

	if len(opts.SingleCheckpoints)+len(opts.QuorumCheckpoints) > 0 && state.IntegrityOK {
		divs, hasProblem, cerr := verifyExternalCheckpoints(ctx, dbPath, state, VerifyRestoreOptions{
			InstanceID:        instanceID,
			SingleCheckpoints: opts.SingleCheckpoints,
			QuorumCheckpoints: opts.QuorumCheckpoints,
			CheckpointPubKeys: opts.CheckpointPubKeys,
			CheckpointQuorum:  opts.CheckpointQuorum,
		})
		rep.CheckpointDivergences = divs
		if cerr != nil || hasProblem {
			rep.Clean = false
		}
	}

	if opts.CheckMigrations {
		migRep, merr := VerifyMigrationCompatibility(ctx, dbPath)
		if merr != nil {
			return nil, merr
		}
		rep.MigrationReport = migRep
		if !migRep.Compatible || (migRep.DryRunTested && !migRep.DryRunOK) {
			rep.Clean = false
		}
	}

	return rep, nil
}

func loadBreakGlassSummaryRO(ctx context.Context, ro *readOnlyDB, now time.Time, out *BreakGlassIncidentSection) error {
	hasSessions, err := ro.tableExists(ctx, "break_glass_sessions")
	if err != nil || !hasSessions {
		return err
	}
	hasReports, err := ro.tableExists(ctx, "break_glass_reports")
	if err != nil {
		return err
	}
	hasReviews, err := ro.tableExists(ctx, "break_glass_reviews")
	if err != nil {
		return err
	}
	hasNotices, err := ro.tableExists(ctx, "break_glass_notifications")
	if err != nil {
		return err
	}
	if hasNotices {
		if err := ro.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM break_glass_notifications WHERE delivered_at IS NULL`).Scan(&out.PendingNotices); err != nil {
			return err
		}
	}

	// Intentionally omit raw free-text reason fields to preserve strict privacy.
	rows, err := ro.conn.QueryContext(ctx, `SELECT id, network_id, operator_label, opened_at, expires_at, closed_at
		FROM break_glass_sessions ORDER BY opened_at DESC, id DESC LIMIT 200`)
	if err != nil {
		return err
	}
	var sessions []BreakGlassSummary
	for rows.Next() {
		var s BreakGlassSummary
		var opened, expires int64
		var closed sql.NullInt64
		if err := rows.Scan(&s.ID, &s.NetworkID, &s.OperatorLabel, &opened, &expires, &closed); err != nil {
			_ = rows.Close()
			return err
		}
		s.OpenedAt = time.UnixMilli(opened).UTC()
		s.ExpiresAt = time.UnixMilli(expires).UTC()
		if closed.Valid {
			t := time.UnixMilli(closed.Int64).UTC()
			s.ClosedAt = &t
		}
		s.Live = !closed.Valid && s.ExpiresAt.After(now)
		sessions = append(sessions, s)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}

	out.TotalSessions = len(sessions)
	cutoff := now.Add(-BreakGlassReportOverdueWindow)
	for i := range sessions {
		s := &sessions[i]
		if s.Live {
			out.LiveSessions++
		}
		if hasReports {
			var status string
			err := ro.conn.QueryRowContext(ctx, `SELECT remediation_status FROM break_glass_reports WHERE session_id = ?`, s.ID).Scan(&status)
			if err == nil {
				s.HasReport = true
				s.ReportStatus = status
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if hasReviews {
			if err := ro.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM break_glass_reviews WHERE session_id = ?`, s.ID).Scan(&s.ReviewCount); err != nil {
				return err
			}
		}
		endedAt := s.ExpiresAt
		if s.ClosedAt != nil {
			endedAt = *s.ClosedAt
		}
		if !s.Live && !s.HasReport && !endedAt.After(cutoff) {
			s.OverdueReport = true
			out.OverdueReports++
		}
		if !s.Live && s.ReviewCount == 0 {
			out.SessionsWithoutReview++
		}
	}
	out.Sessions = sessions
	return nil
}

func loadOperatorAuthSummaryRO(ctx context.Context, ro *readOnlyDB, out *OperatorAuthIncidentSection) error {
	hasReqs, err := ro.tableExists(ctx, "operator_auth_requests")
	if err != nil || !hasReqs {
		return err
	}
	hasApps, err := ro.tableExists(ctx, "operator_auth_approvals")
	if err != nil {
		return err
	}
	rows, err := ro.conn.QueryContext(ctx, `SELECT id, network_id, operation, status, required_approvals,
		total_operators, single_operator_mode, proposed_by, created_at, expires_at
		FROM operator_auth_requests ORDER BY created_at DESC, id DESC LIMIT 200`)
	if err != nil {
		return err
	}
	var reqs []OperatorAuthSummary
	for rows.Next() {
		var r OperatorAuthSummary
		var single int
		var created, expires int64
		if err := rows.Scan(&r.ID, &r.NetworkID, &r.Operation, &r.Status, &r.RequiredApprovals,
			&r.TotalOperators, &single, &r.ProposedBy, &created, &expires); err != nil {
			_ = rows.Close()
			return err
		}
		r.SingleOperatorMode = single == 1
		r.CreatedAt = time.UnixMilli(created).UTC()
		r.ExpiresAt = time.UnixMilli(expires).UTC()
		reqs = append(reqs, r)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for i := range reqs {
		r := &reqs[i]
		switch r.Status {
		case "pending":
			out.PendingCount++
		case "approved":
			out.ApprovedCount++
		case "consumed":
			out.ConsumedCount++
		case "rejected":
			out.RejectedCount++
		case "expired":
			out.ExpiredCount++
		}
		if hasApps {
			if err := ro.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM operator_auth_approvals WHERE request_id = ? AND decision = 'approve'`, r.ID).Scan(&r.ApprovalCount); err != nil {
				return err
			}
		}
	}
	out.Requests = reqs
	return nil
}

func loadRecoveryQuorumSummaryRO(ctx context.Context, ro *readOnlyDB, out *RecoveryQuorumIncidentSection) error {
	hasKeys, err := ro.tableExists(ctx, "operator_signing_keys")
	if err != nil {
		return err
	}
	if hasKeys {
		if err := ro.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM operator_signing_keys WHERE status = 'active'`).Scan(&out.ActiveKeys); err != nil {
			return err
		}
		if err := ro.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM operator_signing_keys WHERE status = 'revoked'`).Scan(&out.RevokedKeys); err != nil {
			return err
		}
	}
	hasCers, err := ro.tableExists(ctx, "recovery_ceremonies")
	if err != nil || !hasCers {
		return err
	}
	hasApps, err := ro.tableExists(ctx, "recovery_ceremony_approvals")
	if err != nil {
		return err
	}
	rows, err := ro.conn.QueryContext(ctx, `SELECT id, operation, target_db_id, required_quorum, status,
		proposed_by, created_at, expires_at, executed_at, executed_by
		FROM recovery_ceremonies ORDER BY created_at DESC, id DESC LIMIT 200`)
	if err != nil {
		return err
	}
	var cers []RecoveryCeremonySummary
	for rows.Next() {
		var c RecoveryCeremonySummary
		var created, expires int64
		var executed sql.NullInt64
		if err := rows.Scan(&c.ID, &c.Operation, &c.TargetDBID, &c.RequiredQuorum, &c.Status,
			&c.ProposedBy, &created, &expires, &executed, &c.ExecutedBy); err != nil {
			_ = rows.Close()
			return err
		}
		c.CreatedAt = time.UnixMilli(created).UTC()
		c.ExpiresAt = time.UnixMilli(expires).UTC()
		if executed.Valid {
			t := time.UnixMilli(executed.Int64).UTC()
			c.ExecutedAt = &t
		}
		cers = append(cers, c)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for i := range cers {
		c := &cers[i]
		switch c.Status {
		case CeremonyPending:
			out.PendingCeremonies++
		case CeremonyApproved:
			out.ApprovedCeremonies++
		case CeremonyExecuted:
			out.ExecutedCeremonies++
		}
		if hasApps {
			if err := ro.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM recovery_ceremony_approvals WHERE ceremony_id = ?`, c.ID).Scan(&c.ApprovalCount); err != nil {
				return err
			}
		}
	}
	out.Ceremonies = cers
	return nil
}

// VerifyMigrationCompatibility checks schema_migrations contiguity, binary
// compatibility (applied <= binary, matching embedded migration names), and
// runs a dry-run upgrade test via store.Open on an isolated temporary copy
// without modifying dbPath.
func VerifyMigrationCompatibility(ctx context.Context, dbPath string) (*MigrationCompatibilityReport, error) {
	return VerifyMigrationCompatibilityAt(ctx, dbPath, time.Unix(0, 0).UTC())
}

// VerifyMigrationCompatibilityAt is VerifyMigrationCompatibility with a
// caller-supplied timestamp for deterministic reporting.
func VerifyMigrationCompatibilityAt(ctx context.Context, dbPath string, now time.Time) (*MigrationCompatibilityReport, error) {
	known := store.SchemaVersion()
	if known < 0 {
		return nil, errors.New("recoveryapp: binary embedded migrations are invalid")
	}
	rep := &MigrationCompatibilityReport{
		DBPath:     dbPath,
		Known:      known,
		Contiguous: true,
		CheckedAt:  now.UTC(),
	}
	if _, err := os.Lstat(dbPath); errors.Is(err, fs.ErrNotExist) {
		return rep, nil
	} else if err != nil {
		return nil, err
	}
	rep.Exists = true

	beforeSHA, _, err := sha256RegularFile(dbPath)
	if err != nil {
		return nil, err
	}

	// Build embedded migration name map using store.PendingMigrations(0) -> ["0001_init", ...].
	embeddedList, err := store.PendingMigrations(0)
	if err != nil {
		return nil, err
	}
	embeddedByVer := make(map[int]string, len(embeddedList))
	for _, entry := range embeddedList {
		parts := strings.SplitN(entry, "_", 2)
		if len(parts) != 2 {
			continue
		}
		v, err := strconv.Atoi(parts[0])
		if err != nil {
			continue
		}
		embeddedByVer[v] = parts[1]
	}

	ro, err := openReadOnlyDB(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	hasMig, err := ro.tableExists(ctx, "schema_migrations")
	if err != nil {
		_ = ro.Close()
		return nil, err
	}
	type appliedRow struct {
		version int
		name    string
	}
	var appliedRows []appliedRow
	if hasMig {
		rows, err := ro.conn.QueryContext(ctx, `SELECT version, name FROM schema_migrations ORDER BY version ASC`)
		if err != nil {
			_ = ro.Close()
			return nil, err
		}
		for rows.Next() {
			var ar appliedRow
			if err := rows.Scan(&ar.version, &ar.name); err != nil {
				_ = rows.Close()
				_ = ro.Close()
				return nil, err
			}
			appliedRows = append(appliedRows, ar)
		}
		if err := rows.Close(); err != nil {
			_ = ro.Close()
			return nil, err
		}
		if err := rows.Err(); err != nil {
			_ = ro.Close()
			return nil, err
		}
	}
	_ = ro.Close()

	for i, ar := range appliedRows {
		if ar.version > rep.Applied {
			rep.Applied = ar.version
		}
		if ar.version != i+1 {
			rep.Contiguous = false
			rep.Mismatches = append(rep.Mismatches, fmt.Sprintf("non-contiguous migration version %d at position %d", ar.version, i+1))
		}
		if ar.version > known {
			rep.NewerThanBinary = true
			rep.Mismatches = append(rep.Mismatches, fmt.Sprintf("migration v%d (%s) is newer than binary v%d", ar.version, ar.name, known))
			continue
		}
		if wantName, ok := embeddedByVer[ar.version]; !ok || wantName != ar.name {
			rep.Mismatches = append(rep.Mismatches, fmt.Sprintf("migration v%d recorded as %q, binary expects %q", ar.version, ar.name, wantName))
		}
	}

	if !rep.NewerThanBinary && rep.Applied <= known {
		pending, err := store.PendingMigrations(rep.Applied)
		if err == nil {
			rep.Pending = pending
		}
	}

	rep.Compatible = rep.Contiguous && !rep.NewerThanBinary && len(rep.Mismatches) == 0
	if !rep.Compatible {
		rep.SourceUnchangedSHA256 = beforeSHA
		return rep, nil
	}

	// Dry-run upgrade test on an isolated temporary copy.
	tmpDir, err := os.MkdirTemp("", "circula-migrate-dryrun-*")
	if err != nil {
		return nil, err
	}
	defer secureRemoveDir(tmpDir)
	copyBase := filepath.Join(tmpDir, "copy.db")
	if err := copyDBSetForInspection(dbPath, copyBase); err != nil {
		return nil, err
	}
	rep.DryRunTested = true
	st, err := store.Open(ctx, copyBase)
	if err != nil {
		rep.DryRunOK = false
		rep.DryRunError = err.Error()
		rep.Compatible = false
	} else {
		_ = st.Close()
		rep.DryRunOK = true
	}

	afterSHA, _, err := sha256RegularFile(dbPath)
	if err != nil {
		return nil, err
	}
	if afterSHA != beforeSHA {
		return nil, errors.New("recoveryapp: source database unexpectedly changed during read-only migration check")
	}
	rep.SourceUnchangedSHA256 = afterSHA
	return rep, nil
}
