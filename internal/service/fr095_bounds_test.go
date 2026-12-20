package service_test

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type recordedExportMetric struct {
	scope, outcome string
	bytes          int64
	dur            time.Duration
}

type captureExportObserver struct {
	mu     sync.Mutex
	events []recordedExportMetric
}

func (c *captureExportObserver) Posted(int)   {}
func (c *captureExportObserver) Replayed(int) {}
func (c *captureExportObserver) ExportFinished(scope, outcome string, bytes int64, dur time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, recordedExportMetric{scope: scope, outcome: outcome, bytes: bytes, dur: dur})
}

func (c *captureExportObserver) snapshot() []recordedExportMetric {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]recordedExportMetric(nil), c.events...)
}

type slowExportStore struct {
	store.Store
	waitForCtx atomic.Bool
	rowsSeen   atomic.Int64
}

func (s *slowExportStore) View(ctx context.Context, fn func(store.Tx) error) error {
	return s.Store.View(ctx, func(tx store.Tx) error {
		return fn(&slowExportTx{Tx: tx, ctx: ctx, parent: s})
	})
}

type slowExportTx struct {
	store.Tx
	ctx    context.Context
	parent *slowExportStore
}

func (t *slowExportTx) StreamTable(tbl store.ExportTable, netID, memberID string, fn func([]string, []any) error) error {
	return t.Tx.StreamTable(tbl, netID, memberID, func(cols []string, vals []any) error {
		if vals != nil {
			t.parent.rowsSeen.Add(1)
			if t.parent.waitForCtx.Load() {
				// Block deterministically until ExportMaxDuration expires ctx.
				<-t.ctx.Done()
				return t.ctx.Err()
			}
		}
		return fn(cols, vals)
	})
}

type cancelAfterRowSink struct {
	inner     *service.MemSink
	cancel    context.CancelFunc
	writes    int
	stopAfter int
}

func (s *cancelAfterRowSink) Create(name string) (io.WriteCloser, error) {
	w, err := s.inner.Create(name)
	if err != nil {
		return nil, err
	}
	return &cancelAfterRowFile{parent: s, w: w}, nil
}

type cancelAfterRowFile struct {
	parent *cancelAfterRowSink
	w      io.WriteCloser
}

func (f *cancelAfterRowFile) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	f.parent.writes++
	if f.parent.writes >= f.parent.stopAfter && f.parent.cancel != nil {
		f.parent.cancel()
		f.parent.cancel = nil
	}
	return n, err
}

func (f *cancelAfterRowFile) Close() error { return f.w.Close() }

// FR-095: a bounded export completes deterministically within configured byte
// and duration bounds, verifies manifest/reconciliation, and reports accurate
// ExportObserver telemetry.
func TestFR095BoundedExportCompletesAndObserves(t *testing.T) {
	env := tu.NewEnvConfig(t, nil, func(cfg *service.Config) {
		cfg.ExportMaxBytes = 1 << 20 // 1 MiB
		cfg.ExportMaxDuration = 10 * time.Second
	})
	obs := &captureExportObserver{}
	env.Svc.SetObserver(obs)

	admin := env.Person("admin@example.org")
	net, _ := env.Network(admin, "bounded", nil)
	alice, aliceM := env.Member(admin, net, "alice@example.org")
	bob, bobM := env.Member(admin, net, "bob@example.org")
	env.Trade(net.ID, alice, bob, aliceM, bobM, 500)

	for _, format := range []service.ExportFormat{service.FormatCSV, service.FormatJSON} {
		sink := &service.MemSink{}
		man, err := env.Svc.Export(env.Ctx, admin, net.ID, service.ExportLedger, format, sink)
		if err != nil {
			t.Fatalf("%s export failed: %v", format, err)
		}
		if man == nil || man.Reconciliation == nil || man.Reconciliation.EntrySum != 0 {
			t.Fatalf("%s invalid manifest/reconciliation: %+v", format, man)
		}
		if len(sink.Bytes("manifest.json")) == 0 {
			t.Fatalf("%s missing manifest.json", format)
		}
	}

	// Refused unauthorized export records outcome="refused" and 0 bytes.
	if _, err := env.Svc.Export(env.Ctx, alice, net.ID, service.ExportFull, service.FormatJSON, &service.MemSink{}); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("expected forbidden for member full export, got %v", err)
	}

	events := obs.snapshot()
	if len(events) != 3 {
		t.Fatalf("expected 3 observed export events, got %d: %+v", len(events), events)
	}
	for i := range 2 {
		if events[i].scope != "ledger" || events[i].outcome != "complete" || events[i].bytes <= 0 || events[i].dur < 0 {
			t.Errorf("event %d = %+v, want ledger/complete with positive bytes", i, events[i])
		}
	}
	if events[2].scope != "full" || events[2].outcome != "refused" || events[2].bytes != 0 {
		t.Errorf("refused event = %+v, want full/refused with 0 bytes", events[2])
	}
}

// FR-095: an export exceeding ExportMaxBytes fails honestly with
// ErrExportTooLarge, stops streaming early, never writes manifest.json, and
// records outcome="size_limit".
func TestFR095ExportSizeLimitFailsHonestly(t *testing.T) {
	for _, format := range []service.ExportFormat{service.FormatCSV, service.FormatJSON} {
		t.Run(string(format), func(t *testing.T) {
			var probe *slowExportStore
			env := tu.NewEnvConfig(t, func(st store.Store) store.Store {
				probe = &slowExportStore{Store: st}
				return probe
			}, func(cfg *service.Config) {
				cfg.ExportMaxBytes = 512 // far below 30 trades
				cfg.ExportMaxDuration = 10 * time.Second
			})
			obs := &captureExportObserver{}
			env.Svc.SetObserver(obs)

			admin := env.Person("admin@example.org")
			net, _ := env.Network(admin, "sizecap", nil)
			alice, aliceM := env.Member(admin, net, "alice@example.org")
			bob, bobM := env.Member(admin, net, "bob@example.org")
			for range 30 {
				env.Trade(net.ID, alice, bob, aliceM, bobM, 100)
			}

			probe.rowsSeen.Store(0)
			sink := &service.MemSink{}
			man, err := env.Svc.Export(env.Ctx, admin, net.ID, service.ExportLedger, format, sink)
			if !errors.Is(err, service.ErrExportTooLarge) {
				t.Fatalf("expected ErrExportTooLarge, got %v", err)
			}
			if domain.CodeOf(err) == domain.CodeInternal || domain.IsRetryable(err) {
				t.Fatalf("size limit error should be non-internal and non-retryable, got code=%s", domain.CodeOf(err))
			}
			if man != nil {
				t.Fatalf("expected nil manifest on size limit failure, got %+v", man)
			}
			if sink.Bytes("manifest.json") != nil {
				t.Fatal("size-limited export must never write manifest.json")
			}
			// 30 trades produce 30 tx + 60 entries + status events + accounts (>120 rows).
			if seen := probe.rowsSeen.Load(); seen >= 120 {
				t.Errorf("export did not stop early: streamed %d rows", seen)
			}
			events := obs.snapshot()
			if len(events) != 1 || events[0].scope != "ledger" || events[0].outcome != "size_limit" {
				t.Fatalf("unexpected observer events: %+v", events)
			}
		})
	}
}

// FR-095: if data files fit within ExportMaxBytes but manifest.json would
// exceed the bound, manifest.json is never created and the export fails with
// ErrExportTooLarge.
func TestFR095ExportSizeLimitBeforeManifestWrite(t *testing.T) {
	// First measure exact data-only bytes for a small members export.
	envMeasure := tu.NewEnvConfig(t, nil, func(cfg *service.Config) {
		cfg.ExportMaxBytes = -1
		cfg.ExportMaxDuration = -1
	})
	adminM := envMeasure.Person("admin@example.org")
	netM, _ := envMeasure.Network(adminM, "manifestcap", nil)
	sinkM := &service.MemSink{}
	manM := tu.Must(envMeasure.Svc.Export(envMeasure.Ctx, adminM, netM.ID, service.ExportMembers, service.FormatJSON, sinkM))
	var dataBytes int64
	for _, f := range manM.Files {
		dataBytes += f.Bytes
	}
	if dataBytes <= 0 || len(sinkM.Bytes("manifest.json")) == 0 {
		t.Fatalf("test premise: dataBytes=%d manifest=%d", dataBytes, len(sinkM.Bytes("manifest.json")))
	}

	// Now cap ExportMaxBytes to dataBytes + 10 (data fits, manifest does not).
	env := tu.NewEnvConfig(t, nil, func(cfg *service.Config) {
		cfg.ExportMaxBytes = dataBytes + 10
		cfg.ExportMaxDuration = 10 * time.Second
	})
	obs := &captureExportObserver{}
	env.Svc.SetObserver(obs)
	admin := env.Person("admin@example.org")
	net, _ := env.Network(admin, "manifestcap", nil)

	sink := &service.MemSink{}
	man, err := env.Svc.Export(env.Ctx, admin, net.ID, service.ExportMembers, service.FormatJSON, sink)
	if !errors.Is(err, service.ErrExportTooLarge) {
		t.Fatalf("expected ErrExportTooLarge on manifest boundary, got %v", err)
	}
	if man != nil || sink.Bytes("manifest.json") != nil {
		t.Fatalf("manifest.json must not be created when manifest exceeds bound: man=%v manifestBytes=%d", man != nil, len(sink.Bytes("manifest.json")))
	}
	events := obs.snapshot()
	if len(events) != 1 || events[0].outcome != "size_limit" {
		t.Fatalf("unexpected observer events: %+v", events)
	}
}

// FR-095: an export exceeding ExportMaxDuration aborts promptly with
// ErrExportTimedOut (CodeUnavailable, retryable), never writes manifest.json,
// and records outcome="duration_limit".
func TestFR095ExportDurationLimitFailsHonestly(t *testing.T) {
	var slow *slowExportStore
	env := tu.NewEnvConfig(t, func(st store.Store) store.Store {
		slow = &slowExportStore{Store: st}
		return slow
	}, func(cfg *service.Config) {
		cfg.ExportMaxBytes = 1 << 20
		cfg.ExportMaxDuration = 10 * time.Millisecond
	})
	obs := &captureExportObserver{}
	env.Svc.SetObserver(obs)

	admin := env.Person("admin@example.org")
	net, _ := env.Network(admin, "durcap", nil)
	alice, aliceM := env.Member(admin, net, "alice@example.org")
	bob, bobM := env.Member(admin, net, "bob@example.org")
	env.Trade(net.ID, alice, bob, aliceM, bobM, 100)

	slow.waitForCtx.Store(true)
	sink := &service.MemSink{}
	man, err := env.Svc.Export(env.Ctx, admin, net.ID, service.ExportLedger, service.FormatJSON, sink)
	if !errors.Is(err, service.ErrExportTimedOut) {
		t.Fatalf("expected ErrExportTimedOut, got %v", err)
	}
	if domain.CodeOf(err) != domain.CodeUnavailable || !domain.IsRetryable(err) {
		t.Fatalf("expected retryable CodeUnavailable, got code=%s retryable=%v", domain.CodeOf(err), domain.IsRetryable(err))
	}
	if man != nil || sink.Bytes("manifest.json") != nil {
		t.Fatal("timed-out export must not return a manifest or write manifest.json")
	}
	events := obs.snapshot()
	if len(events) != 1 || events[0].scope != "ledger" || events[0].outcome != "duration_limit" {
		t.Fatalf("unexpected observer events: %+v", events)
	}
}

// FR-095: SQLite StreamTable checks context cancellation per row and stops
// scanning promptly when the context is cancelled mid-stream.
func TestFR095SQLiteStreamTableAbortsOnContextCancel(t *testing.T) {
	env := tu.NewEnv(t)
	admin := env.Person("admin@example.org")
	net, _ := env.Network(admin, "cancel", nil)
	alice, aliceM := env.Member(admin, net, "alice@example.org")
	bob, bobM := env.Member(admin, net, "bob@example.org")
	for range 25 {
		env.Trade(net.ID, alice, bob, aliceM, bobM, 50)
	}

	ctx, cancel := context.WithCancel(env.Ctx)
	defer cancel()
	mem := &service.MemSink{}
	sink := &cancelAfterRowSink{inner: mem, cancel: cancel, stopAfter: 2}
	man, err := env.Svc.Export(ctx, admin, net.ID, service.ExportLedger, service.FormatJSON, sink)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if man != nil || mem.Bytes("manifest.json") != nil {
		t.Fatal("cancelled export must not write manifest.json")
	}
}
