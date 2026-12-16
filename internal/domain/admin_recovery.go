package domain

import (
	"strings"
	"time"
)

// Administrator recovery when no administrator is available (GOV-021, T-17).
//
// A recorded, active member of a network that has no active administrator
// (GOV-020, Network.AdminRequired) asks to be appointed. The platform operator
// cannot start the process and cannot appoint on its own authority: two
// different operators must approve the member's request, the second approval
// applies it as an ordinary administrator role assignment, and nothing in the
// ledger changes. Dual approval starts an objection period of 48 hours during
// which any other active member may object once, which stops the procedure; an
// operator finalises it only after the period, if no objection was made and no
// administrator has appeared. This is a separate, dual-approved process; it does
// not use or change ordinary break-glass (SEC-013, DEC-014, A3-F02).

// AdminRecoveryStatus is the state of a recovery request.
type AdminRecoveryStatus string

// Recovery request states. requested and approved are open; the rest are final.
const (
	AdminRecoveryRequested       AdminRecoveryStatus = "requested"        // waiting for a first operator approval
	AdminRecoveryApproved        AdminRecoveryStatus = "approved"         // one operator approved; a second, different one must approve
	AdminRecoveryObjectionPeriod AdminRecoveryStatus = "objection_period" // second approval; members may object until ObjectionEndsAt
	AdminRecoveryObjected        AdminRecoveryStatus = "objected"         // a member objected inside the window: the procedure stopped
	AdminRecoveryApplied         AdminRecoveryStatus = "applied"          // finalised after the window: the requester holds the admin role
	AdminRecoveryRefused         AdminRecoveryStatus = "refused"          // an operator refused it
	AdminRecoveryExpired         AdminRecoveryStatus = "expired"          // not decided by its deadline (DueAt)
	AdminRecoverySuperseded      AdminRecoveryStatus = "superseded"       // another request of the network was applied first
)

// AdminRecoveryTTL bounds how long a request stays open (provisional, 7 days;
// the schema enforces the same maximum). Both approvals must happen within it.
const AdminRecoveryTTL = 7 * 24 * time.Hour

// AdminRecoveryObjectionWindow is the period after the second approval in which
// any active member other than the requester may object (owner direction
// 2026-12-16, NTF-092). An objection stops the procedure.
const AdminRecoveryObjectionWindow = 48 * time.Hour

// AdminRecoveryFinalizeWindow bounds how long an objection period may wait for
// its finalisation: it expires this long after the objection window ends.
const AdminRecoveryFinalizeWindow = 7 * 24 * time.Hour

// Closing reasons recorded by the system (expiry job, supersession).
const (
	AdminRecoveryClosedExpired    = "expired"
	AdminRecoveryClosedSuperseded = "another recovery request was applied"
	AdminRecoveryClosedObjected   = "objected during the objection period"
)

// Audit actions of administrator recovery (GOV-021). Operator steps are
// written at platform scope and at network scope (SEC-013 decision 5).
const (
	ActAdminRecoveryRequested       = "admin_recovery.requested"
	ActAdminRecoveryApproved        = "admin_recovery.approved"         // first of the two approvals
	ActAdminRecoveryObjectionPeriod = "admin_recovery.objection_period" // second approval: the window opens
	ActAdminRecoveryObjected        = "admin_recovery.objected"         // a member objected: terminal
	ActAdminRecoveryApplied         = "admin_recovery.applied"          // finalised: the appointment
	ActAdminRecoveryRefused         = "admin_recovery.refused"
	ActAdminRecoveryExpired         = "admin_recovery.expired"
	ActAdminRecoverySuperseded      = "admin_recovery.superseded"
	ActAdminRecoveryListed          = "admin_recovery.listed" // an operator read requests (SEC-013 a, b)
)

// AdminRecoveryRequest is one member's request to be appointed administrator
// of a network that has none.
type AdminRecoveryRequest struct {
	ID               string
	NetworkID        string
	RequesterID      string // member id; the requester is also the nominee
	Status           AdminRecoveryStatus
	RequestedAt      time.Time
	ExpiresAt        time.Time
	FirstOperator    string // label of the operator who gave the first approval
	FirstReason      string
	FirstApprovedAt  *time.Time
	SecondOperator   string // label of the operator who gave the second approval
	SecondReason     string
	SecondApprovedAt *time.Time
	ObjectionEndsAt  *time.Time // second approval + AdminRecoveryObjectionWindow
	ClosedBy         string     // operator label (applied, refused); "" when the system closed it
	ClosedReason     string
	ClosedAt         *time.Time
	RoleAssignment   string // role_assignments id created by the appointment (applied only)
}

// Open reports whether the request can still be decided.
func (r *AdminRecoveryRequest) Open() bool {
	return r.Status == AdminRecoveryRequested || r.Status == AdminRecoveryApproved || r.Status == AdminRecoveryObjectionPeriod
}

// DueAt is the moment an open request expires. A request waiting in its
// objection period is not bound by ExpiresAt: it expires AdminRecoveryFinalizeWindow
// after the objection window ends, unless an operator finalises it first.
func (r *AdminRecoveryRequest) DueAt() time.Time {
	if r.Status == AdminRecoveryObjectionPeriod && r.ObjectionEndsAt != nil {
		return r.ObjectionEndsAt.Add(AdminRecoveryFinalizeWindow)
	}
	return r.ExpiresAt
}

// StatusAt is the status as of t: an open request at or past its due time reads
// as expired even before the job or an operator call has closed it.
func (r *AdminRecoveryRequest) StatusAt(t time.Time) AdminRecoveryStatus {
	if r.Open() && !t.Before(r.DueAt()) {
		return AdminRecoveryExpired
	}
	return r.Status
}

// SameOperator reports whether two operator labels name the same operator:
// equal after trimming, collapsing inner white space and Unicode case folding.
// It is the distinctness rule of the two approvals.
func SameOperator(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

// AdminRecoveryTermLength is how long an administrator appointed through
// recovery keeps the role (owner direction 2026-12-16). The term is fixed at
// appointment: term end = applied time + this length. While it runs the
// appointee may not grant or revoke the administrator role; when it ends the
// role stops counting as administrator and the operator expiry command revokes it.
const AdminRecoveryTermLength = 14 * 24 * time.Hour

// ActAdminRecoveryTermEnded is audited when the operator expiry command revokes
// a recovery-granted administrator role whose term has ended.
const ActAdminRecoveryTermEnded = "admin_recovery.term_ended"

// AdminRecoveryTerm is the append-only record of a temporary appointment: the
// role assignment a finalised request created and the moment its term ends.
type AdminRecoveryTerm struct {
	ID               string
	NetworkID        string
	RequestID        string
	MemberID         string
	RoleAssignmentID string
	AppliedAt        time.Time
	TermEndsAt       time.Time
}

// Running reports whether the term is in force at t.
func (t AdminRecoveryTerm) Running(at time.Time) bool {
	return at.Before(t.TermEndsAt)
}

// AdminGrant is one live administrator role assignment of a member. TermEndsAt
// is set only for an appointment made through recovery; nil is a lasting grant.
type AdminGrant struct {
	RoleAssignmentID string
	TermEndsAt       *time.Time
}
