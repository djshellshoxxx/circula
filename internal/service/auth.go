package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/passwordwork"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// RegisterInput creates a global identity. Adapters decide who may call
// RegisterPerson (setup secret, invitation, open sign-up): the service
// enforces only data rules.
type RegisterInput struct {
	Login    string
	Password string
	// RevealDuplicate makes a taken login fail with CodeConflict. Only trusted
	// operator tooling (the CLI) may set it; network-facing adapters must leave
	// it false so sign-up cannot be used to probe which logins exist (SA-10).
	RevealDuplicate bool
}

func normalizeLogin(l string) string { return strings.ToLower(strings.TrimSpace(l)) }

func validLogin(l string) error {
	if len(l) < 3 || len(l) > 254 {
		return domain.Invalid("login", "must be 3 to 254 characters")
	}
	for _, r := range l {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return domain.Invalid("login", "must not contain spaces or control characters")
		}
	}
	return nil
}

// RegisterPerson creates a Person with an Argon2id password hash.
//
// Uniform response (SA-10, SEC-005): when the login is already taken the call
// does the same hashing work, leaves the existing account untouched, records a
// platform audit event and returns success with a decoy Person whose ID matches
// no stored row (nobody can sign in with it). The caller therefore cannot tell
// a new login from an existing one; adapters must not auto-login or otherwise
// branch on the outcome, and should tell the user to sign in with the details
// they chose. RegisterInput.RevealDuplicate restores the conflict for the CLI.
func (s *Service) RegisterPerson(ctx context.Context, in RegisterInput) (*domain.Person, error) {
	return s.registerPerson(ctx, in, nil)
}

// RegisterPersonAsOperator records host-controlled provisioning distinctly
// from self-registration. The operator is the actor; the new person is only
// the target and gains no platform or network authority from this operation.
func (s *Service) RegisterPersonAsOperator(ctx context.Context, actor domain.Actor, in RegisterInput) (*domain.Person, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	in.RevealDuplicate = true
	return s.registerPerson(ctx, in, &actor)
}

func (s *Service) registerPerson(ctx context.Context, in RegisterInput, operator *domain.Actor) (*domain.Person, error) {
	login := normalizeLogin(in.Login)
	if err := validLogin(login); err != nil {
		return nil, err
	}
	if err := s.validatePassword(in.Password, login); err != nil {
		return nil, err
	}
	work, err := s.cfg.PasswordWork.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer work.Release()
	hash, err := hashPassword(ctx, work, in.Password, s.cfg.Argon)
	if err != nil {
		return nil, err
	}
	p := &domain.Person{ID: s.id(), Login: login, CreatedAt: s.now()}
	err = s.update(ctx, func(tx store.Tx) error {
		if err := tx.InsertPerson(p, hash); err != nil {
			if domain.CodeOf(err) != domain.CodeConflict {
				return err
			}
			if in.RevealDuplicate {
				return domain.Errf(domain.CodeConflict, "login unavailable")
			}
			existing, _, gerr := tx.GetPersonByLogin(login)
			if gerr != nil {
				return gerr
			}
			return s.auditPlatform(tx, domain.Actor{PersonID: existing.ID}, auditEntry{
				Action: domain.ActRegisterDuplicate, TargetType: "person", TargetID: existing.ID})
		}
		actor := domain.Actor{PersonID: p.ID}
		event := auditEntry{Action: domain.ActPersonRegistered, TargetType: "person", TargetID: p.ID}
		if operator != nil {
			actor, event.Type = *operator, domain.ActorOperator
		}
		return s.auditPlatform(tx, actor, event)
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

// LoginStep verifies credentials and returns an opaque bearer session token (shown
// once; only its SHA-256 is stored). Unknown logins and wrong passwords return
// the identical ErrUnauthenticated and do equal hashing work (SEC-005). After
// five consecutive failures further attempts for that login (from that client
// address, see WithClientIP and throttle.go, SA2-10) are refused with
// ErrRateLimited for 15 minutes (SEC-006); success resets the counters.
//
// Atomicity (AUTH-01, SA-04): the lock check and the attempt reservation happen
// in ONE write unit before the password is verified. Every evaluated attempt
// is counted up front, so N parallel guesses are counted as N and, once the
// threshold is reached, later ones are refused without being evaluated; at most
// throttleAfter guesses can be evaluated per lock window regardless of
// concurrency. Success deletes the counter. Malformed logins (validLogin) are
// refused uniformly without touching the throttle table, so its keys are
// bounded by valid login strings (and purged by Purge).
//
// A person with a second factor gets LoginResult.MFAChallenge instead of a
// token (SEC-007); CompleteMFA then issues the session. Login (mfa_login.go)
// is the password-only wrapper that refuses MFA persons.
func (s *Service) LoginStep(ctx context.Context, login, password string) (result *LoginResult, resultErr error) {
	defer func() { s.observeAuthentication("password", resultErr) }()
	work, err := s.cfg.PasswordWork.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer work.Release()
	login = normalizeLogin(login)
	if validLogin(login) != nil {
		if _, err := verifyPassword(ctx, work, password, s.dummyHash); err != nil {
			return nil, err
		}
		return nil, domain.ErrUnauthenticated
	}
	var person *domain.Person
	var hash string
	err = s.update(ctx, func(tx store.Tx) error {
		if err := s.reserveAttemptCtx(ctx, tx, login); err != nil {
			return err
		}
		p, h, err := tx.GetPersonByLogin(login)
		switch {
		case err == nil:
			person, hash = p, h
		case !errors.Is(err, domain.ErrNotFound):
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	ok := false
	if person != nil {
		ok, err = s.verifyLoginPassword(ctx, work, password, hash) // hashes even an unusable stored hash (BR-05)
	} else {
		_, err = verifyPassword(ctx, work, password, s.dummyHash) // equalise effort
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.ErrUnauthenticated // the attempt was counted above
	}
	token, err := randToken(32)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var challenge string
	err = s.update(ctx, func(tx store.Tx) error {
		// AUD4-F06: Argon2 ran outside any write unit. A password change,
		// recovery or reset that committed meanwhile revoked every session and
		// challenge; issuing one now for the superseded password would survive
		// it. Write units are serialized, so re-reading here closes the window.
		p, h, err := tx.GetPersonByLogin(login)
		if err != nil {
			return authnErr(err)
		}
		if p.ID != person.ID || h != hash {
			return domain.ErrUnauthenticated
		}
		person = p
		if err := s.clearThrottle(ctx, tx, login); err != nil {
			return err
		}
		if c, ok, err := s.mfaChallengeIfEnabled(tx, person.ID); err != nil || ok {
			challenge = c
			return err
		}
		return tx.InsertSession(&domain.Session{IDHash: hashToken(token), PersonID: person.ID,
			CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(s.cfg.SessionMax)})
	})
	if err != nil {
		return nil, err
	}
	s.rehashOnLogin(ctx, work, person.ID, password, hash)
	if challenge != "" {
		return &LoginResult{Person: person, MFAChallenge: challenge}, nil
	}
	return &LoginResult{Token: token, Person: person}, nil
}

// rehashOnLogin upgrades a stored hash written with other Argon2id parameters
// than the current configuration (SEC-001, SEC-005). It runs only after the
// password was proven and the sign-in unit committed, so a wrong password, an
// unusable hash or a sign-in superseded by a password change never reaches it.
// It reuses the sign-in's admission ticket (no second slot), replaces only the
// hash that was verified (as AUD4-F06 does for ChangePassword), and leaves
// sessions and tokens alone: the password is the same. It is best effort: a
// failure is logged without any password or hash material and never fails the
// sign-in; the next sign-in tries again. Not audited: no credential changes.
func (s *Service) rehashOnLogin(ctx context.Context, work *passwordwork.Ticket, personID, password, verified string) {
	cur, _, _, ok := parsePHC(verified)
	if !ok || cur == s.cfg.Argon {
		return
	}
	nh, err := hashPassword(ctx, work, password, s.cfg.Argon)
	if err == nil {
		err = s.update(ctx, func(tx store.Tx) error {
			_, h, err := tx.GetPerson(personID)
			if err != nil || h != verified { // changed meanwhile: do not overwrite
				return err
			}
			return tx.SetPasswordHash(personID, nh)
		})
	}
	if err != nil {
		slog.Warn("password hash upgrade skipped", "person", personID, "error", err.Error())
	}
}

func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// authnErr maps a lookup failure for a credential: only "no such credential"
// is unauthenticated. Store failures (busy database, I/O) are returned as they
// are, so an outage never looks like a logout (AUTH-02).
func authnErr(err error) error {
	if errors.Is(err, domain.ErrNotFound) {
		return domain.ErrUnauthenticated
	}
	return err
}

// SessionWindow describes a live session's timestamps and effective idle and
// absolute lifetimes, including any shorter administrator or reviewer timeouts
// (SEC-003, DEC-005). It carries no role names or credential material.
type SessionWindow struct {
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	Idle       time.Duration
	MaxAge     time.Duration
}

func (s *Service) loadSession(ctx context.Context, token string) (id string, sess *domain.Session, must bool, win SessionWindow, err error) {
	id = hashToken(token)
	var idle, maxAge time.Duration
	if err := s.view(ctx, func(tx store.Tx) (err error) {
		if sess, err = tx.GetSession(id); err != nil {
			return err
		}
		if idle, maxAge, err = s.sessionLifetimes(tx, sess.PersonID); err != nil {
			return err
		}
		must, err = tx.MustChangePassword(sess.PersonID)
		return err
	}); err != nil {
		return "", nil, false, SessionWindow{}, authnErr(err)
	}
	now := s.now()
	if sess.RevokedAt != nil || !now.Before(sess.ExpiresAt) || !now.Before(sess.CreatedAt.Add(maxAge)) ||
		!now.Before(sess.LastSeenAt.Add(idle)) {
		return "", nil, false, SessionWindow{}, domain.ErrUnauthenticated
	}
	return id, sess, must, SessionWindow{
		CreatedAt:  sess.CreatedAt,
		LastSeenAt: sess.LastSeenAt,
		ExpiresAt:  sess.ExpiresAt,
		Idle:       idle,
		MaxAge:     maxAge,
	}, nil
}

// SessionWindow returns the live timing window for token without refreshing
// last_seen or recording authentication observations. Unknown, revoked or
// expired sessions return domain.ErrUnauthenticated.
func (s *Service) SessionWindow(ctx context.Context, token string) (SessionWindow, error) {
	_, _, _, win, err := s.loadSession(ctx, token)
	return win, err
}

// AuthenticateSession resolves a session token to an Actor together with the
// session's effective timing window (including any shorter role-specific
// lifetimes, SEC-003 / DEC-005). It has the same validation, last_seen refresh
// and observability semantics as Authenticate.
func (s *Service) AuthenticateSession(ctx context.Context, token string) (result domain.Actor, win SessionWindow, resultErr error) {
	defer func() { s.observeAuthentication("session", resultErr) }()
	id, sess, must, win, err := s.loadSession(ctx, token)
	if err != nil {
		return domain.Actor{}, SessionWindow{}, err
	}
	now := s.now()
	if now.Sub(sess.LastSeenAt) > time.Minute {
		if err := s.update(ctx, func(tx store.Tx) error { return tx.TouchSession(id, now) }); err == nil {
			win.LastSeenAt = now
		}
	}
	return domain.Actor{PersonID: sess.PersonID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}, MustChangePassword: must, SessionID: id}, win, nil
}

// Authenticate resolves a session token to an Actor. Revoked, idle-expired or
// absolutely expired sessions are rejected (SEC-003). A person who holds the
// administrator or reviewer role in any network gets the role-specific idle
// and absolute lifetimes when those are shorter (Config.AdminSessionIdle and
// friends, DEC-005); the role is judged on every request, so a role granted
// after sign-in shortens the running session at once. last_seen is refreshed
// at most once a minute.
func (s *Service) Authenticate(ctx context.Context, token string) (domain.Actor, error) {
	a, _, err := s.AuthenticateSession(ctx, token)
	return a, err
}

// Logout revokes the session behind token. Unknown tokens are ignored.
func (s *Service) Logout(ctx context.Context, token string) error {
	return s.update(ctx, func(tx store.Tx) error { return tx.RevokeSession(hashToken(token), s.now()) })
}

// PasswordChange is the input of ChangePasswordWith. KeepTokens is the explicit
// opt-in to leave the person's API tokens valid; its zero value revokes them
// (API-067a).
type PasswordChange struct {
	Current, New string
	KeepTokens   bool
}

// PasswordChangeResult reports what the change did beyond the password itself.
type PasswordChangeResult struct {
	TokensRevoked int
}

// ChangePassword changes the password with the default policy: every session
// and every API token of the person is revoked (SEC-003, API-067a).
func (s *Service) ChangePassword(ctx context.Context, actor domain.Actor, oldPW, newPW string) error {
	_, err := s.ChangePasswordWith(ctx, actor, PasswordChange{Current: oldPW, New: newPW})
	return err
}

// ChangePasswordWith verifies the current password, sets the new one and
// revokes every session of the person, including the caller's (SEC-003). It
// also revokes every API token of the person in the same unit of work unless
// in.KeepTokens is set (API-067a), and reports how many were revoked. A failed
// proof revokes nothing.
func (s *Service) ChangePasswordWith(ctx context.Context, actor domain.Actor, in PasswordChange) (res PasswordChangeResult, resultErr error) {
	oldPW, newPW := in.Current, in.New
	defer func() { s.observeAuthentication("password_proof", resultErr) }()
	// A pending forced change must not block the change itself (SEC-008), but
	// the scope rule still applies, so judge the scope without the flag.
	scoped := actor
	scoped.MustChangePassword = false
	if !scoped.Can(domain.ScopeWrite) || actor.PersonID == "" {
		return res, domain.ErrForbidden
	}
	work, err := s.cfg.PasswordWork.Acquire(ctx)
	if err != nil {
		return res, err
	}
	defer work.Release()
	var login string
	if err := s.view(ctx, func(tx store.Tx) error {
		p, _, err := tx.GetPerson(actor.PersonID)
		if err == nil {
			login = p.Login
		}
		return err
	}); err != nil {
		return res, authnErr(err)
	}
	if err := s.validatePassword(newPW, login); err != nil {
		return res, err
	}
	// AUD4-F04: current-password guesses are counted durably before the
	// comparison, sharing the recgen budget with the other re-authentication
	// checks (checkCurrentPassword), so a stolen session cannot guess the
	// password faster than the configured throttle, and a restart does not
	// reset the count.
	var hash string
	if err := s.update(ctx, func(tx store.Tx) error {
		if err := s.reserveAttempt(tx, recgenKey(actor.PersonID)); err != nil {
			return err
		}
		_, h, err := tx.GetPerson(actor.PersonID)
		hash = h
		return authnErr(err)
	}); err != nil {
		return res, err
	}
	ok, err := verifyPassword(ctx, work, oldPW, hash)
	if err != nil {
		return res, err
	}
	if !ok {
		return res, domain.ErrUnauthenticated // the attempt was counted above
	}
	nh, err := hashPassword(ctx, work, newPW, s.cfg.Argon)
	if err != nil {
		return res, err
	}
	revoked := 0
	err = s.update(ctx, func(tx store.Tx) error {
		revoked = 0
		// AUD4-F06: replace only the hash that was verified. A concurrent
		// change, recovery or reset already superseded the old password.
		if _, cur, err := tx.GetPerson(actor.PersonID); err != nil {
			return authnErr(err)
		} else if cur != hash {
			return domain.ErrUnauthenticated
		}
		if err := tx.SetPasswordHash(actor.PersonID, nh); err != nil {
			return err
		}
		if err := tx.RevokeSessionsOf(actor.PersonID, s.now()); err != nil {
			return err
		}
		// API-067a: tokens are revoked in this same unit of work unless the
		// person chose to keep them.
		if !in.KeepTokens {
			n, err := tx.RevokeTokensOf(actor.PersonID, s.now())
			if err != nil {
				return err
			}
			revoked = n
		}
		// SA2-13, as for recovery and resets: a second-factor challenge issued
		// for the old password must not complete after the change.
		if err := tx.DeleteMFAChallengesOf(actor.PersonID); err != nil {
			return err
		}
		if err := tx.DeleteThrottle(recgenKey(actor.PersonID)); err != nil {
			return err
		}
		if err := s.secNotice(tx, actor.PersonID, domain.NoticePasswordChanged, ""); err != nil {
			return err
		}
		if err := tx.SetMustChangePassword(actor.PersonID, false); err != nil {
			return err
		}
		// The count and the choice are recorded; never a token value or hash.
		return s.auditPlatform(tx, actor, auditEntry{Action: domain.ActPasswordChanged,
			TargetType: "person", TargetID: actor.PersonID,
			After: map[string]any{"tokens_revoked": revoked, "tokens_kept": in.KeepTokens}})
	})
	if err != nil {
		return res, err
	}
	return PasswordChangeResult{TokensRevoked: revoked}, nil
}
