package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/recoveryapp"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web"
)

const (
	defaultRecoveryCeremonyListLimit = 50
	maxRecoveryCeremonyListLimit     = 200
)

// recoveryWebBridge implements web.RecoveryWebBridge using strictly read-only
// SQLite handles and recoveryapp read queries. Private signing keys are never
// loaded, accepted, or exposed in the web tier (ARC-002).
type recoveryWebBridge struct {
	dbPath string
}

var _ web.RecoveryWebBridge = (*recoveryWebBridge)(nil)

func newRecoveryWebBridge(dbPath string) *recoveryWebBridge {
	return &recoveryWebBridge{dbPath: strings.TrimSpace(dbPath)}
}

func init() {
	extraWebOptionWirers = append(extraWebOptionWirers, func(cfg *Config, _ *service.Service, opts *web.Options) {
		if cfg == nil || opts == nil {
			return
		}
		if strings.TrimSpace(cfg.Database) == "" {
			return
		}
		opts.Recovery = newRecoveryWebBridge(cfg.Database)
	})
}

// listOperatorKeysReadOnly queries operator_signing_keys strictly read-only
// through openReadOnly + PRAGMA query_only = ON + recoveryapp.ListOperatorKeys.
func listOperatorKeysReadOnly(ctx context.Context, dbPath string, activeOnly bool) ([]recoveryapp.OperatorSigningKey, error) {
	db, err := openReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, `PRAGMA query_only = ON`); err != nil {
		return nil, fmt.Errorf("recovery read-only pragma: %w", err)
	}
	var exists int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'operator_signing_keys'`).Scan(&exists); err != nil {
		return nil, err
	}
	if exists == 0 {
		return []recoveryapp.OperatorSigningKey{}, nil
	}
	return recoveryapp.ListOperatorKeys(ctx, db, activeOnly)
}

// listRecoveryCeremoniesReadOnly queries recovery_ceremonies and approvals
// strictly read-only through openReadOnly + PRAGMA query_only = ON +
// recoveryapp.ListRecoveryCeremonies.
func listRecoveryCeremoniesReadOnly(ctx context.Context, dbPath, status string, limit int) ([]recoveryapp.PortableRecoveryCeremony, error) {
	db, err := openReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, `PRAGMA query_only = ON`); err != nil {
		return nil, fmt.Errorf("recovery read-only pragma: %w", err)
	}
	var exists int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'recovery_ceremonies'`).Scan(&exists); err != nil {
		return nil, err
	}
	if exists == 0 {
		return []recoveryapp.PortableRecoveryCeremony{}, nil
	}
	return recoveryapp.ListRecoveryCeremonies(ctx, db, status, limit)
}

func (b *recoveryWebBridge) ListOperatorKeys(ctx context.Context, activeOnly bool) ([]recoveryapp.OperatorSigningKey, error) {
	if b == nil || b.dbPath == "" {
		return nil, errors.New("recovery web bridge: database path not configured")
	}
	return listOperatorKeysReadOnly(ctx, b.dbPath, activeOnly)
}

func (b *recoveryWebBridge) ListCeremonies(ctx context.Context, status string, limit int) ([]recoveryapp.PortableRecoveryCeremony, error) {
	if b == nil || b.dbPath == "" {
		return nil, errors.New("recovery web bridge: database path not configured")
	}
	if limit <= 0 {
		limit = defaultRecoveryCeremonyListLimit
	} else if limit > maxRecoveryCeremonyListLimit {
		limit = maxRecoveryCeremonyListLimit
	}
	return listRecoveryCeremoniesReadOnly(ctx, b.dbPath, strings.TrimSpace(status), limit)
}

func (b *recoveryWebBridge) MigrationCompatibility(ctx context.Context, now time.Time) (*recoveryapp.MigrationCompatibilityReport, error) {
	if b == nil || b.dbPath == "" {
		return nil, errors.New("recovery web bridge: database path not configured")
	}
	rep, err := recoveryapp.VerifyMigrationCompatibilityAt(ctx, b.dbPath, now.UTC())
	if err != nil {
		return nil, err
	}
	if rep != nil && rep.DBPath != "" {
		rep.DBPath = filepath.Base(rep.DBPath)
	}
	return rep, nil
}

func (b *recoveryWebBridge) Investigate(ctx context.Context, networkSlug string, now time.Time) (*recoveryapp.IncidentReport, error) {
	if b == nil || b.dbPath == "" {
		return nil, errors.New("recovery web bridge: database path not configured")
	}
	rep, err := recoveryapp.InvestigateIncident(ctx, b.dbPath, recoveryapp.InvestigateOptions{
		InstanceID:      "default",
		CheckMigrations: false,
		Now:             now.UTC(),
	})
	if err != nil {
		return nil, err
	}
	if rep == nil {
		return nil, nil
	}
	// Strip host directory path before returning to the web adapter.
	if rep.DBPath != "" {
		rep.DBPath = filepath.Base(rep.DBPath)
	}
	return scopeIncidentReportBySlug(rep, strings.TrimSpace(networkSlug)), nil
}

// scopeIncidentReportBySlug keeps Investigate strictly privacy-preserving and
// prevents cross-network metadata leakage when viewed by one network's
// administrator. When networkSlug is empty, all networks' non-PII summaries
// remain included.
func scopeIncidentReportBySlug(rep *recoveryapp.IncidentReport, networkSlug string) *recoveryapp.IncidentReport {
	if rep == nil || networkSlug == "" {
		return rep
	}
	out := *rep
	multiNetwork := len(rep.LedgerAnomalies) > 1

	var targetNetID string
	scopedLedger := make([]recoveryapp.LedgerAnomalySummary, 0, 1)
	for _, la := range rep.LedgerAnomalies {
		if la.Slug == networkSlug {
			targetNetID = la.NetworkID
			scopedLedger = append(scopedLedger, la)
		}
	}
	out.LedgerAnomalies = scopedLedger

	// Scope break-glass summaries to the requested network only.
	var bg recoveryapp.BreakGlassIncidentSection
	if !multiNetwork && targetNetID != "" {
		bg.PendingNotices = rep.BreakGlass.PendingNotices
	}
	for _, s := range rep.BreakGlass.Sessions {
		if targetNetID == "" || s.NetworkID != targetNetID {
			continue
		}
		bg.Sessions = append(bg.Sessions, s)
		bg.TotalSessions++
		if s.Live {
			bg.LiveSessions++
		}
		if s.OverdueReport {
			bg.OverdueReports++
		}
		if !s.Live && s.ReviewCount == 0 {
			bg.SessionsWithoutReview++
		}
	}
	out.BreakGlass = bg

	// Scope operator authorization requests to the requested network only.
	var oa recoveryapp.OperatorAuthIncidentSection
	for _, r := range rep.OperatorAuth.Requests {
		if targetNetID == "" || r.NetworkID != targetNetID {
			continue
		}
		oa.Requests = append(oa.Requests, r)
		switch r.Status {
		case "pending":
			oa.PendingCount++
		case "approved":
			oa.ApprovedCount++
		case "consumed":
			oa.ConsumedCount++
		case "rejected":
			oa.RejectedCount++
		case "expired":
			oa.ExpiredCount++
		}
	}
	out.OperatorAuth = oa

	// Recompute Clean for the scoped view so platform faults and this network's
	// anomalies remain visible without attributing unrelated networks' issues.
	clean := out.IntegrityOK && out.PlatformAuditOK && out.ForeignKeyViolations == 0 && out.BreakGlass.OverdueReports == 0
	for _, la := range out.LedgerAnomalies {
		if len(la.Findings) > 0 || la.CommitmentError != "" {
			clean = false
			break
		}
	}
	out.Clean = clean
	return &out
}
