package service

import (
	"context"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// unusablePasswordHash is not a PHC string, so verifyPassword always refuses it.
const unusablePasswordHash = "!erased"

// ErasureReport says what AnonymiseMember changed. It holds counts, no personal data.
type ErasureReport struct {
	MemberID          string
	DisplayName       string // the replacement name
	Listings          int64
	Memos             int64
	DisputeStatements int64
	Signals           int64 // activity signals naming the member, deleted (SEC-026)
	PersonErased      bool
}

// formerName is the replacement display name: stable, unique enough, no personal data.
func formerName(memberID string) string {
	short := memberID
	if len(short) > 8 {
		short = short[len(short)-8:]
	}
	return "Former member " + short
}

// AnonymiseMember irreversibly removes the personal data of a DEPARTED member
// while keeping the ledger intact (SEC-018). An administrator of the network
// (or a System actor, the operator CLI) may do it for anyone, but only the
// member themselves or the operator CLI also erase the login (A3-05); the member may do
// it for themselves through EraseMyData.
//
// Refused unless the member is departed and has no blocker: a proposed or
// disputed transaction, or an unresolved dispute they are a party to. A reason
// is mandatory and goes to the audit event member.anonymised. It must not name
// the person: the audit chain is hashed over it and is never rewritten.
//
// Changed: the display name becomes "Former member <short id>"; the member's
// listings are archived and their text replaced; memos (transaction notes) the
// member wrote and the statements of disputes they opened are cleared; and,
// when the person holds no other non-departed membership anywhere, the person
// row is anonymised (login "erased-<id>", unusable password hash), all sessions
// are revoked and API tokens revoked and renamed.
//
// Kept untouched: ids, accounts, balances, entries, transaction rows (amounts,
// status, reasons written by administrators), status events, audit events and
// their hashes (docs/dev/erasure.md). VerifyLedger passes before and after.
func (s *Service) AnonymiseMember(ctx context.Context, actor domain.Actor, netID, memberID, reason string) (*ErasureReport, error) {
	return s.anonymise(ctx, actor, netID, memberID, reason, erasureMode{})
}

// EraseMyData is the departed member erasing their own personal data (SEC-018).
// The reason is optional. The current password is required (step-up): a stolen
// session alone must not be able to destroy the owner's login. Guesses share
// the recgen throttle with MFA enrolment; a wrong password is a validation
// error on the "password" field and changes nothing.
func (s *Service) EraseMyData(ctx context.Context, actor domain.Actor, netID, reason, password string) (*ErasureReport, error) {
	if strings.TrimSpace(reason) == "" {
		reason = "requested by the member"
	}
	if err := s.mfaActor(actor); err != nil {
		return nil, err
	}
	work, err := s.cfg.PasswordWork.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer work.Release()
	hash, err := s.checkCurrentPassword(ctx, work, actor, password)
	if err != nil {
		return nil, err
	}
	return s.anonymise(ctx, actor, netID, "", reason, erasureMode{self: true, checkedHash: hash})
}

// erasureMode says how an erasure was asked for.
type erasureMode struct {
	self        bool   // the member erases their own data (EraseMyData)
	checkedHash string // self: the password hash checked before the unit of work
	processing  bool   // ProcessDeferredErasures: runs a deferral already recorded
}

func (s *Service) anonymise(ctx context.Context, actor domain.Actor, netID, memberID, reason string, mode erasureMode) (*ErasureReport, error) {
	if err := requireReason(reason); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	var rep *ErasureReport
	var personID string
	var deferred *erasureDeferralRequest
	err := s.update(ctx, func(tx store.Tx) error {
		p, err := s.open(tx, actor, netID, domain.ScopeWrite)
		if err != nil {
			return err
		}
		if mode.self {
			// The password was checked before this write; it must still be the stored one.
			if _, cur, err := tx.GetPerson(actor.PersonID); err != nil {
				return authnErr(err)
			} else if mode.checkedHash == "" || cur != mode.checkedHash {
				return domain.Invalid("password", "is not correct")
			}
			if err := tx.DeleteThrottle(recgenKey(actor.PersonID)); err != nil { // a right password clears its guesses
				return err
			}
			if p.member == nil {
				return domain.Forbidden("a member is required")
			}
			memberID = p.member.ID
		} else {
			if err := p.requireAdmin(); err != nil {
				return err
			}
			if err := p.requireLasting(); err != nil { // A3-02
				return err
			}
		}
		if !domain.ValidRecordID(memberID) {
			return domain.NotFound("member")
		}
		target, err := tx.GetMember(netID, memberID)
		if err != nil {
			return domain.NotFound("member")
		}
		if done, err := tx.GetErasure(netID, target.ID); err != nil {
			return err
		} else if done != nil {
			return domain.InvalidState("member is already anonymised")
		}
		if target.Status != domain.MemberDeparted {
			return domain.InvalidState("member is %s; only departed members can be anonymised", target.Status)
		}
		// A deferred erasure is re-checked from scratch; it must still have a recorded deferral.
		pending, err := tx.GetPendingErasureDeferral(netID, target.ID)
		if err != nil {
			return err
		}
		if mode.processing && pending == nil {
			return domain.InvalidState("no deferred erasure is recorded for this member")
		}
		txBlockers, disputeBlockers, err := erasureBlockers(tx, netID, target.ID)
		if err != nil {
			return err
		}
		if blockers := append(txBlockers, disputeBlockers...); len(blockers) > 0 {
			// A live dispute defers the request (SEC-018); anything else in flight refuses it.
			if len(disputeBlockers) > 0 && !mode.processing {
				deferred = &erasureDeferralRequest{memberID: target.ID, personID: target.PersonID, self: mode.self, blockers: blockers}
				return &domain.Error{Code: domain.CodeBlocked, Msg: "erasure is deferred until the open dispute is closed", Blockers: blockers}
			}
			return &domain.Error{Code: domain.CodeBlocked, Msg: "anonymisation is blocked", Blockers: blockers}
		}
		now := s.now()
		rep = &ErasureReport{MemberID: target.ID, DisplayName: formerName(target.ID)}
		if err := tx.SetMemberDisplayName(netID, target.ID, rep.DisplayName); err != nil {
			return err
		}
		if rep.Listings, err = tx.AnonymiseListings(netID, target.ID, "Erased listing", now); err != nil {
			return err
		}
		if rep.Memos, err = tx.RedactTransactionNotes(netID, target.ID); err != nil {
			return err
		}
		if rep.DisputeStatements, err = tx.RedactDisputeStatements(netID, target.ID); err != nil {
			return err
		}
		// SEC-026: every activity signal naming the member (as either member of a
		// pair) is deleted in this unit of work, open or resolved.
		if rep.Signals, err = tx.DeleteSignalsOfMember(netID, target.ID); err != nil {
			return err
		}
		if nr, ok := tx.(interface {
			RedactNotificationNames(netID, memberID, name string) (int64, error)
		}); ok {
			if _, err = nr.RedactNotificationNames(netID, target.ID, target.DisplayName); err != nil {
				return err
			}
		}
		// A3-05: a tenant administrator must not destroy a login that may serve
		// other networks. The person row is erased only by the person (self) or
		// the operator CLI (System actor).
		// A deferred administrator request never removes the login (A3-05). The
		// member's own deferred request does: they passed the step-up when asking.
		eraseLogin := mode.self || (p.actor.System && (!mode.processing || pending.RequestedBy != domain.DeferralRequestedByAdmin))
		if eraseLogin {
			if rep.PersonErased, err = s.erasePersonIfUnused(tx, target); err != nil {
				return err
			}
		}
		// SA2-17: stored replay records name the person's actions; drop them.
		idemNet := netID
		if rep.PersonErased {
			idemNet = ""
		}
		if _, err := tx.DeleteIdemOfActor(idemNet, target.PersonID); err != nil {
			return err
		}
		personID = target.PersonID
		if err := tx.InsertErasure(&domain.ErasureRecord{MemberID: target.ID, NetworkID: netID, PersonID: target.PersonID,
			ErasedAt: now, PersonErased: rep.PersonErased}); err != nil {
			return err
		}
		if pending != nil {
			// The deferred request is complete: mark it done and audit it, in this unit.
			if err := tx.MarkErasureDeferralDone(pending.ID, now); err != nil {
				return err
			}
			if err := s.audit(tx, p, auditEntry{Type: p.actorType(domain.ActorSystem), Action: domain.ActErasureDeferralDone,
				TargetType: "member", TargetID: target.ID, Subjects: []string{target.ID},
				After: map[string]any{"requested_by": pending.RequestedBy}}); err != nil {
				return err
			}
		}
		// A deferred self request is the member's own erasure, run later: it
		// records as self and clears their password guesses, as EraseMyData does.
		selfRequest := mode.self || (mode.processing && pending.RequestedBy == domain.DeferralRequestedBySelf)
		if mode.processing && selfRequest {
			if err := tx.DeleteThrottle(recgenKey(target.PersonID)); err != nil {
				return err
			}
		}
		at := domain.ActorAdmin
		if mode.self {
			at = domain.ActorMember
		}
		return s.audit(tx, p, auditEntry{Type: p.actorType(at), Action: domain.ActMemberAnonymised, TargetType: "member",
			TargetID: target.ID, Reason: reason, Subjects: []string{target.ID},
			Before: map[string]any{"status": target.Status},
			After: map[string]any{"person_erased": rep.PersonErased, "listings": rep.Listings, "memos": rep.Memos,
				"dispute_statements": rep.DisputeStatements, "signals": rep.Signals, "self": selfRequest}})
	})
	if err != nil {
		if deferred != nil {
			if derr := s.recordErasureDeferral(ctx, actor, netID, deferred); derr != nil {
				return nil, derr
			}
		}
		return nil, err
	}
	if s.cfg.OnMemberErased != nil {
		s.cfg.OnMemberErased(netID, personID)
	}
	return rep, nil
}

// erasureBlockers lists what prevents anonymisation: anything still in flight.
// Transactions and disputes are returned apart: a live dispute defers the
// erasure (SEC-018), while a proposed or disputed transaction refuses it.
func erasureBlockers(tx store.Tx, netID, memberID string) (txBlockers, disputeBlockers []string, err error) {
	open, err := tx.ListTransactions(netID, store.TxFilter{MemberID: memberID,
		Statuses: []domain.TxStatus{domain.TxProposed, domain.TxDisputed}, Limit: 500})
	if err != nil {
		return nil, nil, err
	}
	for _, t := range open {
		txBlockers = append(txBlockers, string(t.Status)+" transaction "+t.ID)
	}
	ds, err := tx.ListDisputes(netID, store.DisputeFilter{PartyID: memberID, Limit: 500,
		Statuses: []domain.DisputeStatus{domain.DisputeOpen, domain.DisputeUnderReview, domain.DisputePostingPending}})
	if err != nil {
		return nil, nil, err
	}
	for _, d := range ds {
		disputeBlockers = append(disputeBlockers, "unresolved dispute "+d.ID)
	}
	return txBlockers, disputeBlockers, nil
}

// erasePersonIfUnused anonymises the person row when no membership of theirs
// (other than the one being erased) is still alive. Departed memberships in
// other networks do not keep the login alive: they cannot sign in to anything.
func (s *Service) erasePersonIfUnused(tx store.Tx, target *domain.Member) (bool, error) {
	ms, err := tx.ListMembershipsOfPerson(target.PersonID)
	if err != nil {
		return false, err
	}
	for _, m := range ms {
		if m.ID != target.ID && m.Status != domain.MemberDeparted {
			return false, nil
		}
	}
	person, _, err := tx.GetPerson(target.PersonID)
	if err != nil {
		return false, err
	}
	now := s.now()
	if err := tx.AnonymisePerson(person.ID, "erased-"+person.ID, unusablePasswordHash); err != nil {
		return false, err
	}
	// Both sign-in and recovery keys contain the login, including their
	// address-specific buckets. Person-ID keys contain no erased login.
	for _, key := range []string{person.Login, recoverKey(person.Login)} {
		if _, err := tx.DeleteThrottleFamily(key); err != nil {
			return false, err
		}
	}
	if err := tx.RevokeSessionsOf(person.ID, now); err != nil {
		return false, err
	}
	// SA2-05 / SEC-018: second-factor material, pending login challenges and
	// notices (which can carry token names) are personal data too.
	if err := tx.DeleteMFA(person.ID); err != nil {
		return false, err
	}
	if err := tx.DeleteMFAChallengesOf(person.ID); err != nil {
		return false, err
	}
	if err := tx.ReplaceRecoveryCodes(person.ID, nil); err != nil {
		return false, err
	}
	if err := tx.DeleteAccountRecoveryCodes(person.ID); err != nil {
		return false, err
	}
	if err := tx.DeleteNoticesOf(person.ID); err != nil {
		return false, err
	}
	return true, tx.RedactTokensOf(person.ID, now)
}
