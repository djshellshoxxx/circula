package service_test

import (
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-018 (docs/specs/09-security-privacy.md, docs/specs/addenda/SEC-018.md
// decision 11): a proposed transaction refuses erasure without deferral,
// whereas a live dispute (including under_review) records a deferred erasure
// entry, audits erasure.deferred, notifies the requester, and completes via
// ProcessDeferredErasures after dispute resolution with ledger intact.
func TestSEC018ErasureDeferralLifecycle(t *testing.T) {
	t.Run("proposed transaction refuses without deferral", func(t *testing.T) {
		w := newWorld(t, nil)
		// Propose a trade while active; depart only works without open tx, so
		// simulate the departed+proposed edge state directly to verify the rule
		// that non-dispute blockers never write an erasure_deferrals row.
		tx := tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 500))
		if tx.Status != domain.TxProposed {
			t.Fatalf("expected proposed tx, got %s", tx.Status)
		}
		if _, err := w.Store.DB().Exec(`UPDATE members SET status = 'departed', departed_at = ? WHERE id = ?`,
			w.Clock.Now().UnixMilli(), w.aM.ID); err != nil {
			t.Fatal(err)
		}

		_, err := w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "request")
		wantCode(t, err, domain.ErrBlocked)
		if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferrals WHERE member_id = ?`, w.aM.ID); n != 0 {
			t.Fatalf("proposed transaction recorded %d deferrals, want 0", n)
		}
		if n := countOfAction(w.auditActions(w.net.ID), domain.ActErasureDeferred); n != 0 {
			t.Fatalf("proposed transaction emitted %d erasure.deferred events, want 0", n)
		}
	})

	t.Run("under_review dispute defers and completes after resolution", func(t *testing.T) {
		w, d := deferredWorld(t)
		tu.Must(w.Svc.StartDisputeReview(w.Ctx, w.admin, w.net.ID, d.ID))
		beforeName := w.displayName(t, w.aM.ID)
		beforeLedger := w.ledgerState(t)

		_, err := w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "sec018 request")
		wantCode(t, err, domain.ErrBlocked)
		var de *domain.Error
		if !asDomain(err, &de) || !anyContains(de.Blockers, "unresolved dispute") {
			t.Fatalf("expected unresolved dispute blocker, got %+v", de)
		}

		if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferrals WHERE network_id = ? AND member_id = ? AND reason_code = 'open_dispute' AND requested_by = 'admin'`,
			w.net.ID, w.aM.ID); n != 1 {
			t.Fatalf("deferral rows = %d, want 1", n)
		}
		if n := countOfAction(w.auditActions(w.net.ID), domain.ActErasureDeferred); n != 1 {
			t.Fatalf("erasure.deferred events = %d, want 1", n)
		}
		if n := countOfKind(w.inbox(w.admin), service.NotifErasureDeferred); n != 1 {
			t.Fatalf("deferral notices = %d, want 1", n)
		}
		if got := w.displayName(t, w.aM.ID); got != beforeName {
			t.Fatalf("display name changed while deferred: %q", got)
		}

		// Still blocked while dispute remains under_review.
		still := tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
		if still.Processed != 0 || still.Blocked != 1 {
			t.Fatalf("process while under_review: %+v, want 0 processed / 1 blocked", still)
		}

		// Resolve dispute and re-run deferred processing.
		tu.Must(w.Svc.ResolveDispute(w.Ctx, w.admin, w.net.ID, service.ResolveInput{
			DisputeID:      d.ID,
			Outcome:        domain.OutcomeDismissed,
			Rationale:      "closed for erasure",
			IdempotencyKey: w.Key(),
		}))
		done := tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
		if done.Processed != 1 || done.Blocked != 0 {
			t.Fatalf("process after resolution: %+v, want 1 processed / 0 blocked", done)
		}
		if name := w.displayName(t, w.aM.ID); !strings.HasPrefix(name, "Former member ") {
			t.Fatalf("display name not pseudonymised after completion: %q", name)
		}
		if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferral_outcomes o JOIN erasure_deferrals d ON d.id = o.deferral_id WHERE d.member_id = ? AND o.outcome = 'done'`,
			w.aM.ID); n != 1 {
			t.Fatalf("deferral outcome rows = %d, want 1", n)
		}
		actions := w.auditActions(w.net.ID)
		if countOfAction(actions, domain.ActErasureDeferralDone) != 1 || countOfAction(actions, domain.ActMemberAnonymised) != 1 {
			t.Fatalf("unexpected audit trail after completion: %v", actions)
		}
		if got := w.ledgerState(t); got != beforeLedger {
			t.Fatalf("ledger changed across deferred erasure:\nbefore %s\nafter  %s", beforeLedger, got)
		}
		if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
			t.Fatalf("VerifyLedger failed after deferred erasure: %v", rep.Findings)
		}

		// Idempotent re-run writes nothing new.
		rerun := tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
		if rerun.Processed != 0 || rerun.Blocked != 0 {
			t.Fatalf("idempotent re-run = %+v, want 0/0", rerun)
		}
	})
}
