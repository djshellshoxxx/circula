package domain

import "time"

// Audit actions for the operator break-glass trail (SEC-013) and for erasure (SEC-018).
const (
	ActBreakGlassOpened          = "break_glass.opened"
	ActBreakGlassClosed          = "break_glass.closed"
	ActBreakGlassExpired         = "break_glass.expired"
	ActBreakGlassRoleGranted     = "break_glass.role_granted"
	ActBreakGlassNoticeDeferred  = "break_glass.notice_deferred"
	ActBreakGlassNoticeDelivered = "break_glass.notice_delivered"
	ActBreakGlassReportSubmitted = "break_glass.report_submitted"
	ActBreakGlassReviewed        = "break_glass.reviewed"
	ActBreakGlassAdminReviewed   = "break_glass.admin_reviewed"
	ActBreakGlassAbuseBlocked    = "break_glass.abuse_blocked"
	ActMemberAnonymised          = "member.anonymised"
	ActOperatorAccountInspected  = "operator.account_inspected"

	BreakGlassMaxTTL                          = 120 * time.Minute // approved maximum (docs/DECISIONS.md §6, SEC-013)
	BreakGlassDefaultTTL                      = 120 * time.Minute
	BreakGlassMaxNotifyDelay                  = 24 * time.Hour   // default maximum notice deferral
	BreakGlassApprovedConditionMaxNotifyDelay = 72 * time.Hour   // hard ceiling under documented approved conditions
	BreakGlassReportSLA                       = 24 * time.Hour   // deadline for post-emergency accountability report
	BreakGlassDefaultMaxSessions24h           = 3                // rolling 24h cap before distinct third-operator escalation is required
	BreakGlassDefaultCooldown                 = 30 * time.Minute // configurable cooldown between consecutive sessions

	BreakGlassClosedByOperator = "closed by operator"
	BreakGlassClosedExpired    = "expired"
)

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
}

// LiveAt reports whether the session grants access at t: not closed and t is
// strictly before the expiry (at the boundary the session is already over).
func (b *BreakGlassSession) LiveAt(t time.Time) bool {
	return b.ClosedAt == nil && t.Before(b.ExpiresAt)
}

// Status is "open", "closed" or "expired" as of t.
func (b *BreakGlassSession) Status(t time.Time) string {
	switch {
	case b.ClosedAt != nil && b.ClosedReason == BreakGlassClosedExpired:
		return "expired"
	case b.ClosedAt != nil:
		return "closed"
	case !t.Before(b.ExpiresAt):
		return "expired"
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
