package repository

import "time"

// ActivitySignal is one velocity or reciprocal-pattern signal (SEC-026). It
// holds member ids and counts, and once resolved the reviewer's outcome and
// short reason. Identity and counts never change; the only update is the
// one-time resolution. Resolved signals are purged 90 days after resolution
// once their counting window has ended, and member erasure deletes the signals that name the member.
// MemberID is the proposer of a velocity signal; for a reciprocal signal the
// pair is ordered so that MemberID < OtherMemberID. PeriodStart is the fixed
// deduplication period (domain.SignalPeriodStart) and Window its length;
// Observed counts the events in the Window that ended at RaisedAt.
type ActivitySignal struct {
	ID, NetworkID, Kind     string
	MemberID, OtherMemberID string // OtherMemberID is "" for velocity
	PeriodStart             time.Time
	Window                  time.Duration
	Observed, Threshold     int
	RaisedAt                time.Time
	// Resolution: zero ResolvedAt means open. ResolvedBy is the member who
	// resolved it; Outcome is no-action or action-taken.
	ResolvedAt                time.Time
	ResolvedBy                string
	Outcome, ResolutionReason string
}

// Open reports whether the signal is still awaiting resolution.
func (s ActivitySignal) Open() bool { return s.ResolvedAt.IsZero() }

// ActivitySignalFilter selects signals for a reviewer; newest first by id.
type ActivitySignalFilter struct {
	Kind string // "" = all kinds
	// Status is "" (all), "open" or "resolved".
	Status string
	// Viewer is the reading member: signals naming them are left out, so a
	// signal is never shown to a member it concerns.
	Viewer  string
	AfterID string
	Limit   int
}

// SignalRepo stores activity signals and answers the counts they are based on.
type SignalRepo interface {
	// CountProposalsSince counts trade proposals created by memberID with
	// proposed_at after since and at or before through (any later status).
	CountProposalsSince(netID, memberID string, since, through time.Time) (int, error)
	// CountCompletedTradesBetween counts the trades completed after since and
	// at or before through in which accountA paid accountB, and the reverse.
	CountCompletedTradesBetween(netID, accountA, accountB string, since, through time.Time) (aToB, bToA int, err error)
	// InsertActivitySignal stores s unless a signal with the same network,
	// kind, members and period exists. inserted is false when nothing was
	// written; the database enforces the uniqueness, so concurrent callers
	// cannot record two signals for one period.
	InsertActivitySignal(s ActivitySignal) (inserted bool, err error)
	ListActivitySignals(netID string, f ActivitySignalFilter) ([]*ActivitySignal, error)
	// GetActivitySignal returns one signal of the network (ErrNotFound otherwise).
	GetActivitySignal(netID, id string) (*ActivitySignal, error)
	// ResolveActivitySignal records the one-time resolution of an open signal.
	// resolved is false when the signal was already resolved or does not exist.
	ResolveActivitySignal(netID, id, by, outcome, reason string, at time.Time) (resolved bool, err error)
	// DeleteResolvedSignalsBefore deletes up to limit signals resolved before
	// cutoff whose counting window ended at or before now, and returns how many
	// per network. A signal whose window is still open is kept: deleting it
	// would free its one-per-period slot and let the same window raise it again.
	DeleteResolvedSignalsBefore(cutoff, now time.Time, limit int) (map[string]int64, error)
	// DeleteSignalsOfMember deletes every signal naming memberID as either
	// member (erasure) and returns how many.
	DeleteSignalsOfMember(netID, memberID string) (int64, error)
	// Savepoint runs fn inside a nested savepoint of the current unit. When fn
	// fails, everything fn wrote is rolled back and the unit stays usable;
	// writes made before the savepoint are kept.
	Savepoint(fn func() error) error
}
