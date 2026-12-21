package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// OPS-014: /metrics exposes backup timestamp, database/WAL sizes, uptime, and
// schema version with accurate values and Prometheus exposition metadata.
func TestOPS014MetricsOperationalSeries(t *testing.T) {
	fixedNow := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	started := fixedNow.Add(-125 * time.Second)
	backupAt := time.Date(2026, 12, 19, 11, 30, 0, 0, time.UTC)

	// Deterministic rendering via metrics.write checks exact values with a fixed clock.
	m := newMetrics(started)
	m.backupSucceeded(backupAt)
	var b strings.Builder
	m.write(&b, dynamicMetrics{
		version:    "test-ver",
		schemaCur:  binarySchemaVersion(),
		schemaPend: 0,
		dbBytes:    40960,
		walBytes:   8192,
		now:        fixedNow,
	})
	rendered := b.String()
	for _, want := range []string{
		fmt.Sprintf("circula_process_start_time_seconds %d", started.Unix()),
		"circula_uptime_seconds 125",
		fmt.Sprintf("circula_schema_version %d", binarySchemaVersion()),
		"circula_schema_pending_migrations 0",
		"circula_database_size_bytes 40960",
		"circula_database_wal_size_bytes 8192",
		fmt.Sprintf("circula_backup_last_success_timestamp_seconds %v", float64(backupAt.Unix())),
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered metrics missing %q:\n%s", want, rendered)
		}
	}

	// Real HTTP /metrics scrape exposes all operational series from live SQLite files.
	ops, _ := testOps(t)
	ops.metrics.backupSucceeded(backupAt)
	h := ops.routes(stubHandler("api"), stubHandler("web"))
	rec := do(t, h, http.MethodGet, "/metrics", "127.0.0.1:4000", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("/metrics status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("/metrics content-type = %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"# TYPE circula_uptime_seconds gauge",
		"circula_uptime_seconds ",
		"# TYPE circula_schema_version gauge",
		fmt.Sprintf("circula_schema_version %d", binarySchemaVersion()),
		"# TYPE circula_database_size_bytes gauge",
		"circula_database_size_bytes ",
		"# TYPE circula_database_wal_size_bytes gauge",
		"circula_database_wal_size_bytes ",
		"# TYPE circula_backup_last_success_timestamp_seconds gauge",
		fmt.Sprintf("circula_backup_last_success_timestamp_seconds %v", float64(backupAt.Unix())),
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics response missing %q", want)
		}
	}
	// The live database file is non-empty on disk.
	if fileSize(ops.cfg.Database) <= 0 {
		t.Fatalf("expected non-empty database file at %s", ops.cfg.Database)
	}
	if !strings.Contains(body, fmt.Sprintf("circula_database_size_bytes %d", fileSize(ops.cfg.Database))) {
		t.Errorf("circula_database_size_bytes does not match live file size %d", fileSize(ops.cfg.Database))
	}
}
