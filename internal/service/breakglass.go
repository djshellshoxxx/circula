package service

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Operator break-glass (SEC-013, DEC-014, TA-5).
//
// A break-glass session is the only authority under which platform staff may
// act on a network's rights. It is time boxed (hard maximum 120 minutes), needs
// a documented reason, and is audited at platform scope and at network scope,
// where the network's administrators can read it (ListBreakGlass, the audit
// log). The operator methods take a System actor: they are reached only from
// the operator CLI, never from HTTP.

// OpenBreakGlassInput opens a session.
type OpenBreakGlassInput struct {
	Network  string // slug or id
	Operator string // operator label (name of the staff member)
	// SecondOperator names the second staff member who approved the session
	// (SEC-013 a, DEC-014: a process rule, not a technical second login). It
	// is mandatory and must differ from Operator. It is kept in the
	// break_glass.opened audit events and the administrators' notice; the
	// sessions table has no column for it.
	SecondOperator string
	Reason         string        // documented reason, mandatory
	TTL            time.Duration // zero = default (120m); clamped to domain.BreakGlassMaxTTL

	// NotifyDelay defers administrator inbox notification (default 0 = immediate).
	// Maximum 24h without NotifyDelayCondition; hard ceiling 72h under any condition.
	NotifyDelay          time.Duration
	NotifyDelayCondition string

	// EscalationOperator and EscalationReason authorize bypassing a soft
	// abuse-protection guard (overdue unreported session, 24h soft cap, or
	// active cooldown). Must name a distinct third operator.
	EscalationOperator string
	EscalationReason   string

	// AuthRequestID optionally references an approved OperatorAuthRequest
	// (domain.OpBreakGlassOpen) bound to the resolved network ID,
	// BreakGlassAuthTarget(net.Slug), and
	// domain.HashOperatorAuthParams(BreakGlassOpenAuthParams(in)). When set,
	// it is validated and consumed atomically inside OpenBreakGlass and
	// recorded as operator_auth_request in the break_glass.opened audit payload.
	AuthRequestID string
}

// BreakGlassAuthTarget returns the canonical TargetRef for a
// domain.OpBreakGlassOpen operator authorization request bound to a network slug.
func BreakGlassAuthTarget(networkSlug string) string {
	return "break-glass:" + strings.TrimSpace(networkSlug)
}

// BreakGlassOpenAuthParams returns the canonical parameter map hashed via
// domain.HashOperatorAuthParams when binding a domain.OpBreakGlassOpen
// authorization request to OpenBreakGlassInput.
func BreakGlassOpenAuthParams(in OpenBreakGlassInput) map[string]any {
	params := map[string]any{
		"operator":               strings.TrimSpace(in.Operator),
		"second_operator":        strings.TrimSpace(in.SecondOperator),
		"reason":                 strings.TrimSpace(in.Reason),
		"ttl_ms":                 clampTTL(in.TTL).Milliseconds(),
		"notify_delay_ms":        in.NotifyDelay.Milliseconds(),
		"notify_delay_condition": strings.TrimSpace(in.NotifyDelayCondition),
	}
	if esc := strings.TrimSpace(in.EscalationOperator); esc != "" {
		params["escalation_operator"] = esc
	}
	if escR := strings.TrimSpace(in.EscalationReason); escR != "" {
		params["escalation_reason"] = escR
	}
	return params
}

// GrantBreakGlassInput gives a named existing member a temporary role.
type GrantBreakGlassInput struct {
	Network   string // slug or id
	SessionID string // optional explicit live break-glass session id; required when >1 live session exists
	Login     string // login of the person; must already be an active member
	Reason    string
}

func requireSystem(actor domain.Actor) error {
	if !actor.System {
		return domain.Forbidden("operator action")
	}
	return nil
}

// optionalOperatorLabel validates an optional operator label supplied on a
// System actor (e.g. CLI -operator). Empty stays empty.
func optionalOperatorLabel(actor domain.Actor) (string, error) {
	if actor.OperatorLabel == "" {
		return "", nil
	}
	return cleanLabel("operator", actor.OperatorLabel, 80)
}

func cloneSummary(in map[string]any) map[string]any {
	out := make(map[string]any, len(in)+4)
	for k, v := range in {
		out[k] = v
	}
	return out
}

// attachBreakGlassAttribution copies after and adds the authorizing break-glass
// session metadata (operator, second operator, and optional session id / acted_by).
func attachBreakGlassAttribution(tx store.Tx, b *domain.BreakGlassSession, actorLabel string, includeSession bool, after map[string]any) (map[string]any, error) {
	out := cloneSummary(after)
	if includeSession {
		out["break_glass_session"] = b.ID
	}
	out["operator"] = b.OperatorLabel
	second, err := secondOperatorOf(tx, b)
	if err != nil {
		return nil, err
	}
	if second != "" {
		out["second_operator"] = second
	}
	if actorLabel != "" && !strings.EqualFold(actorLabel, b.OperatorLabel) {
		out["acted_by"] = actorLabel
	}
	return out, nil
}

type adminBreakGlassAuth struct {
	networkID string
	memberID  string
	session   *domain.BreakGlassSession
	second    string
}

// auditOperatorPersonAction records an operator credential/throttle action at
// platform scope and, when authorized through break-glass sessions for an
// administrator, at each administered network's scope without cross-network
// identifiers (SEC-013, SEC-015, LED-6).
func (s *Service) auditOperatorPersonAction(tx store.Tx, actor domain.Actor, opLabel, personID, action, reason string, auths []adminBreakGlassAuth, baseAfter map[string]any) error {
	sorted := append([]adminBreakGlassAuth(nil), auths...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].networkID < sorted[j].networkID })
	platAfter := cloneSummary(baseAfter)
	switch len(sorted) {
	case 0:
		if opLabel != "" {
			platAfter["operator"] = opLabel
		}
	case 1:
		a := sorted[0]
		platAfter["break_glass_session"] = a.session.ID
		platAfter["operator"] = a.session.OperatorLabel
		if a.second != "" {
			platAfter["second_operator"] = a.second
		}
		if opLabel != "" && !strings.EqualFold(opLabel, a.session.OperatorLabel) {
			platAfter["acted_by"] = opLabel
		}
	default:
		sessions := make([]map[string]any, 0, len(sorted))
		for _, a := range sorted {
			entry := map[string]any{
				"network_id":          a.networkID,
				"break_glass_session": a.session.ID,
				"operator":            a.session.OperatorLabel,
			}
			if a.second != "" {
				entry["second_operator"] = a.second
			}
			sessions = append(sessions, entry)
		}
		platAfter["break_glass_sessions"] = sessions
		if opLabel != "" {
			platAfter["acted_by"] = opLabel
		}
	}
	if err := s.auditPlatform(tx, actor, auditEntry{Type: domain.ActorOperator, Action: action,
		TargetType: "person", TargetID: personID, Reason: reason, After: platAfter}); err != nil {
		return err
	}
	for _, a := range sorted {
		netAfter := cloneSummary(baseAfter)
		netAfter["break_glass_session"] = a.session.ID
		netAfter["operator"] = a.session.OperatorLabel
		if a.second != "" {
			netAfter["second_operator"] = a.second
		}
		if opLabel != "" && !strings.EqualFold(opLabel, a.session.OperatorLabel) {
			netAfter["acted_by"] = opLabel
		}
		if err := s.emit(tx, a.networkID, "", actor.RequestID, auditEntry{Type: domain.ActorOperator, Action: action,
			TargetType: "member", TargetID: a.memberID, Reason: reason, Subjects: []string{a.memberID}, After: netAfter}); err != nil {
			return err
		}
	}
	return nil
}

func cleanLabel(field, v string, max int) (string, error) {
	v = strings.TrimSpace(v)
	if c := utf8.RuneCountInString(v); c < 1 || c > max {
		return "", domain.Invalid(field, "required, at most 80 characters")
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return "", domain.Invalid(field, "must not contain control characters")
		}
	}
	return v, nil
}

// clampTTL applies the hard maximum: zero or negative selects the default,
// anything above the maximum is reduced to it.
func clampTTL(d time.Duration) time.Duration {
	if d <= 0 {
		return domain.BreakGlassDefaultTTL
	}
	if d > domain.BreakGlassMaxTTL {
		return domain.BreakGlassMaxTTL
	}
	return d
}

func resolveNetwork(tx store.Tx, ref string) (*domain.Network, error) {
	if n, err := tx.GetNetworkBySlug(ref); err == nil {
		return n, nil
	}
	n, err := tx.GetNetwork(ref)
	if err != nil {
		return nil, domain.NotFound("network")
	}
	return n, nil
}

// auditBreakGlass writes the event at platform scope and at the network's scope
// in the caller's unit of work. Network administrators read the second one.
func (s *Service) auditBreakGlass(tx store.Tx, actor domain.Actor, netID string, e auditEntry) error {
	e.Type = domain.ActorOperator
	if err := s.emit(tx, "", "", actor.RequestID, e); err != nil {
		return err
	}
	return s.emit(tx, netID, "", actor.RequestID, e)
}

// closeExpired closes every open session whose expiry has passed, auditing
// each. It is the lazy half of expiry; ExpireBreakGlass is the scheduled half.
func (s *Service) closeExpired(tx store.Tx, actor domain.Actor, limit int) (int, error) {
	now := s.now()
	exp, err := tx.ExpiredOpenBreakGlass(now, limit)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, b := range exp {
		closedAt := b.ExpiresAt
		ok, err := tx.CloseBreakGlass(b.ID, closedAt, domain.BreakGlassClosedExpired)
		if err != nil {
			return n, err
		}
		if !ok {
			continue
		}
		n++
		after, err := attachBreakGlassAttribution(tx, b, "", false, map[string]any{"status": "expired", "closed_at": closedAt.UnixMilli()})
		if err != nil {
			return n, err
		}
		if err := s.auditBreakGlass(tx, actor, b.NetworkID, auditEntry{Action: domain.ActBreakGlassExpired,
			TargetType: "break_glass", TargetID: b.ID,
			Before: map[string]any{"status": "open"}, After: after}); err != nil {
			return n, err
		}
		b.ClosedAt, b.ClosedReason = &closedAt, domain.BreakGlassClosedExpired
		if err := s.deliverOrDeferClosedNotice(tx, actor, b, "", now); err != nil {
			return n, err
		}
	}
	return n, nil
}

// deliverOrDeferClosedNotice delivers the closed notice immediately unless the
// session still has an undelivered deferred opened notice whose deadline has
// not yet arrived; in that case the closed notice is scheduled for the exact
// same bounded deadline so confidentiality is preserved without extending delay.
func (s *Service) deliverOrDeferClosedNotice(tx store.Tx, actor domain.Actor, b *domain.BreakGlassSession, reason string, now time.Time) error {
	pending, err := tx.GetPendingBreakGlassOpenNotice(b.ID)
	if err != nil {
		return err
	}
	if pending != nil && pending.ScheduledFor.After(now) {
		return s.scheduleDeferredBreakGlassNotice(tx, actor, b, domain.BreakGlassNoticeClosed,
			pending.ScheduledFor, pending.DelayCondition, pending.ApprovedBySecondOperator, now)
	}
	return s.noticeBreakGlassClosed(tx, b, reason)
}

// checkBreakGlassAbuse enforces overdue-report blocking, the rolling 24-hour
// frequency cap (with a 2x hard ceiling that cannot be bypassed), and the
// optional post-session cooldown. When refused, it writes break_glass.abuse_blocked
// inside tx (returning blockErr so the caller commits the audit event before
// returning the error to its caller).
func (s *Service) checkBreakGlassAbuse(tx store.Tx, actor domain.Actor, netID, op, second, escOp, escReason, reason string, now time.Time) (escalated bool, blockErr error, err error) {
	recordBlock := func(code domain.Code, msg, blockKind string, extra map[string]any) (bool, error, error) {
		after := cloneSummary(extra)
		after["block_kind"] = blockKind
		after["operator"] = op
		after["second_operator"] = second
		if err := s.auditBreakGlass(tx, actor, netID, auditEntry{
			Action:     domain.ActBreakGlassAbuseBlocked,
			TargetType: "network",
			TargetID:   netID,
			Reason:     reason,
			After:      after,
		}); err != nil {
			return false, nil, err
		}
		return false, domain.Errf(code, "%s", msg), nil
	}

	max24h := s.cfg.MaxBreakGlassPer24h
	var count24h int
	if max24h > 0 {
		count24h, err = tx.CountBreakGlassOpenedSince(netID, now.Add(-24*time.Hour))
		if err != nil {
			return false, nil, err
		}
		if count24h >= 2*max24h {
			return recordBlock(domain.CodeRateLimited,
				"network reached hard break-glass session ceiling in the last 24 hours",
				"hard_cap_24h",
				map[string]any{"count_24h": count24h, "cap_24h": max24h, "hard_cap_24h": 2 * max24h})
		}
	}

	validEscalationFor := func(disallowed ...string) bool {
		if escOp == "" || escReason == "" {
			return false
		}
		for _, d := range disallowed {
			if d != "" && sameOperator(escOp, d) {
				return false
			}
		}
		return true
	}

	// 1. Overdue unreported break-glass sessions (>24h past close/expiry without a report).
	overdue, err := tx.ListOverdueUnreportedBreakGlass(netID, now.Add(-domain.BreakGlassReportSLA))
	if err != nil {
		return false, nil, err
	}
	if len(overdue) > 0 {
		disallowed := []string{op, second}
		for _, o := range overdue {
			disallowed = append(disallowed, o.OperatorLabel)
			sec, err := secondOperatorOf(tx, o)
			if err != nil {
				return false, nil, err
			}
			disallowed = append(disallowed, sec)
		}
		if !validEscalationFor(disallowed...) {
			return recordBlock(domain.CodeForbidden,
				"network has overdue unreported break-glass session(s) (>24h without accountability report); distinct third-operator escalation required",
				"overdue_report",
				map[string]any{"overdue_count": len(overdue), "overdue_session_id": overdue[0].ID})
		}
		escalated = true
	}

	// 2. Rolling 24-hour session frequency cap (soft cap requires distinct third-operator escalation).
	if max24h > 0 && count24h >= max24h {
		if !validEscalationFor(op, second) {
			return recordBlock(domain.CodeRateLimited,
				"network reached 24-hour break-glass session cap; distinct third-operator escalation required",
				"cap_24h",
				map[string]any{"count_24h": count24h, "cap_24h": max24h})
		}
		escalated = true
	}

	// 3. Configurable rapid re-open cooldown.
	if s.cfg.BreakGlassCooldown > 0 {
		latest, err := tx.LatestEndedBreakGlass(netID, now)
		if err != nil {
			return false, nil, err
		}
		if latest != nil {
			endedAt := latest.ExpiresAt
			if latest.ClosedAt != nil {
				endedAt = *latest.ClosedAt
			}
			cooldownUntil := endedAt.Add(s.cfg.BreakGlassCooldown)
			if now.Before(cooldownUntil) {
				sec, err := secondOperatorOf(tx, latest)
				if err != nil {
					return false, nil, err
				}
				if !validEscalationFor(op, second, latest.OperatorLabel, sec) {
					return recordBlock(domain.CodeForbidden,
						"break-glass cooldown is active for this network; distinct third-operator escalation required",
						"cooldown",
						map[string]any{"cooldown_until": cooldownUntil.UnixMilli(), "prior_session_id": latest.ID})
				}
				escalated = true
			}
		}
	}

	return escalated, nil, nil
}

// ExpireBreakGlass closes sessions that ran past their expiry. Call it from the
// job runner. Their temporary roles stopped applying at the expiry instant
// already; this makes the closure visible in the trail. System actor only.
func (s *Service) ExpireBreakGlass(ctx context.Context, actor domain.Actor) (int, error) {
	if err := requireSystem(actor); err != nil {
		return 0, err
	}
	total := 0
	for {
		var n int
		err := s.update(ctx, func(tx store.Tx) error {
			var err error
			n, err = s.closeExpired(tx, actor, 100)
			return err
		})
		if err != nil {
			return total, err
		}
		total += n
		if n < 100 {
			return total, nil
		}
	}
}

// OpenBreakGlass records a new session and audits it. The TTL is clamped to
// 120 minutes. Operator CLI only (System actor).
func (s *Service) OpenBreakGlass(ctx context.Context, actor domain.Actor, in OpenBreakGlassInput) (*domain.BreakGlassSession, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	op, err := cleanLabel("operator", in.Operator, 80)
	if err != nil {
		return nil, err
	}
	second, err := cleanLabel("second_operator", in.SecondOperator, 80)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(op, second) {
		return nil, domain.Invalid("second_operator", "must name a second person, not the operator")
	}
	if err := requireReason(in.Reason); err != nil {
		return nil, err
	}
	delayCond, err := validateNotifyDelay(in.NotifyDelay, in.NotifyDelayCondition)
	if err != nil {
		return nil, err
	}
	var escOp, escReason string
	if strings.TrimSpace(in.EscalationOperator) != "" {
		escOp, err = cleanLabel("escalation_operator", in.EscalationOperator, 80)
		if err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(in.EscalationReason) != "" {
		escReason, err = validateBoundedRequired("escalation_reason", in.EscalationReason, maxReasonLen)
		if err != nil {
			return nil, err
		}
	}
	reason := strings.TrimSpace(in.Reason)
	authReqID := strings.TrimSpace(in.AuthRequestID)
	if authReqID != "" && !domain.ValidRecordID(authReqID) {
		return nil, domain.NotFound("operator authorization request")
	}
	var out *domain.BreakGlassSession
	var blockErr error
	err = s.update(ctx, func(tx store.Tx) error {
		net, err := resolveNetwork(tx, in.Network)
		if err != nil {
			return err
		}
		if _, err := s.closeExpired(tx, actor, 100); err != nil {
			return err
		}
		now := s.now()
		escalated, bErr, err := s.checkBreakGlassAbuse(tx, actor, net.ID, op, second, escOp, escReason, reason, now)
		if err != nil {
			return err
		}
		if bErr != nil {
			blockErr = bErr
			return nil //nolint:nilerr // intentional: commit break_glass.abuse_blocked audit record before returning blockErr
		}
		if authReqID != "" {
			paramsHash, err := domain.HashOperatorAuthParams(BreakGlassOpenAuthParams(in))
			if err != nil {
				return err
			}
			if _, err := s.consumeOperatorAuthTx(tx, actor, authReqID, net.ID, domain.OpBreakGlassOpen, BreakGlassAuthTarget(net.Slug), paramsHash, op, now); err != nil {
				return err
			}
		}
		b := &domain.BreakGlassSession{ID: s.id(), NetworkID: net.ID, OperatorLabel: op, Reason: reason,
			OpenedAt: now, ExpiresAt: now.Add(clampTTL(in.TTL))}
		if err := tx.InsertBreakGlass(b); err != nil {
			return err
		}
		out = b
		b.SecondOperator = second
		after := map[string]any{"operator": op, "second_operator": second, "expires_at": b.ExpiresAt.UnixMilli()}
		auditReason := reason
		if authReqID != "" {
			after["operator_auth_request"] = authReqID
		}
		if escalated {
			after["escalated"] = true
			after["escalation_operator"] = escOp
			auditReason = reason + " [escalation: " + escReason + "]"
		}
		if in.NotifyDelay > 0 {
			after["notify_deferred"] = true
		}
		if err := s.auditBreakGlass(tx, actor, net.ID, auditEntry{Action: domain.ActBreakGlassOpened, TargetType: "break_glass",
			TargetID: b.ID, Reason: auditReason, After: after}); err != nil {
			return err
		}
		if in.NotifyDelay > 0 {
			return s.scheduleDeferredBreakGlassNotice(tx, actor, b, domain.BreakGlassNoticeOpened,
				now.Add(in.NotifyDelay), delayCond, second, now)
		}
		return s.noticeBreakGlassOpened(tx, b)
	})
	if err != nil {
		return nil, err
	}
	if blockErr != nil {
		return nil, blockErr
	}
	return out, nil
}

// CloseBreakGlass ends a session early. Operator CLI only. Closing an already
// closed or expired session is refused.
func (s *Service) CloseBreakGlass(ctx context.Context, actor domain.Actor, sessionID, reason string) (*domain.BreakGlassSession, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	opLabel, err := optionalOperatorLabel(actor)
	if err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if err := boundedText("reason", reason, maxReasonLen); err != nil {
		return nil, err
	}
	var out *domain.BreakGlassSession
	err = s.update(ctx, func(tx store.Tx) error {
		if _, err := s.closeExpired(tx, actor, 100); err != nil {
			return err
		}
		b, err := tx.GetBreakGlass(sessionID)
		if err != nil {
			return domain.NotFound("break-glass session")
		}
		now := s.now()
		why := domain.BreakGlassClosedByOperator
		ok, err := tx.CloseBreakGlass(b.ID, now, why)
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("break-glass session is already %s", b.Status(now))
		}
		after, err := attachBreakGlassAttribution(tx, b, "", false, map[string]any{"status": "closed"})
		if err != nil {
			return err
		}
		if opLabel != "" {
			after["closed_by"] = opLabel
		}
		if err := s.auditBreakGlass(tx, actor, b.NetworkID, auditEntry{Action: domain.ActBreakGlassClosed, TargetType: "break_glass",
			TargetID: b.ID, Reason: reason,
			Before: map[string]any{"status": "open"}, After: after}); err != nil {
			return err
		}
		if out, err = tx.GetBreakGlass(b.ID); err != nil {
			return err
		}
		return s.deliverOrDeferClosedNotice(tx, actor, out, reason, now)
	})
	return out, err
}

// ListBreakGlassOperator lists sessions of one network (slug or id) for the
// operator CLI. System actor only.
func (s *Service) ListBreakGlassOperator(ctx context.Context, actor domain.Actor, network string, pg Page) ([]*domain.BreakGlassSession, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	var out []*domain.BreakGlassSession
	err := s.view(ctx, func(tx store.Tx) error {
		net, err := resolveNetwork(tx, network)
		if err != nil {
			return err
		}
		if out, err = tx.ListBreakGlass(net.ID, pg.AfterID, clampPage(pg)); err != nil {
			return err
		}
		for _, b := range out {
			if b.SecondOperator, err = secondOperatorOf(tx, b); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// ListBreakGlass shows a network's break-glass history to its administrators
// or active members holding a live audit_observer delegation (SEC-013 b).
// Read only; a session past its expiry is reported as expired even before the
// job has closed it.
func (s *Service) ListBreakGlass(ctx context.Context, actor domain.Actor, netID string, pg Page) ([]*domain.BreakGlassSession, error) {
	var out []*domain.BreakGlassSession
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
		if out, err = tx.ListBreakGlass(netID, pg.AfterID, clampPage(pg)); err != nil {
			return err
		}
		// The second operator is not a column; it comes from the session's
		// opened audit event (decision 11). A session without one shows "".
		for _, b := range out {
			if b.SecondOperator, err = secondOperatorOf(tx, b); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// requireBreakGlassTx fails unless the network has a live session. It returns the newest one.
func (s *Service) requireBreakGlassTx(tx store.Tx, netID string) (*domain.BreakGlassSession, error) {
	live, err := tx.LiveBreakGlass(netID, s.now())
	if err != nil {
		return nil, err
	}
	if len(live) == 0 {
		return nil, domain.Forbidden("operator access to this network requires an open break-glass session")
	}
	return live[0], nil
}

// resolveBreakGlassSession resolves the single authorizing live break-glass
// session for netID. When sessionID is given it must exist, belong to netID,
// and be live (never revealing cross-network session existence). When sessionID
// is empty, exactly one live session must exist; multiple live sessions fail
// closed so grants and operator actions cannot silently bind to the wrong one.
func (s *Service) resolveBreakGlassSession(tx store.Tx, netID, sessionID string) (*domain.BreakGlassSession, error) {
	now := s.now()
	if sid := strings.TrimSpace(sessionID); sid != "" {
		b, err := tx.GetBreakGlass(sid)
		if err != nil || b.NetworkID != netID || b.ClosedAt != nil || !now.Before(b.ExpiresAt) {
			return nil, domain.Forbidden("break-glass session is not open for this network")
		}
		return b, nil
	}
	live, err := tx.LiveBreakGlass(netID, now)
	if err != nil {
		return nil, err
	}
	if len(live) == 0 {
		return nil, domain.Forbidden("operator access to this network requires an open break-glass session")
	}
	if len(live) > 1 {
		return nil, domain.Invalid("session", "multiple live break-glass sessions are open for this network; specify -session")
	}
	return live[0], nil
}

// RequireBreakGlass is the gate every operator action that reads or changes a
// network's data or rights must pass (SEC-013). It returns forbidden unless
// the network has an open, unexpired break-glass session. A session at or past
// its expiry never passes, whether or not the job has closed it yet.
func (s *Service) RequireBreakGlass(ctx context.Context, netID string) error {
	return s.view(ctx, func(tx store.Tx) error {
		_, err := s.requireBreakGlassTx(tx, netID)
		return err
	})
}

// GrantBreakGlassAdmin gives a named, active, existing member the admin role
// until the newest live break-glass session of the network ends. It is the only
// way the operator can obtain network rights. The grant is a row linked to the
// session, so it stops applying at the session's expiry without any further
// action (see applyBreakGlassRoles). System actor only.
func (s *Service) GrantBreakGlassAdmin(ctx context.Context, actor domain.Actor, in GrantBreakGlassInput) (*domain.BreakGlassSession, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	opLabel, err := optionalOperatorLabel(actor)
	if err != nil {
		return nil, err
	}
	if err := requireReason(in.Reason); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	var out *domain.BreakGlassSession
	err = s.update(ctx, func(tx store.Tx) error {
		net, err := resolveNetwork(tx, in.Network)
		if err != nil {
			return err
		}
		if _, err := s.closeExpired(tx, actor, 100); err != nil {
			return err
		}
		b, err := s.resolveBreakGlassSession(tx, net.ID, in.SessionID)
		if err != nil {
			return err
		}
		person, _, err := tx.GetPersonByLogin(normalizeLogin(in.Login))
		if err != nil {
			return domain.NotFound("member")
		}
		m, err := tx.GetMemberByPerson(net.ID, person.ID)
		if err != nil {
			return domain.NotFound("member")
		}
		if m.Status != domain.MemberActive {
			return domain.InvalidState("only active members can receive roles")
		}
		if m.HasRole(domain.RoleAdmin) {
			return domain.InvalidState("member already holds admin")
		}
		live, err := tx.LiveBreakGlassRoles(net.ID, m.ID, s.now())
		if err != nil {
			return err
		}
		for _, r := range live {
			if r == domain.RoleAdmin {
				return domain.InvalidState("member already holds a break-glass admin grant")
			}
		}
		if err := tx.InsertBreakGlassGrant(&domain.BreakGlassGrant{ID: s.id(), SessionID: b.ID, NetworkID: net.ID,
			MemberID: m.ID, Role: domain.RoleAdmin, GrantedAt: s.now()}); err != nil {
			return err
		}
		out = b
		after, err := attachBreakGlassAttribution(tx, b, opLabel, false, map[string]any{
			"role": string(domain.RoleAdmin), "session": b.ID, "expires_at": b.ExpiresAt.UnixMilli(),
		})
		if err != nil {
			return err
		}
		return s.auditBreakGlass(tx, actor, net.ID, auditEntry{Action: domain.ActBreakGlassRoleGranted, TargetType: "member",
			TargetID: m.ID, Reason: reason, Subjects: []string{m.ID}, After: after})
	})
	return out, err
}

// applyBreakGlassRoles adds the roles the member holds through live break-glass
// grants to the principal's member copy. It is the one place where role expiry
// is enforced: a grant whose session is closed or at/after its expiry adds
// nothing, on the very next call, with no job needed.
func (s *Service) applyBreakGlassRoles(tx store.Tx, m *domain.Member) error {
	roles, err := tx.LiveBreakGlassRoles(m.NetworkID, m.ID, s.now())
	if err != nil {
		return err
	}
	for _, r := range roles {
		if !m.HasRole(r) {
			m.Roles = append(m.Roles, r)
		}
	}
	return nil
}
