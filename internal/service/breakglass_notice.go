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
	NotifBreakGlassOpened = "break_glass.opened"
	NotifBreakGlassClosed = "break_glass.closed"
)

const breakGlassNoticeLink = "/admin/break-glass"

func noticeTime(t time.Time) string { return t.UTC().Format("2 Jan 2006 15:04 UTC") }

// noticeBreakGlassOpened names both operators, the reason and the time box.
func (s *Service) noticeBreakGlassOpened(tx store.Tx, b *domain.BreakGlassSession) error {
	body := "Operator: " + b.OperatorLabel + ". Second operator: " + b.SecondOperator + ". Reason: " + b.Reason +
		". Opened " + noticeTime(b.OpenedAt) + ", expires " + noticeTime(b.ExpiresAt) +
		" at the latest. See Operator access for the record."
	return s.notifyMembers(tx, b.NetworkID, true, inboxNotice(NotifBreakGlassOpened,
		"Platform operator access to this network opened", body, breakGlassNoticeLink))
}

// noticeBreakGlassClosed reports a close by the operator (with the operator's
// reason, if any) or an expiry. The second operator label comes from the
// opening event, so it is shown for sessions opened since it was required.
func (s *Service) noticeBreakGlassClosed(tx store.Tx, b *domain.BreakGlassSession, reason string) error {
	second, err := secondOperatorOf(tx, b)
	if err != nil {
		return err
	}
	if second == "" {
		second = "not recorded"
	}
	why := "closed by the operator"
	if b.ClosedReason == domain.BreakGlassClosedExpired {
		why = "expired"
	} else if reason != "" {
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
