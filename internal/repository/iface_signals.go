package repository

import "time"

// Activity signal kinds (SEC-026).
const (
	SignalVelocity   = "velocity"   // one member proposed many trades in one window
	SignalReciprocal = "reciprocal" // two members traded with each other, both ways, many times in one window
)

// ActivitySignal is a review prompt for the network's administrators and
// dispute reviewers (SEC-026). It names members and counts only; it never
// holds member-written text and never changes a trade or the ledger. One row
// exists per network, kind, member (pair) and window; a later run may only
// raise Observed.
type ActivitySignal struct {
	ID, NetworkID, Kind string
	// MemberID is the proposer (velocity) or the lower member id of the pair
	// (reciprocal). OtherMemberID is empty for velocity and the higher member
	// id of the pair for reciprocal signals.
	MemberID, OtherMemberID string
	WindowStart, WindowEnd  time.Time
	// Threshold is the network setting the count exceeded when the signal
	// was raised; Observed is the highest count seen in the window.
	Threshold, Observed  int
	CreatedAt, UpdatedAt time.Time
}

// SignalCount is one member (or pair) whose count in one fixed window exceeds
// the threshold the detector query was given.
type SignalCount struct {
	MemberID, OtherMemberID string
	WindowStart             time.Time
	Count                   int
}

// SignalWindow selects the fixed windows a detector query evaluates: windows
// of length Window counted from the Unix epoch, starting at or after From,
// with events at or before Until (later, clock-skewed events are ignored).
type SignalWindow struct {
	Window      time.Duration
	From, Until time.Time
	Threshold   int
}

// SignalFilter selects activity signals, newest first by id.
type SignalFilter struct {
	// ExcludeMemberID leaves out signals that name this member, so a reader
	// never sees a signal about themselves. Applied before pagination.
	ExcludeMemberID string
	AfterID         string
	Limit           int
}

// SignalRepo stores and detects activity signals (SEC-026). Every query is
// scoped to one network.
type SignalRepo interface {
	// ProposalBursts counts trade proposals by the member who created them,
	// per fixed window, and returns the members and windows whose count is
	// above w.Threshold, oldest window first.
	ProposalBursts(netID string, w SignalWindow) ([]SignalCount, error)
	// ReciprocalTrades counts completed trades between two members, by
	// completion time, per fixed window, and returns the pairs and windows
	// whose count is above w.Threshold and that include trades in both
	// directions, oldest window first. The pair is ordered by member id.
	ReciprocalTrades(netID string, w SignalWindow) ([]SignalCount, error)
	// RecordActivitySignal inserts the signal for its network, kind, members
	// and window, or, when one exists, raises its observed count and update
	// time if the new count is higher. created reports an insert.
	RecordActivitySignal(sig ActivitySignal) (created bool, err error)
	// ListActivitySignals lists the network's signals, newest first.
	ListActivitySignals(netID string, f SignalFilter) ([]*ActivitySignal, error)
}
