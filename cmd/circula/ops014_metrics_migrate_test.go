package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// OPS-014: /metrics exposes backup timestamp, database bytes, WAL bytes,
// process uptime seconds, applied schema version and pending migrations.
func TestOPS014MetricsRequiredOperationalSeries(t *testing.T) {
	ops, st := testOps(t)
	started := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	backupAt := time.Date(2026, 6, 1, 12, 30, 0, 0, time.UTC)
	ops.metrics = newMetrics(started)
	ops.metrics.backupSucceeded(backupAt)

	// Hold an active read snapshot while performing real SQLite writes so
	// WAL mode legitimately retains >0 bytes in the -wal file.
	ctx := context.Background()
	readTx, err := st.DB().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = readTx.Rollback() })
	var migCount int
	if err := readTx.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migCount); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `CREATE TABLE IF NOT EXISTS ops014_wal_probe (id INTEGER PRIMARY KEY, payload TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO ops014_wal_probe (payload) VALUES ('ops014-wal-frame')`); err != nil {
		t.Fatal(err)
	}

	walPath := ops.cfg.Database + "-wal"
	dbInfo, err := os.Stat(ops.cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	walInfo, err := os.Stat(walPath)
	if err != nil {
		t.Fatal(err)
	}
	if walInfo.Size() == 0 {
		t.Fatalf("expected non-empty WAL file after real SQLite writes, got 0 bytes")
	}

	h := ops.routes(stubHandler("api"), stubHandler("web"))
	rec := do(t, h, http.MethodGet, "/metrics", "127.0.0.1:1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics status = %d", rec.Code)
	}
	body := rec.Body.String()
	wantCur := binarySchemaVersion()
	for _, want := range []string{
		fmt.Sprintf("circula_process_start_time_seconds %d", started.Unix()),
		"circula_uptime_seconds ",
		fmt.Sprintf("circula_schema_version %d", wantCur),
		"circula_schema_pending_migrations 0",
		fmt.Sprintf("circula_database_size_bytes %d", dbInfo.Size()),
		fmt.Sprintf("circula_database_wal_size_bytes %d", walInfo.Size()),
		fmt.Sprintf("circula_backup_last_success_timestamp_seconds %g", float64(backupAt.Unix())),
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics missing %q\n%s", want, body)
		}
	}
	if err := readTx.Rollback(); err != nil {
		t.Fatal(err)
	}

	// Removing the latest migration row must surface pending > 0.
	if _, err := st.DB().ExecContext(context.Background(),
		`DELETE FROM schema_migrations WHERE version = (SELECT MAX(version) FROM schema_migrations)`); err != nil {
		t.Fatal(err)
	}
	rec2 := do(t, h, http.MethodGet, "/metrics", "127.0.0.1:1", nil)
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET /metrics (pending) status = %d", rec2.Code)
	}
	body2 := rec2.Body.String()
	for _, want := range []string{
		fmt.Sprintf("circula_schema_version %d", wantCur-1),
		"circula_schema_pending_migrations 1",
	} {
		if !strings.Contains(body2, want) {
			t.Errorf("/metrics (pending) missing %q\n%s", want, body2)
		}
	}
}

// OPS-014, OPS-023, QA-027: explicit `circula migrate` emits structured slog
// events (migration_start, migration_complete / migration_failed) with
// from_version, to_version, duration_ms, zero PII, and increments
// circula_migrations_total for both applied and up-to-date no-op runs.
func TestOPS014AndQA027RunMigrateStructuredObservability(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	path := seedV1Database(t, dir)
	fixedNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	cfg := testConfigFor(path)
	cfg.LogFormat = "json"
	targetVer := binarySchemaVersion()

	parseLogs := func(t *testing.T, raw string) []map[string]any {
		t.Helper()
		var recs []map[string]any
		for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var r map[string]any
			if err := json.Unmarshal([]byte(line), &r); err != nil {
				t.Fatalf("expected structured JSON log line, got %q: %v", line, err)
			}
			recs = append(recs, r)
		}
		return recs
	}

	assertNoPII := func(t *testing.T, raw string) {
		t.Helper()
		for _, pii := range []string{"alice01", "bob00002", "Alice", "Bob", "Old Net", "hash-a", "hash-b"} {
			if strings.Contains(raw, pii) {
				t.Errorf("migration structured log leaked PII/domain data %q:\n%s", pii, raw)
			}
		}
	}

	t.Run("normal migration v1 to current", func(t *testing.T) {
		var out, logBuf bytes.Buffer
		m := newMetrics(fixedNow)
		logger := newLogger(cfg, &logBuf)
		if code := runMigrate(context.Background(), cfg, false, &out, &logBuf, logger, m); code != exitOK {
			t.Fatalf("runMigrate failed: code %d\nout=%s\nlog=%s", code, out.String(), logBuf.String())
		}
		assertNoPII(t, logBuf.String())
		recs := parseLogs(t, logBuf.String())

		var sawStart, sawComplete bool
		for _, r := range recs {
			switch r["msg"] {
			case "migration_start":
				sawStart = true
				if r["from_version"] != float64(1) || r["to_version"] != float64(targetVer) {
					t.Errorf("migration_start versions = %v -> %v, want 1 -> %d", r["from_version"], r["to_version"], targetVer)
				}
			case "migration_complete":
				sawComplete = true
				if r["from_version"] != float64(1) || r["to_version"] != float64(targetVer) {
					t.Errorf("migration_complete versions = %v -> %v, want 1 -> %d", r["from_version"], r["to_version"], targetVer)
				}
				if _, ok := r["duration_ms"].(float64); !ok {
					t.Errorf("migration_complete missing numeric duration_ms: %v", r)
				}
				if r["result"] != "applied" {
					t.Errorf("migration_complete result = %v, want applied", r["result"])
				}
			}
		}
		if !sawStart || !sawComplete {
			t.Fatalf("missing structured migration_start (%v) or migration_complete (%v) in:\n%s", sawStart, sawComplete, logBuf.String())
		}

		var mb bytes.Buffer
		m.write(&mb, dynamicMetrics{version: "test", schemaCur: targetVer, now: fixedNow})
		if !strings.Contains(mb.String(), `circula_migrations_total{result="applied"} 1`) {
			t.Errorf("metrics missing applied migration count:\n%s", mb.String())
		}
		if strings.Contains(mb.String(), "circula_backup_last_success_timestamp_seconds 0\n") {
			t.Errorf("metrics did not record pre-migration backup timestamp:\n%s", mb.String())
		}
	})

	t.Run("up-to-date no-op migration", func(t *testing.T) {
		var out, logBuf bytes.Buffer
		m := newMetrics(fixedNow)
		logger := newLogger(cfg, &logBuf)
		if code := runMigrate(context.Background(), cfg, false, &out, &logBuf, logger, m); code != exitOK {
			t.Fatalf("no-op runMigrate failed: code %d\n%s", code, logBuf.String())
		}
		if !strings.Contains(out.String(), "schema is up to date") {
			t.Errorf("stdout missing up-to-date message: %q", out.String())
		}
		assertNoPII(t, logBuf.String())
		recs := parseLogs(t, logBuf.String())

		var sawStart, sawComplete bool
		for _, r := range recs {
			switch r["msg"] {
			case "migration_start":
				sawStart = true
				if r["from_version"] != float64(targetVer) || r["to_version"] != float64(targetVer) {
					t.Errorf("noop migration_start versions = %v -> %v", r["from_version"], r["to_version"])
				}
			case "migration_complete":
				sawComplete = true
				if r["from_version"] != float64(targetVer) || r["to_version"] != float64(targetVer) || r["result"] != "noop" {
					t.Errorf("noop migration_complete = %v", r)
				}
				if _, ok := r["duration_ms"].(float64); !ok {
					t.Errorf("noop migration_complete missing duration_ms: %v", r)
				}
			}
		}
		if !sawStart || !sawComplete {
			t.Fatalf("missing noop migration_start (%v) or migration_complete (%v):\n%s", sawStart, sawComplete, logBuf.String())
		}
		var mb bytes.Buffer
		m.write(&mb, dynamicMetrics{version: "test", schemaCur: targetVer, now: fixedNow})
		if !strings.Contains(mb.String(), `circula_migrations_total{result="noop"} 1`) {
			t.Errorf("metrics missing noop migration count:\n%s", mb.String())
		}
	})

	t.Run("refused newer schema emits migration_failed", func(t *testing.T) {
		newerPath := filepath.Join(t.TempDir(), "newer.db")
		if err := os.WriteFile(newerPath, mustReadFile(t, path), 0o600); err != nil {
			t.Fatal(err)
		}
		raw, err := openRaw(newerPath)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec(`INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, 'future', 1)`, targetVer+1); err != nil {
			t.Fatal(err)
		}
		_ = raw.Close()

		newerCfg := testConfigFor(newerPath)
		newerCfg.LogFormat = "json"
		var out, errOut bytes.Buffer
		m := newMetrics(fixedNow)
		logger := newLogger(newerCfg, &errOut)
		if code := runMigrate(context.Background(), newerCfg, false, &out, &errOut, logger, m); code != exitFailure {
			t.Fatalf("expected failure for newer schema, got %d", code)
		}
		// First line of errOut is the JSON slog record; second line is the CLI message.
		firstLine, _, _ := strings.Cut(errOut.String(), "\n")
		var rec map[string]any
		if err := json.Unmarshal([]byte(firstLine), &rec); err != nil {
			t.Fatalf("expected JSON migration_failed log line, got %q: %v", firstLine, err)
		}
		if rec["msg"] != "migration_failed" || rec["from_version"] != float64(targetVer+1) || rec["to_version"] != float64(targetVer) {
			t.Errorf("unexpected migration_failed record: %v", rec)
		}
		if _, ok := rec["duration_ms"].(float64); !ok {
			t.Errorf("migration_failed missing duration_ms: %v", rec)
		}
		var mb bytes.Buffer
		m.write(&mb, dynamicMetrics{version: "test", schemaCur: targetVer, now: fixedNow})
		if !strings.Contains(mb.String(), `circula_migrations_total{result="refused"} 1`) {
			t.Errorf("metrics missing refused migration count:\n%s", mb.String())
		}
	})
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
