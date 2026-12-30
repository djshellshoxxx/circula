package web

import (
	"bytes"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

var (
	sec014FormRe      = regexp.MustCompile(`(?is)<form\b([^>]*)>(.*?)</form>`)
	sec014ControlRe   = regexp.MustCompile(`(?is)<(input|textarea)\b([^>]*)>`)
	sec014LabelRe     = regexp.MustCompile(`(?is)<label\b[^>]*\bfor\s*=\s*(?:"([^"]+)"|'([^']+)')[^>]*>(.*?)</label>`)
	sec014IDOpenTagRe = regexp.MustCompile(`(?is)<([a-zA-Z0-9]+)\b[^>]*\bid\s*=\s*(?:"([^"]+)"|'([^']+)')[^>]*>`)
	sec014AttrRe      = regexp.MustCompile(`(?is)([a-zA-Z_:][a-zA-Z0-9_.:-]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+)))?`)
	sec014TagStripRe  = regexp.MustCompile(`(?s)<[^>]+>`)
)

func sec014ExtractIDTexts(src string) map[string]string {
	byID := map[string]string{}
	low := strings.ToLower(src)
	for _, m := range sec014IDOpenTagRe.FindAllStringSubmatchIndex(src, -1) {
		tag := strings.ToLower(src[m[2]:m[3]])
		id := ""
		if m[4] >= 0 {
			id = src[m[4]:m[5]]
		} else if m[6] >= 0 {
			id = src[m[6]:m[7]]
		}
		if id == "" {
			continue
		}
		end := strings.Index(low[m[1]:], "</"+tag+">")
		if end < 0 {
			continue
		}
		txt := strings.TrimSpace(sec014TagStripRe.ReplaceAllString(src[m[1]:m[1]+end], " "))
		if txt != "" {
			byID[id] = txt
		}
	}
	return byID
}

func sec014ParseAttrs(raw string) map[string]string {
	out := map[string]string{}
	for _, m := range sec014AttrRe.FindAllStringSubmatch(raw, -1) {
		k := strings.ToLower(m[1])
		v := m[2]
		if v == "" {
			v = m[3]
		}
		if v == "" {
			v = m[4]
		}
		out[k] = v
	}
	return out
}

func sec014HasOptionalIndicator(text string) bool {
	low := strings.ToLower(html.UnescapeString(text))
	for _, marker := range []string{
		"optional",
		"leave empty",
		"leave blank",
		"empty removes",
		"empty means",
		"needed only if",
		"required only if",
		"partly upheld only",
	} {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}

// sec014VerifyOptionalPostFields checks every POST form in rendered HTML and
// verifies that every non-required text/textarea/number/email/url/tel input
// carries an explicit optional indicator in its label or aria-describedby hint.
func sec014VerifyOptionalPostFields(t *testing.T, screen, body string) {
	t.Helper()
	labels := map[string]string{}
	for _, m := range sec014LabelRe.FindAllStringSubmatch(body, -1) {
		id := m[1]
		if id == "" {
			id = m[2]
		}
		txt := strings.TrimSpace(sec014TagStripRe.ReplaceAllString(m[3], " "))
		labels[id] = txt
	}
	byID := sec014ExtractIDTexts(body)

	for _, fm := range sec014FormRe.FindAllStringSubmatch(body, -1) {
		fAttrs := sec014ParseAttrs(fm[1])
		if !strings.EqualFold(fAttrs["method"], "post") {
			continue
		}
		inner := fm[2]
		for _, cm := range sec014ControlRe.FindAllStringSubmatch(inner, -1) {
			tag := strings.ToLower(cm[1])
			attrs := sec014ParseAttrs(cm[2])
			typ := strings.ToLower(attrs["type"])
			if tag == "input" {
				switch typ {
				case "hidden", "submit", "button", "reset", "checkbox", "radio":
					continue
				}
			}
			if _, isReq := attrs["required"]; isReq {
				continue
			}
			id := attrs["id"]
			lbl := labels[id]
			var hintParts []string
			for _, hid := range strings.Fields(attrs["aria-describedby"]) {
				if h := byID[hid]; h != "" {
					hintParts = append(hintParts, h)
				}
			}
			combined := lbl + " " + strings.Join(hintParts, " ")
			if !sec014HasOptionalIndicator(combined) {
				t.Errorf("%s: optional <%s name=%q id=%q> lacks explicit optional label or hint (label=%q hints=%q)",
					screen, tag, attrs["name"], id, lbl, strings.Join(hintParts, " | "))
			}
		}
	}
}

// SEC-014: every optional text, textarea, number or email input across POST
// forms explicitly marks itself optional (or catalogue equivalent) in its
// visible label or associated hint.
func TestSEC014OptionalFieldsAreMarkedOptional(t *testing.T) {
	tmpls := mustLoadTemplates()
	stamp := fmtTime(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	tx := &domain.Transaction{ID: "tx-1", PayerMemberID: "m1", PayeeMemberID: "m2", Amount: 100}

	pages := []struct {
		tmpl string
		p    *page
	}{
		{"listing_form", &page{Slug: "town", Dec: 2, Unit: "credits", V: map[string]string{"type": "offer"}}},
		{"listing_edit", &page{Slug: "town", Dec: 2, Unit: "credits", D: "l1", V: map[string]string{"type": "offer", "status": "active"}}},
		{"propose", &page{Slug: "town", Dec: 2, Unit: "credits", D: &proposeData{Members: []option{{"", "Choose"}, {"m2", "Bob"}}}}},
		{"time_zone", &page{D: &timeZoneData{Current: "UTC", Example: stamp}}},
		{"report_form", &page{Slug: "town", D: &reportFormData{Type: "listing", ID: "l1", Label: "Bike", Cats: reportCats}}},
		{"admin_reports", &page{Slug: "town", D: &reportsData{Filter: "open", Rows: []reportRow{{ID: "r1", Open: true, Reporter: "Bob", Created: stamp}}}}},
		{"leave", &page{Slug: "town", NetName: "Town", D: &service.DepartPreview{Rule: domain.DepartRetain}}},
		{"erase_confirm", &page{Slug: "town", D: &eraseData{Self: true}}},
		{"erase_confirm", &page{Slug: "town", D: &eraseData{MemberID: "m2", Name: "Bob", Self: false}}},
		{"admin_adjust", &page{Slug: "town", Dec: 2, Unit: "credits", D: &adjustData{Members: []option{{"", "Choose"}, {"m2", "Bob"}}}}},
		{"admin_announcements", &page{Slug: "town", D: &annAdminData{}}},
		{"admin_reverse", &page{Slug: "town", Dec: 2, Unit: "credits", D: &reverseForm{}}},
		{"admin_member_act", &page{Slug: "town", D: newMemberAct("limit", memberActions["limit"], &domain.Member{ID: "m2", DisplayName: "Bob"})}},
		{"admin_member_act", &page{Slug: "town", D: newMemberAct("remove", memberActions["remove"], &domain.Member{ID: "m2", DisplayName: "Bob"})}},
		{"admin_network", &page{Slug: "town", D: &networkData{MinNoticeDays: 30}}},
		{"admin_policy", &page{Slug: "town", Dec: 2, Unit: "credits", V: policyValues(domain.DefaultPolicy()), D: &policyPageData{Version: 1}}},
		{"dispute_view", &page{Slug: "town", Dec: 2, Unit: "credits", D: &disputeData{V: &service.DisputeView{Dispute: &domain.Dispute{ID: "d1"}, Tx: tx}, Decide: true, DecideReRev: true}}},
		{"setup", &page{D: true}},
		{"admin_invites", &page{Slug: "town", D: &invData{}}},
		{"challenges", &page{Slug: "town", D: &challengesPageData{Kinds: challengeKindOptions()}}},
		{"admin_challenges", &page{Slug: "town", D: &adminChallengesData{Open: []challengeRow{{ID: "c1", Kind: "Credit-limit reduction", Status: "Awaiting decision", MemberName: "Bob", Submitted: stamp, Eligible: true}}}}},
		{"governance_proposals", &page{Slug: "town", D: &govProposalsPageData{Filters: proposalStatusFilters(), Categories: proposalCategoryOptions(), CanSubmit: true}}},
		{"governance_proposal_detail", &page{Slug: "town", D: &govProposalDetailData{ID: "p1", Title: "Proposal", CategoryLabel: "Community rule", StatusLabel: "Submitted", RecOpts: proposalRecOptions(), DecisionOpts: proposalDecisionOptions(), CanReview: true, CanOpenObjection: true, CanObject: true, CanFinalize: true, CanWithdraw: true}}},
		{"governance_reviewers", &page{Slug: "town", D: &govReviewersPageData{CanNominate: true, NomineeOptions: []option{{"", "Choose"}, {"m2", "Bob"}}, IsDecider: true, RecusalTypes: recusalTargetTypeOptions(), Nominations: []nominationRow{{ID: "n1", NomineeName: "Bob", StatusLabel: "Objection period", CanObject: true}}}}},
		{"admin_delegations", &page{Slug: "town", D: &adminDelegationsData{CanManage: true, Members: []option{{"", "Choose"}, {"m2", "Bob"}}, Scopes: delegatedScopeOptions(), Rows: []delegationRow{{ID: "d1", MemberName: "Bob", ScopeLabel: "Audit observer", StatusLabel: "Active", Active: true, CanRevoke: true}}}}},
		{"admin_break_glass", &page{Slug: "town", D: &breakGlassPageData{Outcomes: reviewOutcomeOptions(), Rows: []breakGlassRow{{ID: "bg1", Operator: "op1", Status: "Closed", CanReview: true}}}}},
		{"rules", &page{Slug: "town", D: &rulesData{HasPending: true, PendingVersion: 2, CanObject: true, IsActiveMember: true, Objections: &policyObjectionSummaryVM{}}}},
		{"governance", &page{Slug: "town", D: &governanceData{MyDelegations: []myDelegationRow{{ID: "d1", ScopeLabel: "Audit observer", Reason: "observe", Expires: stamp}}}}},
		{"review_signals", &page{Slug: "town", D: &signalsData{Status: "open", Rows: []signalRow{{ID: "s1", Kind: "Many proposals", Text: "Signal", Raised: stamp, Open: true}}}}},
		{"register", &page{}},
		{"login", &page{}},
		{"recover", &page{}},
		{"password", &page{}},
	}

	for _, tc := range pages {
		t.Run(tc.tmpl, func(t *testing.T) {
			var out bytes.Buffer
			if err := tmpls[tc.tmpl].ExecuteTemplate(&out, "base", tc.p); err != nil {
				t.Fatalf("execute %s: %v", tc.tmpl, err)
			}
			sec014VerifyOptionalPostFields(t, tc.tmpl, out.String())
		})
	}
}

// SEC-014: submitting forms with optional fields left empty succeeds end-to-end.
func TestSEC014OptionalFieldsSubmitEmpty(t *testing.T) {
	w := newWorld(t)
	base := w.base()

	alice := w.browser(t)
	alice.login("alice@example.org")

	// Listing creation succeeds with empty description and price.
	lf := alice.get(base + "/listings/new")
	sec014VerifyOptionalPostFields(t, "GET "+base+"/listings/new", lf.Body)
	created := alice.post(base+"/listings/new", lf, url.Values{
		"type":        {"offer"},
		"title":       {"Garden help"},
		"description": {""},
		"price":       {""},
	})
	if created.Status != http.StatusOK || strings.Contains(created.Body, `id="error-summary"`) {
		t.Fatalf("listing with empty optional fields failed: %d", created.Status)
	}

	// Trade proposal succeeds with empty note.
	pf := alice.get(base + "/trades/new")
	sec014VerifyOptionalPostFields(t, "GET "+base+"/trades/new", pf.Body)
	rev := alice.post(base+"/trades/new", pf, url.Values{
		"step":            {"review"},
		"counterparty_id": {w.bobM.ID},
		"direction":       {"pay"},
		"amount":          {"1.00"},
		"note":            {""},
	})
	if rev.Status != http.StatusOK || strings.Contains(rev.Body, `id="error-summary"`) {
		t.Fatalf("trade review with empty note failed: %d", rev.Status)
	}

	// Time zone update succeeds with empty value (resets to UTC).
	tzf := alice.get("/account/time-zone")
	sec014VerifyOptionalPostFields(t, "GET /account/time-zone", tzf.Body)
	tzp := alice.post("/account/time-zone", tzf, url.Values{"time_zone": {""}})
	if tzp.Status != http.StatusOK || strings.Contains(tzp.Body, `id="error-summary"`) {
		t.Fatalf("time zone with empty value failed: %d", tzp.Status)
	}

	// Policy update succeeds with empty optional inactivity_days / notice_days / notice_reason.
	adm := w.browser(t)
	adm.login("admin@example.org")
	polf := adm.get(base + "/admin/policy")
	sec014VerifyOptionalPostFields(t, "GET "+base+"/admin/policy", polf.Body)
	polp := adm.post(base+"/admin/policy", polf, url.Values{
		"currency_name":                  {w.net.Policy.CurrencyName},
		"default_credit_limit":           {"500.00"},
		"max_tx_amount":                  {"500.00"},
		"signup_grant":                   {"0.00"},
		"proposal_expiry_days":           {"14"},
		"dispute_window_days":            {"30"},
		"limit_warning_days":             {"7"},
		"response_period_days":           {"7"},
		"re_review_window_days":          {"7"},
		"limit_warning_percent":          {"80"},
		"inactivity_days":                {""},
		"join_mode":                      {"invite"},
		"departure_rule":                 {"retain"},
		"activity_signals_form":          {"1"},
		"velocity_signal_proposals":      {"20"},
		"velocity_signal_window_minutes": {"60"},
		"reciprocal_signal_trades":       {"10"},
		"reciprocal_signal_window_days":  {"30"},
		"reason":                         {"routine review"},
		"notice_days":                    {""},
		"notice_reason":                  {""},
	})
	if polp.Status != http.StatusOK || strings.Contains(polp.Body, `id="error-summary"`) {
		t.Fatalf("policy update with empty optional fields failed: %d", polp.Status)
	}
}
