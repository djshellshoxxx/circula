package web

import (
	"context"
	"crypto/ecdh"
	"time"

	"github.com/djshellshoxxx/circula/internal/econapp"
	"github.com/djshellshoxxx/circula/internal/privacyapp"
	"github.com/djshellshoxxx/circula/internal/recoveryapp"
	"github.com/djshellshoxxx/circula/internal/statebridge"
	"github.com/djshellshoxxx/circula/internal/statecommit"
)

// EconWebBridge connects the HTML adapter to Circula's deterministic economic
// and Sponsorship Credit engine without exposing database handles to internal/web
// (ARC-002).
type EconWebBridge interface {
	GetConfig(ctx context.Context, networkID string) (econapp.EconPolicyConfig, error)
	SetConfig(ctx context.Context, in econapp.SetEconPolicyConfigInput, now time.Time) (econapp.EconPolicyConfig, error)
	Evaluate(ctx context.Context, networkID string, now time.Time) (*econapp.NetworkEconomicReport, error)
	Reconcile(ctx context.Context, networkID string, now time.Time) (*econapp.ReconciliationReport, error)
	PostSponsorship(ctx context.Context, in econapp.SponsorshipDonationInput, now time.Time) (*econapp.SponsorshipDonationResult, error)
	PostPromoGrant(ctx context.Context, in econapp.PromoGrantInput, now time.Time) (*econapp.PromoGrantResult, error)
}

// PrivacyWebBridge connects the HTML adapter to Circula's selective disclosure,
// delayed activity summary, and forward-secret ephemeral messaging engine
// without storing member private keys on the server (ARC-002).
type PrivacyWebBridge interface {
	ExportDisclosure(ctx context.Context, req privacyapp.SelectiveExportRequest, now time.Time) (*privacyapp.SelectiveExportResult, error)
	DelayedSummary(ctx context.Context, networkID string, now time.Time) (*privacyapp.PrivacyPreservingNetworkSummary, error)
	SendMessage(ctx context.Context, req privacyapp.SendMessageRequest, now time.Time) (*privacyapp.EncryptedMessage, error)
	ListMessages(ctx context.Context, networkID, recipientMemberID string, now time.Time) ([]privacyapp.EncryptedMessage, error)
	DecryptMessage(msg privacyapp.EncryptedMessage, recipientPriv *ecdh.PrivateKey, now time.Time) ([]byte, error)
	PurgeExpiredMessages(ctx context.Context, now time.Time) (int64, error)
}

// StateWebBridge connects the HTML adapter to read-only cryptographic state
// commitments, inclusion proofs, and offline verification evidence exports
// (ARC-002).
type StateWebBridge interface {
	CommitNetwork(ctx context.Context, networkID string, now time.Time) (*statebridge.StateCommitmentReport, error)
	ExportEvidence(ctx context.Context, networkID string, now time.Time) (*statebridge.AuthenticatedStateExport, error)
	EntryInclusionProof(ctx context.Context, networkID, entryID string, now time.Time) (*statecommit.InclusionProof, *statecommit.StateCommitment, error)
}

// RecoveryWebBridge connects the HTML adapter to read-only distributed recovery
// key registry, 2-of-3 quorum ceremony inspection, migration compatibility, and
// privacy-preserving incident diagnostics (ARC-002). Private keys are never
// accepted or stored by this bridge.
type RecoveryWebBridge interface {
	ListOperatorKeys(ctx context.Context, activeOnly bool) ([]recoveryapp.OperatorSigningKey, error)
	ListCeremonies(ctx context.Context, status string, limit int) ([]recoveryapp.PortableRecoveryCeremony, error)
	MigrationCompatibility(ctx context.Context, now time.Time) (*recoveryapp.MigrationCompatibilityReport, error)
	Investigate(ctx context.Context, networkSlug string, now time.Time) (*recoveryapp.IncidentReport, error)
}
