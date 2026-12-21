package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/testutil"
)

// PER-021: every named empty state on a fresh network or member explains what is
// missing / what will appear and offers a clear next-action link or guidance
// that works without scripting.
func TestPER021NamedEmptyStatesHaveNextAction(t *testing.T) {
	env := testutil.NewEnv(t)
	founder := env.Person("founder@example.org")
	soloNet, _ := env.Network(founder, "fresh", nil)
	noNet := env.Person("newcomer@example.org")
	srv := NewHandlerWith(env.Svc, Options{
		CSRFKey: []byte("0123456789abcdef0123456789abcdef"),
		Clock:   env.Clock,
	})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	w := &world{env: env, net: soloNet, admin: founder, srv: ts}

	t.Run("no networks picker", func(t *testing.T) {
		b := w.browser(t)
		b.login("newcomer@example.org")
		pg := b.get("/")
		if pg.Status != http.StatusOK {
			t.Fatalf("GET / status = %d", pg.Status)
		}
		b.mustContain(pg,
			"You are not a member of any network yet. Open an invitation link from a network administrator to join one, or start your own.",
			`href="/setup"`,
			"Create a network",
		)
		_ = noNet
	})

	b := w.browser(t)
	b.login("founder@example.org")
	base := "/n/" + soloNet.Slug

	cases := []struct {
		name  string
		path  string
		wants []string
	}{
		{
			name: "home dashboard",
			path: base,
			wants: []string{
				"Nothing is waiting for you. Proposals sent to you will appear here.",
				"You have no pending trades waiting for others.",
				"No completed activity yet. Completed trades will appear here.",
				`href="` + base + `/trades/new"`,
				"Propose a trade",
				`href="` + base + `/history"`,
			},
		},
		{
			name: "listings",
			path: base + "/listings",
			wants: []string{
				"No listings to show. Offers and requests that members publish appear here.",
				`href="` + base + `/listings/new"`,
				"Publish the first one.",
			},
		},
		{
			name: "trades",
			path: base + "/trades",
			wants: []string{
				"Nothing is waiting for you.",
				"No trades are waiting for someone else.",
				"No past trades yet. Completed and closed trades appear here.",
				`href="` + base + `/trades/new"`,
				"Propose a trade",
			},
		},
		{
			name: "history",
			path: base + "/history",
			wants: []string{
				"No pending trades.",
				"Nothing here yet. Once you trade, each entry shows who paid whom, the signed amount, its status and ledger reference.",
				`href="` + base + `/trades/new"`,
				"Propose a trade",
			},
		},
		{
			name: "disputes",
			path: base + "/disputes",
			wants: []string{
				"You have no disputes. To contest a completed trade, open it from your",
				`href="` + base + `/trades"`,
				"Raise a dispute",
			},
		},
		{
			name: "notifications inbox",
			path: base + "/inbox",
			wants: []string{
				"Nothing is waiting for you. Trade proposals sent to you and disputes you can answer will appear here.",
				"No notifications to show. Updates about trades, disputes and network notices will appear here.",
				`href="` + base + `/trades/new"`,
				"Propose a trade",
			},
		},
		{
			name: "notifications inbox unread filter",
			path: base + "/inbox?show=unread",
			wants: []string{
				"No notifications to show. Updates about trades, disputes and network notices will appear here.",
				`href="` + base + `/inbox"`,
				"Show all",
			},
		},
		{
			name: "directory empty search",
			path: base + "/directory?q=" + url.QueryEscape("nobody"),
			wants: []string{
				"No members match. Try a shorter search, or clear it to see everyone.",
				`href="` + base + `/directory"`,
				"Show everyone",
			},
		},
		{
			name: "admin members filtered empty",
			path: base + "/admin/members?status=suspended",
			wants: []string{
				"No members match this filter.",
				`href="` + base + `/admin/members"`,
				"Show all members",
			},
		},
		{
			name: "propose trade with no counterparty",
			path: base + "/trades/new",
			wants: []string{
				"There is no other active member to trade with yet. When someone joins this network, you can choose them here.",
				`href="` + base + `/directory"`,
				"See the member directory",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pg := b.get(tc.path)
			if pg.Status != http.StatusOK {
				t.Fatalf("GET %s status = %d", tc.path, pg.Status)
			}
			b.mustContain(pg, tc.wants...)
			if !strings.Contains(pg.Body, "<a ") {
				t.Errorf("GET %s rendered no actionable link", tc.path)
			}
		})
	}
}
