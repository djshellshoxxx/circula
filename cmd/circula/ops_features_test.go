package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/httpx"
	"github.com/djshellshoxxx/circula/internal/repository"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/web"
)

func TestOpsOperatorPasswordFile(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	pwFile := writeSecret(t, "correct horse battery staple", 0o600)

	var out, errOut bytes.Buffer
	if code := run([]string{"admin", "create-operator", "-database", db, "-login", "opsfile01", "-password-file", pwFile}, &out, &errOut); code != exitOK {
		t.Fatalf("create-operator -password-file: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "created person") {
		t.Fatalf("unexpected stdout: %q", out.String())
	}

	// Verify environment variable CIRCULA_OPERATOR_PASSWORD_FILE also works.
	t.Setenv(operatorPasswordFileEnv, pwFile)
	out.Reset()
	errOut.Reset()
	if code := run([]string{"admin", "create-operator", "-database", db, "-login", "opsfile02"}, &out, &errOut); code != exitOK {
		t.Fatalf("create-operator env password file: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// Verify stray positional argument is rejected even with -password-file.
	errOut.Reset()
	if code := run([]string{"admin", "create-operator", "-database", db, "-login", "opsfile03", "-password-file", pwFile, "extra"}, &out, &errOut); code != exitUsage ||
		!strings.Contains(errOut.String(), "unexpected arguments") {
		t.Fatalf("stray arg: code=%d err=%q", code, errOut.String())
	}

	// Verify setting both password-file and CIRCULA_OPERATOR_PASSWORD is refused.
	t.Setenv(operatorPasswordEnv, "correct horse battery")
	errOut.Reset()
	if code := run([]string{"admin", "create-operator", "-database", db, "-login", "opsfile04", "-password-file", pwFile}, &out, &errOut); code != exitUsage ||
		!strings.Contains(errOut.String(), "in one place") {
		t.Fatalf("ambiguous password sources: code=%d err=%q", code, errOut.String())
	}
	t.Setenv(operatorPasswordEnv, "")
	t.Setenv(operatorPasswordFileEnv, "")

	// Verify empty password file is refused.
	emptyFile := writeSecret(t, "\n", 0o600)
	errOut.Reset()
	if code := run([]string{"admin", "create-operator", "-database", db, "-login", "opsfile05", "-password-file", emptyFile}, &out, &errOut); code != exitUsage ||
		!strings.Contains(errOut.String(), "empty") {
		t.Fatalf("empty password file: code=%d err=%q", code, errOut.String())
	}

	// Verify 0644 permissions are refused on Unix.
	if runtime.GOOS != "windows" {
		looseFile := writeSecret(t, "correct horse battery staple", 0o644)
		errOut.Reset()
		if code := run([]string{"admin", "create-operator", "-database", db, "-login", "opsfile06", "-password-file", looseFile}, &out, &errOut); code != exitUsage ||
			!strings.Contains(errOut.String(), "chmod 600") {
			t.Fatalf("loose permissions: code=%d err=%q", code, errOut.String())
		}
	}
}

func TestOpsRuntimeLogLevelReloadSIGHUP(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGHUP runtime log-level reload is Unix-only")
	}
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	keyFile := zqKeyFile(t)
	cfgPath := filepath.Join(dir, "circula.json")
	writeCfg := func(level string) {
		t.Helper()
		raw, err := json.Marshal(map[string]any{
			"listen":                     freeAddr(t),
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
	// Resolve once to obtain a valid Config with a fixed listen port.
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
	_ = writeCfg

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

func TestOpsDiskCapacityMetrics(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix statfs disk capacity metrics")
	}
	dir := t.TempDir()
	free, total, ok := diskSpace(dir)
	if !ok || free == 0 || total == 0 || free > total {
		t.Fatalf("diskSpace(%q) = (%d, %d, %v)", dir, free, total, ok)
	}
	// Non-existent child walks up to existing parent directory.
	missingChild := filepath.Join(dir, "backups-not-created-yet")
	cFree, cTotal, cOK := diskSpace(missingChild)
	if !cOK || cTotal == 0 || cFree > cTotal {
		t.Fatalf("diskSpace(%q) = (%d, %d, %v)", missingChild, cFree, cTotal, cOK)
	}
	if _, _, ok := diskSpace(""); ok {
		t.Error("diskSpace(\"\") should return ok=false")
	}

	ops, _ := testOps(t)
	ops.cfg.BackupDir = missingChild
	h := ops.routes(stubHandler("api"), stubHandler("web"))
	rec := do(t, h, http.MethodGet, "/metrics", "127.0.0.1:1234", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("/metrics status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`circula_disk_free_bytes{mount="database"} `,
		`circula_disk_free_bytes{mount="backup"} `,
		`circula_disk_total_bytes{mount="database"} `,
		`circula_disk_total_bytes{mount="backup"} `,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics missing %q:\n%s", want, body)
		}
	}
}

type slowStreamStore struct {
	store.Store
	delay     time.Duration
	cancelled chan error
}

func (s *slowStreamStore) View(ctx context.Context, fn func(repository.Tx) error) error {
	return s.Store.View(ctx, func(tx repository.Tx) error {
		return fn(&slowStreamTx{Tx: tx, ctx: ctx, delay: s.delay, cancelled: s.cancelled})
	})
}

type slowStreamTx struct {
	repository.Tx
	ctx       context.Context
	delay     time.Duration
	cancelled chan error
}

func (tx *slowStreamTx) StreamTable(table repository.ExportTable, netID, memberID string, fn func([]string, []any) error) error {
	if table == repository.TblEntries || table == repository.TblTransactions {
		timer := time.NewTimer(tx.delay)
		defer timer.Stop()
		select {
		case <-tx.ctx.Done():
			select {
			case tx.cancelled <- tx.ctx.Err():
			default:
			}
			return tx.ctx.Err()
		case <-timer.C:
		}
	}
	return tx.Tx.StreamTable(table, netID, memberID, fn)
}

func TestOpsExportTimeoutConfigAndCancellation(t *testing.T) {
	// Config bounds: 5s..1h, default 5m.
	cfg, _, err := resolveWith(t, nil, baseEnv(t, nil))
	if err != nil || cfg.ExportTimeout != 5*time.Minute {
		t.Fatalf("default export-timeout = %v, err=%v", cfg, err)
	}
	if _, _, err := resolveWith(t, []string{"-export-timeout", "4s"}, baseEnv(t, nil)); err == nil {
		t.Error("export-timeout=4s must be rejected")
	}
	if _, _, err := resolveWith(t, []string{"-export-timeout", "2h"}, baseEnv(t, nil)); err == nil {
		t.Error("export-timeout=2h must be rejected")
	}
	if cfg, _, err := resolveWith(t, []string{"-export-timeout", "5s"}, baseEnv(t, nil)); err != nil || cfg.ExportTimeout != 5*time.Second {
		t.Fatalf("export-timeout=5s: %v %v", cfg, err)
	}
	if cfg, _, err := resolveWith(t, []string{"-export-timeout", "1h"}, baseEnv(t, nil)); err != nil || cfg.ExportTimeout != time.Hour {
		t.Fatalf("export-timeout=1h: %v %v", cfg, err)
	}

	// API & Web export context cancellation under bounded export-timeout.
	t.Run("api-timeout", func(t *testing.T) {
		cancelled := make(chan error, 1)
		env := tu.NewEnvWith(t, func(st store.Store) store.Store {
			return &slowStreamStore{Store: st, delay: 3 * time.Second, cancelled: cancelled}
		})
		admin := env.Person("exp-timeout-api@example.org")
		net, _ := env.Network(admin, "exp-timeout-api", nil)
		tok, _ := tu.Must2(env.Svc.CreateAPIToken(env.Ctx, admin, service.TokenInput{Name: "exp", Scopes: []domain.Scope{domain.ScopeRead}}))

		var logs syncBuf
		logger, _ := newLogger(&Config{LogLevel: slog.LevelInfo, LogFormat: "json"}, &logs)
		spool := filepath.Join(t.TempDir(), "spool")
		if err := prepareExportSpool(spool); err != nil {
			t.Fatal(err)
		}
		key := []byte("0123456789abcdef0123456789abcdef")
		apiH := api.NewHandlerWithOptions(env.Svc, api.Options{
			Logger:         logger,
			CSRFKey:        key,
			ExportSpoolDir: spool,
			ExportTimeout:  150 * time.Millisecond,
		})
		t.Cleanup(func() { api.CloseHandler(apiH) })
		ops := &opsServer{
			cfg:     &Config{MaxBodyBytes: 1 << 20, RequestTimeout: 5 * time.Second, ExportTimeout: 150 * time.Millisecond},
			db:      env.Store.DB(),
			logger:  logger,
			metrics: newMetrics(time.Now()),
		}
		srv := httptest.NewServer(ops.routes(apiH, http.NotFoundHandler()))
		defer srv.Close()

		start := time.Now()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/exports", strings.NewReader(`{"scope":"mine","format":"csv"}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("X-Network", net.ID)
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("api export request error: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		elapsed := time.Since(start)
		if resp.StatusCode != http.StatusServiceUnavailable {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("status = %d, want 503: %s", resp.StatusCode, b)
		}
		if elapsed > time.Second {
			t.Fatalf("export took %v; expected bounded cancellation near 60ms", elapsed)
		}
		select {
		case cerr := <-cancelled:
			if !errors.Is(cerr, context.DeadlineExceeded) {
				t.Fatalf("stream error = %v, want DeadlineExceeded", cerr)
			}
		default:
			t.Fatal("export StreamTable did not observe context cancellation")
		}
		if !strings.Contains(logs.String(), "export generation timed out") {
			t.Errorf("timeout not logged: %s", logs.String())
		}
	})

	t.Run("web-export-uses-export-timeout-over-short-request-timeout", func(t *testing.T) {
		cancelled := make(chan error, 1)
		env := tu.NewEnvWith(t, func(st store.Store) store.Store {
			return &slowStreamStore{Store: st, delay: 80 * time.Millisecond, cancelled: cancelled}
		})
		admin := env.Person("exp-timeout-web@example.org")
		env.Network(admin, "exp-timeout-web", nil)
		sess, _ := tu.Must2(env.Svc.Login(env.Ctx, "exp-timeout-web@example.org", "correct horse battery"))

		var logs syncBuf
		logger, _ := newLogger(&Config{LogLevel: slog.LevelInfo, LogFormat: "json"}, &logs)
		key := []byte("0123456789abcdef0123456789abcdef")
		ui := web.NewHandlerWith(env.Svc, web.Options{
			CSRFKey:       key,
			Clock:         env.Clock,
			Logger:        logger,
			ExportTimeout: 500 * time.Millisecond,
		})
		ops := &opsServer{
			cfg:     &Config{MaxBodyBytes: 1 << 20, RequestTimeout: 30 * time.Millisecond, ExportTimeout: 500 * time.Millisecond},
			db:      env.Store.DB(),
			logger:  logger,
			metrics: newMetrics(time.Now()),
		}
		srv := httptest.NewServer(ops.routes(http.NotFoundHandler(), ui))
		defer srv.Close()

		form := url.Values{"scope": {"ledger"}, "format": {"csv"}}
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/n/exp-timeout-web/admin/exports", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-CSRF-Token", (httpx.CSRF{Key: key}).Token(sess))
		req.AddCookie(&http.Cookie{Name: httpx.SessionCookie, Value: sess})
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("web export request error: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("web export status = %d, want 200: %s", resp.StatusCode, b)
		}
	})
}

var _ = sync.Mutex{}
