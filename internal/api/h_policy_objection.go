package api

import "github.com/djshellshoxxx/circula/internal/service"

// Objections to an announced policy change (GOV-006, GOV-016).

type policyObjectionDTO struct {
	ID            string `json:"id"`
	MemberID      string `json:"member_id"`
	MemberName    string `json:"member_name"`
	PolicyVersion int    `json:"policy_version"`
	Reason        string `json:"reason"`
	CreatedAt     string `json:"created_at"`
}

func toPolicyObjection(o service.PolicyObjectionRow) policyObjectionDTO {
	return policyObjectionDTO{ID: o.ID, MemberID: o.MemberID, MemberName: o.MemberName, PolicyVersion: o.PolicyVersion,
		Reason: o.Reason, CreatedAt: ts(o.CreatedAt)}
}

func (s *server) objectToPolicy(c *reqCtx) error {
	var in struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := c.decode(&in); err != nil {
		return err
	}
	o, err := s.svc.ObjectToPolicyChange(c.r.Context(), c.actor, c.netID, service.ObjectionInput{Version: in.Version, Reason: in.Reason})
	if err != nil {
		return err
	}
	c.w.Header().Set("Location", v1+"/policy-objections?version="+itoa(o.PolicyVersion))
	return ok(c, 201, toPolicyObjection(service.PolicyObjectionRow{PolicyObjection: *o}))
}

func (s *server) listPolicyObjections(c *reqCtx) error {
	if err := c.only("limit", "cursor", "version"); err != nil {
		return err
	}
	version, err := c.qInt("version", 0, 0, 1<<30)
	if err != nil {
		return err
	}
	p, err := c.page(itoa(version))
	if err != nil {
		return err
	}
	rows, next, err := collect(c, p, func(pg service.Page) ([]service.PolicyObjectionRow, error) {
		return s.svc.PolicyObjections(c.r.Context(), c.actor, c.netID, version, pg)
	}, func(o service.PolicyObjectionRow) string { return o.ID }, nil)
	if err != nil {
		return err
	}
	out := make([]policyObjectionDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPolicyObjection(r))
	}
	return listOK(c, out, next)
}
