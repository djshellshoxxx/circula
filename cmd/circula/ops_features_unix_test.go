//go:build unix

package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestOpsRuntimeLogLevelReloadSIGHUP(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	keyFile := zqKeyFile(t)
	cfgPath := filepath.Join(dir, "circula.json")
	listen := freeAddr(t)
	writeCfgWithListen := func(level string) {
		t.Helper()
		raw, err := json.Marshal(map[string]any{
			"listen":                     listen,
			"public-base-url":            "https://circula.example.test",
			"database":                   db,
			"backup-encryption-key-file": keyFile,
			"log-level":                  level,
			"log-format":                 "json",
			"backup-interval":            "0",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeCfgWithListen("info")

	t.Setenv(envName("log-level"), "")
	cfg, _, err := resolveWith(t, []string{"-config", cfgPath}, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	var logs syncBuf
	logger, lv := newLogger(cfg, &logs)
	if lv == nil || lv.Level() != slog.LevelInfo {
		t.Fatalf("initial level = %v, want info", lv)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runServeWithLevel(ctx, cfg, logger, lv, cfgPath)
	}()

	client := &http.Client{Timeout: 2 * time.Second}
	waitReady := func() {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
			select {
			case e := <-done:
				t.Fatalf("serve exited early: %v\nlogs:\n%s", e, logs.String())
			default:
			}
			resp, err := client.Get("http://" + cfg.Listen + "/readyz")
			if err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return
				}
			}
		}
		t.Fatalf("server never became ready; logs:\n%s", logs.String())
	}
	waitReady()

	// At info level, /healthz debug logs must NOT appear.
	resp, err := client.Get("http://" + cfg.Listen + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if strings.Contains(logs.String(), `"/healthz"`) {
		t.Fatalf("debug /healthz logged at info level:\n%s", logs.String())
	}

	// Update config file to debug and send SIGHUP without restarting serve.
	writeCfgWithListen("debug")
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	waitLog := func(substr string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if strings.Contains(logs.String(), substr) {
				return
			}
		}
		t.Fatalf("timed out waiting for %q in logs:\n%s", substr, logs.String())
	}
	waitLog(`"level":"DEBUG"`)

	resp, err = client.Get("http://" + cfg.Listen + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	waitLog(`"/healthz"`)

	// Invalid config value logs error and keeps prior debug level.
	writeCfgWithListen("loud")
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	waitLog(`"log-level reload failed; keeping the previous level"`)
	if lv.Level() != slog.LevelDebug {
		t.Fatalf("level changed on invalid reload: got %v, want debug", lv.Level())
	}

	// Env var CIRCULA_LOG_LEVEL overrides file on SIGHUP too.
	t.Setenv(envName("log-level"), "warn")
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if lv.Level() == slog.LevelWarn {
			break
		}
	}
	if lv.Level() != slog.LevelWarn {
		t.Fatalf("CIRCULA_LOG_LEVEL reload = %v, want warn", lv.Level())
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("serve shutdown error: %v", err)
	}
}
