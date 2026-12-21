package service

import (
	"context"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// DisputeSummary is the administrator's aggregate view of a network's
// disputes (E10). It holds counts only: no member, amount, statement or
// rationale. Every count is computed from the dispute tables when it is read.
type DisputeSummary struct {
	AsOf time.Time

	Open, UnderReview, PostingPending, Resolved, Withdrawn int
	// Reversals counts resolved disputes whose decision ordered a reversal.
	Reversals int
	// ResponseOverdue and DecisionOverdue count live (open or under review)
	// disputes past the response deadline without a response, and past the
	// decision target. Each uses the policy bound when that dispute was opened
	// (DEC-012), the same rule the reminders and the dispute view enforce.
	ResponseOverdue, DecisionOverdue int
}

// Total is the number of disputes of any status.
func (d *DisputeSummary) Total() int {
	return d.Open + d.UnderReview + d.PostingPending + d.Resolved + d.Withdrawn
}

// AdminDisputeSummary returns the dispute aggregate for administrators. It
// only reads: it never decides, posts or notifies.
func (s *Service) AdminDisputeSummary(ctx context.Context, actor domain.Actor, netID string) (*DisputeSummary, error) {
	var out *DisputeSummary
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if err := p.requireAdmin(); err != nil {
			return err
		}
		repo, ok := tx.(store.DisputeCountRepo)
		if !ok {
			return domain.Errf(domain.CodeInternal, "store does not support the dispute summary")
		}
		c, err := repo.DisputeCounts(netID)
		if err != nil {
			return err
		}
		sum := &DisputeSummary{AsOf: s.now(), Open: c.Open, UnderReview: c.UnderReview, PostingPending: c.PostingPending,
			Resolved: c.Resolved, Withdrawn: c.Withdrawn, Reversals: c.Reversals}
		after := ""
		for {
			ds, err := tx.ListDisputes(netID, store.DisputeFilter{AfterID: after, Limit: 200,
				Statuses: []domain.DisputeStatus{domain.DisputeOpen, domain.DisputeUnderReview}})
			if err != nil {
				return err
			}
			for _, d := range ds {
				after = d.ID
				resp, err := tx.GetDisputeResponse(netID, d.ID)
				if err != nil {
					return err
				}
				dl, err := s.disputeDeadlines(tx, d, resp != nil)
				if err != nil {
					return err
				}
				if dl.ResponseOverdue {
					sum.ResponseOverdue++
				}
				if dl.DecisionOverdue {
					sum.DecisionOverdue++
				}
			}
			if len(ds) < 200 {
				break
			}
		}
		out = sum
		return nil
	})
	return out, err
}
