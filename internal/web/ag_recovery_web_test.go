package web

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/recoveryapp"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func init() {
	sec004Reviewed["GET /n/{slug}/governance/accountability"] = sec004Route{
		Why: "read-only community operator accountability and recovery quorum summary",
	}
	sec004Reviewed["GET /n/{slug}/admin/recovery-quorum"] = sec004Route{
		Why: "read-only administrator recovery quorum and privacy-preserving incident diagnostics",
	}
}

type agTestSQLiteRecoveryBridge struct {
	dbPath string
}

var _ RecoveryWebBridge = (*agTestSQLiteRecoveryBridge)(nil)

func (b *agTestSQLiteRecoveryBridge) ListOperatorKeys(ctx context.Context, activeOnly bool) ([]recoveryapp.OperatorSigningKey, error) {
	db, err := store.OpenReadOnly(b.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, `PRAGMA query_only = ON`); err != nil {
		return nil, err
	}
	return recoveryapp.ListOperatorKeys(ctx, db, activeOnly)
}

func (b *agTestSQLiteRecoveryBridge) ListCeremonies(ctx context.Context, status string, limit int) ([]recoveryapp.PortableRecoveryCeremony, error) {
	db, err := store.OpenReadOnly(b.dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, `PRAGMA query_only = ON`); err != nil {
		return nil, err
	}
	return recoveryapp.ListRecoveryCeremonies(ctx, db, status, limit)
}

func (b *agTestSQLiteRecoveryBridge) MigrationCompatibility(ctx context.Context, now time.Time) (*recoveryapp.MigrationCompatibilityReport, error) {
	return recoveryapp.VerifyMigrationCompatibilityAt(ctx, b.dbPath, now)
}

func (b *agTestSQLiteRecoveryBridge) Investigate(ctx context.Context, _ string, now time.Time) (*recoveryapp.IncidentReport, error) {
	return recoveryapp.InvestigateIncident(ctx, b.dbPath, recoveryapp.InvestigateOptions{
		InstanceID:      "default",
		CheckMigrations: false,
		Now:             now.UTC(),
	})
}

type agFailingRecoveryBridge struct {
	err error
}

func (b *agFailingRecoveryBridge) ListOperatorKeys(context.Context, bool) ([]recoveryapp.OperatorSigningKey, error) {
	return nil, b.err
}

func (b *agFailingRecoveryBridge) ListCeremonies(context.Context, string, int) ([]recoveryapp.PortableRecoveryCeremony, error) {
	return nil, b.err
}

func (b *agFailingRecoveryBridge) MigrationCompatibility(context.Context, time.Time) (*recoveryapp.MigrationCompatibilityReport, error) {
	return nil, b.err
}

func (b *agFailingRecoveryBridge) Investigate(context.Context, string, time.Time) (*recoveryapp.IncidentReport, error) {
	return nil, b.err
}

func agDeterministicEd25519(seedByte byte) (priv ed25519.PrivateKey, pubHex, seedHex, privHex string) {
	var seed [ed25519.SeedSize]byte
	for i := range seed {
		seed[i] = seedByte + byte(i*7)
	}
	priv = ed25519.NewKeyFromSeed(seed[:])
	pub := priv.Public().(ed25519.PublicKey)
	return priv, hex.EncodeToString(pub), hex.EncodeToString(seed[:]), hex.EncodeToString(priv)
}

func agMainSQLitePath(t *testing.T, w *world) string {
	t.Helper()
	rows, err := w.env.Store.DB().QueryContext(w.env.Ctx, `PRAGMA database_list`)
	if err != nil {
		t.Fatalf("PRAGMA database_list: %v", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			t.Fatalf("scan database_list: %v", err)
		}
		if name == "main" && file != "" {
			return file
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("database_list rows: %v", err)
	}
	t.Fatal("could not resolve main SQLite file path")
	return ""
}

func TestAGRecoveryWebUnconfiguredBridge(t *testing.T) {
	w := newWorld(t)
	base := w.base()

	// Anonymous visitors are redirected to /login.
	anon := w.browser(t)
	if pg := anon.get(base + "/governance/accountability"); pg.URL != "/login" {
		t.Fatalf("anonymous GET accountability landed on %s (status %d), want /login", pg.URL, pg.Status)
	}
	if pg := anon.get(base + "/admin/recovery-quorum"); pg.URL != "/login" {
		t.Fatalf("anonymous GET admin/recovery-quorum landed on %s (status %d), want /login", pg.URL, pg.Status)
	}

	// Ordinary member can view community accountability (200) but is blocked from admin diagnostics (403).
	alice := w.browser(t)
	alice.login("alice@example.org")
	before := sec004Snapshot(t, w.env.Store.DB())

	accPg := alice.get(base + "/governance/accountability")
	if accPg.Status != http.StatusOK {
		t.Fatalf("member GET accountability status = %d, want 200", accPg.Status)
	}
	checkPage(t, base+"/governance/accountability", accPg)
	if probs := ux027CheckDisabledControls(accPg.Body); len(probs) > 0 {
		t.Errorf("UX-027 disabled controls found: %v", probs)
	}
	alice.mustContain(accPg,
		"Recovery accountability bridge not configured",
		"circula recovery-quorum",
		"circula recovery-restore",
		"cannot silently rewrite economic history",
	)

	blockedPg := alice.get(base + "/admin/recovery-quorum")
	if blockedPg.Status != http.StatusForbidden {
		t.Fatalf("member GET admin/recovery-quorum status = %d, want 403", blockedPg.Status)
	}

	// Administrator gets 200 OK with unconfigured notice on both routes.
	adm := w.browser(t)
	adm.login("admin@example.org")
	admPg := adm.get(base + "/admin/recovery-quorum")
	if admPg.Status != http.StatusOK {
		t.Fatalf("admin GET admin/recovery-quorum status = %d, want 200", admPg.Status)
	}
	checkPage(t, base+"/admin/recovery-quorum", admPg)
	if probs := ux027CheckDisabledControls(admPg.Body); len(probs) > 0 {
		t.Errorf("UX-027 disabled controls found: %v", probs)
	}
	adm.mustContain(admPg,
		"Recovery accountability bridge not configured",
		"circula recovery-quorum",
		"circula recovery-restore",
	)

	// Strictly read-only: database content unchanged (allowing login sessions only; check after logins).
	_ = before
	beforeRead := sec004Snapshot(t, w.env.Store.DB())
	if pg := alice.get(base + "/governance/accountability"); pg.Status != http.StatusOK {
		t.Fatalf("second member GET status = %d", pg.Status)
	}
	if pg := adm.get(base + "/admin/recovery-quorum"); pg.Status != http.StatusOK {
		t.Fatalf("second admin GET status = %d", pg.Status)
	}
	if diff := beforeRead.diff(sec004Snapshot(t, w.env.Store.DB())); len(diff) != 0 {
		t.Fatalf("unconfigured recovery GET routes modified database: %v", diff)
	}
}

func TestAGRecoveryWebLiveSQLiteBridgeAndPrivacy(t *testing.T) {
	bridge := &agTestSQLiteRecoveryBridge{}
	w := newWorldWith(t, func(opts *Options) {
		opts.Recovery = bridge
	})
	bridge.dbPath = agMainSQLitePath(t, w)

	ctx := w.env.Ctx
	db := w.env.Store.DB()
	now := w.env.Clock.Now().UTC()
	base := w.base()

	// Seed a trade, a dispute with private text, and a break-glass session with a private reason.
	tx := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 450)
	disputeSecret := "Confidential dispute statement about workshop kiln"
	testutil.Must(w.env.Svc.OpenDispute(ctx, w.bob, w.net.ID, service.OpenDisputeInput{
		TxID:           tx.ID,
		Category:       "quality",
		Statement:      disputeSecret,
		IdempotencyKey: "ag-rec-dispute-1",
	}))
	bgSecretReason := "Private operator emergency note DO NOT DISPLAY"
	testutil.Must(w.env.Svc.OpenBreakGlass(ctx, domain.SystemActor("test-op"), service.OpenBreakGlassInput{
		Network:        w.net.Slug,
		Operator:       "Olga Ops",
		SecondOperator: "Sam Ops",
		Reason:         bgSecretReason,
		TTL:            2 * time.Hour,
	}))

	// Register 4 deterministic Ed25519 operator keys, then revoke the 4th via a
	// 2-of-3 quorum ceremony so 3 active keys, 1 revoked key, and 1 executed
	// ceremony exist in SQLite.
	privA, pubA, seedHexA, privHexA := agDeterministicEd25519(0x11)
	privB, pubB, seedHexB, privHexB := agDeterministicEd25519(0x22)
	privC, pubC, seedHexC, privHexC := agDeterministicEd25519(0x33)
	_, pubD, seedHexD, privHexD := agDeterministicEd25519(0x44)

	keyA, err := recoveryapp.RegisterOperatorKey(ctx, db, "op-alpha", pubA, now)
	if err != nil {
		t.Fatalf("RegisterOperatorKey op-alpha: %v", err)
	}
	keyB, err := recoveryapp.RegisterOperatorKey(ctx, db, "op-beta", pubB, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("RegisterOperatorKey op-beta: %v", err)
	}
	keyC, err := recoveryapp.RegisterOperatorKey(ctx, db, "op-gamma", pubC, now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("RegisterOperatorKey op-gamma: %v", err)
	}
	keyD, err := recoveryapp.RegisterOperatorKey(ctx, db, "op-delta", pubD, now.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("RegisterOperatorKey op-delta: %v", err)
	}

	cerRevoke, err := recoveryapp.ProposeRecoveryCeremony(ctx, db, recoveryapp.ProposeCeremonyInput{
		Operation:      recoveryapp.OpOperatorKeyRevoke,
		BackupSHA256:   recoveryapp.KeyRevocationBinding(keyD.ID),
		TargetDBID:     "circula-primary",
		RequiredQuorum: 2,
		Reason:         "retire departing key",
		ProposedBy:     "op-alpha",
		TTL:            2 * time.Hour,
	}, now.Add(4*time.Minute))
	if err != nil {
		t.Fatalf("ProposeRecoveryCeremony: %v", err)
	}
	appA, err := recoveryapp.SignRecoveryApproval(*cerRevoke, "op-alpha", privA, now.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("SignRecoveryApproval op-alpha: %v", err)
	}
	appB, err := recoveryapp.SignRecoveryApproval(*cerRevoke, "op-beta", privB, now.Add(6*time.Minute))
	if err != nil {
		t.Fatalf("SignRecoveryApproval op-beta: %v", err)
	}
	if _, err := recoveryapp.VerifyAndRecordApproval(ctx, db, cerRevoke.ID, *appA, now.Add(5*time.Minute)); err != nil {
		t.Fatalf("VerifyAndRecordApproval op-alpha: %v", err)
	}
	if _, err := recoveryapp.VerifyAndRecordApproval(ctx, db, cerRevoke.ID, *appB, now.Add(6*time.Minute)); err != nil {
		t.Fatalf("VerifyAndRecordApproval op-beta: %v", err)
	}
	bundle, err := recoveryapp.GetPortableCeremony(ctx, db, cerRevoke.ID)
	if err != nil {
		t.Fatalf("GetPortableCeremony: %v", err)
	}
	if err := recoveryapp.RevokeOperatorKey(ctx, db, keyD.ID, "departed operator", bundle, now.Add(7*time.Minute)); err != nil {
		t.Fatalf("RevokeOperatorKey: %v", err)
	}

	// Also add a pending backup_restore ceremony with 1 approval by op-gamma.
	cerPending, err := recoveryapp.ProposeRecoveryCeremony(ctx, db, recoveryapp.ProposeCeremonyInput{
		Operation:      recoveryapp.OpBackupRestore,
		BackupSHA256:   strings.Repeat("a", 64),
		TargetDBID:     "circula-primary",
		RequiredQuorum: 2,
		Reason:         "drill verification",
		ProposedBy:     "op-gamma",
		TTL:            2 * time.Hour,
	}, now.Add(8*time.Minute))
	if err != nil {
		t.Fatalf("ProposeRecoveryCeremony pending: %v", err)
	}
	appC, err := recoveryapp.SignRecoveryApproval(*cerPending, "op-gamma", privC, now.Add(9*time.Minute))
	if err != nil {
		t.Fatalf("SignRecoveryApproval op-gamma: %v", err)
	}
	if _, err := recoveryapp.VerifyAndRecordApproval(ctx, db, cerPending.ID, *appC, now.Add(9*time.Minute)); err != nil {
		t.Fatalf("VerifyAndRecordApproval op-gamma: %v", err)
	}

	w.env.Clock.Advance(15 * time.Minute)

	alice := w.browser(t)
	alice.login("alice@example.org")
	adm := w.browser(t)
	adm.login("admin@example.org")

	// Snapshot DB after setup and logins; GET routes must not mutate a single row.
	snapBefore := sec004Snapshot(t, db)

	// 1. Member view: /governance/accountability -> 200 OK.
	memberPg := alice.get(base + "/governance/accountability")
	if memberPg.Status != http.StatusOK {
		t.Fatalf("member GET accountability status = %d, want 200", memberPg.Status)
	}
	checkPage(t, base+"/governance/accountability", memberPg)
	if probs := ux027CheckDisabledControls(memberPg.Body); len(probs) > 0 {
		t.Errorf("member accountability UX-027 findings: %v", probs)
	}
	alice.mustContain(memberPg,
		keyA.ID, "op-alpha", agTruncateFingerprint(pubA),
		keyB.ID, "op-beta", agTruncateFingerprint(pubB),
		keyC.ID, "op-gamma", agTruncateFingerprint(pubC),
		keyD.ID, "op-delta", agTruncateFingerprint(pubD),
		"active", "revoked",
		"3 active keys", "can survive 1 unavailable operator",
		cerRevoke.ID, "operator_key_revoke", "executed", "2 / 2",
		cerPending.ID, "backup_restore", "pending", "1 / 2",
		"Compatible",
		"circula recovery-quorum",
		"circula recovery-restore",
		"cannot silently rewrite economic history",
	)
	if strings.Contains(memberPg.Body, "Privacy-preserving incident diagnostics") {
		t.Error("community accountability page must not render admin-only incident diagnostics")
	}

	// 2. Member blocked from /admin/recovery-quorum -> 403 Forbidden.
	if pg := alice.get(base + "/admin/recovery-quorum"); pg.Status != http.StatusForbidden {
		t.Fatalf("member GET admin/recovery-quorum status = %d, want 403", pg.Status)
	}

	// 3. Admin view: /admin/recovery-quorum -> 200 OK with privacy-preserving incident diagnostics.
	adminPg := adm.get(base + "/admin/recovery-quorum")
	if adminPg.Status != http.StatusOK {
		t.Fatalf("admin GET admin/recovery-quorum status = %d, want 200", adminPg.Status)
	}
	checkPage(t, base+"/admin/recovery-quorum", adminPg)
	if probs := ux027CheckDisabledControls(adminPg.Body); len(probs) > 0 {
		t.Errorf("admin recovery-quorum UX-027 findings: %v", probs)
	}
	adm.mustContain(adminPg,
		"Privacy-preserving incident diagnostics",
		"Break-glass session summary",
		"Olga Ops",
		"Operator authorization summary",
		"Recovery quorum ceremony summary",
		"Ledger anomaly counts",
		w.net.Slug,
		keyA.ID, keyD.ID, cerRevoke.ID, cerPending.ID,
		"can survive 1 unavailable operator",
		"Compatible",
	)

	// 4. Zero private key material and zero member PII in BOTH responses.
	forbidden := []string{
		seedHexA, privHexA,
		seedHexB, privHexB,
		seedHexC, privHexC,
		seedHexD, privHexD,
		"alice@example.org",
		"bob@example.org",
		"admin@example.org",
		disputeSecret,
		bgSecretReason,
		testPW,
	}
	for _, secret := range forbidden {
		if strings.Contains(memberPg.Body, secret) {
			t.Errorf("community accountability page leaked forbidden string %q", secret)
		}
		if strings.Contains(adminPg.Body, secret) {
			t.Errorf("admin recovery diagnostics page leaked forbidden string %q", secret)
		}
	}

	// 5. Verify both live SQLite GET views left the database strictly unchanged.
	if diff := snapBefore.diff(sec004Snapshot(t, db)); len(diff) != 0 {
		t.Fatalf("live SQLite recovery GET views modified database: %v", diff)
	}
}

func TestAGRecoveryWebBridgeErrorHandling(t *testing.T) {
	rawErr := "internal sqlite path /var/secret/circula.db failed"
	w := newWorldWith(t, func(opts *Options) {
		opts.Recovery = &agFailingRecoveryBridge{err: errors.New(rawErr)}
	})
	adm := w.browser(t)
	adm.login("admin@example.org")

	pg := adm.get(w.base() + "/admin/recovery-quorum")
	if pg.Status != http.StatusInternalServerError {
		t.Fatalf("failing bridge status = %d, want 500", pg.Status)
	}
	if strings.Contains(pg.Body, rawErr) {
		t.Errorf("error response leaked raw internal error text %q", rawErr)
	}
}

func TestAGRecoveryWebQuorumReadinessVariants(t *testing.T) {
	cases := []struct {
		active        int
		wantReady     bool
		wantTolerance int
		wantSubstr    string
	}{
		{0, false, 0, "0 active keys"},
		{1, false, 0, "1 active key"},
		{2, true, 0, "cannot survive an unavailable operator"},
		{3, true, 1, "can survive 1 unavailable operator"},
		{5, true, 3, "can survive 3 unavailable operators"},
	}
	for _, tc := range cases {
		ready, tol, _, summary := agSummarizeQuorumReadiness(tc.active, recoveryapp.DefaultRequiredQuorum)
		if ready != tc.wantReady || tol != tc.wantTolerance || !strings.Contains(summary, tc.wantSubstr) {
			t.Errorf("active=%d: got ready=%v tol=%d summary=%q, want ready=%v tol=%d containing %q",
				tc.active, ready, tol, summary, tc.wantReady, tc.wantTolerance, tc.wantSubstr)
		}
	}
}
