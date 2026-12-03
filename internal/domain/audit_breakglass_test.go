package domain_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// SEC-013 decisions 17, 19 and 20: a session is live only once confirmed and
// before its expiry; an unconfirmed session past its confirmation deadline
// reads "unconfirmed" before the lazy close has recorded it, and a session from
// before the two-person rule (no deadline) can never be live.
func TestBreakGlassStatusTwoPerson(t *testing.T) {
	opened := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	confirmBy := opened.Add(domain.BreakGlassConfirmWindow)
	expires := opened.Add(domain.BreakGlassMaxTTL)
	confirmed := opened.Add(5 * time.Minute)
	closed := opened.Add(time.Hour)
	at := func(d time.Duration) time.Time { return opened.Add(d) }
	cases := []struct {
		name   string
		s      domain.BreakGlassSession
		t      time.Time
		status string
		live   bool
	}{
		{"pending inside the window", domain.BreakGlassSession{ConfirmBy: &confirmBy}, at(time.Minute), "pending", false},
		{"pending at the deadline", domain.BreakGlassSession{ConfirmBy: &confirmBy}, confirmBy, "unconfirmed", false},
		{"legacy session without a request", domain.BreakGlassSession{}, at(time.Minute), "unconfirmed", false},
		{"confirmed", domain.BreakGlassSession{ConfirmBy: &confirmBy, ConfirmedAt: &confirmed}, at(time.Hour), "open", true},
		{"confirmed at the expiry", domain.BreakGlassSession{ConfirmBy: &confirmBy, ConfirmedAt: &confirmed}, expires, "expired", false},
		{"closed unconfirmed", domain.BreakGlassSession{ConfirmBy: &confirmBy, ClosedAt: &confirmBy,
			ClosedReason: domain.BreakGlassClosedUnconfirmed}, at(time.Hour), "unconfirmed", false},
		{"closed after confirmation", domain.BreakGlassSession{ConfirmBy: &confirmBy, ConfirmedAt: &confirmed,
			ClosedAt: &closed, ClosedReason: "done"}, at(2 * time.Hour), "closed", false},
	}
	for _, c := range cases {
		c.s.OpenedAt, c.s.ExpiresAt = opened, expires
		if got := c.s.Status(c.t); got != c.status {
			t.Errorf("%s: Status = %q, want %q", c.name, got, c.status)
		}
		if got := c.s.LiveAt(c.t); got != c.live {
			t.Errorf("%s: LiveAt = %v, want %v", c.name, got, c.live)
		}
	}
}
