package messages

import (
	"bytes"
	"html/template"
	"strings"
	"testing"
)

// UX-047: plural selection and English number formatting belong to the
// catalogue, including zero, exact singular, and grouped large counts.
func TestOverviewMessages(t *testing.T) {
	for _, tc := range []struct {
		key  string
		args []any
		want string
	}{
		{"overview.pending", []any{0}, "0 membership requests are waiting"},
		{"overview.pending", []any{1}, "1 membership request is waiting"},
		{"overview.pending", []any{1000}, "1,000 membership requests are waiting"},
		{"overview.stale", []any{1, 48}, "1 open proposal has waited at least 48 hours for an answer"},
		{"overview.stale", []any{2, 72}, "2 open proposals have waited at least 72 hours for an answer"},
		{"overview.disputes", []any{1}, "1 dispute is open or under review"},
		{"overview.disputes", []any{0}, "0 disputes are open or under review"},
		{"overview.posting", []any{1}, "1 dispute is decided but the reversal is not yet posted"},
		{"overview.posting", []any{2}, "2 disputes are decided but the reversal is not yet posted"},
		{"overview.limit", []any{1}, "1 active member is at or beyond their credit limit"},
		{"overview.limit", []any{2}, "2 active members are at or beyond their credit limit"},
		{"overview.invites", []any{1, 72}, "1 invitation ends within 72 hours"},
		{"overview.invites", []any{2, 48}, "2 invitations end within 48 hours"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			t.Parallel()
			if got := Text(tc.key, tc.args...); got != tc.want+"." {
				t.Fatalf("got %q, want %q", got, tc.want+".")
			}
		})
	}
}

// SEC-026 / UX-047: activity signal sentences select the plural on the count,
// reorder their arguments, group large numbers and keep names as plain text.
func TestSEC026SignalMessages(t *testing.T) {
	for _, tc := range []struct {
		key  string
		args []any
		want string
	}{
		{"signals.velocity", []any{21, "Ana", 60, 20}, "Ana made 21 trade proposals within a 60-minute window, above the review threshold of 20."},
		{"signals.velocity", []any{1, "Ana", 1, 0}, "Ana made 1 trade proposal within a 1-minute window, above the review threshold of 0."},
		{"signals.velocity", []any{1001, "<b>Zoë</b>", 10080, 1000}, "<b>Zoë</b> made 1,001 trade proposals within a 10,080-minute window, above the review threshold of 1,000."},
		{"signals.reciprocal", []any{11, "Ana", "Ben", 30, 10}, "Ana and Ben completed 11 trades with each other, in both directions, within a 30-day window, above the review threshold of 10."},
		{"signals.settings", []any{20, 60, 10, 30}, "This network raises a signal when the trade proposals one member makes within a 60-minute window exceed 20, or when the trades two members complete with each other, in both directions, within a 30-day window exceed 10."},
	} {
		if got := Text(tc.key, tc.args...); got != tc.want {
			t.Errorf("%s%v = %q, want %q", tc.key, tc.args, got, tc.want)
		}
	}
}

// UX-047: catalogue interpolation preserves exact amounts, Unicode names and
// literal percent signs; the result remains subject to HTML escaping.
func TestProposalMessageIsPlainText(t *testing.T) {
	got := Text("queue.party_proposal", "<img src=x>", "Zoë 100%", "90071992547409.93", "credits")
	if got != "<img src=x> proposes to pay Zoë 100% 90071992547409.93 credits" {
		t.Fatal(got)
	}
	var b bytes.Buffer
	if err := template.Must(template.New("test").Parse("{{.}}")).Execute(&b, got); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "<img") || !strings.Contains(b.String(), "&lt;img") {
		t.Fatal("message crossed the HTML escaping boundary")
	}
	t.Run("currency unit inflection stays catalogue plain text", func(t *testing.T) {
		for _, name := range []string{"Credit", "Zoë 100% $&", "<img src=x>", "9007199254740993"} {
			got := Text("unit.plural", name)
			if got != name+"s" {
				t.Fatalf("unit %q: got %q", name, got)
			}
			var escaped bytes.Buffer
			if err := template.Must(template.New("unit").Parse("{{.}}")).Execute(&escaped, got); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(escaped.String(), "<img") {
				t.Fatal("unit crossed the HTML escaping boundary")
			}
		}
	})
}

func TestUnknownMessageFailsVisibly(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("unknown key was silently printed")
		}
	}()
	Text("missing.message")
}

func TestEveryCatalogueEntryFormats(t *testing.T) {
	for key, e := range keys {
		var args []any
		switch key {
		case "inbox.platform_suspension.body":
			args = []any{"Security incident", "operator reason"}
		case "inbox.dated.policy", "inbox.dated.dispute_response", "inbox.dated.dispute_decision":
			args = []any{"1 Nov 2026"}
		case "inbox.dated.closure":
			args = []any{30, "1 Nov 2026", "membership vote"}
		case "date.short", "date.time":
			args = []any{"first", "second", "third"}
		case "dashboard.meter_percentage":
			args = []any{85}
		case "unit.plural":
			args = []any{"Credit"}
		case "notice.credit_limit_used":
			args = []any{"90071992547409.93", "90071992547409.94", "90"}
		case "error.fallback.reference", "error.reference", "help.balance.credit", "help.balance.debt", "help.balance.level",
			"notice.membership_pending.body", "notice.frozen", "histbal.hint", "histbal.field_error", "histbal.at_utc", "histbal.reason.format":
			args = []any{"example"}
		case "balance.amount", "balance.spoken_credit", "balance.spoken_debt", "balance.limit_used":
			args = []any{"12.50", "credits"}
		case "notice.closing_date", "balance.spoken_level", "status.waiting_other", "reversal.ledger", "row.ledger", "join.network.title", "join.network.invite_only", "join.flash.joined", "join.terms.heading":
			args = []any{"example"}
		case "setup.amount.invalid":
			args = []any{2, "Default credit limit", "12.50"}
		case "freshness.snapshot", "freshness.offline", "freshness.history", "session_warning.extendable", "session_warning.fixed":
			args = []any{"example"}
		case "auth.login.create_prompt", "auth.login.recovery_prompt", "auth.enrol.already_on", "auth.enrol.uri_note", "auth.register.have_account", "security.mfa.state", "about.title":
			args = []any{"example"}
		case "auth.codes.remaining":
			args = []any{1000, "1,000"}
		case "auth.codes.count":
			args = []any{1000}
		case "validation.detail.length_range", "validation.detail.range", "validation.detail.no_rule_or_range":
			args = []any{"1", "8"}
		case "validation.detail.disabled_or_to", "validation.detail.no_wait_or_to":
			args = []any{"90"}
		case "time_zone.display":
			args = []any{"19 Nov 2026, 17:30 IST", "Asia/Kolkata"}
		case "terms.accepted_flash", "terms.accept_version", "terms.accepted_version", "terms.admin.published_flash",
			"rules.terms_link", "rules.version", "rules.announced", "rules.reason", "rules.shorter_notice",
			"leave.left", "leave.intro", "leave.balance_settle", "leave.balance_retain", "leave.download_explanation", "leave.confirm":
			args = []any{"1000"}
		case "terms.published", "terms.admin.current", "rules.announced_scheduled", "rules.in_force", "rules.initial_value":
			args = []any{"1000", "example"}
		case "rules.change":
			args = []any{"Default credit limit", "90071992547409.93", "0.00"}
		case "rules.announced_scheduled_notice":
			args = []any{14, "announced", "effective"}
		case "inbox.dispute_opened", "inbox.dispute_response", "inbox.mark_read_named", "report.target_listing", "report.target_member",
			"report.target_transaction", "report.related_disputes_for", "report.review_reference",
			"report.subject", "report.reported_by", "report.mark_handled_named", "report.handling_note":
			args = []any{"example"}
		case "onboarding.networks.balance", "onboarding.networks.role":
			args = []any{"example"}
		case "inbox.unread_count", "rules.quantity":
			args = []any{1000}
		case "admin.check.summary":
			args = []any{1000, "9223372036854775807"}
		case "admin.announcements.starts", "admin.announcements.since", "admin.break_glass.closed_with_reason":
			args = []any{"example", "example"}
		case "admin.announcements.delete_named", "overview.frozen", "overview.frozen_reason", "overview.counted",
			"overview.manage_members", "overview.manage_invitations", "overview.manage_policy", "overview.manage_terms",
			"overview.manage_adjust", "overview.manage_reverse", "overview.manage_announcements", "overview.manage_pending",
			"overview.manage_network", "overview.manage_operator", "overview.manage_reports", "overview.manage_support", "queue.empty":
			args = []any{"example"}
		case "queue.explanation":
			args = []any{48, "example"}
		case "admin.policy.current":
			args = []any{"1000", 2}
		case "admin.policy.recent_version", "admin.policy.latest_heading":
			args = []any{1000}
		case "admin.policy.scheduled":
			args = []any{"1000", "announced", "effective"}
		case "admin.policy.amount_invalid":
			args = []any{2, "Largest single trade", "90071992547409.93"}
		case "admin.policy.amount_hint", "admin.policy.grant_hint", "admin.member_action.amount_hint", "listing.price_hint_new", "listing.price_hint_edit":
			args = []any{2, "credits"}
		case "admin.policy.notice", "admin.policy.integer_invalid",
			"admin.network.confirm_invalid", "admin.network.category", "admin.network.closed_history_until",
			"admin.network.checksum", "admin.network.export_explanation", "admin.network.review_explanation":
			args = []any{"example"}
		case "admin.network.suspension", "admin.network.closing":
			args = []any{"example", "example"}
		case "admin.network.count":
			args = []any{1000}
		case "admin.network.proposals", "admin.network.nonzero":
			args = []any{1000, "1,000"}
		case "health.counted":
			args = []any{"example"}
		case "health.exposure.near_limit", "health.capacity.mid":
			args = []any{90, 10}
		case "health.capacity.low", "health.capacity.high", "health.circulation.window", "health.circulation.members", "health.circulation.empty", "health.circulation.reversed":
			args = []any{50}
		case "health.circulation.summary":
			args = []any{1000, "1.00 credit"}
		case "report.about":
			args = []any{"Looks like a scam", "listing", "Bike repair"}
		case "reversal.by":
			args = []any{"ledger reference 12345", "12.50", "credits"}
		case "queue.party_proposal":
			args = []any{"Ana", "Ben", "1.00", "credit"}
		case "common.title.public":
			args = []any{"History"}
		case "common.title.network":
			args = []any{"History", "North"}
		case "common.unread", "common.new", "security.notices.unseen":
			args = []any{1000}
		case "overview.stale", "overview.invites":
			args = []any{2, 48}
		case "signals.settings":
			args = []any{20, 60, 10, 30}
		case "signals.resolution":
			args = []any{"Ana", "No action needed", "Checked the trades"}
		case "signals.retention":
			args = []any{90}
		case "signals.velocity":
			args = []any{21, "Ana", 60, 20}
		case "signals.reciprocal":
			args = []any{11, "Ana", "Ben", 30, 10}
		case "validation.fix.decimals":
			args = []any{2}
		case "validation.fix.number", "validation.refusal.insufficient_credit_available", "validation.refusal.amount_exceeds":
			args = []any{"90071992547409.93"}
		case "validation.refusal.blocked", "admin.reset.confirm_title", "admin.reset.for_member", "admin.reset.instructions":
			args = []any{"example"}
		case "validation.field.message":
			args = []any{"Amount", "not a number", "Enter digits only, for example 12.50."}
		case "admin.member_action.heading":
			args = []any{"Reset password", "Zoë"}
		case "admin.member_action.confirm_title", "admin.member_action.done", "admin.members.action_for", "admin.invitations.row":
			args = []any{"example", "Zoë"}
		case "admin.members.caption", "admin.inactive.caption", "admin.inactive.no_rule", "admin.invitations.revoke_named":
			args = []any{"example"}
		case "erasure.member_title", "erasure.member_heading":
			args = []any{"example"}
		case "dispute.trade_sentence":
			args = []any{"Ana", "Ben", "90071992547409.93", "Hours"}
		case "dispute.outcome.upheld_pending", "dispute.outcome.upheld_posted", "dispute.outcome.partial_pending", "dispute.outcome.partial_posted":
			args = []any{"90071992547409.93", "Hours"}
		case "dispute.event_with_outcome", "dispute.form.trade", "report.case_description":
			args = []any{"example", "example"}
		case "dispute.not_eligible_deadline", "dispute.form.deadline", "dispute.opened_at", "dispute.response_from",
			"dispute.request_reason", "dispute.rationale_value", "dispute.rereview_explanation", "dispute.row", "dispute.empty":
			args = []any{"example"}
		case "dispute.amount_hint":
			args = []any{2}
		case "dispute.decision.reversal_sentence":
			args = []any{"90071992547409.93", "Hours", "Ana", "Ben"}
		case "dispute.decision.amount_value", "dispute.rereview.upheld_posted", "dispute.rereview.partial_posted":
			args = []any{"90071992547409.93", "Hours"}
		case "dispute.decision.waiting", "dispute.decision.change_for", "dispute.decision.balance_now", "dispute.decision.balance_after",
			"dispute.decision.amount_max", "dispute.rereview.amount_max":
			args = []any{"example"}
		case "admin.adjust.queued", "admin.adjust.caption", "admin.adjust.related_sentence", "admin.adjust.expires_suffix",
			"admin.adjust.review_named", "admin.adjust.reject_named", "admin.adjust.cancel_named",
			"admin.reverse.reference_status", "admin.reverse.amount_max", "admin.reverse.insufficient_credit",
			"admin.reverse.balance_now", "admin.reverse.balance_after":
			args = []any{"example"}
		case "admin.adjust.amount_value", "admin.adjust.threshold", "admin.adjust.status_by", "admin.reverse.amount_value":
			args = []any{"90071992547409.93", "Hours"}
		case "admin.adjust.posted", "admin.adjust.row_amount":
			args = []any{"Zoë", "90071992547409.93", "Hours"}
		case "admin.reverse.trade_sentence", "admin.reverse.full_sentence", "admin.reverse.partial_sentence", "admin.reverse.posted":
			args = []any{"Ana", "Ben", "90071992547409.93", "Hours"}
		case "admin.reverse.amount_help":
			args = []any{2, "12.50"}
		case "listing.owner_price":
			args = []any{"Zoë", "90071992547409.93", "Hours"}
		case "listing.filter_price_hint":
			args = []any{2, "Hours"}
		case "listing.filter_price_invalid":
			args = []any{2, "12.50"}
		case "dashboard.activity_line":
			args = []any{2, "90071992547409.93", "Hours"}
		case "listing.price":
			args = []any{"1.00", "credit"}
		case "listing.price_help":
			args = []any{2, "12.50"}
		case "listing.by_owner", "listing.edit_named", "listing.report_named", "listing.propose_about",
			"profile.listings_by", "profile.empty", "profile.propose_with", "profile.report",
			"directory.member_reference", "directory.propose_with":
			args = []any{"Zoë"}
		case "trade.sentence.pay", "trade.sentence.receive":
			args = []any{"Zoë", "90071992547409.93", "Hours"}
		case "trade.sentence.other":
			args = []any{"Ana", "Ben", "90071992547409.93", "Hours"}
		case "trade.member_with_reference":
			args = []any{"Zoë", "1234-5678"}
		case "trade.amount_value", "trade.action.completed_balance":
			args = []any{"90071992547409.93", "Hours"}
		case "trade.propose.amount_help":
			args = []any{2, "12.50"}
		case "trade.propose.sent", "trade.review.too_much", "trade.review.reserved", "trade.review.awaiting",
			"trade.note_value", "trade.action.title", "trade.action.confirm", "trade.history.reason",
			"trade.history.reverses", "trade.history.adjusts":
			args = []any{"example"}
		case "overview.manage_governance", "overview.manage_challenges", "challenges.disputes_note",
			"challenges.submitted_at", "challenges.decided_at", "challenges.reason_prefix", "challenges.rationale_prefix",
			"admin.challenges.by_member", "admin.challenges.subject", "admin.challenges.reason", "admin.challenges.decided_by",
			"governance.network_status.closing", "governance.policy_version_value":
			args = []any{"example"}
		case "admin.policy.dual_control_hint":
			args = []any{2, "credits"}
		case "governance.dual_control.configured_single_admin", "governance.dual_control.configured_member",
			"governance.your_role_value":
			args = []any{"example", "example"}
		case "governance.dual_control.active_admin_count":
			args = []any{2, "10.00", "credits"}
		case "rules.objections.heading", "rules.objections.recorded_at", "rules.objections.withdrawn_at",
			"rules.objections.admin_response_label", "rules.objections.responded_at", "rules.objections.submitted_flash",
			"admin.policy.objections.heading", "admin.policy.objections.by_member",
			"gov_proposals.created_at", "gov_proposals.expires_at", "gov_proposals.objection_ends_at",
			"gov_proposals.author_member", "gov_proposals.adopted_policy_link", "gov_proposals.review_by_name",
			"gov_proposals.obj_by_name",
			"gov_reviewers.nominee_heading", "gov_reviewers.nominator_name", "gov_reviewers.created_at",
			"gov_reviewers.objection_ends_at",
			"overview.manage_delegations",
			"admin.break_glass.report_due", "admin.break_glass.report_author", "admin.break_glass.report_actions",
			"admin.break_glass.report_data", "admin.break_glass.report_remediation", "admin.break_glass.report_followup",
			"admin.break_glass.review_by_operator", "admin.break_glass.review_by_admin",
			"admin.members.temp_admin_badge":
			args = []any{"example"}
		case "rules.objections.counts":
			args = []any{3, 2, 1}
		case "gov_proposals.counts", "gov_proposals.counts_plain", "admin.break_glass.trust_collective":
			args = []any{2, 3}
		case "gov_reviewers.objection_count", "gov_reviewers.objection_count_plain",
			"admin.break_glass.trust_single_warning", "admin.break_glass.roster_enforced",
			"admin.break_glass.pending_notices":
			args = []any{2}
		default:
			if strings.HasPrefix(key, "financial.row.") {
				args = []any{"Ana", "12.50", "credits"}
			}
			if e.One != "" {
				args = []any{2}
			}
		}
		if got := Text(key, args...); got == key || strings.Contains(got, "%!") {
			t.Fatalf("unresolved message %q: %q", key, got)
		}
	}
}
