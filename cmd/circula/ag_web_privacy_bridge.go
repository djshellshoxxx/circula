package main

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/privacyapp"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/web"
)

const (
	webPrivacyIssuerID      = "circula-web-issuer"
	webPrivacyDelayedWindow = 24 * time.Hour
	webPrivacySignerDomain  = "circula.web.privacy.issuer-ed25519.v1\x00"
	webPrivacyScopeDomain   = "circula.web.privacy.pseudonym-scope.v1\x00"
)

func init() {
	extraWebOptionWirers = append(extraWebOptionWirers, func(cfg *Config, _ *service.Service, opts *web.Options) {
		if cfg == nil || cfg.Database == "" || opts == nil {
			return
		}
		if len(opts.CSRFKey) >= disclosure.MinScopeKeySize && !statecommit.IsAllZeroBytes(opts.CSRFKey) {
			opts.Privacy = newPrivacyWebBridgeWithMaster(cfg.Database, opts.CSRFKey)
			return
		}
		opts.Privacy = newPrivacyWebBridge(cfg.Database)
	})
}

var _ web.PrivacyWebBridge = (*privacyWebBridge)(nil)

// privacyWebBridge adapts internal/privacyapp to web.PrivacyWebBridge for the
// composition root without exposing SQLite handles to internal/web (ARC-002).
// Member X25519 private keys and message plaintext are never stored.
type privacyWebBridge struct {
	dbPath   string
	signer   *disclosure.BundleSigner
	scopeKey []byte
	initErr  error
}

// newPrivacyWebBridge constructs a privacy web bridge backed by dbPath using
// fresh in-memory CSPRNG issuer and pseudonym-scoping keys.
func newPrivacyWebBridge(dbPath string) *privacyWebBridge {
	master := make([]byte, disclosure.MinScopeKeySize)
	if _, err := rand.Read(master); err != nil {
		return &privacyWebBridge{dbPath: dbPath, initErr: fmt.Errorf("privacy bridge CSPRNG: %w", err)}
	}
	defer clear(master)
	return newPrivacyWebBridgeWithMaster(dbPath, master)
}

// newPrivacyWebBridgeWithMaster derives domain-separated issuer signing and
// pseudonym-scoping keys from master via HMAC-SHA256 so the server's issuer
// public key and audience-scoped pseudonyms stay stable across restarts without
// writing additional secret files.
func newPrivacyWebBridgeWithMaster(dbPath string, master []byte) *privacyWebBridge {
	if len(master) < disclosure.MinScopeKeySize || statecommit.IsAllZeroBytes(master) {
		return &privacyWebBridge{dbPath: dbPath, initErr: errors.New("privacy bridge master key invalid")}
	}
	signSeed := deriveBridgeKey(master, webPrivacySignerDomain)
	defer clear(signSeed)
	scopeKey := deriveBridgeKey(master, webPrivacyScopeDomain)
	b, err := newPrivacyWebBridgeWithKeys(dbPath, webPrivacyIssuerID, signSeed, scopeKey)
	clear(scopeKey)
	if err != nil {
		return &privacyWebBridge{dbPath: dbPath, initErr: err}
	}
	return b
}

// newPrivacyWebBridgeWithKeys constructs a privacy web bridge with explicit
// issuer signing seed and pairwise pseudonym scope key.
func newPrivacyWebBridgeWithKeys(dbPath, issuerID string, signSeed, scopeKey []byte) (*privacyWebBridge, error) {
	if dbPath == "" {
		return nil, errors.New("privacy bridge requires database path")
	}
	if len(scopeKey) < disclosure.MinScopeKeySize || statecommit.IsAllZeroBytes(scopeKey) {
		return nil, disclosure.ErrInvalidScopeKey
	}
	signer, err := disclosure.NewBundleSigner(issuerID, signSeed)
	if err != nil {
		return nil, err
	}
	scopeCopy := make([]byte, len(scopeKey))
	copy(scopeCopy, scopeKey)
	return &privacyWebBridge{
		dbPath:   dbPath,
		signer:   signer,
		scopeKey: scopeCopy,
	}, nil
}

func deriveBridgeKey(master []byte, domainLabel string) []byte {
	mac := hmac.New(sha256.New, master)
	mac.Write([]byte(domainLabel))
	return mac.Sum(nil)
}

// DisclosureIssuerInfo returns the public issuer identifier and lowercase hex
// Ed25519 verification key for offline disclosure verification.
func (b *privacyWebBridge) DisclosureIssuerInfo() (issuerID, publicKeyHex string) {
	if b == nil || b.signer == nil {
		return "", ""
	}
	return b.signer.IssuerID(), b.signer.PublicKeyHex()
}

// IssuerPublicKey returns a copy of the issuer's 32-byte Ed25519 public key.
func (b *privacyWebBridge) IssuerPublicKey() ([ed25519.PublicKeySize]byte, bool) {
	if b == nil || b.signer == nil {
		return [ed25519.PublicKeySize]byte{}, false
	}
	return b.signer.PublicKey(), true
}

// Close scrubs in-memory server issuer and scope key material.
func (b *privacyWebBridge) Close() {
	if b == nil {
		return
	}
	if b.signer != nil {
		b.signer.Close()
	}
	clear(b.scopeKey)
	b.scopeKey = nil
}

// ExportDisclosure evaluates fail-closed authorization, signs a
// circula.disclosure.v1 bundle, and records a metadata-minimal receipt in
// disclosure_audit_log using a short-lived read-write SQLite handle.
func (b *privacyWebBridge) ExportDisclosure(
	ctx context.Context,
	req privacyapp.SelectiveExportRequest,
	now time.Time,
) (*privacyapp.SelectiveExportResult, error) {
	if b == nil || b.dbPath == "" {
		return nil, errors.New("privacy bridge not configured")
	}
	if b.initErr != nil {
		return nil, b.initErr
	}
	if b.signer == nil {
		return nil, disclosure.ErrSignerClosed
	}
	if len(req.ScopeKey) == 0 {
		scopeCopy := make([]byte, len(b.scopeKey))
		copy(scopeCopy, b.scopeKey)
		defer clear(scopeCopy)
		req.ScopeKey = scopeCopy
	}
	db, err := openRaw(b.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	return privacyapp.ExportSelectiveDisclosure(ctx, db, req, b.signer, now)
}

// DelayedSummary reads a cohort-suppressed, delayed aggregate network summary
// using a short-lived strictly read-only SQLite handle.
func (b *privacyWebBridge) DelayedSummary(
	ctx context.Context,
	networkID string,
	now time.Time,
) (*privacyapp.PrivacyPreservingNetworkSummary, error) {
	if b == nil || b.dbPath == "" {
		return nil, errors.New("privacy bridge not configured")
	}
	db, err := openReadOnly(b.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	return privacyapp.BuildPrivacyPreservingNetworkSummary(ctx, db, networkID, privacyapp.DelayedSummaryOptions{
		DelayWindow: webPrivacyDelayedWindow,
		MinCohort:   privacyapp.DefaultMinCohort,
	}, now)
}

// SendMessage encrypts a message with a fresh ephemeral X25519 key pair and
// stores only ciphertext and context-bound metadata via a short-lived SQLite handle.
func (b *privacyWebBridge) SendMessage(
	ctx context.Context,
	req privacyapp.SendMessageRequest,
	now time.Time,
) (*privacyapp.EncryptedMessage, error) {
	if b == nil || b.dbPath == "" {
		return nil, errors.New("privacy bridge not configured")
	}
	db, err := openRaw(b.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	return privacyapp.SendEncryptedMessage(ctx, db, req, now)
}

// ListMessages reads unexpired ciphertext envelopes addressed to recipientMemberID
// using a short-lived strictly read-only SQLite handle.
func (b *privacyWebBridge) ListMessages(
	ctx context.Context,
	networkID, recipientMemberID string,
	now time.Time,
) ([]privacyapp.EncryptedMessage, error) {
	if b == nil || b.dbPath == "" {
		return nil, errors.New("privacy bridge not configured")
	}
	db, err := openReadOnly(b.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	return privacyapp.ListEncryptedMessagesForRecipient(ctx, db, networkID, recipientMemberID, now)
}

// DecryptMessage decrypts msg strictly in memory without opening SQLite.
func (b *privacyWebBridge) DecryptMessage(
	msg privacyapp.EncryptedMessage,
	recipientPriv *ecdh.PrivateKey,
	now time.Time,
) ([]byte, error) {
	return privacyapp.DecryptEncryptedMessage(&msg, recipientPriv, now)
}

// PurgeExpiredMessages deletes expired encrypted ephemeral message rows using a
// short-lived SQLite handle.
func (b *privacyWebBridge) PurgeExpiredMessages(ctx context.Context, now time.Time) (int64, error) {
	if b == nil || b.dbPath == "" {
		return 0, errors.New("privacy bridge not configured")
	}
	db, err := openRaw(b.dbPath)
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	return privacyapp.PurgeExpiredMessages(ctx, db, now)
}
