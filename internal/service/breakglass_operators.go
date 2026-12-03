package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Platform operator registry (DEC-014, addenda/SEC-013 decisions 15 and 16).
//
// A break-glass session needs two registered operators who each prove who
// they are with their own password: the one who opens it and the one named to
// confirm it. Operators are not person accounts. They have no web sign-in,
// and no person command (reset-password, reset-mfa, unlock, create-operator)
// can reach them. The registry only grows; an operator can be disabled once
// and never re-enabled or re-keyed.

// OperatorCredential names a registered platform operator and carries the
// password they typed. The CLI reads the password from the environment or
// stdin, never the command line; the service never logs or audits it.
type OperatorCredential struct {
	Name     string
	Password string
}

// EnrollOperatorInput enrols a platform operator. Sponsors are the existing
// operators who approve it, each with their own password (decision 16).
type EnrollOperatorInput struct {
	Name     string
	Password string
	Sponsors []OperatorCredential
}

// errOperatorAuth is the one answer to a failed operator authentication. It
// does not say whether the name or the password was wrong.
var errOperatorAuth = domain.Errf(domain.CodeUnauthenticated, "platform operator authentication failed")

// maxOperatorPassword bounds the work one authentication attempt may cause.
const maxOperatorPassword = 1024

// requiredSponsors is min(2, operators ever enrolled): the first operator is
// enrolled alone, the second with the first, every later one with two. A
// disabled operator still counts, so disabling never reopens the bootstrap.
func requiredSponsors(enrolled int) int {
	return min(enrolled, 2)
}

// operatorAuth is the outcome of one credential check. op is nil when the
// name matched no operator; ok is true only for a known operator whose
// password matched.
type operatorAuth struct {
	op *domain.PlatformOperator
	ok bool
}

// authenticateOperators checks each credential with one Argon2id evaluation,
// an unknown name included, so timing does not tell names apart. It reads the
// registry in its own view and hashes outside any write unit; callers re-read
// the operator's status inside their write unit.
func (s *Service) authenticateOperators(ctx context.Context, creds ...OperatorCredential) ([]operatorAuth, error) {
	names := make([]string, len(creds))
	for i, c := range creds {
		n, err := cleanLabel("operator", c.Name, 80)
		if err != nil {
			return nil, err
		}
		names[i] = n
	}
	type found struct {
		op   *domain.PlatformOperator
		hash string
	}
	rows := make([]found, len(creds))
	err := s.view(ctx, func(tx store.Tx) error {
		for i, n := range names {
			op, hash, err := tx.GetPlatformOperatorByName(n)
			switch {
			case err == nil:
				rows[i] = found{op, hash}
			case !errors.Is(err, domain.ErrNotFound):
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	work, err := s.cfg.PasswordWork.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer work.Release()
	out := make([]operatorAuth, len(creds))
	for i, c := range creds {
		out[i].op = rows[i].op
		if len(c.Password) > maxOperatorPassword {
			continue
		}
		hash := rows[i].hash
		if rows[i].op == nil {
			hash = s.dummyHash // equalise effort for an unknown name
		}
		ok, err := s.verifyLoginPassword(ctx, work, c.Password, hash)
		if err != nil {
			return nil, err
		}
		out[i].ok = ok && rows[i].op != nil
	}
	return out, nil
}

// knownOperatorIDs lists the ids of the registered operators among the
// results. Audit entries name operators by id only: a name that matched no
// operator may be a mistyped password and is never recorded.
func knownOperatorIDs(res []operatorAuth) []string {
	ids := []string{}
	for _, r := range res {
		if r.op != nil {
			ids = append(ids, r.op.ID)
		}
	}
	return ids
}

func allAuthenticated(res []operatorAuth) bool {
	for _, r := range res {
		if !r.ok {
			return false
		}
	}
	return true
}

// auditOperatorPlatform writes a platform-scope event as the platform operator.
func (s *Service) auditOperatorPlatform(tx store.Tx, actor domain.Actor, e auditEntry) error {
	e.Type = domain.ActorOperator
	return s.emit(tx, "", "", actor.RequestID, e)
}

// recordRefusal writes a refused operator attempt in its own unit of work and
// returns refusal, or the audit error if the record could not be written (the
// attempt is refused either way). netID "" writes at platform scope only.
func (s *Service) recordRefusal(ctx context.Context, actor domain.Actor, netID string, e auditEntry, refusal error) error {
	err := s.update(ctx, func(tx store.Tx) error {
		if netID != "" {
			return s.auditBreakGlass(tx, actor, netID, e)
		}
		return s.auditOperatorPlatform(tx, actor, e)
	})
	if err != nil {
		return err
	}
	return refusal
}

// EnrollPlatformOperator registers a platform operator (decision 16). It needs
// exactly requiredSponsors distinct, active operators who authenticate in the
// same call. Operator CLI only (System actor).
func (s *Service) EnrollPlatformOperator(ctx context.Context, actor domain.Actor, in EnrollOperatorInput) (*domain.PlatformOperator, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	name, err := cleanLabel("name", in.Name, 80)
	if err != nil {
		return nil, err
	}
	if err := s.validatePassword(in.Password, name); err != nil {
		return nil, err
	}
	for i, sp := range in.Sponsors {
		n, err := cleanLabel("sponsor", sp.Name, 80)
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(n, name) {
			return nil, domain.Invalid("sponsor", "an operator cannot sponsor their own enrolment")
		}
		for _, prev := range in.Sponsors[:i] {
			if strings.EqualFold(strings.TrimSpace(prev.Name), n) {
				return nil, domain.Invalid("sponsor", "the sponsors must be two different operators")
			}
		}
	}
	var enrolled int
	if err := s.view(ctx, func(tx store.Tx) error {
		enrolled, err = tx.CountPlatformOperators()
		return err
	}); err != nil {
		return nil, err
	}
	need := requiredSponsors(enrolled)
	if len(in.Sponsors) != need {
		return nil, domain.Invalid("sponsor", fmt.Sprintf("enrolling needs exactly %d sponsoring operators while %d operators are registered", need, enrolled))
	}
	res, err := s.authenticateOperators(ctx, in.Sponsors...)
	if err != nil {
		return nil, err
	}
	if !allAuthenticated(res) {
		return nil, s.recordRefusal(ctx, actor, "", auditEntry{Action: domain.ActPlatformOperatorRefused, TargetType: "platform_operator",
			After: map[string]any{"attempt": "enroll", "reason": "authentication_failed", "operators": knownOperatorIDs(res)}}, errOperatorAuth)
	}
	work, err := s.cfg.PasswordWork.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	hash, err := hashPassword(ctx, work, in.Password, s.cfg.Argon)
	work.Release()
	if err != nil {
		return nil, err
	}
	op := &domain.PlatformOperator{ID: s.id(), Name: name, Status: domain.PlatformOperatorActive}
	var refused error
	err = s.update(ctx, func(tx store.Tx) error {
		refused = nil
		n, err := tx.CountPlatformOperators()
		if err != nil {
			return err
		}
		if requiredSponsors(n) != need {
			return domain.Errf(domain.CodeConflict, "the operator registry changed meanwhile; run the command again")
		}
		sponsorIDs := knownOperatorIDs(res)
		for _, id := range sponsorIDs {
			sp, err := tx.GetPlatformOperator(id)
			if err != nil {
				return err
			}
			if !sp.Active() {
				refused = domain.Forbidden("sponsor %q is disabled", sp.Name)
				return s.auditOperatorPlatform(tx, actor, auditEntry{Action: domain.ActPlatformOperatorRefused, TargetType: "platform_operator",
					After: map[string]any{"attempt": "enroll", "reason": "sponsor_disabled", "operators": sponsorIDs}})
			}
		}
		op.CreatedAt = s.now()
		if err := tx.InsertPlatformOperator(op, hash); err != nil {
			if domain.CodeOf(err) == domain.CodeConflict {
				return domain.Errf(domain.CodeConflict, "an operator with this name is already registered")
			}
			return err
		}
		return s.auditOperatorPlatform(tx, actor, auditEntry{Action: domain.ActPlatformOperatorEnrolled, TargetType: "platform_operator",
			TargetID: op.ID, After: map[string]any{"name": name, "sponsors": sponsorIDs, "bootstrap": need < 2}})
	})
	if err != nil {
		return nil, err
	}
	if refused != nil {
		return nil, refused
	}
	return op, nil
}

// DisablePlatformOperator disables an operator for good. One authenticated,
// active operator suffices (it only removes authority); an operator may
// disable themself. Pending sessions that need the disabled operator can no
// longer be confirmed. Operator CLI only (System actor).
func (s *Service) DisablePlatformOperator(ctx context.Context, actor domain.Actor, name string, by OperatorCredential, reason string) (*domain.PlatformOperator, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	target, err := cleanLabel("name", name, 80)
	if err != nil {
		return nil, err
	}
	if err := requireReason(reason); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	res, err := s.authenticateOperators(ctx, by)
	if err != nil {
		return nil, err
	}
	if !allAuthenticated(res) {
		return nil, s.recordRefusal(ctx, actor, "", auditEntry{Action: domain.ActPlatformOperatorRefused, TargetType: "platform_operator",
			After: map[string]any{"attempt": "disable", "reason": "authentication_failed", "operators": knownOperatorIDs(res)}}, errOperatorAuth)
	}
	var out *domain.PlatformOperator
	var refused error
	err = s.update(ctx, func(tx store.Tx) error {
		refused = nil
		actorOp, err := tx.GetPlatformOperator(res[0].op.ID)
		if err != nil {
			return err
		}
		if !actorOp.Active() {
			refused = errOperatorAuth
			return s.auditOperatorPlatform(tx, actor, auditEntry{Action: domain.ActPlatformOperatorRefused, TargetType: "platform_operator",
				After: map[string]any{"attempt": "disable", "reason": "operator_disabled", "operators": []string{actorOp.ID}}})
		}
		t, _, err := tx.GetPlatformOperatorByName(target)
		if err != nil {
			return domain.NotFound("platform operator")
		}
		ok, err := tx.DisablePlatformOperator(t.ID, s.now())
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidState("platform operator is already disabled")
		}
		if out, err = tx.GetPlatformOperator(t.ID); err != nil {
			return err
		}
		return s.auditOperatorPlatform(tx, actor, auditEntry{Action: domain.ActPlatformOperatorDisabled, TargetType: "platform_operator",
			TargetID: t.ID, Reason: reason,
			Before: map[string]any{"status": domain.PlatformOperatorActive},
			After:  map[string]any{"status": domain.PlatformOperatorDisabled, "name": t.Name, "by": actorOp.ID}})
	})
	if err != nil {
		return nil, err
	}
	if refused != nil {
		return nil, refused
	}
	return out, nil
}

// ListPlatformOperators lists the registry (names, status, times; never a
// hash). Operator CLI only (System actor).
func (s *Service) ListPlatformOperators(ctx context.Context, actor domain.Actor) ([]*domain.PlatformOperator, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	var out []*domain.PlatformOperator
	err := s.view(ctx, func(tx store.Tx) error {
		var err error
		out, err = tx.ListPlatformOperators()
		return err
	})
	return out, err
}
