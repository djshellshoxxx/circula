package main

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/statebridge"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/web"
)

func init() {
	extraWebOptionWirers = append(extraWebOptionWirers, func(cfg *Config, _ *service.Service, opts *web.Options) {
		if cfg == nil || opts == nil || strings.TrimSpace(cfg.Database) == "" {
			return
		}
		opts.State = newStateWebBridge(cfg.Database, cfg.PublicBaseURL)
	})
}

// stateWebBridge implements web.StateWebBridge using strictly read-only SQLite
// handles opened through cmd/circula/schema.go (openReadOnly). It never
// mutates SQLite state or WAL files and keeps storage drivers out of
// internal/web (ARC-002).
type stateWebBridge struct {
	dbPath     string
	instanceID string
}

var _ web.StateWebBridge = (*stateWebBridge)(nil)

func newStateWebBridge(dbPath, publicBaseURL string) *stateWebBridge {
	return &stateWebBridge{
		dbPath:     strings.TrimSpace(dbPath),
		instanceID: deriveStateInstanceID(publicBaseURL),
	}
}

func deriveStateInstanceID(publicBaseURL string) string {
	trimmed := strings.TrimSpace(publicBaseURL)
	if trimmed == "" {
		return statebridge.DefaultInstanceID
	}
	if u, err := url.Parse(trimmed); err == nil && u.Host != "" {
		return strings.ToLower(u.Host)
	}
	return trimmed
}

func (b *stateWebBridge) extractOptions(now time.Time) statebridge.ExtractOptions {
	asOf := now
	if !asOf.IsZero() {
		asOf = asOf.UTC()
	}
	return statebridge.ExtractOptions{
		InstanceID: b.instanceID,
		AsOf:       asOf,
	}
}

// CommitNetwork computes the canonical StateCommitment and full ledger
// reconciliation report for networkID using a read-only SQLite snapshot.
func (b *stateWebBridge) CommitNetwork(ctx context.Context, networkID string, now time.Time) (*statebridge.StateCommitmentReport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db, err := openReadOnly(b.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()

	return statebridge.BuildStateCommitmentFromDB(ctx, db, networkID, b.extractOptions(now))
}

// ExportEvidence produces a self-contained offline verifiable
// AuthenticatedStateExport bundle compatible with `circula state-verify-offline`,
// `circula-verify-proto`, and Rust `circula-verify`, strictly read-only.
func (b *stateWebBridge) ExportEvidence(ctx context.Context, networkID string, now time.Time) (*statebridge.AuthenticatedStateExport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db, err := openReadOnly(b.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()

	return statebridge.ExportAuthenticatedState(ctx, db, networkID, statebridge.ExportOptions{
		ExtractOptions: b.extractOptions(now),
	})
}

// EntryInclusionProof extracts a read-only snapshot, builds the canonical
// StateCommitment, and returns an RFC 6962 inclusion proof for entryID.
// If entryID does not match an entry_id directly, it resolves the first
// canonical entry belonging to a posted transaction whose tx_id equals entryID.
func (b *stateWebBridge) EntryInclusionProof(ctx context.Context, networkID, entryID string, now time.Time) (*statecommit.InclusionProof, *statecommit.StateCommitment, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	target := strings.TrimSpace(entryID)
	if target == "" {
		return nil, nil, fmt.Errorf("%w: entry or transaction id is required", statebridge.ErrInvalidOptions)
	}
	db, err := openReadOnly(b.dbPath)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = db.Close() }()

	state, err := statebridge.ExtractNetworkSnapshot(ctx, db, networkID, b.extractOptions(now))
	if err != nil {
		return nil, nil, err
	}
	commitment, err := statecommit.BuildStateCommitment(state.CommitInput)
	if err != nil {
		return nil, nil, err
	}

	resolvedEntryID := resolveEntryIDOrFirstTxEntry(state.CommitInput.Entries, target)
	if resolvedEntryID == "" {
		return nil, commitment, fmt.Errorf("%w: no ledger entry matches %q", statecommit.ErrEntryTampered, target)
	}
	proof, err := statebridge.ComputeEntryInclusionProof(state.CommitInput, resolvedEntryID)
	if err != nil {
		return nil, commitment, err
	}
	return proof, commitment, nil
}

func resolveEntryIDOrFirstTxEntry(entries []statecommit.EntryRecord, ref string) string {
	sorted := statebridge.CanonicalSortedEntries(entries)
	for _, e := range sorted {
		if e.EntryID == ref {
			return e.EntryID
		}
	}
	for _, e := range sorted {
		if e.TxID == ref {
			return e.EntryID
		}
	}
	return ""
}
