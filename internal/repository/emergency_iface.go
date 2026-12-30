package repository

import (
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// EmergencyRepo covers bounded deferred break-glass notifications,
// post-emergency accountability reports, independent reviews, and session
// frequency/overdue queries used by abuse-protection guards (SEC-013,
// docs/DECISIONS.md §6).
type EmergencyRepo interface {
	InsertBreakGlassNotification(n *domain.BreakGlassNotification) error
	// GetPendingBreakGlassOpenNotice returns the undelivered "opened" notice for
	// sessionID, or nil, nil when none is pending.
	GetPendingBreakGlassOpenNotice(sessionID string) (*domain.BreakGlassNotification, error)
	// DueBreakGlassNotifications lists undelivered notices scheduled at or before now.
	DueBreakGlassNotifications(now time.Time, limit int) ([]*domain.BreakGlassNotification, error)
	// MarkBreakGlassNotificationDelivered records delivery once; false if already delivered.
	MarkBreakGlassNotificationDelivered(id string, at time.Time) (bool, error)
	// CountPendingBreakGlassNotices counts undelivered deferred notices for sessionID.
	CountPendingBreakGlassNotices(sessionID string) (int, error)

	InsertBreakGlassReport(r *domain.BreakGlassReport) error
	// GetBreakGlassReport returns nil, nil when no report has been submitted for sessionID.
	GetBreakGlassReport(sessionID string) (*domain.BreakGlassReport, error)

	InsertBreakGlassReview(r *domain.BreakGlassReview) error
	// ListBreakGlassReviews lists all independent reviews for sessionID, oldest first.
	ListBreakGlassReviews(sessionID string) ([]*domain.BreakGlassReview, error)

	// CountBreakGlassOpenedSince counts sessions of netID opened at or after since.
	CountBreakGlassOpenedSince(netID string, since time.Time) (int, error)
	// ListOverdueUnreportedBreakGlass lists ended sessions of netID whose effective
	// end time (closed_at, or expires_at if still unclosed past expiry) is at or
	// before closedBefore and that have no row in break_glass_reports.
	ListOverdueUnreportedBreakGlass(netID string, closedBefore time.Time) ([]*domain.BreakGlassSession, error)
	// LatestEndedBreakGlass returns the most recently ended session of netID
	// (closed_at set, or expires_at <= now), or nil, nil when none exist.
	LatestEndedBreakGlass(netID string, now time.Time) (*domain.BreakGlassSession, error)
}
