package service

import (
	"context"
	"errors"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Named thresholds for the administrator health page (E11, E16, E19). They only
// choose where to draw lines in a read-only report; no posting rule uses them.
const (
	// HealthMidPercent is the share of the credit limit in use where a member
	// moves from the low band to the middle band.
	HealthMidPercent = 50
	// HealthHighPercent is the share in use from which a member counts as within
	// 10% of their credit limit.
	HealthHighPercent = 90
	// HealthShortWindow and HealthLongWindow are the circulation windows.
	HealthShortWindow = 7 * 24 * time.Hour
	HealthLongWindow  = 30 * 24 * time.Hour

	healthMemberPage = 200
)

// CapacityBands counts active members by the share of their effective credit
// limit in use. Every active member is in exactly one band.
type CapacityBands struct {
	// Low is under HealthMidPercent in use (a member in credit is here).
	Low int
	// Mid is HealthMidPercent up to, not including, HealthHighPercent.
	Mid int
	// High is HealthHighPercent or more, including members at their limit.
	High int
	// NoLimit has an effective credit limit of zero, so no share can be taken.
	NoLimit int
}

// Total is the number of active members counted.
func (b CapacityBands) Total() int { return b.Low + b.Mid + b.High + b.NoLimit }

// CirculationWindow is the completed-trade activity of one window.
type CirculationWindow struct {
	Trades   int
	Amount   int64 // minor units, before later reversals
	Reversed int64 // minor units given back by later reversals
	Members  int   // distinct members who paid or were paid
}

// NetworkHealth is the administrator's aggregate health view of a network. It
// holds counts and totals only: no member, listing, note or trade identifier.
type NetworkHealth struct {
	AsOf time.Time

	// PositiveTotal is the sum of every account in credit and NegativeTotal the
	// sum of every account in debt (zero or negative), system account included.
	// Balanced reports that they offset exactly, which the ledger requires.
	PositiveTotal, NegativeTotal int64
	Balanced                     bool
	// NearLimit counts active members at HealthHighPercent or more of their
	// limit, AtLimit those at 100%.
	NearLimit, AtLimit int
	Bands              CapacityBands

	Week, Month CirculationWindow
}

// usedAtLeast reports whether used credit reaches pct percent of limit: exactly
// used*100 >= limit*pct, computed as used >= ceil(limit*pct/100) so large limits
// cannot overflow.
func usedAtLeast(used, limit, pct int64) bool {
	need := (limit/100)*pct + ((limit%100)*pct+99)/100
	return used >= need
}

// AdminNetworkHealth returns the network health aggregate for administrators.
// It only reads. Effective limits come from Account.EffectiveLimit, the same
// rule the posting check uses.
func (s *Service) AdminNetworkHealth(ctx context.Context, actor domain.Actor, netID string) (*NetworkHealth, error) {
	var out *NetworkHealth
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if err := p.requireAdmin(); err != nil {
			return err
		}
		circ, ok := tx.(store.CirculationRepo)
		if !ok {
			return domain.Errf(domain.CodeInternal, "store does not support the circulation summary")
		}
		now := s.now()
		h := &NetworkHealth{AsOf: now}
		var overflow bool
		add := func(a *domain.Account) {
			if a.Balance > 0 {
				var ok bool
				if h.PositiveTotal, ok = domain.AddChecked(h.PositiveTotal, a.Balance); !ok {
					overflow = true
				}
			} else if a.Balance < 0 {
				var ok bool
				if h.NegativeTotal, ok = domain.AddChecked(h.NegativeTotal, a.Balance); !ok {
					overflow = true
				}
			}
		}
		sys, err := tx.GetSystemAccount(netID)
		if err != nil {
			return err
		}
		add(sys)
		def := p.net.Policy.DefaultCreditLimit
		after := ""
		for {
			ms, err := tx.ListMembers(netID, store.MemberFilter{AfterID: after, Limit: healthMemberPage})
			if err != nil {
				return err
			}
			for _, m := range ms {
				after = m.ID
				a, err := tx.GetAccountByMember(netID, m.ID)
				if errors.Is(err, domain.ErrNotFound) {
					continue
				}
				if err != nil {
					return err
				}
				add(a)
				if m.Status != domain.MemberActive || a.IsSystem {
					continue
				}
				limit := a.EffectiveLimit(def, now)
				var used int64
				if a.Balance < 0 {
					used = -a.Balance
				}
				switch {
				case limit <= 0:
					h.Bands.NoLimit++
				case usedAtLeast(used, limit, HealthHighPercent):
					h.Bands.High++
					h.NearLimit++
					if usedAtLeast(used, limit, 100) {
						h.AtLimit++
					}
				case usedAtLeast(used, limit, HealthMidPercent):
					h.Bands.Mid++
				default:
					h.Bands.Low++
				}
			}
			if len(ms) < healthMemberPage {
				break
			}
		}
		if overflow {
			return domain.Errf(domain.CodeInternal, "balance totals exceed the money range")
		}
		h.Balanced = h.PositiveTotal+h.NegativeTotal == 0
		for _, w := range []struct {
			dst *CirculationWindow
			d   time.Duration
		}{{&h.Week, HealthShortWindow}, {&h.Month, HealthLongWindow}} {
			c, err := circ.CirculationTotals(netID, now.Add(-w.d))
			if err != nil {
				return err
			}
			*w.dst = CirculationWindow{Trades: c.Trades, Amount: c.Amount, Reversed: c.Reversed, Members: c.Members}
		}
		out = h
		return nil
	})
	return out, err
}
