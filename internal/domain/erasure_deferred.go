package domain

import "time"

// Audit actions for deferred erasure (SEC-018, addendum SEC-018 decision 11).
const (
	ActErasureDeferred           = "erasure.deferred"
	ActErasureDeferralDone       = "erasure.deferral_done"
	ActErasureDeferralSuperseded = "erasure.deferral_superseded"
)

// Reason codes and requester kinds of a deferred erasure. Minimal by design:
// no free text is stored with a deferral.
const (
	DeferralOpenDispute       = "open_dispute"
	DeferralRequestedBySelf   = "self"
	DeferralRequestedByAdmin  = "admin"
	DeferralRequestedBySystem = "system" // the operator CLI (System actor)
)

// ErasureDeferral is an erasure request refused by a live dispute and kept
// until the dispute closes (append-only; completion is an outcome row).
type ErasureDeferral struct {
	ID          string
	NetworkID   string
	MemberID    string
	PersonID    string
	RequestedAt time.Time
	ReasonCode  string // DeferralOpenDispute
	RequestedBy string // DeferralRequestedBySelf, DeferralRequestedByAdmin or DeferralRequestedBySystem
}
