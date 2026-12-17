package service

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Activity signals (SEC-026). After a trade proposal the proposer's velocity
// is evaluated, and after a trade completes the pair's reciprocal pattern;
// both use the network policy in force at that moment (domain/signals.go).
// A signal above the threshold is recorded once per period, audited without
// member subjects and announced to the network's administrators and dispute
// reviewers, except the members it concerns.
//
// Signals never block a trade. The evaluation runs at the end of the
// command's own unit of work, inside a savepoint: any failure rolls back the
// savepoint only, the trade commits as if signals were off, and the failure
// is reported to the SetSignalFailureHandler callback after the commit.

// NotifActivitySignal is the inbox kind telling a reviewer that a signal needs review.
const NotifActivitySignal = "review.activity_signal"

// activitySignalsLink is the reviewer page for signals, inside the network.
const activitySignalsLink = "/review/activity-signals"

// signalFailure is a signal evaluation that failed inside a committed unit.
type signalFailure struct {
	netID, kind string
	err         error
}

// SetSignalFailureHandler installs f (nil removes it). It is called after a
// unit of work commits, once for every activity signal evaluation in it that
// failed and was rolled back, so the operator can log it; the trade itself was
// not affected. f runs on the calling goroutine and must not call back into
// the Service. Call before serving starts.
func (s *Service) SetSignalFailureHandler(f func(netID, kind string, err error)) {
	s.onSignalFailure = f
}

// velocitySignal evaluates the velocity rule for the member who just
// proposed a trade.
func (s *Service) velocitySignal(tx store.Tx, p *principal, memberID string) {
	pol := p.net.Policy
	if !pol.ActivitySignalsEnabled {
		return
	}
	s.signal(tx, p, domain.SignalVelocity, func(now time.Time) (*store.ActivitySignal, error) {
		window := pol.VelocitySignalWindow()
		n, err := tx.CountProposalsSince(p.net.ID, memberID, now.Add(-window), now)
		if err != nil || n <= pol.VelocitySignalProposals {
			return nil, err
		}
		return &store.ActivitySignal{Kind: domain.SignalVelocity, MemberID: memberID, Window: window,
			Observed: n, Threshold: pol.VelocitySignalProposals}, nil
	})
}

// reciprocalSignal evaluates the reciprocal-pattern rule for the parties of
// a trade that just completed.
func (s *Service) reciprocalSignal(tx store.Tx, p *principal, t *domain.Transaction) {
	pol := p.net.Policy
	if !pol.ActivitySignalsEnabled || t.Kind != domain.KindTrade {
		return
	}
	s.signal(tx, p, domain.SignalReciprocal, func(now time.Time) (*store.ActivitySignal, error) {
		window := pol.ReciprocalSignalWindow()
		ab, ba, err := tx.CountCompletedTradesBetween(p.net.ID, t.PayerAccountID, t.PayeeAccountID, now.Add(-window), now)
		if err != nil {
			return nil, err
		}
		n, ok := domain.ReciprocalCount(ab, ba)
		if !ok || n <= pol.ReciprocalSignalTrades {
			return nil, nil
		}
		lo, hi := t.PayerMemberID, t.PayeeMemberID
		if hi < lo {
			lo, hi = hi, lo
		}
		return &store.ActivitySignal{Kind: domain.SignalReciprocal, MemberID: lo, OtherMemberID: hi, Window: window,
			Observed: n, Threshold: pol.ReciprocalSignalTrades}, nil
	})
}

// signal runs one evaluation in a savepoint and records a signal when check
// returns one. It never returns an error: a failure is rolled back and kept
// for the post-commit failure report.
func (s *Service) signal(tx store.Tx, p *principal, kind string, check func(now time.Time) (*store.ActivitySignal, error)) {
	err := tx.Savepoint(func() error {
		now := s.now()
		sig, err := check(now)
		if err != nil || sig == nil {
			return err
		}
		sig.ID, sig.NetworkID, sig.RaisedAt = s.id(), p.net.ID, now
		sig.PeriodStart = domain.SignalPeriodStart(now, sig.Window)
		inserted, err := tx.InsertActivitySignal(*sig)
		if err != nil || !inserted { // already raised in this period
			return err
		}
		// No subjects: the members concerned must not see it in their audit view.
		if err := s.emit(tx, p.net.ID, "", p.actor.RequestID, auditEntry{Type: domain.ActorSystem,
			Action: domain.ActActivitySignalRaised, TargetType: "activity_signal", TargetID: sig.ID,
			After: map[string]any{"kind": sig.Kind, "observed": sig.Observed, "threshold": sig.Threshold,
				"window_minutes": int(sig.Window / time.Minute), "period_start": sig.PeriodStart.UnixMilli()}}); err != nil {
			return err
		}
		return s.notifySignalReviewers(tx, p.net.ID, sig)
	})
	if err != nil {
		s.unit.signalFailures = append(s.unit.signalFailures, signalFailure{netID: p.net.ID, kind: kind, err: err})
	}
}

// notifySignalReviewers tells every active administrator and dispute reviewer
// of the network, except the members the signal concerns, that a signal needs
// review. The notice names no member and no count; the queue holds the detail.
func (s *Service) notifySignalReviewers(tx store.Tx, netID string, sig *store.ActivitySignal) error {
	return s.eachActiveMember(tx, netID, func(m *domain.Member) error {
		if m.ID == sig.MemberID || m.ID == sig.OtherMemberID || (!m.HasRole(domain.RoleAdmin) && !m.HasRole(domain.RoleReviewer)) {
			return nil
		}
		return s.notify(tx, netID, m.ID, NotifActivitySignal, "Activity to review",
			"Unusual activity crossed a review threshold. It is not a finding and did not block any trade.",
			activitySignalsLink, "activity-signal:"+sig.ID)
	})
}

// NotifActivitySignalSettings tells reviewers that the signal settings changed.
const NotifActivitySignalSettings = "review.activity_signal_settings"

func signalSettingsChanged(old, nw domain.Policy) bool {
	return old.ActivitySignalsEnabled != nw.ActivitySignalsEnabled ||
		old.VelocitySignalProposals != nw.VelocitySignalProposals || old.VelocitySignalWindowMinutes != nw.VelocitySignalWindowMinutes ||
		old.ReciprocalSignalTrades != nw.ReciprocalSignalTrades || old.ReciprocalSignalWindowDays != nw.ReciprocalSignalWindowDays
}

// noticeSignalSettings tells the other active administrators and dispute
// reviewers that the activity signal settings were changed, so one
// administrator cannot quietly switch signals off or loosen them (compare
// A3-01). The settings also appear in the members' rules log (GOV-002);
// the change itself is the audited policy.changed event.
func (s *Service) noticeSignalSettings(tx store.Tx, netID, changedBy string) error {
	return s.eachActiveMember(tx, netID, func(m *domain.Member) error {
		if m.ID == changedBy || (!m.HasRole(domain.RoleAdmin) && !m.HasRole(domain.RoleReviewer)) {
			return nil
		}
		return s.notify(tx, netID, m.ID, NotifActivitySignalSettings, "Activity signal settings changed",
			"An administrator changed when activity signals are raised. The activity signals page shows the settings in force.",
			activitySignalsLink, "")
	})
}

// ActivitySignalQuery selects signals for the reviewer queue, newest first.
type ActivitySignalQuery struct {
	Kind   string // "", "velocity" or "reciprocal"
	Status string // "" (all), "open" or "resolved"
	Page   Page
}

// ActivitySignalView is a signal with the current display names of the
// members it concerns (the anonymised name after erasure) and of the
// reviewer who resolved it.
type ActivitySignalView struct {
	*store.ActivitySignal
	MemberName, OtherMemberName, ResolvedByName string
}

// ListActivitySignals lists the network's activity signals (SEC-026) to its
// administrators and dispute reviewers, under their current effective roles
// and the administrator MFA rule. Signals that concern the reader are left
// out. Plain members are refused; outsiders get not-found. The read changes
// nothing.
func (s *Service) ListActivitySignals(ctx context.Context, actor domain.Actor, netID string, q ActivitySignalQuery) ([]ActivitySignalView, error) {
	switch q.Kind {
	case "", domain.SignalVelocity, domain.SignalReciprocal:
	default:
		return nil, domain.Invalid("kind", "must be velocity or reciprocal")
	}
	switch q.Status {
	case "", "open", "resolved":
	default:
		return nil, domain.Invalid("status", "must be open or resolved")
	}
	var out []ActivitySignalView
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if err := p.requireDecider(); err != nil {
			return err
		}
		if err := validatePageIDs(q.Page.AfterID); err != nil {
			return err
		}
		rows, err := tx.ListActivitySignals(netID, store.ActivitySignalFilter{Kind: q.Kind, Status: q.Status, Viewer: p.memberID(),
			AfterID: q.Page.AfterID, Limit: clampPage(q.Page)})
		if err != nil {
			return err
		}
		names := map[string]string{}
		name := func(id string) string {
			if id == "" {
				return ""
			}
			if n, ok := names[id]; ok {
				return n
			}
			if m, err := tx.GetMember(netID, id); err == nil {
				names[id] = m.DisplayName
			}
			return names[id]
		}
		for _, r := range rows {
			out = append(out, ActivitySignalView{ActivitySignal: r, MemberName: name(r.MemberID), OtherMemberName: name(r.OtherMemberID),
				ResolvedByName: name(r.ResolvedBy)})
		}
		return nil
	})
	return out, err
}

// ResolveSignalInput resolves one activity signal.
type ResolveSignalInput struct {
	SignalID       string
	Outcome        string // no-action or action-taken
	Reason         string // required, up to domain.MaxSignalReason characters
	IdempotencyKey string `json:"-"`
}

// ResolveActivitySignal closes an open signal (SEC-026) with a required
// outcome and reason. Administrators and dispute reviewers may resolve it,
// unless the signal names them: such a signal is not found for them, as in
// the list. Resolution is audited (outcome only; the reason stays on the
// signal and is deleted with it after the retention period) and happens once:
// a replay with the same idempotency key returns the stored result, and a
// signal that is already resolved is refused with a conflict. It changes no
// trade and no member.
func (s *Service) ResolveActivitySignal(ctx context.Context, actor domain.Actor, netID string, in ResolveSignalInput) (*ActivitySignalView, error) {
	var out *ActivitySignalView
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if err := p.requireDecider(); err != nil {
			return err
		}
		// A3-F02, DEC-014: break-glass authority reads and stabilises only. Closing a
		// signal removes it from the open queue for good, so it needs a lasting role.
		if err := p.requireLastingDecider(); err != nil {
			return err
		}
		if err := s.requireCredentialCooldown(tx, p.member.PersonID); err != nil { // AUD4-F02
			return err
		}
		out, err = idempotent(s, tx, netID, actor, "signal.resolve", in.IdempotencyKey, in, func() (string, error) {
			if !domain.ValidRecordID(in.SignalID) {
				return "", domain.NotFound("signal")
			}
			sig, err := tx.GetActivitySignal(netID, in.SignalID)
			if err != nil || sig.MemberID == p.memberID() || sig.OtherMemberID == p.memberID() {
				return "", domain.NotFound("signal")
			}
			if err := s.requireNoResetByParty(tx, netID, p.member.PersonID, func(memberID string) error { // AUD4-F02
				if memberID == sig.MemberID || memberID == sig.OtherMemberID {
					return domain.Forbidden("conflict of interest: you were party to this signal")
				}
				return nil
			}); err != nil {
				return "", err
			}
			if in.Outcome != domain.SignalNoAction && in.Outcome != domain.SignalActionTaken {
				return "", domain.Invalid("outcome", "must be no-action or action-taken")
			}
			reason := strings.TrimSpace(in.Reason)
			if reason == "" {
				return "", domain.Invalid("reason", "is required")
			}
			if err := boundedText("reason", reason, domain.MaxSignalReason); err != nil {
				return "", err
			}
			if !sig.Open() {
				return "", domain.InvalidState("signal is already resolved")
			}
			done, err := tx.ResolveActivitySignal(netID, sig.ID, p.memberID(), in.Outcome, reason, s.now())
			if err != nil {
				return "", err
			}
			if !done { // resolved by a concurrent writer between the read and the update
				return "", domain.InvalidState("signal is already resolved")
			}
			// No subjects: the members concerned must not see it in their audit view.
			return sig.ID, s.audit(tx, p, auditEntry{Type: p.actorType(actorRoleOf(p)), Action: domain.ActActivitySignalResolved,
				TargetType: "activity_signal", TargetID: sig.ID, IdemRef: keyRef(in.IdempotencyKey),
				Before: map[string]any{"status": "open"},
				After:  map[string]any{"status": "resolved", "outcome": in.Outcome, "kind": sig.Kind}})
		}, func(id string) (*ActivitySignalView, error) {
			sig, err := tx.GetActivitySignal(netID, id)
			if err != nil {
				return nil, err
			}
			v := &ActivitySignalView{ActivitySignal: sig}
			for id, dst := range map[string]*string{sig.MemberID: &v.MemberName, sig.OtherMemberID: &v.OtherMemberName, sig.ResolvedBy: &v.ResolvedByName} {
				if id == "" {
					continue
				}
				if m, err := tx.GetMember(netID, id); err == nil {
					*dst = m.DisplayName
				}
			}
			return v, nil
		})
		return err
	})
	return out, err
}

// actorRoleOf is the role the resolver acts in for the audit event.
func actorRoleOf(p *principal) domain.ActorType {
	if p.member != nil && p.member.HasRole(domain.RoleAdmin) {
		return domain.ActorAdmin
	}
	return domain.ActorReviewer
}

// signalPurgeLimit bounds one purge run, so the single write unit that also
// records the audit event stays short; the next run continues.
const signalPurgeLimit = 10000

// purgeResolvedSignals deletes signals resolved more than
// domain.SignalRetentionDays ago whose counting window has ended (a signal in
// a window still open is kept, so the window cannot raise it again) and records one system audit event per
// network that lost any, with the count only (SEC-026). It is called by Purge.
func (s *Service) purgeResolvedSignals(ctx context.Context) (int64, error) {
	var total int64
	err := s.update(ctx, func(tx store.Tx) error {
		total = 0
		now := s.now()
		counts, err := tx.DeleteResolvedSignalsBefore(now.Add(-domain.SignalRetentionDays*24*time.Hour), now, signalPurgeLimit)
		if err != nil {
			return err
		}
		nets := make([]string, 0, len(counts))
		for n := range counts {
			nets = append(nets, n)
		}
		sort.Strings(nets)
		for _, n := range nets {
			total += counts[n]
			if err := s.emit(tx, n, "", "", auditEntry{Type: domain.ActorSystem, Action: domain.ActActivitySignalsPurged,
				TargetType: "activity_signal", After: map[string]any{"count": counts[n], "retention_days": domain.SignalRetentionDays}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return total, nil
}
