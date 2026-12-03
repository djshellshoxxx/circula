package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// Decision 11: the administrators' listing carries the second operator, read
// from the opened audit event, for open and ended sessions alike.
func TestAdministratorListingShowsSecondOperator(t *testing.T) {
	w := newWorld(t, nil)
	b := w.openBG(time.Hour)
	tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, b.ID, "done"))
	w.openBG(time.Hour)
	got := tu.Must(w.Svc.ListBreakGlass(w.Ctx, w.admin, w.net.ID, service.Page{}))
	if len(got) != 2 {
		t.Fatalf("sessions = %d", len(got))
	}
	for _, s := range got {
		if s.SecondOperator != "Sam Second" {
			t.Errorf("session %s second operator = %q", s.ID, s.SecondOperator)
		}
	}
}
