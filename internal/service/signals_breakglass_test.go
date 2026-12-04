package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-026 with A3-F02 / DEC-014: an administrator only through a break-glass
// grant may read the signal queue but not close a signal. Resolving one is a
// lasting decision that takes it out of the open queue (as a dispute decision
// does, requireLastingDecider), so a temporary operator-granted role must not
// be able to bury the evidence.
func TestSEC026BreakGlassAdminCannotResolveSignal(t *testing.T) {
	sw := newSignalWorld(t)
	carol, _ := sw.Member(sw.admin, sw.net, "carol@example.org")
	sw.openBG(time.Hour)
	tu.Must(sw.Svc.GrantBreakGlassAdmin(sw.Ctx, sys, service.GrantBreakGlassInput{
		Network: sw.net.ID, Login: "carol@example.org", Reason: "Temporary recovery access"}))

	if got := tu.Must(sw.Svc.ListActivitySignals(sw.Ctx, carol, sw.net.ID, service.ActivitySignalQuery{})); len(got) != 1 {
		t.Fatalf("break-glass administrator may read the queue, sees %+v", got)
	}
	_, err := sw.resolve(carol, sw.sigID, domain.SignalNoAction, "nothing to see", sw.Key())
	if domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("break-glass administrator resolving a signal: %v, want forbidden", err)
	}
	if n := count(t, sw.Env, `SELECT COUNT(*) FROM activity_signals WHERE resolved_at IS NOT NULL`); n != 0 {
		t.Fatalf("refused resolution left %d resolved signals", n)
	}
	// A lasting administrator still can.
	tu.Must(sw.resolve(sw.admin, sw.sigID, domain.SignalNoAction, "checked", sw.Key()))
}
