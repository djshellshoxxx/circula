package repository

import (
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// ErasureDeferralRepo covers SEC-018 deferred erasure: requests refused by a
// live dispute, kept until the dispute closes.
type ErasureDeferralRepo interface {
	InsertErasureDeferral(d *domain.ErasureDeferral) error
	// GetPendingErasureDeferral returns the member's deferral when it has no
	// outcome yet, nil otherwise.
	GetPendingErasureDeferral(netID, memberID string) (*domain.ErasureDeferral, error)
	// ListPendingErasureDeferrals returns every deferral without an outcome, across networks, oldest first.
	ListPendingErasureDeferrals() ([]domain.ErasureDeferral, error)
	// MarkErasureDeferralDone records the outcome of a deferral (append-only).
	MarkErasureDeferralDone(deferralID string, at time.Time) error
	// SupersedeErasureDeferral records that a self request upgraded the pending
	// deferral to self semantics (append-only; at most once per deferral).
	SupersedeErasureDeferral(deferralID string, at time.Time) error
}
