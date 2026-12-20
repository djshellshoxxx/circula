package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// OPS-024: carry the maintenance switch across a real migration and server
// startup. Only restore writes after the live ledger has passed verification.
func TestOPS024UpgradeInMaintenance(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedV1Database(t, t.TempDir())
	t.Log(httpCLI(t, "maintenance", "-database", db, "on"))
	report := httpCLI(t, "migrate", "-database", db)
	t.Log(report)
	for _, want := range []string{"pre-migration backup:", "verified: checksum, integrity ok, schema v1;", "migrated to v", "network old-net: ok"} {
		if !strings.Contains(report, want) {
			t.Fatalf("upgrade report missing %q", want)
		}
	}

	addr := freeAddr(t)
	base := "http://" + addr
	cfg := resolveHTTPConfig(t, map[string]string{
		"CIRCULA_DATABASE":                         db,
		"CIRCULA_LISTEN":                           addr,
		"CIRCULA_PUBLIC_BASE_URL":                  base,
		"CIRCULA_BACKUP_INTERVAL":                  "0",
		"CIRCULA_BACKUP_REQUIRE_ENCRYPTION":        "false",
		"CIRCULA_BACKUP_ALLOW_PLAINTEXT_SYNTHETIC": "true",
		"CIRCULA_COOKIE_SECURE":                    "false",
		"CIRCULA_MIGRATE_MODE":                     "explicit",
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- runServe(ctx, cfg, discardLogger())
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("serve shutdown: %v", err)
			}
		case <-time.After(45 * time.Second):
			t.Error("serve did not stop")
		}
	}()

	client := &http.Client{Timeout: 2 * time.Second}
	await := func(method, path string, status int, text string) {
		t.Helper()
		limit, stop := context.WithTimeout(ctx, 45*time.Second)
		defer stop()
		for {
			req, err := http.NewRequestWithContext(limit, method, base+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := client.Do(req)
			if err == nil {
				body, readErr := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if readErr == nil && resp.StatusCode == status && strings.Contains(string(body), text) {
					t.Logf("%s %s: %d %s", method, path, status, text)
					return
				}
			}
			select {
			case err := <-done:
				t.Fatalf("serve exited early: %v", err)
			case <-limit.Done():
				t.Fatalf("timed out waiting for %s %s to return %d %q", method, path, status, text)
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	await("GET", "/readyz", 200, "")
	await("POST", "/login", 503, "Back soon")
	verified := httpCLI(t, "verify-ledger", "-database", db)
	t.Log(verified)
	if !strings.Contains(verified, "network old-net: ok") {
		t.Fatal("upgraded network not verified")
	}
	t.Log(httpCLI(t, "maintenance", "-database", db, "off"))
	await("GET", "/metrics", 200, "circula_maintenance_mode 0")
}
