package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// ledgerAuditState is everything QA-016 says a refused attempt must leave
// alone: the ledger (transactions, entries, their sum, every balance) and the
// audit trail (event count). checksum additionally pins every other table.
type ledgerAuditState struct {
	txs, entries, audits int
	entrySum             int64
	balances             [3]int64
	checksum             string
}

func qa016State(t *testing.T, w *world) ledgerAuditState {
	t.Helper()
	var s ledgerAuditState
	s.txs = countRows(t, w.Env, "transactions")
	s.entries = countRows(t, w.Env, "entries")
	s.audits = countRows(t, w.Env, "audit_events")
	if err := w.Store.DB().QueryRow("SELECT COALESCE(SUM(amount),0) FROM entries").Scan(&s.entrySum); err != nil {
		t.Fatal(err)
	}
	for i, a := range []domain.Actor{w.a, w.b, w.admin} {
		s.balances[i] = w.balance(a).Balance
	}
	s.checksum = dbChecksum(t, w.Env)
	return s
}

// QA-016 / SEC-010 / SEC-011: every refused approval, rejection or
// cancellation of a dual-control request changes no ledger row and writes no
// audit event. The audit rule for refusals is DOM-010 ("no audit event for the
// refused attempt"; refusals belong in operational logs). The one deliberate
// exception, the lazy expiry close, is asserted in
// TestQA016ExpiredAttemptClosesWithOneAuditEvent.
func TestQA016RefusedApprovalsLeaveLedgerAndAuditUnchanged(t *testing.T) {
	var carol domain.Actor
	type tc struct {
		name  string
		setup func(d *dcWorld) (id string)
		do    func(d *dcWorld, id string) error
		want  *domain.Error
	}
	approve := func(by func(d *dcWorld) domain.Actor) func(d *dcWorld, id string) error {
		return func(d *dcWorld, id string) error {
			_, err := d.Svc.ApproveAdjustment(d.Ctx, by(d), d.net.ID, id)
			return err
		}
	}
	reject := func(by func(d *dcWorld) domain.Actor) func(d *dcWorld, id string) error {
		return func(d *dcWorld, id string) error {
			_, err := d.Svc.RejectAdjustment(d.Ctx, by(d), d.net.ID, id)
			return err
		}
	}
	cancel := func(by func(d *dcWorld) domain.Actor) func(d *dcWorld, id string) error {
		return func(d *dcWorld, id string) error {
			_, err := d.Svc.CancelAdjustment(d.Ctx, by(d), d.net.ID, id)
			return err
		}
	}
	proposer := func(d *dcWorld) domain.Actor { return d.admin }
	other := func(d *dcWorld) domain.Actor { return d.admin2 }
	member := func(d *dcWorld) domain.Actor { return d.b }
	open := func(d *dcWorld) string { return d.pending(5000).ID }
	targetIsAdmin2 := func(d *dcWorld) string {
		return tu.Must(d.request(d.admin, d.admin2M, 5000, service.AdjustCredit)).Pending.ID
	}
	decided := func(final string) func(d *dcWorld) string {
		return func(d *dcWorld) string {
			id := d.pending(5000).ID
			switch final {
			case "approved":
				tu.Must(d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, id))
			case "rejected":
				tu.Must(d.Svc.RejectAdjustment(d.Ctx, d.admin2, d.net.ID, id))
			case "cancelled":
				tu.Must(d.Svc.CancelAdjustment(d.Ctx, d.admin, d.net.ID, id))
			}
			return id
		}
	}
	// A third administrator appointed just now has not served the A3-01 wait.
	newAdminTooSoon := func(d *dcWorld) string {
		c, cM := d.Member(d.admin, d.net, "carol@example.org")
		tu.Must(0, d.Svc.AssignRole(d.Ctx, d.admin, d.net.ID, cM.ID, domain.RoleAdmin))
		carol = c
		return d.pending(5000).ID
	}
	// The other network is built in setup, so its audit events precede the snapshot.
	var oa domain.Actor
	var onID string
	openWithOtherNetwork := func(d *dcWorld) string {
		oa = d.Person("other@example.org")
		on, _ := d.Network(oa, "other", nil)
		onID = on.ID
		return d.pending(5000).ID
	}

	cases := []tc{
		{"proposer approves own request", open, approve(proposer), domain.ErrForbidden},
		{"proposer rejects own request", open, reject(proposer), domain.ErrForbidden},
		{"target administrator approves", targetIsAdmin2, approve(other), domain.ErrForbidden},
		{"target administrator rejects", targetIsAdmin2, reject(other), domain.ErrForbidden},
		{"non-administrator approves", open, approve(member), domain.ErrForbidden},
		{"non-administrator rejects", open, reject(member), domain.ErrForbidden},
		{"non-administrator cancels", open, cancel(member), domain.ErrForbidden},
		{"other administrator cancels", open, cancel(other), domain.ErrForbidden},
		{"newly appointed administrator approves", newAdminTooSoon, func(d *dcWorld, id string) error {
			_, err := d.Svc.ApproveAdjustment(d.Ctx, carol, d.net.ID, id)
			return err
		}, domain.ErrForbidden},
		{"approve already approved by another", decided("approved"), approve(proposer), domain.ErrInvalidState},
		{"approve already rejected", decided("rejected"), approve(other), domain.ErrInvalidState},
		{"approve already cancelled", decided("cancelled"), approve(other), domain.ErrInvalidState},
		{"reject already approved", decided("approved"), reject(other), domain.ErrInvalidState},
		{"reject already cancelled", decided("cancelled"), reject(other), domain.ErrInvalidState},
		{"cancel already rejected", decided("rejected"), cancel(proposer), domain.ErrInvalidState},
		{"administrator of another network, its own network id", openWithOtherNetwork, func(d *dcWorld, id string) error {
			_, err := d.Svc.ApproveAdjustment(d.Ctx, oa, onID, id)
			return err
		}, domain.ErrNotFound},
		{"administrator of another network, this network id", openWithOtherNetwork, func(d *dcWorld, id string) error {
			_, err := d.Svc.ApproveAdjustment(d.Ctx, oa, d.net.ID, id)
			return err
		}, domain.ErrNotFound},
		{"unknown request id", open, func(d *dcWorld, id string) error {
			_, err := d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, "01JZZZZZZZZZZZZZZZZZZZZZZZ")
			return err
		}, domain.ErrNotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := newDC(t)
			id := c.setup(d)
			before := qa016State(t, d.world)
			err := c.do(d, id)
			wantCode(t, err, c.want)
			if after := qa016State(t, d.world); after != before {
				t.Errorf("refused attempt changed state:\n before %+v\n after  %+v", before, after)
			}
		})
	}
}

// QA-016 / SEC-011: an attempt on an expired request is refused, the request is
// closed, and exactly one expiry audit event is written; nothing is posted.
// The same holds when the expiry job closes it, and repeat attempts or a second
// job run add nothing.
func TestQA016ExpiredAttemptClosesWithOneAuditEvent(t *testing.T) {
	attempts := []struct {
		name string
		do   func(d *dcWorld, id string) (closedByJob int, err error)
	}{
		{"approve", func(d *dcWorld, id string) (int, error) {
			_, err := d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, id)
			return 0, err
		}},
		{"reject", func(d *dcWorld, id string) (int, error) {
			_, err := d.Svc.RejectAdjustment(d.Ctx, d.admin2, d.net.ID, id)
			return 0, err
		}},
		{"cancel", func(d *dcWorld, id string) (int, error) {
			_, err := d.Svc.CancelAdjustment(d.Ctx, d.admin, d.net.ID, id)
			return 0, err
		}},
		{"expiry job", func(d *dcWorld, id string) (int, error) {
			n, err := d.Svc.ExpirePendingAdjustments(d.Ctx, domain.SystemActor("job-expiry"), 10)
			return n, err
		}},
	}
	for _, a := range attempts {
		t.Run(a.name, func(t *testing.T) {
			d := newDC(t)
			id := d.pending(5000).ID
			d.Clock.Advance(7*24*time.Hour + time.Second)
			before := qa016State(t, d.world)
			n, err := a.do(d, id)
			if a.name == "expiry job" {
				tu.Must(0, err)
				if n != 1 {
					t.Errorf("job closed %d requests, want 1", n)
				}
			} else {
				wantCode(t, err, domain.ErrInvalidState)
			}
			after := qa016State(t, d.world)
			if after.audits != before.audits+1 || d.audits(domain.ActAdjustmentExpired) != 1 {
				t.Errorf("audit events %d -> %d, expiry events %d; want exactly one expiry event",
					before.audits, after.audits, d.audits(domain.ActAdjustmentExpired))
			}
			after.audits, after.checksum = before.audits, before.checksum
			if after != before {
				t.Errorf("expiry changed the ledger:\n before %+v\n after  %+v", before, after)
			}
			if got := tu.Must(d.Svc.GetPendingAdjustment(d.Ctx, d.admin, d.net.ID, id)); got.Status != domain.PendingExpired || got.TxID != "" {
				t.Errorf("request after expiry = %+v", got)
			}
			closed := qa016State(t, d.world)
			_, err = d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, id)
			wantCode(t, err, domain.ErrInvalidState)
			tu.Must(d.Svc.ExpirePendingAdjustments(d.Ctx, domain.SystemActor("job-expiry"), 10))
			if again := qa016State(t, d.world); again != closed {
				t.Errorf("repeat attempts changed state:\n before %+v\n after  %+v", closed, again)
			}
		})
	}
}

// QA-016 / SEC-010: the last administrator cannot be demoted or leave, and the
// refusal changes no ledger row and writes no audit event.
func TestQA016LastAdministratorRefusalLeavesStateUnchanged(t *testing.T) {
	w := newWorld(t, nil)
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1000)
	before := qa016State(t, w)
	if err := w.Svc.RevokeRole(w.Ctx, w.admin, w.net.ID, w.adminM.ID, domain.RoleAdmin); err == nil {
		t.Fatal("last administrator was demoted")
	}
	_, err := w.Svc.DepartMember(w.Ctx, w.admin, w.net.ID, service.DepartInput{})
	wantCode(t, err, domain.ErrBlocked)
	if after := qa016State(t, w); after != before {
		t.Errorf("refusal changed state:\n before %+v\n after  %+v", before, after)
	}
}
