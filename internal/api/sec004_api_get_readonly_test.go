package api

// SEC-004: no API GET request changes state.
//
// Two layers hold the rule, matching internal/web/sec004_get_readonly_test.go:
//
//  1. Inventory (TestSEC004_APIGETRouteInventory). Every handler registered in
//     internal/api that can answer a GET (GET, HEAD, or method-less pattern)
//     is extracted from the Go AST via scanRoutes and must appear in
//     sec004APIReviewed. Adding a new GET route without reviewing and adding it
//     here fails the test, and stale entries fail too.
//
//  2. Behaviour (TestSEC004_APIGETRoutesChangeNoState). Every reviewed route is
//     requested with real fixture IDs as an administrator, as ordinary members
//     (alice and bob), as a dispute reviewer, as a person with no network, and
//     as an anonymous visitor (using both bearer tokens and session cookies for
//     cookieOnly GET routes). The clock advances between requests so lazy
//     expiry or time-driven writes on read would appear. A full-database
//     fingerprint (every table and column except the explicit ephemeral
//     bookkeeping allowlist) plus SQLite PRAGMA data_version verify zero
//     business state mutations.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

type sec004APIRoute struct {
	Why    string   // route purpose: detail, list, projection, stream, fallback
	ID     string   // fixture kind behind {id}: member, listing, tx, dispute, adj, check, export, token
	Query  []string // additional query strings tested beyond the bare path
	Status int      // expected status when non-zero; 0 means any status < 400
	Cookie bool     // true for cookieOnly GET routes (tested with session cookie)
}

var sec004APIReviewed = map[string]sec004APIRoute{
	"* /":                                       {Why: "fallback: 404/405 problem+json for unmatched routes (method-less, answers GET)", Status: http.StatusNotFound},
	"GET /api/v1/accounts/me":                   {Why: "detail: caller's balance view (current or ?at= historical)", Query: []string{"at=2026-03-01T12:00:00Z"}},
	"GET /api/v1/accounts/me/entries":           {Why: "list: caller's ledger entries", Query: []string{"limit=10"}},
	"GET /api/v1/activity-signals":              {Why: "list: activity signals for reviewers and administrators", Query: []string{"status=open"}},
	"GET /api/v1/admin-recovery/events":         {Why: "list: administrator recovery audit events"},
	"GET /api/v1/admin-recovery/requests":       {Why: "list: administrator recovery requests"},
	"GET /api/v1/admin/accounts/{id}":           {Why: "detail: member balance view and limit ETag for admin (audited read DAT-034)", ID: "member"},
	"GET /api/v1/admin/adjustments":             {Why: "list: pending dual-control adjustments", Query: []string{"status=open"}},
	"GET /api/v1/admin/adjustments/{id}":        {Why: "detail: pending dual-control adjustment", ID: "adj"},
	"GET /api/v1/admin/announcements":           {Why: "list: network announcements including expired"},
	"GET /api/v1/admin/audit-events":            {Why: "list: network audit log for admin (audited read DAT-034)", Query: []string{"limit=10"}},
	"GET /api/v1/admin/consistency-checks/{id}": {Why: "detail: recorded consistency check result", ID: "check"},
	"GET /api/v1/admin/members":                 {Why: "list: network members for admin", Query: []string{"status=active", "inactive=true"}},
	"GET /api/v1/admin/network/closure":         {Why: "detail: network closure status"},
	"GET /api/v1/admin/policy":                  {Why: "detail: current policy and pending scheduled change"},
	"GET /api/v1/admin/reports":                 {Why: "list: member/listing/transaction reports queue", Query: []string{"status=open"}},
	"GET /api/v1/audit-events":                  {Why: "list: role-scoped audit log (audited read for admin only, read-only for members/reviewers)", Query: []string{"limit=10"}},
	"GET /api/v1/challenges":                    {Why: "list: governance challenges"},
	"GET /api/v1/disputes":                      {Why: "list: disputes visible to caller", Query: []string{"status=open"}},
	"GET /api/v1/disputes/{id}":                 {Why: "detail: dispute view", ID: "dispute"},
	"GET /api/v1/disputes/{id}/reports":         {Why: "list: independent reviewer report projection", ID: "dispute"},
	"GET /api/v1/exports/{id}":                  {Why: "detail: export job metadata", ID: "export"},
	"GET /api/v1/exports/{id}/artefact":         {Why: "stream: export zip artefact download", ID: "export"},
	"GET /api/v1/listings":                      {Why: "list: active listings", Query: []string{"kind=offer"}},
	"GET /api/v1/listings/{id}":                 {Why: "detail: single listing", ID: "listing"},
	"GET /api/v1/me":                            {Why: "detail: caller person id, memberships, and time zone"},
	"GET /api/v1/me/sessions":                   {Why: "list: caller's own active sessions (cookieOnly)", Cookie: true, Query: []string{"limit=10"}},
	"GET /api/v1/members":                       {Why: "list: active member directory"},
	"GET /api/v1/members/{id}":                  {Why: "detail: member profile and ETag", ID: "member"},
	"GET /api/v1/network":                       {Why: "detail: network metadata, policy, and freeze state"},
	"GET /api/v1/network/announcements":         {Why: "list: current network announcements"},
	"GET /api/v1/network/policy-log":            {Why: "list: member-visible rules change log"},
	"GET /api/v1/network/terms":                 {Why: "detail: current terms and acceptance state"},
	"GET /api/v1/notifications":                 {Why: "list: caller's notifications", Query: []string{"unread=true"}},
	"GET /api/v1/notifications/unread-count":    {Why: "detail: caller's unread notification count"},
	"GET /api/v1/tokens":                        {Why: "list: caller's API tokens"},
	"GET /api/v1/transactions":                  {Why: "list: caller's transactions", Query: []string{"status=completed"}},
	"GET /api/v1/transactions/{id}":             {Why: "detail: single transaction", ID: "tx"},
	"GET /api/v1/transactions/{id}/events":      {Why: "list: transaction status events", ID: "tx"},
}

// sec004APIEphemeral lists columns excluded from the DB fingerprint because
// authentication middleware legitimately updates last-used bookkeeping on read
// when > 1 minute has elapsed.
var sec004APIEphemeral = map[string]string{
	"sessions.last_seen_at":   "SEC-003 idle timeout: Authenticate refreshes it when > 1 minute old",
	"api_tokens.last_used_at": "AuthenticateToken refreshes it when > 1 minute old",
}

// sec004APIAuditedReads lists the only API GET routes permitted to emit an audit
// event, and only when called by an administrator (DAT-034, FR-084).
var sec004APIAuditedReads = map[string]string{
	"GET /api/v1/admin/audit-events":  `"action"=string:audit.read `,
	"GET /api/v1/audit-events":        `"action"=string:audit.read `,
	"GET /api/v1/admin/accounts/{id}": `"action"=string:account.viewed `,
}

var sec004APIMustHold = []string{
	"entries", "transactions", "members", "audit_events", "notifications",
	"sessions", "api_tokens", "listings", "disputes", "reports",
	"pending_adjustments", "announcements", "network_terms", "challenges",
}

func sec004APIOnlyAuditedEvent(before, after sec004APISnap, pattern, wantActionNeedle string) bool {
	allowSubjects := pattern == "GET /api/v1/admin/accounts/{id}"
	for _, table := range sec004SortedKeys(before) {
		if table == "audit_events" || table == "audit_heads" || (allowSubjects && table == "audit_subjects") {
			continue
		}
		if strings.Join(before[table], "\n") != strings.Join(after[table], "\n") {
			return false
		}
	}
	gone, added := sec004MultisetDiff(before["audit_events"], after["audit_events"])
	if len(gone) != 0 || len(added) != 1 || !strings.Contains(added[0], wantActionNeedle) {
		return false
	}
	if allowSubjects {
		sg, sa := sec004MultisetDiff(before["audit_subjects"], after["audit_subjects"])
		return len(sg) == 0 && len(sa) == 1
	}
	return true
}

func sec004SortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sec004APIGetRoutes(t *testing.T) map[string]string {
	t.Helper()
	scanned := scanRoutes(t, "api", ".")
	found := map[string]string{}
	for _, sr := range scanned {
		if sr.method == "GET" || sr.method == "HEAD" || sr.method == "*" {
			key := sr.method + " " + sr.path
			found[key] = sr.pos
		}
	}
	return found
}

func TestSEC004_APIGETRouteInventory(t *testing.T) {
	found := sec004APIGetRoutes(t)
	if len(found) < 35 {
		t.Fatalf("inventory found only %d API GET routes; AST scan may be incomplete", len(found))
	}
	for _, key := range sec004SortedKeys(found) {
		if _, ok := sec004APIReviewed[key]; !ok {
			t.Errorf("%s: API GET route %q is not in sec004APIReviewed; verify read-only behavior and add it", found[key], key)
		}
	}
	for key, r := range sec004APIReviewed {
		if _, ok := found[key]; !ok {
			t.Errorf("sec004APIReviewed lists %q but no such route is registered; remove it", key)
		}
		if strings.TrimSpace(r.Why) == "" {
			t.Errorf("sec004APIReviewed %q has empty Why", key)
		}
	}
}

type sec004APISnap map[string][]string

func (s sec004APISnap) sum(table string) string {
	h := sha256.New()
	for _, row := range s[table] {
		_, _ = h.Write([]byte(row))
		_, _ = h.Write([]byte{'\n'})
	}
	return fmt.Sprintf("rows=%d sha256=%s", len(s[table]), hex.EncodeToString(h.Sum(nil))[:12])
}

func sec004APISnapshot(t *testing.T, db *sql.DB) sec004APISnap {
	t.Helper()
	ctx := context.Background()
	tr, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for tr.Next() {
		var n string
		if err := tr.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	if err := tr.Err(); err != nil {
		t.Fatal(err)
	}
	_ = tr.Close()

	snap := sec004APISnap{}
	for _, table := range tables {
		cr, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, table)
		if err != nil {
			t.Fatal(err)
		}
		var cols []string
		for cr.Next() {
			var c string
			if err := cr.Scan(&c); err != nil {
				t.Fatal(err)
			}
			if _, skip := sec004APIEphemeral[table+"."+c]; !skip {
				cols = append(cols, `"`+c+`"`)
			}
		}
		_ = cr.Close()
		if len(cols) == 0 {
			continue
		}
		rr, err := db.QueryContext(ctx, `SELECT `+strings.Join(cols, ",")+` FROM "`+table+`"`)
		if err != nil {
			t.Fatal(err)
		}
		lines := []string{}
		for rr.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rr.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			parts := make([]string, len(cols))
			for i, v := range vals {
				switch x := v.(type) {
				case nil:
					parts[i] = cols[i] + "=NULL"
				case []byte:
					parts[i] = fmt.Sprintf("%s=x'%x'", cols[i], x)
				default:
					parts[i] = fmt.Sprintf("%s=%T:%v", cols[i], x, x)
				}
			}
			lines = append(lines, strings.Join(parts, " "))
		}
		if err := rr.Err(); err != nil {
			t.Fatal(err)
		}
		_ = rr.Close()
		sort.Strings(lines)
		snap[table] = lines
	}
	return snap
}

func (s sec004APISnap) diff(after sec004APISnap) []string {
	var out []string
	for _, table := range sec004SortedKeys(s) {
		if strings.Join(s[table], "\n") == strings.Join(after[table], "\n") {
			continue
		}
		out = append(out, fmt.Sprintf("table %s changed: before %s, after %s", table, s.sum(table), after.sum(table)))
		gone, added := sec004MultisetDiff(s[table], after[table])
		for _, r := range gone {
			if len(r) > 300 {
				r = r[:300] + "..."
			}
			out = append(out, "    - "+r)
		}
		for _, r := range added {
			if len(r) > 300 {
				r = r[:300] + "..."
			}
			out = append(out, "    + "+r)
		}
	}
	return out
}

func sec004MultisetDiff(before, after []string) (gone, added []string) {
	count := map[string]int{}
	for _, r := range before {
		count[r]++
	}
	for _, r := range after {
		if count[r] > 0 {
			count[r]--
		} else {
			added = append(added, r)
		}
	}
	for _, r := range before {
		if count[r] > 0 {
			count[r]--
			gone = append(gone, r)
		}
	}
	return gone, added
}

func sec004DataVersion(t *testing.T, obsDB *sql.DB) int64 {
	t.Helper()
	var v int64
	if err := obsDB.QueryRow(`PRAGMA data_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func sec004OpenObserverDB(t *testing.T, db *sql.DB) *sql.DB {
	t.Helper()
	rows, err := db.Query(`PRAGMA database_list`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var file string
	for rows.Next() {
		var seq int
		var name, f string
		if err := rows.Scan(&seq, &name, &f); err != nil {
			t.Fatal(err)
		}
		if name == "main" {
			file = f
		}
	}
	if file == "" {
		t.Fatal("main database file path not found")
	}
	obs, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = obs.Close() })
	return obs
}

func TestSEC004_APIFingerprintDetectsChange(t *testing.T) {
	env := testutil.NewEnv(t)
	admin := env.Person("admin@example.org")
	net, _ := env.Network(admin, "acme", nil)
	_, _ = env.Member(admin, net, "alice@example.org")
	if _, _, err := env.Svc.CreateAPIToken(env.Ctx, admin, service.TokenInput{Name: "t", Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Svc.LoginStep(env.Ctx, "admin@example.org", "correct horse battery"); err != nil {
		t.Fatal(err)
	}

	db := env.Store.DB()
	base := sec004APISnapshot(t, db)
	if d := base.diff(sec004APISnapshot(t, db)); len(d) != 0 {
		t.Fatalf("fingerprint unstable on idle DB: %v", d)
	}
	for key := range sec004APIEphemeral {
		table, col, _ := strings.Cut(key, ".")
		if _, err := db.Exec(fmt.Sprintf(`UPDATE "%s" SET "%s" = COALESCE("%s", 0) + 1`, table, col, col)); err != nil {
			t.Fatalf("allowlisted column %s: %v", key, err)
		}
	}
	if d := base.diff(sec004APISnapshot(t, db)); len(d) != 0 {
		t.Errorf("allowlisted ephemeral columns leaked into fingerprint: %v", d)
	}
	if _, err := db.Exec(`UPDATE members SET display_name = display_name || 'x'`); err != nil {
		t.Fatal(err)
	}
	if d := base.diff(sec004APISnapshot(t, db)); len(d) == 0 {
		t.Error("members mutation was not detected by fingerprint")
	}
}

func TestSEC004_APIGETRoutesChangeNoState(t *testing.T) {
	env := testutil.NewEnv(t)
	admin := env.Person("admin@example.org")
	net, _ := env.Network(admin, "acme", func(p *domain.Policy) {
		p.DefaultCreditLimit = 10000
		p.ActivitySignalsEnabled = true
		p.VelocitySignalProposals = 2
	})
	alice, aliceM := env.Member(admin, net, "alice@example.org")
	bob, bobM := env.Member(admin, net, "bob@example.org")
	rev, revM := env.Member(admin, net, "reviewer@example.org")
	if err := env.Svc.AssignRole(env.Ctx, admin, net.ID, revM.ID, domain.RoleReviewer); err != nil {
		t.Fatal(err)
	}
	admin2, admin2M := env.Member(admin, net, "admin2@example.org")
	if err := env.Svc.AssignRole(env.Ctx, domain.SystemActor("fixture"), net.ID, admin2M.ID, domain.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	noNet := env.Person("outsider@example.org")

	// Enable dual control so pending adjustments exist.
	env.Clock.Advance(25 * time.Hour)
	nCur := testutil.Must(env.Svc.GetNetwork(env.Ctx, admin, net.ID))
	pol := nCur.Policy
	pol.DualControlThreshold = 100
	testutil.Must(env.Svc.UpdatePolicy(env.Ctx, admin, net.ID, service.PolicyChange{Policy: pol, Reason: "enable dual control", IdempotencyKey: env.Key()}))

	// Seed rich fixture state covering every GET route.
	testutil.Must(env.Svc.PublishTerms(env.Ctx, admin, net.ID, "Be kind and settle balances."))
	if err := env.Svc.AcceptTerms(env.Ctx, alice, net.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := env.Svc.AcceptTerms(env.Ctx, bob, net.ID, 1); err != nil {
		t.Fatal(err)
	}
	testutil.Must(env.Svc.CreateAnnouncement(env.Ctx, admin, net.ID, service.AnnouncementInput{Title: "Welcome", Body: "Town hall Friday", IdempotencyKey: env.Key()}))

	doneTx := env.Trade(net.ID, alice, bob, aliceM, bobM, 500)
	pendTx := testutil.Must(env.Svc.ProposeTransaction(env.Ctx, alice, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID, Direction: service.ProposerPays, Amount: 100, IdempotencyKey: env.Key(),
	}))
	price := int64(250)
	listing := testutil.Must(env.Svc.CreateListing(env.Ctx, alice, net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Tool loan", Price: &price, IdempotencyKey: env.Key(),
	}))
	dis := testutil.Must(env.Svc.OpenDispute(env.Ctx, bob, net.ID, service.OpenDisputeInput{
		TxID: doneTx.ID, Category: "quality", Statement: "broken handle", IdempotencyKey: env.Key(),
	}))
	testutil.Must(env.Svc.CreateReport(env.Ctx, alice, net.ID, service.ReportInput{
		TargetType: service.ReportMember, TargetID: bobM.ID, Category: "inappropriate", Note: "report note", DisputeID: dis.ID, IdempotencyKey: env.Key(),
	}))
	adjRes := testutil.Must(env.Svc.CreateAdjustmentRequest(env.Ctx, admin, net.ID, service.AdjustInput{
		MemberID: bobM.ID, Amount: 500, Direction: service.AdjustCredit, Reason: "seed pending", IdempotencyKey: env.Key(),
	}))
	lim := int64(5000)
	if err := env.Svc.SetCreditLimit(env.Ctx, admin, net.ID, service.SetLimitInput{MemberID: aliceM.ID, Limit: &lim, Reason: "seed limit for challenge"}); err != nil {
		t.Fatal(err)
	}
	testutil.Must(env.Svc.OpenChallenge(env.Ctx, alice, net.ID, service.ChallengeInput{
		Kind: service.ChallengeCreditLimit, SubjectID: aliceM.ID, Reason: "seed challenge",
	}))
	// Trigger a second proposal by alice so velocity signal fires if threshold=2 (>2).
	testutil.Must(env.Svc.ProposeTransaction(env.Ctx, alice, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID, Direction: service.ProposerPays, Amount: 50, IdempotencyKey: env.Key(),
	}))
	testutil.Must(env.Svc.ProposeTransaction(env.Ctx, alice, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID, Direction: service.ProposerPays, Amount: 50, IdempotencyKey: env.Key(),
	}))

	h := NewHandlerWithOptions(env.Svc, Options{
		Now:                env.Clock.Now,
		PrincipalPerMinute: -1,
		IPPerMinute:        -1,
		ExportSpoolDir:     t.TempDir(),
	})
	if closer, ok := h.(*server); ok {
		t.Cleanup(func() { CloseHandler(closer) })
	}

	type identity struct {
		name     string
		token    string
		sessTok  string
		exportID string
	}
	mkToken := func(a domain.Actor) string {
		raw, _, err := env.Svc.CreateAPIToken(env.Ctx, a, service.TokenInput{Name: "t", Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	mkSess := func(login string) string {
		res := testutil.Must(env.Svc.LoginStep(env.Ctx, login, "correct horse battery"))
		return res.Token
	}

	// Create in-memory check and exports before taking baseline DB snapshot.
	adminTok := mkToken(admin)
	aliceTok := mkToken(alice)
	bobTok := mkToken(bob)
	revTok := mkToken(rev)
	noNetTok := mkToken(noNet)

	doAPI := func(method, path, tok, sess, key string, body any) *httptest.ResponseRecorder {
		var rd strings.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = *strings.NewReader(string(b))
		}
		req := httptest.NewRequest(method, path, &rd)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		if sess != "" {
			req.AddCookie(&http.Cookie{Name: "circula_session", Value: sess})
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		req.Header.Set("X-Network", net.Slug)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	chkRec := doAPI("POST", "/api/v1/admin/consistency-checks", adminTok, "", env.Key(), nil)
	if chkRec.Code != 201 {
		t.Fatalf("seed check: %d %s", chkRec.Code, chkRec.Body.String())
	}
	var chkBody struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(chkRec.Body.Bytes(), &chkBody); err != nil {
		t.Fatal(err)
	}

	mkExport := func(tok string) string {
		er := doAPI("POST", "/api/v1/exports", tok, "", env.Key(), map[string]any{"scope": "mine", "format": "json"})
		if er.Code != 201 {
			t.Fatalf("seed export: %d %s", er.Code, er.Body.String())
		}
		var eb struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(er.Body.Bytes(), &eb); err != nil {
			t.Fatal(err)
		}
		return eb.ID
	}

	people := []identity{
		{name: "admin", token: adminTok, sessTok: mkSess("admin@example.org"), exportID: mkExport(adminTok)},
		{name: "alice", token: aliceTok, sessTok: mkSess("alice@example.org"), exportID: mkExport(aliceTok)},
		{name: "bob", token: bobTok, sessTok: mkSess("bob@example.org"), exportID: mkExport(bobTok)},
		{name: "reviewer", token: revTok, sessTok: mkSess("reviewer@example.org"), exportID: mkExport(revTok)},
		{name: "no_network", token: noNetTok, sessTok: mkSess("outsider@example.org")},
		{name: "anonymous"},
	}
	// Populate initial last_used_at on noNetTok (all other tokens were already used above).
	if r := doAPI(http.MethodGet, "/api/v1/me", noNetTok, "", "", nil); r.Code != 200 {
		t.Fatalf("warm noNetTok: %d %s", r.Code, r.Body.String())
	}
	_ = admin2

	db := env.Store.DB()
	obsDB := sec004OpenObserverDB(t, db)
	for _, tbl := range sec004APIMustHold {
		if len(sec004APISnapshot(t, db)[tbl]) == 0 {
			t.Fatalf("fixture holds zero rows in %s; test would be vacuous", tbl)
		}
	}

	resolvePath := func(pattern string, idt identity) []string {
		p := strings.TrimPrefix(pattern, "GET ")
		p = strings.TrimPrefix(p, "* ")
		if pattern == "* /" {
			return []string{"/api/v1/does-not-exist"}
		}
		repl := strings.NewReplacer(
			"{id}", func() string {
				switch sec004APIReviewed[pattern].ID {
				case "member":
					return bobM.ID
				case "listing":
					return listing.ID
				case "tx":
					return pendTx.ID
				case "dispute":
					return dis.ID
				case "adj":
					return adjRes.Pending.ID
				case "check":
					return chkBody.ID
				case "export":
					if idt.exportID != "" {
						return idt.exportID
					}
					return "018f0000-0000-7000-8000-000000000000"
				default:
					return ""
				}
			}(),
		)
		base := repl.Replace(p)
		out := []string{base}
		for _, q := range sec004APIReviewed[pattern].Query {
			out = append(out, base+"?"+q)
		}
		return out
	}

	reached := map[string]bool{}
	auditedSeen := map[string]bool{}
	exercised := 0

	// Phase 1: sweep without crossing the 1-minute touch window, verifying PRAGMA
	// data_version never increments on any non-audited GET route.
	// Phase 2: sweep while advancing the clock 1 minute between requests so
	// lazy-expiry or time-driven writes on read would surface.
	before := sec004APISnapshot(t, db)
	dvBefore := sec004DataVersion(t, obsDB)
	for _, advanceClock := range []bool{false, true} {
		for _, pattern := range sec004SortedKeys(sec004APIReviewed) {
			r := sec004APIReviewed[pattern]
			for _, idt := range people {
				for _, path := range resolvePath(pattern, idt) {
					if advanceClock {
						env.Clock.Advance(time.Minute)
					}

					tok, sess := idt.token, ""
					if r.Cookie {
						tok, sess = "", idt.sessTok
					}
					rec := doAPI(http.MethodGet, path, tok, sess, "", nil)
					exercised++

					after := sec004APISnapshot(t, db)
					dvAfter := sec004DataVersion(t, obsDB)

					if idt.name != "anonymous" && ((r.Status == 0 && rec.Code < 400) || (r.Status != 0 && rec.Code == r.Status)) {
						reached[pattern] = true
					}

					if d := before.diff(after); len(d) != 0 {
						if needle, listed := sec004APIAuditedReads[pattern]; listed && idt.name == "admin" && sec004APIOnlyAuditedEvent(before, after, pattern, needle) {
							auditedSeen[pattern] = true
						} else {
							t.Errorf("SEC-004: GET %s (route %q) as %s mutated DB (status %d):\n  %s\n  body: %s",
								path, pattern, idt.name, rec.Code, strings.Join(d, "\n  "), rec.Body.String())
						}
					} else if !advanceClock {
						if _, listed := sec004APIAuditedReads[pattern]; !listed || idt.name != "admin" {
							if dvAfter != dvBefore {
								t.Errorf("SEC-004: GET %s as %s bumped SQLite PRAGMA data_version from %d to %d", path, idt.name, dvBefore, dvAfter)
							}
						}
					}
					before = after
					dvBefore = dvAfter
				}
			}
		}
	}

	for _, pattern := range sec004SortedKeys(sec004APIReviewed) {
		if !reached[pattern] {
			t.Errorf("API route %q never reached expected status (%d, 0 = <400) for any authenticated identity", pattern, sec004APIReviewed[pattern].Status)
		}
	}
	for pattern := range sec004APIAuditedReads {
		if !auditedSeen[pattern] {
			t.Errorf("audited GET route %q did not emit expected audit event as admin", pattern)
		}
	}
	t.Logf("SEC-004 API: %d GET routes reviewed, %d requests exercised across %d identities, zero unauthorized DB mutations",
		len(sec004APIReviewed), exercised, len(people))
}
