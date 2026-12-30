package repository

import (
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// AuthorityRepo covers configurable operator authorization (identities,
// multi-party requests and immutable approvals) and narrowly scoped,
// time-limited, revocable authority delegations.
type AuthorityRepo interface {
	// Operator identity roster
	InsertOperatorIdentity(op *domain.OperatorIdentity) error
	GetOperatorIdentityByLabel(label string) (*domain.OperatorIdentity, error)
	ListOperatorIdentities(activeOnly bool) ([]*domain.OperatorIdentity, error)
	RevokeOperatorIdentity(id string, at time.Time, reason string) (bool, error)

	// Operator authorization requests and approvals
	InsertOperatorAuthRequest(r *domain.OperatorAuthRequest) error
	GetOperatorAuthRequest(id string) (*domain.OperatorAuthRequest, error)
	ListOperatorAuthRequests(netID string, status domain.OperatorAuthStatus, afterID string, limit int) ([]*domain.OperatorAuthRequest, error)
	ExpiredOpenOperatorAuthRequests(now time.Time, limit int) ([]*domain.OperatorAuthRequest, error)
	TransitionOperatorAuthRequest(id string, from, to domain.OperatorAuthStatus, decidedAt, consumedAt *time.Time, consumedBy string) (bool, error)
	InsertOperatorAuthApproval(a *domain.OperatorAuthApproval, operatorNorm string) error
	ListOperatorAuthApprovals(requestID string) ([]*domain.OperatorAuthApproval, error)

	// Authority delegations
	InsertDelegation(d *domain.AuthorityDelegation) error
	GetDelegation(netID, id string) (*domain.AuthorityDelegation, error)
	RevokeDelegation(netID, id, revokedBy, reason string, at time.Time) (bool, error)
	ListDelegations(netID, granteeMemberID string, activeOnly bool, now time.Time, afterID string, limit int) ([]*domain.AuthorityDelegation, error)
	LiveDelegationScopes(netID, memberID string, now time.Time) ([]domain.DelegatedScope, error)
	ExpiredOpenDelegations(now time.Time, limit int) ([]*domain.AuthorityDelegation, error)
}
