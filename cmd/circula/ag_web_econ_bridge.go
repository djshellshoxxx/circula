package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/econapp"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web"
)

func init() {
	extraWebOptionWirers = append(extraWebOptionWirers, func(cfg *Config, _ *service.Service, opts *web.Options) {
		if cfg == nil || opts == nil || strings.TrimSpace(cfg.Database) == "" {
			return
		}
		if opts.Econ == nil {
			opts.Econ = newEconWebBridge(cfg.Database)
		}
	})
}

// econWebBridge implements web.EconWebBridge using short-lived SQLite handles
// obtained via schema.go (openReadOnly for reads, openRaw for writes) so the
// web adapter never imports database/sql or storage packages (ARC-002) and
// avoids long-lived SQLite lock contention with the main store.
type econWebBridge struct {
	dbPath string
}

var _ web.EconWebBridge = (*econWebBridge)(nil)

func newEconWebBridge(dbPath string) web.EconWebBridge {
	return &econWebBridge{dbPath: strings.TrimSpace(dbPath)}
}

func (b *econWebBridge) GetConfig(ctx context.Context, networkID string) (econapp.EconPolicyConfig, error) {
	if b.dbPath == "" {
		return econapp.EconPolicyConfig{}, fmt.Errorf("%w: database path is empty", econapp.ErrInvalidConfig)
	}
	db, err := openReadOnly(b.dbPath)
	if err != nil {
		return econapp.EconPolicyConfig{}, err
	}
	defer func() { _ = db.Close() }()
	return econapp.GetEconPolicyConfig(ctx, db, networkID)
}

func (b *econWebBridge) SetConfig(ctx context.Context, in econapp.SetEconPolicyConfigInput, now time.Time) (econapp.EconPolicyConfig, error) {
	if b.dbPath == "" {
		return econapp.EconPolicyConfig{}, fmt.Errorf("%w: database path is empty", econapp.ErrInvalidConfig)
	}
	db, err := openRaw(b.dbPath)
	if err != nil {
		return econapp.EconPolicyConfig{}, err
	}
	defer func() { _ = db.Close() }()
	return econapp.SetEconPolicyConfig(ctx, db, in, now)
}

func (b *econWebBridge) Evaluate(ctx context.Context, networkID string, now time.Time) (*econapp.NetworkEconomicReport, error) {
	if b.dbPath == "" {
		return nil, fmt.Errorf("%w: database path is empty", econapp.ErrInvalidConfig)
	}
	db, err := openReadOnly(b.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()

	cfg, err := econapp.GetEconPolicyConfig(ctx, db, networkID)
	if err != nil {
		return nil, err
	}
	return econapp.EvaluateNetworkEconomics(ctx, db, networkID, diagnosticStandingPolicy(cfg), now)
}

func (b *econWebBridge) Reconcile(ctx context.Context, networkID string, now time.Time) (*econapp.ReconciliationReport, error) {
	if b.dbPath == "" {
		return nil, fmt.Errorf("%w: database path is empty", econapp.ErrInvalidConfig)
	}
	db, err := openReadOnly(b.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()

	rep, err := econapp.ReconcileNetworkEconomics(ctx, db, networkID, now)
	if err != nil {
		return nil, err
	}
	if econRep, evalErr := econapp.EvaluateNetworkEconomics(ctx, db, networkID, diagnosticStandingPolicy(rep.Config), rep.CheckedAt); evalErr == nil {
		summary := econRep.AbuseSummary
		rep.AbuseSummary = &summary
	}
	return rep, nil
}

func (b *econWebBridge) PostSponsorship(ctx context.Context, in econapp.SponsorshipDonationInput, now time.Time) (*econapp.SponsorshipDonationResult, error) {
	if b.dbPath == "" {
		return nil, fmt.Errorf("%w: database path is empty", econapp.ErrInvalidConfig)
	}
	db, err := openRaw(b.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	return econapp.PostSponsorshipDonation(ctx, db, in, now)
}

func (b *econWebBridge) PostPromoGrant(ctx context.Context, in econapp.PromoGrantInput, now time.Time) (*econapp.PromoGrantResult, error) {
	if b.dbPath == "" {
		return nil, fmt.Errorf("%w: database path is empty", econapp.ErrInvalidConfig)
	}
	db, err := openRaw(b.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	return econapp.PostFundedPromoGrant(ctx, db, in, now)
}
