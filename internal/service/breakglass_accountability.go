package service

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

const (
	// NotifBreakGlassReport notifies lasting network administrators when a
	// post-emergency accountability report is submitted.
	NotifBreakGlassReport = "break_glass.report_submitted"
	// NotifBreakGlassReviewed notifies lasting network administrators when an
	// independent operator review is recorded for a break-glass session.
	NotifBreakGlassReviewed = "break_glass.reviewed"

	maxAccountabilityTextLen = 1000
)

// BreakGlassReportInput submits the single immutable accountability report for
// a closed or expired break-glass session.
type BreakGlassReportInput struct {
	SessionID           string
	AuthorOperator      string
	ActionsSummary      string
	DataAccessedSummary string
	RemediationStatus   string
	FollowUpNotes       string
}

// BreakGlassReviewInput records an independent operator review of a completed
// break-glass session.
type BreakGlassReviewInput struct {
	SessionID        string
	ReviewerOperator string
	Outcome          string
	Findings         string
}

// AdminBreakGlassReviewInput records an independent review/attestation by a
// lasting active network administrator on a completed break-glass session of
// their own network.
type AdminBreakGlassReviewInput struct {
	SessionID string
	Outcome   string
	Findings  string
}

func sameOperator(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func validateBoundedRequired(field, raw string, max int) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", domain.Invalid(field, "required")
	}
	return validateBoundedOptional(field, v, max)
}

func validateBoundedOptional(field, raw string, max int) (string, error) {
	v := strings.TrimSpace(raw)
	if utf8.RuneCountInString(v) > max {
		return "", domain.Invalid(field, fmt.Sprintf("must be at most %d characters", max))
	}
	for _, r := range v {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return "", domain.Invalid(field, "must not contain control characters")
		}
	}
	return v, nil
}

func validateNotifyDelay(delay time.Duration, rawCond string) (string, error) {
	if delay < 0 {
		return "", domain.Invalid("notify_delay", "must not be negative")
	}
	cond := strings.TrimSpace(rawCond)
	if cond != "" {
		var err error
		cond, err = cleanLabel("notify_delay_condition", cond, 80)
		if err != nil {
			return "", err
		}
	}
	if delay > domain.BreakGlassApprovedConditionMaxNotifyDelay {
		return "", domain.Invalid("notify_delay", "must not exceed 72 hours under any condition")
	}
	if delay > domain.BreakGlassMaxNotifyDelay && cond == "" {
		return "", domain.Invalid("notify_delay_condition", "required when notification delay exceeds 24 hours")
	}
	return cond, nil
}

func validateRemediationStatus(raw string) (string, error) {
	switch s := strings.TrimSpace(raw); s {
	case domain.RemediationResolved, domain.RemediationMonitoring, domain.RemediationFollowUpRequired:
		return s, nil
	default:
		return "", domain.Invalid("remediation_status", "must be resolved, monitoring, or follow_up_required")
	}
}

func validateReviewOutcome(raw string) (string, error) {
	switch s := strings.TrimSpace(raw); s {
	case domain.ReviewOutcomeCompliant, domain.ReviewOutcomeConcernsNoted, domain.ReviewOutcomeEscalationRequired:
		return s, nil
	default:
		return "", domain.Invalid("outcome", "must be compliant, concerns_noted, or escalation_required")
	}
}

// scheduleDeferredBreakGlassNotice persists a bounded deferred notice row and
// records break_glass.notice_deferred at platform scope only.
func (s *Service) scheduleDeferredBreakGlassNotice(tx store.Tx, actor domain.Actor, b *domain.BreakGlassSession, eventKind string, scheduledFor time.Time, delayCondition, secondOperator string, now time.Time) error {
	n := &domain.BreakGlassNotification{
		ID:                       s.id(),
		SessionID:                b.ID,
		NetworkID:                b.NetworkID,
		EventKind:                eventKind,
		ScheduledFor:             scheduledFor,
		DelayCondition:           delayCondition,
		ApprovedBySecondOperator: secondOperator,
		CreatedAt:                now,
	}
	if err := tx.InsertBreakGlassNotification(n); err != nil {
		return err
	}
	after := map[string]any{
		"notification_id": n.ID,
		"network_id":      b.NetworkID,
		"event_kind":      eventKind,
		"operator":        b.OperatorLabel,
		"second_operator": secondOperator,
		"scheduled_for":   scheduledFor.UnixMilli(),
		"delay_ms":        scheduledFor.Sub(now).Milliseconds(),
	}
	if delayCondition != "" {
		after["delay_condition"] = delayCondition
	}
	return s.auditPlatform(tx, actor, auditEntry{
		Type:       domain.ActorOperator,
		Action:     domain.ActBreakGlassNoticeDeferred,
		TargetType: "break_glass",
		TargetID:   b.ID,
		After:      after,
	})
}

// DeliverDueBreakGlassNotices delivers every undelivered deferred break-glass
// notice whose scheduled_for timestamp has arrived (now >= scheduled_for),
// sending the administrator inbox notices and auditing
// break_glass.notice_delivered at platform and network scope. System actor only.
func (s *Service) DeliverDueBreakGlassNotices(ctx context.Context, actor domain.Actor) (int, error) {
	if err := requireSystem(actor); err != nil {
		return 0, err
	}
	total := 0
	for {
		delivered := 0
		err := s.update(ctx, func(tx store.Tx) error {
			now := s.now()
			due, err := tx.DueBreakGlassNotifications(now, 100)
			if err != nil {
				return err
			}
			for _, n := range due {
				ok, err := tx.MarkBreakGlassNotificationDelivered(n.ID, now)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
				b, err := tx.GetBreakGlass(n.SessionID)
				if err != nil {
					return err
				}
				second := n.ApprovedBySecondOperator
				if second == "" {
					if second, err = secondOperatorOf(tx, b); err != nil {
						return err
					}
				}
				b.SecondOperator = second
				switch n.EventKind {
				case domain.BreakGlassNoticeOpened:
					if err := s.noticeBreakGlassOpened(tx, b); err != nil {
						return err
					}
				case domain.BreakGlassNoticeClosed:
					reason := b.ClosedReason
					if reason == domain.BreakGlassClosedByOperator {
						reason = ""
					}
					if err := s.noticeBreakGlassClosed(tx, b, reason); err != nil {
						return err
					}
				}
				after := map[string]any{
					"notification_id": n.ID,
					"event_kind":      n.EventKind,
					"scheduled_for":   n.ScheduledFor.UnixMilli(),
					"delivered_at":    now.UnixMilli(),
					"operator":        b.OperatorLabel,
				}
				if second != "" {
					after["second_operator"] = second
				}
				if n.DelayCondition != "" {
					after["delay_condition"] = n.DelayCondition
				}
				if err := s.auditBreakGlass(tx, actor, b.NetworkID, auditEntry{
					Action:     domain.ActBreakGlassNoticeDelivered,
					TargetType: "break_glass",
					TargetID:   b.ID,
					After:      after,
				}); err != nil {
					return err
				}
				delivered++
			}
			return nil
		})
		if err != nil {
			return total, err
		}
		total += delivered
		if delivered < 100 {
			return total, nil
		}
	}
}

// SubmitBreakGlassReport records the single immutable post-emergency
// accountability report for a closed or expired session. System actor only.
func (s *Service) SubmitBreakGlassReport(ctx context.Context, actor domain.Actor, in BreakGlassReportInput) (*domain.BreakGlassReport, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	sid := strings.TrimSpace(in.SessionID)
	if sid == "" {
		return nil, domain.Invalid("session_id", "required")
	}
	author, err := cleanLabel("author_operator", in.AuthorOperator, 80)
	if err != nil {
		return nil, err
	}
	actions, err := validateBoundedRequired("actions_summary", in.ActionsSummary, maxAccountabilityTextLen)
	if err != nil {
		return nil, err
	}
	dataAccessed, err := validateBoundedRequired("data_accessed_summary", in.DataAccessedSummary, maxAccountabilityTextLen)
	if err != nil {
		return nil, err
	}
	remediation, err := validateRemediationStatus(in.RemediationStatus)
	if err != nil {
		return nil, err
	}
	followUp, err := validateBoundedOptional("follow_up_notes", in.FollowUpNotes, maxAccountabilityTextLen)
	if err != nil {
		return nil, err
	}
	var out *domain.BreakGlassReport
	err = s.update(ctx, func(tx store.Tx) error {
		if _, err := s.closeExpired(tx, actor, 100); err != nil {
			return err
		}
		b, err := tx.GetBreakGlass(sid)
		if err != nil {
			return domain.NotFound("break-glass session")
		}
		now := s.now()
		if b.Status(now) == "open" {
			return domain.InvalidState("break-glass session must be closed or expired before submitting a report")
		}
		if existing, err := tx.GetBreakGlassReport(b.ID); err != nil {
			return err
		} else if existing != nil {
			return domain.Errf(domain.CodeConflict, "accountability report already submitted for this session")
		}
		rep := &domain.BreakGlassReport{
			ID:                  s.id(),
			SessionID:           b.ID,
			NetworkID:           b.NetworkID,
			AuthorOperator:      author,
			ActionsSummary:      actions,
			DataAccessedSummary: dataAccessed,
			RemediationStatus:   remediation,
			FollowUpNotes:       followUp,
			SubmittedAt:         now,
		}
		if err := tx.InsertBreakGlassReport(rep); err != nil {
			return err
		}
		out = rep
		after, err := attachBreakGlassAttribution(tx, b, "", false, map[string]any{
			"report_id":          rep.ID,
			"author_operator":    author,
			"remediation_status": remediation,
			"submitted_at":       now.UnixMilli(),
		})
		if err != nil {
			return err
		}
		if err := s.auditBreakGlass(tx, actor, b.NetworkID, auditEntry{
			Action:     domain.ActBreakGlassReportSubmitted,
			TargetType: "break_glass",
			TargetID:   b.ID,
			After:      after,
		}); err != nil {
			return err
		}
		body := fmt.Sprintf("Accountability report submitted by %s for break-glass session %s (remediation: %s). See Operator access for the record.",
			author, b.ID, remediation)
		return s.notifyMembers(tx, b.NetworkID, true, inboxNotice(NotifBreakGlassReport,
			"Post-emergency accountability report submitted", body, breakGlassNoticeLink))
	})
	return out, err
}

// ReviewBreakGlassSession records an independent operator review of a completed
// break-glass session. The reviewer must differ from the session's operator,
// second operator, and report author. System actor only.
func (s *Service) ReviewBreakGlassSession(ctx context.Context, actor domain.Actor, in BreakGlassReviewInput) (*domain.BreakGlassReview, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	sid := strings.TrimSpace(in.SessionID)
	if sid == "" {
		return nil, domain.Invalid("session_id", "required")
	}
	reviewer, err := cleanLabel("reviewer_operator", in.ReviewerOperator, 80)
	if err != nil {
		return nil, err
	}
	outcome, err := validateReviewOutcome(in.Outcome)
	if err != nil {
		return nil, err
	}
	findings, err := validateBoundedRequired("findings", in.Findings, maxAccountabilityTextLen)
	if err != nil {
		return nil, err
	}
	var out *domain.BreakGlassReview
	err = s.update(ctx, func(tx store.Tx) error {
		if _, err := s.closeExpired(tx, actor, 100); err != nil {
			return err
		}
		b, err := tx.GetBreakGlass(sid)
		if err != nil {
			return domain.NotFound("break-glass session")
		}
		now := s.now()
		if b.Status(now) == "open" {
			return domain.InvalidState("break-glass session must be closed or expired before review")
		}
		second, err := secondOperatorOf(tx, b)
		if err != nil {
			return err
		}
		rep, err := tx.GetBreakGlassReport(b.ID)
		if err != nil {
			return err
		}
		if sameOperator(reviewer, b.OperatorLabel) {
			return domain.Forbidden("reviewer must be independent of the session operator")
		}
		if second != "" && sameOperator(reviewer, second) {
			return domain.Forbidden("reviewer must be independent of the second operator")
		}
		if rep != nil && sameOperator(reviewer, rep.AuthorOperator) {
			return domain.Forbidden("reviewer must be independent of the report author")
		}
		if rep == nil && outcome != domain.ReviewOutcomeEscalationRequired {
			return domain.InvalidState("accountability report must be submitted before review (or use outcome escalation_required)")
		}
		rev := &domain.BreakGlassReview{
			ID:            s.id(),
			SessionID:     b.ID,
			NetworkID:     b.NetworkID,
			ReviewerType:  domain.ReviewerTypeOperator,
			ReviewerLabel: reviewer,
			Outcome:       outcome,
			Findings:      findings,
			ReviewedAt:    now,
		}
		if err := tx.InsertBreakGlassReview(rev); err != nil {
			return err
		}
		out = rev
		after, err := attachBreakGlassAttribution(tx, b, "", false, map[string]any{
			"review_id":         rev.ID,
			"reviewer_operator": reviewer,
			"outcome":           outcome,
			"has_report":        rep != nil,
			"reviewed_at":       now.UnixMilli(),
		})
		if err != nil {
			return err
		}
		if err := s.auditBreakGlass(tx, actor, b.NetworkID, auditEntry{
			Action:     domain.ActBreakGlassReviewed,
			TargetType: "break_glass",
			TargetID:   b.ID,
			After:      after,
		}); err != nil {
			return err
		}
		body := fmt.Sprintf("Independent review by %s recorded for break-glass session %s (outcome: %s).",
			reviewer, b.ID, outcome)
		return s.notifyMembers(tx, b.NetworkID, true, inboxNotice(NotifBreakGlassReviewed,
			"Independent review of break-glass session recorded", body, breakGlassNoticeLink))
	})
	return out, err
}

// RecordAdminBreakGlassReview lets a lasting active network administrator
// record an independent review or attestation on a completed break-glass
// session of their own network. Break-glass-only administrators are refused.
func (s *Service) RecordAdminBreakGlassReview(ctx context.Context, actor domain.Actor, netID string, in AdminBreakGlassReviewInput) (*domain.BreakGlassReview, error) {
	sid := strings.TrimSpace(in.SessionID)
	if sid == "" {
		return nil, domain.Invalid("session_id", "required")
	}
	outcome, err := validateReviewOutcome(in.Outcome)
	if err != nil {
		return nil, err
	}
	findings, err := validateBoundedRequired("findings", in.Findings, maxAccountabilityTextLen)
	if err != nil {
		return nil, err
	}
	var out *domain.BreakGlassReview
	err = s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if p.actor.System {
			return domain.Forbidden("administrator role required")
		}
		if err := p.requireAdmin(); err != nil {
			return err
		}
		if err := p.requireLasting(); err != nil {
			return err
		}
		b, err := tx.GetBreakGlass(sid)
		if err != nil || b.NetworkID != netID {
			return domain.NotFound("break-glass session")
		}
		now := s.now()
		if b.Status(now) == "open" {
			return domain.InvalidState("break-glass session must be closed or expired before review")
		}
		rev := &domain.BreakGlassReview{
			ID:               s.id(),
			SessionID:        b.ID,
			NetworkID:        netID,
			ReviewerType:     domain.ReviewerTypeNetworkAdmin,
			ReviewerMemberID: p.memberID(),
			Outcome:          outcome,
			Findings:         findings,
			ReviewedAt:       now,
		}
		if err := tx.InsertBreakGlassReview(rev); err != nil {
			return err
		}
		out = rev
		netAfter := map[string]any{
			"review_id":     rev.ID,
			"reviewer_type": domain.ReviewerTypeNetworkAdmin,
			"outcome":       outcome,
			"reviewed_at":   now.UnixMilli(),
		}
		if err := s.audit(tx, p, auditEntry{
			Type:       domain.ActorAdmin,
			Action:     domain.ActBreakGlassAdminReviewed,
			TargetType: "break_glass",
			TargetID:   b.ID,
			After:      netAfter,
		}); err != nil {
			return err
		}
		platAfter := cloneSummary(netAfter)
		platAfter["network_id"] = netID
		return s.auditPlatform(tx, p.actor, auditEntry{
			Type:       domain.ActorAdmin,
			Action:     domain.ActBreakGlassAdminReviewed,
			TargetType: "break_glass",
			TargetID:   b.ID,
			After:      platAfter,
		})
	})
	return out, err
}

func buildBreakGlassAccountability(tx store.Tx, netID string, pg Page, now time.Time) ([]*domain.BreakGlassAccountability, error) {
	sessions, err := tx.ListBreakGlass(netID, pg.AfterID, clampPage(pg))
	if err != nil {
		return nil, err
	}
	out := make([]*domain.BreakGlassAccountability, 0, len(sessions))
	for _, b := range sessions {
		if b.SecondOperator, err = secondOperatorOf(tx, b); err != nil {
			return nil, err
		}
		rep, err := tx.GetBreakGlassReport(b.ID)
		if err != nil {
			return nil, err
		}
		pending, err := tx.CountPendingBreakGlassNotices(b.ID)
		if err != nil {
			return nil, err
		}
		revs, err := tx.ListBreakGlassReviews(b.ID)
		if err != nil {
			return nil, err
		}
		entry := &domain.BreakGlassAccountability{
			Session:        b,
			Report:         rep,
			PendingNotices: pending,
		}
		if b.Status(now) != "open" {
			closedAt := b.ExpiresAt
			if b.ClosedAt != nil {
				closedAt = *b.ClosedAt
			}
			due := closedAt.Add(domain.BreakGlassReportSLA)
			entry.ReportDueAt = &due
			entry.Overdue = rep == nil && !now.Before(due)
		}
		for _, rev := range revs {
			if rev.ReviewerType == domain.ReviewerTypeOperator {
				entry.OperatorReviews = append(entry.OperatorReviews, rev)
			} else {
				entry.AdminReviews = append(entry.AdminReviews, rev)
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

// ListBreakGlassAccountability returns the read-only accountability view of a
// network's break-glass sessions to its active administrators or active members
// holding a live audit_observer delegation.
func (s *Service) ListBreakGlassAccountability(ctx context.Context, actor domain.Actor, netID string, pg Page) ([]*domain.BreakGlassAccountability, error) {
	var out []*domain.BreakGlassAccountability
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if p.actor.System {
			return domain.Forbidden("administrator role required")
		}
		if err := p.requireAdminOrDelegation(domain.ScopeAuditObserver); err != nil {
			return err
		}
		if err := validatePageIDs(pg.AfterID); err != nil {
			return err
		}
		out, err = buildBreakGlassAccountability(tx, netID, pg, s.now())
		return err
	})
	return out, err
}

// ListBreakGlassAccountabilityOperator returns the read-only accountability
// view of a network's break-glass sessions for the operator CLI. System actor only.
func (s *Service) ListBreakGlassAccountabilityOperator(ctx context.Context, actor domain.Actor, network string, pg Page) ([]*domain.BreakGlassAccountability, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	var out []*domain.BreakGlassAccountability
	err := s.view(ctx, func(tx store.Tx) error {
		net, err := resolveNetwork(tx, network)
		if err != nil {
			return err
		}
		if err := validatePageIDs(pg.AfterID); err != nil {
			return err
		}
		out, err = buildBreakGlassAccountability(tx, net.ID, pg, s.now())
		return err
	})
	return out, err
}
