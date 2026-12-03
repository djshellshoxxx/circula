package service

import (
	"context"
	"errors"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Activity signals (SEC-026). Collusion and wash trades cannot be prevented in
// software (TA-7, T-19), but unusual patterns can be surfaced for review. A
// scheduled job counts, per network and per fixed window of the network's
// policy:
//
//   - velocity: trades one member proposed (any later outcome), by proposal
//     time, within one window of Policy.SignalVelocityWindowMinutes;
//   - reciprocal: trades completed between the same two members, by
//     completion time, within one window of Policy.SignalReciprocalWindowDays,
//     when the window holds trades in both directions.
//
// A count above the policy threshold ("exceeded": equal to it is not enough)
// raises one signal for that member (pair) and window. Windows are consecutive
// fixed periods counted from the Unix epoch in UTC, so a run repeated within a
// window finds the same row and only raises its observed count. Signals are
// visible to the network's active administrators and dispute reviewers, never
// to a member they name. They block nothing and change no trade, balance or
// ledger entry; the job runs outside every trade's unit of work.

// NotifActivitySignal is the inbox kind telling administrators and reviewers
// that new signals are waiting.
const NotifActivitySignal = "activity.signal"

// Signal kinds, as stored.
const (
	SignalVelocity   = store.SignalVelocity
	SignalReciprocal = store.SignalReciprocal
)

// SignalLookback is the least history each run evaluates. With the current
// and previous window always included, a job that missed runs for up to this
// long still raises the signals of the windows it missed.
const SignalLookback = 48 * time.Hour

type signalRule struct {
	kind      string
	window    time.Duration
	threshold int
	detect    func(store.Tx, string, store.SignalWindow) ([]store.SignalCount, error)
}

func signalRules(p domain.Policy) []signalRule {
	return []signalRule{
		{SignalVelocity, time.Duration(p.SignalVelocityWindowMinutes) * time.Minute, p.SignalVelocityThreshold,
			func(tx store.Tx, netID string, w store.SignalWindow) ([]store.SignalCount, error) {
				return tx.ProposalBursts(netID, w)
			}},
		{SignalReciprocal, time.Duration(p.SignalReciprocalWindowDays) * 24 * time.Hour, p.SignalReciprocalThreshold,
			func(tx store.Tx, netID string, w store.SignalWindow) ([]store.SignalCount, error) {
				return tx.ReciprocalTrades(netID, w)
			}},
	}
}

// SignalWindowStart is the start of the fixed window of length window that
// contains t (after 1970): windows are counted from the Unix epoch in UTC, in
// whole milliseconds, as the store's detector queries count them.
func SignalWindowStart(t time.Time, window time.Duration) time.Time {
	w := window.Milliseconds()
	if w < 1 {
		w = 1
	}
	return time.UnixMilli(t.UnixMilli() / w * w).UTC()
}

// signalFrom is the start of the oldest window a run at now evaluates: the
// window holding now minus the longer of SignalLookback and one window.
func signalFrom(now time.Time, window time.Duration) time.Time {
	look := SignalLookback
	if window > look {
		look = window
	}
	return SignalWindowStart(now.Add(-look), window)
}

// RunActivitySignals raises the activity signals of every active network
// (SEC-026). It is the body of a scheduled job: it takes no actor, skips
// networks that are not active or are frozen, and is safe to run as often as
// wanted because each member (pair) and window has at most one signal. A new
// signal is audited (activity_signal.raised, no member subjects, so the members
// it names do not see it in their own activity log) and the network's active
// administrators and reviewers it does not name get one inbox notice per day.
// It returns the number of signals newly raised.
func (s *Service) RunActivitySignals(ctx context.Context) (int, error) {
	var ids []string
	if err := s.view(ctx, func(tx store.Tx) (err error) {
		ids, err = tx.ListNetworkIDs()
		return err
	}); err != nil {
		return 0, err
	}
	total := 0
	for _, netID := range ids {
		var n int
		err := s.update(ctx, func(tx store.Tx) error {
			n = 0
			net, err := tx.GetNetwork(netID)
			if errors.Is(err, domain.ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			if net.Status != domain.NetworkActive || s.IsFrozen(netID) {
				return nil
			}
			now := s.now()
			var raised []store.ActivitySignal
			for _, r := range signalRules(net.Policy) {
				if r.window <= 0 || r.threshold < 1 {
					continue // unreachable after Policy.Validate; never treat a zero setting as "signal everything"
				}
				counts, err := r.detect(tx, netID, store.SignalWindow{Window: r.window, From: signalFrom(now, r.window),
					Until: now, Threshold: r.threshold})
				if err != nil {
					return err
				}
				for _, c := range counts {
					sig := store.ActivitySignal{ID: s.id(), NetworkID: netID, Kind: r.kind, MemberID: c.MemberID,
						OtherMemberID: c.OtherMemberID, WindowStart: c.WindowStart, WindowEnd: c.WindowStart.Add(r.window),
						Threshold: r.threshold, Observed: c.Count, CreatedAt: now, UpdatedAt: now}
					created, err := tx.RecordActivitySignal(sig)
					if err != nil {
						return err
					}
					if !created {
						continue
					}
					if err := s.emit(tx, netID, "", "job-activity-signals", auditEntry{Type: domain.ActorSystem,
						Action: domain.ActActivitySignal, TargetType: "activity_signal", TargetID: sig.ID,
						After: map[string]any{"kind": sig.Kind, "threshold": sig.Threshold, "observed": sig.Observed,
							"window_start": sig.WindowStart.UnixMilli(), "window_end": sig.WindowEnd.UnixMilli()}}); err != nil {
						return err
					}
					raised = append(raised, sig)
				}
			}
			n = len(raised)
			return s.noticeSignalReaders(tx, netID, raised, now)
		})
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// noticeSignalReaders tells each active administrator and reviewer that new
// signals wait, at most once per UTC day. Someone named by every new signal is
// not told: they cannot see those signals.
func (s *Service) noticeSignalReaders(tx store.Tx, netID string, raised []store.ActivitySignal, now time.Time) error {
	if len(raised) == 0 {
		return nil
	}
	ids, err := deciderIDs(tx, netID)
	if err != nil {
		return err
	}
	dedupe := "activity-signal:" + now.UTC().Format("2006-01-02")
	for _, id := range ids {
		visible := false
		for _, sig := range raised {
			if !signalNames(&sig, id) {
				visible = true
				break
			}
		}
		if !visible {
			continue
		}
		if err := s.notify(tx, netID, id, NotifActivitySignal, "Activity signals to review",
			"New activity signals were raised in this network. They are prompts for review: no trade was blocked or changed.",
			"/review/signals", dedupe); err != nil {
			return err
		}
	}
	return nil
}

func signalNames(sig *store.ActivitySignal, memberID string) bool {
	return memberID != "" && (sig.MemberID == memberID || sig.OtherMemberID == memberID)
}

// ActivitySignalView is a signal with the current display names of the
// members it names (anonymised names after erasure).
type ActivitySignalView struct {
	*store.ActivitySignal
	MemberName, OtherName string
}

// ListActivitySignals lists the network's activity signals, newest first
// (SEC-026). Only active administrators and dispute reviewers of the network
// may read them (with MFA where the network requires it for administrators);
// anyone outside the network gets not-found, a plain member forbidden. A
// signal that names the caller is left out before pagination, so nobody
// reviews a signal about themselves. The read changes nothing.
func (s *Service) ListActivitySignals(ctx context.Context, actor domain.Actor, netID string, pg Page) ([]ActivitySignalView, error) {
	var out []ActivitySignalView
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if err := p.requireDecider(); err != nil {
			return err
		}
		if err := validatePageIDs(pg.AfterID); err != nil {
			return err
		}
		rows, err := tx.ListActivitySignals(netID, store.SignalFilter{ExcludeMemberID: p.memberID(), AfterID: pg.AfterID,
			Limit: clampPage(pg)})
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
			if signalNames(r, p.memberID()) { // defence in depth: the filter already excludes these
				continue
			}
			out = append(out, ActivitySignalView{ActivitySignal: r, MemberName: name(r.MemberID), OtherName: name(r.OtherMemberID)})
		}
		return nil
	})
	return out, err
}
