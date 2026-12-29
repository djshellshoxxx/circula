package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
)

func runOpsSplit(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func writeSecretKeyFile(t *testing.T, dir, name, raw string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// seedPopulatedV1Database builds a schema-v1 SQLite database with nTrades
// completed trades and hash-chained audit events so preflight stress tests
// exercise realistic migration and verification work.
func seedPopulatedV1Database(t *testing.T, dir string, nTrades int) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(dir, "circula.db")
	ddl, err := os.ReadFile(filepath.Join("..", "..", "internal", "store", "migrations", "0001_init.sql"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := openRaw(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, a...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at INTEGER NOT NULL)`)
	exec(string(ddl))
	exec(`INSERT INTO schema_migrations(version,name,applied_at) VALUES (1,'init',1)`)

	at := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	ms := at.UnixMilli()
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 1000000
	polJSON, err := json.Marshal(pol)
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO persons(id,login,password_hash,created_at) VALUES ('p1','alpha01','hash-a',?),('p2','beta0002','hash-b',?)`, ms, ms)
	exec(`INSERT INTO networks(id,name,slug,status,ledger_seq,created_at) VALUES ('n1','Stress Net','stress-net','active',?,?)`, nTrades, ms)
	exec(`INSERT INTO network_policies(network_id,version,policy_json,effective_at) VALUES ('n1',1,?,?)`, string(polJSON), ms)
	exec(`INSERT INTO members(id,network_id,person_id,display_name,status,join_method,joined_at) VALUES
		('m1','n1','p1','Alpha','active','founder',?),('m2','n1','p2','Beta','active','invitation',?)`, ms, ms)
	exec(`INSERT INTO role_assignments(id,network_id,member_id,role,granted_at) VALUES ('r1','n1','m1','admin',?)`, ms)

	var netDelta int64
	for i := 1; i <= nTrades; i++ {
		amt := int64(50 + i)
		if i%2 == 1 {
			netDelta -= amt
		} else {
			netDelta += amt
		}
	}
	exec(`INSERT INTO accounts(id,network_id,member_id,balance) VALUES ('a1','n1','m1',?),('a2','n1','m2',?)`, netDelta, -netDelta)

	prev := ""
	writeAudit := func(seq int64, ev domain.AuditEvent) {
		ev.NetworkID = "n1"
		ev.Seq = seq
		ev.OccurredAt = at.Add(time.Duration(seq) * time.Second)
		ev.ActorType = domain.ActorMember
		ev.ActorID = "m1"
		ev.PrevHash = prev
		ev.Hash = service.AuditHash(&ev)
		prev = ev.Hash
		exec(`INSERT INTO audit_events(id,network_id,seq,occurred_at,actor_type,actor_id,action,target_type,target_id,summary_after,prev_hash,hash)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			ev.ID, ev.NetworkID, ev.Seq, ev.OccurredAt.UnixMilli(), string(ev.ActorType), ev.ActorID,
			ev.Action, ev.TargetType, ev.TargetID, ev.SummaryAfter, ev.PrevHash, ev.Hash)
	}
	writeAudit(1, domain.AuditEvent{ID: "ae-init", Action: domain.ActNetworkCreated, TargetType: "network", TargetID: "n1"})

	for i := 1; i <= nTrades; i++ {
		amt := int64(50 + i)
		payer, payee := "a1", "a2"
		proposer, acceptor := "m1", "m2"
		if i%2 == 0 {
			payer, payee = "a2", "a1"
			proposer, acceptor = "m2", "m1"
		}
		txID := fmt.Sprintf("tx-%04d", i)
		tMS := at.Add(time.Duration(i) * time.Minute).UnixMilli()
		exec(`INSERT INTO transactions(id,network_id,kind,status,payer_account_id,payee_account_id,amount,created_by,proposed_at)
			VALUES (?,'n1','trade','proposed',?,?,?,?,?)`, txID, payer, payee, amt, proposer, tMS)
		exec(`INSERT INTO entries(id,network_id,tx_id,account_id,amount,ledger_seq,posted_at) VALUES
			(?,'n1',?,?,?, ?,?), (?,'n1',?,?,?, ?,?)`,
			fmt.Sprintf("e-%04d-d", i), txID, payer, -amt, i, tMS,
			fmt.Sprintf("e-%04d-c", i), txID, payee, amt, i, tMS)
		exec(`UPDATE transactions SET status='completed', accepted_by=?, completed_at=?, ledger_seq=? WHERE id=?`,
			acceptor, tMS, i, txID)
		exec(`INSERT INTO transaction_status_events(id,network_id,tx_id,from_status,to_status,actor_id,occurred_at)
			VALUES (?,'n1',?,'proposed','completed',?,?)`,
			fmt.Sprintf("se-%04d", i), txID, acceptor, tMS)
		writeAudit(int64(i+1), domain.AuditEvent{
			ID:           fmt.Sprintf("ae-%04d", i),
			Action:       domain.ActTxCompleted,
			TargetType:   "transaction",
			TargetID:     txID,
			SummaryAfter: fmt.Sprintf(`{"amount":%d}`, amt),
		})
	}
	return path
}

// applyMigrationsUpTo applies embedded migrations 2..targetVersion to an
// existing schema-v1 database so tests can exercise preflight from multiple
// intermediate schema versions.
func applyMigrationsUpTo(t *testing.T, dbPath string, targetVersion int) {
	t.Helper()
	ctx := context.Background()
	migDir := filepath.Join("..", "..", "internal", "store", "migrations")
	entries, err := os.ReadDir(migDir)
	if err != nil {
		t.Fatal(err)
	}
	type migFile struct {
		version int
		name    string
		path    string
	}
	var migs []migFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		prefix, rest, ok := strings.Cut(e.Name(), "_")
		if !ok {
			continue
		}
		v, err := strconv.Atoi(prefix)
		if err != nil || v <= 1 || v > targetVersion {
			continue
		}
		migs = append(migs, migFile{
			version: v,
			name:    strings.TrimSuffix(rest, ".sql"),
			path:    filepath.Join(migDir, e.Name()),
		})
	}
	sort.Slice(migs, func(i, j int) bool { return migs[i].version < migs[j].version })

	db, err := openRaw(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for _, mf := range migs {
		ddl, err := os.ReadFile(mf.path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, string(ddl)); err != nil {
			t.Fatalf("migration %04d_%s: %v", mf.version, mf.name, err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations(version,name,applied_at) VALUES (?,?,?)`,
			mf.version, mf.name, int64(mf.version)); err != nil {
			t.Fatal(err)
		}
	}
}

// E17 (OPS-023): migrate -preflight refuses symlinked databases and
// corrupt/truncated SQLite files without modifying the source DB, safely reads
// a live WAL database under concurrent readers without changing DB or WAL, and
// rehearses populated multi-version upgrades deterministically with clean
// staging removal.
func TestOpsReadinessMigratePreflightSecurityAndStress(t *testing.T) {
	t.Run("refuses_symlinked_database", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation needs privileges on Windows")
		}
		dir := t.TempDir()
		realDB := seedV1Database(t, dir)
		before, _, err := fileSHA256(realDB)
		if err != nil {
			t.Fatal(err)
		}
		linkDB := filepath.Join(dir, "linked.db")
		if err := os.Symlink(realDB, linkDB); err != nil {
			t.Fatal(err)
		}
		args := append([]string{"migrate", "-preflight"}, opsReadinessFlags(t, linkDB)...)
		code, stdout, stderr := runOpsSplit(args...)
		if code != exitFailure || !strings.Contains(stderr, "symlink") {
			t.Fatalf("symlinked DB: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		after, _, err := fileSHA256(realDB)
		if err != nil || after != before {
			t.Fatalf("symlinked preflight modified real DB: before=%s after=%s err=%v", before, after, err)
		}
		if left, _ := filepath.Glob(filepath.Join(dir, "backups", tempDirPrefix+"*")); len(left) != 0 {
			t.Fatalf("leftover staging dirs: %v", left)
		}
	})

	t.Run("refuses_corrupt_and_truncated_sqlite_without_modifying", func(t *testing.T) {
		validDir := t.TempDir()
		validDB := seedV1Database(t, validDir)
		validBytes, err := os.ReadFile(validDB)
		if err != nil {
			t.Fatal(err)
		}
		cases := []struct {
			name string
			data []byte
		}{
			{"corrupt_garbage", bytes.Repeat([]byte("corrupt-sqlite-payload!"), 128)},
			{"truncated_header", append([]byte(nil), validBytes[:512]...)},
			{"truncated_midfile", append([]byte(nil), validBytes[:len(validBytes)/2]...)},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				badDB := filepath.Join(dir, "bad.db")
				if err := os.WriteFile(badDB, tc.data, 0o600); err != nil {
					t.Fatal(err)
				}
				before, _, err := fileSHA256(badDB)
				if err != nil {
					t.Fatal(err)
				}
				args := append([]string{"migrate", "-preflight"}, opsReadinessFlags(t, badDB)...)
				code, stdout, stderr := runOpsSplit(args...)
				if code != exitFailure || !strings.Contains(stderr, "preflight blocked") {
					t.Fatalf("%s: code=%d stdout=%q stderr=%q", tc.name, code, stdout, stderr)
				}
				after, _, err := fileSHA256(badDB)
				if err != nil || after != before {
					t.Fatalf("%s: source file modified: before=%s after=%s err=%v", tc.name, before, after, err)
				}
				if left, _ := filepath.Glob(filepath.Join(dir, "backups", tempDirPrefix+"*")); len(left) != 0 {
					t.Fatalf("%s: leftover staging dirs: %v", tc.name, left)
				}
			})
		}
	})

	t.Run("live_wal_and_concurrent_reads_unchanged", func(t *testing.T) {
		ctx := context.Background()
		dir := t.TempDir()
		dbPath := seedPopulatedV1Database(t, dir, 12)

		// Put the database into WAL mode and commit a fresh row into the WAL
		// while disabling auto-checkpoint so an active non-empty -wal exists
		// throughout preflight.
		writer, err := openRaw(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = writer.Close() }()
		var jm string
		if err := writer.QueryRowContext(ctx, `PRAGMA journal_mode=WAL`).Scan(&jm); err != nil || jm != "wal" {
			t.Fatalf("enable WAL: %q %v", jm, err)
		}
		if _, err := writer.ExecContext(ctx, `PRAGMA wal_autocheckpoint=0`); err != nil {
			t.Fatal(err)
		}
		// Write a valid new person row so the WAL file holds uncommitted-to-main-DB frames.
		atMS := time.Date(2026, 2, 4, 0, 0, 0, 0, time.UTC).UnixMilli()
		if _, err := writer.ExecContext(ctx,
			`INSERT INTO persons(id,login,password_hash,created_at) VALUES ('p-wal','walreader01','hash-w',?)`, atMS); err != nil {
			t.Fatal(err)
		}
		walPath := dbPath + "-wal"
		dbBefore, _, err := fileSHA256(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		walBefore, walSize, err := fileSHA256(walPath)
		if err != nil || walSize == 0 {
			t.Fatalf("expected active non-empty WAL: size=%d err=%v", walSize, err)
		}

		// Launch concurrent read-only readers during preflight.
		stopReaders := make(chan struct{})
		var readerErr atomic.Value
		var readCount atomic.Int64
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				rdb, err := openReadOnly(dbPath)
				if err != nil {
					readerErr.CompareAndSwap(nil, err)
					return
				}
				defer func() { _ = rdb.Close() }()
				for {
					select {
					case <-stopReaders:
						return
					default:
						var n int
						if err := rdb.QueryRowContext(ctx, `SELECT COUNT(*) FROM transactions`).Scan(&n); err != nil {
							readerErr.CompareAndSwap(nil, err)
							return
						}
						if n != 12 {
							readerErr.CompareAndSwap(nil, fmt.Errorf("unexpected tx count %d", n))
							return
						}
						readCount.Add(1)
					}
				}
			}()
		}

		args := append([]string{"migrate", "-preflight"}, opsReadinessFlags(t, dbPath)...)
		code, stdout, stderr := runOpsSplit(args...)
		close(stopReaders)
		wg.Wait()

		if errVal := readerErr.Load(); errVal != nil {
			t.Fatalf("concurrent reader failed: %v", errVal)
		}
		if readCount.Load() == 0 {
			t.Fatal("expected concurrent readers to execute queries")
		}
		if code != exitOK || !strings.Contains(stdout, "preflight ok: rehearsal") {
			t.Fatalf("live WAL preflight: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		dbAfter, _, err := fileSHA256(dbPath)
		if err != nil || dbAfter != dbBefore {
			t.Fatalf("DB modified during live WAL preflight: before=%s after=%s err=%v", dbBefore, dbAfter, err)
		}
		walAfter, _, err := fileSHA256(walPath)
		if err != nil || walAfter != walBefore {
			t.Fatalf("WAL modified during live WAL preflight: before=%s after=%s err=%v", walBefore, walAfter, err)
		}
		if left, _ := filepath.Glob(filepath.Join(dir, "backups", tempDirPrefix+"*")); len(left) != 0 {
			t.Fatalf("staging directories left behind: %v", left)
		}
	})

	t.Run("stress_multiple_schema_versions_and_populated_ledger", func(t *testing.T) {
		head := store.SchemaVersion()
		versions := []int{1, 10, 20, head}
		for _, v := range versions {
			if v > head {
				continue
			}
			t.Run(fmt.Sprintf("schema_v%d", v), func(t *testing.T) {
				dir := t.TempDir()
				dbPath := seedPopulatedV1Database(t, dir, 30)
				if v > 1 {
					applyMigrationsUpTo(t, dbPath, v)
				}
				before, _, err := fileSHA256(dbPath)
				if err != nil {
					t.Fatal(err)
				}
				flags := opsReadinessFlags(t, dbPath)
				args := append([]string{"migrate", "-preflight"}, flags...)

				code1, out1, err1 := runOpsSplit(args...)
				code2, out2, err2 := runOpsSplit(args...)
				if code1 != exitOK || code2 != exitOK {
					t.Fatalf("v%d preflight failed: run1=(%d, %s, %s) run2=(%d, %s, %s)", v, code1, out1, err1, code2, out2, err2)
				}
				if out1 != out2 {
					t.Fatalf("v%d preflight non-deterministic:\nrun1:\n%s\nrun2:\n%s", v, out1, out2)
				}
				wantPending := fmt.Sprintf("pending migrations: %d", head-v)
				if !strings.Contains(out1, wantPending) {
					t.Fatalf("v%d output missing %q:\n%s", v, wantPending, out1)
				}
				if v < head && !strings.Contains(out1, "preflight ok: rehearsal on a copy") {
					t.Fatalf("v%d missing rehearsal ok:\n%s", v, out1)
				}
				if v == head && !strings.Contains(out1, "schema is up to date") {
					t.Fatalf("head v%d missing up-to-date message:\n%s", v, out1)
				}
				after, _, err := fileSHA256(dbPath)
				if err != nil || after != before {
					t.Fatalf("v%d preflight modified source DB: before=%s after=%s err=%v", v, before, after, err)
				}
				if left, _ := filepath.Glob(filepath.Join(dir, "backups", tempDirPrefix+"*")); len(left) != 0 {
					t.Fatalf("v%d leftover staging dirs: %v", v, left)
				}
			})
		}
	})
}

// E05 (OPS-018): backup-status detects manifest HMAC tampering, ciphertext
// digest/size tampering, missing manifests, staleness, symlinked backup/manifest/dir
// paths, and plaintext backups under encryption-required policy, and never leaks
// signing or encryption key material in stdout or stderr.
func TestOpsReadinessBackupStatusSecurityAndTamper(t *testing.T) {
	signSecret := strings.Join([]string{"SIGKEY", "CANARY", "OPS018", "0123456789AB"}, "-")
	encSecret := strings.Join([]string{"ENCKEY", "CANARY", "OPS018", "9876543210ZY"}, "-")
	secretNeedles := []string{
		signSecret,
		hex.EncodeToString([]byte(signSecret)),
		base64.StdEncoding.EncodeToString([]byte(signSecret)),
		base64.RawStdEncoding.EncodeToString([]byte(signSecret)),
		encSecret,
		hex.EncodeToString([]byte(encSecret)),
		base64.StdEncoding.EncodeToString([]byte(encSecret)),
		base64.RawStdEncoding.EncodeToString([]byte(encSecret)),
	}
	assertNoSecretLeak := func(t *testing.T, label, stdout, stderr string) {
		t.Helper()
		combined := stdout + "\n" + stderr
		for _, needle := range secretNeedles {
			if strings.Contains(combined, needle) {
				t.Fatalf("%s leaked secret material in output", label)
			}
		}
	}

	makeSignedEncryptedBackup := func(t *testing.T) (dbPath, bkDir, bkPath, signKeyFile, encKeyFile string) {
		t.Helper()
		dir := t.TempDir()
		dbPath = seedDatabase(t, dir)
		bkDir = filepath.Join(dir, "backups")
		if err := ensurePrivateDir(bkDir); err != nil {
			t.Fatal(err)
		}
		signKeyFile = writeSecretKeyFile(t, dir, "sign.key", signSecret)
		encKeyFile = writeSecretKeyFile(t, dir, "enc.key", encSecret)
		code, stdout, stderr := runOpsSplit(
			"backup", "-database", dbPath, "-backup-dir", bkDir,
			"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile,
			bkDir,
		)
		assertNoSecretLeak(t, "backup", stdout, stderr)
		if code != exitOK {
			t.Fatalf("backup failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		entries, err := listBackups(bkDir)
		if err != nil || len(entries) != 1 {
			t.Fatalf("listBackups: %v %v", entries, err)
		}
		return dbPath, bkDir, entries[0].path, signKeyFile, encKeyFile
	}

	t.Run("healthy_encrypted_signed_backup", func(t *testing.T) {
		dbPath, bkDir, _, signKeyFile, encKeyFile := makeSignedEncryptedBackup(t)
		code, stdout, stderr := runOpsSplit(
			"backup-status", "-database", dbPath, "-backup-dir", bkDir,
			"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile,
		)
		assertNoSecretLeak(t, "healthy", stdout, stderr)
		if code != exitOK || !strings.Contains(stdout, "encrypted: true") || !strings.Contains(stdout, "signature: verified") {
			t.Fatalf("healthy status: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("tampered_manifest_hmac", func(t *testing.T) {
		dbPath, bkDir, bkPath, signKeyFile, encKeyFile := makeSignedEncryptedBackup(t)
		mPath := bkPath + ".manifest.json"
		m, err := readManifest(mPath)
		if err != nil {
			t.Fatal(err)
		}
		if m.HMAC == "" {
			t.Fatal("expected signed manifest")
		}
		flip := "0"
		if strings.HasPrefix(m.HMAC, "0") {
			flip = "1"
		}
		m.HMAC = flip + m.HMAC[1:]
		if err := writeManifest(mPath, m); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := runOpsSplit(
			"backup-status", "-database", dbPath, "-backup-dir", bkDir,
			"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile,
		)
		assertNoSecretLeak(t, "tampered_hmac", stdout, stderr)
		if code != exitFailure || !strings.Contains(stdout, "signature") {
			t.Fatalf("tampered HMAC: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("tampered_ciphertext_digest_and_size", func(t *testing.T) {
		// Same-size single-byte flip inside ciphertext.
		dbPath, bkDir, bkPath, signKeyFile, encKeyFile := makeSignedEncryptedBackup(t)
		raw, err := os.ReadFile(bkPath)
		if err != nil || len(raw) < 32 {
			t.Fatalf("read ciphertext: len=%d err=%v", len(raw), err)
		}
		raw[len(raw)-1] ^= 0xff
		if err := os.WriteFile(bkPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := runOpsSplit(
			"backup-status", "-database", dbPath, "-backup-dir", bkDir,
			"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile,
		)
		assertNoSecretLeak(t, "tampered_digest", stdout, stderr)
		if code != exitFailure || !strings.Contains(stdout, "checksum") {
			t.Fatalf("tampered digest: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}

		// Appended byte changes size and digest.
		if err := os.WriteFile(bkPath, append(raw, 0x42), 0o600); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr = runOpsSplit(
			"backup-status", "-database", dbPath, "-backup-dir", bkDir,
			"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile,
		)
		assertNoSecretLeak(t, "tampered_size", stdout, stderr)
		if code != exitFailure || !strings.Contains(stdout, "checksum") {
			t.Fatalf("tampered size: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("missing_manifest", func(t *testing.T) {
		dbPath, bkDir, bkPath, signKeyFile, encKeyFile := makeSignedEncryptedBackup(t)
		if err := os.Remove(bkPath + ".manifest.json"); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := runOpsSplit(
			"backup-status", "-database", dbPath, "-backup-dir", bkDir,
			"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile,
		)
		assertNoSecretLeak(t, "missing_manifest", stdout, stderr)
		if code != exitFailure || !strings.Contains(stdout, "manifest") {
			t.Fatalf("missing manifest: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("stale_backup_exceeding_threshold", func(t *testing.T) {
		dbPath, bkDir, _, signKeyFile, encKeyFile := makeSignedEncryptedBackup(t)
		code, stdout, stderr := runOpsSplit(
			"backup-status", "-max-age", "1ns", "-database", dbPath, "-backup-dir", bkDir,
			"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile,
		)
		assertNoSecretLeak(t, "stale", stdout, stderr)
		if code != exitFailure || !strings.Contains(stdout, "stale") {
			t.Fatalf("stale backup: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("symlinked_backup_manifest_and_dir", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation needs privileges on Windows")
		}
		// Symlinked manifest.
		dbPath, bkDir, bkPath, signKeyFile, encKeyFile := makeSignedEncryptedBackup(t)
		mPath := bkPath + ".manifest.json"
		movedM := filepath.Join(t.TempDir(), "real.manifest.json")
		if err := os.Rename(mPath, movedM); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(movedM, mPath); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := runOpsSplit(
			"backup-status", "-database", dbPath, "-backup-dir", bkDir,
			"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile,
		)
		assertNoSecretLeak(t, "symlink_manifest", stdout, stderr)
		if code != exitFailure || !strings.Contains(stdout, "symlink") {
			t.Fatalf("symlinked manifest: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}

		// Symlinked backup file.
		dbPath2, bkDir2, bkPath2, signKeyFile2, encKeyFile2 := makeSignedEncryptedBackup(t)
		movedBK := filepath.Join(t.TempDir(), "real.db.enc")
		if err := os.Rename(bkPath2, movedBK); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(movedBK, bkPath2); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr = runOpsSplit(
			"backup-status", "-database", dbPath2, "-backup-dir", bkDir2,
			"-backup-key-file", signKeyFile2, "-backup-encryption-key-file", encKeyFile2,
		)
		assertNoSecretLeak(t, "symlink_backup", stdout, stderr)
		if code != exitFailure || !strings.Contains(stdout, "symlink") {
			t.Fatalf("symlinked backup: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}

		// Symlinked backup directory.
		dbPath3, bkDir3, _, signKeyFile3, encKeyFile3 := makeSignedEncryptedBackup(t)
		linkDir := filepath.Join(t.TempDir(), "backups-link")
		if err := os.Symlink(bkDir3, linkDir); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr = runOpsSplit(
			"backup-status", "-database", dbPath3, "-backup-dir", linkDir,
			"-backup-key-file", signKeyFile3, "-backup-encryption-key-file", encKeyFile3,
		)
		assertNoSecretLeak(t, "symlink_dir", stdout, stderr)
		if code != exitFailure || !strings.Contains(stderr, "symlink") {
			t.Fatalf("symlinked backup-dir: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("plaintext_backup_under_encryption_required_policy", func(t *testing.T) {
		dir := t.TempDir()
		dbPath := seedDatabase(t, dir)
		bkDir := filepath.Join(dir, "backups")
		if err := ensurePrivateDir(bkDir); err != nil {
			t.Fatal(err)
		}
		signKeyFile := writeSecretKeyFile(t, dir, "sign.key", signSecret)
		encKeyFile := writeSecretKeyFile(t, dir, "enc.key", encSecret)

		// Create a signed synthetic plaintext backup.
		code, stdout, stderr := runOpsSplit(
			"backup", "-database", dbPath, "-backup-dir", bkDir,
			"-backup-key-file", signKeyFile,
			"-backup-require-encryption=false", "-backup-allow-plaintext-synthetic=true",
			bkDir,
		)
		assertNoSecretLeak(t, "plaintext_backup", stdout, stderr)
		if code != exitOK {
			t.Fatalf("plaintext backup failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}

		// Inspecting it under encryption-required policy with an encryption key must fail.
		code, stdout, stderr = runOpsSplit(
			"backup-status", "-database", dbPath, "-backup-dir", bkDir,
			"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile,
			"-backup-require-encryption=true",
		)
		assertNoSecretLeak(t, "plaintext_under_enc_key", stdout, stderr)
		if code != exitFailure || !strings.Contains(stdout, "plaintext") {
			t.Fatalf("plaintext under encryption key: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}

		// Inspecting it with encryption required and no encryption key must fail at config load.
		code, stdout, stderr = runOpsSplit(
			"backup-status", "-database", dbPath, "-backup-dir", bkDir,
			"-backup-key-file", signKeyFile,
			"-backup-require-encryption=true",
		)
		assertNoSecretLeak(t, "plaintext_no_key", stdout, stderr)
		if code != exitUsage || !strings.Contains(stderr, "backup-encryption-key") {
			t.Fatalf("encryption required without key: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})
}

// E01 (OPS-007): serve -check-config refuses missing/unreadable/mismatched TLS
// files, symlinked or unwritable audit-mirror paths, and invalid config flags
// BEFORE creating or touching the database file.
func TestOpsReadinessCheckConfigSecurityBoundaries(t *testing.T) {
	assertDBUntouched := func(t *testing.T, dbPath string) {
		t.Helper()
		for _, p := range []string{dbPath, dbPath + "-wal", dbPath + "-shm", dbPath + ".lock"} {
			if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("check-config created %s (err=%v)", p, err)
			}
		}
	}

	baseArgs := func(t *testing.T, dbPath string) []string {
		t.Helper()
		return append([]string{"serve", "-check-config", "-public-base-url", "https://circula.example.test"},
			opsReadinessFlags(t, dbPath)...)
	}

	t.Run("missing_tls_cert_or_key", func(t *testing.T) {
		dir := t.TempDir()
		certPath, keyPath, _ := selfSigned(t, dir, 101)
		cases := []struct {
			name, cert, key string
		}{
			{"missing_cert", filepath.Join(dir, "absent-cert.pem"), keyPath},
			{"missing_key", certPath, filepath.Join(dir, "absent-key.pem")},
			{"cert_without_key", certPath, ""},
			{"key_without_cert", "", keyPath},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dbPath := filepath.Join(t.TempDir(), "never.db")
				args := baseArgs(t, dbPath)
				if tc.cert != "" {
					args = append(args, "-tls-cert-file", tc.cert)
				}
				if tc.key != "" {
					args = append(args, "-tls-key-file", tc.key)
				}
				code, stdout, stderr := runOpsSplit(args...)
				if code != exitUsage || !strings.Contains(stderr, "tls-cert-file") {
					t.Fatalf("%s: code=%d stdout=%q stderr=%q", tc.name, code, stdout, stderr)
				}
				assertDBUntouched(t, dbPath)
			})
		}
	})

	t.Run("unreadable_and_overbroad_tls_files", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("needs non-root Unix permission checks")
		}
		// Unreadable key (mode 0000).
		dir1 := t.TempDir()
		cert1, key1, _ := selfSigned(t, dir1, 102)
		if err := os.Chmod(key1, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(key1, 0o600) })
		db1 := filepath.Join(t.TempDir(), "never.db")
		code, stdout, stderr := runOpsSplit(append(baseArgs(t, db1), "-tls-cert-file", cert1, "-tls-key-file", key1)...)
		if code != exitUsage || !strings.Contains(stderr, "tls-cert-file") {
			t.Fatalf("unreadable key: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		assertDBUntouched(t, db1)

		// Unreadable cert (mode 0000).
		dir2 := t.TempDir()
		cert2, key2, _ := selfSigned(t, dir2, 103)
		if err := os.Chmod(cert2, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(cert2, 0o600) })
		db2 := filepath.Join(t.TempDir(), "never.db")
		code, stdout, stderr = runOpsSplit(append(baseArgs(t, db2), "-tls-cert-file", cert2, "-tls-key-file", key2)...)
		if code != exitUsage || !strings.Contains(stderr, "tls-cert-file") {
			t.Fatalf("unreadable cert: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		assertDBUntouched(t, db2)

		// Group-readable key (mode 0640).
		dir3 := t.TempDir()
		cert3, key3, _ := selfSigned(t, dir3, 104)
		if err := os.Chmod(key3, 0o640); err != nil {
			t.Fatal(err)
		}
		db3 := filepath.Join(t.TempDir(), "never.db")
		code, stdout, stderr = runOpsSplit(append(baseArgs(t, db3), "-tls-cert-file", cert3, "-tls-key-file", key3)...)
		if code != exitUsage || !strings.Contains(stderr, "chmod 600") {
			t.Fatalf("group-readable key: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		assertDBUntouched(t, db3)
	})

	t.Run("mismatched_tls_cert_and_key_pair", func(t *testing.T) {
		cert1, _, _ := selfSigned(t, t.TempDir(), 201)
		_, key2, _ := selfSigned(t, t.TempDir(), 202)
		dbPath := filepath.Join(t.TempDir(), "never.db")
		code, stdout, stderr := runOpsSplit(append(baseArgs(t, dbPath), "-tls-cert-file", cert1, "-tls-key-file", key2)...)
		if code != exitUsage || !strings.Contains(stderr, "tls-cert-file") {
			t.Fatalf("mismatched pair: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		assertDBUntouched(t, dbPath)
	})

	t.Run("symlinked_audit_mirror_path", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation needs privileges on Windows")
		}
		dir := t.TempDir()
		realTarget := filepath.Join(dir, "real-mirror.jsonl")
		if err := os.WriteFile(realTarget, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		linkPath := filepath.Join(dir, "mirror-link.jsonl")
		if err := os.Symlink(realTarget, linkPath); err != nil {
			t.Fatal(err)
		}
		db1 := filepath.Join(t.TempDir(), "never.db")
		code, stdout, stderr := runOpsSplit(append(baseArgs(t, db1), "-audit-mirror-file", linkPath)...)
		if code != exitUsage || !strings.Contains(stderr, "audit-mirror-file") || !strings.Contains(stderr, "symlink") {
			t.Fatalf("symlink mirror: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		assertDBUntouched(t, db1)

		// Dangling symlink must also be rejected.
		dangling := filepath.Join(dir, "dangling.jsonl")
		if err := os.Symlink(filepath.Join(dir, "does-not-exist"), dangling); err != nil {
			t.Fatal(err)
		}
		db2 := filepath.Join(t.TempDir(), "never.db")
		code, stdout, stderr = runOpsSplit(append(baseArgs(t, db2), "-audit-mirror-file", dangling)...)
		if code != exitUsage || !strings.Contains(stderr, "audit-mirror-file") || !strings.Contains(stderr, "symlink") {
			t.Fatalf("dangling symlink mirror: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		assertDBUntouched(t, db2)
	})

	t.Run("unwritable_and_invalid_audit_mirror_path", func(t *testing.T) {
		// Directory as mirror file.
		dirTarget := t.TempDir()
		dbDir := filepath.Join(t.TempDir(), "never.db")
		code, stdout, stderr := runOpsSplit(append(baseArgs(t, dbDir), "-audit-mirror-file", dirTarget)...)
		if code != exitUsage || !strings.Contains(stderr, "audit-mirror-file") {
			t.Fatalf("directory mirror: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		assertDBUntouched(t, dbDir)

		// Missing parent directory.
		missingParent := filepath.Join(t.TempDir(), "no-such-dir", "mirror.jsonl")
		dbMiss := filepath.Join(t.TempDir(), "never.db")
		code, stdout, stderr = runOpsSplit(append(baseArgs(t, dbMiss), "-audit-mirror-file", missingParent)...)
		if code != exitUsage || !strings.Contains(stderr, "audit-mirror-file") {
			t.Fatalf("missing parent mirror: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		assertDBUntouched(t, dbMiss)

		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			return
		}
		// Existing read-only regular file.
		roFile := filepath.Join(t.TempDir(), "ro.jsonl")
		if err := os.WriteFile(roFile, nil, 0o400); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(roFile, 0o600) })
		dbROFile := filepath.Join(t.TempDir(), "never.db")
		code, stdout, stderr = runOpsSplit(append(baseArgs(t, dbROFile), "-audit-mirror-file", roFile)...)
		if code != exitUsage || !strings.Contains(stderr, "audit-mirror-file") {
			t.Fatalf("read-only mirror file: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		assertDBUntouched(t, dbROFile)

		// Unwritable parent directory for non-existent mirror file.
		roDir := filepath.Join(t.TempDir(), "ro-dir")
		if err := os.Mkdir(roDir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o700) })
		dbRODir := filepath.Join(t.TempDir(), "never.db")
		code, stdout, stderr = runOpsSplit(append(baseArgs(t, dbRODir), "-audit-mirror-file", filepath.Join(roDir, "new.jsonl"))...)
		if code != exitUsage || !strings.Contains(stderr, "audit-mirror-file") {
			t.Fatalf("read-only mirror dir: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		assertDBUntouched(t, dbRODir)

		// Owner-restricted parent directory (e.g. 0755 root:root where Perm()&0o222 != 0
		// but effective write access is denied to non-root).
		for _, candidate := range []string{"/", "/etc", "/usr"} {
			if fi, err := os.Stat(candidate); err == nil && fi.IsDir() && fi.Mode().Perm()&0o200 != 0 && fi.Mode().Perm()&0o002 == 0 {
				dbRootDir := filepath.Join(t.TempDir(), "never.db")
				code, stdout, stderr = runOpsSplit(append(baseArgs(t, dbRootDir), "-audit-mirror-file", filepath.Join(candidate, "circula-never-created-audit.jsonl"))...)
				if code != exitUsage || !strings.Contains(stderr, "audit-mirror-file") {
					t.Fatalf("owner-restricted mirror dir %s (mode %o): code=%d stdout=%q stderr=%q", candidate, fi.Mode().Perm(), code, stdout, stderr)
				}
				assertDBUntouched(t, dbRootDir)
				break
			}
		}
	})

	t.Run("invalid_config_flags_and_inline_secret", func(t *testing.T) {
		certPath, keyPath, _ := selfSigned(t, t.TempDir(), 301)
		cfgFile := filepath.Join(t.TempDir(), "bad.conf")
		if err := os.WriteFile(cfgFile, []byte("backup-key = inline-secret-should-be-refused\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cases := []struct {
			name string
			args func(dbPath string) []string
		}{
			{"tls_with_http_public_url", func(dbPath string) []string {
				return append([]string{"serve", "-check-config", "-public-base-url", "http://127.0.0.1:8080",
					"-tls-cert-file", certPath, "-tls-key-file", keyPath}, opsReadinessFlags(t, dbPath)...)
			}},
			{"bad_public_base_url_scheme", func(dbPath string) []string {
				return append([]string{"serve", "-check-config", "-public-base-url", "ftp://circula.example.test"},
					opsReadinessFlags(t, dbPath)...)
			}},
			{"negative_max_body_bytes", func(dbPath string) []string {
				return append(baseArgs(t, dbPath), "-max-body-bytes", "-5")
			}},
			{"inline_secret_in_config_file", func(dbPath string) []string {
				return append(baseArgs(t, dbPath), "-config", cfgFile)
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dbPath := filepath.Join(t.TempDir(), "never.db")
				code, stdout, stderr := runOpsSplit(tc.args(dbPath)...)
				if code != exitUsage {
					t.Fatalf("%s: code=%d stdout=%q stderr=%q", tc.name, code, stdout, stderr)
				}
				assertDBUntouched(t, dbPath)
			})
		}
	})

	t.Run("valid_config_succeeds_without_creating_db", func(t *testing.T) {
		certPath, keyPath, _ := selfSigned(t, t.TempDir(), 302)
		mirrorPath := filepath.Join(t.TempDir(), "audit.jsonl")
		dbPath := filepath.Join(t.TempDir(), "never.db")
		args := append(baseArgs(t, dbPath),
			"-tls-cert-file", certPath, "-tls-key-file", keyPath,
			"-audit-mirror-file", mirrorPath,
		)
		code, stdout, stderr := runOpsSplit(args...)
		if code != exitOK || !strings.Contains(stdout, "tls-cert-file") {
			t.Fatalf("valid check-config: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		assertDBUntouched(t, dbPath)
		if _, err := os.Lstat(mirrorPath); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("check-config created audit mirror file: %v", err)
		}
	})
}

// OPS-007 / RB-012: openAuditMirror refuses final-component symlinks directly
// (O_NOFOLLOW) so a symlink race after checkServeFiles cannot append to or
// create an attacker-chosen target.
func TestAuditMirrorRefusesSymlinkDirect(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("O_NOFOLLOW symlink refusal is Unix-only")
	}
	dir := t.TempDir()

	// Existing target behind symlink.
	victim := filepath.Join(dir, "victim.txt")
	if err := os.WriteFile(victim, []byte("untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "mirror.jsonl")
	if err := os.Symlink(victim, link); err != nil {
		t.Fatal(err)
	}
	if m, err := openAuditMirror(link, discardLogger()); err == nil {
		_ = m.close(context.Background())
		t.Fatal("openAuditMirror followed a symlink to an existing file")
	}
	if got, err := os.ReadFile(victim); err != nil || string(got) != "untouched\n" {
		t.Fatalf("symlink victim modified: %q err=%v", got, err)
	}

	// Dangling symlink must not create the target either.
	missingTarget := filepath.Join(dir, "never-created.jsonl")
	dangling := filepath.Join(dir, "dangling.jsonl")
	if err := os.Symlink(missingTarget, dangling); err != nil {
		t.Fatal(err)
	}
	if m, err := openAuditMirror(dangling, discardLogger()); err == nil {
		_ = m.close(context.Background())
		t.Fatal("openAuditMirror followed a dangling symlink")
	}
	if _, err := os.Lstat(missingTarget); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("openAuditMirror created dangling symlink target: err=%v", err)
	}
}
