package web

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/econ"
	"github.com/djshellshoxxx/circula/internal/econapp"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func init() {
	sec004Reviewed["GET /n/{slug}/economics"] = sec004Route{Why: "read-only deterministic member economic standing and circulation view"}
	sec004Reviewed["GET /n/{slug}/sponsorship"] = sec004Route{Why: "read-only sponsorship credit donation form and debt eligibility view"}
	sec004Reviewed["GET /n/{slug}/admin/economics"] = sec004Route{Why: "read-only administrator economic parameters and promotional grant controls"}
}

// testSQLiteEconBridge connects internal/web tests to live SQLite-backed
// internal/econapp functions for full end-to-end verification.
type testSQLiteEconBridge struct {
	db *sql.DB
}

var _ EconWebBridge = (*testSQLiteEconBridge)(nil)

func testDiagnosticPolicy(cfg econapp.EconPolicyConfig) econ.EconomicStandingPolicy {
	ref := cfg.ReferenceTradeMinor
	if ref < 2 {
		ref = 1000
	}
	grad := cfg.GraduatedLimitMinor
	if grad < ref/2 {
		grad = ref
	}
	maxLim := cfg.MaxMemberLimitMinor
	if maxLim < grad {
		maxLim = grad
	}
	prob := econ.Owner20261216ProbationPolicy(cfg.PolicyVersion, ref, grad)
	prob.ProbationDays = cfg.ProbationDays
	prob.MaxMemberLimitMinor = maxLim
	prob.OptionalGuaranteesEnabled = false

	return econ.EconomicStandingPolicy{
		Probation:  prob,
		TrustLimit: econ.TrustLimitSchedule{Enabled: false},
		Trust: econ.TrustPolicy{
			Version:                cfg.PolicyVersion,
			MinEligibleTrades:      4,
			PriorPositive:          1,
			PriorTotal:             2,
			ReliabilityWeightBP:    5000,
			BreadthWeightBP:        2000,
			StandingWeightBP:       2000,
			SponsorshipWeightBP:    1000,
			MaxSponsorshipWeightBP: 2000,
			TargetDistinctPartners: 4,
			MaxSponsorshipUpliftBP: 5000,
			DisputePenaltyBP:       2000,
			ReversalPenaltyBP:      1000,
		},
		Sponsorship: econ.SponsorshipPolicy{
			Version: cfg.PolicyVersion,
			DegreeWeightsBP: econ.DegreeWeightsBP{
				Hop1:          2500,
				Hop2:          5000,
				Hop3Plus:      7500,
				AnonymousPool: 10000,
			},
			MinDistinctRecipients:        2,
			MaxSingleRecipientShareBP:    6000,
			RepeatPairDecayNum:           1,
			RepeatPairDecayDen:           2,
			MaxPairSponsorshipsPerWindow: 2,
			MaxCycleLength:               4,
			MinSponsorSettledTrades:      1,
			MinSponsorAccountDays:        0,
			AllowProbationarySponsor:     !cfg.ProbationEnabled,
			AllowProbationaryRecipient:   true,
			ListingParticipationWeightBP: 2000,
			PointsPerTrustBP:             1,
			MaxTrustUpliftBP:             1000,
		},
		Participation: econ.ParticipationPolicy{
			Activity: econ.ActivityPolicy{
				Version:              cfg.PolicyVersion,
				ListingWeight:        1,
				TradeWeight:          10,
				NewCounterpartyBonus: 5,
				UniqueItemBonus:      3,
				RepeatDecayNum:       1,
				RepeatDecayDen:       2,
				MaxRepeatsCounted:    2,
				MaxListingsCounted:   5,
			},
			StrictAggregateListingCap:        true,
			MinTradeValueMinor:               1,
			MinDistinctPartnersForActivation: 1,
			MinDistinctPartnersForGraduation: 2,
			DormancyWindowDays:               30,
			ReactivationCooldownDays:         60,
			TargetPartnersForFullDiversity:   4,
			TargetItemsForFullDiversity:      4,
			MinCohort:                        10,
		},
		Abuse: econ.AbusePolicy{
			Version:                   cfg.PolicyVersion,
			RollingWindowDays:         30,
			MinAccountAgeDays:         0,
			MinDistinctCounterparties: 1,
			MaxPairTradesPerWindow:    5,
			WashAmountToleranceBP:     500,
			MaxCycleLength:            5,
			MaxDustSplitTradesPerDay:  5,
			ListingSpamMinListings:    20,
			MaxInternalClusterRatioBP: 9000,
			CohortMaxAgeDays:          14,
		},
	}
}

func (b *testSQLiteEconBridge) GetConfig(ctx context.Context, networkID string) (econapp.EconPolicyConfig, error) {
	return econapp.GetEconPolicyConfig(ctx, b.db, networkID)
}

func (b *testSQLiteEconBridge) SetConfig(ctx context.Context, in econapp.SetEconPolicyConfigInput, now time.Time) (econapp.EconPolicyConfig, error) {
	return econapp.SetEconPolicyConfig(ctx, b.db, in, now)
}

func (b *testSQLiteEconBridge) Evaluate(ctx context.Context, networkID string, now time.Time) (*econapp.NetworkEconomicReport, error) {
	cfg, err := econapp.GetEconPolicyConfig(ctx, b.db, networkID)
	if err != nil {
		return nil, err
	}
	return econapp.EvaluateNetworkEconomics(ctx, b.db, networkID, testDiagnosticPolicy(cfg), now)
}

func (b *testSQLiteEconBridge) Reconcile(ctx context.Context, networkID string, now time.Time) (*econapp.ReconciliationReport, error) {
	rep, err := econapp.ReconcileNetworkEconomics(ctx, b.db, networkID, now)
	if err != nil {
		return nil, err
	}
	if econRep, evalErr := econapp.EvaluateNetworkEconomics(ctx, b.db, networkID, testDiagnosticPolicy(rep.Config), rep.CheckedAt); evalErr == nil {
		s := econRep.AbuseSummary
		rep.AbuseSummary = &s
	}
	return rep, nil
}

func (b *testSQLiteEconBridge) PostSponsorship(ctx context.Context, in econapp.SponsorshipDonationInput, now time.Time) (*econapp.SponsorshipDonationResult, error) {
	return econapp.PostSponsorshipDonation(ctx, b.db, in, now)
}

func (b *testSQLiteEconBridge) PostPromoGrant(ctx context.Context, in econapp.PromoGrantInput, now time.Time) (*econapp.PromoGrantResult, error) {
	return econapp.PostFundedPromoGrant(ctx, b.db, in, now)
}

func newEconWorld(t *testing.T) (*world, *testSQLiteEconBridge) {
	t.Helper()
	env := testutil.NewEnv(t)
	w := &world{env: env}
	w.admin = env.Person("admin@example.org")
	w.net, w.adminM = env.Network(w.admin, "town", func(p *domain.Policy) {
		p.DefaultCreditLimit = 50000 // 500.00
		p.MaxTxAmount = 1_000_000
	})
	w.alice, w.aliceM = env.Member(w.admin, w.net, "alice@example.org")
	w.bob, w.bobM = env.Member(w.admin, w.net, "bob@example.org")
	bridge := &testSQLiteEconBridge{db: env.Store.DB()}
	opts := Options{
		CSRFKey: []byte("0123456789abcdef0123456789abcdef"),
		Clock:   env.Clock,
		Econ:    bridge,
	}
	w.srv = httptest.NewServer(NewHandlerWith(env.Svc, opts))
	t.Cleanup(w.srv.Close)
	return w, bridge
}

func assertNoDisabledOrProhibited(t *testing.T, label string, p *pg) {
	t.Helper()
	checkPage(t, label, p)
	if probs := ux027CheckDisabledControls(p.Body); len(probs) > 0 {
		t.Errorf("%s has unexplained disabled control(s): %v", label, probs)
	}
	if hits := scanVIS001Violations(label, p.Body); len(hits) > 0 {
		t.Errorf("%s has VIS-001 violation(s): %v", label, hits)
	}
}

func TestAGEconWebNilBridgeDegradesCleanly(t *testing.T) {
	w := newWorld(t) // opts.Econ == nil
	b := w.base()

	alice := w.browser(t)
	alice.login("alice@example.org")

	// Member GET routes return 200 OK with clear notice and pass WCAG checks.
	for _, path := range []string{b + "/economics", b + "/sponsorship"} {
		pg := alice.get(path)
		if pg.Status != http.StatusOK {
			t.Fatalf("GET %s with nil bridge status = %d, want 200", path, pg.Status)
		}
		alice.mustContain(pg, "Economic engine not attached")
		assertNoDisabledOrProhibited(t, "nil-bridge "+path, pg)
	}

	// Non-admin GET /admin/economics returns 403 even with nil bridge.
	if pg := alice.get(b + "/admin/economics"); pg.Status != http.StatusForbidden {
		t.Fatalf("member GET /admin/economics status = %d, want 403", pg.Status)
	}

	// Admin GET /admin/economics returns 200 OK with clear notice.
	adm := w.browser(t)
	adm.login("admin@example.org")
	admPage := adm.get(b + "/admin/economics")
	if admPage.Status != http.StatusOK {
		t.Fatalf("admin GET /admin/economics with nil bridge status = %d, want 200", admPage.Status)
	}
	adm.mustContain(admPage, "Economic engine not attached")
	assertNoDisabledOrProhibited(t, "nil-bridge admin economics", admPage)

	// Every POST route returns 503 Service Unavailable when Econ == nil (with valid CSRF).
	homeAlice := alice.get(b)
	if pg := alice.post(b+"/sponsorship", homeAlice, url.Values{
		"recipient_member_id": {w.bobM.ID},
		"amount":              {"10.00"},
	}); pg.Status != http.StatusServiceUnavailable {
		t.Fatalf("POST /sponsorship with nil bridge status = %d, want 503", pg.Status)
	}

	homeAdm := adm.get(b)
	if pg := adm.post(b+"/admin/economics/policy", homeAdm, url.Values{
		"sponsorship_enabled": {"1"},
		"reason":              {"enable"},
	}); pg.Status != http.StatusServiceUnavailable {
		t.Fatalf("POST /admin/economics/policy with nil bridge status = %d, want 503", pg.Status)
	}
	if pg := adm.post(b+"/admin/economics/promo-grant", homeAdm, url.Values{
		"member_id": {w.aliceM.ID},
		"amount":    {"5.00"},
		"reason":    {"grant"},
	}); pg.Status != http.StatusServiceUnavailable {
		t.Fatalf("POST /admin/economics/promo-grant with nil bridge status = %d, want 503", pg.Status)
	}

	// Suspended member can view GET pages (200) but POST /sponsorship returns 403.
	if err := w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID, "paused for review"); err != nil {
		t.Fatal(err)
	}
	bob := w.browser(t)
	bob.login("bob@example.org")
	if pg := bob.get(b + "/economics"); pg.Status != http.StatusOK {
		t.Fatalf("suspended GET /economics status = %d, want 200", pg.Status)
	}
	if pg := bob.get(b + "/sponsorship"); pg.Status != http.StatusOK {
		t.Fatalf("suspended GET /sponsorship status = %d, want 200", pg.Status)
	}
	bobHome := bob.get(b)
	if pg := bob.post(b+"/sponsorship", bobHome, url.Values{
		"recipient_member_id": {w.aliceM.ID},
		"amount":              {"5.00"},
	}); pg.Status != http.StatusForbidden {
		t.Fatalf("suspended POST /sponsorship status = %d, want 403", pg.Status)
	}
}

func TestAGEconWebCSRFAndAdminEnforcement(t *testing.T) {
	w, _ := newEconWorld(t)
	b := w.base()

	// Anonymous user is redirected to /login (no redirect client).
	anonClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, path := range []string{b + "/economics", b + "/sponsorship", b + "/admin/economics"} {
		resp, err := anonClient.Get(w.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), "/login") {
			t.Fatalf("anon GET %s got %d %q, want 303 to /login", path, resp.StatusCode, resp.Header.Get("Location"))
		}
	}

	alice := w.browser(t)
	alice.login("alice@example.org")
	adm := w.browser(t)
	adm.login("admin@example.org")

	// Missing CSRF token on every POST returns 403 Forbidden.
	for _, tc := range []struct {
		br   *browser
		path string
		vals url.Values
	}{
		{alice, b + "/sponsorship", url.Values{"recipient_member_id": {w.bobM.ID}, "amount": {"10.00"}}},
		{adm, b + "/admin/economics/policy", url.Values{"sponsorship_enabled": {"1"}, "reason": {"enable"}}},
		{adm, b + "/admin/economics/promo-grant", url.Values{"member_id": {w.aliceM.ID}, "amount": {"10.00"}, "reason": {"grant"}}},
	} {
		// Pass nil `from` and wrong csrf token to prove CSRF middleware rejects it.
		tc.vals.Set("csrf", "invalid-token")
		pg := tc.br.post(tc.path, nil, tc.vals)
		if pg.Status != http.StatusForbidden {
			t.Fatalf("POST %s with bad CSRF status = %d, want 403", tc.path, pg.Status)
		}
	}

	// Non-admin member cannot access GET or POST /admin/economics* even with valid CSRF.
	alicePage := alice.get(b + "/economics")
	if pg := alice.get(b + "/admin/economics"); pg.Status != http.StatusForbidden {
		t.Fatalf("non-admin GET /admin/economics status = %d, want 403", pg.Status)
	}
	if pg := alice.post(b+"/admin/economics/policy", alicePage, url.Values{
		"sponsorship_enabled": {"1"},
		"reason":              {"unauthorized attempt"},
	}); pg.Status != http.StatusForbidden {
		t.Fatalf("non-admin POST /admin/economics/policy status = %d, want 403", pg.Status)
	}
	if pg := alice.post(b+"/admin/economics/promo-grant", alicePage, url.Values{
		"member_id": {w.bobM.ID},
		"amount":    {"10.00"},
		"reason":    {"unauthorized grant"},
	}); pg.Status != http.StatusForbidden {
		t.Fatalf("non-admin POST /admin/economics/promo-grant status = %d, want 403", pg.Status)
	}
}

func TestAGEconWebLiveSQLiteEndToEnd(t *testing.T) {
	w, bridge := newEconWorld(t)
	b := w.base()

	// Seed deterministic trade: Bob pays Alice 120.00 -> Bob = -12000 (in debt), Alice = +12000.
	w.env.Clock.Advance(time.Hour)
	w.env.Trade(w.net.ID, w.bob, w.alice, w.bobM, w.aliceM, 12000)

	// Add Carol so we can also test cycle tainting later.
	carolAct, carolM := w.env.Member(w.admin, w.net, "carol@example.org")

	alice := w.browser(t)
	alice.login("alice@example.org")
	adm := w.browser(t)
	adm.login("admin@example.org")

	// 1. Read-only GET checks with live bridge attached (confirm DB fingerprint unchanged).
	db := w.env.Store.DB()
	beforeSnap := sec004Snapshot(t, db)
	w.env.Clock.Advance(2 * time.Minute)
	econPg := alice.get(b + "/economics")
	if econPg.Status != http.StatusOK {
		t.Fatalf("GET /economics status = %d", econPg.Status)
	}
	alice.mustContain(econPg, "Your Economic Standing", "Economic Trust Score", "ABU-001", "Disabled (default-off)", "30 days", "0.5x")
	assertNoDisabledOrProhibited(t, "live /economics", econPg)

	sponPg := alice.get(b + "/sponsorship")
	if sponPg.Status != http.StatusOK {
		t.Fatalf("GET /sponsorship status = %d", sponPg.Status)
	}
	alice.mustContain(sponPg, "Sponsorship Credit", "Disabled (default-off)", "bob", "120.00", "Anonymous debt pool")
	assertNoDisabledOrProhibited(t, "live /sponsorship default-off", sponPg)

	admPg := adm.get(b + "/admin/economics")
	if admPg.Status != http.StatusOK {
		t.Fatalf("GET /admin/economics status = %d", admPg.Status)
	}
	adm.mustContain(admPg, "Current Economic Policy Posture", "Reconciliation and Conservation Status", "Verified (zero-sum)", "Disburse Funded Promotional Grant")
	assertNoDisabledOrProhibited(t, "live /admin/economics default-off", admPg)

	if diff := beforeSnap.diff(sec004Snapshot(t, db)); len(diff) != 0 {
		t.Fatalf("GET economic routes mutated database: %v", diff)
	}

	// 2. Default-off enforcement: Alice's sponsorship attempt is refused cleanly with 409.
	refusedDisabled := alice.post(b+"/sponsorship", sponPg, url.Values{
		"recipient_member_id": {w.bobM.ID},
		"amount":              {"40.00"},
		"reason":              {"help neighbor"},
	})
	if refusedDisabled.Status != http.StatusConflict {
		t.Fatalf("POST /sponsorship while disabled status = %d, want 409", refusedDisabled.Status)
	}
	alice.mustContain(refusedDisabled, "currently disabled by this network")
	assertNoDisabledOrProhibited(t, "sponsorship disabled refusal", refusedDisabled)

	// 3. Admin policy guardrails: empty reason refused (400); guarantees without override refused (400).
	noReason := adm.post(b+"/admin/economics/policy", admPg, url.Values{
		"sponsorship_enabled": {"1"},
		"reason":              {""},
	})
	if noReason.Status != http.StatusBadRequest {
		t.Fatalf("POST policy without reason status = %d, want 400", noReason.Status)
	}
	adm.mustContain(noReason, "documented reason")
	assertNoDisabledOrProhibited(t, "policy missing reason", noReason)

	guarBlocked := adm.post(b+"/admin/economics/policy", admPg, url.Values{
		"guarantees_enabled": {"1"},
		"reason":             {"try enabling guarantees without override"},
	})
	if guarBlocked.Status != http.StatusBadRequest {
		t.Fatalf("POST policy guarantees without override status = %d, want 400", guarBlocked.Status)
	}
	adm.mustContain(guarBlocked, "governance override")
	assertNoDisabledOrProhibited(t, "policy guarantees blocked", guarBlocked)

	// 4. Admin enables Sponsorship Credit, 30-day Probation (0.5x reference_trade), and 50.00 promo budget.
	w.env.Clock.Advance(time.Hour)
	enabledPg := adm.post(b+"/admin/economics/policy", admPg, url.Values{
		"sponsorship_enabled": {"1"},
		"probation_enabled":   {"1"},
		"reference_trade":     {"100.00"},
		"probation_days":      {"30"},
		"graduated_limit":     {"500.00"},
		"max_member_limit":    {"1000.00"},
		"promo_budget":        {"50.00"},
		"policy_version":      {"v1"},
		"reason":              {"Pilot activation for community sponsorship and promotional grants"},
	})
	if enabledPg.Status != http.StatusOK || enabledPg.URL != b+"/admin/economics" {
		t.Fatalf("POST policy enable failed: status=%d url=%s", enabledPg.Status, enabledPg.URL)
	}
	adm.mustContain(enabledPg, "Economic policy updated", "Sponsorship Credit enabled", "Probation enabled (30 days)", "Guarantees disabled")
	assertNoDisabledOrProhibited(t, "admin economics after policy enable", enabledPg)

	// 5. Debt-only Sponsorship Credit validations and live settlement.
	sponEnabledPg := alice.get(b + "/sponsorship")
	assertNoDisabledOrProhibited(t, "sponsorship enabled form", sponEnabledPg)

	// Non-positive amount -> 400.
	badAmt := alice.post(b+"/sponsorship", sponEnabledPg, url.Values{
		"recipient_member_id": {w.bobM.ID},
		"amount":              {"0.00"},
	})
	if badAmt.Status != http.StatusBadRequest {
		t.Fatalf("non-positive sponsorship status = %d, want 400", badAmt.Status)
	}
	assertNoDisabledOrProhibited(t, "sponsorship zero amount", badAmt)

	// Self-sponsorship -> 400.
	selfSpon := alice.post(b+"/sponsorship", sponEnabledPg, url.Values{
		"recipient_member_id": {w.aliceM.ID},
		"amount":              {"10.00"},
	})
	if selfSpon.Status != http.StatusBadRequest {
		t.Fatalf("self-sponsorship status = %d, want 400", selfSpon.Status)
	}
	assertNoDisabledOrProhibited(t, "self-sponsorship", selfSpon)

	// Exceeds Bob's debt ceiling (150.00 > 120.00) -> 409 debt-only refusal.
	overDebt := alice.post(b+"/sponsorship", sponEnabledPg, url.Values{
		"recipient_member_id": {w.bobM.ID},
		"amount":              {"150.00"},
		"reason":              {"too large"},
	})
	if overDebt.Status != http.StatusConflict {
		t.Fatalf("over-debt sponsorship status = %d, want 409", overDebt.Status)
	}
	alice.mustContain(overDebt, "exceeds the recipient's current debt ceiling")
	assertNoDisabledOrProhibited(t, "over-debt refusal", overDebt)

	// Valid direct sponsorship: Alice donates 40.00 toward Bob's 120.00 debt -> Bob becomes -80.00.
	w.env.Clock.Advance(time.Hour)
	sponOK := alice.post(b+"/sponsorship", sponEnabledPg, url.Values{
		"recipient_member_id": {w.bobM.ID},
		"amount":              {"40.00"},
		"reason":              {"Community support"},
	})
	if sponOK.Status != http.StatusOK || sponOK.URL != b+"/sponsorship" {
		t.Fatalf("valid sponsorship failed: status=%d url=%s", sponOK.Status, sponOK.URL)
	}
	alice.mustContain(sponOK, "Sponsorship Credit posted", "40.00", "80.00", "Direct trade partner (hop 1)", "cycle-tainted: no", "points awarded: 0")
	assertNoDisabledOrProhibited(t, "after valid direct sponsorship", sponOK)

	// Valid anonymous debt pool donation: Alice donates 30.00 -> Bob goes -80.00 -> -50.00, no recipient name in flash!
	w.env.Clock.Advance(time.Hour)
	sponPool := alice.post(b+"/sponsorship", sponOK, url.Values{
		"recipient_member_id": {"anonymous_pool"},
		"amount":              {"30.00"},
		"reason":              {"Anonymous pool contribution"},
	})
	if sponPool.Status != http.StatusOK || sponPool.URL != b+"/sponsorship" {
		t.Fatalf("anonymous pool sponsorship failed: status=%d url=%s", sponPool.Status, sponPool.URL)
	}
	alice.mustContain(sponPool, "anonymous debt pool", "30.00", "Anonymous debt pool", "cycle-tainted: no")
	// Verify flash div itself does not leak Bob's member ID or display name.
	if flashStart := strings.Index(sponPool.Body, `id="flash"`); flashStart >= 0 {
		flashEnd := strings.Index(sponPool.Body[flashStart:], "</div>")
		if flashEnd > 0 {
			flashHTML := sponPool.Body[flashStart : flashStart+flashEnd]
			if strings.Contains(strings.ToLower(flashHTML), "bob") || strings.Contains(flashHTML, w.bobM.ID) {
				t.Errorf("anonymous pool flash leaked recipient identity: %s", flashHTML)
			}
		}
	}

	// Verify balances: Alice = +5000, Bob = -5000.
	bobBal, err := w.env.Svc.GetBalance(w.env.Ctx, w.bob, w.net.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bobBal.Balance != -5000 {
		t.Fatalf("bob balance after sponsorships = %d, want -5000", bobBal.Balance)
	}

	// Reciprocal cycle-tainting check: trade so Alice has debt (-20.00) and Bob has positive balance (+20.00), then Bob sponsors Alice.
	w.env.Clock.Advance(time.Hour)
	w.env.Trade(w.net.ID, w.alice, carolAct, w.aliceM, carolM, 7000) // Alice: +5000 - 7000 = -2000; Carol: +7000
	w.env.Trade(w.net.ID, carolAct, w.bob, carolM, w.bobM, 7000)     // Carol: 0; Bob: -5000 + 7000 = +2000
	bobBr := w.browser(t)
	bobBr.login("bob@example.org")
	bobSponPg := bobBr.get(b + "/sponsorship")
	bobRecip := bobBr.post(b+"/sponsorship", bobSponPg, url.Values{
		"recipient_member_id": {w.aliceM.ID},
		"amount":              {"10.00"},
		"reason":              {"reciprocal donation"},
	})
	if bobRecip.Status != http.StatusOK || bobRecip.URL != b+"/sponsorship" {
		t.Fatalf("reciprocal sponsorship failed: status=%d url=%s", bobRecip.Status, bobRecip.URL)
	}
	bobBr.mustContain(bobRecip, "cycle-tainted: yes (reciprocal pair)", "points awarded: 0")

	// 6. Funded Promotional Grant: probation gating (<30 days refused) -> graduation (>30 days) -> budget conservation!
	admRefresh := adm.get(b + "/admin/economics")
	// Bob is still inside 30-day probation -> refused with 409!
	probDenied := adm.post(b+"/admin/economics/promo-grant", admRefresh, url.Values{
		"member_id":      {w.bobM.ID},
		"amount":         {"20.00"},
		"budget_ceiling": {"30.00"},
		"reason":         {"Early grant attempt during probation"},
	})
	if probDenied.Status != http.StatusConflict {
		t.Fatalf("promo grant during 30-day probation status = %d, want 409", probDenied.Status)
	}
	adm.mustContain(probDenied, "probation period")
	assertNoDisabledOrProhibited(t, "promo grant probation refusal", probDenied)

	// Missing grant reason -> 400 with link to #f-grant_reason.
	missingGrantReason := adm.post(b+"/admin/economics/promo-grant", admRefresh, url.Values{
		"member_id":      {w.bobM.ID},
		"amount":         {"10.00"},
		"budget_ceiling": {"30.00"},
		"reason":         {""},
	})
	if missingGrantReason.Status != http.StatusBadRequest {
		t.Fatalf("promo grant without reason status = %d, want 400", missingGrantReason.Status)
	}
	adm.mustContain(missingGrantReason, `href="#f-grant_reason"`)
	assertNoDisabledOrProhibited(t, "promo grant missing reason", missingGrantReason)

	// Advance clock by 31 days on the deterministic fake clock so Bob graduates past 30-day probation!
	// Sessions expire over a 31-day jump, so re-sign in cleanly.
	w.env.Clock.Advance(31 * 24 * time.Hour)
	adm.login("admin@example.org")
	admGrad := adm.get(b + "/admin/economics")

	// Exceeding network promotional budget (60.00 > 50.00) -> 409 refused!
	overBudget := adm.post(b+"/admin/economics/promo-grant", admGrad, url.Values{
		"member_id":      {w.bobM.ID},
		"amount":         {"60.00"},
		"budget_ceiling": {"60.00"},
		"reason":         {"Over-budget grant attempt"},
	})
	if overBudget.Status != http.StatusConflict {
		t.Fatalf("promo grant exceeding network budget status = %d, want 409 (url=%s)", overBudget.Status, overBudget.URL)
	}
	adm.mustContain(overBudget, "exceeds the network's configured promotional budget")
	assertNoDisabledOrProhibited(t, "promo grant over budget", overBudget)

	// Valid funded promo grant of 20.00 to graduated Bob with 30.00 per-member ceiling -> succeeds!
	grantOK := adm.post(b+"/admin/economics/promo-grant", admGrad, url.Values{
		"member_id":      {w.bobM.ID},
		"amount":         {"20.00"},
		"budget_ceiling": {"30.00"},
		"reason":         {"Graduated contributor grant"},
	})
	if grantOK.Status != http.StatusOK || grantOK.URL != b+"/admin/economics" {
		t.Fatalf("valid promo grant failed: status=%d url=%s", grantOK.Status, grantOK.URL)
	}
	adm.mustContain(grantOK, "Funded promotional grant disbursed", "20.00", "30.00")
	assertNoDisabledOrProhibited(t, "admin economics after promo grant", grantOK)

	// Second grant exceeding per-member ceiling (20 + 15 > 30) -> 409 refused!
	overMemberCap := adm.post(b+"/admin/economics/promo-grant", grantOK, url.Values{
		"member_id":      {w.bobM.ID},
		"amount":         {"15.00"},
		"budget_ceiling": {"30.00"},
		"reason":         {"Exceeds per-member cap"},
	})
	if overMemberCap.Status != http.StatusConflict {
		t.Fatalf("promo grant exceeding per-member cap status = %d, want 409", overMemberCap.Status)
	}
	assertNoDisabledOrProhibited(t, "promo grant over per-member cap", overMemberCap)

	// Final ledger + economic reconciliation checks.
	rec, err := bridge.Reconcile(w.env.Ctx, w.net.ID, w.env.Clock.Now().UTC())
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if !rec.OK || !rec.ZeroSumOK {
		t.Fatalf("Reconcile failed: OK=%v ZeroSumOK=%v findings=%v", rec.OK, rec.ZeroSumOK, rec.Findings)
	}
	if rec.SponsorshipCount != 3 || rec.SponsorshipTotalMinor != 8000 || rec.SponsorshipTainted != 1 {
		t.Fatalf("unexpected sponsorship reconciliation totals: %+v", rec)
	}
	if rec.PromoGrantCount != 1 || rec.PromoGrantSpentMinor != 2000 || rec.PromoBudgetRemainMinor != 3000 {
		t.Fatalf("unexpected promo grant reconciliation totals: %+v", rec)
	}
	if rep, err := w.env.Svc.VerifyLedger(w.env.Ctx, w.admin, w.net.ID); err != nil || !rep.OK {
		t.Fatalf("VerifyLedger failed: err=%v rep=%+v", err, rep)
	}

	// Member economics view after graduation and activity passes all checks.
	alice.login("alice@example.org")
	finalEcon := alice.get(b + "/economics")
	if finalEcon.Status != http.StatusOK {
		t.Fatalf("final GET /economics status = %d", finalEcon.Status)
	}
	alice.mustContain(finalEcon, "Graduated", "Exact zero-sum verified")
	assertNoDisabledOrProhibited(t, "final /economics", finalEcon)
}
