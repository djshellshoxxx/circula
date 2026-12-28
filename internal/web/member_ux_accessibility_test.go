package web

import (
	"bytes"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// TestMemberUX_NetworkPickerShowsDepartedAlongsideActive ensures that a member
// with an active network and a departed network is not silently redirected past
// their departed network, so they can reach history, export, privacy and erasure.
func TestMemberUX_NetworkPickerShowsDepartedAlongsideActive(t *testing.T) {
	w := newWorld(t)
	harbor, _ := w.env.Network(w.alice, "harbor", nil)
	w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 1250)
	// Alice leaves town while remaining active in harbor.
	testutil.Must(w.env.Svc.DepartMember(w.env.Ctx, w.alice, w.net.ID, service.DepartInput{Reason: "moving on"}))

	al := w.browser(t)
	al.login("alice@example.org")
	picker := al.get("/")
	if picker.Status != http.StatusOK || picker.URL != "/" {
		t.Fatalf("GET / with 1 active + 1 departed: status %d url %q, want 200 /", picker.Status, picker.URL)
	}
	checkStructure(t, picker.URL, picker)
	al.mustContain(picker,
		`href="/n/`+harbor.Slug+`">`,
		"Your role: administrator",
		"Your balance: 0.00",
		"Past networks",
		`href="/n/town">`,
		`href="/n/town/history"`,
		`href="/n/town/privacy"`,
		`href="/n/town/erase-my-data"`,
	)
	// Active network appears before Past networks.
	if strings.Index(picker.Body, `href="/n/`+harbor.Slug+`"`) > strings.Index(picker.Body, "Past networks") {
		t.Error("active network should appear before the Past networks section")
	}
	// Every departed link actually works for the departed member.
	for _, path := range []string{"/n/town/history", "/n/town/privacy", "/n/town/erase-my-data"} {
		pg := al.get(path)
		if pg.Status != http.StatusOK {
			t.Errorf("departed member GET %s = %d, want 200", path, pg.Status)
		}
	}

	// A member with only 1 departed network (0 active) sees the Past networks
	// section and Create a network action rather than being locked into a redirect.
	dora, doraM := w.env.Member(w.admin, w.net, "dora@example.org")
	testutil.Must(w.env.Svc.DepartMember(w.env.Ctx, dora, w.net.ID, service.DepartInput{MemberID: doraM.ID, Reason: "left"}))
	db := w.browser(t)
	db.login("dora@example.org")
	dp := db.get("/")
	if dp.Status != http.StatusOK || dp.URL != "/" {
		t.Fatalf("GET / with 1 departed only: status %d url %q, want 200 /", dp.Status, dp.URL)
	}
	checkStructure(t, dp.URL, dp)
	db.mustContain(dp, "Past networks", `href="/n/town"`, `href="/n/town/erase-my-data"`, `href="/setup"`)

	// A member with 1 active network and 0 past networks still auto-redirects seamlessly.
	bb := w.browser(t)
	bb.login("bob@example.org")
	bp := bb.get("/")
	if strings.TrimRight(bp.URL, "/") != "/n/town" {
		t.Fatalf("single active member landed at %q, want /n/town", bp.URL)
	}
}

// TestMemberUX_PolicySummaryOnAboutAndRules verifies plain-language economic
// rules summaries appear on both /about and /policy, including edge settings
// and safe HTML escaping of custom unit names.
func TestMemberUX_PolicySummaryOnAboutAndRules(t *testing.T) {
	w := newWorld(t)
	custom, _ := w.env.Network(w.admin, "coop", func(p *domain.Policy) {
		p.CurrencyName = "Time <Hour> & Co"
		p.Decimals = 0
		p.DefaultCreditLimit = 0
		p.MaxTxAmount = 500
		p.ProposalExpiryDays = 1
		p.DisputeWindowDays = 45
		p.ResponsePeriodDays = 0
		p.JoinMode = domain.JoinApproval
		p.DepartureRule = domain.DepartSettleToZero
		p.SignupGrant = 25
	})
	tok, _ := testutil.Must2(w.env.Svc.CreateInvitation(w.env.Ctx, w.admin, custom.ID, service.InviteInput{}))
	testutil.Must(w.env.Svc.RedeemInvitation(w.env.Ctx, w.alice, tok, "Alice"))

	al := w.browser(t)
	al.login("alice@example.org")

	for _, tc := range []struct {
		name, path, heading string
	}{
		{"default about", w.base() + "/about", "Network rules at a glance"},
		{"default policy", w.base() + "/policy", "Current rules at a glance"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pg := al.get(tc.path)
			if pg.Status != http.StatusOK {
				t.Fatalf("GET %s = %d", tc.path, pg.Status)
			}
			checkStructure(t, pg.URL, pg)
			al.mustContain(pg,
				tc.heading,
				"Credit unit", "credit",
				"Unit precision", "2 decimal places",
				"Default credit limit", "100.00 credits",
				"Largest single trade",
				"Proposal expiry window", "7 days",
				"Dispute window", "30 days",
				"Dispute response period", "7 days",
				"How people join", "By invitation link from a network administrator",
				"Balance when leaving", "Your final balance stays on your closed account",
				"Sign-up grant", "None (new members start at 0)",
			)
		})
	}

	for _, tc := range []struct {
		name, path string
	}{
		{"custom about", "/n/" + custom.Slug + "/about"},
		{"custom policy", "/n/" + custom.Slug + "/policy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pg := al.get(tc.path)
			if pg.Status != http.StatusOK {
				t.Fatalf("GET %s = %d", tc.path, pg.Status)
			}
			checkStructure(t, pg.URL, pg)
			if strings.Contains(pg.Body, "<Hour>") {
				t.Fatal("currency name was not HTML-escaped")
			}
			al.mustContain(pg,
				"Time <Hour> & Co",
				"Whole units (no decimal places)",
				"members must earn credit before spending",
				"1 day",
				"45 days",
				"No waiting period",
				"an administrator approves each request",
				"settled to zero by a recorded adjustment",
				"25 Time <Hour> & Co",
			)
		})
	}
}

// TestMemberUX_DashboardBalanceContext verifies plain-language explanations on
// the dashboard balance card for personal credit limits, default flags,
// suspension and departure, without error styling or read-only action leaks.
func TestMemberUX_DashboardBalanceContext(t *testing.T) {
	t.Run("default active member shows no override or restriction note", func(t *testing.T) {
		w := newWorld(t)
		al := w.browser(t)
		al.login("alice@example.org")
		pg := al.get(w.base())
		if pg.Status != http.StatusOK {
			t.Fatalf("dashboard status %d", pg.Status)
		}
		checkStructure(t, pg.URL, pg)
		al.mustContain(pg, `href="`+w.base()+`/about"`, "See this network's rules")
		for _, absent := range []string{"Personal credit limit:", "Account obligation notice:", "Account restricted:", "Closed membership:"} {
			if strings.Contains(pg.Body, absent) {
				t.Errorf("default active dashboard should not contain %q", absent)
			}
		}
	})

	t.Run("personal credit limit override explained clearly without error styling", func(t *testing.T) {
		w := newWorld(t)
		custom := int64(25000)
		if err := w.env.Svc.SetCreditLimit(w.env.Ctx, w.admin, w.net.ID, service.SetLimitInput{
			MemberID: w.aliceM.ID,
			Limit:    &custom,
			Reason:   "trusted trading history",
		}); err != nil {
			t.Fatal(err)
		}
		al := w.browser(t)
		al.login("alice@example.org")
		pg := al.get(w.base())
		checkStructure(t, pg.URL, pg)
		al.mustContain(pg, "Personal credit limit:", "100.00 credits", "250.00 credits")
		if strings.Contains(pg.Body, `class="error"`) || strings.Contains(pg.Body, `id="error-summary"`) {
			t.Error("personal limit note must not use error styling")
		}
	})

	t.Run("default flag explains trading obligation impact", func(t *testing.T) {
		for _, blocks := range []bool{false, true} {
			name := "open"
			if blocks {
				name = "blocks-payer"
			}
			t.Run(name, func(t *testing.T) {
				w := newWorld(t)
				net, _ := w.env.Network(w.admin, "flagged", func(p *domain.Policy) {
					p.DefaultFlagBlocksPayer = blocks
				})
				ftok, _ := testutil.Must2(w.env.Svc.CreateInvitation(w.env.Ctx, w.admin, net.ID, service.InviteInput{}))
				alM := testutil.Must(w.env.Svc.RedeemInvitation(w.env.Ctx, w.alice, ftok, "Alice"))
				if err := w.env.Svc.SetDefaultFlag(w.env.Ctx, w.admin, net.ID, alM.ID, true, "overdue settlement"); err != nil {
					t.Fatal(err)
				}
				al := w.browser(t)
				al.login("alice@example.org")
				pg := al.get("/n/" + net.Slug)
				checkStructure(t, pg.URL, pg)
				al.mustContain(pg, "Account obligation notice:", "default flag")
				if blocks {
					al.mustContain(pg, "cannot send new outgoing payments")
				} else {
					al.mustContain(pg, "Contact a network administrator")
				}
			})
		}
	})

	t.Run("suspended and departed members get clear card explanation", func(t *testing.T) {
		w := newWorld(t)
		if err := w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "review"); err != nil {
			t.Fatal(err)
		}
		al := w.browser(t)
		al.login("alice@example.org")
		sp := al.get(w.base())
		checkStructure(t, sp.URL, sp)
		al.mustContain(sp, "Account restricted:", "cannot propose or accept new trades")
		if strings.Contains(sp.Body, w.base()+"/trades/new") {
			t.Error("suspended dashboard exposed propose link")
		}

		if err := w.env.Svc.RestoreMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "done"); err != nil {
			t.Fatal(err)
		}
		testutil.Must(w.env.Svc.DepartMember(w.env.Ctx, w.alice, w.net.ID, service.DepartInput{Reason: "bye"}))
		dp := al.get(w.base())
		checkStructure(t, dp.URL, dp)
		al.mustContain(dp, "Closed membership:", `href="`+w.base()+`/privacy"`)
		if strings.Contains(dp.Body, w.base()+"/trades/new") {
			t.Error("departed dashboard exposed propose link")
		}
	})
}

// TestMemberUX_HelpPlainLanguageGuides verifies the expanded /help page has
// concrete mutual-credit guidance, accessible structure, and no forbidden copy.
func TestMemberUX_HelpPlainLanguageGuides(t *testing.T) {
	w := newWorld(t)
	pg := w.browser(t).get("/help")
	if pg.Status != http.StatusOK {
		t.Fatalf("GET /help = %d", pg.Status)
	}
	checkStructure(t, pg.URL, pg)
	w.browser(t).mustContain(pg,
		`aria-label="On this page"`,
		`id="mutual-credit-example"`, "An everyday example of mutual credit", "Alex repairs Sam's bicycle",
		`id="first-trade"`, "Completing your first trade",
		`id="limits-restrictions"`, "Limits, obligations and account restrictions", "Default flag", "Temporary suspension",
		`id="disputes"`, "Disputes and fairness", "re-review",
		`id="privacy-records"`, "Privacy and your records",
		`id="sessions"`,
		`id="support-boundaries"`,
	)
}

// TestMemberUX_PrivacyDashboardEnriched checks the E07 privacy dashboard's new
// membership visibility summary and account/privacy control links across states.
func TestMemberUX_PrivacyDashboardEnriched(t *testing.T) {
	w := newWorld(t)
	al := w.browser(t)
	al.login("alice@example.org")
	b := w.base()

	active := al.get(b + "/privacy")
	if active.Status != http.StatusOK {
		t.Fatalf("GET privacy = %d", active.Status)
	}
	checkStructure(t, active.URL, active)
	al.mustContain(active,
		"Your membership and visibility",
		"Membership status", "Active",
		"Display name", w.aliceM.DisplayName,
		"Member reference", memberRef(w.aliceM.ID),
		"What other members see", "never see your balance",
		"Your privacy and account controls",
		`href="`+b+`/audit"`,
		`href="/account/time-zone"`,
		`href="/account/security"`,
		`href="`+b+`/leave"`,
	)
	if strings.Contains(active.Body, "/erase-my-data") {
		t.Error("active member should not see erase-my-data link")
	}

	if err := w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "check"); err != nil {
		t.Fatal(err)
	}
	susp := al.get(b + "/privacy")
	checkStructure(t, susp.URL, susp)
	al.mustContain(susp, "Suspended (read-only)", `href="`+b+`/leave"`)
	if strings.Contains(susp.Body, "/erase-my-data") {
		t.Error("suspended member should not see erase-my-data link")
	}

	if err := w.env.Svc.RestoreMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "ok"); err != nil {
		t.Fatal(err)
	}
	testutil.Must(w.env.Svc.DepartMember(w.env.Ctx, w.alice, w.net.ID, service.DepartInput{Reason: "left"}))
	dep := al.get(b + "/privacy")
	checkStructure(t, dep.URL, dep)
	al.mustContain(dep, "Departed (closed membership)", `href="`+b+`/erase-my-data"`)
	if strings.Contains(dep.Body, `href="`+b+`/leave"`) {
		t.Error("departed member should not see Leave this network link")
	}
}

// TestMemberUX_RefusalCatalogueUX047 verifies that every newly catalogued
// service validation detail dispatches through messages.Text, keeps exact
// English wording, leaves near-misses literal, and works over HTTP.
func TestMemberUX_RefusalCatalogueUX047(t *testing.T) {
	cases := []struct {
		field, detail, key string
	}{
		{"title", "must not contain control or invisible formatting characters", "validation.detail.listing_control_chars"},
		{"description", "must not contain control or invisible formatting characters", "validation.detail.listing_control_chars"},
		{"listing", "at most 100 active listings per member; pause or archive some first", "validation.detail.listing_active_limit"},
		{"listing_id", "unknown listing", "validation.detail.trade_unknown_listing"},
		{"listing_id", "listing does not belong to the counterparty", "validation.detail.trade_listing_owner"},
		{"listing_id", "listing does not match the direction of the trade", "validation.detail.trade_listing_direction"},
		{"counterparty_id", "cannot trade with yourself", "validation.detail.trade_self"},
		{"amount", "must be greater than zero", "validation.detail.trade_amount_positive"},
	}

	// 1. Exact English wording matches service detail.
	for _, tc := range cases {
		if got := messages.Text(tc.key); got != tc.detail {
			t.Errorf("catalogue %s = %q, want %q", tc.key, got, tc.detail)
		}
		if got := fieldDetail(domain.FieldError{Field: tc.field, Detail: tc.detail}); got != tc.detail {
			t.Errorf("fieldDetail(%q, %q) = %q, want %q", tc.field, tc.detail, got, tc.detail)
		}
	}

	// 2. Prove dispatch goes through exactFieldDetailKeys -> messages.Text (not literal passthrough).
	const sentinelKey = "validation.detail.choice_required"
	sentinel := messages.Text(sentinelKey)
	orig := exactFieldDetailKeys
	copied := make(map[fieldDetailKey]string, len(orig))
	for k := range orig {
		copied[k] = sentinelKey
	}
	exactFieldDetailKeys = copied
	t.Cleanup(func() { exactFieldDetailKeys = orig })

	for _, tc := range cases {
		if got := fieldDetail(domain.FieldError{Field: tc.field, Detail: tc.detail}); got != sentinel {
			t.Errorf("fieldDetail(%q, %q) bypassed catalogue: got %q, want sentinel %q", tc.field, tc.detail, got, sentinel)
		}
		// Unrelated field or altered detail must remain literal.
		if got := fieldDetail(domain.FieldError{Field: "other_field", Detail: tc.detail}); got != tc.detail {
			t.Errorf("unrelated field translated: %q", got)
		}
		if got := fieldDetail(domain.FieldError{Field: tc.field, Detail: tc.detail + "!"}); got != tc.detail+"!" {
			t.Errorf("altered detail translated: %q", got)
		}
	}
	exactFieldDetailKeys = orig

	// 3. End-to-end HTTP refusal for invisible formatting character in listing title.
	w := newWorld(t)
	al := w.browser(t)
	al.login("alice@example.org")
	form := al.get(w.base() + "/listings/new")
	res := al.post(w.base()+"/listings/new", form, url.Values{
		"type":  {"offer"},
		"title": {"Bike\u200brepair"},
	})
	if res.Status != http.StatusUnprocessableEntity {
		t.Fatalf("listing control-char status = %d, want 422", res.Status)
	}
	al.mustContain(res,
		"Title: must not contain control or invisible formatting characters. Remove hidden or special characters and try again.",
		`id="e-title"`,
	)
}

// TestMemberUX_JoinWelcomeAndSEC005 checks onboarding welcome copy on join.html
// including escaped named welcomes and SEC-005 uniformity for unusable tokens.
func TestMemberUX_JoinWelcomeAndSEC005(t *testing.T) {
	w := newWorld(t)
	w.env.Person("newcomer@example.org")
	validTok, _ := testutil.Must2(w.env.Svc.CreateInvitation(w.env.Ctx, w.admin, w.net.ID, service.InviteInput{TTL: time.Hour}))
	expiredTok, _ := testutil.Must2(w.env.Svc.CreateInvitation(w.env.Ctx, w.admin, w.net.ID, service.InviteInput{TTL: time.Minute}))
	w.env.Clock.Advance(2 * time.Minute)

	b := w.browser(t)
	b.login("newcomer@example.org")
	pg := b.get("/join/" + validTok)
	if pg.Status != http.StatusOK {
		t.Fatalf("GET /join/valid = %d", pg.Status)
	}
	checkStructure(t, pg.URL, pg)
	b.mustContain(pg, "You are accepting an invitation to join a mutual-credit network.", `href="/help"`)

	// Expired token must never leak network name (SEC-005).
	exp := b.get("/join/" + expiredTok)
	if strings.Contains(exp.Body, w.net.Name) {
		t.Errorf("expired invitation page leaked network name %q", w.net.Name)
	}

	// Template renders named welcome safely escaped when NetworkName is provided.
	const evilName = `Co-op <script>alert(1)</script> & 100%`
	data := newJoinData("inv_test", nil)
	data.NetworkName = evilName
	var out bytes.Buffer
	if err := mustLoadTemplates()["join"].ExecuteTemplate(&out, "base", &page{Title: messages.Text("join.invitation.title"), D: data}); err != nil {
		t.Fatal(err)
	}
	body := out.String()
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("NetworkName in join welcome was not escaped")
	}
	if !strings.Contains(body, "You have been invited to join <strong>"+template.HTMLEscapeString(evilName)+"</strong>.") {
		t.Errorf("named welcome missing escaped network name: %s", html.UnescapeString(body))
	}
}

// TestMemberUX_MobileFirstCSSAndContrast verifies mobile ergonomics, touch
// target sizing, dark-mode support and absence of external stylesheet assets.
func TestMemberUX_MobileFirstCSSAndContrast(t *testing.T) {
	w := newWorld(t)
	css := w.browser(t).get("/static/style.css")
	if css.Status != http.StatusOK {
		t.Fatalf("GET /static/style.css = %d", css.Status)
	}
	for _, want := range []string{
		"@media (prefers-color-scheme:dark)",
		"@media (max-width:40rem)",
		"overflow-wrap:break-word",
		"min-height:44px",
		".context-note",
		".toc",
		`url("/static/cdl-mark.svg")`,
	} {
		if !strings.Contains(css.Body, want) {
			t.Errorf("style.css missing %q", want)
		}
	}
	if strings.Contains(strings.ToLower(css.Body), "http://") || strings.Contains(strings.ToLower(css.Body), "https://") {
		t.Error("style.css must not load external resources")
	}
}
