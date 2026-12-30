package main

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/privacyapp"
	"github.com/djshellshoxxx/circula/internal/recoveryapp"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/web"
)

func agRetentionFixedTime() time.Time {
	return time.Date(2026, 8, 15, 14, 0, 0, 0, time.UTC)
}

func agDeterministicOpKey(seedByte byte) (ed25519.PrivateKey, string, string) {
	var seed [ed25519.SeedSize]byte
	for i := range seed {
		seed[i] = seedByte + byte(i*3)
	}
	priv := ed25519.NewKeyFromSeed(seed[:])
	pub := priv.Public().(ed25519.PublicKey)
	return priv, hex.EncodeToString(pub), hex.EncodeToString(seed[:])
}

func agDeterministicX25519(t *testing.T, seedByte byte) *ecdh.PrivateKey {
	t.Helper()
	var raw [32]byte
	for i := range raw {
		raw[i] = seedByte + byte(i*5)
	}
	k, err := ecdh.X25519().NewPrivateKey(raw[:])
	if err != nil {
		t.Fatalf("NewPrivateKey: %v", err)
	}
	return k
}

func TestAGRetentionDefaultOffAndOptInSchedule(t *testing.T) {
	cfg := testConfigFor(filepath.Join(t.TempDir(), "circula.db"))
	j := &jobRunner{
		cfg:    cfg,
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		now:    agRetentionFixedTime,
	}

	// Default-off when CIRCULA_RETENTION_ENFORCE_INTERVAL is unset.
	emptyLookup := func(string) (string, bool) { return "", false }
	if jobs := buildRetentionPeriodicJobsFromEnv(j, emptyLookup); len(jobs) != 0 {
		t.Fatalf("expected 0 opt-in jobs when env unset, got %d", len(jobs))
	}

	// Verify jobRunner.periodicJobs() stays untouched when env is unset.
	t.Setenv(envRetentionEnforceInterval, "")
	baseJobs := j.periodicJobs()
	for _, pj := range baseJobs {
		if pj.name == retentionJobName {
			t.Fatalf("periodicJobs unexpectedly included %s when env unset", retentionJobName)
		}
	}

	// Explicit disable values and malformed configs fail closed (0 jobs).
	disabledEnvs := []map[string]string{
		{envRetentionEnforceInterval: "off"},
		{envRetentionEnforceInterval: "0"},
		{envRetentionEnforceInterval: "0s"},
		{envRetentionEnforceInterval: "-5m"},
		{envRetentionEnforceInterval: "not-a-duration"},
		{envRetentionEnforceInterval: "1h", envRetentionDays: "0"},
		{envRetentionEnforceInterval: "1h", envRetentionDays: "abc"},
		{envRetentionEnforceInterval: "1h", envRetentionDataClass: "ledger_entries"},
		{envRetentionEnforceInterval: "1h", envRetentionDataClass: "expired_sessions", envRetentionNetworkID: "net-1"},
	}
	for _, env := range disabledEnvs {
		lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
		if jobs := buildRetentionPeriodicJobsFromEnv(j, lookup); len(jobs) != 0 {
			t.Errorf("env %v: expected 0 jobs, got %d", env, len(jobs))
		}
	}

	// Valid opt-in env registers exactly one periodicJob with configured interval.
	t.Setenv(envRetentionEnforceInterval, "6h")
	t.Setenv(envRetentionDays, "14")
	t.Setenv(envRetentionDataClass, "ephemeral_messages,expired_idempotency")
	withOptIn := j.periodicJobs()
	found := false
	for _, pj := range withOptIn {
		if pj.name == retentionJobName {
			found = true
			if pj.interval != 6*time.Hour {
				t.Errorf("job interval = %s, want 6h", pj.interval)
			}
		}
	}
	if !found {
		t.Fatalf("periodicJobs did not register %s when %s=6h", retentionJobName, envRetentionEnforceInterval)
	}
}

func TestAGRetentionAndReadinessCycle(t *testing.T) {
	ctx := context.Background()
	now := agRetentionFixedTime()
	clk := &agMutableClock{t: now.Add(-50 * 24 * time.Hour)}

	dbPath := filepath.Join(t.TempDir(), "retention-cycle.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	svc, err := service.New(st, service.Config{
		Clock: clk,
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("service.New: %v", err)
	}

	// Seed network, two members, and one completed trade (creating ledger entries & audit events).
	aliceP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "alice@example.test", Password: "correct horse battery staple"})
	if err != nil {
		t.Fatalf("RegisterPerson alice: %v", err)
	}
	bobP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "bob@example.test", Password: "correct horse battery staple"})
	if err != nil {
		t.Fatalf("RegisterPerson bob: %v", err)
	}
	aliceAct := domain.Actor{PersonID: aliceP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	bobAct := domain.Actor{PersonID: bobP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}

	net, aliceM, err := svc.CreateNetwork(ctx, aliceAct, service.CreateNetworkInput{
		Name:               "Retention Coop",
		Slug:               "retention-coop",
		CreatorDisplayName: "Alice Founder",
	})
	if err != nil {
		t.Fatalf("CreateNetwork: %v", err)
	}
	pol := net.Policy
	pol.DefaultCreditLimit = 10000
	if _, err := svc.UpdatePolicy(ctx, aliceAct, net.ID, service.PolicyChange{
		Policy:         pol,
		Reason:         "test credit limit",
		IdempotencyKey: "ret-pol-1",
	}); err != nil {
		t.Fatalf("UpdatePolicy: %v", err)
	}
	if _, err := svc.ActivateNetwork(ctx, aliceAct, net.ID); err != nil {
		t.Fatalf("ActivateNetwork: %v", err)
	}
	inv, _, err := svc.CreateInvitation(ctx, aliceAct, net.ID, service.InviteInput{TTL: 7 * 24 * time.Hour})
	if err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}
	bobM, err := svc.RedeemInvitation(ctx, bobAct, inv, "Bob Member")
	if err != nil {
		t.Fatalf("RedeemInvitation: %v", err)
	}
	tx1, err := svc.ProposeTransaction(ctx, bobAct, net.ID, service.ProposeInput{
		CounterpartyID: aliceM.ID,
		Direction:      service.ProposerPays,
		Amount:         1200,
		Note:           "Seed delivery",
		IdempotencyKey: "ret-tx-1",
	})
	if err != nil {
		t.Fatalf("ProposeTransaction: %v", err)
	}
	if _, err := svc.AcceptTransaction(ctx, aliceAct, net.ID, service.TxRef{TxID: tx1.ID, IdempotencyKey: "ret-acc-1"}); err != nil {
		t.Fatalf("AcceptTransaction: %v", err)
	}

	// Seed 3 encrypted ephemeral messages:
	//  1. Aged & expired 44 days before now -> pruned by EnforceRetention(30d).
	//  2. Recently expired 1 hour before now -> purged by PurgeExpiredMessages(now).
	//  3. Live unexpired message (expires 23h after now) -> preserved!
	bobPriv := agDeterministicX25519(t, 0x51)
	if _, err := privacyapp.SendEncryptedMessage(ctx, st.DB(), privacyapp.SendMessageRequest{
		NetworkID:         net.ID,
		SenderMemberID:    aliceM.ID,
		RecipientMemberID: bobM.ID,
		RecipientPubKey:   bobPriv.PublicKey(),
		Plaintext:         []byte("aged expired coordination note"),
		TTL:               24 * time.Hour,
	}, now.Add(-45*24*time.Hour)); err != nil {
		t.Fatalf("SendEncryptedMessage aged: %v", err)
	}
	if _, err := privacyapp.SendEncryptedMessage(ctx, st.DB(), privacyapp.SendMessageRequest{
		NetworkID:         net.ID,
		SenderMemberID:    aliceM.ID,
		RecipientMemberID: bobM.ID,
		RecipientPubKey:   bobPriv.PublicKey(),
		Plaintext:         []byte("recently expired coordination note"),
		TTL:               time.Hour,
	}, now.Add(-2*time.Hour)); err != nil {
		t.Fatalf("SendEncryptedMessage recent expired: %v", err)
	}
	liveMsg, err := privacyapp.SendEncryptedMessage(ctx, st.DB(), privacyapp.SendMessageRequest{
		NetworkID:         net.ID,
		SenderMemberID:    aliceM.ID,
		RecipientMemberID: bobM.ID,
		RecipientPubKey:   bobPriv.PublicKey(),
		Plaintext:         []byte("still active coordination note"),
		TTL:               24 * time.Hour,
	}, now.Add(-time.Hour))
	if err != nil {
		t.Fatalf("SendEncryptedMessage live: %v", err)
	}

	// Seed an aged expired idempotency key for scheduled job verification later.
	oldMs := now.Add(-45 * 24 * time.Hour).UnixMilli()
	if _, err := st.DB().ExecContext(ctx,
		`INSERT INTO idempotency_keys(network_id, actor_id, operation, key, fingerprint, result_ref, created_at, expires_at) VALUES (?, ?, 'trade', 'idem-old', 'fp', 'res', ?, ?)`,
		net.ID, aliceM.ID, oldMs-1000, oldMs); err != nil {
		t.Fatalf("insert old idempotency key: %v", err)
	}

	// Record baseline append-only ledger & audit counts before retention runs.
	var txBefore, entriesBefore, auditBefore int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM transactions`).Scan(&txBefore); err != nil {
		t.Fatal(err)
	}
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM entries`).Scan(&entriesBefore); err != nil {
		t.Fatal(err)
	}
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_events`).Scan(&auditBefore); err != nil {
		t.Fatal(err)
	}
	if txBefore == 0 || entriesBefore == 0 || auditBefore == 0 {
		t.Fatalf("expected seeded ledger/audit rows, got tx=%d entries=%d audit=%d", txBefore, entriesBefore, auditBefore)
	}

	// First verify with only 1 registered operator key -> QuorumReady must be false!
	_, pub1, _ := agDeterministicOpKey(0x01)
	if _, err := recoveryapp.RegisterOperatorKey(ctx, st.DB(), "op-one", pub1, now.Add(-2*time.Hour)); err != nil {
		t.Fatalf("RegisterOperatorKey op-one: %v", err)
	}
	// Close st before running retention cycle + read-only migration compatibility check.
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	sumOneKey, err := RunRetentionAndReadinessCycle(ctx, dbPath, privacyapp.RetentionPolicy{
		DataClass:     privacyapp.DataClassEphemeralMessages,
		RetentionDays: 30,
	}, now)
	if err != nil {
		t.Fatalf("RunRetentionAndReadinessCycle (1 key): %v", err)
	}
	if sumOneKey.RetentionReport == nil || sumOneKey.RetentionReport.RecordsPruned != 1 {
		t.Fatalf("expected 1 aged message pruned by EnforceRetention, got %+v", sumOneKey.RetentionReport)
	}
	if sumOneKey.ExpiredMessagesPurged != 1 {
		t.Fatalf("expected 1 recently-expired message purged, got %d", sumOneKey.ExpiredMessagesPurged)
	}
	if sumOneKey.ActiveOperatorKeys != 1 || sumOneKey.QuorumReady || sumOneKey.UnavailableTolerance != 0 {
		t.Fatalf("1-key readiness mismatch: active=%d ready=%v tol=%d",
			sumOneKey.ActiveOperatorKeys, sumOneKey.QuorumReady, sumOneKey.UnavailableTolerance)
	}
	if !sumOneKey.MigrationCompatible {
		t.Fatalf("expected MigrationCompatible=true, got report %+v", sumOneKey.MigrationReport)
	}

	// Register 2 more operator keys -> full 2-of-3 quorum ready (1 unavailable-operator tolerance).
	_, pub2, _ := agDeterministicOpKey(0x02)
	_, pub3, _ := agDeterministicOpKey(0x03)
	if _, err := recoveryapp.RegisterOperatorKeyAt(ctx, dbPath, "op-two", pub2, now.Add(-time.Hour)); err != nil {
		t.Fatalf("RegisterOperatorKeyAt op-two: %v", err)
	}
	if _, err := recoveryapp.RegisterOperatorKeyAt(ctx, dbPath, "op-three", pub3, now.Add(-30*time.Minute)); err != nil {
		t.Fatalf("RegisterOperatorKeyAt op-three: %v", err)
	}

	// Run through the opt-in scheduled periodicJob for expired_idempotency to test full jobRunner hook.
	cfg := testConfigFor(dbPath)
	jr := &jobRunner{
		cfg:    cfg,
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		now:    func() time.Time { return now },
	}
	envMap := map[string]string{
		envRetentionEnforceInterval: "12h",
		envRetentionDays:            "30",
		envRetentionDataClass:       "expired_idempotency",
	}
	jobs := buildRetentionPeriodicJobsFromEnv(jr, func(k string) (string, bool) { v, ok := envMap[k]; return v, ok })
	if len(jobs) != 1 {
		t.Fatalf("expected 1 periodic job, got %d", len(jobs))
	}
	if err := jobs[0].fn(ctx); err != nil {
		t.Fatalf("periodic retention job failed: %v", err)
	}

	// Run cycle again with 3 active keys to inspect 2-of-3 quorum readiness.
	sumThreeKeys, err := RunRetentionAndReadinessCycle(ctx, dbPath, privacyapp.RetentionPolicy{
		DataClass:     privacyapp.DataClassEphemeralMessages,
		RetentionDays: 30,
	}, now)
	if err != nil {
		t.Fatalf("RunRetentionAndReadinessCycle (3 keys): %v", err)
	}
	if sumThreeKeys.ActiveOperatorKeys != 3 || !sumThreeKeys.QuorumReady || sumThreeKeys.UnavailableTolerance != 1 {
		t.Fatalf("3-key readiness mismatch: active=%d ready=%v tol=%d",
			sumThreeKeys.ActiveOperatorKeys, sumThreeKeys.QuorumReady, sumThreeKeys.UnavailableTolerance)
	}
	if !sumThreeKeys.MigrationCompatible {
		t.Fatalf("expected MigrationCompatible=true with 3 keys, got %+v", sumThreeKeys.MigrationReport)
	}

	// Verify DB invariants:
	//  - ONLY the live unexpired message remains.
	//  - Aged idempotency key was pruned.
	//  - Ledger transactions, entries, and audit_events were 100% preserved.
	//  - retention_enforcement_runs logged all 3 audited runs.
	raw, err := openRaw(dbPath)
	if err != nil {
		t.Fatalf("openRaw: %v", err)
	}
	defer func() { _ = raw.Close() }()

	var msgCount int
	var remainingID string
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM encrypted_ephemeral_messages`).Scan(&msgCount); err != nil {
		t.Fatal(err)
	}
	if msgCount != 1 {
		t.Fatalf("remaining encrypted_ephemeral_messages = %d, want 1", msgCount)
	}
	if err := raw.QueryRowContext(ctx, `SELECT id FROM encrypted_ephemeral_messages LIMIT 1`).Scan(&remainingID); err != nil {
		t.Fatal(err)
	}
	if remainingID != liveMsg.ID {
		t.Fatalf("remaining message ID = %s, want %s", remainingID, liveMsg.ID)
	}

	var idemOldCount int
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM idempotency_keys WHERE key = 'idem-old'`).Scan(&idemOldCount); err != nil {
		t.Fatal(err)
	}
	if idemOldCount != 0 {
		t.Fatalf("expected expired idempotency key to be pruned, got count=%d", idemOldCount)
	}

	var txAfter, entriesAfter, auditAfter, runCount int
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM transactions`).Scan(&txAfter); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries`).Scan(&entriesAfter); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_events`).Scan(&auditAfter); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM retention_enforcement_runs`).Scan(&runCount); err != nil {
		t.Fatal(err)
	}
	if txAfter != txBefore || entriesAfter != entriesBefore {
		t.Fatalf("ledger rows changed during retention: tx %d->%d entries %d->%d", txBefore, txAfter, entriesBefore, entriesAfter)
	}
	if auditAfter < auditBefore {
		t.Fatalf("audit events decreased during retention: %d->%d", auditBefore, auditAfter)
	}
	if runCount != 3 {
		t.Fatalf("retention_enforcement_runs = %d, want 3", runCount)
	}
}

func TestAGWebRecoveryBridgeAndWiring(t *testing.T) {
	ctx := context.Background()
	now := agRetentionFixedTime()
	clk := &agMutableClock{t: now}

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "web-recovery-live.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := service.New(st, service.Config{
		Clock: clk,
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		t.Fatalf("service.New: %v", err)
	}

	const pw = "correct horse battery staple"
	adminP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "admin@example.org", Password: pw})
	if err != nil {
		t.Fatal(err)
	}
	aliceP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "alice@example.org", Password: pw})
	if err != nil {
		t.Fatal(err)
	}
	otherP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "other@example.org", Password: pw})
	if err != nil {
		t.Fatal(err)
	}
	adminAct := domain.Actor{PersonID: adminP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	aliceAct := domain.Actor{PersonID: aliceP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	otherAct := domain.Actor{PersonID: otherP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}

	net1, _, err := svc.CreateNetwork(ctx, adminAct, service.CreateNetworkInput{
		Name:               "Town Commons",
		Slug:               "town",
		CreatorDisplayName: "Admin Founder",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ActivateNetwork(ctx, adminAct, net1.ID); err != nil {
		t.Fatal(err)
	}
	inv, _, err := svc.CreateInvitation(ctx, adminAct, net1.ID, service.InviteInput{TTL: 7 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RedeemInvitation(ctx, aliceAct, inv, "Alice Member"); err != nil {
		t.Fatal(err)
	}

	// Second isolated network whose break-glass and slug must NOT leak into "town" diagnostics.
	net2, _, err := svc.CreateNetwork(ctx, otherAct, service.CreateNetworkInput{
		Name:               "Private Guild",
		Slug:               "other-guild",
		CreatorDisplayName: "Other Founder",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ActivateNetwork(ctx, otherAct, net2.ID); err != nil {
		t.Fatal(err)
	}

	const bgTownReason = "Sensitive town emergency reason DO NOT LEAK"
	const bgOtherReason = "Sensitive other-guild emergency reason DO NOT LEAK"
	if _, err := svc.OpenBreakGlass(ctx, domain.SystemActor("test-op"), service.OpenBreakGlassInput{
		Network:        "town",
		Operator:       "Town Operator",
		SecondOperator: "Town Second",
		Reason:         bgTownReason,
		TTL:            2 * time.Hour,
	}); err != nil {
		t.Fatalf("OpenBreakGlass town: %v", err)
	}
	if _, err := svc.OpenBreakGlass(ctx, domain.SystemActor("test-op"), service.OpenBreakGlassInput{
		Network:        "other-guild",
		Operator:       "Other Network Operator",
		SecondOperator: "Other Second",
		Reason:         bgOtherReason,
		TTL:            2 * time.Hour,
	}); err != nil {
		t.Fatalf("OpenBreakGlass other-guild: %v", err)
	}

	// Seed 3 active Ed25519 operator keys + 1 revoked key + 1 executed ceremony.
	privA, pubA, seedA := agDeterministicOpKey(0x21)
	privB, pubB, seedB := agDeterministicOpKey(0x31)
	_, pubC, seedC := agDeterministicOpKey(0x41)
	_, pubD, seedD := agDeterministicOpKey(0x51)

	kA, err := recoveryapp.RegisterOperatorKey(ctx, st.DB(), "op-alpha", pubA, now)
	if err != nil {
		t.Fatal(err)
	}
	kB, err := recoveryapp.RegisterOperatorKey(ctx, st.DB(), "op-beta", pubB, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	kC, err := recoveryapp.RegisterOperatorKey(ctx, st.DB(), "op-gamma", pubC, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	kD, err := recoveryapp.RegisterOperatorKey(ctx, st.DB(), "op-delta", pubD, now.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	cer, err := recoveryapp.ProposeRecoveryCeremony(ctx, st.DB(), recoveryapp.ProposeCeremonyInput{
		Operation:      recoveryapp.OpOperatorKeyRevoke,
		BackupSHA256:   recoveryapp.KeyRevocationBinding(kD.ID),
		TargetDBID:     "db-web-1",
		RequiredQuorum: 2,
		Reason:         "revoke departing operator",
		ProposedBy:     "op-alpha",
		TTL:            2 * time.Hour,
	}, now.Add(4*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	ap1, err := recoveryapp.SignRecoveryApproval(*cer, "op-alpha", privA, now.Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	ap2, err := recoveryapp.SignRecoveryApproval(*cer, "op-beta", privB, now.Add(6*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recoveryapp.VerifyAndRecordApproval(ctx, st.DB(), cer.ID, *ap1, now.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := recoveryapp.VerifyAndRecordApproval(ctx, st.DB(), cer.ID, *ap2, now.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	bundle, err := recoveryapp.GetPortableCeremony(ctx, st.DB(), cer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := recoveryapp.RevokeOperatorKey(ctx, st.DB(), kD.ID, "operator departed", bundle, now.Add(7*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// 1. Direct bridge checks including path sanitization and cross-network scoping.
	bridge := newRecoveryWebBridge(dbPath)
	allKeys, err := bridge.ListOperatorKeys(ctx, false)
	if err != nil || len(allKeys) != 4 {
		t.Fatalf("ListOperatorKeys(false) = %d, err=%v; want 4", len(allKeys), err)
	}
	activeKeys, err := bridge.ListOperatorKeys(ctx, true)
	if err != nil || len(activeKeys) != 3 {
		t.Fatalf("ListOperatorKeys(true) = %d, err=%v; want 3", len(activeKeys), err)
	}
	cers, err := bridge.ListCeremonies(ctx, "", 20)
	if err != nil || len(cers) != 1 || cers[0].Ceremony.Status != recoveryapp.CeremonyExecuted {
		t.Fatalf("ListCeremonies = %+v, err=%v", cers, err)
	}
	mig, err := bridge.MigrationCompatibility(ctx, now.Add(10*time.Minute))
	if err != nil || !mig.Compatible {
		t.Fatalf("MigrationCompatibility = %+v, err=%v", mig, err)
	}
	if strings.Contains(mig.DBPath, string(filepath.Separator)) {
		t.Errorf("MigrationCompatibility leaked host directory path: %q", mig.DBPath)
	}
	inc, err := bridge.Investigate(ctx, "town", now.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("Investigate(town): %v", err)
	}
	if strings.Contains(inc.DBPath, string(filepath.Separator)) {
		t.Errorf("Investigate leaked host directory path: %q", inc.DBPath)
	}
	if len(inc.LedgerAnomalies) != 1 || inc.LedgerAnomalies[0].Slug != "town" {
		t.Fatalf("Investigate(town) ledger scope mismatch: %+v", inc.LedgerAnomalies)
	}
	if inc.BreakGlass.TotalSessions != 1 || len(inc.BreakGlass.Sessions) != 1 || inc.BreakGlass.Sessions[0].OperatorLabel != "Town Operator" {
		t.Fatalf("Investigate(town) break-glass leaked cross-network sessions: %+v", inc.BreakGlass)
	}

	// 2. Verify extraWebOptionWirers wires opts.Recovery automatically.
	cfg := testConfigFor(dbPath)
	cfg.StateDir = dir
	cfg.CookieSecure = false
	cfg.PublicBaseURL = "http://127.0.0.1"
	var wiredOpts web.Options
	for _, wire := range extraWebOptionWirers {
		wire(cfg, svc, &wiredOpts)
	}
	if wiredOpts.Recovery == nil {
		t.Fatal("extraWebOptionWirers did not wire opts.Recovery")
	}

	// 3. Exercise the real serve composition (newHandlers) over HTTP.
	_, webH, err := newHandlers(svc, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("newHandlers: %v", err)
	}
	srv := httptest.NewServer(webH)
	defer srv.Close()

	csrfRe := regexp.MustCompile(`name="csrf" value="([^"]+)"`)
	loginClient := func(login string) *http.Client {
		t.Helper()
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		client := &http.Client{Jar: jar}
		resp, err := client.Get(srv.URL + "/login")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		m := csrfRe.FindStringSubmatch(string(body))
		if m == nil {
			t.Fatalf("no csrf token on /login")
		}
		vals := url.Values{"csrf": {m[1]}, "login": {login}, "password": {pw}}
		postResp, err := client.PostForm(srv.URL+"/login", vals)
		if err != nil {
			t.Fatal(err)
		}
		postBody, _ := io.ReadAll(postResp.Body)
		_ = postResp.Body.Close()
		if postResp.StatusCode != http.StatusOK || strings.Contains(string(postBody), `id="error-summary"`) {
			t.Fatalf("login %s failed: %d", login, postResp.StatusCode)
		}
		return client
	}
	fetch := func(client *http.Client, path string) (int, string) {
		t.Helper()
		resp, err := client.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, string(b)
	}

	aliceClient := loginClient("alice@example.org")
	code, memberBody := fetch(aliceClient, "/n/town/governance/accountability")
	if code != http.StatusOK {
		t.Fatalf("member GET /n/town/governance/accountability status = %d, want 200", code)
	}
	for _, want := range []string{kA.ID, kB.ID, kC.ID, kD.ID, "op-alpha", "op-beta", "op-gamma", "op-delta", cer.ID, "can survive 1 unavailable operator", "Compatible"} {
		if !strings.Contains(memberBody, want) {
			t.Errorf("member accountability response missing %q", want)
		}
	}
	if code, _ := fetch(aliceClient, "/n/town/admin/recovery-quorum"); code != http.StatusForbidden {
		t.Fatalf("member GET /n/town/admin/recovery-quorum status = %d, want 403", code)
	}

	adminClient := loginClient("admin@example.org")
	code, adminBody := fetch(adminClient, "/n/town/admin/recovery-quorum")
	if code != http.StatusOK {
		t.Fatalf("admin GET /n/town/admin/recovery-quorum status = %d, want 200", code)
	}
	for _, want := range []string{"Privacy-preserving incident diagnostics", "Town Operator", "Ledger anomaly counts", "town", cer.ID} {
		if !strings.Contains(adminBody, want) {
			t.Errorf("admin diagnostics response missing %q", want)
		}
	}

	// Verify ZERO private key leakage, ZERO cross-network leakage, and ZERO member PII.
	for _, forbidden := range []string{
		seedA, seedB, seedC, seedD,
		hex.EncodeToString(privA), hex.EncodeToString(privB),
		"alice@example.org", "admin@example.org", "other@example.org",
		"other-guild", "Other Network Operator",
		bgTownReason, bgOtherReason,
		dir, // host temp directory path must never leak
	} {
		if strings.Contains(memberBody, forbidden) {
			t.Errorf("member accountability body leaked %q", forbidden)
		}
		if strings.Contains(adminBody, forbidden) {
			t.Errorf("admin diagnostics body leaked %q", forbidden)
		}
	}
}
