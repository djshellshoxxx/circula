package web

import (
	"html"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-025, FR-068, UX-021: malformed nonempty notice input must never select
// the default closure date. Refusals preserve all state and allow correction.
func TestNetworkClosureMalformedNoticeHTTP(t *testing.T) {
	for _, notice := range []string{"90days", "45.5", "999999999999999999999999999999", "<em>"} {
		t.Run(notice, func(t *testing.T) {
			w := newWorld(t)
			b := w.browser(t)
			b.login("admin@example.org")
			base := w.base() + "/admin/network"
			form := b.get(base)
			before := testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID))
			counts := networkSideEffectCounts(t, w)
			values := url.Values{"reason": {"Planned closure"}, "confirm": {w.net.Slug}, "notice_days": {notice}}
			bad := b.post(base+"/close", form, values)
			if bad.Status != http.StatusUnprocessableEntity {
				t.Fatalf("malformed notice %q returned %d; it must not schedule closure: %s", notice, bad.Status, snippet(bad.Body))
			}
			wantAll(t, "notice correction", bad.Body, "Days of notice: enter a whole number.",
				"Not saved. Fix the problems below. Nothing changed.",
				`href="#f-notice_days"`, `id="e-notice_days"`, `id="f-notice_days" name="notice_days"`,
				`value="`+html.EscapeString(notice)+`"`, `aria-describedby="h-notice_days e-notice_days"`,
				`name="confirm" type="text" value="`+w.net.Slug+`"`)
			if strings.Contains(bad.Body, "Not closed. Type the network address name exactly to confirm.") {
				t.Fatal("malformed notice incorrectly reports a confirmation error")
			}
			after := testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID))
			if !reflect.DeepEqual(before, after) || networkSideEffectCounts(t, w) != counts {
				t.Fatal("malformed notice changed the network, audit, notifications or ledger")
			}
			values.Set("notice_days", "45")
			done := b.post(base+"/close", bad, values)
			if done.Status != http.StatusOK {
				t.Fatalf("corrected notice returned %d: %s", done.Status, snippet(done.Body))
			}
			after = testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID))
			if after.Closure == nil || after.Closure.ClosingAt.Sub(after.Closure.ScheduledAt) != 45*24*time.Hour {
				t.Fatal("corrected notice did not schedule the requested 45-day closure")
			}
		})
	}
}

// The existing service contract still owns bounds; empty and explicit zero
// retain their documented default, and valid surrounding whitespace is accepted.
func TestNetworkClosureNoticeDefaultsAndBoundsHTTP(t *testing.T) {
	for _, tc := range []struct {
		input string
		days  int
	}{
		{"", domain.MinClosureNoticeDays}, {"0", domain.MinClosureNoticeDays},
		{"  ", domain.MinClosureNoticeDays}, {" 45 ", 45},
		{"-1", 0}, {"29", 0}, {"366", 0},
	} {
		t.Run(tc.input, func(t *testing.T) {
			w := newWorld(t)
			b := w.browser(t)
			b.login("admin@example.org")
			base := w.base() + "/admin/network"
			result := b.post(base+"/close", b.get(base), url.Values{
				"reason": {"Planned closure"}, "confirm": {w.net.Slug}, "notice_days": {tc.input},
			})
			network := testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID))
			if tc.days == 0 {
				if result.Status != http.StatusUnprocessableEntity || network.Closure != nil {
					t.Fatalf("out-of-range notice %q was accepted: status %d", tc.input, result.Status)
				}
				return
			}
			if result.Status != http.StatusOK || network.Closure == nil ||
				network.Closure.ClosingAt.Sub(network.Closure.ScheduledAt) != time.Duration(tc.days)*24*time.Hour {
				t.Fatalf("valid/default notice %q no longer selects %d days: status %d", tc.input, tc.days, result.Status)
			}
		})
	}
}
