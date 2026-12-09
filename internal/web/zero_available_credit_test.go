package web

import (
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// PER-013: exactly zero available credit is explained in ordinary visible
// text, while the dashboard retains the numeric amount. Build the accounts
// through the service and exercise the real authenticated dashboard route.
func TestZeroAvailableCreditHTTP(t *testing.T) {
	cases := []struct {
		name                       string
		paid, received, reserved   int64
		lowerLimit                 bool
		wantBalance, wantAvailable int64
		wantAmount                 string
	}{
		{"fresh-level-balance", 0, 0, 0, false, 0, 10000, "100.00"},
		{"positive-balance", 0, 500, 0, false, 500, 10500, "105.00"},
		{"negative-balance-with-credit", 2000, 0, 0, false, -2000, 8000, "80.00"},
		{"one-minor-unit-remaining", 9999, 0, 0, false, -9999, 1, "0.01"},
		{"posted-to-limit", 10000, 0, 0, false, -10000, 0, "0.00"},
		{"all-credit-reserved", 0, 0, 10000, false, 0, 0, "0.00"},
		{"posted-and-reserved-to-limit", 4000, 0, 6000, false, -4000, 0, "0.00"},
		{"reservation-with-credit-remaining", 1000, 0, 1500, false, -1000, 7500, "75.00"},
		{"negative-available-after-limit-reduction", 4000, 0, 0, true, -4000, -3000, "−30.00"},
	}
	cardRE := regexp.MustCompile(`(?s)<section\b[^>]*aria-labelledby="bal-h"[^>]*>(.*?)</section>`)
	availableRE := regexp.MustCompile(`(?s)<dt>Available to spend</dt>\s*<dd>(.*?)</dd>`)
	errorRE := regexp.MustCompile(`(?i)\brole\s*=\s*["']alert["']|\bid\s*=\s*["']error-summary["']`)
	hiddenRE := regexp.MustCompile(`(?i)\bhidden\b|\baria-hidden\s*=\s*["']true["']|\bstyle\s*=\s*["'][^"']*(?:display\s*:\s*none|visibility\s*:\s*hidden)|\b(?:sr-only|visually-hidden)\b`)
	const noCredit = "No credit available right now."

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			if c.paid > 0 {
				w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, c.paid)
			}
			if c.received > 0 {
				w.env.Trade(w.net.ID, w.bob, w.alice, w.bobM, w.aliceM, c.received)
			}
			if c.reserved > 0 {
				testutil.Must(w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
					CounterpartyID: w.bobM.ID, Direction: service.ProposerPays, Amount: c.reserved, IdempotencyKey: w.env.Key(),
				}))
			}
			if c.lowerLimit {
				limit := int64(1000)
				if err := w.env.Svc.SetCreditLimit(w.env.Ctx, w.admin, w.net.ID, service.SetLimitInput{
					MemberID: w.aliceM.ID, Limit: &limit, Reason: "dashboard regression fixture",
				}); err != nil {
					t.Fatal(err)
				}
			}
			before := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID))
			if before.Balance != c.wantBalance || before.ReservedOutgoing != c.reserved || before.Available != c.wantAvailable {
				t.Fatalf("fixture balance=%d reserved=%d available=%d; want %d, %d, %d",
					before.Balance, before.ReservedOutgoing, before.Available, c.wantBalance, c.reserved, c.wantAvailable)
			}

			br := w.browser(t)
			br.login("alice@example.org")
			dashboardPath := w.base() + "/"
			p := br.get(dashboardPath)
			if p.Status != http.StatusOK || p.URL != dashboardPath {
				t.Fatalf("dashboard: status=%d path=%s", p.Status, p.URL)
			}
			card := cardRE.FindStringSubmatch(p.Body)
			if card == nil {
				t.Fatal("dashboard balance card missing")
			}
			available := availableRE.FindStringSubmatch(card[1])
			if available == nil {
				t.Fatal("dashboard available-to-spend value missing")
			}
			wantAmount := c.wantAmount + " credits"
			if !strings.Contains(html.UnescapeString(available[1]), "<strong>"+wantAmount+"</strong>") {
				t.Errorf("available-to-spend numeric amount changed: got %q, want %q", available[1], wantAmount)
			}
			text := availableCreditVisibleText(available[1])
			if c.wantAvailable == 0 {
				if !strings.Contains(text, noCredit) {
					t.Errorf("zero available credit lacks visible wording %q: %q", noCredit, text)
				}
				if hiddenRE.MatchString(available[1]) {
					t.Errorf("zero available credit explanation must be visible: %s", available[1])
				}
			} else if strings.Contains(strings.ToLower(p.Body), strings.ToLower(noCredit)) {
				t.Errorf("nonzero available credit %d must not show the zero-credit explanation", c.wantAvailable)
			}
			if errorRE.MatchString(card[1]) {
				t.Error("available credit must be ordinary balance information, not an error")
			}
			after := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID))
			if after.Balance != before.Balance || after.ReservedOutgoing != before.ReservedOutgoing || after.Available != before.Available {
				t.Fatal("viewing the dashboard changed the account")
			}
		})
	}
}

// Exclude comments and inert/code content before checking rendered text so a
// message hidden in markup or a script cannot satisfy the copy assertion.
func availableCreditVisibleText(markup string) string {
	markup = regexp.MustCompile(`(?s)<!--.*?-->`).ReplaceAllString(markup, " ")
	for _, tag := range []string{"script", "style", "template"} {
		markup = regexp.MustCompile(`(?is)<`+tag+`\b[^>]*>.*?</`+tag+`\s*>`).ReplaceAllString(markup, " ")
	}
	markup = regexp.MustCompile(`(?s)<[^>]*>`).ReplaceAllString(markup, " ")
	return strings.Join(strings.Fields(html.UnescapeString(markup)), " ")
}
