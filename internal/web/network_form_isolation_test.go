package web

import (
	"html"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func networkActionForm(t *testing.T, body, action string) string {
	t.Helper()
	forms := regexp.MustCompile(`(?s)<form\b[^>]*action="`+regexp.QuoteMeta(action)+`"[^>]*>.*?</form>`).FindAllString(body, -1)
	if len(forms) != 1 {
		t.Fatalf("want one form for %q, got %d", action, len(forms))
	}
	return forms[0]
}

func networkUniqueIDs(t *testing.T, body string) {
	t.Helper()
	ids := map[string]bool{}
	for _, match := range regexp.MustCompile(`\sid="([^"]+)"`).FindAllStringSubmatch(body, -1) {
		if ids[match[1]] {
			t.Errorf("network page repeats id %q", match[1])
		}
		ids[match[1]] = true
	}
}

func networkSideEffectCounts(t *testing.T, w *world) [3]int {
	t.Helper()
	var counts [3]int
	err := w.env.Store.DB().QueryRow(`SELECT
		(SELECT COUNT(*) FROM audit_events WHERE network_id = ?),
		(SELECT COUNT(*) FROM notifications WHERE network_id = ?),
		(SELECT COUNT(*) FROM entries WHERE network_id = ?)`,
		w.net.ID, w.net.ID, w.net.ID).Scan(&counts[0], &counts[1], &counts[2])
	if err != nil {
		t.Fatal(err)
	}
	return counts
}

// UX-021, UX-022, UX-038: separate network operations must retain values and
// target corrections only in the submitted form, with unique control IDs.
func TestNetworkActionFormIsolationHTTP(t *testing.T) {
	for _, tc := range []struct{ action, key, other string }{
		{"suspend", "suspend", "close"},
		{"resume", "resume", "close"},
		{"close", "close", "suspend"},
		{"close/cancel", "cancel", "suspend"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			w := newWorld(t)
			if tc.action == "resume" {
				testutil.Must(0, w.env.Svc.SuspendNetwork(w.env.Ctx, w.admin, w.net.ID, "Existing suspension"))
			}
			if tc.action == "close/cancel" {
				testutil.Must(w.env.Svc.ScheduleClosure(w.env.Ctx, w.admin, w.net.ID, service.ClosureInput{Reason: "Existing closure"}))
			}
			b := w.browser(t)
			b.login("admin@example.org")
			base := w.base() + "/admin/network"
			form := b.get(base)
			networkUniqueIDs(t, form.Body)
			before := testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID))
			counts := networkSideEffectCounts(t, w)
			reason := "Retain <em> & " + strings.Repeat("x", 501)
			values := url.Values{"reason": {reason}}
			if tc.action == "close" {
				values.Set("confirm", w.net.Slug)
				values.Set("notice_days", "45")
			}
			bad := b.post(base+"/"+tc.action, form, values)
			if bad.Status != http.StatusUnprocessableEntity {
				t.Fatalf("invalid reason status %d: %s", bad.Status, snippet(bad.Body))
			}
			networkUniqueIDs(t, bad.Body)
			key := tc.key + "_reason"
			wantAll(t, "submitted operation error summary", bad.Body, `href="#f-`+key+`"`)
			submitted := networkActionForm(t, bad.Body, base+"/"+tc.action)
			wantAll(t, "submitted reason correction", submitted,
				`for="f-`+key+`"`, `id="f-`+key+`" name="reason"`, `id="e-`+key+`"`,
				`aria-invalid="true"`, `aria-describedby="h-`+key+` e-`+key+`"`,
				`value="`+html.EscapeString(reason)+`"`)
			other := networkActionForm(t, bad.Body, base+"/"+tc.other)
			for _, operation := range []string{submitted, other} {
				wantAll(t, "operation CSRF protection", operation, `name="csrf" value="`+bad.csrf()+`"`)
			}
			if strings.Contains(other, html.EscapeString(reason)) || strings.Contains(other, `aria-invalid="true"`) ||
				strings.Contains(other, `class="error"`) {
				t.Error("another network operation inherited submitted values or field errors")
			}
			if strings.Contains(bad.Body, "Retain <em>") {
				t.Error("retained reason became markup")
			}
			after := testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID))
			if !reflect.DeepEqual(before, after) || networkSideEffectCounts(t, w) != counts {
				t.Fatal("refusal changed the network, audit, notifications or ledger")
			}
			values.Set("reason", "Corrected operation reason")
			done := b.post(base+"/"+tc.action, bad, values)
			if done.Status != http.StatusOK || done.URL != base {
				t.Fatalf("corrected operation response %d %s: %s", done.Status, done.URL, snippet(done.Body))
			}
			after = testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID))
			switch tc.action {
			case "suspend":
				if len(after.Suspensions) != 1 || after.Suspensions[0].Reason != "Corrected operation reason" || after.Closure != nil {
					t.Fatal("suspend retry did not apply only its intended operation")
				}
			case "resume", "close/cancel":
				if len(after.Suspensions) != 0 || after.Closure != nil {
					t.Fatal("retry did not clear only its intended pending operation")
				}
			case "close":
				if after.Closure == nil || after.Closure.Reason != "Corrected operation reason" || len(after.Suspensions) != 0 {
					t.Fatal("closure retry did not apply only its intended operation")
				}
			}
			if afterCounts := networkSideEffectCounts(t, w); afterCounts[0] != counts[0]+1 || afterCounts[2] != counts[2] {
				t.Fatalf("retry audit/ledger counts changed unexpectedly: %v -> %v", counts, afterCounts)
			}
		})
	}
}
