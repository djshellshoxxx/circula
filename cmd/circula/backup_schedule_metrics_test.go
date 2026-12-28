package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/store"
)

// OPS-014, OPS-015, OPS-018: backup staleness thresholds track the configured
// backup-interval rather than assuming a hardcoded 24h/26h schedule.
func TestBackupScheduleStaleThresholdDerivation(t *testing.T) {
	cases := []struct {
		name     string
		interval time.Duration
		want     time.Duration
	}{
		{name: "disabled_zero", interval: 0, want: 0},
		{name: "disabled_negative", interval: -time.Hour, want: 0},
		{name: "short_5m_min_grace", interval: 5 * time.Minute, want: 20 * time.Minute},
		{name: "short_15m", interval: 15 * time.Minute, want: 30 * time.Minute},
		{name: "30m_schedule", interval: 30 * time.Minute, want: time.Hour},
		{name: "1h_schedule", interval: time.Hour, want: 2 * time.Hour},
		{name: "2h_schedule", interval: 2 * time.Hour, want: 4 * time.Hour},
		{name: "12h_schedule", interval: 12 * time.Hour, want: 14 * time.Hour},
		{name: "default_24h_schedule", interval: 24 * time.Hour, want: 26 * time.Hour},
		{name: "weekly_168h_schedule", interval: 168 * time.Hour, want: 170 * time.Hour},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := backupStaleThreshold(tc.interval); got != tc.want {
				t.Fatalf("backupStaleThreshold(%s) = %s, want %s", tc.interval, got, tc.want)
			}
		})
	}
}

func TestBackupScheduleMetricsExported(t *testing.T) {
	fixedNow := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name              string
		interval          time.Duration
		wantIntervalLine  string
		wantThresholdLine string
	}{
		{
			name:              "24h_default",
			interval:          24 * time.Hour,
			wantIntervalLine:  "circula_backup_interval_seconds 86400",
			wantThresholdLine: "circula_backup_stale_threshold_seconds 93600",
		},
		{
			name:              "1h_schedule",
			interval:          time.Hour,
			wantIntervalLine:  "circula_backup_interval_seconds 3600",
			wantThresholdLine: "circula_backup_stale_threshold_seconds 7200",
		},
		{
			name:              "30m_schedule",
			interval:          30 * time.Minute,
			wantIntervalLine:  "circula_backup_interval_seconds 1800",
			wantThresholdLine: "circula_backup_stale_threshold_seconds 3600",
		},
		{
			name:              "disabled_0",
			interval:          0,
			wantIntervalLine:  "circula_backup_interval_seconds 0",
			wantThresholdLine: "circula_backup_stale_threshold_seconds 0",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMetrics(fixedNow)
			m.setBackupSchedule(tc.interval)
			var b strings.Builder
			m.write(&b, dynamicMetrics{version: "test", now: fixedNow})
			out := b.String()
			for _, want := range []string{
				"# TYPE circula_backup_interval_seconds gauge",
				tc.wantIntervalLine,
				"# TYPE circula_backup_stale_threshold_seconds gauge",
				tc.wantThresholdLine,
			} {
				if !strings.Contains(out, want) {
					t.Errorf("metrics output missing %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestBackupScheduleMetricsExposedOverHTTP(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "circula.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := &Config{
		Database:       dbPath,
		BackupInterval: time.Hour,
		MaxBodyBytes:   1024,
		RequestTimeout: 5 * time.Second,
		MetricsAllow:   []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
	}
	m := newMetrics(policyTestNow)
	m.setBackupSchedule(cfg.BackupInterval)
	ops := &opsServer{
		cfg:     cfg,
		db:      st.DB(),
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		metrics: m,
	}
	ops.ready.Store(true)
	h := ops.routes(stubHandler("api"), stubHandler("web"))
	rec := do(t, h, http.MethodGet, "/metrics", "127.0.0.1:4000", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("/metrics status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"circula_backup_interval_seconds 3600",
		"circula_backup_stale_threshold_seconds 7200",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics missing %q:\n%s", want, body)
		}
	}
}
