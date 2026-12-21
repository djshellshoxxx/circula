package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// E11, E16, E19: the health aggregate puts every active member in exactly one
// capacity band by exact integer shares (50% and 90% belong to the higher
// band), uses the effective limit including overrides, offsets credit against
// debt to zero, counts trades by window, and refuses non-administrators.
func TestAdminNetworkHealthAggregates(t *testing.T) {
	e := tu.NewEnv(t)
	admin := e.Person("admin")
	net, _ := e.Network(admin, "health", nil) // default limit 100.00
	a, aM := e.Member(admin, net, "alice")
	b, bM := e.Member(admin, net, "bob")
	c, cM := e.Member(admin, net, "carol")
	d, dM := e.Member(admin, net, "dave")
	eve, eveM := e.Member(admin, net, "eve")
	_, frankM := e.Member(admin, net, "frank")

	e.Trade(net.ID, d, eve, dM, eveM, 10000) // 100%: at the limit; 40 days before the end
	e.Clock.Advance(12 * 24 * time.Hour)
	e.Trade(net.ID, b, eve, bM, eveM, 5000) // exactly 50%; 28 days before the end
	e.Clock.Advance(21 * 24 * time.Hour)
	e.Trade(net.ID, a, eve, aM, eveM, 1000) // 10%; exactly 7 days before the end
	e.Clock.Advance(7 * 24 * time.Hour)
	e.Trade(net.ID, c, eve, cM, eveM, 9000) // exactly 90%
	zero, raised := int64(0), int64(18000)
	tu.Must(0, e.Svc.SetCreditLimit(e.Ctx, admin, net.ID, service.SetLimitInput{MemberID: frankM.ID, Limit: &zero, Reason: "no credit"}))

	h := tu.Must(e.Svc.AdminNetworkHealth(e.Ctx, admin, net.ID))
	if h.PositiveTotal != 25000 || h.NegativeTotal != -25000 || !h.Balanced {
		t.Fatalf("totals = %d / %d balanced=%v", h.PositiveTotal, h.NegativeTotal, h.Balanced)
	}
	if want := (service.CapacityBands{Low: 3, Mid: 1, High: 2, NoLimit: 1}); h.Bands != want || h.NearLimit != 2 || h.AtLimit != 1 {
		t.Fatalf("bands = %+v near=%d at=%d", h.Bands, h.NearLimit, h.AtLimit)
	}
	if want := (service.CirculationWindow{Trades: 2, Amount: 10000, Members: 3}); h.Week != want {
		t.Fatalf("week = %+v, want %+v", h.Week, want)
	}
	if want := (service.CirculationWindow{Trades: 3, Amount: 15000, Members: 4}); h.Month != want {
		t.Fatalf("month = %+v, want %+v", h.Month, want)
	}

	// A raised override moves carol from 90% to 50% of her own limit.
	tu.Must(0, e.Svc.SetCreditLimit(e.Ctx, admin, net.ID, service.SetLimitInput{MemberID: cM.ID, Limit: &raised, Reason: "more room"}))
	h = tu.Must(e.Svc.AdminNetworkHealth(e.Ctx, admin, net.ID))
	if want := (service.CapacityBands{Low: 3, Mid: 2, High: 1, NoLimit: 1}); h.Bands != want || h.NearLimit != 1 {
		t.Fatalf("bands after override = %+v near=%d", h.Bands, h.NearLimit)
	}

	for _, who := range []domain.Actor{a, b} {
		if _, err := e.Svc.AdminNetworkHealth(e.Ctx, who, net.ID); !errors.Is(err, domain.ErrForbidden) {
			t.Errorf("member read = %v, want forbidden", err)
		}
	}
}

// The share test is exact at the edges and cannot overflow near the money limit.
func TestHealthUsedAtLeastExactEdges(t *testing.T) {
	for _, tc := range []struct {
		used, limit, pct int64
		want             bool
	}{
		{9000, 10000, 90, true}, {8999, 10000, 90, false},
		{5000, 10000, 50, true}, {4999, 10000, 50, false},
		{10000, 10000, 100, true}, {9999, 10000, 100, false},
		{1, 3, 50, false}, {2, 3, 50, true}, // 1/3 is under half, 2/3 is over
		{domain.MaxBalance, domain.MaxBalance, 100, true}, {domain.MaxBalance - 1, domain.MaxBalance, 100, false},
		{domain.MaxBalance, domain.MaxBalance, 90, true},
	} {
		if got := service.UsedAtLeast(tc.used, tc.limit, tc.pct); got != tc.want {
			t.Errorf("usedAtLeast(%d,%d,%d) = %v, want %v", tc.used, tc.limit, tc.pct, got, tc.want)
		}
	}
}
