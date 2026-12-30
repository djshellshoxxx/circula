package service

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// GovernanceHistoryEntry is a single chronological item in the unified
// read-only governance decision history. For ordinary members, ActorID is
// omitted and private member identities/reasons are anonymized.
type GovernanceHistoryEntry struct {
	Kind       string // policy_version | policy_objection | proposal | reviewer_nomination | challenge | admin_recovery
	RefID      string
	Title      string
	Status     string
	ActorID    string // populated only for administrators and System actors
	Count      int    // aggregate objection count where applicable
	Summary    string
	OccurredAt time.Time
}

// ListGovernanceHistory aggregates policy versions/changes, policy objections
// (privacy-filtered for non-admins), governance proposals & dispositions,
// reviewer nominations, challenges, and GOV-021 recovery events into a single
// chronological (newest-first) read-only feed.
func (s *Service) ListGovernanceHistory(ctx context.Context, actor domain.Actor, netID string, limit int) ([]GovernanceHistoryEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var out []GovernanceHistoryEntry
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if !p.actor.System && (p.member == nil || p.member.Status == domain.MemberPending) {
			return domain.Forbidden("membership cannot view governance history")
		}
		isAdmin := p.actor.System || p.requireAdmin() == nil
		now := s.now()
		var items []GovernanceHistoryEntry

		// 1. Policy versions/changes (GOV-002, GOV-003).
		g, err := govRepo(tx)
		if err != nil {
			return err
		}
		pvs, err := g.ListPolicyVersions(netID)
		if err != nil {
			return err
		}
		withdrawn := withdrawnVersions(pvs)
		for i, pv := range pvs {
			status := "effective"
			switch {
			case withdrawn[i]:
				status = "withdrawn"
			case pv.EffectiveAt.After(now):
				status = "pending"
			}
			entry := GovernanceHistoryEntry{
				Kind:       "policy_version",
				RefID:      fmt.Sprintf("policy-v%d", pv.Version),
				Title:      fmt.Sprintf("Policy version %d", pv.Version),
				Status:     status,
				Summary:    fmt.Sprintf("notice %d days; effective %s", pv.NoticeDays, pv.EffectiveAt.UTC().Format("2006-01-02")),
				OccurredAt: pv.AnnouncedAt,
			}
			if isAdmin {
				entry.ActorID = pv.ChangedBy
				if pv.Reason != "" {
					entry.Summary += "; " + pv.Reason
				}
			}
			items = append(items, entry)
		}

		// 2. Policy objections (GOV-006, GOV-016): full for admins, aggregate counts per version for members.
		objs, err := tx.ListAllPolicyObjections(netID, limit)
		if err != nil {
			return err
		}
		if isAdmin {
			for _, o := range objs {
				items = append(items, GovernanceHistoryEntry{
					Kind:       "policy_objection",
					RefID:      o.ID,
					Title:      fmt.Sprintf("Policy v%d objection", o.PolicyVersion),
					Status:     string(o.Status),
					ActorID:    o.MemberID,
					Count:      1,
					Summary:    o.Reason,
					OccurredAt: o.CreatedAt,
				})
			}
		} else {
			type agg struct {
				recorded  int
				withdrawn int
				latest    time.Time
			}
			byVer := map[int]*agg{}
			for _, o := range objs {
				a := byVer[o.PolicyVersion]
				if a == nil {
					a = &agg{}
					byVer[o.PolicyVersion] = a
				}
				if o.Status == domain.PolicyObjectionRecorded {
					a.recorded++
				} else {
					a.withdrawn++
				}
				if o.CreatedAt.After(a.latest) {
					a.latest = o.CreatedAt
				}
			}
			for ver, a := range byVer {
				items = append(items, GovernanceHistoryEntry{
					Kind:       "policy_objection",
					RefID:      fmt.Sprintf("policy-v%d-objections", ver),
					Title:      fmt.Sprintf("Policy v%d objections", ver),
					Status:     "aggregated",
					Count:      a.recorded + a.withdrawn,
					Summary:    fmt.Sprintf("%d recorded, %d withdrawn", a.recorded, a.withdrawn),
					OccurredAt: a.latest,
				})
			}
		}

		// 3. Community governance proposals & dispositions.
		props, err := tx.ListGovernanceProposals(netID, "", "", limit)
		if err != nil {
			return err
		}
		for _, prop := range props {
			propObjs, err := tx.ListProposalObjections(netID, prop.ID)
			if err != nil {
				return err
			}
			summary := fmt.Sprintf("category %s; %d objections", prop.Category, len(propObjs))
			if prop.AdoptedPolicyVersion != nil {
				summary += fmt.Sprintf("; adopted as policy v%d", *prop.AdoptedPolicyVersion)
			}
			entry := GovernanceHistoryEntry{
				Kind:       "proposal",
				RefID:      prop.ID,
				Title:      prop.Title,
				Status:     string(prop.Status),
				Count:      len(propObjs),
				Summary:    summary,
				OccurredAt: prop.UpdatedAt,
			}
			if isAdmin {
				entry.ActorID = prop.AuthorMemberID
			}
			items = append(items, entry)
		}

		// 4. Community reviewer nominations.
		noms, err := tx.ListReviewerNominations(netID, "", limit)
		if err != nil {
			return err
		}
		for _, nom := range noms {
			nomObjs, err := tx.ListReviewerNominationObjections(netID, nom.ID)
			if err != nil {
				return err
			}
			ts := nom.CreatedAt
			if nom.ConfirmedAt != nil {
				ts = *nom.ConfirmedAt
			} else if nom.RespondedAt != nil {
				ts = *nom.RespondedAt
			}
			entry := GovernanceHistoryEntry{
				Kind:       "reviewer_nomination",
				RefID:      nom.ID,
				Title:      "Reviewer nomination",
				Status:     string(nom.Status),
				Count:      len(nomObjs),
				Summary:    fmt.Sprintf("%d objections", len(nomObjs)),
				OccurredAt: ts,
			}
			if isAdmin {
				entry.ActorID = nom.NominatorMemberID
				entry.Summary = fmt.Sprintf("nominee %s; %d objections", nom.NomineeMemberID, len(nomObjs))
			}
			items = append(items, entry)
		}

		// 5. Challenges (GOV-016): anonymized kind/status/outcome for ordinary members.
		chs, err := tx.ListChallengesPage(netID, "", "", "", limit)
		if err != nil {
			return err
		}
		for _, c := range chs {
			ts := c.CreatedAt
			if !c.DecidedAt.IsZero() {
				ts = c.DecidedAt
			}
			summary := fmt.Sprintf("kind %s", c.Kind)
			if c.Outcome != "" {
				summary += "; outcome " + c.Outcome
			}
			entry := GovernanceHistoryEntry{
				Kind:       "challenge",
				RefID:      c.ID,
				Title:      "Governance challenge",
				Status:     c.Status,
				Summary:    summary,
				OccurredAt: ts,
			}
			if isAdmin {
				entry.ActorID = c.MemberID
			}
			items = append(items, entry)
		}

		// 6. GOV-021 administrator recovery events.
		recs, err := tx.ListAdminRecovery(netID, false, "", limit)
		if err != nil {
			return err
		}
		for _, r := range recs {
			ts := r.RequestedAt
			if r.ClosedAt != nil {
				ts = *r.ClosedAt
			} else if r.SecondApprovedAt != nil {
				ts = *r.SecondApprovedAt
			} else if r.FirstApprovedAt != nil {
				ts = *r.FirstApprovedAt
			}
			entry := GovernanceHistoryEntry{
				Kind:       "admin_recovery",
				RefID:      r.ID,
				Title:      "Administrator recovery",
				Status:     string(r.StatusAt(now)),
				Summary:    "GOV-021 recovery workflow",
				OccurredAt: ts,
			}
			if isAdmin {
				entry.ActorID = r.RequesterID
			}
			items = append(items, entry)
		}

		sort.Slice(items, func(i, j int) bool {
			if !items[i].OccurredAt.Equal(items[j].OccurredAt) {
				return items[i].OccurredAt.After(items[j].OccurredAt)
			}
			if items[i].Kind != items[j].Kind {
				return items[i].Kind < items[j].Kind
			}
			return items[i].RefID > items[j].RefID
		})
		if len(items) > limit {
			items = items[:limit]
		}
		out = items
		return nil
	})
	return out, err
}
