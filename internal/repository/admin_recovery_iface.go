package repository

import (
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// AdminRecoveryRepo covers administrator recovery requests (GOV-021). Rows are
// never deleted; each state change is a compare-and-set on the current status,
// so of any number of concurrent callers exactly one wins a transition.
type AdminRecoveryRepo interface {
	InsertAdminRecovery(r *domain.AdminRecoveryRequest) error
	// GetAdminRecovery finds a request by id in any network; callers check the network.
	GetAdminRecovery(id string) (*domain.AdminRecoveryRequest, error)
	// ListAdminRecovery lists requests newest first (id descending). netID ""
	// spans every network (operator CLI); openOnly keeps the decidable requests
	// (requested, approved, objection_period); afterID is a keyset cursor.
	ListAdminRecovery(netID string, openOnly bool, afterID string, limit int) ([]*domain.AdminRecoveryRequest, error)
	// ApproveAdminRecoveryFirst records the first approval of a requested
	// request; false when the request was not in the requested state.
	ApproveAdminRecoveryFirst(id, operator, reason string, at time.Time) (bool, error)
	// ApproveAdminRecoverySecond moves an approved request to objection_period,
	// recording the second approval and the end of the objection window; false
	// when it was not approved.
	ApproveAdminRecoverySecond(id, operator, reason string, at, endsAt time.Time) (bool, error)
	// CloseAdminRecovery moves a request from status from to the final status
	// to; false when it was not in from. roleAssignmentID is set only for applied.
	CloseAdminRecovery(id string, from, to domain.AdminRecoveryStatus, by, reason string, at time.Time, roleAssignmentID string) (bool, error)
	// GetOpenAdminRecovery returns the member's open (decidable)
	// request in the network, or nil when there is none. The schema allows at
	// most one; the lookup uses that partial unique index, never a page scan.
	GetOpenAdminRecovery(netID, memberID string) (*domain.AdminRecoveryRequest, error)
	// ExpiredOpenAdminRecovery lists open requests of any network whose due time
	// (domain.AdminRecoveryRequest.DueAt) is at or before now, ascending by id
	// strictly after afterID (keyset).
	ExpiredOpenAdminRecovery(now time.Time, afterID string, limit int) ([]*domain.AdminRecoveryRequest, error)
	// InsertAdminRecoveryTerm records the 14-day term of a finalised appointment.
	InsertAdminRecoveryTerm(t *domain.AdminRecoveryTerm) error
	// EndedAdminRecoveryTerms lists terms of any network that ended at or before
	// now whose role assignment is still live (not yet revoked by the expiry),
	// ascending by term id strictly after afterID (keyset).
	EndedAdminRecoveryTerms(now time.Time, afterID string, limit int) ([]*domain.AdminRecoveryTerm, error)
	// ListActiveAdminRecoveryTerms lists running (unexpired, unrevoked)
	// temporary administrator appointments for netID at now, ordered by
	// term_ends_at ascending then id ascending.
	ListActiveAdminRecoveryTerms(netID string, now time.Time) ([]*domain.AdminRecoveryTerm, error)
}
