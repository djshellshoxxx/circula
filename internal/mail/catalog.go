package mail

import "strings"

// Notice text is a fixed catalogue keyed by notification kind (OPS-029). A
// mail never carries a balance, an amount, a counterparty name, a token, a
// reason or any member-written text: it says that something happened and
// where to read it. The kind is the only input, and an unknown kind falls
// back to a generic line.
var catalogue = map[string][2]string{
	"trade.":   {"A trade needs your attention", "There is an update on one of your trades."},
	"dispute.": {"A dispute has been updated", "There is an update on a dispute you are part of."},
	"report.":  {"A report has been handled", "A report you made has been handled."},
	"account.": {"There is a notice about your account", "There is a notice about your account."},
	"admin.":   {"An administrator changed something on your membership", "An administrator action affects your membership."},
}

var fallback = [2]string{"You have a new notice", "You have a new notice."}

// Render returns the subject and body for a notice kind. baseURL is the
// configured public base URL; the link points at the sign-in page and never
// carries an identifier or token.
func Render(kind, baseURL string) (subject, body string) {
	t := fallback
	for prefix, v := range catalogue {
		if strings.HasPrefix(kind, prefix) {
			t = v
			break
		}
	}
	link := strings.TrimRight(baseURL, "/") + "/"
	body = t[1] + "\n\nSign in to read the full notice:\n" + link + "\n\n" +
		"You receive this message because an address was added to your account. " +
		"It contains no balances or private details.\n"
	return "Circula: " + t[0], body
}
