package repository

import (
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// PendingAdjustmentRepo stores dual-control adjustment requests (SEC-011).
type PendingAdjustmentRepo interface {
	InsertPendingAdjustment(p *domain.PendingAdjustment) error
	// GetPendingAdjustment returns not-found for a missing id or another network's id.
	GetPendingAdjustment(netID, id string) (*domain.PendingAdjustment, error)
	// ListPendingAdjustments lists a network's requests newest first by id, keyset after afterID
	// (the smaller ids). Empty statuses means all.
	ListPendingAdjustments(netID string, statuses []domain.PendingStatus, afterID string, limit int) ([]*domain.PendingAdjustment, error)
	// DecidePendingAdjustment moves a pending request to a final status. It reports false when the
	// request was no longer pending (a concurrent decision won), so exactly one decision applies.
	DecidePendingAdjustment(netID, id string, to domain.PendingStatus, by string, at time.Time, txID string) (bool, error)
	// ListExpiredPendingAdjustments returns open requests whose expiry is at or before now,
	// excluding the supplied networks before applying the batch limit (1..500, otherwise 100).
	ListExpiredPendingAdjustments(now time.Time, limit int, excludedNetworkIDs []string) ([]*domain.PendingAdjustment, error)
	// SumDirectAdjustments returns the sum of the amounts of the posted
	// adjustments memberID created alone after since (not those posted on the
	// approval of a pending request), plus their reversals of adjustments
	// (SEC-011 rolling cap, owner decision option C). Amounts are positive,
	// so debits and credits both add; nothing nets out.
	SumDirectAdjustments(netID, memberID string, since time.Time) (int64, error)
}
