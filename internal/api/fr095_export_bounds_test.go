package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

type apiSlowExportStore struct {
	store.Store
	block atomic.Bool
}

func (s *apiSlowExportStore) View(ctx context.Context, fn func(store.Tx) error) error {
	return s.Store.View(ctx, func(tx store.Tx) error {
		return fn(&apiSlowExportTx{Tx: tx, ctx: ctx, parent: s})
	})
}

type apiSlowExportTx struct {
	store.Tx
	ctx    context.Context
	parent *apiSlowExportStore
}

func (t *apiSlowExportTx) StreamTable(tbl store.ExportTable, netID, memberID string, fn func([]string, []any) error) error {
	if t.parent.block.Load() {
		<-t.ctx.Done()
		return t.ctx.Err()
	}
	return t.Tx.StreamTable(tbl, netID, memberID, fn)
}

func makeAPIToken(t *testing.T, svc *service.Service, actor domain.Actor) string {
	t.Helper()
	raw, _, err := svc.CreateAPIToken(context.Background(), actor, service.TokenInput{
		Name:   "fr095-tok",
		Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func doReq(h http.Handler, method, path, tok, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	r.Header.Set("X-Request-Id", "fr095-req-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func assertProblem(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) problemBody {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, wantStatus, rec.Body.String())
	}
	var pb problemBody
	if err := json.Unmarshal(rec.Body.Bytes(), &pb); err != nil {
		t.Fatalf("decode problem: %v (body: %s)", err, rec.Body.String())
	}
	if pb.Code != wantCode {
		t.Fatalf("problem code = %q, want %q (detail=%q)", pb.Code, wantCode, pb.Detail)
	}
	return pb
}

// FR-095: authorization is verified BEFORE reserving or disclosing shared spool
// capacity. Even when the spool store is full, busy, or unavailable, an
// unauthorized caller receives 403/404 and never learns store state or consumes
// a running slot.
func TestFR095ExportAuthzBeforeSpoolAdmission(t *testing.T) {
	dir := t.TempDir()
	env := testutil.NewEnvConfig(t, nil, func(c *service.Config) { c.OnMemberErased = OnMemberErased })
	admin := env.Person("admin@example.org")
	net, _ := env.Network(admin, "authz-first", nil)
	alice, _ := env.Member(admin, net, "alice@example.org")
	bob, bobM := env.Member(admin, net, "bob@example.org")
	outsider := env.Person("outsider@example.org")
	env.Network(outsider, "other-net", nil)
	erased, _ := env.Member(admin, net, "erased@example.org")
	env.Network(erased, "erased-other", nil)

	// Give bob admin role then create a report targeting bob (conflict on audit/full).
	if err := env.Svc.AssignRole(env.Ctx, admin, net.ID, bobM.ID, domain.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Svc.CreateReport(env.Ctx, alice, net.ID, service.ReportInput{
		TargetType: service.ReportMember, TargetID: bobM.ID, Category: "other", IdempotencyKey: env.Key(),
	}); err != nil {
		t.Fatal(err)
	}

	// Depart and erase `erased` in net while keeping credentials live via erased-other.
	if _, err := env.Svc.DepartMember(env.Ctx, erased, net.ID, service.DepartInput{}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Svc.EraseMyData(env.Ctx, erased, net.ID, "", "correct horse battery"); err != nil {
		t.Fatal(err)
	}

	aliceT := makeAPIToken(t, env.Svc, alice)
	bobT := makeAPIToken(t, env.Svc, bob)
	erasedT := makeAPIToken(t, env.Svc, erased)
	outsiderT := makeAPIToken(t, env.Svc, outsider)

	// Configure a handler with an unusable spool directory AND full running slots.
	h := NewHandlerWithOptions(env.Svc, Options{
		ExportSpoolDir: filepath.Join(dir, "missing-spool"),
		Now:            env.Clock.Now,
	}).(*server)
	t.Cleanup(func() { CloseHandler(h) })

	// Fill all maxExportsRunning slots to simulate a saturated store.
	var held []*exportTicket
	for i := range maxExportsRunning {
		tk, why := h.jobs.beginExport(net.ID, "busy-holder-"+string(rune('a'+i)), true)
		if why != "" {
			t.Fatalf("fill slot %d: %s", i, why)
		}
		held = append(held, tk)
	}
	defer func() {
		for _, tk := range held {
			tk.abort()
		}
	}()

	// Non-admin requesting full/ledger/members/audit gets 403, NOT 503 busy/spool.
	for _, scope := range []string{"ledger", "members", "audit", "full"} {
		rec := doReq(h, "POST", "/api/v1/exports", aliceT, `{"scope":"`+scope+`","format":"json"}`)
		pb := assertProblem(t, rec, 403, "forbidden")
		if strings.Contains(pb.Detail, "storage") || strings.Contains(pb.Detail, "busy") {
			t.Errorf("unauthorized %s leaked store state: %q", scope, pb.Detail)
		}
	}

	// Conflicted admin requesting audit/full gets 403 without conflict or store details.
	for _, scope := range []string{"audit", "full"} {
		rec := doReq(h, "POST", "/api/v1/exports", bobT, `{"scope":"`+scope+`","format":"json"}`)
		pb := assertProblem(t, rec, 403, "forbidden")
		if strings.Contains(strings.ToLower(pb.Detail), "report") || strings.Contains(strings.ToLower(pb.Detail), "conflict") ||
			strings.Contains(pb.Detail, "storage") || strings.Contains(pb.Detail, "busy") {
			t.Errorf("conflicted admin %s leaked details: %q", scope, pb.Detail)
		}
	}

	// Erased member requesting mine gets 403, NOT 503.
	rErased := httptest.NewRequest("POST", "/api/v1/exports", strings.NewReader(`{"scope":"mine","format":"json"}`))
	rErased.Header.Set("Authorization", "Bearer "+erasedT)
	rErased.Header.Set("X-Network", net.ID)
	rErased.Header.Set("Content-Type", "application/json")
	recErased := httptest.NewRecorder()
	h.ServeHTTP(recErased, rErased)
	assertProblem(t, recErased, 403, "forbidden")

	// Outsider targeting net gets 404, NOT 503.
	rOut := httptest.NewRequest("POST", "/api/v1/exports", strings.NewReader(`{"scope":"mine","format":"json"}`))
	rOut.Header.Set("Authorization", "Bearer "+outsiderT)
	rOut.Header.Set("X-Network", net.ID)
	rOut.Header.Set("Content-Type", "application/json")
	recOut := httptest.NewRecorder()
	h.ServeHTTP(recOut, rOut)
	assertProblem(t, recOut, 404, "not-found")
}

// FR-095 / SA2-17: GET /api/v1/exports/{id} re-checks live scope authorization
// before disclosing retained export metadata (sha256, bytes, artefact_url).
func TestFR095GetExportRechecksLiveAuthorization(t *testing.T) {
	env := testutil.NewEnv(t)
	admin := env.Person("admin@example.org")
	net, _ := env.Network(admin, "meta-authz", nil)
	alice, _ := env.Member(admin, net, "alice@example.org")
	bob, bobM := env.Member(admin, net, "bob@example.org")
	if err := env.Svc.AssignRole(env.Ctx, admin, net.ID, bobM.ID, domain.RoleAdmin); err != nil {
		t.Fatal(err)
	}

	h := NewHandlerWithOptions(env.Svc, Options{ExportSpoolDir: t.TempDir(), Now: env.Clock.Now}).(*server)
	t.Cleanup(func() { CloseHandler(h) })
	bobT := makeAPIToken(t, env.Svc, bob)

	create := func(scope string) exportDTO {
		t.Helper()
		rec := doReq(h, "POST", "/api/v1/exports", bobT, `{"scope":"`+scope+`","format":"json"}`)
		if rec.Code != 201 {
			t.Fatalf("create %s: %d %s", scope, rec.Code, rec.Body.String())
		}
		var d exportDTO
		if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}

	auditExp := create("audit")
	fullExp := create("full")
	ledgerExp := create("ledger")

	// Initially authorized: metadata is readable.
	for _, id := range []string{auditExp.ID, fullExp.ID, ledgerExp.ID} {
		if rec := doReq(h, "GET", "/api/v1/exports/"+id, bobT, ""); rec.Code != 200 {
			t.Fatalf("initial getExport %s: %d", id, rec.Code)
		}
	}

	// Report conflict against bob blocks audit and full metadata immediately.
	if _, err := env.Svc.CreateReport(env.Ctx, alice, net.ID, service.ReportInput{
		TargetType: service.ReportMember, TargetID: bobM.ID, Category: "other", IdempotencyKey: env.Key(),
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{auditExp.ID, fullExp.ID} {
		rec := doReq(h, "GET", "/api/v1/exports/"+id, bobT, "")
		pb := assertProblem(t, rec, 403, "forbidden")
		if strings.Contains(rec.Body.String(), "sha256") || strings.Contains(rec.Body.String(), "artefact_url") {
			t.Errorf("conflicted getExport leaked retained metadata: %s", rec.Body.String())
		}
		if strings.Contains(strings.ToLower(pb.Detail), "report") {
			t.Errorf("conflicted getExport leaked conflict detail: %q", pb.Detail)
		}
	}
	// Ledger export is unaffected by report conflict until bob is demoted.
	if rec := doReq(h, "GET", "/api/v1/exports/"+ledgerExp.ID, bobT, ""); rec.Code != 200 {
		t.Fatalf("ledger getExport should remain accessible while admin: %d", rec.Code)
	}

	// Demoting bob blocks ledger metadata too.
	if err := env.Svc.RevokeRole(env.Ctx, admin, net.ID, bobM.ID, domain.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	rec := doReq(h, "GET", "/api/v1/exports/"+ledgerExp.ID, bobT, "")
	assertProblem(t, rec, 403, "forbidden")
	if strings.Contains(rec.Body.String(), "sha256") || strings.Contains(rec.Body.String(), "artefact_url") {
		t.Errorf("demoted getExport leaked retained metadata: %s", rec.Body.String())
	}
}

// FR-095: bounded export completes with 201 and verified ZIP; exceeding size
// bounds (at either service or API archive layer) fails honestly with 413
// payload-too-large, releases spool/slot/bytes, leaves zero stored artefact,
// and logs structured PII-free status.
func TestFR095APIExportSizeAndDurationBounds(t *testing.T) {
	t.Run("bounded_complete", func(t *testing.T) {
		dir := t.TempDir()
		var logs bytes.Buffer
		env := testutil.NewEnvConfig(t, nil, func(c *service.Config) {
			c.ExportMaxBytes = 1 << 20
			c.ExportMaxDuration = 10 * time.Second
		})
		admin := env.Person("admin@example.org")
		net, _ := env.Network(admin, "bounded-ok", nil)
		alice, aliceM := env.Member(admin, net, "alice@example.org")
		bob, bobM := env.Member(admin, net, "bob@example.org")
		env.Trade(net.ID, alice, bob, aliceM, bobM, 400)

		h := NewHandlerWithOptions(env.Svc, Options{
			ExportSpoolDir: dir,
			ExportMaxBytes: 1 << 20,
			Now:            env.Clock.Now,
			Logger:         slog.New(slog.NewJSONHandler(&logs, nil)),
		}).(*server)
		t.Cleanup(func() { CloseHandler(h) })
		adminT := makeAPIToken(t, env.Svc, admin)

		rec := doReq(h, "POST", "/api/v1/exports", adminT, `{"scope":"ledger","format":"csv"}`)
		if rec.Code != 201 {
			t.Fatalf("bounded export: %d %s", rec.Code, rec.Body.String())
		}
		var d exportDTO
		if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		if d.Status != "complete" || d.Bytes <= 0 || d.SHA256 == nil || d.ArtefactURL == nil {
			t.Fatalf("incomplete dto: %+v", d)
		}

		dl := doReq(h, "GET", *d.ArtefactURL, adminT, "")
		if dl.Code != 200 {
			t.Fatalf("download: %d", dl.Code)
		}
		sum := sha256.Sum256(dl.Body.Bytes())
		if hex.EncodeToString(sum[:]) != *d.SHA256 {
			t.Fatal("download checksum mismatch")
		}
		if _, err := zip.NewReader(bytes.NewReader(dl.Body.Bytes()), int64(dl.Body.Len())); err != nil {
			t.Fatalf("invalid zip: %v", err)
		}
		logText := logs.String()
		if !strings.Contains(logText, `"outcome":"complete"`) || !strings.Contains(logText, `"scope":"ledger"`) {
			t.Errorf("missing structured completion log: %s", logText)
		}
		for _, pii := range []string{"admin@example.org", "alice@example.org", "bob@example.org"} {
			if strings.Contains(logText, pii) {
				t.Errorf("PII %q leaked into export log: %s", pii, logText)
			}
		}
	})

	t.Run("size_limit_service_and_spool", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			svcCap int64
			apiCap int64
		}{
			{"service_payload_cap", 256, 1 << 20},
			{"api_archive_cap", 1 << 20, 128},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				var logs bytes.Buffer
				env := testutil.NewEnvConfig(t, nil, func(c *service.Config) {
					c.ExportMaxBytes = tc.svcCap
					c.ExportMaxDuration = 10 * time.Second
				})
				admin := env.Person("admin@example.org")
				net, _ := env.Network(admin, "oversize", nil)
				alice, aliceM := env.Member(admin, net, "alice@example.org")
				bob, bobM := env.Member(admin, net, "bob@example.org")
				for range 10 {
					env.Trade(net.ID, alice, bob, aliceM, bobM, 100)
				}

				h := NewHandlerWithOptions(env.Svc, Options{
					ExportSpoolDir: dir,
					ExportMaxBytes: tc.apiCap,
					Now:            env.Clock.Now,
					Logger:         slog.New(slog.NewJSONHandler(&logs, nil)),
				}).(*server)
				t.Cleanup(func() { CloseHandler(h) })
				adminT := makeAPIToken(t, env.Svc, admin)

				rec := doReq(h, "POST", "/api/v1/exports", adminT, `{"scope":"ledger","format":"json"}`)
				pb := assertProblem(t, rec, http.StatusRequestEntityTooLarge, "payload-too-large")
				if pb.Detail != "export exceeds the maximum allowed size" {
					t.Errorf("unexpected detail: %q", pb.Detail)
				}
				if strings.Contains(rec.Body.String(), dir) || strings.Contains(strings.ToLower(rec.Body.String()), "sql") {
					t.Errorf("error leaked internal details: %s", rec.Body.String())
				}
				if dirEntries(t, dir) != 0 || len(h.jobs.exps) != 0 || h.jobs.bytes != 0 {
					t.Errorf("oversized export left state behind: files=%d exps=%d bytes=%d", dirEntries(t, dir), len(h.jobs.exps), h.jobs.bytes)
				}
				assertIdle(t, h.jobs)
				logText := logs.String()
				if !strings.Contains(logText, `"outcome":"size_limit"`) {
					t.Errorf("expected structured size_limit log, got: %s", logText)
				}
				if strings.Contains(logText, "admin@example.org") || strings.Contains(logText, "alice@example.org") {
					t.Errorf("PII leaked into size_limit log: %s", logText)
				}
			})
		}
	})

	t.Run("duration_limit", func(t *testing.T) {
		dir := t.TempDir()
		var logs bytes.Buffer
		var slow *apiSlowExportStore
		env := testutil.NewEnvConfig(t, func(st store.Store) store.Store {
			slow = &apiSlowExportStore{Store: st}
			return slow
		}, func(c *service.Config) {
			c.ExportMaxBytes = 1 << 20
			c.ExportMaxDuration = 10 * time.Millisecond
		})
		admin := env.Person("admin@example.org")
		net, _ := env.Network(admin, "timeout", nil)
		alice, aliceM := env.Member(admin, net, "alice@example.org")
		bob, bobM := env.Member(admin, net, "bob@example.org")
		env.Trade(net.ID, alice, bob, aliceM, bobM, 100)

		h := NewHandlerWithOptions(env.Svc, Options{
			ExportSpoolDir: dir,
			ExportMaxBytes: 1 << 20,
			Now:            env.Clock.Now,
			Logger:         slog.New(slog.NewJSONHandler(&logs, nil)),
		}).(*server)
		t.Cleanup(func() { CloseHandler(h) })
		adminT := makeAPIToken(t, env.Svc, admin)

		slow.block.Store(true)
		rec := doReq(h, "POST", "/api/v1/exports", adminT, `{"scope":"ledger","format":"csv"}`)
		pb := assertProblem(t, rec, http.StatusServiceUnavailable, "unavailable")
		if rec.Header().Get("Retry-After") == "" {
			t.Error("duration limit 503 missing Retry-After header")
		}
		if pb.Detail != "export did not complete within the allowed time limit; retry later" {
			t.Errorf("unexpected timeout detail: %q", pb.Detail)
		}
		if dirEntries(t, dir) != 0 || len(h.jobs.exps) != 0 || h.jobs.bytes != 0 {
			t.Errorf("timed-out export left state behind: files=%d exps=%d bytes=%d", dirEntries(t, dir), len(h.jobs.exps), h.jobs.bytes)
		}
		assertIdle(t, h.jobs)
		logText := logs.String()
		if !strings.Contains(logText, `"outcome":"duration_limit"`) {
			t.Errorf("expected structured duration_limit log, got: %s", logText)
		}
		if strings.Contains(logText, "admin@example.org") || strings.Contains(logText, "alice@example.org") {
			t.Errorf("PII leaked into duration_limit log: %s", logText)
		}
	})
}
