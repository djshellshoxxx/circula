package web

import (
	"archive/zip"
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

type webSlowExportStore struct {
	store.Store
	blockAfterRow atomic.Bool
}

func (s *webSlowExportStore) View(ctx context.Context, fn func(store.Tx) error) error {
	return s.Store.View(ctx, func(tx store.Tx) error {
		return fn(&webSlowExportTx{Tx: tx, ctx: ctx, parent: s})
	})
}

type webSlowExportTx struct {
	store.Tx
	ctx    context.Context
	parent *webSlowExportStore
}

func (t *webSlowExportTx) StreamTable(tbl store.ExportTable, netID, memberID string, fn func([]string, []any) error) error {
	return t.Tx.StreamTable(tbl, netID, memberID, func(cols []string, vals []any) error {
		if err := fn(cols, vals); err != nil {
			return err
		}
		if vals != nil && t.parent.blockAfterRow.Load() {
			<-t.ctx.Done()
			return t.ctx.Err()
		}
		return nil
	})
}

func fr095WebFixture(t *testing.T, maxBytes int64, maxDur time.Duration, level slog.Level) (*testutil.Env, *server, *rc, *webSlowExportStore, *bytes.Buffer) {
	t.Helper()
	var slow *webSlowExportStore
	env := testutil.NewEnvConfig(t, func(st store.Store) store.Store {
		slow = &webSlowExportStore{Store: st}
		return slow
	}, func(cfg *service.Config) {
		cfg.ExportMaxBytes = maxBytes
		cfg.ExportMaxDuration = maxDur
	})
	admin := env.Person("web-admin@example.org")
	net, member := env.Network(admin, "web-bounded", nil)
	alice, aliceM := env.Member(admin, net, "web-alice@example.org")
	bob, bobM := env.Member(admin, net, "web-bob@example.org")
	for range 12 {
		env.Trade(net.ID, alice, bob, aliceM, bobM, 250)
	}
	logs := &bytes.Buffer{}
	s := newServer(env.Svc, Options{
		CSRFKey: []byte("0123456789abcdef0123456789abcdef"),
		Clock:   env.Clock,
		Logger:  slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: level})),
	})
	c := &rc{s: s, ctx: env.Ctx, actor: admin, Net: net, Me: member}
	return env, s, c, slow, logs
}

// FR-095: a bounded web export completes with a valid ZIP archive and emits a
// structured debug completion record without PII.
func TestFR095WebExportBoundedCompletes(t *testing.T) {
	_, s, c, _, logs := fr095WebFixture(t, 1<<20, 10*time.Second, slog.LevelDebug)
	rec := httptest.NewRecorder()
	if panicked := invokeWebExport(s, c, rec, service.ExportLedger, service.FormatCSV); panicked != nil {
		t.Fatalf("bounded web export panicked: %v", panicked)
	}
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("response: status %d ct %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("invalid zip: %v", err)
	}
	foundManifest := false
	for _, f := range zr.File {
		if f.Name == "manifest.json" {
			foundManifest = true
		}
	}
	if !foundManifest {
		t.Fatal("bounded web export missing manifest.json")
	}
	logText := logs.String()
	if !strings.Contains(logText, `"outcome":"complete"`) || !strings.Contains(logText, `"scope":"ledger"`) {
		t.Errorf("missing structured completion log: %s", logText)
	}
	for _, pii := range []string{"web-admin@example.org", "web-alice@example.org", "web-bob@example.org"} {
		if strings.Contains(logText, pii) {
			t.Errorf("PII %q leaked into web export log: %s", pii, logText)
		}
	}
}

// FR-095: a web export exceeding ExportMaxBytes mid-stream aborts with
// http.ErrAbortHandler, never finalizes a valid partial ZIP, and logs
// outcome="size_limit" with zero PII.
func TestFR095WebExportSizeLimitAbortsCleanly(t *testing.T) {
	_, s, c, _, logs := fr095WebFixture(t, 256, 10*time.Second, slog.LevelInfo)
	rec := httptest.NewRecorder()
	panicked := invokeWebExport(s, c, rec, service.ExportLedger, service.FormatJSON)
	if panicked != http.ErrAbortHandler {
		t.Fatalf("expected ErrAbortHandler on mid-stream size breach, got %v (status %d)", panicked, rec.Code)
	}
	if _, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len())); err == nil {
		t.Fatal("oversized web export finalized a partial ZIP")
	}
	entries := logEntries(t, logs.String())
	if len(entries) != 1 || entries[0]["msg"] != "web export interrupted" || entries[0]["outcome"] != "size_limit" {
		t.Fatalf("expected structured size_limit interruption log, got: %s", logs.String())
	}
	for _, pii := range []string{"web-admin@example.org", "web-alice@example.org", "web-bob@example.org"} {
		if strings.Contains(logs.String(), pii) {
			t.Errorf("PII %q leaked into web export error log: %s", pii, logs.String())
		}
	}
}

// FR-095: a web export exceeding ExportMaxDuration mid-stream aborts with
// http.ErrAbortHandler, never finalizes a valid partial ZIP, and logs
// outcome="duration_limit" with zero PII.
func TestFR095WebExportDurationLimitAbortsCleanly(t *testing.T) {
	// The limit also covers the snapshot work before the first row, so it must
	// outlast that setup on a loaded runner; the store then blocks until it fires.
	_, s, c, slow, logs := fr095WebFixture(t, 1<<20, 2*time.Second, slog.LevelInfo)
	slow.blockAfterRow.Store(true)
	rec := httptest.NewRecorder()
	panicked := invokeWebExport(s, c, rec, service.ExportLedger, service.FormatJSON)
	if panicked != http.ErrAbortHandler {
		t.Fatalf("expected ErrAbortHandler on mid-stream duration breach, got %v (status %d)", panicked, rec.Code)
	}
	if _, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len())); err == nil {
		t.Fatal("timed-out web export finalized a partial ZIP")
	}
	entries := logEntries(t, logs.String())
	if len(entries) != 1 || entries[0]["msg"] != "web export interrupted" || entries[0]["outcome"] != "duration_limit" {
		t.Fatalf("expected structured duration_limit interruption log, got: %s", logs.String())
	}
	for _, pii := range []string{"web-admin@example.org", "web-alice@example.org", "web-bob@example.org"} {
		if strings.Contains(logs.String(), pii) {
			t.Errorf("PII %q leaked into web export timeout log: %s", pii, logs.String())
		}
	}
}
