package service_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// parityWorld: ana trades with ben (with a memo naming her), has a listing, and
// departs. Ben then opens a dispute on the trade, so a direct erasure of ana
// is blocked by a live dispute. Ana has also had one wrong password attempt, so
// a password-throttle row for her exists (self erasure must clear it).
func parityWorld(t *testing.T) (*world, *domain.Dispute) {
	t.Helper()
	w := newWorld(t, nil)
	tx := tu.Must(w.Svc.ProposeTransaction(w.Ctx, w.a, w.net.ID, service.ProposeInput{CounterpartyID: w.bM.ID,
		Direction: service.ProposerPays, Amount: 2500, Note: memoText, IdempotencyKey: w.Key()}))
	tu.Must(w.accept(w.b, tx.ID))
	tu.Must(w.Svc.CreateListing(w.Ctx, w.a, w.net.ID, service.ListingInput{Type: domain.ListingOffer, Title: listText,
		Description: "fresh, " + listText, IdempotencyKey: w.Key()}))
	w.depart(w.admin, w.aM)
	_, _ = w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", "wrong wrong wrong")
	d := tu.Must(w.Svc.OpenDispute(w.Ctx, w.b, w.net.ID, service.OpenDisputeInput{TxID: tx.ID, Category: "other",
		Statement: "late", IdempotencyKey: w.Key()}))
	return w, d
}

// parityState is the end state an erasure leaves behind, as observable from
// the database and the audit trail. It holds no personal data itself.
type parityState struct {
	LoginKept        bool   // the person keeps the original login
	LoginErased      bool   // the person row was anonymised ("erased-<id>")
	PersonErased     bool   // member_erasures.person_erased
	NameReplaced     bool   // display name is the "Former member" placeholder
	PIIHits          int    // columns still holding the member's name
	MFARows          int    // second-factor rows of the person
	NoticeRows       int    // notices of the person
	ThrottleRows     int    // password-throttle rows naming the person
	TokenNameHits    int    // API token names still stored
	AuditSummary     string // SummaryAfter of member.anonymised, minus nothing
	LedgerUnchanged  bool
	LedgerVerifiedOK bool
}

func (w *world) parityState(t *testing.T, personID, memberID, ledgerBefore string) parityState {
	t.Helper()
	var s parityState
	s.LoginKept = w.count(t, `SELECT COUNT(*) FROM persons WHERE login = ?`, anaLogin) == 1
	s.LoginErased = w.count(t, `SELECT COUNT(*) FROM persons WHERE id = ? AND login = ?`, personID, "erased-"+personID) == 1
	s.PersonErased = w.count(t, `SELECT COUNT(*) FROM member_erasures WHERE member_id = ? AND person_erased = 1`, memberID) == 1
	s.NameReplaced = strings.HasPrefix(w.displayName(t, memberID), "Former member ")
	s.PIIHits = len(dbMatches(t, w.Store.DB(), anaName))
	s.MFARows = w.count(t, `SELECT COUNT(*) FROM person_mfa WHERE person_id = ?`, personID)
	s.NoticeRows = w.count(t, `SELECT COUNT(*) FROM security_notices WHERE person_id = ?`, personID)
	s.ThrottleRows = w.count(t, `SELECT COUNT(*) FROM login_throttle WHERE login = ?`, "recgen: "+personID)
	s.TokenNameHits = len(dbMatches(t, w.Store.DB(), "AnaSecretLaptop"))
	evs := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActMemberAnonymised}))
	if len(evs) != 1 {
		t.Fatalf("member.anonymised events: %d, want 1", len(evs))
	}
	s.AuditSummary = evs[0].SummaryAfter
	s.LedgerUnchanged = w.ledgerState(t) == ledgerBefore
	s.LedgerVerifiedOK = tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)).OK
	return s
}

// The immediate end state of each requester kind is the reference. A deferred
// erasure of the same kind, once its dispute is closed and it is processed,
// must leave the identical state: PII gone, login state as the immediate path
// leaves it, ledger untouched.
//
// The dispute is withdrawn in both worlds so the immediate erasure is not blocked
// and the deferred one, processed afterwards, sees the same closed dispute.
func TestDeferredErasureMatchesImmediatePerRequesterKind(t *testing.T) {
	const pw = "correct horse battery"
	kinds := []struct {
		name      string
		immediate func(w *world) (*service.ErasureReport, error)
		deferred  func(w *world) (*service.ErasureReport, error)
		// loginKept: the immediate path keeps the login for this kind (A3-05).
		loginKept bool
	}{
		{
			name:      "self",
			immediate: func(w *world) (*service.ErasureReport, error) { return w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", pw) },
			deferred:  func(w *world) (*service.ErasureReport, error) { return w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", pw) },
		},
		{
			name: "admin",
			immediate: func(w *world) (*service.ErasureReport, error) {
				return w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "admin request")
			},
			deferred: func(w *world) (*service.ErasureReport, error) {
				return w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "admin request")
			},
			loginKept: true,
		},
		{
			name: "system",
			immediate: func(w *world) (*service.ErasureReport, error) {
				return w.Svc.AnonymiseMember(w.Ctx, domain.SystemActor("cli-erase-member"), w.net.ID, w.aM.ID, "operator request")
			},
			deferred: func(w *world) (*service.ErasureReport, error) {
				return w.Svc.AnonymiseMember(w.Ctx, domain.SystemActor("cli-erase-member"), w.net.ID, w.aM.ID, "operator request")
			},
		},
	}
	for _, k := range kinds {
		t.Run(k.name, func(t *testing.T) {
			// Immediate: the dispute is closed first, so nothing is deferred.
			wi, di := parityWorld(t)
			tu.Must(wi.Svc.WithdrawDispute(wi.Ctx, wi.b, wi.net.ID, di.ID))
			ledgerI := wi.ledgerState(t)
			rep, err := k.immediate(wi)
			if err != nil {
				t.Fatalf("immediate erasure: %v", err)
			}
			want := wi.parityState(t, wi.aM.PersonID, rep.MemberID, ledgerI)
			if want.LoginKept != k.loginKept {
				t.Fatalf("immediate %s: login kept = %v, want %v", k.name, want.LoginKept, k.loginKept)
			}

			// Deferred: refused while the dispute is open, then processed once it is closed.
			wd, dd := parityWorld(t)
			ledgerD := wd.ledgerState(t)
			_, err = k.deferred(wd)
			wantCode(t, err, domain.ErrBlocked)
			tu.Must(wd.Svc.WithdrawDispute(wd.Ctx, wd.b, wd.net.ID, dd.ID))
			rp := tu.Must(wd.Svc.ProcessDeferredErasures(wd.Ctx))
			if rp.Processed != 1 || rp.Blocked != 0 {
				t.Fatalf("processing report: %+v", rp)
			}
			got := wd.parityState(t, wd.aM.PersonID, wd.aM.ID, ledgerD)

			if got != want {
				t.Errorf("deferred %s end state differs from immediate:\nimmediate %+v\ndeferred  %+v", k.name, want, got)
			}
			if !got.LedgerUnchanged || !got.LedgerVerifiedOK {
				t.Errorf("ledger after deferred %s: unchanged=%v verified=%v", k.name, got.LedgerUnchanged, got.LedgerVerifiedOK)
			}
			if got.PIIHits != 0 || !got.NameReplaced {
				t.Errorf("PII left after deferred %s: hits=%d name replaced=%v", k.name, got.PIIHits, got.NameReplaced)
			}
		})
	}
}

// A deferred self erasure must clear the person's password-throttle rows, as
// the immediate self erasure does, and must record the request as self.
func TestDeferredSelfErasureClearsThrottleAndRecordsSelf(t *testing.T) {
	w, d := parityWorld(t)
	if n := w.count(t, `SELECT COUNT(*) FROM login_throttle WHERE login = ?`, "recgen: "+w.a.PersonID); n == 0 {
		t.Fatal("fixture: no password-throttle row for the person")
	}
	_, err := w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", "correct horse battery")
	wantCode(t, err, domain.ErrBlocked)
	tu.Must(w.Svc.WithdrawDispute(w.Ctx, w.b, w.net.ID, d.ID))
	tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
	if n := w.count(t, `SELECT COUNT(*) FROM login_throttle WHERE login = ?`, "recgen: "+w.a.PersonID); n != 0 {
		t.Errorf("password-throttle rows left after deferred self erasure: %d", n)
	}
	evs := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActMemberAnonymised}))
	if len(evs) != 1 || !strings.Contains(evs[0].SummaryAfter, `"self":true`) {
		t.Errorf("member.anonymised does not record the self request: %+v", evs)
	}
}

// Processing a deferral records the operator as the audit actor, but the
// requester kind is kept on the deferral and in the completion event.
func TestDeferredProcessingKeepsRequesterKindOnAudit(t *testing.T) {
	w, d := parityWorld(t)
	_, err := w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "admin request")
	wantCode(t, err, domain.ErrBlocked)
	tu.Must(w.Svc.WithdrawDispute(w.Ctx, w.b, w.net.ID, d.ID))
	tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
	evs := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActErasureDeferralDone}))
	if len(evs) != 1 || !strings.Contains(evs[0].SummaryAfter, fmt.Sprintf(`"requested_by":%q`, domain.DeferralRequestedByAdmin)) {
		t.Errorf("deferral_done does not carry the admin requester kind: %+v", evs)
	}
}
