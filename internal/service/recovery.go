package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// Account recovery without email (SEC-008). See docs/dev/recovery.md.

const (
	// RecoveryCodeCount is the size of a batch.
	RecoveryCodeCount = 10
	recoveryCodeBytes = 10 // 80 bits, 16 base32 characters
	recoveryCodeChars = 16
	// adminResetsPerHour caps successful AdminResetPassword calls per admin.
	adminResetsPerHour = 10
	maxResetReasonLen  = 500
	// CredentialRecoveryCooldown is how long after a recovery or reset (by
	// anyone) the person may not take a dispute, challenge or re-review
	// decision (AUD4-F02). It keys on the person, so a role revoked and
	// regranted does not restart or end it early.
	CredentialRecoveryCooldown = 72 * time.Hour
)

// Kinds of credential reset recorded in credential_reset_log (AUD4-F02).
const (
	resetKindAdmin        = "admin"
	resetKindOperator     = "operator"
	resetKindRecoveryCode = "recovery_code"
)

var recoveryEnc = base32.StdEncoding.WithPadding(base32.NoPadding)

// errRecovery is the single refusal of RecoverPassword for an unknown login,
// a malformed code, a wrong code and a used code (SEC-005 style uniformity).
func errRecovery() error {
	return domain.Errf(domain.CodeUnauthenticated, "recovery details are not valid")
}

// recoverKey names the login_throttle row of self-service recovery. The space
// cannot occur in a login (validLogin), so it never collides with a login's
// own throttle row.
func recoverKey(login string) string { return "recover: " + login }

// recgenKey throttles password guesses made while generating codes.
func recgenKey(personID string) string { return "recgen: " + personID }

// reserveAttempt is the Login pattern: refuse while locked, otherwise count
// the attempt up front so parallel guesses cannot beat the limit.
func (s *Service) reserveAttempt(tx store.Tx, key string) error {
	f, until, err := s.readThrottle(tx, key, s.cfg.AuthThrottleAttempts)
	if err != nil {
		return err
	}
	now := s.now()
	if now.Before(until) {
		return domain.Errf(domain.CodeRateLimited, "too many attempts; try again later")
	}
	n := f + 1
	return tx.PutThrottle(key, n, now.Add(s.lockAfter(n, s.cfg.AuthThrottleAttempts)))
}

// normalizeRecoveryCode upper-cases and strips separators. ok is false when
// the result cannot be a code.
func normalizeRecoveryCode(c string) (string, bool) {
	var b strings.Builder
	for _, r := range strings.ToUpper(c) {
		switch {
		case r == '-' || r == ' ' || r == '\t':
		case (r >= 'A' && r <= 'Z') || (r >= '2' && r <= '7'):
			b.WriteRune(r)
		default:
			return "", false
		}
	}
	return b.String(), b.Len() == recoveryCodeChars
}

func formatRecoveryCode(norm string) string {
	return norm[0:4] + "-" + norm[4:8] + "-" + norm[8:12] + "-" + norm[12:16]
}

// recoveryHash salts with the person id so equal codes of two people differ.
func recoveryHash(personID, norm string) string {
	sum := sha256.Sum256([]byte("circula/recovery/v1\x00" + personID + "\x00" + norm))
	return hex.EncodeToString(sum[:])
}

// GenerateRecoveryCodes replaces the person's recovery codes with a fresh
// batch of RecoveryCodeCount and returns them once; only salted SHA-256
// hashes are stored. It needs the current password and a full-scope session
// or token (not a network-restricted one). Every previous code stops working.
// Password guesses are throttled like login guesses.
func (s *Service) GenerateRecoveryCodes(ctx context.Context, actor domain.Actor, password string) (result []string, resultErr error) {
	defer func() { s.observeAuthentication("password_proof", resultErr) }()
	if actor.MustChangePassword {
		return nil, domain.PasswordChangeRequired()
	}
	if actor.PersonID == "" || !actor.Can(domain.ScopeWrite) || actor.NetworkScope != "" {
		return nil, domain.ErrForbidden
	}
	work, err := s.cfg.PasswordWork.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer work.Release()
	var hash string
	err = s.update(ctx, func(tx store.Tx) error {
		if err := s.reserveAttempt(tx, recgenKey(actor.PersonID)); err != nil {
			return err
		}
		_, h, err := tx.GetPerson(actor.PersonID)
		hash = h
		return authnErr(err)
	})
	if err != nil {
		return nil, err
	}
	ok, err := verifyPassword(ctx, work, password, hash)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.ErrUnauthenticated // the attempt was counted above
	}
	codes := make([]string, RecoveryCodeCount)
	hashes := make([]string, RecoveryCodeCount)
	ids := make([]string, RecoveryCodeCount)
	for i := range codes {
		raw := make([]byte, recoveryCodeBytes)
		if _, err := rand.Read(raw); err != nil {
			return nil, err
		}
		norm := recoveryEnc.EncodeToString(raw)
		codes[i], hashes[i], ids[i] = formatRecoveryCode(norm), recoveryHash(actor.PersonID, norm), s.id()
	}
	err = s.update(ctx, func(tx store.Tx) error {
		// A password change/reset during verification invalidates this proof;
		// it must not be followed by fresh recovery material for the old password.
		if _, currentHash, err := tx.GetPerson(actor.PersonID); err != nil {
			return authnErr(err)
		} else if currentHash != hash {
			return domain.ErrUnauthenticated
		}
		if err := tx.ReplaceAccountRecoveryCodes(actor.PersonID, ids, hashes, s.now()); err != nil {
			return err
		}
		if err := tx.DeleteThrottle(recgenKey(actor.PersonID)); err != nil {
			return err
		}
		return s.auditPlatform(tx, actor, auditEntry{Action: domain.ActRecoveryCodesGenerated,
			TargetType: "person", TargetID: actor.PersonID, After: map[string]any{"count": RecoveryCodeCount}})
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

// RecoveryCodesRemaining reports how many unused recovery codes the caller has.
func (s *Service) RecoveryCodesRemaining(ctx context.Context, actor domain.Actor) (int, error) {
	if actor.PersonID == "" || !actor.Can(domain.ScopeRead) {
		return 0, domain.ErrForbidden
	}
	var n int
	err := s.view(ctx, func(tx store.Tx) (err error) { n, err = tx.CountAccountRecoveryCodes(actor.PersonID); return })
	return n, err
}

// RecoverPassword resets a forgotten password with a recovery code. Nothing is
// signed in: the person must log in afterwards.
//
//   - Uniform: unknown login, malformed code, wrong code and used code all
//     return the same ErrUnauthenticated, and none of them runs the Argon2
//     hash (A3-04: the expensive work is only done for a throttle-admitted
//     attempt that presents a code that is valid right now, so guessing
//     cannot be used to burn CPU; the code is consumed atomically later).
//   - Throttled: attempts are counted per login ("recover: "+login) before the
//     code is evaluated, with the escalating lock of Login; a locked login is
//     refused with ErrRateLimited whether or not it exists.
//   - Atomic: consuming the code, the new password, revocation of every session
//     and API token, removal of the remaining codes and the audit event are one
//     unit; of N parallel uses of one code exactly one succeeds.
//   - The remaining codes are deleted because a code in the wrong hands means
//     the sheet may be compromised; generate a new batch after signing in.
func (s *Service) RecoverPassword(ctx context.Context, login, code, newPassword string) (resultErr error) {
	defer func() { s.observeAuthentication("recovery", resultErr) }()
	if err := s.validatePassword(newPassword, login); err != nil {
		return err // says nothing about the code; the login is the caller's own input
	}
	login = normalizeLogin(login)
	if validLogin(login) != nil {
		return errRecovery()
	}
	work, err := s.cfg.PasswordWork.Acquire(ctx)
	if err != nil {
		return err
	}
	defer work.Release()
	var person *domain.Person
	err = s.update(ctx, func(tx store.Tx) error {
		if err := s.reserveAttemptCtx(ctx, tx, recoverKey(login)); err != nil {
			return err
		}
		p, _, err := tx.GetPersonByLogin(login)
		switch {
		case err == nil:
			person = p
		case domain.CodeOf(err) != domain.CodeNotFound:
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	norm, wellFormed := normalizeRecoveryCode(code)
	pid := "-" // matches no row: the unknown-login path runs the same statements
	if person != nil {
		pid = person.ID
	}
	if !wellFormed {
		norm = strings.Repeat("A", recoveryCodeChars)
	}
	// A3-04: look at the code (read only) before spending Argon2 on the new
	// password. The same statement runs for an unknown login.
	var valid bool
	if err := s.view(ctx, func(tx store.Tx) (err error) {
		valid, err = tx.HasUnusedAccountRecoveryCode(pid, recoveryHash(pid, norm))
		return err
	}); err != nil {
		return err
	}
	if !valid || person == nil || !wellFormed {
		return errRecovery()
	}
	nh, err := hashPassword(ctx, work, newPassword, s.cfg.Argon)
	if err != nil {
		return err
	}
	return s.update(ctx, func(tx store.Tx) error {
		ok, err := tx.ConsumeAccountRecoveryCode(pid, recoveryHash(pid, norm), s.now())
		if err != nil {
			return err
		}
		if !ok || person == nil || !wellFormed {
			return errRecovery()
		}
		now := s.now()
		if err := tx.SetPasswordHash(pid, nh); err != nil {
			return err
		}
		if err := s.markCredentialReset(tx, pid, "", resetKindRecoveryCode, now); err != nil { // AUD4-F02
			return err
		}
		if err := tx.SetMustChangePassword(pid, false); err != nil {
			return err
		}
		if err := tx.RevokeSessionsOf(pid, now); err != nil {
			return err
		}
		if _, err := tx.RevokeTokensOf(pid, now); err != nil {
			return err
		}
		if err := tx.DeleteAccountRecoveryCodes(pid); err != nil {
			return err
		}
		if err := tx.DeleteMFAChallengesOf(pid); err != nil { // SA2-13
			return err
		}
		// The password has changed and old sessions are revoked. Guesses of
		// that old password must not lock management of the recovered account.
		if err := tx.DeleteThrottle(recgenKey(pid)); err != nil {
			return err
		}
		for _, k := range []string{recoverKey(login), login} {
			if _, err := tx.DeleteThrottleFamily(k); err != nil {
				return err
			}
		}
		if err := s.secNotice(tx, pid, domain.NoticePasswordChanged, "recovery code used"); err != nil { // SA2-03
			return err
		}
		return s.auditPlatform(tx, domain.Actor{PersonID: pid}, auditEntry{Action: domain.ActPersonRecovered,
			TargetType: "person", TargetID: pid})
	})
}

// requireCredentialCooldown refuses a decision by a person whose credential
// was recovered or reset less than CredentialRecoveryCooldown ago (AUD4-F02).
// Callers run it inside the decision's write unit after the role guards.
func (s *Service) requireCredentialCooldown(tx store.Tx, personID string) error {
	at, err := tx.GetCredentialRecoveredAt(personID)
	if err != nil {
		return err
	}
	if at != nil && s.now().Before(at.Add(CredentialRecoveryCooldown)) {
		return domain.Forbidden("this account's credential was recovered or reset in the last 72 hours; it cannot decide until the cooldown ends")
	}
	return nil
}

// requireNoResetByParty is the second layer of AUD4-F02. A decider whose
// credential was ever reset by an administrator who is conflicted on the case
// is refused on that case, permanently, whatever their role history; the
// cooldown only delays. conflicted reports whether a member of the case's
// network is a party to it (nil when not). The reset administrator is matched
// through their memberships in netID.
func (s *Service) requireNoResetByParty(tx store.Tx, netID, personID string, conflicted func(memberID string) error) error {
	performers, err := tx.CredentialResetPerformers(personID)
	if err != nil {
		return err
	}
	for _, perf := range performers {
		ms, err := tx.ListMembershipsOfPerson(perf)
		if err != nil {
			return err
		}
		for _, m := range ms {
			if m.NetworkID != netID {
				continue
			}
			if err := conflicted(m.ID); err != nil {
				if domain.CodeOf(err) == domain.CodeForbidden {
					return domain.Forbidden("this account's credential was reset by an administrator who is a party to this case; it cannot decide this case")
				}
				return err
			}
		}
	}
	return nil
}

// disputeConflict is the conflict of a member on a dispute: a party to the
// transaction, anyone who took part in its reversal (DOM-038), or the opener.
func disputeConflict(tx store.Tx, netID string, t *domain.Transaction, d *domain.Dispute) func(string) error {
	return func(memberID string) error {
		if memberID == d.OpenedBy {
			return domain.Forbidden("conflict of interest: you opened this dispute")
		}
		return independent(tx, netID, t, memberID)
	}
}

// newTempPassword returns a random password that satisfies the policy.
func (s *Service) newTempPassword() (string, error) {
	for range 5 {
		t, err := randToken(15) // 120 bits
		if err != nil {
			return "", err
		}
		if s.validatePassword(t) == nil {
			return t, nil
		}
	}
	return "", domain.Errf(domain.CodeInternal, "cannot generate a temporary password")
}

func checkResetReason(r string) (string, error) {
	r = strings.TrimSpace(r)
	switch n := utf8.RuneCountInString(r); {
	case n < 3:
		return "", domain.Invalid("reason", "required (at least 3 characters)")
	case n > maxResetReasonLen:
		return "", domain.Invalid("reason", "too long")
	}
	return r, nil
}

// markCredentialReset starts the cooldown and appends the reset to the
// performer log (AUD4-F02). performedBy is the administrator, "" otherwise.
func (s *Service) markCredentialReset(tx store.Tx, personID, performedBy, kind string, at time.Time) error {
	if err := tx.SetCredentialRecoveredAt(personID, at); err != nil {
		return err
	}
	return tx.RecordCredentialReset(personID, performedBy, kind, at)
}

// resetPerson applies the common effects of an administrator or operator
// reset inside tx: new password, forced change, all sessions, tokens and
// recovery codes revoked, and the login's throttles cleared so the temporary
// password can be used at once.
func (s *Service) resetPerson(tx store.Tx, personID, login, tempHash, performedBy, kind string) error {
	now := s.now()
	if err := tx.SetPasswordHash(personID, tempHash); err != nil {
		return err
	}
	if err := s.markCredentialReset(tx, personID, performedBy, kind, now); err != nil { // AUD4-F02
		return err
	}
	if err := tx.SetMustChangePassword(personID, true); err != nil {
		return err
	}
	if err := tx.RevokeSessionsOf(personID, now); err != nil {
		return err
	}
	if _, err := tx.RevokeTokensOf(personID, now); err != nil {
		return err
	}
	if err := tx.DeleteAccountRecoveryCodes(personID); err != nil {
		return err
	}
	// AUD4-F04: ChangePassword shares this durable proof budget. Resetting
	// it lets the temporary-password owner complete the forced change even
	// if guesses through an old session exhausted the previous budget.
	if err := tx.DeleteThrottle(recgenKey(personID)); err != nil {
		return err
	}
	for _, k := range []string{login, recoverKey(login)} {
		if _, err := tx.DeleteThrottleFamily(k); err != nil {
			return err
		}
	}
	// SA2-13: a second-factor challenge issued before the reset must not finish.
	if err := tx.DeleteMFAChallengesOf(personID); err != nil {
		return err
	}
	return s.secNotice(tx, personID, domain.NoticePasswordChanged, "password reset by an administrator or operator") // SA2-03
}

// AdminResetPassword lets an active administrator of netID reset the password
// of an active member of that network. It returns a one-time temporary
// password; show it to the administrator once and hand it over out of band.
// The person must change it at first sign-in (Actor.MustChangePassword).
//
// Guards: administrator role (or System actor); the target must be an active
// member of THIS network (anyone else is NotFound, so another network's
// administrator learns nothing); never one's own account (including through a
// second membership); the target must not hold the administrator or reviewer
// role here (AUD4-F02) nor a membership in any other network (SA2-01: those need the operator
// CLI, since a reset hands over the person's whole identity); a reason is mandatory; at most adminResetsPerHour
// successful resets per administrator per hour. Resetting another
// administrator is flagged high_risk in the audit event.
func (s *Service) AdminResetPassword(ctx context.Context, actor domain.Actor, netID, memberID, reason string) (string, error) {
	reason, err := checkResetReason(reason)
	if err != nil {
		return "", err
	}
	work, err := s.cfg.PasswordWork.Acquire(ctx)
	if err != nil {
		return "", err
	}
	defer work.Release()
	temp, err := s.newTempPassword()
	if err != nil {
		return "", err
	}
	th, err := hashPassword(ctx, work, temp, s.cfg.Argon)
	if err != nil {
		return "", err
	}
	err = s.update(ctx, func(tx store.Tx) error {
		p, m, err := s.adminOnMember(tx, actor, netID, memberID, false)
		if err != nil {
			return err
		}
		if err := p.requireLasting(); err != nil { // A3-F02, DEC-014: a credential outlives the session
			return err
		}
		// AUD4-F02: the reset is attributed to the administrator's person id in
		// credential_reset_log and in the platform audit event. Without one the
		// party link cannot be recorded, so refuse rather than reset unattributed.
		if !p.actor.System && p.actor.PersonID == "" {
			return domain.Forbidden("the administrator's account has no person identity; the reset cannot be attributed")
		}
		if m.Status != domain.MemberActive {
			return domain.NotFound("member")
		}
		if p.actor.PersonID != "" && m.PersonID == p.actor.PersonID {
			return domain.Forbidden("administrators cannot perform this action on themselves")
		}
		if !p.actor.System {
			n, err := tx.CountAuditSince(netID, domain.ActMemberPasswordReset, p.memberID(), s.now().Add(-time.Hour))
			if err != nil {
				return err
			}
			if n >= adminResetsPerHour {
				return domain.Errf(domain.CodeRateLimited, "too many password resets this hour")
			}
		}
		person, _, err := tx.GetPerson(m.PersonID)
		if err != nil {
			return domain.NotFound("member")
		}
		if !p.actor.System {
			// SA2-01: a password reset replaces the person's global identity, so a
			// network administrator may only reset an account that exists in this
			// network alone and holds no administrator role here. Anything else
			// needs the platform operator (`circula reset-password`).
			// AUD4-F02: an administrator who could take over a reviewer account
			// could decide their own dispute as that reviewer.
			if m.HasRole(domain.RoleAdmin) || m.HasRole(domain.RoleReviewer) {
				return domain.Forbidden("this account can only be reset by the platform operator")
			}
			others, err := tx.ListMembershipsOfPerson(person.ID)
			if err != nil {
				return err
			}
			for _, o := range others {
				// Departed and anonymised memberships still authorize their own
				// ledger and transaction history (DOM-039). A local administrator
				// cannot replace the credentials protecting that retained access.
				if o.NetworkID != netID {
					return domain.Forbidden("this account can only be reset by the platform operator")
				}
			}
		}
		// AUD4-F02: the administrator who reset the credential is recorded, so a
		// decision on a case they are party to stays refused (requireNoResetByParty).
		by, kind := p.actor.PersonID, resetKindAdmin
		if p.actor.System {
			by, kind = "", resetKindOperator
		}
		if err := s.resetPerson(tx, person.ID, person.Login, th, by, kind); err != nil {
			return err
		}
		risk := m.HasRole(domain.RoleAdmin)
		if err := s.audit(tx, p, auditEntry{Type: p.actorType(domain.ActorAdmin), Action: domain.ActMemberPasswordReset,
			TargetType: "member", TargetID: m.ID, Reason: reason, Subjects: []string{m.ID},
			After: map[string]any{"must_change_password": true, "high_risk": risk}}); err != nil {
			return err
		}
		return s.auditPlatform(tx, p.actor, auditEntry{Action: domain.ActPersonPasswordReset,
			TargetType: "person", TargetID: person.ID, Reason: reason,
			After: map[string]any{"by": "network_administrator", "high_risk": risk}})
	})
	if err != nil {
		return "", err
	}
	return temp, nil
}

// requireBreakGlassForAdmin is the A3-04 gate (DEC-014, accepted 2026-12-03):
// taking over the login of a person who holds the administrator role in any
// network (active or suspended, since a suspended administrator retains the
// role and can be reinstated) needs a live break-glass session of EACH such
// network. Any lookup failure refuses (fail closed). what names the action for
// the refusal text. Returns the resolved authorizing sessions for audit
// attribution.
func (s *Service) requireBreakGlassForAdmin(tx store.Tx, actor domain.Actor, personID, what string, sessionIDs ...string) ([]adminBreakGlassAuth, error) {
	ms, err := tx.ListMembershipsOfPerson(personID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	explicit := map[string]*domain.BreakGlassSession{}
	for _, raw := range sessionIDs {
		sid := strings.TrimSpace(raw)
		if sid == "" {
			continue
		}
		b, err := tx.GetBreakGlass(sid)
		if err != nil {
			if domain.CodeOf(err) == domain.CodeNotFound {
				return nil, domain.Forbidden("break-glass session is not open")
			}
			return nil, err
		}
		if b.ClosedAt != nil || !now.Before(b.ExpiresAt) {
			return nil, domain.Forbidden("break-glass session is not open")
		}
		if _, dup := explicit[b.NetworkID]; dup {
			return nil, domain.Invalid("session", "duplicate break-glass session specified for the same network")
		}
		explicit[b.NetworkID] = b
	}
	var auths []adminBreakGlassAuth
	closedExpired := false
	for _, m := range ms {
		if (m.Status != domain.MemberActive && m.Status != domain.MemberSuspended) || !m.HasRole(domain.RoleAdmin) {
			continue
		}
		if !closedExpired {
			if _, err := s.closeExpired(tx, actor, 100); err != nil {
				return nil, err
			}
			closedExpired = true
		}
		var b *domain.BreakGlassSession
		if chosen, ok := explicit[m.NetworkID]; ok {
			b = chosen
			delete(explicit, m.NetworkID)
		} else {
			b, err = s.resolveBreakGlassSession(tx, m.NetworkID, "")
			if err != nil {
				name := m.NetworkID
				if n, nerr := tx.GetNetwork(m.NetworkID); nerr == nil {
					name = n.Slug
				}
				switch domain.CodeOf(err) {
				case domain.CodeForbidden:
					return nil, domain.Forbidden("this person is an administrator of %s; %s needs an open break-glass session for that network", name, what)
				case domain.CodeValidation:
					return nil, domain.Invalid("session", fmt.Sprintf("multiple live break-glass sessions are open for %s; specify -session", name))
				default:
					return nil, err
				}
			}
		}
		second, err := secondOperatorOf(tx, b)
		if err != nil {
			return nil, err
		}
		auths = append(auths, adminBreakGlassAuth{networkID: m.NetworkID, memberID: m.ID, session: b, second: second})
	}
	if len(explicit) > 0 {
		return nil, domain.Forbidden("break-glass session does not match an administered network of this person")
	}
	return auths, nil
}

// OperatorResetPassword is the platform operator's reset for use from the CLI
// (`circula reset-password`). actor must be domain.SystemActor. It does what
// AdminResetPassword does without a network: temporary password returned once,
// forced change, every session, token and recovery code revoked, audit event
// with the mandatory reason. An unknown login is NotFound (the CLI is trusted).
// The login of an active or suspended administrator of any network is reset
// only while every such network has a live break-glass session (A3-04).
func (s *Service) OperatorResetPassword(ctx context.Context, actor domain.Actor, login, reason string) (string, error) {
	return s.OperatorResetPasswordWithSessions(ctx, actor, login, reason)
}

// OperatorResetPasswordWithSessions is OperatorResetPassword with optional
// explicit break-glass session IDs when a network has multiple live sessions.
func (s *Service) OperatorResetPasswordWithSessions(ctx context.Context, actor domain.Actor, login, reason string, sessionIDs ...string) (string, error) {
	if !actor.System {
		return "", domain.ErrForbidden
	}
	opLabel, err := optionalOperatorLabel(actor)
	if err != nil {
		return "", err
	}
	reason, err = checkResetReason(reason)
	if err != nil {
		return "", err
	}
	login = normalizeLogin(login)
	work, err := s.cfg.PasswordWork.Acquire(ctx)
	if err != nil {
		return "", err
	}
	defer work.Release()
	temp, err := s.newTempPassword()
	if err != nil {
		return "", err
	}
	th, err := hashPassword(ctx, work, temp, s.cfg.Argon)
	if err != nil {
		return "", err
	}
	err = s.update(ctx, func(tx store.Tx) error {
		person, _, err := tx.GetPersonByLogin(login)
		if err != nil {
			return domain.NotFound("person")
		}
		auths, err := s.requireBreakGlassForAdmin(tx, actor, person.ID, "resetting the password", sessionIDs...)
		if err != nil {
			return err
		}
		if err := s.resetPerson(tx, person.ID, login, th, "", resetKindOperator); err != nil { // no performer: no party link
			return err
		}
		return s.auditOperatorPersonAction(tx, actor, opLabel, person.ID, domain.ActPersonPasswordReset, reason, auths,
			map[string]any{"by": "operator", "must_change_password": true})
	})
	if err != nil {
		return "", err
	}
	return temp, nil
}
