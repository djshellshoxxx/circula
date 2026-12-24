package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// OperatorAccountStatusInput selects a person for minimal recovery diagnostics
// (`circula account-status`).
type OperatorAccountStatusInput struct {
	Login              string
	Reason             string
	BreakGlassSessions []string
}

// AccountMembershipSummary reports counts of a person's memberships by status,
// without exposing network identifiers or member display names.
type AccountMembershipSummary struct {
	Total     int `json:"total"`
	Active    int `json:"active"`
	Suspended int `json:"suspended"`
	Departed  int `json:"departed"`
	Pending   int `json:"pending"`
}

// OperatorAccountStatusResult carries only minimal operational/recovery state
// for a single person. Password hashes, TOTP secrets, session tokens, balances,
// transactions, and other members' personal data are never returned.
type OperatorAccountStatusResult struct {
	PersonID                      string                   `json:"person_id"`
	MustChangePassword            bool                     `json:"must_change_password"`
	MFAEnabled                    bool                     `json:"mfa_enabled"`
	RecoveryCodesRemaining        int                      `json:"recovery_codes_remaining"`
	MFARecoveryCodesRemaining     int                      `json:"mfa_recovery_codes_remaining"`
	ActiveSessions                int                      `json:"active_sessions"`
	LoginLocked                   bool                     `json:"login_locked"`
	LockedUntil                   *time.Time               `json:"locked_until,omitempty"`
	AdminNetworkCount             int                      `json:"admin_network_count"`
	AdministeredNetworkIDs        []string                 `json:"administered_network_ids,omitempty"`
	MembershipSummary             AccountMembershipSummary `json:"membership_summary"`
	PendingDeferredErasures       int                      `json:"pending_deferred_erasures"`
	BreakGlassRequiredForRecovery bool                     `json:"break_glass_required_for_recovery"`
	RecoveryReadinessNotes        []string                 `json:"recovery_readiness_notes"`
}

// OperatorAccountStatus returns minimal recovery diagnostics for a person
// (`circula account-status`). It requires SystemActor, a validated non-empty
// operator label, and a validated reason.
//
// If the target holds RoleAdmin (active or suspended) in any network, a live
// break-glass session is required for EACH such network and dual-scope audit
// events (platform + each administered network, without cross-tenant ID
// leakage) are recorded. For non-administrators a platform-scope audit event
// is recorded.
func (s *Service) OperatorAccountStatus(ctx context.Context, actor domain.Actor, in OperatorAccountStatusInput) (*OperatorAccountStatusResult, error) {
	if err := requireSystem(actor); err != nil {
		return nil, err
	}
	opLabel, err := cleanLabel("operator", actor.OperatorLabel, 80)
	if err != nil {
		return nil, err
	}
	reason, err := checkResetReason(in.Reason)
	if err != nil {
		return nil, err
	}
	login := normalizeLogin(in.Login)
	if login == "" {
		return nil, domain.Invalid("login", "required")
	}

	var out *OperatorAccountStatusResult
	err = s.update(ctx, func(tx store.Tx) error {
		person, _, err := tx.GetPersonByLogin(login)
		if err != nil {
			return domain.NotFound("person")
		}
		// Enforce live break-glass for EVERY network where target is an active
		// or suspended administrator; fail closed without authorization.
		auths, err := s.requireBreakGlassForAdmin(tx, actor, person.ID, "inspecting account status", in.BreakGlassSessions...)
		if err != nil {
			return err
		}

		// Record platform-scope (and, for admins, per-network-scope) audit evidence.
		if err := s.auditOperatorPersonAction(tx, actor, opLabel, person.ID, domain.ActOperatorAccountInspected, reason, auths,
			map[string]any{"by": "operator"}); err != nil {
			return err
		}

		mustChange, err := tx.MustChangePassword(person.ID)
		if err != nil {
			return err
		}

		mfaEnabled := false
		if mfa, err := tx.GetMFA(person.ID); err == nil {
			mfaEnabled = mfa.Enabled
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}

		acctRecoveryCodes, err := tx.CountAccountRecoveryCodes(person.ID)
		if err != nil {
			return err
		}
		mfaRecoveryCodes, err := tx.CountRecoveryCodes(person.ID)
		if err != nil {
			return err
		}

		activeSessions, err := s.countActiveSessions(tx, person.ID)
		if err != nil {
			return err
		}

		now := s.now()
		locked, lockedUntil, err := s.checkAccountLocks(tx, person.ID, login, now)
		if err != nil {
			return err
		}

		ms, err := tx.ListMembershipsOfPerson(person.ID)
		if err != nil {
			return err
		}
		var summary AccountMembershipSummary
		pendingErasures := 0
		for _, m := range ms {
			summary.Total++
			switch m.Status {
			case domain.MemberActive:
				summary.Active++
			case domain.MemberSuspended:
				summary.Suspended++
			case domain.MemberDeparted:
				summary.Departed++
			case domain.MemberPending:
				summary.Pending++
			}
			if def, err := tx.GetPendingErasureDeferral(m.NetworkID, m.ID); err != nil {
				return err
			} else if def != nil {
				pendingErasures++
			}
		}

		// Administered network IDs are exposed ONLY because requireBreakGlassForAdmin
		// already verified operator authorization for each of them.
		var adminNetIDs []string
		if len(auths) > 0 {
			adminNetIDs = make([]string, 0, len(auths))
			for _, a := range auths {
				adminNetIDs = append(adminNetIDs, a.networkID)
			}
			sort.Strings(adminNetIDs)
		}

		res := &OperatorAccountStatusResult{
			PersonID:                      person.ID,
			MustChangePassword:            mustChange,
			MFAEnabled:                    mfaEnabled,
			RecoveryCodesRemaining:        acctRecoveryCodes,
			MFARecoveryCodesRemaining:     mfaRecoveryCodes,
			ActiveSessions:                activeSessions,
			LoginLocked:                   locked,
			LockedUntil:                   lockedUntil,
			AdminNetworkCount:             len(auths),
			AdministeredNetworkIDs:        adminNetIDs,
			MembershipSummary:             summary,
			PendingDeferredErasures:       pendingErasures,
			BreakGlassRequiredForRecovery: len(auths) > 0,
		}
		res.RecoveryReadinessNotes = buildRecoveryReadinessNotes(res)
		out = res
		return nil
	})
	return out, err
}

func (s *Service) countActiveSessions(tx store.Tx, personID string) (int, error) {
	idle, maxAge, err := s.sessionLifetimes(tx, personID)
	if err != nil {
		return 0, err
	}
	now := s.now()
	const batch, maxRounds = 100, 20
	var before *store.SessionPosition
	active := 0
	for range maxRounds {
		rows, err := tx.ListSessions(personID, before, batch)
		if err != nil {
			return 0, err
		}
		for _, sess := range rows {
			if sess.RevokedAt == nil && now.Before(sessionExpiry(sess, idle, maxAge)) {
				active++
			}
		}
		if len(rows) < batch {
			break
		}
		last := rows[len(rows)-1]
		before = &store.SessionPosition{CreatedAt: last.CreatedAt, PublicID: last.PublicID}
	}
	return active, nil
}

func (s *Service) checkAccountLocks(tx store.Tx, personID, login string, now time.Time) (bool, *time.Time, error) {
	keys := []string{login, recoverKey(login), mfaKey(personID), recgenKey(personID)}
	var latest time.Time
	locked := false
	for _, k := range keys {
		_, until, found, err := tx.GetThrottle(k)
		if err != nil {
			return false, nil, err
		}
		if found && now.Before(until) {
			locked = true
			if until.After(latest) {
				latest = until
			}
		}
	}
	if !locked {
		return false, nil, nil
	}
	t := latest.UTC()
	return true, &t, nil
}

func buildRecoveryReadinessNotes(r *OperatorAccountStatusResult) []string {
	var notes []string
	if r.BreakGlassRequiredForRecovery {
		notes = append(notes, fmt.Sprintf("Break-glass required: target holds administrator role in %d network(s); live break-glass session(s) are required for unlock, reset-mfa, reset-password, and account-status.", r.AdminNetworkCount))
	} else {
		notes = append(notes, "No active or suspended administrator roles held: unlock, reset-mfa, and reset-password do not require break-glass.")
	}
	if r.LoginLocked && r.LockedUntil != nil {
		notes = append(notes, fmt.Sprintf("Account throttle active until %s; use `circula unlock` to clear login/recovery/MFA lockouts after verifying identity.", r.LockedUntil.UTC().Format(time.RFC3339)))
	} else {
		notes = append(notes, "No global login/recovery/MFA lockout active (per-address lockouts can still be cleared with `circula unlock`).")
	}
	if r.MFAEnabled {
		notes = append(notes, fmt.Sprintf("MFA is enabled (%d MFA recovery code(s) remaining); use `circula reset-mfa` only if authenticator and codes are lost.", r.MFARecoveryCodesRemaining))
	}
	if r.MustChangePassword {
		notes = append(notes, "Temporary password flag (must_change_password) is set; user must set a new password at next sign-in.")
	}
	if r.RecoveryCodesRemaining == 0 {
		notes = append(notes, "Zero unused account password recovery codes remain; password recovery requires `circula reset-password` (or local admin reset for single-network non-admins).")
	}
	if r.PendingDeferredErasures > 0 {
		notes = append(notes, fmt.Sprintf("%d deferred erasure(s) pending; process once blockers clear via `circula erasure process-deferred` (or `circula erase-member`).", r.PendingDeferredErasures))
	}
	return notes
}
