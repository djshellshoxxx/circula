package domain

// Audit action identifiers for dispute responses and re-reviews (FR-076,
// FR-078) and abuse reports (FR-024).
const (
	ActDisputeResponded      = "dispute.responded"
	ActDisputeReReviewAsked  = "dispute.rereview_requested"
	ActDisputeReReviewDecide = "dispute.rereview_decided"
	ActReportCreated         = "report.created"
	ActReportHandled         = "report.handled"
)

// ActActivitySignalRaised records a velocity or reciprocal-pattern signal
// (SEC-026). The event has no member subjects, so the members it concerns do
// not see it in their own audit view; its summary carries counts only.
const ActActivitySignalRaised = "activity_signal.raised"

// ActActivitySignalResolved records the resolution of a signal by an
// administrator or dispute reviewer it does not name (SEC-026). The reason
// stays on the signal row, which is deleted after the retention period; the
// event keeps the outcome only, so no free text outlives the signal.
const ActActivitySignalResolved = "activity_signal.resolved"

// ActActivitySignalsPurged is the system event the purge job records once per
// run and network that deleted resolved signals past retention (SEC-026). It
// carries a count only.
const ActActivitySignalsPurged = "activity_signal.purged"

// Signal resolution outcomes (SEC-026).
const (
	SignalNoAction    = "no-action"
	SignalActionTaken = "action-taken"
)

// SignalRetentionDays is how long a resolved signal is kept (SEC-026). An
// unresolved signal is kept until it is resolved.
const SignalRetentionDays = 90

// MaxSignalReason bounds the resolution reason, in characters.
const MaxSignalReason = 500
