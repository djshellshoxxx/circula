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

// objectionView is one objection as shown to the administrators or its author.
type objectionView struct {
	Who, When any
	Name      string
	Reason    string
	Line      string
}

// fillObjections adds the objection data of one pending change to its row:
// every objection and the count for an administrator, the member's own
// objection and the form for anyone else.
func (s *server) fillObjections(r *http.Request, c *rc, row *ruleRow, admin bool) {
	if !row.Pending {
		return
	}
	objs, err := s.svc.PolicyObjections(r.Context(), c.actor, c.netID(), row.Version, service.Page{Limit: 200})
	if err != nil {
		return
	}
	if admin {
		row.ObjectionCount = messages.Text("admin.policy.objections_count", len(objs))
		for _, o := range objs {
			name := o.MemberName
			row.Objections = append(row.Objections, objectionView{Name: name, Reason: o.Reason,
				Line: messages.Text("admin.policy.objection_item", name, c.when(o.CreatedAt), o.Reason)})
		}
		return
	}
	for _, o := range objs {
		if c.Me != nil && o.MemberID == c.Me.ID {
			row.Mine = &objectionView{Reason: o.Reason}
		}
	}
	row.CanObject = row.Mine == nil && c.Me != nil && (c.Me.Status == domain.MemberActive || c.Me.Status == domain.MemberSuspended)
}

func (s *server) objectionPost(w http.ResponseWriter, r *http.Request, c *rc) {
	v := formValues(r)
	version, _ := strconv.Atoi(strings.TrimSpace(v["version"]))
	_, err := s.svc.ObjectToPolicyChange(r.Context(), c.actor, c.netID(), service.ObjectionInput{Version: version, Reason: v["reason"]})
	if err != nil {
		switch domain.CodeOf(err) {
		case domain.CodeInvalidState, domain.CodeNotFound:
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
