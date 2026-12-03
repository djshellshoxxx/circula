package repository

import "time"

// PolicyObjection is a member's objection to an announced policy change
// (GOV-006, GOV-016). It is recorded and shown to administrators; it never
// stops the change.
type PolicyObjection struct {
	ID, NetworkID, MemberID string
	PolicyVersion           int
	Reason                  string // emptied by member erasure
	CreatedAt               time.Time
}

// ObjectionRepo stores policy objections. Like GovRepo it is asserted on the Tx
// by the service.
type ObjectionRepo interface {
	InsertPolicyObjection(o PolicyObjection) error
	// GetPolicyObjectionOf returns the member's objection to a version, or nil.
	GetPolicyObjectionOf(netID, memberID string, version int) (*PolicyObjection, error)
	// ListPolicyObjections lists oldest first, continuing strictly after
	// afterID in (created_at, id) order. version 0 lists every version;
	// memberID "" lists every member.
	ListPolicyObjections(netID string, version int, memberID, afterID string, limit int) ([]PolicyObjection, error)
	// CountPolicyObjections counts the objections to one version.
	CountPolicyObjections(netID string, version int) (int, error)
	// RedactPolicyObjections empties the reason of the member's objections.
	RedactPolicyObjections(netID, memberID string) (int64, error)
}
