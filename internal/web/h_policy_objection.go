package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// Objections to an announced policy change (GOV-006, GOV-016): the member form
// on the rules page and the administrators' list on the policy page.

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("POST /n/{slug}/policy/objection", s.netH(s.objectionPost))
	})
}

// objectionPageSize bounds the objections listed on a page; the count shown is the true total.
var objectionPageSize = 200

// objectionView is one objection as shown to the administrators or its author.
type objectionView struct {
	Name, Reason string
	When         any
}

// fillObjections adds the objection data of one pending change to its row:
// every objection and the true count for an administrator, the member's own
// objection and the form for anyone else. A failed read is returned.
func (s *server) fillObjections(r *http.Request, c *rc, row *ruleRow, admin bool) error {
	if !row.Pending {
		return nil
	}
	objs, err := s.svc.PolicyObjections(r.Context(), c.actor, c.netID(), row.Version, service.Page{Limit: objectionPageSize})
	if err != nil {
		return err
	}
	if admin {
		n, err := s.svc.PolicyObjectionCount(r.Context(), c.actor, c.netID(), row.Version)
		if err != nil {
			return err
		}
		row.ObjectionCount = messages.Text("admin.policy.objections_count", n)
		row.ObjectionsShown = len(objs)
		row.ObjectionsMore = n > len(objs)
		for _, o := range objs {
			row.Objections = append(row.Objections, objectionView{Name: o.MemberName, Reason: o.Reason, When: c.when(o.CreatedAt)})
		}
		return nil
	}
	for _, o := range objs {
		if c.Me != nil && o.MemberID == c.Me.ID {
			row.Mine = &objectionView{Reason: o.Reason}
		}
	}
	row.CanObject = row.Mine == nil && c.Me != nil && (c.Me.Status == domain.MemberActive || c.Me.Status == domain.MemberSuspended)
	return nil
}

func (s *server) objectionPost(w http.ResponseWriter, r *http.Request, c *rc) {
	v := formValues(r)
	version, _ := strconv.Atoi(strings.TrimSpace(v["version"]))
	_, err := s.svc.ObjectToPolicyChange(r.Context(), c.actor, c.netID(), service.ObjectionInput{Version: version, Reason: v["reason"]})
	if err != nil {
		switch domain.CodeOf(err) {
		case domain.CodeInvalidState, domain.CodeNotFound:
			// A double submit: the first one was recorded, so say so.
			if mine, e := s.svc.PolicyObjections(r.Context(), c.actor, c.netID(), version, service.Page{Limit: 1}); e == nil && len(mine) > 0 && c.Me != nil && mine[0].MemberID == c.Me.ID {
				s.setFlash(w, r, messages.Text("objection.recorded_flash"))
				http.Redirect(w, r, c.base()+"/policy", http.StatusSeeOther)
				return
			}
			s.setFlash(w, r, messages.Text("objection.closed_flash"))
			http.Redirect(w, r, c.base()+"/policy", http.StatusSeeOther)
			return
		}
		sum, fe, ok := c.refuse(err)
		if !ok {
			s.fail(w, r, err)
			return
		}
		s.rulesRender(w, r, c, 422, &page{V: v, Summary: sum, Errors: fe})
		return
	}
	s.setFlash(w, r, messages.Text("objection.recorded_flash"))
	http.Redirect(w, r, c.base()+"/policy", http.StatusSeeOther)
}
