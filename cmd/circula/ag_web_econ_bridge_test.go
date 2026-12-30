package main

import (
	"context"
	"errors"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/econapp"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/web"
)

type webEconTestClock struct{ t time.Time }

func (c *webEconTestClock) Now() time.Time { return c.t }

type bridgeTestFixture struct {
	dbPath  string
	st      *store.SQLite
	svc     *service.Service
	clk     *webEconTestClock
	net     *domain.Network
	admin   domain.Actor
	adminM  *domain.Member
	alice   domain.Actor
	aliceM  *domain.Member
	bob     domain.Actor
	bobM    *domain.Member
	testPW  string
	baseURL string
}

func seedWebEconBridgeFixture(t *testing.T, start time.Time) *bridgeTestFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "circula-web-econ.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	clk := &webEconTestClock{t: start}
	svc, err := service.New(st, service.Config{
		Clock: clk,
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		t.Fatalf("service.New: %v", err)
	}

	pw := "correct horse battery staple"
	reg := func(login string) domain.Actor {
		p, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: login, Password: pw})
		if err != nil {
			t.Fatalf("RegisterPerson %s: %v", login, err)
		}
		return domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	}

	admin := reg("admin@example.org")
	alice := reg("alice@example.org")
	bob := reg("bob@example.org")

	net, adminM, err := svc.CreateNetwork(ctx, admin, service.CreateNetworkInput{
		Name:               "Bridge Town",
		Slug:               "bridge-town",
		CreatorDisplayName: "Admin Founder",
	})
	if err != nil {
		t.Fatalf("CreateNetwork: %v", err)
	}
	pol := net.Policy
	pol.DefaultCreditLimit = 50000 // 500.00
	pol.MaxTxAmount = 1_000_000
	if _, err := svc.UpdatePolicy(ctx, admin, net.ID, service.PolicyChange{
		Policy:         pol,
		Reason:         "configure test credit limits",
		IdempotencyKey: "bridge-pol-1",
	}); err != nil {
		t.Fatalf("UpdatePolicy: %v", err)
	}
	if _, err := svc.ActivateNetwork(ctx, admin, net.ID); err != nil {
		t.Fatalf("ActivateNetwork: %v", err)
	}

	inviteJoin := func(act domain.Actor, name string) *domain.Member {
		tok, _, err := svc.CreateInvitation(ctx, admin, net.ID, service.InviteInput{TTL: 7 * 24 * time.Hour})
		if err != nil {
			t.Fatalf("CreateInvitation %s: %v", name, err)
		}
		m, err := svc.RedeemInvitation(ctx, act, tok, name)
		if err != nil {
			t.Fatalf("RedeemInvitation %s: %v", name, err)
		}
		return m
	}
	aliceM := inviteJoin(alice, "Alice Maker")
	bobM := inviteJoin(bob, "Bob Builder")

	// Bob pays Alice 100.00 -> Bob = -10000 (in debt), Alice = +10000 (in credit).
	clk.t = clk.t.Add(time.Hour)
	tx, err := svc.ProposeTransaction(ctx, bob, net.ID, service.ProposeInput{
		CounterpartyID: aliceM.ID,
		Direction:      service.ProposerPays,
		Amount:         10000,
		Note:           "Workshop supplies",
		IdempotencyKey: "bridge-tx-1",
	})
	if err != nil {
		t.Fatalf("ProposeTransaction: %v", err)
	}
	if _, err := svc.AcceptTransaction(ctx, alice, net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: "bridge-acc-1"}); err != nil {
		t.Fatalf("AcceptTransaction: %v", err)
	}

	return &bridgeTestFixture{
		dbPath: dbPath,
		st:     st,
		svc:    svc,
		clk:    clk,
		net:    net,
		admin:  admin,
		adminM: adminM,
		alice:  alice,
		aliceM: aliceM,
		bob:    bob,
		bobM:   bobM,
		testPW: pw,
	}
}

type testHTTPBrowser struct {
	t   *testing.T
	url string
	c   *http.Client
}

var (
	bridgeCSRFRe = regexp.MustCompile(`name="csrf" value="([^"]+)"`)
	bridgeIdemRe = regexp.MustCompile(`name="idem" value="([^"]+)"`)
)

func newTestHTTPBrowser(t *testing.T, baseURL string) *testHTTPBrowser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &testHTTPBrowser{t: t, url: baseURL, c: &http.Client{Jar: jar}}
}

func (b *testHTTPBrowser) get(path string) (int, string, string) {
	b.t.Helper()
	resp, err := b.c.Get(b.url + path)
	if err != nil {
		b.t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw), resp.Request.URL.Path
}

func (b *testHTTPBrowser) post(path, fromBody string, vals url.Values) (int, string, string) {
	b.t.Helper()
	if vals == nil {
		vals = url.Values{}
	}
	if vals.Get("csrf") == "" {
		if m := bridgeCSRFRe.FindStringSubmatch(fromBody); m != nil {
			vals.Set("csrf", m[1])
		}
	}
	if vals.Get("idem") == "" {
		if m := bridgeIdemRe.FindStringSubmatch(fromBody); m != nil {
			vals.Set("idem", m[1])
		}
	}
	req, err := http.NewRequest(http.MethodPost, b.url+path, strings.NewReader(vals.Encode()))
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := b.c.Do(req)
	if err != nil {
		b.t.Fatalf("POST %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw), resp.Request.URL.Path
}

func (b *testHTTPBrowser) login(login, pw string) {
	b.t.Helper()
	_, formBody, _ := b.get("/login")
	st, body, _ := b.post("/login", formBody, url.Values{"login": {login}, "password": {pw}})
	if st != http.StatusOK || strings.Contains(body, `id="error-summary"`) {
		b.t.Fatalf("login %s failed: status=%d", login, st)
	}
}

func TestAGWebEconBridgeEmptyPathFailsClosed(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	b := newEconWebBridge("")

	if _, err := b.GetConfig(ctx, "net"); !errors.Is(err, econapp.ErrInvalidConfig) {
		t.Fatalf("GetConfig empty path err = %v, want ErrInvalidConfig", err)
	}
	if _, err := b.SetConfig(ctx, econapp.SetEconPolicyConfigInput{}, now); !errors.Is(err, econapp.ErrInvalidConfig) {
		t.Fatalf("SetConfig empty path err = %v, want ErrInvalidConfig", err)
	}
	if _, err := b.Evaluate(ctx, "net", now); !errors.Is(err, econapp.ErrInvalidConfig) {
		t.Fatalf("Evaluate empty path err = %v, want ErrInvalidConfig", err)
	}
	if _, err := b.Reconcile(ctx, "net", now); !errors.Is(err, econapp.ErrInvalidConfig) {
		t.Fatalf("Reconcile empty path err = %v, want ErrInvalidConfig", err)
	}
	if _, err := b.PostSponsorship(ctx, econapp.SponsorshipDonationInput{}, now); !errors.Is(err, econapp.ErrInvalidConfig) {
		t.Fatalf("PostSponsorship empty path err = %v, want ErrInvalidConfig", err)
	}
	if _, err := b.PostPromoGrant(ctx, econapp.PromoGrantInput{}, now); !errors.Is(err, econapp.ErrInvalidConfig) {
		t.Fatalf("PostPromoGrant empty path err = %v, want ErrInvalidConfig", err)
	}
}

func TestAGWebEconBridgeServeCompositionWiring(t *testing.T) {
	// Seed before 2026-12 so serve.go's newHandlers (wallClock) always sees an active policy.
	fix := seedWebEconBridgeFixture(t, time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC))
	cfg := testConfigFor(fix.dbPath)
	cfg.CookieSecure = false
	cfg.PublicBaseURL = ""
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	_, webH, err := newHandlers(fix.svc, cfg, logger)
	if err != nil {
		t.Fatalf("newHandlers: %v", err)
	}
	srv := httptest.NewServer(webH)
	t.Cleanup(srv.Close)

	base := "/n/" + fix.net.Slug
	adm := newTestHTTPBrowser(t, srv.URL)
	adm.login("admin@example.org", fix.testPW)

	st, body, _ := adm.get(base + "/admin/economics")
	if st != http.StatusOK {
		t.Fatalf("GET /admin/economics via newHandlers status = %d", st)
	}
	if strings.Contains(body, "Economic engine not attached") {
		t.Fatal("newHandlers failed to attach EconWebBridge via extraWebOptionWirers")
	}
	if !strings.Contains(body, "Verified (zero-sum)") {
		t.Fatalf("admin economics missing reconciliation status:\n%s", body)
	}

	// Enable sponsorship via HTTP form through real serve composition root.
	st, body, finalPath := adm.post(base+"/admin/economics/policy", body, url.Values{
		"sponsorship_enabled": {"1"},
		"reason":              {"enable sponsorship via serve composition root"},
	})
	if st != http.StatusOK || finalPath != base+"/admin/economics" {
		t.Fatalf("POST policy via newHandlers status=%d path=%s", st, finalPath)
	}
	if !strings.Contains(body, "Sponsorship Credit enabled") {
		t.Fatalf("policy confirmation missing:\n%s", body)
	}

	// Verify short-lived bridge handles never lock SQLite against normal service operations.
	alice := newTestHTTPBrowser(t, srv.URL)
	alice.login("alice@example.org", fix.testPW)
	st, sponForm, _ := alice.get(base + "/sponsorship")
	if st != http.StatusOK || !strings.Contains(sponForm, "Bob Builder") || !strings.Contains(sponForm, "100.00") {
		t.Fatalf("GET /sponsorship via newHandlers status=%d missing Bob debt", st)
	}
	st, sponDone, finalPath := alice.post(base+"/sponsorship", sponForm, url.Values{
		"recipient_member_id": {fix.bobM.ID},
		"amount":              {"25.00"},
		"reason":              {"Bridge live test"},
	})
	if st != http.StatusOK || finalPath != base+"/sponsorship" || !strings.Contains(sponDone, "25.00") {
		t.Fatalf("POST /sponsorship via newHandlers failed: status=%d path=%s", st, finalPath)
	}

	if rep, err := fix.svc.VerifyLedger(context.Background(), fix.admin, fix.net.ID); err != nil || !rep.OK {
		t.Fatalf("VerifyLedger after newHandlers sponsorship failed: err=%v rep=%+v", err, rep)
	}
}

func TestAGWebEconBridgeFullEndToEndProbationAndBudget(t *testing.T) {
	fix := seedWebEconBridgeFixture(t, time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	cfg := testConfigFor(fix.dbPath)
	cfg.CookieSecure = false

	webOpts := web.Options{
		CSRFKey: []byte("0123456789abcdef0123456789abcdef"),
		Clock:   fix.clk,
	}
	for _, wire := range extraWebOptionWirers {
		wire(cfg, fix.svc, &webOpts)
	}
	if webOpts.Econ == nil {
		t.Fatal("extraWebOptionWirers did not wire webOpts.Econ")
	}

	srv := httptest.NewServer(web.NewHandlerWith(fix.svc, webOpts))
	t.Cleanup(srv.Close)

	base := "/n/" + fix.net.Slug
	adm := newTestHTTPBrowser(t, srv.URL)
	adm.login("admin@example.org", fix.testPW)
	alice := newTestHTTPBrowser(t, srv.URL)
	alice.login("alice@example.org", fix.testPW)

	// 1. Default-off refusal on POST /sponsorship.
	_, sponForm, _ := alice.get(base + "/sponsorship")
	if st, body, _ := alice.post(base+"/sponsorship", sponForm, url.Values{
		"recipient_member_id": {fix.bobM.ID},
		"amount":              {"20.00"},
	}); st != http.StatusConflict || !strings.Contains(body, "currently disabled") {
		t.Fatalf("default-off sponsorship got status=%d, want 409 disabled", st)
	}

	// 2. Admin enables sponsorship + 30-day probation (0.5x reference_trade) + 40.00 promo budget.
	_, admForm, _ := adm.get(base + "/admin/economics")
	fix.clk.t = fix.clk.t.Add(time.Hour)
	st, admAfter, path := adm.post(base+"/admin/economics/policy", admForm, url.Values{
		"sponsorship_enabled": {"1"},
		"probation_enabled":   {"1"},
		"reference_trade":     {"100.00"},
		"probation_days":      {"30"},
		"graduated_limit":     {"500.00"},
		"max_member_limit":    {"1000.00"},
		"promo_budget":        {"40.00"},
		"policy_version":      {"v1"},
		"reason":              {"Enable sponsorship, probation, and funded promo budget"},
	})
	if st != http.StatusOK || path != base+"/admin/economics" {
		t.Fatalf("enable policy failed: status=%d path=%s", st, path)
	}

	// 3. Debt-only ceiling refusal (120.00 > 100.00 debt) and valid debt reduction (40.00).
	_, sponForm2, _ := alice.get(base + "/sponsorship")
	if st, body, _ := alice.post(base+"/sponsorship", sponForm2, url.Values{
		"recipient_member_id": {fix.bobM.ID},
		"amount":              {"120.00"},
	}); st != http.StatusConflict || !strings.Contains(html.UnescapeString(body), "exceeds the recipient's current debt ceiling") {
		t.Fatalf("over-debt sponsorship got status=%d, want 409 debt ceiling refusal", st)
	}

	fix.clk.t = fix.clk.t.Add(time.Hour)
	if st, body, path := alice.post(base+"/sponsorship", sponForm2, url.Values{
		"recipient_member_id": {fix.bobM.ID},
		"amount":              {"40.00"},
		"reason":              {"Debt reduction"},
	}); st != http.StatusOK || path != base+"/sponsorship" || !strings.Contains(body, "40.00") {
		t.Fatalf("valid sponsorship failed: status=%d path=%s", st, path)
	}

	// 4. Promo grant refused during 30-day probation.
	if st, body, _ := adm.post(base+"/admin/economics/promo-grant", admAfter, url.Values{
		"member_id":      {fix.bobM.ID},
		"amount":         {"15.00"},
		"budget_ceiling": {"40.00"},
		"reason":         {"Probationary grant attempt"},
	}); st != http.StatusConflict || !strings.Contains(body, "probation period") {
		t.Fatalf("probationary promo grant got status=%d, want 409 probation refusal", st)
	}

	// 5. Advance deterministic clock 31 days -> re-sign in (sessions expire across 31d) ->
	// budget conservation refusal (>40.00) -> valid grant (15.00).
	fix.clk.t = fix.clk.t.Add(31 * 24 * time.Hour)
	adm.login("admin@example.org", fix.testPW)
	_, admGrad, _ := adm.get(base + "/admin/economics")
	if st, _, _ := adm.post(base+"/admin/economics/promo-grant", admGrad, url.Values{
		"member_id":      {fix.bobM.ID},
		"amount":         {"45.00"},
		"budget_ceiling": {"45.00"},
		"reason":         {"Over budget attempt"},
	}); st != http.StatusConflict {
		t.Fatalf("over-budget promo grant got status=%d, want 409", st)
	}

	if st, body, path := adm.post(base+"/admin/economics/promo-grant", admGrad, url.Values{
		"member_id":      {fix.bobM.ID},
		"amount":         {"15.00"},
		"budget_ceiling": {"40.00"},
		"reason":         {"Graduated promo grant"},
	}); st != http.StatusOK || path != base+"/admin/economics" || !strings.Contains(body, "25.00") {
		t.Fatalf("graduated promo grant failed: status=%d path=%s", st, path)
	}

	// 6. Verify bridge Reconcile, member GET /economics, and service VerifyLedger all pass.
	rec, err := webOpts.Econ.Reconcile(context.Background(), fix.net.ID, fix.clk.Now().UTC())
	if err != nil {
		t.Fatalf("bridge.Reconcile: %v", err)
	}
	if !rec.OK || !rec.ZeroSumOK || rec.SponsorshipTotalMinor != 4000 || rec.PromoGrantSpentMinor != 1500 || rec.PromoBudgetRemainMinor != 2500 {
		t.Fatalf("unexpected reconciliation report: %+v", rec)
	}
	alice.login("alice@example.org", fix.testPW)
	if st, body, _ := alice.get(base + "/economics"); st != http.StatusOK || !strings.Contains(body, "Graduated") {
		t.Fatalf("GET /economics after graduation failed: status=%d", st)
	}
	if rep, err := fix.svc.VerifyLedger(context.Background(), fix.admin, fix.net.ID); err != nil || !rep.OK {
		t.Fatalf("VerifyLedger failed: err=%v rep=%+v", err, rep)
	}
}
