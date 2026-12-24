package domain

import "time"

// Constants for post-emergency break-glass notifications, reports and reviews.
const (
	BreakGlassNoticeOpened = "opened"
	BreakGlassNoticeClosed = "closed"

	RemediationResolved         = "resolved"
	RemediationMonitoring       = "monitoring"
	RemediationFollowUpRequired = "follow_up_required"

	ReviewerTypeOperator     = "operator"
	ReviewerTypeNetworkAdmin = "network_admin"

	ReviewOutcomeCompliant          = "compliant"
	ReviewOutcomeConcernsNoted      = "concerns_noted"
	ReviewOutcomeEscalationRequired = "escalation_required"
)

// BreakGlassNotification records a bounded deferred administrator notice for a
// break-glass session (SEC-013, docs/DECISIONS.md §6).
type BreakGlassNotification struct {
	ID                       string
	SessionID                string
	NetworkID                string
	EventKind                string // "opened" or "closed"
	ScheduledFor             time.Time
	DelayCondition           string
	ApprovedBySecondOperator string
	DeliveredAt              *time.Time
	CreatedAt                time.Time
}

// BreakGlassReport is the single immutable post-emergency accountability report
// for a closed or expired break-glass session.
type BreakGlassReport struct {
	ID                  string
	SessionID           string
	NetworkID           string
	AuthorOperator      string
	ActionsSummary      string
	DataAccessedSummary string
	RemediationStatus   string // resolved | monitoring | follow_up_required
	FollowUpNotes       string
	SubmittedAt         time.Time
}

// BreakGlassReview is an append-only independent review of a completed
// break-glass session by either a distinct platform operator or a lasting
// network administrator.
type BreakGlassReview struct {
	ID               string
	SessionID        string
	NetworkID        string
	ReviewerType     string // operator | network_admin
	ReviewerLabel    string // set for operator reviews
	ReviewerMemberID string // set for network_admin reviews
	Outcome          string // compliant | concerns_noted | escalation_required
	Findings         string
	ReviewedAt       time.Time
}

// BreakGlassAccountability bundles a break-glass session with its deferred
// notice status, accountability report, SLA overdue state, and independent
// reviews for read-only inspection.
type BreakGlassAccountability struct {
	Session         *BreakGlassSession
	Report          *BreakGlassReport
	ReportDueAt     *time.Time
	Overdue         bool
	PendingNotices  int
	OperatorReviews []*BreakGlassReview
	AdminReviews    []*BreakGlassReview
}
