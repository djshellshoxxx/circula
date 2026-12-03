package testutil

import (
	"context"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

// Fixture platform operators for tests that need a live break-glass session.
// Since the DEC-014 two-person rule a session grants nothing until a second
// registered operator confirms it with their own password, so fixtures enrol
// two operators and confirm (addenda/SEC-013 decisions 15 to 21).
//
//nolint:gosec // G101: test-only canary passwords for in-memory fixtures, never a deployment credential.
const (
	BreakGlassOperator               = "Olga"
	BreakGlassSecondOperator         = "Sam Second"
	BreakGlassOperatorPassword       = "Zq81canary-operator-one"
	BreakGlassSecondOperatorPassword = "Zq81canary-operator-two"
)

var fixtureOperatorActor = domain.SystemActor("fixture-operators")

// EnsureBreakGlassOperators enrols the two fixture operators unless the
// registry already holds them: the first alone (bootstrap), the second with
// the first as sponsor.
func EnsureBreakGlassOperators(t testing.TB, ctx context.Context, svc *service.Service) {
	t.Helper()
	ops, err := svc.ListPlatformOperators(ctx, fixtureOperatorActor)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, o := range ops {
		have[o.Name] = true
	}
	if !have[BreakGlassOperator] {
		if _, err := svc.EnrollPlatformOperator(ctx, fixtureOperatorActor, service.EnrollOperatorInput{
			Name: BreakGlassOperator, Password: BreakGlassOperatorPassword}); err != nil {
			t.Fatalf("enrol fixture operator: %v", err)
		}
	}
	if !have[BreakGlassSecondOperator] {
		if _, err := svc.EnrollPlatformOperator(ctx, fixtureOperatorActor, service.EnrollOperatorInput{
			Name: BreakGlassSecondOperator, Password: BreakGlassSecondOperatorPassword,
			Sponsors: []service.OperatorCredential{{Name: BreakGlassOperator, Password: BreakGlassOperatorPassword}}}); err != nil {
			t.Fatalf("enrol fixture second operator: %v", err)
		}
	}
}

// OpenPendingBreakGlass opens a session as the fixture operator, naming the
// fixture second operator, and returns it with its confirmation code.
func OpenPendingBreakGlass(t testing.TB, ctx context.Context, svc *service.Service, network, reason string, ttl time.Duration) (*domain.BreakGlassSession, string) {
	t.Helper()
	EnsureBreakGlassOperators(t, ctx, svc)
	b, code, err := svc.OpenBreakGlass(ctx, fixtureOperatorActor, service.OpenBreakGlassInput{Network: network,
		Operator: BreakGlassOperator, Password: BreakGlassOperatorPassword, SecondOperator: BreakGlassSecondOperator,
		Reason: reason, TTL: ttl})
	if err != nil {
		t.Fatalf("open break-glass: %v", err)
	}
	return b, code
}

// LiveBreakGlass opens a session and has the fixture second operator confirm
// it, so it grants access at once.
func LiveBreakGlass(t testing.TB, ctx context.Context, svc *service.Service, network, reason string, ttl time.Duration) *domain.BreakGlassSession {
	t.Helper()
	b, code := OpenPendingBreakGlass(t, ctx, svc, network, reason, ttl)
	b, err := svc.ConfirmBreakGlass(ctx, fixtureOperatorActor, service.ConfirmBreakGlassInput{SessionID: b.ID,
		Operator: BreakGlassSecondOperator, Password: BreakGlassSecondOperatorPassword, Code: code})
	if err != nil {
		t.Fatalf("confirm break-glass: %v", err)
	}
	return b
}
