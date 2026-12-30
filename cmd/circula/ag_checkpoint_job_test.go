package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/statebridge"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
	"github.com/djshellshoxxx/circula/internal/web"
)

var agCheckpointTestEpoch = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

func sha256File(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return sha256.Sum256(b)
}

func copyDBFile(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		t.Fatalf("write %s: %v", dst, err)
	}
}

func dropTriggersForTamper(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type='trigger'`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	_ = rows.Close()
	for _, n := range names {
		if _, err := db.Exec(`DROP TRIGGER IF EXISTS "` + n + `"`); err != nil {
			t.Fatalf("drop trigger %s: %v", n, err)
		}
	}
}

func seedCheckpointFixture(t *testing.T) (dbPath, netSlug, netID, firstTxID string, postSecondTrade func() string) {
	t.Helper()
	ctx := context.Background()
	dbPath = filepath.Join(t.TempDir(), "circula-checkpoint.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	clk := &testutil.Clock{}
	clk.Advance(agCheckpointTestEpoch.Sub(time.Time{}))
	ids := &testutil.IDs{}
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   ids,
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("service.New: %v", err)
	}

	adminP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "admin@example.test", Password: "correct horse battery"})
	if err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	admin := domain.Actor{PersonID: adminP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 10000
	net, _, err := svc.CreateNetwork(ctx, admin, service.CreateNetworkInput{
		Name:               "Checkpoint Net",
		Slug:               "cp-net",
		Policy:             &pol,
		CreatorDisplayName: "Founder",
	})
	if err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	if _, err := svc.ActivateNetwork(ctx, admin, net.ID); err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	mkMember := func(login string) (domain.Actor, *domain.Member) {
		p, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: login, Password: "correct horse battery"})
		if err != nil {
			_ = st.Close()
			t.Fatal(err)
		}
		a := domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
		tok, _, err := svc.CreateInvitation(ctx, admin, net.ID, service.InviteInput{})
		if err != nil {
			_ = st.Close()
			t.Fatal(err)
		}
		m, err := svc.RedeemInvitation(ctx, a, tok, login)
		if err != nil {
			_ = st.Close()
			t.Fatal(err)
		}
		return a, m
	}
	alice, aliceM := mkMember("alice@example.test")
	bob, bobM := mkMember("bob@example.test")

	tx1, err := svc.ProposeTransaction(ctx, alice, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         650,
		Note:           "First settled trade",
		IdempotencyKey: "ag-cp-k1",
	})
	if err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	if _, err := svc.AcceptTransaction(ctx, bob, net.ID, service.TxRef{TxID: tx1.ID, IdempotencyKey: "ag-cp-k2"}); err != nil {
		_ = st.Close()
		t.Fatal(err)
	}

	// Close cleanly so WAL is checkpointed and on-disk DB file is self-contained.
	if err := st.Close(); err != nil {
		t.Fatalf("close initial store: %v", err)
	}

	postSecondTrade = func() string {
		t.Helper()
		st2, err := store.Open(ctx, dbPath)
		if err != nil {
			t.Fatalf("reopen store: %v", err)
		}
		defer func() { _ = st2.Close() }()
		clk.Advance(time.Hour)
		svc2, err := service.New(st2, service.Config{
			Clock: clk,
			IDs:   ids,
			Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
		})
		if err != nil {
			t.Fatalf("service.New 2: %v", err)
		}
		tx2, err := svc2.ProposeTransaction(ctx, bob, net.ID, service.ProposeInput{
			CounterpartyID: aliceM.ID,
			Direction:      service.ProposerPays,
			Amount:         250,
			Note:           "Second settled trade",
			IdempotencyKey: "ag-cp-k3",
		})
		if err != nil {
			t.Fatalf("propose tx2: %v", err)
		}
		if _, err := svc2.AcceptTransaction(ctx, alice, net.ID, service.TxRef{TxID: tx2.ID, IdempotencyKey: "ag-cp-k4"}); err != nil {
			t.Fatalf("accept tx2: %v", err)
		}
		return tx2.ID
	}

	return dbPath, net.Slug, net.ID, tx1.ID, postSecondTrade
}

func TestAGWebStateBridgeWiringAndReadOnlyLiveHandlers(t *testing.T) {
	dbPath, netSlug, netID, tx1ID, _ := seedCheckpointFixture(t)
	ctx := context.Background()
	now := agCheckpointTestEpoch.Add(15 * time.Minute)

	// 1. Verify extraWebOptionWirers attaches StateWebBridge to web.Options.
	cfg := &Config{
		Database:      dbPath,
		PublicBaseURL: "https://coop.example.test",
		StateDir:      filepath.Dir(dbPath),
	}
	var opts web.Options
	for _, wire := range extraWebOptionWirers {
		wire(cfg, nil, &opts)
	}
	if opts.State == nil {
		t.Fatal("extraWebOptionWirers did not wire opts.State")
	}

	// Snapshot DB file digest before calling bridge methods to verify strictly read-only behavior.
	dbBefore := sha256File(t, dbPath)

	// 2. CommitNetwork (read-only).
	rep, err := opts.State.CommitNetwork(ctx, netID, now)
	if err != nil {
		t.Fatalf("CommitNetwork: %v", err)
	}
	if rep.Commitment == nil || !rep.VerificationResult.OK || len(rep.Anomalies) != 0 {
		t.Fatalf("expected verified commitment, got anomalies=%+v res=%+v", rep.Anomalies, rep.VerificationResult)
	}
	if rep.Context.InstanceID != "coop.example.test" {
		t.Errorf("InstanceID = %q, want coop.example.test", rep.Context.InstanceID)
	}

	// 3. EntryInclusionProof works with tx_id AND exact entry_id, verified against EntriesRoot.
	proofByTx, commitByTx, err := opts.State.EntryInclusionProof(ctx, netID, tx1ID, now)
	if err != nil {
		t.Fatalf("EntryInclusionProof(tx_id): %v", err)
	}
	rootBytes, err := statecommit.DecodeStrictLowerHex(commitByTx.EntriesRoot, 32)
	if err != nil {
		t.Fatalf("decode entries_root: %v", err)
	}
	var root32 [32]byte
	copy(root32[:], rootBytes)
	if err := statecommit.VerifyInclusionProofAgainst(proofByTx, int(commitByTx.EntryCount), root32); err != nil {
		t.Fatalf("VerifyInclusionProofAgainst(tx_id): %v", err)
	}

	// 4. ExportEvidence produces a bundle verified offline via BOTH statebridge and `circula state-verify-offline`.
	exp, err := opts.State.ExportEvidence(ctx, netID, now)
	if err != nil {
		t.Fatalf("ExportEvidence: %v", err)
	}
	if len(exp.Snapshot.Entries) == 0 {
		t.Fatal("expected ledger entries in exported snapshot")
	}
	proofByEntry, commitByEntry, err := opts.State.EntryInclusionProof(ctx, netID, exp.Snapshot.Entries[0].ID, now)
	if err != nil {
		t.Fatalf("EntryInclusionProof(entry_id): %v", err)
	}
	if err := statecommit.VerifyInclusionProofAgainst(proofByEntry, int(commitByEntry.EntryCount), root32); err != nil {
		t.Fatalf("VerifyInclusionProofAgainst(entry_id): %v", err)
	}

	verRes, err := statebridge.VerifyAuthenticatedStateExport(exp, nil)
	if err != nil || !verRes.OK {
		t.Fatalf("VerifyAuthenticatedStateExport failed: err=%v res=%+v", err, verRes)
	}

	bundlePath := filepath.Join(t.TempDir(), "circula-evidence.json")
	rawBundle, err := json.MarshalIndent(exp, "", "  ")
	if err != nil {
		t.Fatalf("marshal bundle: %v", err)
	}
	if err := os.WriteFile(bundlePath, append(rawBundle, '\n'), 0o600); err != nil {
		t.Fatalf("write bundle: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"state-verify-offline", "-in", bundlePath, "-json"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("circula state-verify-offline exit=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}

	// Verify live SQLite file bytes were NOT mutated by any read-only bridge call.
	dbAfter := sha256File(t, dbPath)
	if dbBefore != dbAfter {
		t.Fatal("stateWebBridge mutated SQLite database file on read-only operations")
	}

	// 5. End-to-end HTTP test via real newHandlers composition root.
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open for HTTP test: %v", err)
	}
	defer func() { _ = st.Close() }()
	clk := &testutil.Clock{}
	clk.Advance(now.Sub(time.Time{}))
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   &testutil.IDs{},
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		t.Fatalf("service.New for HTTP test: %v", err)
	}
	cfg.CookieSecure = false
	cfg.PublicBaseURL = ""
	_, webH, err := newHandlers(svc, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("newHandlers: %v", err)
	}
	ts := httptest.NewServer(webH)
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	loginPageResp, err := client.Get(ts.URL + "/login")
	if err != nil {
		t.Fatalf("GET /login: %v", err)
	}
	loginBody, _ := io.ReadAll(loginPageResp.Body)
	_ = loginPageResp.Body.Close()

	csrf := extractHiddenInput(t, string(loginBody), "csrf")
	postResp, err := client.PostForm(ts.URL+"/login", url.Values{
		"csrf":     {csrf},
		"login":    {"alice@example.test"},
		"password": {"correct horse battery"},
	})
	if err != nil {
		t.Fatalf("POST /login: %v", err)
	}
	_ = postResp.Body.Close()

	intResp, err := client.Get(ts.URL + "/n/" + netSlug + "/integrity?entry=" + url.QueryEscape(tx1ID))
	if err != nil {
		t.Fatalf("GET /integrity: %v", err)
	}
	intBody, _ := io.ReadAll(intResp.Body)
	_ = intResp.Body.Close()
	if intResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /integrity status=%d want 200", intResp.StatusCode)
	}
	if !strings.Contains(string(intBody), "Status: Verified (0 anomalies)") || !strings.Contains(string(intBody), "Inclusion proof status: Verified") {
		t.Fatalf("unexpected live /integrity HTML body:\n%s", string(intBody))
	}

	evResp, err := client.Get(ts.URL + "/n/" + netSlug + "/integrity/evidence.json")
	if err != nil {
		t.Fatalf("GET /integrity/evidence.json: %v", err)
	}
	evBody, _ := io.ReadAll(evResp.Body)
	_ = evResp.Body.Close()
	if evResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /integrity/evidence.json status=%d want 200", evResp.StatusCode)
	}
	var downloaded statebridge.AuthenticatedStateExport
	if err := json.Unmarshal(evBody, &downloaded); err != nil {
		t.Fatalf("decode downloaded evidence.json: %v", err)
	}
	if res, err := statebridge.VerifyAuthenticatedStateExport(&downloaded, nil); err != nil || !res.OK {
		t.Fatalf("downloaded evidence.json failed offline verification: err=%v res=%+v", err, res)
	}
}

func extractHiddenInput(t *testing.T, body, name string) string {
	t.Helper()
	needle := `name="` + name + `" value="`
	idx := strings.Index(body, needle)
	if idx < 0 {
		t.Fatalf("hidden input %q not found in form", name)
	}
	rest := body[idx+len(needle):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		t.Fatalf("unterminated value for hidden input %q", name)
	}
	return rest[:end]
}

func TestAGCheckpointJobDefaultOffAndEnvOptIn(t *testing.T) {
	dbPath, _, _, _, _ := seedCheckpointFixture(t)
	work := t.TempDir()
	seedPath, pubkeysPath, _ := writeSyntheticSignerFiles(t, work, "daemon-witness", 0x41)
	cpLogPath := filepath.Join(work, "daemon-checkpoints.jsonl")

	// Clear env vars: default must be OFF (zero extra jobs).
	t.Setenv(envCheckpointInterval, "")
	t.Setenv(envCheckpointLogFile, "")
	t.Setenv(envCheckpointSignKeyFile, "")
	t.Setenv(envCheckpointSignerID, "")
	t.Setenv(envCheckpointInstanceID, "")
	t.Setenv(envCheckpointNetwork, "")

	jr := &jobRunner{
		cfg:    &Config{Database: dbPath, PublicBaseURL: "https://daemon.example.test"},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		now:    func() time.Time { return agCheckpointTestEpoch.Add(30 * time.Minute) },
	}
	for _, pj := range jr.periodicJobs() {
		if pj.name == "state-checkpoint" {
			t.Fatal("state-checkpoint periodic job must be default-off when env vars are unset")
		}
	}

	// Explicit interval=0 disables even if log file is set.
	t.Setenv(envCheckpointInterval, "0")
	t.Setenv(envCheckpointLogFile, cpLogPath)
	for _, pj := range jr.periodicJobs() {
		if pj.name == "state-checkpoint" {
			t.Fatal("state-checkpoint periodic job must stay disabled when CIRCULA_CHECKPOINT_INTERVAL=0")
		}
	}

	// Setting CIRCULA_CHECKPOINT_LOG_FILE alone enables with defaultCheckpointInterval.
	t.Setenv(envCheckpointInterval, "")
	var found *periodicJob
	for _, pj := range jr.periodicJobs() {
		if pj.name == "state-checkpoint" {
			p := pj
			found = &p
		}
	}
	if found == nil || found.interval != defaultCheckpointInterval {
		t.Fatalf("expected state-checkpoint with interval=%v, got %+v", defaultCheckpointInterval, found)
	}

	// Setting CIRCULA_CHECKPOINT_INTERVAL + log + signer runs a full signed checkpoint cycle.
	t.Setenv(envCheckpointInterval, "15m")
	t.Setenv(envCheckpointSignKeyFile, seedPath)
	t.Setenv(envCheckpointSignerID, "daemon-witness")
	found = nil
	for _, pj := range jr.periodicJobs() {
		if pj.name == "state-checkpoint" {
			p := pj
			found = &p
		}
	}
	if found == nil || found.interval != 15*time.Minute {
		t.Fatalf("expected state-checkpoint with interval=15m, got %+v", found)
	}
	if err := found.fn(context.Background()); err != nil {
		t.Fatalf("periodic state-checkpoint job failed: %v", err)
	}

	// Verify the checkpoint written by the periodic job reconciles cleanly against live SQLite.
	cpLog, err := statebridge.OpenFileCheckpointLog(cpLogPath)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := cpLog.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 appended checkpoint from daemon job, got %d", len(entries))
	}
	keys, err := statebridge.LoadTrustedKeysFile(pubkeysPath)
	if err != nil {
		t.Fatal(err)
	}
	roDB, err := openReadOnly(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = roDB.Close() }()
	rec, err := statebridge.ReconcileDBAgainstCheckpoints(context.Background(), roDB, "cp-net", statebridge.ExtractOptions{
		InstanceID: "daemon.example.test",
		AsOf:       agCheckpointTestEpoch.Add(30 * time.Minute),
	}, entries, keys)
	if err != nil {
		t.Fatalf("ReconcileDBAgainstCheckpoints: %v", err)
	}
	if !rec.VerificationResult.OK || rec.VerificationResult.GuaranteeLevel != verifyevidence.GuaranteeExternallyCheckpointed {
		t.Fatalf("reconcile failed: %+v", rec.VerificationResult)
	}
}

func TestAGCheckpointCycleSignAppendProgressionAndRefuseOnTamper(t *testing.T) {
	dbPath, netSlug, _, _, postSecondTrade := seedCheckpointFixture(t)
	work := t.TempDir()
	seedPath, pubkeysPath, _ := writeSyntheticSignerFiles(t, work, "witness-cycle", 0x55)
	cpLogPath := filepath.Join(work, "cycle-checkpoints.jsonl")
	olderDBCopy := filepath.Join(work, "older-seq1.db")

	opts := CheckpointJobOptions{
		InstanceID:        "cycle.example.test",
		SignKeyFile:       seedPath,
		SignerID:          "witness-cycle",
		CheckpointLogFile: cpLogPath,
	}
	ctx := context.Background()

	// 1. Cycle 1 at ledger_seq=1: verifies network, signs & appends checkpoint #1 (backup_seq=1).
	t1 := agCheckpointTestEpoch.Add(10 * time.Minute)
	dbHashBefore := sha256File(t, dbPath)
	sum1, err := RunCheckpointCycle(ctx, dbPath, opts, t1)
	if err != nil {
		t.Fatalf("RunCheckpointCycle #1: %v", err)
	}
	if sum1.NetworksChecked != 1 || sum1.NetworksVerified != 1 || sum1.AnomaliesFound != 0 || sum1.CheckpointsAppended != 1 || len(sum1.Errors) != 0 {
		t.Fatalf("unexpected cycle #1 summary: %+v", sum1)
	}
	if sum1.Networks[0].SignedCheckpoint == nil || sum1.Networks[0].SignedCheckpoint.Payload.BackupSeq != 1 || sum1.Networks[0].SignedCheckpoint.Payload.LedgerSeq != 1 {
		t.Fatalf("unexpected checkpoint #1 payload: %+v", sum1.Networks[0].SignedCheckpoint)
	}
	if sha256File(t, dbPath) != dbHashBefore {
		t.Fatal("RunCheckpointCycle mutated the SQLite database file")
	}

	// Preserve an older ledger_seq=1 copy to test rollback rejection after cycle #2.
	copyDBFile(t, dbPath, olderDBCopy)

	// 2. Post second trade (ledger_seq=2) and run cycle #2: monotonic backup_seq=2 appended.
	_ = postSecondTrade()
	t2 := agCheckpointTestEpoch.Add(2 * time.Hour)
	sum2, err := RunCheckpointCycle(ctx, dbPath, opts, t2)
	if err != nil {
		t.Fatalf("RunCheckpointCycle #2: %v", err)
	}
	if sum2.NetworksChecked != 1 || sum2.NetworksVerified != 1 || sum2.AnomaliesFound != 0 || sum2.CheckpointsAppended != 1 || len(sum2.Errors) != 0 {
		t.Fatalf("unexpected cycle #2 summary: %+v", sum2)
	}
	if sum2.Networks[0].SignedCheckpoint == nil || sum2.Networks[0].SignedCheckpoint.Payload.BackupSeq != 2 || sum2.Networks[0].SignedCheckpoint.Payload.LedgerSeq != 2 {
		t.Fatalf("unexpected checkpoint #2 payload: %+v", sum2.Networks[0].SignedCheckpoint)
	}

	// Verify checkpoint log reconciles cleanly across both checkpoints.
	cpLog, err := statebridge.OpenFileCheckpointLog(cpLogPath)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := cpLog.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 checkpoint log entries, got %d", len(entries))
	}
	keys, err := statebridge.LoadTrustedKeysFile(pubkeysPath)
	if err != nil {
		t.Fatal(err)
	}
	roDB, err := openReadOnly(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := statebridge.ReconcileDBAgainstCheckpoints(ctx, roDB, netSlug, statebridge.ExtractOptions{
		InstanceID: opts.InstanceID,
		AsOf:       t2,
	}, entries, keys)
	_ = roDB.Close()
	if err != nil {
		t.Fatalf("ReconcileDBAgainstCheckpoints: %v", err)
	}
	if !rec.VerificationResult.OK || rec.CheckpointsChecked != 2 || !rec.EntriesConsistent || !rec.AuditConsistent {
		t.Fatalf("reconcile across 2 checkpoints failed: %+v", rec)
	}

	// 3. Rollback detection: running against the older seq=1 DB copy must be rejected by FileCheckpointLog.
	t3 := agCheckpointTestEpoch.Add(3 * time.Hour)
	sumRollback, err := RunCheckpointCycle(ctx, olderDBCopy, opts, t3)
	if err != nil {
		t.Fatalf("RunCheckpointCycle (rollback) returned fatal error: %v", err)
	}
	if sumRollback.CheckpointsAppended != 0 || len(sumRollback.Errors) == 0 {
		t.Fatalf("expected rollback rejection with 0 checkpoints appended, got %+v", sumRollback)
	}
	entriesAfterRollback, err := cpLog.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(entriesAfterRollback) != 2 {
		t.Fatalf("rollback attempt must not append to checkpoint log; got %d entries", len(entriesAfterRollback))
	}

	// 4. Direct SQLite balance tampering: RunCheckpointCycle detects anomaly and REFUSES to sign!
	rwDB, err := openRaw(dbPath)
	if err != nil {
		t.Fatalf("openRaw for tamper: %v", err)
	}
	dropTriggersForTamper(t, rwDB)
	if _, err := rwDB.Exec(`UPDATE accounts SET balance = balance + 4200 WHERE is_system = 0`); err != nil {
		_ = rwDB.Close()
		t.Fatalf("tamper accounts.balance: %v", err)
	}
	if err := rwDB.Close(); err != nil {
		t.Fatalf("close tampered db: %v", err)
	}

	t4 := agCheckpointTestEpoch.Add(4 * time.Hour)
	sumTamper, err := RunCheckpointCycle(ctx, dbPath, opts, t4)
	if err != nil {
		t.Fatalf("RunCheckpointCycle (tampered) returned fatal error: %v", err)
	}
	if sumTamper.NetworksChecked != 1 || sumTamper.NetworksVerified != 0 || sumTamper.AnomaliesFound == 0 {
		t.Fatalf("expected anomaly detection on tampered balance, got %+v", sumTamper)
	}
	if sumTamper.CheckpointsAppended != 0 {
		t.Fatalf("RunCheckpointCycle MUST refuse to sign tampered state, but appended %d checkpoint(s)", sumTamper.CheckpointsAppended)
	}
	if len(sumTamper.Networks) != 1 || sumTamper.Networks[0].SignedCheckpoint != nil || sumTamper.Networks[0].RefusedSignReason == "" {
		t.Fatalf("expected explicit refusal reason and nil SignedCheckpoint, got %+v", sumTamper.Networks)
	}
	entriesAfterTamper, err := cpLog.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(entriesAfterTamper) != 2 {
		t.Fatalf("tampered cycle must not append to checkpoint log; got %d entries", len(entriesAfterTamper))
	}
}
