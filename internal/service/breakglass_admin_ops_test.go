package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// A3-04 (DEC-014 d): reset-mfa and unlock for an active administrator need a
// live session of EVERY network they administer, and fail closed; a person who
// administers nothing needs none.
func TestOperatorResetMFAAndUnlockNeedSessionPerAdminNetwork(t *testing.T) {
	w := newWorld(t, nil)
	other, _ := w.Network(w.admin, "other", nil)
	enrol(t, w.Env, w.admin)
	enrol(t, w.Env, w.a)
	op := domain.SystemActor("test-operator")
	resetMFA := func(login string) error {
		return w.Svc.OperatorResetMFA(w.Ctx, op, login, "ticket 16: lost phone")
	}
	unlock := func(login string) error {
		_, err := w.Svc.OperatorUnlockLogin(w.Ctx, op, login)
		return err
	}
	ops := map[string]func(string) error{"reset-mfa": resetMFA, "unlock": unlock}
	for name, do := range ops {
		if err := do("admin@example.org"); domain.CodeOf(err) != domain.CodeForbidden {
			t.Fatalf("%s without any session: %v", name, err)
		}
	}
	w.openBG(time.Hour) // demo only
	for name, do := range ops {
		err := do("admin@example.org")
		if domain.CodeOf(err) != domain.CodeForbidden || !strings.Contains(err.Error(), "other") {
			t.Fatalf("%s with one of two sessions must name the other network: %v", name, err)
		}
	}
	if n := count(t, w.Env, `SELECT COUNT(*) FROM audit_events WHERE action IN (?, ?)`, domain.ActMFAReset, domain.ActLoginUnlocked); n != 0 {
		t.Fatalf("refused operations left %d audit events", n)
	}
	if n := count(t, w.Env, `SELECT COUNT(*) FROM person_mfa`); n != 2 {
		t.Fatalf("a refused reset-mfa changed second factors: %d left", n)
	}
	// A plain member needs no session at all.
	if err := resetMFA("ana@example.org"); err != nil {
		t.Fatalf("reset-mfa of a plain member: %v", err)
	}
	if err := unlock("ana@example.org"); err != nil {
		t.Fatalf("unlock of a plain member: %v", err)
	}
	tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{Network: other.ID, Operator: "Olga",
		SecondOperator: "Sam Second", Reason: "ticket 16", TTL: time.Hour}))
	if err := resetMFA("admin@example.org"); err != nil {
		t.Fatalf("reset-mfa with a session for every administered network: %v", err)
	}
	if err := unlock("admin@example.org"); err != nil {
		t.Fatalf("unlock with a session for every administered network: %v", err)
	}
	// An expired session no longer counts.
	enrol(t, w.Env, w.admin)
	w.Clock.Advance(time.Hour)
	wantCode(t, resetMFA("admin@example.org"), domain.ErrForbidden)
	wantCode(t, unlock("admin@example.org"), domain.ErrForbidden)
}
