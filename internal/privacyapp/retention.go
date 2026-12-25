package privacyapp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// RetentionClass enumerates the explicitly supported prunable data classes.
// Append-only ledger and audit tables (entries, transactions, audit_events,
// audit_heads, disputes, disclosure_audit_log, retention_enforcement_runs) are
// intentionally excluded and can never be targeted.
type RetentionClass string

const (
	// DataClassEphemeralMessages prunes expired or aged encrypted ephemeral messages.
	DataClassEphemeralMessages RetentionClass = "ephemeral_messages"

	// DataClassExpiredSessions prunes expired or revoked sessions (global scope only).
	DataClassExpiredSessions RetentionClass = "expired_sessions"

	// DataClassExpiredIdempotency prunes expired idempotency key records.
	DataClassExpiredIdempotency RetentionClass = "expired_idempotency"

	// DataClassResolvedAbuseSignals prunes resolved activity signals whose
	// counting window has also ended (preserving SEC-026 anti-re-raise safety).
	DataClassResolvedAbuseSignals RetentionClass = "resolved_abuse_signals"

	// MaxRetentionDays bounds caller-supplied retention TTLs to avoid timestamp overflow.
	MaxRetentionDays = 36500

	msPerDay int64 = 24 * 60 * 60 * 1000
)

var (
	// ErrInvalidRetentionPolicy indicates an unsupported data class, invalid
	// TTL, or missing operator label.
	ErrInvalidRetentionPolicy = errors.New("privacyapp: invalid retention policy")

	// ErrNetworkScopeUnsupported indicates a network_id filter was supplied for
	// a global data class that has no network_id column.
	ErrNetworkScopeUnsupported = errors.New("privacyapp: network scope is not supported for this data class")
)

// Valid reports whether c is one of the explicitly supported RetentionClass values.
func (c RetentionClass) Valid() bool {
	switch c {
	case DataClassEphemeralMessages,
		DataClassExpiredSessions,
		DataClassExpiredIdempotency,
		DataClassResolvedAbuseSignals:
		return true
	default:
		return false
	}
}

// RetentionPolicy defines an explicit caller-supplied retention rule. In
// accordance with docs/DECISIONS.md §5/§6, no unapproved legal retention
// periods are hardcoded; callers must provide RetentionDays > 0 explicitly.
type RetentionPolicy struct {
	NetworkID     string
	DataClass     RetentionClass
	RetentionDays int
}

// RetentionReport summarizes one audited retention enforcement run (or dry-run
// preview) recorded in retention_enforcement_runs.
type RetentionReport struct {
	RunID         string         `json:"run_id"`
	NetworkID     string         `json:"network_id,omitempty"`
	DataClass     RetentionClass `json:"data_class"`
	RetentionDays int            `json:"retention_days"`
	CutoffAtMs    int64          `json:"cutoff_at_ms"`
	RecordsPruned int64          `json:"records_pruned"`
	DryRun        bool           `json:"dry_run"`
	OperatorLabel string         `json:"operator_label"`
	RanAtMs       int64          `json:"ran_at_ms"`
}

// EnforceRetention counts (when dryRun is true) or deletes (when dryRun is
// false) eligible rows matching policy as of now and records a privacy-minimal
// count entry in retention_enforcement_runs within the same transaction.
func EnforceRetention(
	ctx context.Context,
	db *sql.DB,
	policy RetentionPolicy,
	operatorLabel string,
	dryRun bool,
	now time.Time,
) (*RetentionReport, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database handle", ErrInvalidRequest)
	}
	if !policy.DataClass.Valid() {
		return nil, fmt.Errorf("%w: unsupported data class %q", ErrInvalidRetentionPolicy, policy.DataClass)
	}
	if policy.RetentionDays <= 0 || policy.RetentionDays > MaxRetentionDays {
		return nil, fmt.Errorf("%w: retention_days must be in 1..%d", ErrInvalidRetentionPolicy, MaxRetentionDays)
	}
	if operatorLabel == "" || hasControlChars(operatorLabel) {
		return nil, fmt.Errorf("%w: operator_label is required", ErrInvalidRetentionPolicy)
	}
	if policy.NetworkID != "" && hasControlChars(policy.NetworkID) {
		return nil, fmt.Errorf("%w: invalid network_id", ErrInvalidRetentionPolicy)
	}
	if policy.DataClass == DataClassExpiredSessions && policy.NetworkID != "" {
		return nil, fmt.Errorf("%w: %s", ErrNetworkScopeUnsupported, policy.DataClass)
	}
	nowMs := now.UTC().UnixMilli()
	if nowMs <= 0 {
		return nil, fmt.Errorf("%w: timestamp must be positive UTC", ErrInvalidRequest)
	}
	cutoffMs := nowMs - int64(policy.RetentionDays)*msPerDay
	if cutoffMs < 0 {
		cutoffMs = 0
	}

	countSQL, deleteSQL, args := buildRetentionQueries(policy, cutoffMs)

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var affected int64
	if dryRun {
		if err := tx.QueryRowContext(ctx, countSQL, args...).Scan(&affected); err != nil {
			return nil, fmt.Errorf("privacyapp: count eligible retention rows: %w", err)
		}
	} else {
		res, err := tx.ExecContext(ctx, deleteSQL, args...)
		if err != nil {
			return nil, fmt.Errorf("privacyapp: prune expired retention rows: %w", err)
		}
		affected, err = res.RowsAffected()
		if err != nil {
			return nil, err
		}
	}

	runID, err := newRecordID()
	if err != nil {
		return nil, err
	}
	dryRunInt := 0
	if dryRun {
		dryRunInt = 1
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO retention_enforcement_runs (
			id, network_id, data_class, retention_days, cutoff_at,
			records_pruned, dry_run, operator_label, ran_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		runID,
		policy.NetworkID,
		string(policy.DataClass),
		policy.RetentionDays,
		cutoffMs,
		affected,
		dryRunInt,
		operatorLabel,
		nowMs,
	); err != nil {
		return nil, fmt.Errorf("privacyapp: record retention run: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &RetentionReport{
		RunID:         runID,
		NetworkID:     policy.NetworkID,
		DataClass:     policy.DataClass,
		RetentionDays: policy.RetentionDays,
		CutoffAtMs:    cutoffMs,
		RecordsPruned: affected,
		DryRun:        dryRun,
		OperatorLabel: operatorLabel,
		RanAtMs:       nowMs,
	}, nil
}

func buildRetentionQueries(policy RetentionPolicy, cutoffMs int64) (countSQL, deleteSQL string, args []any) {
	switch policy.DataClass {
	case DataClassEphemeralMessages:
		if policy.NetworkID != "" {
			return `SELECT COUNT(*) FROM encrypted_ephemeral_messages WHERE network_id = ? AND ((expires_at > 0 AND expires_at <= ?) OR created_at <= ?)`,
				`DELETE FROM encrypted_ephemeral_messages WHERE network_id = ? AND ((expires_at > 0 AND expires_at <= ?) OR created_at <= ?)`,
				[]any{policy.NetworkID, cutoffMs, cutoffMs}
		}
		return `SELECT COUNT(*) FROM encrypted_ephemeral_messages WHERE (expires_at > 0 AND expires_at <= ?) OR created_at <= ?`,
			`DELETE FROM encrypted_ephemeral_messages WHERE (expires_at > 0 AND expires_at <= ?) OR created_at <= ?`,
			[]any{cutoffMs, cutoffMs}

	case DataClassExpiredSessions:
		return `SELECT COUNT(*) FROM sessions WHERE expires_at <= ? OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
			`DELETE FROM sessions WHERE expires_at <= ? OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
			[]any{cutoffMs, cutoffMs}

	case DataClassExpiredIdempotency:
		if policy.NetworkID != "" {
			return `SELECT COUNT(*) FROM idempotency_keys WHERE network_id = ? AND expires_at <= ?`,
				`DELETE FROM idempotency_keys WHERE network_id = ? AND expires_at <= ?`,
				[]any{policy.NetworkID, cutoffMs}
		}
		return `SELECT COUNT(*) FROM idempotency_keys WHERE expires_at <= ?`,
			`DELETE FROM idempotency_keys WHERE expires_at <= ?`,
			[]any{cutoffMs}

	case DataClassResolvedAbuseSignals:
		// Preserve SEC-026 anti-re-raise safety: keep resolved signals until
		// both their resolution time and their counting window end at or before cutoffMs.
		if policy.NetworkID != "" {
			return `SELECT COUNT(*) FROM activity_signals WHERE network_id = ? AND resolved_at IS NOT NULL AND resolved_at <= ? AND (period_start + window_ms) <= ?`,
				`DELETE FROM activity_signals WHERE network_id = ? AND resolved_at IS NOT NULL AND resolved_at <= ? AND (period_start + window_ms) <= ?`,
				[]any{policy.NetworkID, cutoffMs, cutoffMs}
		}
		return `SELECT COUNT(*) FROM activity_signals WHERE resolved_at IS NOT NULL AND resolved_at <= ? AND (period_start + window_ms) <= ?`,
			`DELETE FROM activity_signals WHERE resolved_at IS NOT NULL AND resolved_at <= ? AND (period_start + window_ms) <= ?`,
			[]any{cutoffMs, cutoffMs}

	default:
		panic("privacyapp: unreachable invalid retention class")
	}
}
