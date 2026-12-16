package main

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-021: the scheduled expiry job revokes an ended recovery term without an
// operator running `circula admin-recovery expire`: the role assignment is
// revoked and the term end is audited.
func TestGOV021JobRevokesEndedRecoveryTerm(t *testing.T) {
	e := tu.NewEnv(t)
	admin := e.Person("admin@example.org")
	net, adminM := e.Network(admin, "demo", nil)
	a, aM := e.Member(admin, net, "ana@example.org")
	_, _ = e.Member(admin, net, "ben@example.org")
	op := domain.SystemActor("cli-admin-recovery")

	// Orphan the network: its only administrator is suspended (GOV-020).
	if _, err := e.Store.DB().Exec(`UPDATE members SET status='suspended' WHERE id = ?`, adminM.ID); err != nil {
		t.Fatal(err)
	}
	req := tu.Must(e.Svc.RequestAdminRecovery(e.Ctx, a, net.ID, service.AdminRecoveryInput{IdempotencyKey: e.Key()}))
	decide := func(operator string) (*service.AdminRecoveryOutcome, error) {
		return e.Svc.ApproveAdminRecovery(e.Ctx, op, service.AdminRecoveryDecision{Network: net.Slug, RequestID: req.ID,
			Operator: operator, Reason: "ticket 7: identity confirmed against the member record"})
	}
	tu.Must(decide("Olga"))
	tu.Must(decide("Piet"))
	e.Clock.Advance(48 * time.Hour) // objection period
	tu.Must(e.Svc.FinalizeAdminRecovery(e.Ctx, op, service.AdminRecoveryDecision{Network: net.Slug, RequestID: req.ID,
		Operator: "Ravi", Reason: "objection period ended; no objection; identity confirmed"}))

	liveAdmins := func() int {
		t.Helper()
		var n int
		if err := e.Store.DB().QueryRow(`SELECT COUNT(*) FROM role_assignments WHERE network_id = ? AND member_id = ?
			AND role = 'admin' AND revoked_at IS NULL`, net.ID, aM.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if liveAdmins() != 1 {
		t.Fatal("finalised recovery did not appoint the requester")
	}

	// Before the term ends, the job must leave the role alone.
	j := &jobRunner{svc: e.Svc, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	e.Clock.Advance(domain.AdminRecoveryTermLength - time.Minute)
	if err := j.expire(e.Ctx); err != nil {
		t.Fatal(err)
	}
	if liveAdmins() != 1 {
		t.Fatal("the job revoked a running recovery term")
	}

	// After the term ends, one job run revokes the role and audits it.
	e.Clock.Advance(time.Minute)
	if err := j.expire(e.Ctx); err != nil {
		t.Fatal(err)
	}
	if liveAdmins() != 0 {
		t.Fatal("the job left an ended recovery term's role assigned")
	}
	var audited int
	if err := e.Store.DB().QueryRow(`SELECT COUNT(*) FROM audit_events WHERE action = ? AND network_id = ?`,
		domain.ActAdminRecoveryTermEnded, net.ID).Scan(&audited); err != nil {
		t.Fatal(err)
	}
	if audited != 1 {
		t.Fatalf("term end audited %d times, want 1", audited)
	}
}
