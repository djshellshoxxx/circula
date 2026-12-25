package privacyapp

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/djshellshoxxx/circula/internal/disclosure"
)

const (
	// DelayedSummarySchemaV1 identifies the schema of PrivacyPreservingNetworkSummary.
	DelayedSummarySchemaV1 = "circula.summary.delayed.v1"

	// DefaultMinCohort is the default minimum active member cohort required
	// before aggregate trade counts, volumes, or distributions are emitted.
	DefaultMinCohort = 5
)

// DelayedSummaryOptions controls delay window, cohort suppression, and network
// blinding for BuildPrivacyPreservingNetworkSummary.
type DelayedSummaryOptions struct {
	// DelayWindow hides trades settled more recently than now - DelayWindow so
	// real-time trade timing cannot be correlated with external observations.
	DelayWindow time.Duration

	// MinCohort suppresses member counts, trade counts, volumes, open dispute
	// counts, and amount distributions whenever the active member cohort is
	// strictly below MinCohort. Zero defaults to DefaultMinCohort.
	MinCohort int

	// ScopeSalt is an optional 32-byte non-zero salt passed to
	// disclosure.BlindedScopeID. When empty, a fresh CSPRNG salt is generated
	// so the raw network_id is never emitted.
	ScopeSalt []byte
}

// PrivacyPreservingNetworkSummary is a public/diagnostic aggregate summary
// strictly separated from private records: it carries zero member IDs, zero
// display names, zero login emails, zero counterparties, zero raw network IDs,
// and zero exact transaction timestamps.
type PrivacyPreservingNetworkSummary struct {
	SchemaVersion        string           `json:"schema_version"`
	BlindedScopeID       string           `json:"blinded_scope_id"`
	AsOfBucketDate       string           `json:"as_of_bucket_date"`
	DelayWindowSeconds   int64            `json:"delay_window_seconds"`
	MinCohort            int              `json:"min_cohort"`
	CohortSuppressed     bool             `json:"cohort_suppressed"`
	ActiveMemberCohort   int              `json:"active_member_cohort,omitempty"`
	DelayedTradeCount    int64            `json:"delayed_trade_count,omitempty"`
	DelayedVolumeMinor   int64            `json:"delayed_volume_minor,omitempty"`
	OpenDisputeCount     int64            `json:"open_dispute_count,omitempty"`
	AmountBuckets        map[string]int64 `json:"amount_buckets,omitempty"`
	LedgerSeqAtCutoff    int64            `json:"ledger_seq_at_cutoff,omitempty"`
	ConservationVerified bool             `json:"conservation_verified"`
}

// BuildPrivacyPreservingNetworkSummary produces a public/admin aggregate
// summary from SQLite enforcing:
//  1. strict separation of public vs private records (no PII, names, emails,
//     counterparties, raw network IDs, or exact transaction timestamps),
//  2. delayed activity disclosure excluding trades settled after
//     now - opts.DelayWindow, and
//  3. minimum cohort suppression when active non-erased members < MinCohort.
func BuildPrivacyPreservingNetworkSummary(
	ctx context.Context,
	db *sql.DB,
	networkID string,
	opts DelayedSummaryOptions,
	now time.Time,
) (*PrivacyPreservingNetworkSummary, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database handle", ErrInvalidRequest)
	}
	if networkID == "" || hasControlChars(networkID) {
		return nil, fmt.Errorf("%w: invalid network ID", ErrInvalidRequest)
	}
	nowUTC := now.UTC()
	nowMs := nowUTC.UnixMilli()
	if nowMs <= 0 {
		return nil, fmt.Errorf("%w: timestamp must be positive UTC", ErrInvalidRequest)
	}
	if opts.DelayWindow < 0 {
		return nil, fmt.Errorf("%w: negative delay window", ErrInvalidRequest)
	}
	if opts.MinCohort < 0 {
		return nil, fmt.Errorf("%w: negative min cohort", ErrInvalidRequest)
	}
	minCohort := opts.MinCohort
	if minCohort == 0 {
		minCohort = DefaultMinCohort
	}

	var salt []byte
	if len(opts.ScopeSalt) == 0 {
		salt = make([]byte, disclosure.FieldSaltSize)
		if _, err := rand.Read(salt); err != nil {
			return nil, fmt.Errorf("privacyapp: CSPRNG failure: %w", err)
		}
	} else {
		salt = make([]byte, len(opts.ScopeSalt))
		copy(salt, opts.ScopeSalt)
	}
	defer clear(salt)

	blindedScope, err := disclosure.BlindedScopeID(networkID, salt)
	if err != nil {
		return nil, err
	}

	delayMs := opts.DelayWindow.Milliseconds()
	cutoffMs := nowMs - delayMs
	if cutoffMs < 0 {
		cutoffMs = 0
	}
	cutoffDate := time.UnixMilli(cutoffMs).UTC().Format("2006-01-02")

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// Confirm the target network exists without exposing its ID or slug.
	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM networks WHERE id = ?`, networkID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: network", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}

	// Count active non-erased members to evaluate cohort suppression.
	var activeCohort int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM members m
		LEFT JOIN member_erasures me ON me.member_id = m.id
		WHERE m.network_id = ? AND m.status = 'active' AND me.member_id IS NULL`,
		networkID).Scan(&activeCohort); err != nil {
		return nil, err
	}

	// Exact big.Int zero-sum check is safe to expose as a boolean invariant.
	balRows, err := tx.QueryContext(ctx, `SELECT balance FROM accounts WHERE network_id = ?`, networkID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = balRows.Close() }()
	totalBal := new(big.Int)
	for balRows.Next() {
		var bal int64
		if err := balRows.Scan(&bal); err != nil {
			return nil, err
		}
		totalBal.Add(totalBal, big.NewInt(bal))
	}
	if err := balRows.Err(); err != nil {
		return nil, err
	}
	if err := balRows.Close(); err != nil {
		return nil, err
	}

	summary := &PrivacyPreservingNetworkSummary{
		SchemaVersion:        DelayedSummarySchemaV1,
		BlindedScopeID:       blindedScope,
		AsOfBucketDate:       cutoffDate,
		DelayWindowSeconds:   int64(opts.DelayWindow / time.Second),
		MinCohort:            minCohort,
		CohortSuppressed:     activeCohort < minCohort,
		ConservationVerified: totalBal.Sign() == 0,
	}

	if summary.CohortSuppressed {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return summary, nil
	}

	var tradeCount, volumeMinor, maxLedgerSeq int64
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(amount), 0), COALESCE(MAX(ledger_seq), 0)
		FROM transactions
		WHERE network_id = ? AND kind = 'trade' AND status = 'completed'
		  AND completed_at IS NOT NULL AND completed_at <= ?`,
		networkID, cutoffMs).Scan(&tradeCount, &volumeMinor, &maxLedgerSeq); err != nil {
		return nil, err
	}

	var smallCount, medCount, largeCount int64
	if err := tx.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN amount < 100 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN amount >= 100 AND amount < 1000 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN amount >= 1000 THEN 1 ELSE 0 END), 0)
		FROM transactions
		WHERE network_id = ? AND kind = 'trade' AND status = 'completed'
		  AND completed_at IS NOT NULL AND completed_at <= ?`,
		networkID, cutoffMs).Scan(&smallCount, &medCount, &largeCount); err != nil {
		return nil, err
	}

	var openDisputes int64
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM disputes
		WHERE network_id = ? AND status IN ('open', 'under_review', 'posting_pending')
		  AND opened_at <= ?`,
		networkID, cutoffMs).Scan(&openDisputes); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	summary.ActiveMemberCohort = activeCohort
	summary.DelayedTradeCount = tradeCount
	summary.DelayedVolumeMinor = volumeMinor
	summary.OpenDisputeCount = openDisputes
	summary.LedgerSeqAtCutoff = maxLedgerSeq
	summary.AmountBuckets = map[string]int64{
		"<100":    smallCount,
		"100-999": medCount,
		"1000+":   largeCount,
	}
	return summary, nil
}
