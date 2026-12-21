package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// gatedPostingStore wraps a real SQLite store so tests can deterministically
// pause an in-flight posting inside Update right after all SQL writes succeed
// and right before COMMIT, while observing request-context cancellation.
type gatedPostingStore struct {
	*store.SQLite

	mu         sync.Mutex
	armed      bool
	entered    chan struct{}
	release    chan struct{}
	reqCtxDone chan struct{}
	unwound    chan struct{}
}

func (g *gatedPostingStore) arm() (entered, release, reqCtxDone, unwound chan struct{}) {
	entered = make(chan struct{})
	release = make(chan struct{})
	reqCtxDone = make(chan struct{})
	unwound = make(chan struct{})
	g.mu.Lock()
	g.armed = true
	g.entered = entered
	g.release = release
	g.reqCtxDone = reqCtxDone
	g.unwound = unwound
	g.mu.Unlock()
	return entered, release, reqCtxDone, unwound
}

func (g *gatedPostingStore) Update(ctx context.Context, fn func(store.Tx) error) error {
	var unwound chan struct{}
	defer func() {
		if unwound != nil {
			close(unwound)
		}
	}()
	return g.SQLite.Update(ctx, func(tx store.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		g.mu.Lock()
		armed := g.armed
		if armed {
			g.armed = false
		}
		entered := g.entered
		release := g.release
		reqCtxDone := g.reqCtxDone
		if armed {
			unwound = g.unwound
		}
		g.mu.Unlock()
		if !armed {
			return nil
		}
		// Watch ctx.Done() independently so tests can prove BaseContext
		// cancellation reached SQLite before releasing the simulated stall.
		stopWatch := make(chan struct{})
		go func() {
			select {
			case <-ctx.Done():
				close(reqCtxDone)
			case <-stopWatch:
			}
		}()
		close(entered)
		<-release
		close(stopWatch)
		return nil
	})
}

type arc016Harness struct {
	dbPath    string
	cfg       *Config
	st        *store.SQLite
	gated     *gatedPostingStore
	svc       *service.Service
	ops       *opsServer
	srv       *http.Server
	ln        net.Listener
	addr      string
	netID     string
	alice     domain.Actor
	bob       domain.Actor
	aliceM    *domain.Member
	bobM      *domain.Member
	bobToken  string
	trade     *domain.Transaction
	clock     *tu.Clock
	closeOnce sync.Once
	apiH      http.Handler
}

func newARC016Harness(t *testing.T, grace time.Duration, slug string) *arc016Harness {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "arc016.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	gated := &gatedPostingStore{SQLite: st}
	clk := &tu.Clock{}
	clk.Advance(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC).Sub(time.Time{}))

	svc, err := service.New(gated, service.Config{
		Clock: clk,
		IDs:   &tu.IDs{},
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		_ = st.Close()
		t.Fatal(err)
	}

	// Seed admin, network, two active members, a bearer token for bob, and one proposed trade.
	reg := func(login string) domain.Actor {
		p, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: login, Password: "correct horse battery"})
		if err != nil {
			t.Fatal(err)
		}
		return domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	}
	admin := reg("admin@example.org")
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 10000
	pol.ResponsePeriodDays = 0
	netObj, _, err := svc.CreateNetwork(ctx, admin, service.CreateNetworkInput{
		Name: "ARC016 " + slug, Slug: slug, Policy: &pol, CreatorDisplayName: "Founder",
	})
	if err != nil {
		t.Fatal(err)
	}
	netObj, err = svc.ActivateNetwork(ctx, admin, netObj.ID)
	if err != nil {
		t.Fatal(err)
	}
	joinMember := func(login string) (domain.Actor, *domain.Member) {
		a := reg(login)
		tok, _, err := svc.CreateInvitation(ctx, admin, netObj.ID, service.InviteInput{})
		if err != nil {
			t.Fatal(err)
		}
		m, err := svc.RedeemInvitation(ctx, a, tok, login)
		if err != nil {
			t.Fatal(err)
		}
		return a, m
	}
	alice, aliceM := joinMember("alice@example.org")
	bob, bobM := joinMember("bob@example.org")

	bobToken, _, err := svc.CreateAPIToken(ctx, bob, service.TokenInput{
		Name:      "arc016-bob",
		Scopes:    []domain.Scope{domain.ScopeRead, domain.ScopeWrite},
		NetworkID: netObj.ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	trade, err := svc.ProposeTransaction(ctx, alice, netObj.ID, service.ProposeInput{
		CounterpartyID: bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         2500,
		IdempotencyKey: "arc016-propose-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	cfg := testConfigFor(dbPath)
	cfg.ShutdownGrace = grace
	cfg.RequestTimeout = 10 * time.Second
	cfg.PublicBaseURL = "https://arc016.example.org"
	cfg.StateDir = dir
	cfg.ExportSpoolDir = filepath.Join(dir, "export-spool")

	logger := discardLogger()
	m := newMetrics(clk.Now())
	ops := &opsServer{
		cfg:     cfg,
		db:      st.DB(),
		logger:  logger,
		metrics: m,
		frozen:  func() int { return len(svc.FrozenNetworks()) },
	}
	apiH, webH, err := newHandlers(svc, cfg, logger)
	if err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		api.CloseHandler(apiH)
		_ = st.Close()
		t.Fatal(err)
	}
	srv := &http.Server{
		Handler:           ops.routes(apiH, webH),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.RequestTimeout,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    1 << 16,
	}

	h := &arc016Harness{
		dbPath:   dbPath,
		cfg:      cfg,
		st:       st,
		gated:    gated,
		svc:      svc,
		ops:      ops,
		srv:      srv,
		ln:       ln,
		addr:     ln.Addr().String(),
		netID:    netObj.ID,
		alice:    alice,
		bob:      bob,
		aliceM:   aliceM,
		bobM:     bobM,
		bobToken: bobToken,
		trade:    trade,
		clock:    clk,
		apiH:     apiH,
	}
	t.Cleanup(func() { h.closeStore() })
	return h
}

func (h *arc016Harness) closeStore() {
	h.closeOnce.Do(func() {
		api.CloseHandler(h.apiH)
		_ = h.st.Close()
	})
}

func (h *arc016Harness) startServer(ctx context.Context) <-chan error {
	errc := make(chan error, 1)
	go func() {
		errc <- serveHTTPWithGrace(ctx, h.srv, h.ln, false, graceFor(h.cfg), discardLogger(), h.ops.ready.Store)
	}()
	return errc
}

func waitForReady(t *testing.T, addr string, serveErr <-chan error) {
	t.Helper()
	client := &http.Client{
		Timeout:   500 * time.Millisecond,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		resp, err := client.Get("http://" + addr + "/readyz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		select {
		case err := <-serveErr:
			t.Fatalf("server exited before becoming ready: %v", err)
		case <-deadline.C:
			t.Fatal("server never became ready")
		case <-ticker.C:
		}
	}
}

type acceptResult struct {
	status int
	body   string
	err    error
}

func postAccept(addr, netID, txID, token, idemKey string) acceptResult {
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	client := &http.Client{Timeout: 5 * time.Second, Transport: tr}
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/api/v1/transactions/"+txID+"/accept", http.NoBody)
	if err != nil {
		return acceptResult{err: err}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Network", netID)
	req.Header.Set("Idempotency-Key", idemKey)
	resp, err := client.Do(req)
	if err != nil {
		return acceptResult{err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return acceptResult{status: resp.StatusCode, body: string(b)}
}

type reopenedLedgerState struct {
	tx             *domain.Transaction
	entryCount     int
	entrySum       int64
	aliceBalance   int64
	bobBalance     int64
	completedAudit int
	idemCount      int
	verify         *service.LedgerReport
}

func inspectReopenedDB(t *testing.T, dbPath, netID, txID, aliceAccID, bobAccID, idemKey string, clk domain.Clock) reopenedLedgerState {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := service.New(st, service.Config{
		Clock: clk,
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		t.Fatalf("new service on reopened store: %v", err)
	}

	var out reopenedLedgerState
	if err := st.View(ctx, func(tx store.Tx) error {
		var err error
		out.tx, err = tx.GetTransaction(netID, txID)
		if err != nil {
			return err
		}
		a, err := tx.GetAccount(netID, aliceAccID)
		if err != nil {
			return err
		}
		b, err := tx.GetAccount(netID, bobAccID)
		if err != nil {
			return err
		}
		out.aliceBalance = a.Balance
		out.bobBalance = b.Balance
		return nil
	}); err != nil {
		t.Fatalf("read reopened ledger state: %v", err)
	}

	if err := st.DB().QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(amount), 0) FROM entries WHERE network_id = ? AND tx_id = ?`,
		netID, txID).Scan(&out.entryCount, &out.entrySum); err != nil {
		t.Fatalf("query entries: %v", err)
	}
	if err := st.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM audit_events WHERE network_id = ? AND action = ? AND target_id = ?`,
		netID, domain.ActTxCompleted, txID).Scan(&out.completedAudit); err != nil {
		t.Fatalf("query audit_events: %v", err)
	}
	if idemKey != "" {
		if err := st.DB().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM idempotency_keys WHERE network_id = ? AND operation = 'tx.accept' AND key = ?`,
			netID, idemKey).Scan(&out.idemCount); err != nil {
			t.Fatalf("query idempotency_keys: %v", err)
		}
	}

	rep, err := svc.VerifyLedger(ctx, domain.SystemActor("arc016-verify"), netID)
	if err != nil {
		t.Fatalf("VerifyLedger: %v", err)
	}
	out.verify = rep
	return out
}

// TestARC016InFlightPostingCompletesWithinShutdownGrace proves that an
// in-flight posting that finishes before shutdown-grace expires completes
// honestly (HTTP 200), leaves balanced ledger entries and audit trail on disk,
// and passes VerifyLedger.
func TestARC016InFlightPostingCompletesWithinShutdownGrace(t *testing.T) {
	const grace = 5 * time.Second
	h := newARC016Harness(t, grace, "complete-within-grace")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serveErr := h.startServer(ctx)
	waitForReady(t, h.addr, serveErr)

	entered, release, _, _ := h.gated.arm()
	const idemKey = "arc016-accept-complete"

	clientCh := make(chan acceptResult, 1)
	go func() {
		clientCh <- postAccept(h.addr, h.netID, h.trade.ID, h.bobToken, idemKey)
	}()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight posting did not reach pre-commit gate")
	}

	sw := tu.StartStopwatch()
	cancel()

	// Wait briefly until shutdown marks the server not ready, and verify the
	// server is still waiting for the in-flight posting to finish.
	readyDeadline := time.NewTimer(2 * time.Second)
	defer readyDeadline.Stop()
	for h.ops.ready.Load() {
		select {
		case <-readyDeadline.C:
			t.Fatal("shutdown did not mark ops.ready=false")
		case <-time.After(5 * time.Millisecond):
		}
	}
	select {
	case err := <-serveErr:
		t.Fatalf("server exited while posting was still in flight within grace: %v", err)
	default:
	}

	// Release the posting well before the 5s grace expires.
	close(release)

	var res acceptResult
	select {
	case res = <-clientCh:
	case <-time.After(5 * time.Second):
		t.Fatal("client posting request did not complete")
	}
	if res.err != nil {
		t.Fatalf("client posting request failed: %v", res.err)
	}
	if res.status != http.StatusOK {
		t.Fatalf("client posting status = %d, want 200; body=%s", res.status, res.body)
	}
	if !strings.Contains(res.body, `"status":"completed"`) {
		t.Fatalf("expected completed transaction in response body, got %s", res.body)
	}

	select {
	case err := <-serveErr:
		if err != nil {
			t.Fatalf("serveHTTPWithGrace returned error on clean drain: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop after in-flight posting finished")
	}
	if elapsed := sw.Elapsed(); elapsed >= grace {
		t.Fatalf("shutdown took %v, expected completion within grace %v", elapsed, grace)
	}

	h.closeStore()
	state := inspectReopenedDB(t, h.dbPath, h.netID, h.trade.ID, h.aliceM.AccountID, h.bobM.AccountID, idemKey, h.clock)
	if state.tx.Status != domain.TxCompleted || state.tx.LedgerSeq <= 0 {
		t.Fatalf("reopened tx: status=%s ledger_seq=%d, want completed with seq>0", state.tx.Status, state.tx.LedgerSeq)
	}
	if state.entryCount != 2 || state.entrySum != 0 {
		t.Fatalf("reopened entries: count=%d sum=%d, want count=2 sum=0", state.entryCount, state.entrySum)
	}
	if state.aliceBalance != -2500 || state.bobBalance != 2500 {
		t.Fatalf("reopened balances: alice=%d bob=%d, want -2500 and +2500", state.aliceBalance, state.bobBalance)
	}
	if state.completedAudit != 1 {
		t.Fatalf("completed audit events = %d, want 1", state.completedAudit)
	}
	if state.idemCount != 1 {
		t.Fatalf("durable idempotency records = %d, want 1", state.idemCount)
	}
	if !state.verify.OK || len(state.verify.Findings) != 0 {
		t.Fatalf("VerifyLedger failed: %+v", state.verify)
	}
}

// TestARC016InFlightPostingRollsBackWhenShutdownGraceExpires proves that when
// an in-flight posting does not finish before shutdown-grace expires:
//  1. the server cancels the in-flight request context and severs connections;
//  2. the client NEVER receives HTTP 2xx (no false success);
//  3. SQLite rolls back completely before teardown closes the database;
//  4. reopened DB shows the trade still proposed, 0 entries, unchanged balances,
//     no completion audit or idempotency row, and VerifyLedger passes.
func TestARC016InFlightPostingRollsBackWhenShutdownGraceExpires(t *testing.T) {
	const grace = 150 * time.Millisecond
	h := newARC016Harness(t, grace, "rollback-on-expiry")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serveErr := h.startServer(ctx)
	waitForReady(t, h.addr, serveErr)

	entered, release, reqCtxDone, unwound := h.gated.arm()
	const idemKey = "arc016-accept-expired"

	clientCh := make(chan acceptResult, 1)
	go func() {
		clientCh <- postAccept(h.addr, h.netID, h.trade.ID, h.bobToken, idemKey)
	}()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight posting did not reach pre-commit gate")
	}

	// Trigger shutdown with short grace while posting stays blocked past grace.
	cancel()

	// After grace expires, serveHTTPWithGrace must cancel BaseContext...
	select {
	case <-reqCtxDone:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("in-flight posting context was not cancelled after shutdown grace expired")
	}

	// ...and sever the client connection so the client never observes HTTP 2xx.
	var res acceptResult
	select {
	case res = <-clientCh:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("client request did not terminate after shutdown grace expired")
	}
	if res.err == nil && res.status >= 200 && res.status < 300 {
		close(release)
		t.Fatalf("FALSE SUCCESS: client received HTTP %d after shutdown grace expired; body=%s", res.status, res.body)
	}

	// Unblock the stalled handler so it unwinds through SQLite's pre-COMMIT
	// ctx.Err() check and ROLLBACK before shutdown's rollback drain completes.
	close(release)

	select {
	case err := <-serveErr:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("serveHTTPWithGrace err = %v, want wrapped context.DeadlineExceeded", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not finish shutdown after releasing stalled handler")
	}

	// Confirm the handler fully unwound its SQLite rollback before returning.
	select {
	case <-unwound:
	default:
		t.Fatal("serveHTTPWithGrace returned before in-flight handler finished unwinding rollback")
	}

	h.closeStore()
	state := inspectReopenedDB(t, h.dbPath, h.netID, h.trade.ID, h.aliceM.AccountID, h.bobM.AccountID, idemKey, h.clock)
	if state.tx.Status != domain.TxProposed || state.tx.LedgerSeq != 0 || state.tx.CompletedAt != nil {
		t.Fatalf("reopened tx after rollback: status=%s ledger_seq=%d completed_at=%v, want proposed/0/nil",
			state.tx.Status, state.tx.LedgerSeq, state.tx.CompletedAt)
	}
	if state.entryCount != 0 || state.entrySum != 0 {
		t.Fatalf("reopened entries after rollback: count=%d sum=%d, want 0/0", state.entryCount, state.entrySum)
	}
	if state.aliceBalance != 0 || state.bobBalance != 0 {
		t.Fatalf("reopened balances after rollback: alice=%d bob=%d, want 0/0", state.aliceBalance, state.bobBalance)
	}
	if state.completedAudit != 0 {
		t.Fatalf("completed audit events after rollback = %d, want 0", state.completedAudit)
	}
	if state.idemCount != 0 {
		t.Fatalf("durable idempotency records after rollback = %d, want 0", state.idemCount)
	}
	if !state.verify.OK || len(state.verify.Findings) != 0 {
		t.Fatalf("VerifyLedger failed after rollback: %+v", state.verify)
	}

	// Verify the same Idempotency-Key can succeed cleanly after restart.
	st2, err := store.Open(context.Background(), h.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st2.Close() }()
	svc2, err := service.New(st2, service.Config{
		Clock: h.clock,
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		t.Fatal(err)
	}
	completed, err := svc2.AcceptTransaction(context.Background(), h.bob, h.netID, service.TxRef{
		TxID:           h.trade.ID,
		IdempotencyKey: idemKey,
	})
	if err != nil {
		t.Fatalf("retry AcceptTransaction after restart with same Idempotency-Key: %v", err)
	}
	if completed.Status != domain.TxCompleted {
		t.Fatalf("retry status = %s, want completed", completed.Status)
	}
}

// TestARC016ShutdownRejectsNewPostingsAndNeverFalselySucceeds proves that once
// shutdown starts, /readyz reports 503 not-ready, new posting requests over TCP
// or raced onto the handler are rejected (never 2xx), and the ledger remains
// untouched.
func TestARC016ShutdownRejectsNewPostingsAndNeverFalselySucceeds(t *testing.T) {
	h := newARC016Harness(t, 2*time.Second, "reject-new-postings")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Create a second trade whose in-flight accept holds shutdown in the
	// draining phase while we probe /readyz and attempt to post h.trade.
	blockerTrade, err := h.svc.ProposeTransaction(ctx, h.alice, h.netID, service.ProposeInput{
		CounterpartyID: h.bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         100,
		IdempotencyKey: "arc016-propose-blocker",
	})
	if err != nil {
		t.Fatal(err)
	}

	serveErr := h.startServer(ctx)
	waitForReady(t, h.addr, serveErr)

	entered, release, _, _ := h.gated.arm()
	blockerCh := make(chan acceptResult, 1)
	go func() {
		blockerCh <- postAccept(h.addr, h.netID, blockerTrade.ID, h.bobToken, "arc016-blocker-accept")
	}()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("blocker posting did not enter gate")
	}

	// Begin shutdown while blockerTrade is draining.
	cancel()

	// Wait until shutdown marks not-ready and enters draining mode.
	waitDeadline := time.NewTimer(2 * time.Second)
	defer waitDeadline.Stop()
	for h.ops.ready.Load() {
		select {
		case <-waitDeadline.C:
			close(release)
			t.Fatal("shutdown did not flip ops.ready to false")
		case <-time.After(5 * time.Millisecond):
		}
	}

	// 1. /readyz reports 503 {"status":"not-ready"}.
	rzRec := httptest.NewRecorder()
	rzReq := httptest.NewRequest(http.MethodGet, "/readyz", http.NoBody)
	h.srv.Handler.ServeHTTP(rzRec, rzReq)
	if rzRec.Code != http.StatusServiceUnavailable {
		close(release)
		t.Fatalf("/readyz during shutdown status = %d, want 503; body=%s", rzRec.Code, rzRec.Body.String())
	}
	var rzBody map[string]string
	if err := json.Unmarshal(rzRec.Body.Bytes(), &rzBody); err != nil || rzBody["status"] != "not-ready" {
		close(release)
		t.Fatalf("/readyz body = %s, want status=not-ready", rzRec.Body.String())
	}

	// 2. A new TCP posting request for h.trade fails to connect / is rejected (never 2xx).
	// Wait briefly if needed for srv.Shutdown to close the listener.
	tcpRes := postAccept(h.addr, h.netID, h.trade.ID, h.bobToken, "arc016-new-tcp-posting")
	if tcpRes.err == nil && tcpRes.status >= 200 && tcpRes.status < 300 {
		close(release)
		t.Fatalf("new TCP posting during shutdown unexpectedly succeeded: HTTP %d body=%s", tcpRes.status, tcpRes.body)
	}

	// 3. A raced posting hitting srv.Handler directly during shutdown gets 503 Connection: close.
	racedRec := httptest.NewRecorder()
	racedReq := httptest.NewRequest(http.MethodPost, "/api/v1/transactions/"+h.trade.ID+"/accept", http.NoBody)
	racedReq.Header.Set("Authorization", "Bearer "+h.bobToken)
	racedReq.Header.Set("X-Network", h.netID)
	racedReq.Header.Set("Idempotency-Key", "arc016-raced-posting")
	h.srv.Handler.ServeHTTP(racedRec, racedReq)
	if racedRec.Code != http.StatusServiceUnavailable {
		close(release)
		t.Fatalf("raced posting during shutdown status = %d, want 503", racedRec.Code)
	}
	if racedRec.Header().Get("Connection") != "close" {
		close(release)
		t.Fatalf("raced posting Connection header = %q, want close", racedRec.Header().Get("Connection"))
	}

	// Release the blocker so shutdown completes cleanly.
	close(release)
	select {
	case res := <-blockerCh:
		if res.err != nil || res.status != http.StatusOK {
			t.Fatalf("blocker posting within grace failed: status=%d err=%v body=%s", res.status, res.err, res.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocker posting did not finish")
	}
	select {
	case err := <-serveErr:
		if err != nil {
			t.Fatalf("serveHTTPWithGrace err = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not finish shutdown")
	}

	h.closeStore()
	state := inspectReopenedDB(t, h.dbPath, h.netID, h.trade.ID, h.aliceM.AccountID, h.bobM.AccountID, "arc016-new-tcp-posting", h.clock)
	if state.tx.Status != domain.TxProposed || state.entryCount != 0 {
		t.Fatalf("rejected posting altered h.trade: status=%s entries=%d", state.tx.Status, state.entryCount)
	}
	// Only blockerTrade (100) posted; h.trade (2500) did not.
	if state.aliceBalance != -100 || state.bobBalance != 100 {
		t.Fatalf("unexpected balances after rejected posting: alice=%d bob=%d, want -100/+100", state.aliceBalance, state.bobBalance)
	}
	if !state.verify.OK || len(state.verify.Findings) != 0 {
		t.Fatalf("VerifyLedger failed: %+v", state.verify)
	}
}

// TestARC016DefaultShutdownGraceIsTenSeconds verifies the 10-second default
// shutdown grace and that configured shutdown-grace overrides it.
func TestARC016DefaultShutdownGraceIsTenSeconds(t *testing.T) {
	if got := graceFor(nil); got != 10*time.Second {
		t.Fatalf("graceFor(nil) = %v, want 10s", got)
	}
	if got := graceFor(&Config{}); got != 10*time.Second {
		t.Fatalf("graceFor(empty) = %v, want 10s", got)
	}
	if got := graceFor(&Config{ShutdownGrace: -time.Second}); got != 10*time.Second {
		t.Fatalf("graceFor(negative) = %v, want 10s", got)
	}
	if got := graceFor(&Config{ShutdownGrace: 3 * time.Second}); got != 3*time.Second {
		t.Fatalf("graceFor(3s) = %v, want 3s", got)
	}
}
