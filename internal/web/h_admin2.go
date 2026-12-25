package web

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

var moneyFields = []string{"default_credit_limit", "max_tx_amount", "signup_grant"}

func policyValues(p domain.Policy) map[string]string {
	d := p.Decimals
	v := map[string]string{
		"currency_name": p.CurrencyName, "default_credit_limit": domain.FormatAmount(p.DefaultCreditLimit, d),
		"max_tx_amount": domain.FormatAmount(p.MaxTxAmount, d), "signup_grant": domain.FormatAmount(p.SignupGrant, d),
		"dual_control_threshold": domain.FormatAmount(p.DualControlThreshold, d),
		"proposal_expiry_days":   itoa(p.ProposalExpiryDays), "dispute_window_days": itoa(p.DisputeWindowDays),
		"limit_warning_days": itoa(p.LimitWarningDays), "response_period_days": itoa(p.ResponsePeriodDays),
		"re_review_window_days": itoa(p.ReReviewWindowDays), "limit_warning_percent": itoa(p.LimitWarningPercent), "inactivity_days": itoa(p.InactivityDays), "join_mode": string(p.JoinMode), "departure_rule": string(p.DepartureRule),
	}
	if p.DefaultFlagBlocksPayer {
		v["default_flag_blocks_payer"] = "1"
	}
	for f, n := range signalFields(&p) {
		v[f] = itoa(*n)
	}
	if p.ActivitySignalsEnabled {
		v["activity_signals_enabled"] = "1"
	}
	return v
}

// signalFields are the SEC-026 thresholds of the policy form.
func signalFields(p *domain.Policy) map[string]*int {
	return map[string]*int{"velocity_signal_proposals": &p.VelocitySignalProposals, "velocity_signal_window_minutes": &p.VelocitySignalWindowMinutes,
		"reciprocal_signal_trades": &p.ReciprocalSignalTrades, "reciprocal_signal_window_days": &p.ReciprocalSignalWindowDays}
}

// policyPageData is the policy form's screen data: the version in force, any scheduled change (GOV-003),
// the recent versions in force (E09) and the old and new values of the latest of them.
type adminPolicyObjectionRow struct {
	ID            string
	MemberName    string
	StatusLabel   string
	Reason        string
	Created       any
	Withdrawn     any
	AdminResponse string
	RespondedAt   any
	CanRespond    bool
	Failed        bool
}

type policyPageData struct {
	Version       int
	Pending       *ruleRow
	Recent        []ruleRow
	Latest        []policyChangeRow
	LatestVersion int
	Objections    []adminPolicyObjectionRow
	IsBGAdmin     bool
}

// policyChangeRow is one setting in the latest change, before and after.
type policyChangeRow struct{ Field, Old, New string }

// policyRecentLimit bounds the E09 change list on the policy page.
const policyRecentLimit = 10

func (s *server) policyData(r *http.Request, c *rc) *policyPageData {
	return s.policyDataWithFailed(r, c, "")
}

func (s *server) policyDataWithFailed(r *http.Request, c *rc, failedObjID string) *policyPageData {
	d := &policyPageData{Version: c.Net.PolicyVersion, IsBGAdmin: c.isBGAdmin()}
	log, err := s.svc.PolicyLog(r.Context(), c.actor, c.netID())
	if err != nil {
		return d
	}
	dec := c.Net.Policy.Decimals
	for _, e := range log {
		if e.Pending {
			if d.Pending == nil {
				row := c.ruleRows([]service.PolicyLogEntry{e}, dec)[0]
				d.Pending = &row
			}
			continue
		}
		if e.Withdrawn {
			continue
		}
		if len(d.Recent) < policyRecentLimit {
			d.Recent = append(d.Recent, c.ruleRows([]service.PolicyLogEntry{e}, dec)[0])
		}
		if d.Latest == nil && len(e.Previous) > 0 {
			d.Latest, d.LatestVersion = policyChangeRows(e, dec), e.Version
		}
	}
	if d.Pending != nil {
		if view, err := s.svc.ListPolicyObjections(r.Context(), c.actor, c.netID(), d.Pending.Version); err == nil && view != nil {
			names := c.memberNames()
			for _, obj := range view.Objections {
				statusLbl := messages.Text("rules.objections.status_recorded")
				if obj.Status == domain.PolicyObjectionWithdrawn {
					statusLbl = messages.Text("rules.objections.status_withdrawn")
				}
				row := adminPolicyObjectionRow{
					ID:            obj.ID,
					MemberName:    names.of(obj.MemberID),
					StatusLabel:   statusLbl,
					Reason:        obj.Reason,
					Created:       c.when(obj.CreatedAt),
					AdminResponse: obj.AdminResponse,
					CanRespond:    !c.isBGAdmin() && obj.Status == domain.PolicyObjectionRecorded && obj.RespondedAt == nil,
					Failed:        failedObjID != "" && obj.ID == failedObjID,
				}
				if obj.WithdrawnAt != nil {
					row.Withdrawn = c.when(*obj.WithdrawnAt)
				}
				if obj.RespondedAt != nil {
					row.RespondedAt = c.when(*obj.RespondedAt)
				}
				d.Objections = append(d.Objections, row)
			}
		}
	}
	return d
}

func (s *server) adminPolicyObjectionRespondPost(w http.ResponseWriter, r *http.Request, c *rc) {
	id := r.PathValue("id")
	v := formValues(r)
	resp := strings.TrimSpace(v["response"])
	if resp == "" {
		fieldKey := "response-" + id
		d := s.policyDataWithFailed(r, c, id)
		p := &page{
			Title:   messages.Text("admin.policy.title"),
			V:       policyValues(c.Net.Policy),
			D:       d,
			Summary: messages.Text("admin.policy.objections.invalid"),
			Errors:  []fieldErr{{fieldKey, messages.Text("admin.policy.objections.response_required")}},
		}
		p.V["response"] = v["response"]
		s.render(w, r, c, "admin_policy", http.StatusUnprocessableEntity, p)
		return
	}
	if _, err := s.svc.RespondPolicyObjection(r.Context(), c.actor, c.netID(), id, resp); err != nil {
		if domain.CodeOf(err) == domain.CodeForbidden || domain.CodeOf(err) == domain.CodeNotFound {
			s.fail(w, r, err)
			return
		}
		if sum, fe, ok := c.refuse(err); ok {
			for i := range fe {
				if fe[i].Field == "response" {
					fe[i].Field = "response-" + id
				}
			}
			d := s.policyDataWithFailed(r, c, id)
			p := &page{
				Title:   messages.Text("admin.policy.title"),
				V:       policyValues(c.Net.Policy),
				D:       d,
				Summary: sum,
				Errors:  fe,
			}
			p.V["response"] = v["response"]
			st := http.StatusUnprocessableEntity
			if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeInvalidState {
				st = http.StatusConflict
			}
			s.render(w, r, c, "admin_policy", st, p)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("admin.policy.objections.responded_flash"))
	http.Redirect(w, r, c.base()+"/admin/policy", http.StatusSeeOther)
}

// policyChangeRows lists the keys one version changed, with the value before and after, sorted by key.
func policyChangeRows(e service.PolicyLogEntry, dec int) []policyChangeRow {
	keys := make([]string, 0, len(e.Changes))
	for k := range e.Changes {
		if _, ok := e.Previous[k]; ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := make([]policyChangeRow, 0, len(keys))
	for _, k := range keys {
		out = append(out, policyChangeRow{Field: label(k), Old: fmtChangeValue(k, e.Previous[k], dec), New: fmtChangeValue(k, e.Changes[k], dec)})
	}
	return out
}

func (s *server) policyForm(w http.ResponseWriter, r *http.Request, c *rc) {
	s.render(w, r, c, "admin_policy", 200, &page{Title: messages.Text("admin.policy.title"), V: policyValues(c.Net.Policy), D: s.policyData(r, c)})
}

func (s *server) policyPost(w http.ResponseWriter, r *http.Request, c *rc) {
	v := formValues(r)
	p := &page{Title: messages.Text("admin.policy.title"), V: v, D: s.policyData(r, c)}
	pol := c.Net.Policy
	dec := pol.Decimals
	var fe []fieldErr
	pol.CurrencyName = strings.TrimSpace(v["currency_name"])
	pol.JoinMode, pol.DepartureRule = domain.JoinMode(v["join_mode"]), domain.DepartureRule(v["departure_rule"])
	pol.DefaultFlagBlocksPayer = v["default_flag_blocks_payer"] == "1"
	dst := map[string]*int64{"default_credit_limit": &pol.DefaultCreditLimit, "max_tx_amount": &pol.MaxTxAmount, "signup_grant": &pol.SignupGrant}
	for _, f := range moneyFields {
		n, err := domain.ParseAmount(v[f], dec)
		if err != nil {
			fe = append(fe, fieldErr{f, messages.Text("admin.policy.amount_invalid", dec, label(f), domain.FormatAmount(1250, dec))})
			continue
		}
		*dst[f] = n
	}
	if r.PostForm.Has("dual_control_threshold") {
		n, err := domain.ParseAmount(v["dual_control_threshold"], dec)
		if err != nil {
			fe = append(fe, fieldErr{"dual_control_threshold", messages.Text("admin.policy.amount_invalid", dec, label("dual_control_threshold"), domain.FormatAmount(1250, dec))})
		} else {
			pol.DualControlThreshold = n
		}
	} else {
		v["dual_control_threshold"] = domain.FormatAmount(pol.DualControlThreshold, dec)
	}
	days := map[string]*int{"proposal_expiry_days": &pol.ProposalExpiryDays, "dispute_window_days": &pol.DisputeWindowDays, "limit_warning_days": &pol.LimitWarningDays,
		"response_period_days": &pol.ResponsePeriodDays, "re_review_window_days": &pol.ReReviewWindowDays, "limit_warning_percent": &pol.LimitWarningPercent, "inactivity_days": &pol.InactivityDays}
	for f, d := range days {
		t := strings.TrimSpace(v[f])
		if f == "inactivity_days" && t == "" {
			t = "0" // optional: empty means no inactivity rule (GOV-012)
		}
		n, err := strconv.Atoi(t)
		if err != nil {
			fe = append(fe, fieldErr{f, messages.Text("admin.policy.integer_invalid", label(f))})
			continue
		}
		*d = n
	}
	// SEC-026: the activity signal fieldset marks its presence, so a form
	// without it (an older page or a script) leaves the settings unchanged,
	// while the rendered form's unticked box switches signals off.
	if v["activity_signals_form"] == "1" {
		pol.ActivitySignalsEnabled = v["activity_signals_enabled"] == "1"
		for f, d := range signalFields(&pol) {
			n, err := strconv.Atoi(strings.TrimSpace(v[f]))
			if err != nil {
				fe = append(fe, fieldErr{f, label(f) + ": enter a whole number."})
				continue
			}
			*d = n
		}
	}
	var notice *int
	if t := strings.TrimSpace(v["notice_days"]); t != "" {
		n, err := strconv.Atoi(t)
		if err != nil {
			fe = append(fe, fieldErr{"notice_days", messages.Text("admin.policy.notice_invalid")})
		} else {
			notice = &n
		}
	}
	if len(fe) > 0 {
		p.Summary, p.Errors = messages.Text("admin.policy.invalid"), fe
		s.render(w, r, c, "admin_policy", 422, p)
		return
	}
	_, err := s.svc.UpdatePolicy(r.Context(), c.actor, c.netID(), service.PolicyChange{Policy: pol, Reason: strings.TrimSpace(v["reason"]),
		NoticeDays: notice, NoticeReason: strings.TrimSpace(v["notice_reason"]), IdempotencyKey: idemKey(r),
		ConfirmOpenGrantRisk: v["confirm_open_grant_risk"] == "1"})
	if err != nil {
		if domain.CodeOf(err) == domain.CodeForbidden && strings.Contains(err.Error(), "dual control") {
			p.Summary = messages.Text("admin.policy.dual_control_operator_summary")
			p.Errors = append(p.Errors, fieldErr{"dual_control_threshold", messages.Text("admin.policy.dual_control_operator_field")})
			s.render(w, r, c, "admin_policy", http.StatusForbidden, p)
			return
		}
		s.formFail(w, r, c, "admin_policy", p, err)
		return
	}
	if d := s.policyData(r, c); d.Pending != nil {
		s.setFlash(w, r, messages.Text("admin.policy.announced"))
	} else {
		s.setFlash(w, r, messages.Text("admin.policy.saved"))
	}
	http.Redirect(w, r, c.base()+"/admin/policy", http.StatusSeeOther)
}

type adjustData struct {
	Members []option
	Review  *adjustReview
}

type adjustReview struct {
	Name, Dir, Amount, Reason, RelatedTxID string
	AmountMinor                            int64
	Before, After                          balanceVM
}

// activeMemberOptions lists every active member except the caller, paging without a cap.
func (c *rc) activeMemberOptions() []option {
	o := []option{{"", messages.Text("admin.adjust.choose_member")}}
	after := ""
	for {
		pg, err := c.s.svc.AdminMemberPage(c.ctx, c.actor, c.netID(), []domain.MemberStatus{domain.MemberActive},
			service.MemberPageQuery{AfterID: after, Limit: 500})
		if err != nil {
			return o
		}
		for _, m := range pg.Members {
			if m.ID != c.Me.ID {
				o = append(o, option{m.ID, m.DisplayName})
			}
		}
		if !pg.HasNext || len(pg.Members) == 0 {
			return o
		}
		after = pg.Members[len(pg.Members)-1].ID
	}
}

func (s *server) adjustForm(w http.ResponseWriter, r *http.Request, c *rc) {
	s.renderAdjust(w, r, c, 200, &page{V: map[string]string{"direction": "credit"}})
}

func (s *server) renderAdjust(w http.ResponseWriter, r *http.Request, c *rc, st int, p *page) {
	p.Title = messages.Text("admin.adjust.title")
	if d, ok := p.D.(*adjustData); ok {
		d.Members = c.activeMemberOptions()
	} else {
		p.D = &adjustData{Members: c.activeMemberOptions()}
	}
	s.render(w, r, c, "admin_adjust", st, p)
}

func (s *server) adjustPost(w http.ResponseWriter, r *http.Request, c *rc) {
	v := formValues(r)
	p := &page{V: v}
	step := r.PostFormValue("step")
	if step == "back" {
		s.renderAdjust(w, r, c, 200, p)
		return
	}
	dec := c.Net.Policy.Decimals
	var fe []fieldErr
	name, _ := c.activeOther(v["member_id"])
	if name == "" {
		fe = append(fe, fieldErr{"member_id", messages.Text("admin.adjust.member_required")})
	}
	dir := service.AdjustDirection(v["direction"])
	if dir != service.AdjustCredit && dir != service.AdjustDebit {
		fe = append(fe, fieldErr{"direction", messages.Text("admin.adjust.direction_required")})
	}
	amt, err := domain.ParseAmount(v["amount"], dec)
	if err != nil || amt <= 0 {
		fe = append(fe, fieldErr{"amount", c.amountHelp()})
	}
	reason := strings.TrimSpace(v["reason"])
	if reason == "" {
		fe = append(fe, fieldErr{"reason", messages.Text("admin.adjust.reason_required")})
	}
	if id := v["related_transaction_id"]; id != "" {
		related, err := s.svc.GetTransaction(r.Context(), c.actor, c.netID(), id)
		if err != nil || !related.Tx.IsPosted() || !related.Tx.IsParty(v["member_id"]) {
			fe = append(fe, fieldErr{"related_transaction_id", messages.Text("admin.adjust.related_required")})
		}
	}
	if len(fe) > 0 {
		p.Summary, p.Errors = messages.Text("admin.adjust.invalid"), fe
		s.renderAdjust(w, r, c, 422, p)
		return
	}
	b, err := s.svc.AdminGetMemberBalance(r.Context(), c.actor, c.netID(), v["member_id"])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rv := &adjustReview{Name: name, Amount: domain.FormatAmount(amt, dec), AmountMinor: amt, Reason: reason, RelatedTxID: v["related_transaction_id"],
		Before: makeBalance(b.Balance, dec, c.Net.Policy.CurrencyName)}
	after := b.Balance + amt
	rv.Dir = messages.Text("admin.adjust.credit")
	if dir == service.AdjustDebit {
		after, rv.Dir = b.Balance-amt, messages.Text("admin.adjust.debit")
	}
	rv.After = makeBalance(after, dec, c.Net.Policy.CurrencyName)
	if step != "confirm" {
		p.Title, p.D = messages.Text("admin.adjust.review_title"), rv
		s.render(w, r, c, "admin_adjust_review", 200, p)
		return
	}
	res, err := s.svc.CreateAdjustmentRequest(r.Context(), c.actor, c.netID(), service.AdjustInput{MemberID: v["member_id"], Amount: amt,
		Direction: dir, Reason: reason, RelatedTxID: v["related_transaction_id"], IdempotencyKey: idemKey(r)})
	if err != nil {
		if sum, f, ok := c.refuse(err); ok {
			p.Summary, p.Errors, p.Title, p.D = sum, f, messages.Text("admin.adjust.review_title"), rv
			s.render(w, r, c, "admin_adjust_review", 422, p)
			return
		}
		s.fail(w, r, err)
		return
	}
	if res.Pending != nil { // SEC-011: nothing is posted until a second administrator approves
		s.setFlash(w, r, messages.Text("admin.adjust.queued", name))
		http.Redirect(w, r, c.base()+"/admin/adjustments/pending", http.StatusSeeOther)
		return
	}
	s.setFlash(w, r, messages.Text("admin.adjust.posted", name, rv.After.Signed, rv.After.State))
	http.Redirect(w, r, c.base()+"/admin/adjust", http.StatusSeeOther)
}

type auditRow struct {
	Seq                                int64
	When                               any
	Actor, Action, Target, Reason, Req string
}

func (s *server) auditPage(w http.ResponseWriter, r *http.Request, c *rc) {
	q := r.URL.Query()
	after, _ := strconv.ParseInt(q.Get("after"), 10, 64)
	evs, err := s.svc.ListAudit(r.Context(), c.actor, c.netID(), service.AuditQuery{Action: strings.TrimSpace(q.Get("action")), AfterSeq: after, Limit: 50})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	n := c.memberNames()
	var rows []auditRow
	for _, e := range evs {
		who := e.ActorID
		if nm, ok := n.lookup(e.ActorID); ok {
			who = nm
		} else if e.ActorType == domain.ActorSystem || who == "" {
			who = messages.Text("admin.audit.system")
		}
		rows = append(rows, auditRow{e.Seq, c.when(e.OccurredAt), who, e.Action, e.TargetType + " " + e.TargetID, e.Reason, e.RequestID})
	}
	next := ""
	if len(evs) == 50 {
		next = strconv.FormatInt(evs[49].Seq, 10)
	}
	s.render(w, r, c, "admin_audit", 200, &page{Title: messages.Text("admin.audit.title"), D: map[string]any{"Rows": rows, "Next": next},
		V: map[string]string{"action": q.Get("action")}})
}

func (s *server) ledgerCheck(w http.ResponseWriter, r *http.Request, c *rc) {
	rep, err := s.svc.VerifyAndRecordLedger(r.Context(), c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, c, "admin_check", 200, &page{Title: messages.Text("admin.check.title"), D: rep})
}

func (s *server) exportsPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.render(w, r, c, "admin_exports", 200, &page{Title: messages.Text("admin.exports.title"), V: map[string]string{"scope": "ledger", "format": "csv"}})
}

// zipSink streams export files into one zip response; headers are sent on the
// first file so that early refusals can still render an error page.
type zipSink struct {
	w       http.ResponseWriter
	name    string
	zw      *zip.Writer
	written int64
}

type zipCountWriter struct {
	w io.Writer
	n *int64
}

func (c zipCountWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	*c.n += int64(n)
	return n, err
}

func (z *zipSink) Create(name string) (io.WriteCloser, error) {
	if z.zw == nil {
		z.w.Header().Set("Content-Type", "application/zip")
		z.w.Header().Set("Content-Disposition", `attachment; filename="`+z.name+`"`)
		z.zw = zip.NewWriter(zipCountWriter{w: z.w, n: &z.written})
	}
	w, err := z.zw.Create(name)
	if err != nil {
		return nil, err
	}
	return nopCloser{w}, nil
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

func webExportOutcome(err error) string {
	switch {
	case errors.Is(err, service.ErrExportTooLarge):
		return "size_limit"
	case errors.Is(err, service.ErrExportTimedOut), errors.Is(err, context.DeadlineExceeded):
		return "duration_limit"
	default:
		return "interrupted"
	}
}

func (s *server) sendExport(w http.ResponseWriter, r *http.Request, c *rc, scope service.ExportScope, f service.ExportFormat) {
	if f != service.FormatCSV && f != service.FormatJSON {
		s.fail(w, r, domain.NotFound("format"))
		return
	}
	start := time.Now()
	z := &zipSink{w: w, name: fmt.Sprintf("circula-%s-%s-%s.zip", c.Net.Slug, scope, f)}
	_, err := s.svc.Export(r.Context(), c.actor, c.netID(), scope, f, z)
	durMs := time.Since(start).Milliseconds()
	if z.zw != nil {
		if err == nil {
			err = z.zw.Close()
		}
		if err != nil {
			s.log.Error("web export interrupted",
				"request_id", reqID(r), "scope", string(scope), "format", string(f),
				"outcome", webExportOutcome(err), "bytes", z.written, "duration_ms", durMs, "err", err)
			// The response may already contain ZIP bytes. Abort instead of
			// finalizing a partial archive or appending an HTML error page.
			panic(http.ErrAbortHandler)
		}
		s.log.Debug("web export complete",
			"request_id", reqID(r), "scope", string(scope), "format", string(f),
			"outcome", "complete", "bytes", z.written, "duration_ms", durMs)
		return
	}
	if err != nil {
		if errors.Is(err, service.ErrExportTooLarge) {
			s.log.Warn("web export failed",
				"request_id", reqID(r), "scope", string(scope), "format", string(f),
				"outcome", "size_limit", "bytes", int64(0), "duration_ms", durMs)
			s.renderError(w, r, http.StatusRequestEntityTooLarge)
			return
		}
		if errors.Is(err, service.ErrExportTimedOut) || errors.Is(err, context.DeadlineExceeded) {
			s.log.Warn("web export failed",
				"request_id", reqID(r), "scope", string(scope), "format", string(f),
				"outcome", "duration_limit", "bytes", int64(0), "duration_ms", durMs)
		}
		s.fail(w, r, err)
		return
	}
	s.fail(w, r, domain.Errf(domain.CodeInternal, "empty export"))
}

func (s *server) exportsPost(w http.ResponseWriter, r *http.Request, c *rc) {
	scope := service.ExportScope(r.PostFormValue("scope"))
	switch scope {
	case service.ExportLedger, service.ExportMembers, service.ExportAudit, service.ExportFull:
	default:
		s.fail(w, r, domain.NotFound("scope"))
		return
	}
	s.sendExport(w, r, c, scope, service.ExportFormat(r.PostFormValue("format")))
}

func (s *server) exportMine(w http.ResponseWriter, r *http.Request, c *rc) {
	s.sendExport(w, r, c, service.ExportMine, service.ExportFormat(r.PostFormValue("format")))
}
