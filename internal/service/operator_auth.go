package service

import (
	"context"
	"crypto/subtle"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

const (
	maxOpTargetRefLen  = 200
	maxOpParamsHashLen = 128
)

// ProposeOperatorAuthInput opens a multi-party operator authorization request
// bound to an exact operation, network, target and canonical parameter hash.
type ProposeOperatorAuthInput struct {
	NetworkID  string // optional network slug or id
	Operation  domain.OperatorAuthOperation
	TargetRef  string
	ParamsHash string
	Reason     string
	Operator   string
	TTL        time.Duration // zero selects policy.RequestTTL; must not exceed policy.RequestTTL
}

// ConsumeOperatorAuthInput atomically consumes an approved authorization request
// for the exact operation, network, target and parameters it was approved for.
type ConsumeOperatorAuthInput struct {
	RequestID  string
	NetworkID  string // optional network slug or id
	Operation  domain.OperatorAuthOperation
	TargetRef  string
	ParamsHash string
	ConsumedBy string // optional; defaults to actor.OperatorLabel
}

// OperatorAuthStatusView discloses the effective operator authorization policy
// and roster status without misrepresenting single-operator trust assumptions.
type OperatorAuthStatusView struct {
	Policy          domain.OperatorAuthPolicy
	ActiveOperators int
	RosterEnforced  bool
	TrustSummary    string
}

func cleanBoundedToken(field, v string, max int) (string, error) {
	v = strings.TrimSpace(v)
	if c := utf8.RuneCountInString(v); c < 1 || c > max {
		return "", domain.Invalid(field, "required")
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return "", domain.Invalid(field, "must not contain control characters")
		}
	}
	return v, nil
}

func (s *Service) auditOperatorAuth(tx store.Tx, actor domain.Actor, netID string, e auditEntry) error {
	e.Type = domain.ActorOperator
	if err := s.emit(tx, "", "", actor.RequestID, e); err != nil {
		return err
	}
	if netID != "" {
		return s.emit(tx, netID, "", actor.RequestID, e)
	}
	return nil
}

func (s *Service) checkOperatorRoster(tx store.Tx, opLabel string) error {
	all, err := tx.ListOperatorIdentities(false)
	if err != nil {
		return err
	}
	if len(all) == 0 {
		return nil // optional roster: unenforced until at least one operator is registered
	}
	norm := domain.NormalizeOperatorLabel(opLabel)
	for _, op := range all {
		if domain.NormalizeOperatorLabel(op.Label) != norm {
			continue
		}
		if op.Status != domain.OperatorActive {
			return domain.Forbidden("operator %q is revoked and cannot authorize operations", opLabel)
		}
		return nil
	}
	return domain.Forbidden("operator %q is not an active registered operator", opLabel)
}

func (s *Service) closeExpiredOperatorAuthTx(tx store.Tx, actor domain.Actor, limit int) (int, error) {
	exp, err := tx.ExpiredOpenOperatorAuthRequests(s.now(), limit)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range exp {
		closedAt := r.ExpiresAt
		ok, err := tx.TransitionOperatorAuthRequest(r.ID, r.Status, domain.OpAuthExpired, &closedAt, nil, "")
		if err != nil {
			return n, err
		}
		if !ok {
			continue
		}
		n++
		if err := s.auditOperatorAuth(tx, actor, r.NetworkID, auditEntry{
			Action:     domain.ActOperatorAuthExpired,
			TargetType: "operator_auth",
			TargetID:   r.ID,
			Before:     map[string]any{"status": string(r.Status)},
			After: map[string]any{
				"status":     string(domain.OpAuthExpired),
				"operation":  string(r.Operation),
				"target_ref": r.TargetRef,
				"expired_at": r.ExpiresAt.UnixMilli(),
			},
		}); err != nil {
			return n, err
		}
	}
	return n, nil
}

// RegisterOperatorIdentity adds an active operator identity to the optional
// roster. Once any identity exists, authorization proposals, approvals,
// rejections, cancellations and consumptions require active registered operators.
func (s *Service) RegisterOperatorIdentity(ctx context.Context, actor domain.Actor, label string) (*domain.OperatorIdentity, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	clean, err := cleanLabel("operator", label, 80)
	if err != nil {
		return nil, err
	}
	norm := domain.NormalizeOperatorLabel(clean)
	var out *domain.OperatorIdentity
	err = s.update(ctx, func(tx store.Tx) error {
		all, err := tx.ListOperatorIdentities(false)
		if err != nil {
			return err
		}
		for _, existing := range all {
			if domain.NormalizeOperatorLabel(existing.Label) == norm {
				return domain.Errf(domain.CodeConflict, "operator identity already exists")
			}
		}
		op := &domain.OperatorIdentity{
			ID:           s.id(),
			Label:        clean,
			Status:       domain.OperatorActive,
			RegisteredAt: s.now(),
		}
		if err := tx.InsertOperatorIdentity(op); err != nil {
			return err
		}
		out = op
		return s.auditOperatorAuth(tx, actor, "", auditEntry{
			Action:     domain.ActOperatorAuthPolicyChecked,
			TargetType: "operator_identity",
			TargetID:   op.ID,
			After:      map[string]any{"event": "operator_registered", "operator": op.Label},
		})
	})
	return out, err
}

// RevokeOperatorIdentity permanently revokes a registered operator identity
// (by id or case/space-insensitive label). Revoked operators remain in the
// roster for auditability and cannot authorize operations.
func (s *Service) RevokeOperatorIdentity(ctx context.Context, actor domain.Actor, idOrLabel, reason string) (*domain.OperatorIdentity, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	target := strings.TrimSpace(idOrLabel)
	if target == "" {
		return nil, domain.Invalid("operator", "required")
	}
	if err := requireReason(reason); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	norm := domain.NormalizeOperatorLabel(target)
	var out *domain.OperatorIdentity
	err := s.update(ctx, func(tx store.Tx) error {
		all, err := tx.ListOperatorIdentities(false)
		if err != nil {
			return err
		}
		var found *domain.OperatorIdentity
		for _, op := range all {
			if op.ID == target || domain.NormalizeOperatorLabel(op.Label) == norm {
				found = op
				break
			}
		}
		if found == nil {
			return domain.NotFound("operator identity")
		}
		if found.Status != domain.OperatorActive {
			return domain.InvalidState("operator identity is already revoked")
		}
		now := s.now()
		ok, err := tx.RevokeOperatorIdentity(found.ID, now, reason)
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("operator identity is already revoked")
		}
		found.Status = domain.OperatorRevoked
		found.RevokedAt = &now
		found.RevokedReason = reason
		out = found
		return s.auditOperatorAuth(tx, actor, "", auditEntry{
			Action:     domain.ActOperatorAuthPolicyChecked,
			TargetType: "operator_identity",
			TargetID:   found.ID,
			Reason:     reason,
			After:      map[string]any{"event": "operator_revoked", "operator": found.Label},
		})
	})
	return out, err
}

// ListOperatorIdentities lists the operator roster. System actor only.
func (s *Service) ListOperatorIdentities(ctx context.Context, actor domain.Actor, activeOnly bool) ([]*domain.OperatorIdentity, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	var out []*domain.OperatorIdentity
	err := s.view(ctx, func(tx store.Tx) error {
		var err error
		out, err = tx.ListOperatorIdentities(activeOnly)
		return err
	})
	return out, err
}

func (s *Service) operatorAuthStatusTx(tx store.Tx) (OperatorAuthStatusView, error) {
	all, err := tx.ListOperatorIdentities(false)
	if err != nil {
		return OperatorAuthStatusView{}, err
	}
	active := 0
	for _, op := range all {
		if op.Status == domain.OperatorActive {
			active++
		}
	}
	return OperatorAuthStatusView{
		Policy:          s.cfg.OperatorAuth,
		ActiveOperators: active,
		RosterEnforced:  len(all) > 0,
		TrustSummary:    s.cfg.OperatorAuth.TrustSummary(),
	}, nil
}

// OperatorAuthStatus reports the effective authorization policy, active roster
// count, and explicit trust disclosure. System actor only.
func (s *Service) OperatorAuthStatus(ctx context.Context, actor domain.Actor) (*OperatorAuthStatusView, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	var view OperatorAuthStatusView
	err := s.view(ctx, func(tx store.Tx) error {
		var err error
		view, err = s.operatorAuthStatusTx(tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &view, nil
}

// GetOperatorAuthDisclosure reports the non-sensitive operator authorization
// trust disclosure (policy mode, threshold, roster enforcement flag, and active
// operator count — never operator labels or requests) to non-pending members of
// netID so web governance views never misrepresent single-operator trust.
func (s *Service) GetOperatorAuthDisclosure(ctx context.Context, actor domain.Actor, netID string) (*OperatorAuthStatusView, error) {
	var view OperatorAuthStatusView
	err := s.view(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeRead)
		if err != nil {
			return err
		}
		if !p.actor.System && (p.member == nil || p.member.Status == domain.MemberPending) {
			return domain.Forbidden("membership cannot view operator authorization disclosure")
		}
		view, err = s.operatorAuthStatusTx(tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &view, nil
}

// ProposeOperatorAuth creates a multi-party operator authorization request and
// records the proposer's approval. Under the default 2-of-3 policy the request
// stays pending until another distinct operator approves. Under explicit
// single-operator mode (RequiredApprovals == 1, SingleOperatorMode == true), it
// transitions directly to approved with an explicit trust warning in the audit trail.
func (s *Service) ProposeOperatorAuth(ctx context.Context, actor domain.Actor, in ProposeOperatorAuthInput) (*domain.OperatorAuthRequest, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	if !in.Operation.Valid() {
		return nil, domain.Invalid("operation", "unknown operator authorization operation")
	}
	targetRef, err := cleanBoundedToken("target_ref", in.TargetRef, maxOpTargetRefLen)
	if err != nil {
		return nil, err
	}
	paramsHash, err := cleanBoundedToken("params_hash", in.ParamsHash, maxOpParamsHashLen)
	if err != nil {
		return nil, err
	}
	if err := requireReason(in.Reason); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	opLabel, err := cleanLabel("operator", in.Operator, 80)
	if err != nil {
		return nil, err
	}
	policy := s.cfg.OperatorAuth
	ttl := policy.RequestTTL
	if in.TTL != 0 {
		if in.TTL < domain.MinOperatorAuthTTL || in.TTL > policy.RequestTTL {
			return nil, domain.Invalid("ttl", "must be between 1h and the configured operator auth TTL")
		}
		ttl = in.TTL
	}
	var out *domain.OperatorAuthRequest
	err = s.update(ctx, func(tx store.Tx) error {
		if _, err := s.closeExpiredOperatorAuthTx(tx, actor, 100); err != nil {
			return err
		}
		netID := ""
		if strings.TrimSpace(in.NetworkID) != "" {
			net, err := resolveNetwork(tx, strings.TrimSpace(in.NetworkID))
			if err != nil {
				return err
			}
			netID = net.ID
		}
		if err := s.checkOperatorRoster(tx, opLabel); err != nil {
			return err
		}
		now := s.now()
		req := &domain.OperatorAuthRequest{
			ID:                 s.id(),
			NetworkID:          netID,
			Operation:          in.Operation,
			TargetRef:          targetRef,
			ParamsHash:         paramsHash,
			Reason:             reason,
			ProposedBy:         opLabel,
			RequiredApprovals:  policy.RequiredApprovals,
			TotalOperators:     policy.TotalOperators,
			SingleOperatorMode: policy.SingleOperatorMode,
			Status:             domain.OpAuthPending,
			CreatedAt:          now,
			ExpiresAt:          now.Add(ttl),
		}
		if err := tx.InsertOperatorAuthRequest(req); err != nil {
			return err
		}
		app := &domain.OperatorAuthApproval{
			ID:            s.id(),
			RequestID:     req.ID,
			OperatorLabel: opLabel,
			Decision:      domain.OpAuthDecisionApprove,
			Reason:        reason,
			DecidedAt:     now,
		}
		if err := tx.InsertOperatorAuthApproval(app, domain.NormalizeOperatorLabel(opLabel)); err != nil {
			return err
		}
		if err := s.auditOperatorAuth(tx, actor, netID, auditEntry{
			Action:     domain.ActOperatorAuthPolicyChecked,
			TargetType: "operator_auth",
			TargetID:   req.ID,
			After: map[string]any{
				"required_approvals":   policy.RequiredApprovals,
				"total_operators":      policy.TotalOperators,
				"single_operator_mode": policy.SingleOperatorMode,
				"trust_summary":        policy.TrustSummary(),
			},
		}); err != nil {
			return err
		}
		proposedAfter := map[string]any{
			"operation":            string(req.Operation),
			"target_ref":           req.TargetRef,
			"params_hash":          req.ParamsHash,
			"proposed_by":          opLabel,
			"required_approvals":   policy.RequiredApprovals,
			"total_operators":      policy.TotalOperators,
			"single_operator_mode": policy.SingleOperatorMode,
			"expires_at":           req.ExpiresAt.UnixMilli(),
		}
		if policy.SingleOperatorMode {
			proposedAfter["trust_warning"] = policy.TrustSummary()
		}
		if err := s.auditOperatorAuth(tx, actor, netID, auditEntry{
			Action:     domain.ActOperatorAuthProposed,
			TargetType: "operator_auth",
			TargetID:   req.ID,
			Reason:     reason,
			After:      proposedAfter,
		}); err != nil {
			return err
		}
		if policy.RequiredApprovals == 1 {
			ok, err := tx.TransitionOperatorAuthRequest(req.ID, domain.OpAuthPending, domain.OpAuthApproved, &now, nil, "")
			if err != nil {
				return err
			}
			if !ok {
				return domain.InvalidState("authorization request could not be approved")
			}
			req.Status = domain.OpAuthApproved
			req.DecidedAt = &now
			if err := s.auditOperatorAuth(tx, actor, netID, auditEntry{
				Action:     domain.ActOperatorAuthApproved,
				TargetType: "operator_auth",
				TargetID:   req.ID,
				Reason:     reason,
				After: map[string]any{
					"operator":             opLabel,
					"approvals":            1,
					"required":             1,
					"reached_threshold":    true,
					"single_operator_mode": true,
					"trust_warning":        policy.TrustSummary(),
				},
			}); err != nil {
				return err
			}
		}
		out = req
		return nil
	})
	return out, err
}

// ApproveOperatorAuth records a distinct operator's approval on a pending
// request. When distinct approvals reach RequiredApprovals the request moves
// to approved.
func (s *Service) ApproveOperatorAuth(ctx context.Context, actor domain.Actor, requestID, operatorLabel, reason string) (*domain.OperatorAuthRequest, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	if !domain.ValidRecordID(requestID) {
		return nil, domain.NotFound("operator authorization request")
	}
	opLabel, err := cleanLabel("operator", operatorLabel, 80)
	if err != nil {
		return nil, err
	}
	if err := requireReason(reason); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	norm := domain.NormalizeOperatorLabel(opLabel)
	var out *domain.OperatorAuthRequest
	var opErr error
	err = s.update(ctx, func(tx store.Tx) error {
		closed, err := s.closeExpiredOperatorAuthTx(tx, actor, 100)
		if err != nil {
			return err
		}
		if err := s.checkOperatorRoster(tx, opLabel); err != nil {
			return err
		}
		req, err := tx.GetOperatorAuthRequest(requestID)
		if err != nil {
			return err
		}
		if req.Status != domain.OpAuthPending {
			opErr = domain.InvalidState("authorization request is %s", req.Status)
			if closed > 0 && req.Status == domain.OpAuthExpired {
				return nil // commit lazy expiry closure and audit event
			}
			return opErr
		}
		now := s.now()
		if req.IsExpired(now) {
			return domain.InvalidState("authorization request is expired")
		}
		if norm == domain.NormalizeOperatorLabel(req.ProposedBy) {
			return domain.Forbidden("each approval must come from a distinct operator, not the proposer")
		}
		existing, err := tx.ListOperatorAuthApprovals(req.ID)
		if err != nil {
			return err
		}
		approveCount := 0
		for _, a := range existing {
			if domain.NormalizeOperatorLabel(a.OperatorLabel) == norm {
				return domain.Forbidden("operator has already recorded a decision on this request")
			}
			if a.Decision == domain.OpAuthDecisionApprove {
				approveCount++
			}
		}
		app := &domain.OperatorAuthApproval{
			ID:            s.id(),
			RequestID:     req.ID,
			OperatorLabel: opLabel,
			Decision:      domain.OpAuthDecisionApprove,
			Reason:        reason,
			DecidedAt:     now,
		}
		if err := tx.InsertOperatorAuthApproval(app, norm); err != nil {
			return err
		}
		approveCount++
		reached := approveCount >= req.RequiredApprovals
		if reached {
			ok, err := tx.TransitionOperatorAuthRequest(req.ID, domain.OpAuthPending, domain.OpAuthApproved, &now, nil, "")
			if err != nil {
				return err
			}
			if !ok {
				return domain.InvalidState("authorization request is no longer pending")
			}
			req.Status = domain.OpAuthApproved
			req.DecidedAt = &now
		}
		if err := s.auditOperatorAuth(tx, actor, req.NetworkID, auditEntry{
			Action:     domain.ActOperatorAuthApproved,
			TargetType: "operator_auth",
			TargetID:   req.ID,
			Reason:     reason,
			After: map[string]any{
				"operator":          opLabel,
				"approvals":         approveCount,
				"required":          req.RequiredApprovals,
				"reached_threshold": reached,
			},
		}); err != nil {
			return err
		}
		out = req
		return nil
	})
	if err != nil {
		return nil, err
	}
	if opErr != nil {
		return nil, opErr
	}
	return out, nil
}

// RejectOperatorAuth rejects a pending authorization request as a distinct operator.
func (s *Service) RejectOperatorAuth(ctx context.Context, actor domain.Actor, requestID, operatorLabel, reason string) (*domain.OperatorAuthRequest, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	if !domain.ValidRecordID(requestID) {
		return nil, domain.NotFound("operator authorization request")
	}
	opLabel, err := cleanLabel("operator", operatorLabel, 80)
	if err != nil {
		return nil, err
	}
	if err := requireReason(reason); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	norm := domain.NormalizeOperatorLabel(opLabel)
	var out *domain.OperatorAuthRequest
	var opErr error
	err = s.update(ctx, func(tx store.Tx) error {
		closed, err := s.closeExpiredOperatorAuthTx(tx, actor, 100)
		if err != nil {
			return err
		}
		if err := s.checkOperatorRoster(tx, opLabel); err != nil {
			return err
		}
		req, err := tx.GetOperatorAuthRequest(requestID)
		if err != nil {
			return err
		}
		if req.Status != domain.OpAuthPending {
			opErr = domain.InvalidState("authorization request is %s", req.Status)
			if closed > 0 && req.Status == domain.OpAuthExpired {
				return nil
			}
			return opErr
		}
		now := s.now()
		if req.IsExpired(now) {
			return domain.InvalidState("authorization request is expired")
		}
		if norm == domain.NormalizeOperatorLabel(req.ProposedBy) {
			return domain.Forbidden("the proposing operator must use cancel rather than reject")
		}
		existing, err := tx.ListOperatorAuthApprovals(req.ID)
		if err != nil {
			return err
		}
		for _, a := range existing {
			if domain.NormalizeOperatorLabel(a.OperatorLabel) == norm {
				return domain.Forbidden("operator has already recorded a decision on this request")
			}
		}
		app := &domain.OperatorAuthApproval{
			ID:            s.id(),
			RequestID:     req.ID,
			OperatorLabel: opLabel,
			Decision:      domain.OpAuthDecisionReject,
			Reason:        reason,
			DecidedAt:     now,
		}
		if err := tx.InsertOperatorAuthApproval(app, norm); err != nil {
			return err
		}
		ok, err := tx.TransitionOperatorAuthRequest(req.ID, domain.OpAuthPending, domain.OpAuthRejected, &now, nil, "")
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("authorization request is no longer pending")
		}
		req.Status = domain.OpAuthRejected
		req.DecidedAt = &now
		if err := s.auditOperatorAuth(tx, actor, req.NetworkID, auditEntry{
			Action:     domain.ActOperatorAuthRejected,
			TargetType: "operator_auth",
			TargetID:   req.ID,
			Reason:     reason,
			Before:     map[string]any{"status": string(domain.OpAuthPending)},
			After:      map[string]any{"status": string(domain.OpAuthRejected), "operator": opLabel},
		}); err != nil {
			return err
		}
		out = req
		return nil
	})
	if err != nil {
		return nil, err
	}
	if opErr != nil {
		return nil, opErr
	}
	return out, nil
}

// CancelOperatorAuth withdraws a pending or unconsumed approved request as the proposing operator.
func (s *Service) CancelOperatorAuth(ctx context.Context, actor domain.Actor, requestID, operatorLabel, reason string) (*domain.OperatorAuthRequest, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	if !domain.ValidRecordID(requestID) {
		return nil, domain.NotFound("operator authorization request")
	}
	opLabel, err := cleanLabel("operator", operatorLabel, 80)
	if err != nil {
		return nil, err
	}
	if err := requireReason(reason); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	norm := domain.NormalizeOperatorLabel(opLabel)
	var out *domain.OperatorAuthRequest
	var opErr error
	err = s.update(ctx, func(tx store.Tx) error {
		closed, err := s.closeExpiredOperatorAuthTx(tx, actor, 100)
		if err != nil {
			return err
		}
		if err := s.checkOperatorRoster(tx, opLabel); err != nil {
			return err
		}
		req, err := tx.GetOperatorAuthRequest(requestID)
		if err != nil {
			return err
		}
		if req.Status != domain.OpAuthPending && req.Status != domain.OpAuthApproved {
			opErr = domain.InvalidState("authorization request is %s", req.Status)
			if closed > 0 && req.Status == domain.OpAuthExpired {
				return nil
			}
			return opErr
		}
		if norm != domain.NormalizeOperatorLabel(req.ProposedBy) {
			return domain.Forbidden("only the proposing operator may cancel a request")
		}
		now := s.now()
		from := req.Status
		ok, err := tx.TransitionOperatorAuthRequest(req.ID, from, domain.OpAuthCancelled, &now, nil, "")
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("authorization request could not be cancelled")
		}
		if req, err = tx.GetOperatorAuthRequest(requestID); err != nil {
			return err
		}
		if err := s.auditOperatorAuth(tx, actor, req.NetworkID, auditEntry{
			Action:     domain.ActOperatorAuthCancelled,
			TargetType: "operator_auth",
			TargetID:   req.ID,
			Reason:     reason,
			Before:     map[string]any{"status": string(from)},
			After:      map[string]any{"status": string(domain.OpAuthCancelled), "operator": opLabel},
		}); err != nil {
			return err
		}
		out = req
		return nil
	})
	if err != nil {
		return nil, err
	}
	if opErr != nil {
		return nil, opErr
	}
	return out, nil
}

// consumeOperatorAuthTx validates and atomically consumes an approved,
// unexpired authorization request inside the caller's write unit. On error, the
// caller is responsible for rolling back (or committing prior lazy expiry work).
func (s *Service) consumeOperatorAuthTx(tx store.Tx, actor domain.Actor, requestID, netID string, op domain.OperatorAuthOperation, targetRef, paramsHash, consumedBy string, now time.Time) (*domain.OperatorAuthRequest, error) {
	if err := s.checkOperatorRoster(tx, consumedBy); err != nil {
		return nil, err
	}
	req, err := tx.GetOperatorAuthRequest(requestID)
	if err != nil {
		return nil, err
	}
	if req.Status != domain.OpAuthApproved {
		return req, domain.InvalidState("authorization request is %s, not approved", req.Status)
	}
	if req.IsExpired(now) {
		return req, domain.InvalidState("authorization request is expired")
	}
	hashMatch := subtle.ConstantTimeCompare([]byte(req.ParamsHash), []byte(paramsHash)) == 1
	if req.NetworkID != netID || req.Operation != op || req.TargetRef != targetRef || !hashMatch {
		return nil, domain.Forbidden("authorization request does not match operation, network, target, or parameters")
	}
	ok, err := tx.TransitionOperatorAuthRequest(req.ID, domain.OpAuthApproved, domain.OpAuthConsumed, nil, &now, consumedBy)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.InvalidState("authorization request was already consumed or closed")
	}
	req.Status = domain.OpAuthConsumed
	req.ConsumedAt = &now
	req.ConsumedBy = consumedBy
	if err := s.auditOperatorAuth(tx, actor, req.NetworkID, auditEntry{
		Action:     domain.ActOperatorAuthConsumed,
		TargetType: "operator_auth",
		TargetID:   req.ID,
		Before:     map[string]any{"status": string(domain.OpAuthApproved)},
		After: map[string]any{
			"status":               string(domain.OpAuthConsumed),
			"operation":            string(req.Operation),
			"target_ref":           req.TargetRef,
			"params_hash":          req.ParamsHash,
			"consumed_by":          consumedBy,
			"required_approvals":   req.RequiredApprovals,
			"single_operator_mode": req.SingleOperatorMode,
		},
	}); err != nil {
		return nil, err
	}
	return req, nil
}

// ConsumeOperatorAuth atomically marks an approved, unexpired request consumed
// for its exact bound (network, operation, target, params_hash), preventing replay.
func (s *Service) ConsumeOperatorAuth(ctx context.Context, actor domain.Actor, in ConsumeOperatorAuthInput) (*domain.OperatorAuthRequest, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	if !domain.ValidRecordID(in.RequestID) {
		return nil, domain.NotFound("operator authorization request")
	}
	if !in.Operation.Valid() {
		return nil, domain.Invalid("operation", "unknown operator authorization operation")
	}
	targetRef, err := cleanBoundedToken("target_ref", in.TargetRef, maxOpTargetRefLen)
	if err != nil {
		return nil, err
	}
	paramsHash, err := cleanBoundedToken("params_hash", in.ParamsHash, maxOpParamsHashLen)
	if err != nil {
		return nil, err
	}
	consumedByRaw := in.ConsumedBy
	if strings.TrimSpace(consumedByRaw) == "" {
		consumedByRaw = actor.OperatorLabel
	}
	consumedBy, err := cleanLabel("consumed_by", consumedByRaw, 80)
	if err != nil {
		return nil, err
	}
	var out *domain.OperatorAuthRequest
	var opErr error
	err = s.update(ctx, func(tx store.Tx) error {
		closed, err := s.closeExpiredOperatorAuthTx(tx, actor, 100)
		if err != nil {
			return err
		}
		netID := ""
		if strings.TrimSpace(in.NetworkID) != "" {
			net, err := resolveNetwork(tx, strings.TrimSpace(in.NetworkID))
			if err != nil {
				return err
			}
			netID = net.ID
		}
		req, err := s.consumeOperatorAuthTx(tx, actor, in.RequestID, netID, in.Operation, targetRef, paramsHash, consumedBy, s.now())
		if err != nil {
			if closed > 0 && req != nil && req.Status == domain.OpAuthExpired {
				opErr = err
				return nil
			}
			return err
		}
		out = req
		return nil
	})
	if err != nil {
		return nil, err
	}
	if opErr != nil {
		return nil, opErr
	}
	return out, nil
}

// GetOperatorAuthRequest returns a request and its immutable approvals. System actor only.
func (s *Service) GetOperatorAuthRequest(ctx context.Context, actor domain.Actor, requestID string) (*domain.OperatorAuthRequest, []*domain.OperatorAuthApproval, error) {
	if err := requireSystem(actor); err != nil {
		return nil, nil, err
	}
	if !domain.ValidRecordID(requestID) {
		return nil, nil, domain.NotFound("operator authorization request")
	}
	var req *domain.OperatorAuthRequest
	var apps []*domain.OperatorAuthApproval
	err := s.view(ctx, func(tx store.Tx) error {
		var err error
		req, err = tx.GetOperatorAuthRequest(requestID)
		if err != nil {
			return err
		}
		apps, err = tx.ListOperatorAuthApprovals(requestID)
		return err
	})
	return req, apps, err
}

// ListOperatorAuthRequests lists authorization requests, newest first. System actor only.
func (s *Service) ListOperatorAuthRequests(ctx context.Context, actor domain.Actor, netID string, status domain.OperatorAuthStatus, pg Page) ([]*domain.OperatorAuthRequest, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	if status != "" && !status.Valid() {
		return nil, domain.Invalid("status", "unknown authorization request status")
	}
	if err := validatePageIDs(pg.AfterID); err != nil {
		return nil, err
	}
	var out []*domain.OperatorAuthRequest
	err := s.view(ctx, func(tx store.Tx) error {
		resolvedNet := ""
		if strings.TrimSpace(netID) != "" {
			net, err := resolveNetwork(tx, strings.TrimSpace(netID))
			if err != nil {
				return err
			}
			resolvedNet = net.ID
		}
		var err error
		out, err = tx.ListOperatorAuthRequests(resolvedNet, status, pg.AfterID, clampPage(pg))
		return err
	})
	return out, err
}

// ExpireOperatorAuthRequests closes pending and approved requests whose TTL has
// elapsed and records audit events. System actor only; called by jobRunner.expire.
func (s *Service) ExpireOperatorAuthRequests(ctx context.Context, actor domain.Actor) (int, error) {
	if err := requireSystem(actor); err != nil {
		return 0, err
	}
	total := 0
	for {
		var n int
		err := s.update(ctx, func(tx store.Tx) error {
			var err error
			n, err = s.closeExpiredOperatorAuthTx(tx, actor, 100)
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
