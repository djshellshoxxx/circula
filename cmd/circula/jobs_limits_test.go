package main

import (
	"github.com/djshellshoxxx/circula/internal/domain"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// UX-012: the hourly job sends the limit warning once and does not repeat it.
func TestPurgeAndWarnSendsLimitWarning(t *testing.T) {
	e := tu.NewEnv(t)
	admin := e.Person("admin@example.org")
	net, _ := e.Network(admin, "jobs", nil) // default limit 100.00
	a, aM := e.Member(admin, net, "ana@example.org")
	b, bM := e.Member(admin, net, "ben@example.org")
	e.Trade(net.ID, a, b, aM, bM, 8000) // ana uses 80.00 of 100.00

	j := &jobRunner{svc: e.Svc, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for i := 0; i < 2; i++ { // second run: same ISO week, no second warning
		if err := j.purgeAndWarn(e.Ctx); err != nil {
			t.Fatal(err)
		}
	}
	inbox := tu.Must(e.Svc.ListNotifications(e.Ctx, a, net.ID, service.NotificationQuery{}))
	warnings := 0
	for _, n := range inbox {
		if n.Kind == service.NotifLimitWarning {
			warnings++
		}
	}
	if warnings != 1 {
		t.Fatalf("limit warnings = %d, want 1", warnings)
	}
	if got := tu.Must(e.Svc.ListNotifications(e.Ctx, b, net.ID, service.NotificationQuery{})); len(got) != 1 || got[0].Kind != service.NotifTradeProposed {
		t.Errorf("creditor inbox = %+v", got)
	}
}

// SEC-026: the existing periodic purge job deletes activity signals resolved
// more than 90 days ago and leaves younger and unresolved ones.
func TestPurgeJobDeletesResolvedSignalsAfterRetention(t *testing.T) {
	e := tu.NewEnv(t)
	admin := e.Person("admin@example.org")
	net, _ := e.Network(admin, "jobs", func(p *domain.Policy) {
		p.ActivitySignalsEnabled = true
		p.VelocitySignalProposals = 1
	})
	a, _ := e.Member(admin, net, "ana@example.org")
	_, bM := e.Member(admin, net, "ben@example.org")
	burst := func() {
		for i := 0; i < 3; i++ {
			tu.Must(e.Svc.ProposeTransaction(e.Ctx, a, net.ID, service.ProposeInput{CounterpartyID: bM.ID,
				Direction: service.ProposerPays, Amount: 1, IdempotencyKey: e.Key()}))
		}
	}
	burst()
	e.Clock.Advance(24 * time.Hour)
	burst()
	signals := tu.Must(e.Svc.ListActivitySignals(e.Ctx, admin, net.ID, service.ActivitySignalQuery{}))
	if len(signals) != 2 {
		t.Fatalf("fixture signals %d", len(signals))
	}
	tu.Must(e.Svc.ResolveActivitySignal(e.Ctx, admin, net.ID, service.ResolveSignalInput{SignalID: signals[1].ID,
		Outcome: domain.SignalNoAction, Reason: "checked", IdempotencyKey: e.Key()}))
	j := &jobRunner{svc: e.Svc, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	e.Clock.Advance(89 * 24 * time.Hour)
	if err := j.purgeAndWarn(e.Ctx); err != nil {
		t.Fatal(err)
	}
	if got := tu.Must(e.Svc.ListActivitySignals(e.Ctx, admin, net.ID, service.ActivitySignalQuery{})); len(got) != 2 {
		t.Fatalf("inside the retention period %d signals remain, want 2", len(got))
	}
	e.Clock.Advance(2 * 24 * time.Hour)
	if err := j.purgeAndWarn(e.Ctx); err != nil {
		t.Fatal(err)
	}
	got := tu.Must(e.Svc.ListActivitySignals(e.Ctx, admin, net.ID, service.ActivitySignalQuery{}))
	if len(got) != 1 || !got[0].Open() {
		t.Fatalf("after retention the resolved signal must be gone and the open one kept: %+v", got)
	}
}
