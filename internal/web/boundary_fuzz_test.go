package web

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// ARC-010 (TB1 into TB2, HTML adapter): form bodies are attacker input. On any
// of these POST routes, whatever the body bytes and content type, the handler
// answers without a 5xx (no panic, no internal error), and a refused request
// (4xx) leaves the ledger, the audit log and every other table exactly as it
// was (testutil.Snapshot). Bodies are url-encoded forms; a leading "!" sends
// the body without a CSRF token. Routes that end the signed-in session or
// the network (logout, leave, erase, close, password) are left out, so one
// signed-in administrator serves every iteration.

func FuzzWebFormBody(f *testing.F) {
	fx := testutil.NewFixture(f)
	srv := httptest.NewServer(NewHandlerWith(fx.Svc, Options{CSRFKey: []byte("0123456789abcdef0123456789abcdef"), Clock: fx.Clock}))
	f.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string) (int, string) {
		resp, err := cl.Get(srv.URL + path)
		if err != nil {
			f.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	_, page := get("/login")
	m := csrfRe.FindStringSubmatch(page)
	if m == nil {
		f.Fatal("no csrf token on the sign-in page")
	}
	resp, err := cl.PostForm(srv.URL+"/login", url.Values{"csrf": {m[1]}, "login": {"admin"}, "password": {"correct horse battery"}})
	if err != nil {
		f.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		f.Fatalf("sign-in refused: %d", resp.StatusCode)
	}
	st, page := get("/n/fuzz/listings/new")
	if m = csrfRe.FindStringSubmatch(page); st != 200 || m == nil {
		f.Fatalf("no signed-in form page: %d", st)
	}
	tok := m[1]

	lst, err := fx.Svc.CreateListing(fx.Ctx, fx.Admin, fx.Net.ID, service.ListingInput{Type: "offer", Title: "Bike repair", IdempotencyKey: fx.Key()})
	if err != nil {
		f.Fatal(err)
	}
	done, err := fx.Svc.ProposeTransaction(fx.Ctx, fx.Alice, fx.Net.ID, service.ProposeInput{CounterpartyID: fx.AdminM.ID,
		Direction: service.ProposerPays, Amount: 100, IdempotencyKey: fx.Key()})
	if err != nil {
		f.Fatal(err)
	}
	if _, err := fx.Svc.AcceptTransaction(fx.Ctx, fx.Admin, fx.Net.ID, service.TxRef{TxID: done.ID, IdempotencyKey: fx.Key()}); err != nil {
		f.Fatal(err)
	}

	other, err := fx.Svc.ProposeTransaction(fx.Ctx, fx.Alice, fx.Net.ID, service.ProposeInput{CounterpartyID: fx.BobM.ID,
		Direction: service.ProposerPays, Amount: 100, IdempotencyKey: fx.Key()})
	if err != nil {
		f.Fatal(err)
	}
	if _, err := fx.Svc.AcceptTransaction(fx.Ctx, fx.Bob, fx.Net.ID, service.TxRef{TxID: other.ID, IdempotencyKey: fx.Key()}); err != nil {
		f.Fatal(err)
	}

	type route struct{ path, seed string }
	routes := []route{
		{"/n/fuzz/listings/new", "type=offer&title=Eggs&description=fresh&price=1.00"},
		{"/n/fuzz/listings/" + lst.ID + "/edit", "title=Bike+repairs&description=now&price=2.00&status=active"},
		{"/n/fuzz/trades/new", "step=confirm&counterparty_id=" + fx.AliceM.ID + "&direction=pay&amount=1.00&note=eggs"},
		{"/n/fuzz/trades/" + done.ID + "/dispute", "step=confirm&category=quality&statement=broken"},
		{"/n/fuzz/admin/adjust", "step=confirm&member_id=" + fx.BobM.ID + "&direction=credit&amount=5.00&reason=gift"},
		{"/n/fuzz/admin/reverse", "step=confirm&tx=" + other.ID + "&reason=agreed+undo"},
		{"/n/fuzz/admin/policy", "reason=raise+limit&currency_name=Credits&join_mode=invite&departure_rule=retain&default_credit_limit=200.00&max_tx_amount=500.00&signup_grant=0.00&proposal_expiry_days=14&dispute_window_days=30&limit_warning_days=7&response_period_days=0&re_review_window_days=7&limit_warning_percent=80&inactivity_days=0"},
		{"/n/fuzz/admin/announcements", "title=Market+day&body=Saturday"},
		{"/n/fuzz/admin/invitations", "days=7"},
		{"/n/fuzz/report", "type=member&id=" + fx.BobM.ID + "&category=harassment&note=rude"},
		{"/account/time-zone", "time_zone=Europe%2FBerlin"},
		{"/n/fuzz/inbox/read", ""},
	}
	cts := []string{"application/x-www-form-urlencoded", "application/json", "multipart/form-data; boundary=x", ""}
	for i, rt := range routes {
		f.Add(uint8(i), uint8(0), rt.seed)
		f.Add(uint8(i), uint8(0), rt.seed+"&unknown=1&title=%00%ff")
		f.Add(uint8(i), uint8(1), rt.seed)
	}
	for i, b := range []string{"", "&", "=", "%", "%zz", "a=%ff%fe", "amount=-1", "amount=1e3", "amount=99999999999999999999", "amount=",
		"amount=1&amount=2", "reason=" + strings.Repeat("x", 5000), "!" + routes[0].seed, "title=%E2%80%AEx", "title=a%00b", "{", "idem=" + strings.Repeat("i", 100)} {
		f.Add(uint8(i%len(routes)), uint8(i%4), b)
		f.Add(uint8((i+5)%len(routes)), uint8(0), b)
	}

	db := fx.Store.DB()
	f.Fuzz(func(t *testing.T, route, ct uint8, body string) {
		rt := routes[int(route)%len(routes)]
		var payload string
		if strings.HasPrefix(body, "!") {
			payload = body[1:]
		} else {
			payload = "csrf=" + url.QueryEscape(tok) + "&" + body
		}
		req, err := http.NewRequest("POST", srv.URL+rt.path, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		if c := cts[int(ct)%len(cts)]; c != "" {
			req.Header.Set("Content-Type", c)
		}
		before := testutil.Snapshot(t, db)
		resp, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		rb, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		after := testutil.Snapshot(t, db)
		if resp.StatusCode >= 500 {
			t.Fatalf("POST %s with %q: %d %s", rt.path, payload, resp.StatusCode, rb)
		}
		if ch := before.Changed(after); len(ch) > 0 && resp.StatusCode >= 400 {
			t.Fatalf("POST %s refused %q with %d but changed %v", rt.path, payload, resp.StatusCode, ch)
		}
	})
}
