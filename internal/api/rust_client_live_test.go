package api_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/getkin/kin-openapi/openapi3"
)

// TestRustClientLive exercises the public SDK against the production API handler.
// The protocol CI gate opts in so ordinary Go tests require no Rust toolchain.
func TestRustClientLive(t *testing.T) {
	if os.Getenv("CIRCULA_RUST_CLIENT_LIVE") != "1" {
		t.Skip("run via scripts/run-protocol-conformance.sh with Rust installed")
	}
	w := newWorld(t)
	second, member := w.env.Member(w.admin, w.net, "independent")
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, domain.SystemActor("fixture"), w.net.ID, member.ID, domain.RoleAdmin))
	w.env.Clock.Advance(25 * time.Hour)
	secondToken := w.token(second, domain.ScopeRead, domain.ScopeWrite)
	guestToken := w.token(w.env.Person("guest"), domain.ScopeRead, domain.ScopeWrite)
	// Queue pending requests in a second network without changing acme's policy.
	approver := w.env.Person("approver")
	approvals, _ := w.env.Network(approver, "approvals", func(p *domain.Policy) { p.JoinMode = domain.JoinApproval })
	for _, name := range []string{"applicant1", "applicant2"} {
		testutil.Must(w.env.Svc.JoinNetwork(t.Context(), w.env.Person(name), approvals.ID, name))
	}
	approvalsToken := w.token(approver, domain.ScopeRead, domain.ScopeWrite)
	// A separate clock lets the closure notice expire without aging the other fixtures.
	closed := newWorld(t)
	wantStatus(t, closed.post(closed.adminT, "/admin/network/close", m{"reason": "Completed lifecycle fixture", "notice_days": 30}, ""), 200)
	closed.env.Clock.Advance(31 * 24 * time.Hour)
	testutil.Must(closed.env.Svc.FinaliseClosures(t.Context(), domain.SystemActor("closure-fixture")))

	coverage := new(liveCoverage)
	final := httptest.NewServer(coverage.observe(closed.h))
	defer final.Close()
	server := httptest.NewServer(coverage.observe(w.h))
	defer server.Close()

	cmd := exec.CommandContext(t.Context(), "cargo", "run", "--locked", "--quiet", "-p", "circula-client", "--example", "live_contract")
	cmd.Dir = "../../sdk/rust"
	// Ephemeral credentials travel via stdin, never arguments or environment.
	inputs := []string{
		server.URL, w.aliceT, w.bobT, w.adminT, guestToken, secondToken, approvalsToken, final.URL, closed.adminT,
	}
	session := newWorld(t)
	inputs = append(inputs, liveSessionFixture(t, session, coverage)...)
	cmd.Stdin = strings.NewReader(strings.Join(inputs, "\n") + "\n")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("live Rust client: %v\n%s", err, output)
	}

	coverage.requireAll(t)

	// Independently verify ledger and audit consistency after all client writes.
	for _, token := range []string{w.adminT, approvalsToken} {
		check := w.post(token, "/admin/consistency-checks", nil, w.key())
		wantStatus(t, check, 201)
		if !decode[struct{ OK bool }](t, check).OK {
			t.Fatal("consistency check failed after Rust client workflow")
		}
	}
	verifyLiveRestart(t, w, w.net.ID, approvals.ID)
	verifyLiveRestart(t, session, session.net.ID)
	verifyLiveRestart(t, closed, closed.net.ID)
}

// Discard the service and its HTTP replay cache. Compare the persisted tables
// after reopening SQLite, then verify both network and platform audit chains.
func verifyLiveRestart(t *testing.T, w *world, networks ...string) {
	t.Helper()
	db := w.env.Store.DB()
	var path string
	testutil.Must(0, db.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path))
	before := testutil.Snapshot(t, db)
	testutil.Must(0, w.env.Store.Close())
	reopened := testutil.Must(store.Open(t.Context(), path))
	defer func() { _ = reopened.Close() }()
	if changed := before.Changed(testutil.Snapshot(t, reopened.DB())); len(changed) != 0 {
		t.Fatalf("Rust client effects changed on restart in tables %v", changed)
	}
	svc := testutil.Must(service.New(reopened, service.Config{Clock: w.env.Clock}))
	operator := domain.SystemActor("live-verifier")
	for _, network := range networks {
		report := testutil.Must(svc.VerifyLedger(t.Context(), operator, network))
		if !report.OK || report.AuditEvents == 0 {
			t.Fatal("ledger or audit verification failed on restart")
		}
		t.Logf("verified after reopen: ledger sequence %d, audit events %d", report.LedgerSeq, report.AuditEvents)
	}
	if audit := testutil.Must(svc.VerifyPlatformAudit(t.Context(), operator)); !audit.OK || audit.AuditEvents == 0 {
		t.Fatal("platform audit verification failed on restart")
	}
}

// Observe the production mux's templates only. Never retain paths, bodies or credentials.
type liveCoverage struct{ successful sync.Map }

type liveWriter struct {
	http.ResponseWriter
	status int
}

func (w *liveWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *liveWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (c *liveCoverage) observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := &liveWriter{w, http.StatusOK}
		next.ServeHTTP(out, r)
		if out.status >= 200 && out.status < 300 {
			c.successful.Store(r.Pattern, true)
		}
	})
}

func (c *liveCoverage) requireAll(t *testing.T) {
	t.Helper()
	doc := testutil.Must(openapi3.NewLoader().LoadFromFile("../../docs/api/openapi.yaml"))
	var missing []string
	total := 0
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			total++
			op := method + " " + path
			if _, ok := c.successful.Load(op); !ok {
				missing = append(missing, op)
			}
		}
	}
	if len(missing) != 0 || total < 95 {
		sort.Strings(missing)
		t.Fatalf("expected a successful live response for every OpenAPI operation (at least 95), got %d/%d, missing %v", total-len(missing), total, missing)
	}
	t.Logf("Rust live 2xx operations %d/%d; unqualified %v", total-len(missing), total, missing)
}
