package web

// SEC-004: no GET request changes state.
//
// Two layers hold the rule.
//
//  1. Inventory (TestSEC004_GETRouteInventory). Every handler registered on the
//     mux that can answer a GET is read from the source with go/ast and must
//     appear in sec004Reviewed below. A new GET route fails the test until a
//     reviewer adds it, and a reviewed route that no longer exists fails too.
//     Method-less patterns (which answer GET as well) and non-literal
//     patterns are refused, so nothing hides from the inventory.
//
//  2. Behaviour (TestSEC004_GETRoutesChangeNoState). Every reviewed route is
//     requested, with real fixture ids, as the administrator, as two ordinary
//     members (a trade party sees forms an administrator does not) and as an
//     anonymous visitor. The clock moves on between requests so time-driven
//     writes on read (lazy expiry, idle touch) would show. A fingerprint of the
//     whole database (row count and content hash of every table, minus the
//     explicit allowlist) is taken before and after each request; any change
//     fails the test naming the route, the request and the changed rows.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// sec004Route is the reviewer's record of one GET route.
type sec004Route struct {
	Why     string   // what the route is for: form, list, detail, export page, static, redirect
	ID      string   // fixture kind behind {id}: member, departed, trade, pending, dispute, listing
	Actions []string // values requested for {action}
	Query   []string // query strings requested in addition to the bare path
	Status  int      // status every request must get; 0 means any status below 400
}

var sec004MemberActions = []string{"approve", "deny", "suspend", "restore", "remove", "grant-admin", "revoke-admin",
	"grant-reviewer", "revoke-reviewer", "flag", "unflag", "limit"}

// sec004Reviewed lists every route that can answer GET. Adding a route here is
// the review: confirm the handler only reads, then say what it is for.
var sec004Reviewed = map[string]sec004Route{
	// Public pages and static files.
	"GET /{$}":                     {Why: "home: redirects or shows the dashboard"},
	"GET /login":                   {Why: "form"},
	"GET /login/mfa":               {Why: "redirect to /login; the challenge only travels in the POST"},
	"GET /register":                {Why: "form"},
	"GET /setup":                   {Why: "form"},
	"GET /join/{token}":            {Why: "detail: invitation landing page"},
	"GET /help":                    {Why: "static help page"},
	"GET /recover":                 {Why: "form"},
	"GET /favicon.ico":             {Why: "static"},
	"GET /robots.txt":              {Why: "static"},
	"GET /static/":                 {Why: "static assets", Query: []string{"x=1"}},
	"/":                            {Why: "catch-all: 404 page for unknown paths (method-less, so it also answers GET)", Status: http.StatusNotFound},
	"GET /n/{slug}/{$}":            {Why: "dashboard"},
	"GET /n/{slug}/about":          {Why: "detail: network about page"},
	"GET /n/{slug}/join":           {Why: "form"},
	"GET /n/{slug}/admin-recovery": {Why: "members' administrator recovery page (GOV-021): lists requests and steps through read-only views; no write"},
	"GET /n/{slug}/terms":          {Why: "static terms page"},
	"GET /n/{slug}/policy":         {Why: "detail: rules in force"},
	"GET /n/{slug}/leave":          {Why: "form"},

	// Account pages.
	"GET /account/password":                           {Why: "form"},
	"GET /account/security":                           {Why: "detail: security overview and notices"},
	"GET /account/security/mfa/enrol":                 {Why: "form"},
	"GET /account/sessions":                           {Why: "list"},
	"GET /account/sessions/revoke-others":             {Why: "form"},
	"GET /account/sessions/{session}/revoke":          {Why: "form"},
	"GET /account/time-zone":                          {Why: "form"},
	"GET /account/tokens":                             {Why: "list and create form for personal API tokens"},
	"GET /account/recovery-codes":                     {Why: "form"},
	"GET /n/{slug}/erase-my-data":                     {Why: "form"},
	"GET /n/{slug}/inbox":                             {Why: "list", Query: []string{"filter=unread"}},
	"GET /n/{slug}/report":                            {Why: "form", Query: []string{"type=member&id={member}", "type=listing&id={listing}", "type=member&id={member}&dispute_id={dispute}"}},
	"GET /n/{slug}/history":                           {Why: "list", Query: []string{"at=2026-03-01T12:00:00Z", "at=2026-03-01"}},
	"GET /n/{slug}/audit":                             {Why: "list: the member's own audit trail"},
	"GET /n/{slug}/privacy":                           {Why: "detail: personal privacy summary (E07); reads terms acceptance and links only"},
	"GET /n/{slug}/directory":                         {Why: "list", Query: []string{"q=bo"}},
	"GET /n/{slug}/members/{id}":                      {Why: "detail", ID: "member"},
	"GET /n/{slug}/listings":                          {Why: "list", Query: []string{"mine=1"}},
	"GET /n/{slug}/listings/new":                      {Why: "form"},
	"GET /n/{slug}/listings/{id}":                     {Why: "detail", ID: "listing"},
	"GET /n/{slug}/listings/{id}/edit":                {Why: "form", ID: "listing"},
	"GET /n/{slug}/trades":                            {Why: "list"},
	"GET /n/{slug}/trades/new":                        {Why: "form", Query: []string{"to=" + "{member}"}},
	"GET /n/{slug}/trades/{id}":                       {Why: "detail", ID: "trade"},
	"GET /n/{slug}/trades/{id}/{action}":              {Why: "form: review step before a trade action", ID: "pending", Actions: []string{"accept", "decline", "cancel"}},
	"GET /n/{slug}/trades/{id}/dispute":               {Why: "form", ID: "trade"},
	"GET /n/{slug}/disputes":                          {Why: "list"},
	"GET /n/{slug}/disputes/{id}":                     {Why: "detail", ID: "dispute"},
	"GET /n/{slug}/disputes/{id}/reports":             {Why: "list", ID: "dispute"},
	"GET /n/{slug}/review":                            {Why: "list: reviewer queue", Query: []string{"status=open"}},
	"GET /n/{slug}/review/activity-signals":           {Why: "list", Query: []string{"kind=velocity"}},
	"GET /n/{slug}/admin":                             {Why: "detail: admin home"},
	"GET /n/{slug}/admin/members":                     {Why: "list", Query: []string{"status=active"}},
	"GET /n/{slug}/admin/members/{id}/{action}":       {Why: "form: confirm step before a member action", ID: "member", Actions: sec004MemberActions},
	"GET /n/{slug}/admin/members/{id}/reset-password": {Why: "form", ID: "member"},
	"GET /n/{slug}/admin/members/{id}/erase":          {Why: "form: only a departed member can be erased", ID: "departed"},
	"GET /n/{slug}/admin/invitations":                 {Why: "list"},
	"GET /n/{slug}/admin/policy":                      {Why: "form"},
	"GET /n/{slug}/admin/adjust":                      {Why: "form"},
	"GET /n/{slug}/admin/adjustments/pending":         {Why: "list"},
	"GET /n/{slug}/admin/audit":                       {Why: "list", Query: []string{"kind=trade"}},
	"GET /n/{slug}/admin/exports":                     {Why: "export page: links and options only, the export itself is POST"},
	"GET /n/{slug}/admin/reverse":                     {Why: "form", Query: []string{"tx={trade}"}},
	"GET /n/{slug}/admin/proposals/stale":             {Why: "list"},
	"GET /n/{slug}/admin/announcements":               {Why: "form and list"},
	"GET /n/{slug}/admin/terms":                       {Why: "form"},
	"GET /n/{slug}/admin/network":                     {Why: "detail: network status and closure"},
	"GET /n/{slug}/admin/inactive":                    {Why: "list"},
	"GET /n/{slug}/admin/health":                      {Why: "aggregate counts and totals"},
	"GET /n/{slug}/admin/reports":                     {Why: "list"},
	"GET /n/{slug}/admin/break-glass":                 {Why: "detail: break-glass state"},
	"GET /n/{slug}/challenges":                        {Why: "list and form: member's own decision challenges (GOV-016)"},
	"GET /n/{slug}/challenges/{id}":                   {Why: "detail: single decision challenge (GOV-016)", ID: "challenge"},
	"GET /n/{slug}/admin/challenges":                  {Why: "list: independent reviewer and administrator challenge queue (GOV-016)"},
	"GET /n/{slug}/admin/delegations":                 {Why: "list and form: delegated authority management (SEC-012)"},
	"GET /n/{slug}/governance":                        {Why: "detail: governance status, authority explanations, and decision history"},
	"GET /n/{slug}/governance/proposals":              {Why: "list and form: community governance proposals"},
	"GET /n/{slug}/governance/proposals/{id}":         {Why: "detail: single community governance proposal", ID: "proposal"},
	"GET /n/{slug}/governance/reviewers":              {Why: "list and forms: reviewer nominations and conflict self-recusal"},
}

// sec004Ephemeral names the only columns left out of the fingerprint. Each is
// bookkeeping that authenticated requests may legitimately refresh, and none
// is ledger, member, audit, notification or configuration data.
var sec004Ephemeral = map[string]string{
	"sessions.last_seen_at": "SEC-003 idle timeout: Authenticate (service/auth.go) refreshes it when it is over a minute old on any signed-in request; it records that the session was used, not a business change",
}

// sec004EphemeralTables names whole tables left out of the fingerprint.
var sec004EphemeralTables = map[string]string{}

// sec004AuditedReads are the only GET routes allowed to write, and only for an
// administrator: DAT-034 (P0) says the administrator's read of the audit
// history "MUST itself be audited", which writes one audit.read event and
// advances the audit hash chain head. SEC-004 says read-only requests must not
// change state; the specs hold both, so the test names the exception and pins
// it to exactly that write. Any other change from these routes, or any write
// by another identity, still fails.
var sec004AuditedReads = map[string]string{
	"GET /n/{slug}/admin/audit": "administrator audit read (DAT-034, FR-084)",
	"GET /n/{slug}/audit":       "the same read for an administrator; members and reviewers get a filtered view that writes nothing",
}

// sec004OnlyAuditRead reports whether the change from before to after is one
// new audit.read event (and the chain head that goes with it) and nothing else.
func sec004OnlyAuditRead(before, after sec004Snap) bool {
	for _, table := range sortedKeys(before) {
		if table == "audit_events" || table == "audit_heads" {
			continue
		}
		if strings.Join(before[table], "\n") != strings.Join(after[table], "\n") {
			return false
		}
	}
	gone, added := multisetDiff(before["audit_events"], after["audit_events"])
	return len(gone) == 0 && len(added) == 1 && strings.Contains(added[0], `"action"=string:audit.read `)
}

// sec004MustHold lists tables that must hold rows in the fixture, so the
// fingerprint cannot pass by hashing nothing.
var sec004MustHold = []string{"entries", "transactions", "members", "audit_events", "notifications", "sessions", "listings", "disputes", "invitations"}

// sec004Registered reads the source of this package and returns every mux
// pattern that can answer GET (GET, HEAD or no method), with its position.
func sec004Registered(t *testing.T) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "HandleFunc" && sel.Sel.Name != "Handle") || !sec004IsMux(sel.X) {
				return true
			}
			pos := fset.Position(call.Pos()).String()
			if len(call.Args) != 2 {
				t.Errorf("%s: mux registration with %d arguments; review it", pos, len(call.Args))
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				t.Errorf("%s: mux pattern is not a string literal, so the SEC-004 inventory cannot see it", pos)
				return true
			}
			pattern, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Errorf("%s: cannot read pattern %s", pos, lit.Value)
				return true
			}
			method := ""
			if first, _, _ := strings.Cut(pattern, " "); first != pattern && !strings.Contains(first, "/") {
				method = first
			}
			if method == "" || method == "GET" || method == "HEAD" {
				found[pattern] = pos
			}
			return true
		})
	}
	return found
}

func sec004IsMux(x ast.Expr) bool {
	switch v := x.(type) {
	case *ast.SelectorExpr:
		return v.Sel.Name == "mux"
	case *ast.Ident:
		return v.Name == "mux"
	}
	return false
}

func TestSEC004_GETRouteInventory(t *testing.T) {
	found := sec004Registered(t)
	if len(found) < 40 {
		t.Fatalf("inventory found only %d GET routes; the parser has lost sight of the registrations", len(found))
	}
	for _, pattern := range sortedKeys(found) {
		if _, ok := sec004Reviewed[pattern]; !ok {
			t.Errorf("%s: GET route %q is not in sec004Reviewed. Confirm its handler makes no write (SEC-004), then list it with a reason", found[pattern], pattern)
		}
	}
	for pattern, r := range sec004Reviewed {
		if _, ok := found[pattern]; !ok {
			t.Errorf("sec004Reviewed lists %q but no such route is registered; remove it", pattern)
		}
		if strings.TrimSpace(r.Why) == "" {
			t.Errorf("sec004Reviewed %q has no reason", pattern)
		}
	}
	for key, why := range sec004Ephemeral {
		if strings.TrimSpace(why) == "" || !strings.Contains(key, ".") {
			t.Errorf("sec004Ephemeral %q needs table.column and a reason", key)
		}
	}
	for tbl, why := range sec004EphemeralTables {
		if strings.TrimSpace(why) == "" {
			t.Errorf("sec004EphemeralTables %q needs a reason", tbl)
		}
	}
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// sec004Snap is the content of every fingerprinted table, one rendered line
// per row, sorted so that storage order does not matter.
type sec004Snap map[string][]string

func (s sec004Snap) sum(table string) string {
	h := sha256.New()
	for _, row := range s[table] {
		_, _ = h.Write([]byte(row))
		_, _ = h.Write([]byte{'\n'})
	}
	return fmt.Sprintf("rows=%d sha256=%s", len(s[table]), hex.EncodeToString(h.Sum(nil))[:12])
}

func sec004Snapshot(t *testing.T, db *sql.DB) sec004Snap {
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
	snap := sec004Snap{}
	for _, table := range tables {
		if _, skip := sec004EphemeralTables[table]; skip {
			continue
		}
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
			if _, skip := sec004Ephemeral[table+"."+c]; !skip {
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

// diff describes every table whose rows differ, with the rows that appeared or
// went away, so a failure reads without a debugger.
func (s sec004Snap) diff(after sec004Snap) []string {
	var out []string
	for _, table := range sortedKeys(s) {
		if strings.Join(s[table], "\n") == strings.Join(after[table], "\n") {
			continue
		}
		out = append(out, fmt.Sprintf("table %s changed: before %s, after %s", table, s.sum(table), after.sum(table)))
		gone, added := multisetDiff(s[table], after[table])
		for _, r := range sec004Head(gone, 3) {
			out = append(out, "    - "+sec004Clip(r))
		}
		for _, r := range sec004Head(added, 3) {
			out = append(out, "    + "+sec004Clip(r))
		}
	}
	return out
}

func multisetDiff(before, after []string) (gone, added []string) {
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

func sec004Head(rows []string, n int) []string {
	if len(rows) > n {
		return append(append([]string{}, rows[:n]...), fmt.Sprintf("... and %d more", len(rows)-n))
	}
	return rows
}

func sec004Clip(s string) string {
	if len(s) > 700 {
		return s[:700] + "..."
	}
	return s
}

// The fingerprint must see the writes SEC-004 forbids and ignore only the
// allowlist. If this fails, a green sweep below proves nothing.
func TestSEC004_FingerprintDetectsChange(t *testing.T) {
	w := newWorld(t)
	db := w.env.Store.DB()
	base := sec004Snapshot(t, db)
	if d := base.diff(sec004Snapshot(t, db)); len(d) != 0 {
		t.Fatalf("fingerprint is not stable on an idle database: %v", d)
	}
	for _, table := range []string{"members", "audit_events"} {
		if len(base[table]) == 0 {
			t.Errorf("fixture holds no rows in %s", table)
		}
	}
	for key := range sec004Ephemeral {
		table, col, _ := strings.Cut(key, ".")
		if _, err := db.Exec(fmt.Sprintf(`UPDATE "%s" SET "%s" = "%s" + 1`, table, col, col)); err != nil {
			t.Fatalf("allowlisted column %s: %v", key, err)
		}
	}
	if d := base.diff(sec004Snapshot(t, db)); len(d) != 0 {
		t.Errorf("allowlisted columns must not show in the fingerprint: %v", d)
	}
	if _, err := db.Exec(`UPDATE members SET display_name = display_name || 'x'`); err != nil {
		t.Fatal(err)
	}
	d := base.diff(sec004Snapshot(t, db))
	if len(d) == 0 || !strings.Contains(d[0], "table members changed") {
		t.Errorf("an edit to members was not detected: %v", d)
	}
}

type sec004Fix struct {
	slug, member, departed, trade, pending, dispute, listing, challenge, proposal, token, session string
}

func (f sec004Fix) ids(kind string) string {
	switch kind {
	case "member":
		return f.member
	case "departed":
		return f.departed
	case "trade":
		return f.trade
	case "pending":
		return f.pending
	case "dispute":
		return f.dispute
	case "listing":
		return f.listing
	case "challenge":
		return f.challenge
	case "proposal":
		return f.proposal
	}
	return ""
}

// requests expands one reviewed route into concrete request paths.
func (f sec004Fix) requests(t *testing.T, pattern string, r sec004Route) []string {
	t.Helper()
	p := strings.TrimPrefix(pattern, "GET ")
	p = strings.ReplaceAll(p, "{$}", "")
	p = strings.ReplaceAll(p, "{slug}", f.slug)
	p = strings.ReplaceAll(p, "{token}", f.token)
	p = strings.ReplaceAll(p, "{session}", f.session)
	if strings.Contains(p, "{id}") {
		id := f.ids(r.ID)
		if id == "" {
			t.Fatalf("route %q needs a fixture id of kind %q", pattern, r.ID)
		}
		p = strings.ReplaceAll(p, "{id}", id)
	}
	bases := []string{p}
	if strings.Contains(p, "{action}") {
		if len(r.Actions) == 0 {
			t.Fatalf("route %q has {action} but lists no actions", pattern)
		}
		bases = nil
		for _, a := range r.Actions {
			bases = append(bases, strings.ReplaceAll(p, "{action}", a))
		}
	}
	switch pattern {
	case "/":
		bases = []string{"/no/such/page", "/n/" + f.slug + "/nothing"}
	case "GET /static/":
		bases = []string{"/static/style.css", "/static/app.js"}
	}
	out := append([]string{}, bases...)
	for _, q := range r.Query {
		q = strings.NewReplacer("{member}", f.member, "{trade}", f.trade, "{listing}", f.listing, "{dispute}", f.dispute).Replace(q)
		for _, b := range bases {
			out = append(out, b+"?"+q)
		}
	}
	return out
}

type sec004Result struct {
	who, path string
	status    int
}

func TestSEC004_GETRoutesChangeNoState(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	done := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 500)
	pend := w.propose(w.alice, w.bobM, 100)
	listing := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.alice, w.net.ID,
		service.ListingInput{Type: domain.ListingOffer, Title: "Bike repair", IdempotencyKey: "sec004-l1"}))
	dis := testutil.Must(w.env.Svc.OpenDispute(w.env.Ctx, w.bob, w.net.ID,
		service.OpenDisputeInput{TxID: done.ID, Category: "quality", Statement: "meh", IdempotencyKey: "sec004-d1"}))
	token, _, err := w.env.Svc.CreateInvitation(w.env.Ctx, w.admin, w.net.ID, service.InviteInput{})
	if err != nil {
		t.Fatal(err)
	}
	// A member who has left: the only kind the erasure pages answer for.
	dora, doraM := w.env.Member(w.admin, w.net, "dora@example.org")
	testutil.Must(w.env.Svc.DepartMember(w.env.Ctx, w.admin, w.net.ID, service.DepartInput{MemberID: doraM.ID, ReasonCode: domain.RemovalRuleBreach, Reason: "left"}))
	ch := testutil.Must(w.env.Svc.OpenChallenge(w.env.Ctx, dora, w.net.ID, service.ChallengeInput{Kind: service.ChallengeRemoval, Reason: "sec004 challenge fixture"}))
	prop := testutil.Must(w.env.Svc.CreateGovernanceProposal(w.env.Ctx, w.alice, w.net.ID, service.GovernanceProposalInput{
		Category: domain.ProposalCommunityRule, Title: "SEC-004 proposal fixture",
		Body: "Read-only GET check fixture.", Rationale: "Ensure detail page GET changes no state.", IdempotencyKey: "sec004-gp1",
	}))
	// A second completed trade, so the dispute and the plain trade differ.
	plain := w.env.Trade(w.net.ID, w.bob, w.alice, w.bobM, w.aliceM, 200)

	type who struct {
		name string
		br   *browser
		fix  sec004Fix
	}
	var people []who
	for _, p := range []struct{ name, login string }{{"admin", "admin@example.org"}, {"alice", "alice@example.org"}, {"bob", "bob@example.org"}, {"dora (departed)", "dora@example.org"}, {"anonymous", ""}} {
		br := w.browser(t)
		fix := sec004Fix{slug: w.net.Slug, member: w.bobM.ID, departed: doraM.ID, trade: plain.ID, pending: pend.ID, dispute: dis.ID, listing: listing.ID, challenge: ch.ID, proposal: prop.ID, token: token}
		if p.login != "" {
			br.login(p.login)
			_, _, fix.session = browserSession(t, br)
		} else {
			fix.session = "none"
		}
		if p.name == "bob" {
			// Bob is party to the dispute and the pending proposal; give him his own member page too.
			fix.member = w.aliceM.ID
		}
		people = append(people, who{p.name, br, fix})
	}

	db := w.env.Store.DB()
	for _, table := range sec004MustHold {
		if len(sec004Snapshot(t, db)[table]) == 0 {
			t.Fatalf("fixture holds no rows in %s; the fingerprint would prove nothing", table)
		}
	}

	var results []sec004Result
	reached := map[string]bool{}
	auditedSeen := map[string]bool{}
	exercised := 0
	for _, pattern := range sortedKeys(sec004Reviewed) {
		route := sec004Reviewed[pattern]
		for _, p := range people {
			// One request per redirect hop would hide which route did the write,
			// so every request is a single GET to the intended path.
			client := &http.Client{Jar: p.br.c.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			for _, path := range p.fix.requests(t, pattern, route) {
				before := sec004Snapshot(t, db)
				w.env.Clock.Advance(time.Minute)
				req, err := http.NewRequest(http.MethodGet, p.br.url+path, nil)
				if err != nil {
					t.Fatal(err)
				}
				resp, err := client.Do(req)
				if err != nil {
					t.Fatalf("GET %s as %s: %v", path, p.name, err)
				}
				body := make([]byte, 700)
				n, _ := resp.Body.Read(body)
				_ = resp.Body.Close()
				after := sec004Snapshot(t, db)
				exercised++
				results = append(results, sec004Result{p.name, path, resp.StatusCode})
				if p.name != "anonymous" && (route.Status == 0 && resp.StatusCode < 400 || route.Status != 0 && resp.StatusCode == route.Status) {
					reached[pattern] = true
				}
				if d := before.diff(after); len(d) != 0 {
					if _, listed := sec004AuditedReads[pattern]; listed && p.name == "admin" && sec004OnlyAuditRead(before, after) {
						auditedSeen[pattern] = true
						continue
					}
					t.Errorf("SEC-004: GET %s (route %q, reviewed as %q) as %s changed the database; status %d\n  %s\n  response begins: %s",
						path, pattern, route.Why, p.name, resp.StatusCode, strings.Join(d, "\n  "), strings.TrimSpace(string(body[:n])))
				}
			}
		}
	}
	for _, pattern := range sortedKeys(sec004Reviewed) {
		if !reached[pattern] {
			t.Errorf("route %q never got the expected status (%d, 0 = below 400) for any signed-in identity; fix its fixture so the test exercises it", pattern, sec004Reviewed[pattern].Status)
		}
	}
	for pattern := range sec004AuditedReads {
		if !auditedSeen[pattern] {
			t.Errorf("%q is listed in sec004AuditedReads but no administrator request wrote an audit.read event; drop the exception", pattern)
		}
	}
	// The administrator must still be signed in after the sweep, else later
	// requests quietly turned into redirects to /login and proved nothing.
	adm := people[0]
	if p := adm.br.get(b + "/admin"); p.Status != 200 {
		t.Errorf("administrator no longer signed in after the sweep: %d %s", p.Status, p.URL)
	}
	t.Logf("SEC-004: %d GET routes reviewed, %d requests, %d identities, all left the database unchanged (ephemeral: %d column(s))",
		len(sec004Reviewed), exercised, len(people), len(sec004Ephemeral))
	if testing.Verbose() {
		for _, r := range results {
			t.Logf("%-9s %d %s", r.who, r.status, r.path)
		}
	}
}
