package web

import (
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// Administrator recovery (GOV-021): the members' page. Any member may read the
// requests and the recorded steps; an eligible member may ask to be appointed.
// Approvals happen only in the operator CLI; this page has no operator form.
func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/admin-recovery", s.netH(s.adminRecoveryPage))
		s.mux.HandleFunc("POST /n/{slug}/admin-recovery", s.netH(s.adminRecoveryPost))
		s.mux.HandleFunc("POST /n/{slug}/admin-recovery/{id}/objection", s.netH(s.adminRecoveryObjectPost))
	})
}

type adminRecoveryRow struct {
	ID                        string
	Requester, Status         string
	Requested, Expires, First template.HTML
	Closed, Objection         template.HTML
	HasFirst, HasClosed, Mine bool
	HasObjection, CanObject   bool
}

type adminRecoveryEventRow struct {
	When     template.HTML
	Step, By string
}

type adminRecoveryData struct {
	AdminRequired bool
	CanRequest    bool
	Rows          []adminRecoveryRow
	Events        []adminRecoveryEventRow
	// HasObjectionOpen is true when a request is in its objection period.
	HasObjectionOpen bool
	// RowsNext and EventsNext continue the two lists (keyset: request id,
	// audit sequence); empty when the list ended on this page.
	RowsNext, EventsNext string
}

// Page sizes of the two lists; the pager links continue them.
const (
	recoveryRowsPage   = 50
	recoveryEventsPage = 100
)

func (s *server) adminRecoveryPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.adminRecoveryRender(w, r, c, http.StatusOK, &page{})
}

func (s *server) adminRecoveryRender(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page) {
	ctx := r.Context()
	q := r.URL.Query()
	views, err := s.svc.ListAdminRecoveryRequests(ctx, c.actor, c.netID(), service.Page{AfterID: q.Get("after"), Limit: recoveryRowsPage})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	eventsAfter, _ := strconv.ParseInt(q.Get("events_after"), 10, 64)
	evs, err := s.svc.ListAdminRecoveryEvents(ctx, c.actor, c.netID(), service.AuditQuery{AfterSeq: eventsAfter, Limit: recoveryEventsPage})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	can, err := s.svc.CanRequestAdminRecovery(ctx, c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := &adminRecoveryData{AdminRequired: c.Net.Status == domain.NetworkActive && c.Net.AdminRequired, CanRequest: can}
	names := c.memberNames()
	objectable := map[string]bool{}
	for _, v := range views {
		row := adminRecoveryRow{Requester: names.of(v.RequesterID), Status: messages.Text("admin_recovery.status." + string(v.Status)),
			Requested: c.when(v.RequestedAt), Expires: c.when(v.ExpiresAt), Mine: v.Mine}
		if v.Mine {
			row.Requester = messages.Text("admin_recovery.you")
		}
		if v.FirstApprovedAt != nil {
			row.First, row.HasFirst = c.when(*v.FirstApprovedAt), true
		}
		if v.ClosedAt != nil {
			row.Closed, row.HasClosed = c.when(*v.ClosedAt), true
		}
		if v.ObjectionEndsAt != nil {
			row.Objection, row.HasObjection = c.when(*v.ObjectionEndsAt), true
		}
		row.ID, row.CanObject = v.ID, v.CanObject
		if v.CanObject {
			objectable[v.ID] = true
		}
		if v.Status == domain.AdminRecoveryObjectionPeriod {
			d.HasObjectionOpen = true
		}
		d.Rows = append(d.Rows, row)
	}
	if len(p.Errors) > 0 {
		kept := p.Errors[:0]
		for _, fe := range p.Errors {
			if fe.Field == "confirm" && !d.CanRequest {
				continue
			}
			if id, ok := strings.CutPrefix(fe.Field, "objection-"); ok && !objectable[id] {
				continue
			}
			kept = append(kept, fe)
		}
		p.Errors = kept
	}
	for _, e := range evs {
		by := messages.Text("admin_recovery.by_member")
		switch e.ActorType {
		case domain.ActorOperator:
			by = messages.Text("admin_recovery.by_operator")
		case domain.ActorSystem:
			by = messages.Text("admin_recovery.by_system")
		}
		d.Events = append(d.Events, adminRecoveryEventRow{When: c.when(e.OccurredAt), Step: messages.Text("admin_recovery.event." + e.Action), By: by})
	}
	if len(views) == recoveryRowsPage {
		d.RowsNext = views[len(views)-1].ID
	}
	if len(evs) == recoveryEventsPage {
		d.EventsNext = strconv.FormatInt(evs[len(evs)-1].Seq, 10)
	}
	p.Title = messages.Text("admin_recovery.title")
	p.D = d
	s.render(w, r, c, "admin_recovery", status, p)
}

// adminRecoveryObjectPost records the caller's objection to a request in its
// objection period. The form asks for a confirmation; the outcome is neutral
// for everyone, so the page only says whether the objection was recorded.
func (s *server) adminRecoveryObjectPost(w http.ResponseWriter, r *http.Request, c *rc) {
	v := formValues(r)
	id := r.PathValue("id")
	if v["confirm"] != "1" {
		s.adminRecoveryRender(w, r, c, http.StatusUnprocessableEntity, &page{V: v, Summary: messages.Text("admin_recovery.not_confirmed"),
			Errors: []fieldErr{{"objection-" + id, messages.Text("admin_recovery.confirm_error")}}})
		return
	}
	if _, err := s.svc.ObjectAdminRecovery(r.Context(), c.actor, c.netID(), id, service.AdminRecoveryInput{IdempotencyKey: idemKey(r)}); err != nil {
		sum, fe, ok := c.refuse(err)
		if !ok {
			s.fail(w, r, err)
			return
		}
		if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeInvalidState {
			sum = "Not recorded. " + messages.Text("admin_recovery.cannot_object") + " Nothing changed."
		}
		s.adminRecoveryRender(w, r, c, http.StatusConflict, &page{V: v, Summary: sum, Errors: fe})
		return
	}
	s.setFlash(w, r, messages.Text("admin_recovery.objected_flash"))
	http.Redirect(w, r, c.base()+"/admin-recovery", http.StatusSeeOther)
}

func (s *server) adminRecoveryPost(w http.ResponseWriter, r *http.Request, c *rc) {
	v := formValues(r)
	if v["confirm"] != "1" {
		s.adminRecoveryRender(w, r, c, http.StatusUnprocessableEntity, &page{V: v, Summary: messages.Text("admin_recovery.not_confirmed"),
			Errors: []fieldErr{{"confirm", messages.Text("admin_recovery.confirm_error")}}})
		return
	}
	if _, err := s.svc.RequestAdminRecovery(r.Context(), c.actor, c.netID(), service.AdminRecoveryInput{IdempotencyKey: idemKey(r)}); err != nil {
		sum, fe, ok := c.refuse(err)
		if !ok {
			s.fail(w, r, err)
			return
		}
		if domain.CodeOf(err) == domain.CodeConflict || domain.CodeOf(err) == domain.CodeInvalidState {
			sum = "Not sent. " + messages.Text("admin_recovery.cannot_ask") + " Nothing changed."
		}
		s.adminRecoveryRender(w, r, c, http.StatusConflict, &page{V: v, Summary: sum, Errors: fe})
		return
	}
	s.setFlash(w, r, messages.Text("admin_recovery.sent"))
	http.Redirect(w, r, c.base()+"/admin-recovery", http.StatusSeeOther)
}
