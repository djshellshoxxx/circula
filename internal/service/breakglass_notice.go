package service

import (
	"encoding/json"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Break-glass notices to the network's administrators (SEC-013 c, DEC-014
// accepted 2026-12-03). Opening, closing and expiry each send one inbox entry
// to every active administrator (lasting role) of the network, in the same
// unit of work as the session change. The text is fixed apart from the
// operator labels and reasons, which the operator CLI supplies and the
// administrators can already read in the audit log. No notice is withheld:
// "where legally permitted" (SEC-013 c) awaits counsel.

// Notification kinds for break-glass sessions.
const (
	NotifBreakGlassOpened    = "break_glass.opened"
	NotifBreakGlassConfirmed = "break_glass.confirmed"
	NotifBreakGlassClosed    = "break_glass.closed"
)

const breakGlassNoticeLink = "/admin/break-glass"

func noticeTime(t time.Time) string { return t.UTC().Format("2 Jan 2006 15:04 UTC") }

// noticeBreakGlassOpened names both operators, the reason and the time box.
// The session is pending: it says so and gives the confirmation deadline
// (DEC-014 two-person rule, decision 21).
func (s *Service) noticeBreakGlassOpened(tx store.Tx, b *domain.BreakGlassSession) error {
	confirmBy := b.ExpiresAt
	if b.ConfirmBy != nil {
		confirmBy = *b.ConfirmBy
	}
	body := "Operator: " + b.OperatorLabel + ". Second operator: " + b.SecondOperator + ". Reason: " + b.Reason +
		". Opened " + noticeTime(b.OpenedAt) + ". It gives no access until the second operator confirms it with their own" +
		" sign-in, by " + noticeTime(confirmBy) + " at the latest; it expires " + noticeTime(b.ExpiresAt) +
		" at the latest. See Operator access for the record."
	return s.notifyMembers(tx, b.NetworkID, true, inboxNotice(NotifBreakGlassOpened,
		"Platform operator access to this network requested", body, breakGlassNoticeLink))
}

// noticeBreakGlassConfirmed reports that the second operator confirmed the
// session, so it now gives access until it closes or expires.
func (s *Service) noticeBreakGlassConfirmed(tx store.Tx, b *domain.BreakGlassSession) error {
	confirmed := s.now()
	if b.ConfirmedAt != nil {
		confirmed = *b.ConfirmedAt
	}
	body := "Operator: " + b.OperatorLabel + ". Second operator: " + b.SecondOperator + " confirmed the session " +
		noticeTime(confirmed) + ". Reason: " + b.Reason + ". Access is active until " + noticeTime(b.ExpiresAt) +
		" at the latest. See Operator access for the record."
	return s.notifyMembers(tx, b.NetworkID, true, inboxNotice(NotifBreakGlassConfirmed,
		"Platform operator access to this network is active", body, breakGlassNoticeLink))
}

// noticeBreakGlassClosed reports a close by the operator (with the operator's
// reason, if any), an expiry, or a session the second operator never
// confirmed. The second operator label comes from the opening event, so it is
// shown for sessions opened since it was required.
func (s *Service) noticeBreakGlassClosed(tx store.Tx, b *domain.BreakGlassSession, reason string) error {
	second, err := secondOperatorOf(tx, b)
	if err != nil {
		return err
	}
	if second == "" {
		second = "not recorded"
	}
	why := "closed by the operator"
	switch {
	case b.ClosedReason == domain.BreakGlassClosedExpired:
		why = "expired"
	case b.ClosedReason == domain.BreakGlassClosedUnconfirmed:
		why = "not confirmed by the second operator in time"
	case reason != "":
		why += ": " + reason
	}
	closed := s.now()
	if b.ClosedAt != nil {
		closed = *b.ClosedAt
	}
	body := "Operator: " + b.OperatorLabel + ". Second operator: " + second + ". Reason for access: " + b.Reason +
		". Opened " + noticeTime(b.OpenedAt) + ", ended " + noticeTime(closed) + " (" + why + ")."
	return s.notifyMembers(tx, b.NetworkID, true, inboxNotice(NotifBreakGlassClosed,
		"Platform operator access to this network ended", body, breakGlassNoticeLink))
}

// secondOperatorOf reads the second operator label of a session from its
// platform-scope break_glass.opened event (no schema change). Sessions opened
// before the label was required have none ("").
func secondOperatorOf(tx store.Tx, b *domain.BreakGlassSession) (string, error) {
	evs, err := tx.ListAudit("", store.AuditFilter{Action: domain.ActBreakGlassOpened, TargetID: b.ID, Limit: 1})
	if err != nil || len(evs) == 0 {
		return "", err
	}
	var after struct {
		Second string `json:"second_operator"`
	}
	// An unreadable summary shows no label rather than blocking a close, an
	// expiry or the listing; the event itself is untouched.
	if json.Unmarshal([]byte(evs[0].SummaryAfter), &after) != nil {
		after.Second = ""
	}
	return after.Second, nil
}
