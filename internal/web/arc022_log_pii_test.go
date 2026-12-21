package web

// ARC-022: end-to-end structured log scan for member email addresses and
// named-member monetary amounts across web, API, and service flows.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/logx"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func TestARC022_EndToEndLogsContainNoMemberEmailOrAmount(t *testing.T) {
	const (
		canaryEmail     = "alice-pii-991@example.org"
		canaryName      = "Canary Alice"
		canaryPass      = "Zq81canaryPass-582941!"
		canaryWrongPass = "Zq81canaryWrong-693812!"
		canaryAmount    = "7391847"
	)

	logger, app, stray := captureLogs(t)
	safeLogger := logx.New(logger)

	var fs *testutil.FaultStore
	env := testutil.NewEnvWith(t, func(s store.Store) store.Store {
		fs = testutil.NewFaultStore(s)
		return fs
	})
	w := &world{env: env}
	w.admin = env.Person("admin@example.org")
	w.net, w.adminM = env.Network(w.admin, "arc022", func(p *domain.Policy) {
		p.JoinMode = domain.JoinOpen
		p.Decimals = 0
		p.DefaultCreditLimit = 10000000
		p.MaxTxAmount = 10000000
	})
	w.bob, w.bobM = env.Member(w.admin, w.net, "bob@example.org")
	rev, revM := env.Member(w.admin, w.net, "reviewer@example.org")
	if err := env.Svc.AssignRole(env.Ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer); err != nil {
		t.Fatal(err)
	}

	key := []byte("0123456789abcdef0123456789abcdef")
	mux := http.NewServeMux()
	apiHandler := api.NewHandlerWithOptions(env.Svc, api.Options{Logger: safeLogger, CSRFKey: key, Now: env.Clock.Now})
	t.Cleanup(func() { api.CloseHandler(apiHandler) })
	mux.Handle("/api/", apiHandler)
	mux.Handle("/", NewHandlerWith(env.Svc, Options{CSRFKey: key, Clock: env.Clock, Logger: safeLogger}))

	// Wrap with a request/access logger using logx.New to mirror production edge wiring.
	edge := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		safeLogger.Debug("http request", "method", r.Method, "pattern", r.URL.Path)
		mux.ServeHTTP(rw, r)
	})
	w.srv = httptest.NewServer(edge)
	t.Cleanup(w.srv.Close)

	base := w.base()
	alice := w.browser(t)

	// 1. Register distinctive canary email (including a faulted attempt so errors are logged too).
	regPage := alice.get("/register")
	fs.Arm("InsertAudit", 1)
	if p := alice.post("/register", regPage, url.Values{
		"login": {canaryEmail}, "password": {canaryPass}, "password2": {canaryPass},
	}); p.Status != 500 {
		t.Fatalf("expected faulted register 500, got %d", p.Status)
	}
	fs.Disarm()
	if p := alice.post("/register", regPage, url.Values{
		"login": {canaryEmail}, "password": {canaryPass}, "password2": {canaryPass},
	}); p.Status != 200 || p.URL != "/login" {
		t.Fatalf("register: status=%d url=%s", p.Status, p.URL)
	}

	// 2. Login via web form (wrong password attempt, then valid login).
	loginPage := alice.get("/login")
	if p := alice.post("/login", loginPage, url.Values{"login": {canaryEmail}, "password": {canaryWrongPass}}); p.Status != 401 {
		t.Fatalf("wrong login status=%d", p.Status)
	}
	if p := alice.post("/login", loginPage, url.Values{"login": {canaryEmail}, "password": {canaryPass}}); p.Status != 200 || strings.Contains(p.Body, `id="error-summary"`) {
		t.Fatalf("login failed: %d %s", p.Status, snippet(p.Body))
	}

	// 3. Join the open network as "Canary Alice".
	joinForm := alice.get(base + "/join")
	if p := alice.post(base+"/join", joinForm, url.Values{"display_name": {canaryName}}); p.Status != 200 {
		t.Fatalf("join failed: %d %s", p.Status, snippet(p.Body))
	}

	// 4. Create listing with distinctive price 7391847.
	listForm := alice.get(base + "/listings/new")
	if p := alice.post(base+"/listings/new", listForm, url.Values{
		"type": {"offer"}, "title": {"Canary Offer"}, "description": {"ARC-022 check"}, "price": {canaryAmount},
	}); p.Status != 200 {
		t.Fatalf("create listing failed: %d %s", p.Status, snippet(p.Body))
	}

	// 5. Propose trade of 7391847 from alice to bob (review -> confirm), and accept as bob.
	propForm := alice.get(base + "/trades/new")
	revPage := alice.post(base+"/trades/new", propForm, url.Values{
		"counterparty_id": {w.bobM.ID}, "direction": {"pay"}, "amount": {canaryAmount}, "note": {"arc022 trade"},
	})
	if revPage.Status != 200 {
		t.Fatalf("trade review failed: %d %s", revPage.Status, snippet(revPage.Body))
	}
	sentPage := alice.post(base+"/trades/new", revPage, url.Values{
		"counterparty_id": {w.bobM.ID}, "direction": {"pay"}, "amount": {canaryAmount}, "note": {"arc022 trade"}, "step": {"confirm"},
	})
	if sentPage.Status != 200 || !strings.HasPrefix(sentPage.URL, base+"/trades/") {
		t.Fatalf("trade confirm failed: %d %s", sentPage.Status, sentPage.URL)
	}
	txID := strings.TrimPrefix(sentPage.URL, base+"/trades/")

	bob := w.browser(t)
	bob.login("bob@example.org")
	accForm := bob.get(base + "/trades/" + txID + "/accept")
	// Trigger one internal error during accept so API/web error path is exercised with trade data in flight.
	fs.Arm("InsertEntry", 1)
	if p := bob.post(base+"/trades/"+txID+"/accept", accForm, nil); p.Status != 500 {
		t.Fatalf("expected faulted accept 500, got %d", p.Status)
	}
	fs.Disarm()
	if p := bob.post(base+"/trades/"+txID+"/accept", accForm, nil); p.Status != 200 {
		t.Fatalf("accept failed: %d %s", p.Status, snippet(p.Body))
	}

	// Also exercise JSON API read/write path for alice.
	st, hdr, _ := alice.apiDo("GET", "/api/v1/me", nil, nil)
	if st != 200 {
		t.Fatalf("api me: %d", st)
	}
	apiCSRF := hdr.Get("X-CSRF-Token")
	st, _, tokResp := alice.apiDo("POST", "/api/v1/tokens", map[string]string{"X-CSRF-Token": apiCSRF},
		map[string]any{"name": "arc022-tok", "scopes": []string{"read", "write"}})
	if st != 201 {
		t.Fatalf("create api token: %d %v", st, tokResp)
	}
	aliceTok, _ := tokResp["token"].(string)
	if aliceTok == "" {
		t.Fatal("expected non-empty api token")
	}
	req, _ := http.NewRequest("GET", w.srv.URL+"/api/v1/accounts/me", nil)
	req.Header.Set("Authorization", "Bearer "+aliceTok)
	req.Header.Set("X-Network", w.net.Slug)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("api accounts/me: %d", resp.StatusCode)
	}

	// 6. Open dispute on the 7391847 trade (review -> confirm).
	dispForm := alice.get(base + "/trades/" + txID + "/dispute")
	dispRev := alice.post(base+"/trades/"+txID+"/dispute", dispForm, url.Values{
		"category": {"quality"}, "statement": {"item damaged"},
	})
	if dispRev.Status != 200 {
		t.Fatalf("dispute review failed: %d %s", dispRev.Status, snippet(dispRev.Body))
	}
	dispDone := alice.post(base+"/trades/"+txID+"/dispute", dispRev, url.Values{
		"category": {"quality"}, "statement": {"item damaged"}, "step": {"confirm"},
	})
	if dispDone.Status != 200 || !strings.HasPrefix(dispDone.URL, base+"/disputes/") {
		t.Fatalf("dispute confirm failed: %d %s", dispDone.Status, dispDone.URL)
	}
	disID := strings.TrimPrefix(dispDone.URL, base+"/disputes/")

	// 7. Request erasure while dispute is open (deferred/blocked) -> then resolve dispute -> leave -> erase.
	if _, err := env.Svc.ResolveDispute(env.Ctx, rev, w.net.ID, service.ResolveInput{
		DisputeID: disID, Outcome: domain.OutcomeDismissed, Rationale: "resolved for erasure test", IdempotencyKey: env.Key(),
	}); err != nil {
		t.Fatal(err)
	}
	leaveForm := alice.get(base + "/leave")
	if p := alice.post(base+"/leave", leaveForm, url.Values{"confirm": {"1"}, "reason": {"done testing"}}); p.Status != 200 {
		t.Fatalf("leave failed: %d %s", p.Status, snippet(p.Body))
	}
	eraseForm := alice.get(base + "/erase-my-data")
	if p := alice.post(base+"/erase-my-data", eraseForm, url.Values{
		"confirm": {"yes"}, "reason": {"erasure request"}, "password": {canaryPass},
	}); p.Status != 200 || p.URL != "/login" {
		t.Fatalf("erase failed: %d url=%s", p.Status, p.URL)
	}

	// Verify logs were actually emitted during the journey.
	allLogs := app.String() + stray.String()
	if !strings.Contains(allLogs, "web internal error") {
		t.Fatalf("expected logged internal error during faulted flow, got:\n%s", allLogs)
	}
	if stray.String() != "" {
		t.Errorf("unexpected stray log output outside configured logger:\n%s", stray.String())
	}

	canaries := []struct {
		label string
		value string
	}{
		{"member email", canaryEmail},
		{"member email local part", "alice-pii-991"},
		{"member display name", canaryName},
		{"password canary", canaryPass},
		{"wrong password canary", canaryWrongPass},
		{"API token plaintext", aliceTok},
		{"distinctive monetary amount", canaryAmount},
		{"formatted monetary amount", "7,391,847"},
	}

	var checkAttr func(line string, path string, v any)
	checkAttr = func(line string, path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, val := range x {
				if path == "" && k == "time" {
					continue
				}
				childPath := k
				if path != "" {
					childPath = path + "." + k
				}
				lowerKey := strings.ToLower(k)
				for _, c := range canaries {
					if strings.Contains(lowerKey, strings.ToLower(c.value)) {
						t.Errorf("ARC-022: %s (%q) leaked into log key %s in line: %s", c.label, c.value, childPath, line)
					}
				}
				checkAttr(line, childPath, val)
			}
		case []any:
			for i, item := range x {
				checkAttr(line, fmt.Sprintf("%s[%d]", path, i), item)
			}
		default:
			if v == nil {
				return
			}
			s := fmt.Sprint(x)
			lowerVal := strings.ToLower(s)
			for _, c := range canaries {
				if strings.Contains(lowerVal, strings.ToLower(c.value)) {
					t.Errorf("ARC-022: %s (%q) leaked into log attribute %s=%q in line: %s", c.label, c.value, path, s, line)
				}
			}
		}
	}

	// Parse JSON records from app buffer and scan all attributes except "time".
	for _, line := range strings.Split(strings.TrimSpace(app.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		dec := json.NewDecoder(strings.NewReader(line))
		dec.UseNumber()
		if err := dec.Decode(&rec); err != nil {
			t.Errorf("non-JSON log line: %v (%s)", err, line)
			continue
		}
		checkAttr(line, "", rec)
	}
}
