package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

var _ service.ExportObserver = (*metrics)(nil)

func init() {
	// Register sample values for FR-095 export settings so
	// TestEverySettingAcceptedByEverySource validates flag, env, and file sources.
	sampleValues["export-max-bytes"] = "1048576"
	sampleValues["export-max-duration"] = "45s"
}

// FR-095: export-max-bytes and export-max-duration default to bounded values,
// accept valid operator overrides, reject out-of-range values, and map cleanly
// into service.Config and api.Options.
func TestFR095ExportConfigBoundsAndHelpers(t *testing.T) {
	cfg, vals, err := resolveWith(t, nil, baseEnv(t, nil))
	if err != nil {
		t.Fatalf("resolve defaults: %v", err)
	}
	if cfg.ExportMaxBytes != service.DefaultExportMaxBytes {
		t.Errorf("default export-max-bytes = %d, want %d", cfg.ExportMaxBytes, service.DefaultExportMaxBytes)
	}
	if cfg.ExportMaxDuration != service.DefaultExportMaxDuration {
		t.Errorf("default export-max-duration = %s, want %s", cfg.ExportMaxDuration, service.DefaultExportMaxDuration)
	}
	if vals["export-max-bytes"].source != "default" || vals["export-max-duration"].source != "default" {
		t.Errorf("unexpected sources: bytes=%+v dur=%+v", vals["export-max-bytes"], vals["export-max-duration"])
	}

	// Valid operator overrides.
	cfg, _, err = resolveWith(t, []string{"-export-max-bytes", "65536", "-export-max-duration", "1s"}, baseEnv(t, nil))
	if err != nil || cfg.ExportMaxBytes != 65536 || cfg.ExportMaxDuration != time.Second {
		t.Fatalf("min bounds: cfg=%+v err=%v", cfg, err)
	}
	cfg, _, err = resolveWith(t, []string{"-export-max-bytes", "67108864", "-export-max-duration", "10m"}, baseEnv(t, nil))
	if err != nil || cfg.ExportMaxBytes != 64<<20 || cfg.ExportMaxDuration != 10*time.Minute {
		t.Fatalf("max bounds: cfg=%+v err=%v", cfg, err)
	}

	// Helper wiring into service.Config and api.Options.
	var sc service.Config
	applyExportConfig(&sc, cfg)
	if sc.ExportMaxBytes != 64<<20 || sc.ExportMaxDuration != 10*time.Minute {
		t.Errorf("applyExportConfig = %+v", sc)
	}
	var ao api.Options
	applyAPIExportOptions(&ao, cfg)
	if ao.ExportMaxBytes != 64<<20 {
		t.Errorf("applyAPIExportOptions = %+v", ao)
	}

	// Out-of-range values are rejected naming the setting.
	for _, tc := range []struct {
		key, val string
	}{
		{"export-max-bytes", "65535"},
		{"export-max-bytes", "67108865"},
		{"export-max-bytes", "huge"},
		{"export-max-duration", "500ms"},
		{"export-max-duration", "11m"},
		{"export-max-duration", "forever"},
	} {
		_, _, err := resolveWith(t, []string{"-" + tc.key, tc.val}, baseEnv(t, nil))
		if err == nil || !strings.Contains(err.Error(), tc.key) {
			t.Errorf("%s=%s: expected error naming %s, got %v", tc.key, tc.val, tc.key, err)
		}
	}
}

// FR-095 / OPS-014: Prometheus /metrics renders circula_exports_total,
// circula_export_duration_seconds, and circula_export_bytes_total with bounded
// vocabularies only and never leaks member, network, or raw label canaries.
func TestFR095ExportMetricsSeriesAndLabelSafety(t *testing.T) {
	fixedNow := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	m := newMetrics(fixedNow.Add(-time.Minute))

	env := tu.NewEnvConfig(t, nil, func(cfg *service.Config) {
		cfg.ExportMaxBytes = 1 << 20
		cfg.ExportMaxDuration = 10 * time.Second
	})
	env.Svc.SetObserver(m)

	admin := env.Person("metrics-admin@example.org")
	net, _ := env.Network(admin, "metrics-net", nil)
	alice, aliceM := env.Member(admin, net, "metrics-alice@example.org")
	bob, bobM := env.Member(admin, net, "metrics-bob@example.org")
	env.Trade(net.ID, alice, bob, aliceM, bobM, 200)

	// 1. Complete ledger export.
	if _, err := env.Svc.Export(env.Ctx, admin, net.ID, service.ExportLedger, service.FormatJSON, &service.MemSink{}); err != nil {
		t.Fatalf("complete export: %v", err)
	}
	// 2. Refused full export by non-admin.
	if _, err := env.Svc.Export(env.Ctx, alice, net.ID, service.ExportFull, service.FormatJSON, &service.MemSink{}); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("refused export: %v", err)
	}
	// 3. Expired deadline export -> duration_limit.
	expiredCtx, cancel := context.WithDeadline(env.Ctx, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	defer cancel()
	if _, err := env.Svc.Export(expiredCtx, admin, net.ID, service.ExportMembers, service.FormatCSV, &service.MemSink{}); !errors.Is(err, service.ErrExportTimedOut) {
		t.Fatalf("expired export: %v", err)
	}

	// 4. Size limit & arbitrary canary labels must normalize to bounded vocabularies.
	m.ExportFinished("mine", "size_limit", 512, 25*time.Millisecond)
	m.ExportFinished("private-network-canary", "private-outcome-canary", 10, 5*time.Millisecond)

	var b strings.Builder
	m.write(&b, dynamicMetrics{version: "test", now: fixedNow})
	rendered := b.String()

	for _, want := range []string{
		"# TYPE circula_exports_total counter",
		`circula_exports_total{scope="ledger",outcome="complete"} 1`,
		`circula_exports_total{scope="full",outcome="refused"} 1`,
		`circula_exports_total{scope="members",outcome="duration_limit"} 1`,
		`circula_exports_total{scope="mine",outcome="size_limit"} 1`,
		`circula_exports_total{scope="other",outcome="failed"} 1`,
		"# TYPE circula_export_duration_seconds summary",
		`circula_export_duration_seconds_count{scope="ledger"} 1`,
		`circula_export_duration_seconds_count{scope="mine"} 1`,
		`circula_export_duration_seconds_count{scope="other"} 1`,
		"# TYPE circula_export_bytes_total counter",
		`circula_export_bytes_total{scope="mine"} 512`,
		`circula_export_bytes_total{scope="other"} 10`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("metrics output missing %q:\n%s", want, rendered)
		}
	}

	for _, absent := range []string{
		"private-network-canary",
		"private-outcome-canary",
		"metrics-admin@example.org",
		"metrics-alice@example.org",
		"metrics-bob@example.org",
		net.ID,
	} {
		if strings.Contains(rendered, absent) {
			t.Errorf("sensitive or raw label %q leaked into /metrics output", absent)
		}
	}
}
