package domain

import "time"

// Audit actions for the operator break-glass trail (SEC-013) and for erasure (SEC-018).
const (
	ActBreakGlassOpened        = "break_glass.opened"
	ActBreakGlassClosed        = "break_glass.closed"
	ActBreakGlassExpired       = "break_glass.expired"
	ActBreakGlassRoleGranted   = "break_glass.role_granted"
	ActMemberAnonymised        = "member.anonymised"
	BreakGlassMaxTTL           = 4 * time.Hour // hard maximum (DEC-014, ARC-009)
	BreakGlassDefaultTTL       = 4 * time.Hour
	BreakGlassClosedByOperator = "closed by operator"
	BreakGlassClosedExpired    = "expired"

	// Technical two-person rule (DEC-014, addenda/SEC-013 decisions 15 to 21).
	ActBreakGlassConfirmed      = "break_glass.confirmed"
	ActBreakGlassConfirmRefused = "break_glass.confirm_refused"
	ActBreakGlassOpenRefused    = "break_glass.open_refused"
	ActBreakGlassUnconfirmed    = "break_glass.unconfirmed"
	ActPlatformOperatorEnrolled = "platform_operator.enrolled"
	ActPlatformOperatorDisabled = "platform_operator.disabled"
	ActPlatformOperatorRefused  = "platform_operator.refused"
	// BreakGlassConfirmWindow is how long a pending session waits for the
	// named second operator. It never runs past the session's expiry.
	BreakGlassConfirmWindow     = 15 * time.Minute
	BreakGlassClosedUnconfirmed = "not confirmed"
	PlatformOperatorActive      = "active"
	PlatformOperatorDisabled    = "disabled"
)

// PlatformOperator is a registered member of platform staff who may open or
// confirm break-glass sessions (DEC-014). It is not a person account.
type PlatformOperator struct {
	ID         string
	Name       string
	Status     string
	CreatedAt  time.Time
	DisabledAt *time.Time
}

// Active reports whether the operator may still authenticate.
func (o *PlatformOperator) Active() bool { return o.Status == PlatformOperatorActive }

// BreakGlassRequest is the two-person record of a session opened since
// migration 0030: who opened it, who must confirm it, by when, and the hash
// of its single-use confirmation code (never the code itself).
type BreakGlassRequest struct {
	SessionID        string
	OperatorID       string
	SecondOperatorID string
	CodeHash         string
	ConfirmBy        time.Time
}

// BreakGlassSession is one time-boxed operator access record (SEC-013).
type BreakGlassSession struct {
	ID            string
	NetworkID     string
	OperatorLabel string
	Reason        string
	OpenedAt      time.Time
	ExpiresAt     time.Time
	ClosedAt      *time.Time
	ClosedReason  string
	// SecondOperator is the approving staff member's label (SEC-013 a). It
	// is not a column: it lives in the break_glass.opened audit event and is
	// filled only by the service calls that say so.
	SecondOperator string
	// ConfirmBy is the end of the confirmation window; nil for a session
	// opened before the two-person rule (it can never be confirmed).
	ConfirmBy *time.Time
	// ConfirmedAt is when the named second operator confirmed; nil while
	// pending. Only a confirmed session grants anything (DEC-014).
	ConfirmedAt *time.Time
}

// LiveAt reports whether the session grants access at t: confirmed by the
// second operator, not closed, and t strictly before the expiry (at the
// boundary the session is already over).
func (b *BreakGlassSession) LiveAt(t time.Time) bool {
	return b.ConfirmedAt != nil && b.ClosedAt == nil && t.Before(b.ExpiresAt)
}

// Status is "pending", "open", "closed", "expired" or "unconfirmed" as of t.
// A session never confirmed in time is "unconfirmed", whether or not the lazy
// close or the job has recorded that yet.
func (b *BreakGlassSession) Status(t time.Time) string {
	switch {
	case b.ClosedAt != nil && b.ClosedReason == BreakGlassClosedExpired:
		return "expired"
	case b.ClosedAt != nil && b.ClosedReason == BreakGlassClosedUnconfirmed:
		return "unconfirmed"
	case b.ClosedAt != nil:
		return "closed"
	case b.ConfirmedAt == nil && (b.ConfirmBy == nil || !t.Before(*b.ConfirmBy)):
		return "unconfirmed"
	case !t.Before(b.ExpiresAt):
		return "expired"
	case b.ConfirmedAt == nil:
		return "pending"
	}
	return "open"
}

// BreakGlassGrant is a temporary role on a member, in force only while its session is live.
type BreakGlassGrant struct {
	ID        string
	SessionID string
	NetworkID string
	MemberID  string
	Role      Role
	GrantedAt time.Time
}

// ErasureRecord notes that a member's personal data was anonymised. It holds no personal data.
type ErasureRecord struct {
	MemberID     string
	NetworkID    string
	PersonID     string
	ErasedAt     time.Time
	PersonErased bool
}
