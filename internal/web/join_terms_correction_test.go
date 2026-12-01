package web

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func joinTermsCheckbox(t *testing.T, p *pg, checked, invalid bool) {
	t.Helper()
	controls := regexp.MustCompile(`<input\b[^>]*name="accept_terms"[^>]*>`).FindAllString(p.Body, -1)
	if len(controls) != 1 {
		t.Fatalf("want one visible consent control, got %d", len(controls))
	}
	control := controls[0]
	if !strings.Contains(control, `type="checkbox"`) || !strings.Contains(control, `id="f-terms_version"`) ||
		strings.Count(p.Body, `id="f-terms_version"`) != 1 {
		t.Errorf("terms summary target must be the unique checkbox: %s", control)
	}
	if strings.Contains(control, " checked") != checked {
		t.Errorf("checkbox checked = %v, want %v: %s", !checked, checked, control)
	}
	if invalid {
		wantAll(t, "terms refusal", p.Body, `href="#f-terms_version"`, `id="e-terms_version"`)
		wantAll(t, "consent error association", control, `aria-invalid="true"`, `aria-describedby="e-terms_version"`)
	} else if strings.Contains(control, "aria-invalid") || strings.Contains(control, "aria-describedby") {
		t.Errorf("valid consent gained an error association: %s", control)
	}
}

// GOV-009, UX-021, UX-022: refusals keep consent correctable and retain it only
// for the same terms version. No rejected join creates membership or acceptance.
func TestJoinTermsCorrectionHTTP(t *testing.T) {
	for _, mode := range []domain.JoinMode{domain.JoinInvite, domain.JoinOpen, domain.JoinApproval} {
		t.Run(string(mode), func(t *testing.T) {
			w := newWorld(t)
			net, _ := w.env.Network(w.admin, "joining", func(p *domain.Policy) { p.JoinMode = mode })
			person := w.env.Person("newcomer@example.org")
			testutil.Must(w.env.Svc.PublishTerms(w.env.Ctx, w.admin, net.ID, "First terms <em> & 100%"))
			path, invitationID := "/n/joining/join", ""
			if mode == domain.JoinInvite {
				token, invitation := testutil.Must2(w.env.Svc.CreateInvitation(w.env.Ctx, w.admin, net.ID, service.InviteInput{}))
				path, invitationID = "/join/"+token, invitation.ID
			}
			state := func() [5]int {
				var out [5]int
				err := w.env.Store.DB().QueryRow(`SELECT
					(SELECT COUNT(*) FROM members WHERE network_id = ? AND person_id = ?),
					(SELECT COUNT(*) FROM terms_acceptances a JOIN members m ON m.id = a.member_id WHERE a.network_id = ? AND m.person_id = ?),
					(SELECT COUNT(*) FROM audit_events WHERE network_id = ?),
					(SELECT COUNT(*) FROM invitations WHERE id = ? AND used_at IS NOT NULL),
					(SELECT COUNT(*) FROM entries WHERE network_id = ?)`,
					net.ID, person.PersonID, net.ID, person.PersonID, net.ID, invitationID, net.ID).Scan(&out[0], &out[1], &out[2], &out[3], &out[4])
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			anon := w.browser(t).get(path)
			if strings.Contains(anon.Body, `name="accept_terms"`) || strings.Contains(anon.Body, "First terms") {
				t.Fatal("anonymous join exposed the signed-in consent form")
			}
			b := w.browser(t)
			b.login("newcomer@example.org")
			form := b.get(path)
			if form.Status != http.StatusOK {
				t.Fatalf("join form status %d", form.Status)
			}
			joinTermsCheckbox(t, form, false, false)
			before := state()
			const name = "Newcomer <em> & 100%"
			refusal := func(from *pg, values url.Values, checked, termsError bool) *pg {
				p := b.post(path, from, values)
				if p.Status != http.StatusUnprocessableEntity {
					t.Fatalf("join refusal status %d: %s", p.Status, snippet(p.Body))
				}
				joinTermsCheckbox(t, p, checked, termsError)
				if got := state(); got != before {
					t.Fatalf("refused join changed membership, acceptance, audit, invitation or ledger: %v -> %v", before, got)
				}
				return p
			}
			missing := refusal(form, url.Values{"display_name": {name}, "terms_version": {"1"}}, false, true)
			wantAll(t, "retained join name", missing.Body, `name="display_name" type="text" value="`+html.EscapeString(name)+`"`)
			invalidName := refusal(missing, url.Values{"display_name": {""}, "terms_version": {"1"}, "accept_terms": {"1"}}, true, false)
			wantAll(t, "name refusal", invalidName.Body, `href="#f-display_name"`, `id="e-display_name"`)
			const revised = "Revised terms <script> & 100%"
			testutil.Must(w.env.Svc.PublishTerms(w.env.Ctx, w.admin, net.ID, revised))
			before = state()
			stale := refusal(invalidName, url.Values{"display_name": {name}, "terms_version": {"1"}, "accept_terms": {"1"}}, false, true)
			wantAll(t, "updated terms require new consent", stale.Body,
				`name="terms_version" value="2"`, html.EscapeString(revised))
			refusal(stale, url.Values{"display_name": {""}, "terms_version": {"1"}, "accept_terms": {"1"}}, false, false)
			values := url.Values{"display_name": {name}, "terms_version": {"2"}, "accept_terms": {"1"}}
			for _, attempt := range []string{"corrected join", "same-person retry"} {
				joined := b.post(path, stale, values)
				if joined.Status != http.StatusOK || strings.TrimSuffix(joined.URL, "/") != "/n/joining" {
					t.Fatalf("%s response %d %s: %s", attempt, joined.Status, joined.URL, snippet(joined.Body))
				}
				got := state()
				wantUsed := 0
				if mode == domain.JoinInvite {
					wantUsed = 1
				}
				if got[0] != 1 || got[1] != 1 || got[3] != wantUsed {
					t.Fatalf("%s membership/consent/invitation counts = %v", attempt, got)
				}
			}
			memberships := testutil.Must(w.env.Svc.MyMemberships(w.env.Ctx, person))
			wantStatus := domain.MemberActive
			if mode == domain.JoinApproval {
				wantStatus = domain.MemberPending
			}
			if len(memberships) != 1 || memberships[0].Status != wantStatus {
				t.Fatalf("joining mode changed membership: %#v", memberships)
			}
			var accepted int
			if err := w.env.Store.DB().QueryRow(`SELECT version FROM terms_acceptances WHERE network_id = ? AND member_id = ?`, net.ID, memberships[0].ID).Scan(&accepted); err != nil || accepted != 2 {
				t.Fatalf("accepted terms version = %d, error %v", accepted, err)
			}
		})
	}
}

func TestJoinTermsConsentRetentionGuards(t *testing.T) {
	for _, tmpl := range []string{"join", "joinnet"} {
		for _, tc := range []struct {
			name, accept, version        string
			checked, termsError, noTerms bool
		}{
			{name: "fresh"},
			{name: "same version", accept: "1", version: "1", checked: true},
			{name: "missing affirmation", version: "1"},
			{name: "invalid affirmation", accept: "true", version: "1"},
			{name: "malformed version", accept: "1", version: "one"},
			{name: "different version", accept: "1", version: "2"},
			{name: "terms error", accept: "1", version: "1", termsError: true},
			{name: "no published terms", accept: "1", version: "1", noTerms: true},
		} {
			t.Run(tmpl+"/"+tc.name, func(t *testing.T) {
				data := newJoinData("token", &domain.Terms{Version: 1, Body: "Current terms"})
				if tc.noTerms {
					data = newJoinData("token", nil)
				}
				p := &page{D: data, V: map[string]string{"accept_terms": tc.accept, "terms_version": tc.version}}
				if tc.termsError {
					p.Errors = []fieldErr{{"terms_version", "Read and accept the current terms."}}
				}
				if tmpl == "joinnet" {
					p.D = &joinNetData{NetworkInfo: &service.NetworkInfo{Slug: "joining", JoinMode: domain.JoinOpen}, joinData: data}
				}
				body := renderAuthPage(t, tmpl, p)
				if tc.noTerms {
					if strings.Contains(body, `name="accept_terms"`) || strings.Contains(body, `name="terms_version"`) {
						t.Error("unpublished terms gained a consent control")
					}
					return
				}
				wantAll(t, "rendered terms version", body, `name="terms_version" value="1"`)
				joinTermsCheckbox(t, &pg{Body: body}, tc.checked, tc.termsError)
			})
		}
	}
}

// The hook runs outside the write transaction, so publication commits normally
// after the old form was read but before redemption validates its consent.
type joinTermsBoundaryStore struct {
	store.Store
	beforeUpdate atomic.Pointer[func()]
}

func (s *joinTermsBoundaryStore) Update(ctx context.Context, fn func(store.Tx) error) error {
	if f := s.beforeUpdate.Swap(nil); f != nil {
		(*f)()
	}
	return s.Store.Update(ctx, fn)
}

func TestJoinInvitationRefreshesTermsAfterRefusal(t *testing.T) {
	var boundary *joinTermsBoundaryStore
	env := testutil.NewEnvWith(t, func(st store.Store) store.Store {
		boundary = &joinTermsBoundaryStore{Store: st}
		return boundary
	})
	admin := env.Person("admin@example.org")
	net, _ := env.Network(admin, "joining", nil)
	person := env.Person("newcomer@example.org")
	testutil.Must(env.Svc.PublishTerms(env.Ctx, admin, net.ID, "Original terms"))
	token, invitation := testutil.Must2(env.Svc.CreateInvitation(env.Ctx, admin, net.ID, service.InviteInput{}))
	s := newServer(env.Svc, Options{Clock: env.Clock})
	values := url.Values{"display_name": {"Newcomer"}, "terms_version": {"1"}, "accept_terms": {"1"}}
	r := httptest.NewRequest(http.MethodPost, "/join/"+token, strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("token", token)
	if err := r.ParseForm(); err != nil {
		t.Fatal(err)
	}
	publish := func() { testutil.Must(env.Svc.PublishTerms(env.Ctx, admin, net.ID, "Revised during submission")) }
	boundary.beforeUpdate.Store(&publish)
	rec := httptest.NewRecorder()
	s.joinInvitePost(rec, r, &rc{s: s, ctx: r.Context(), actor: person})
	if boundary.beforeUpdate.Load() != nil || rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("redemption boundary not exercised: status %d", rec.Code)
	}
	body := rec.Body.String()
	wantAll(t, "current terms after service refusal", body, `name="terms_version" value="2"`, "Revised during submission")
	if strings.Contains(body, "Original terms") {
		t.Error("refusal still displays superseded terms")
	}
	joinTermsCheckbox(t, &pg{Body: body}, false, true)
	var effects int
	err := env.Store.DB().QueryRow(`SELECT
		(SELECT COUNT(*) FROM members WHERE network_id = ? AND person_id = ?) +
		(SELECT COUNT(*) FROM terms_acceptances WHERE network_id = ?) +
		(SELECT COUNT(*) FROM invitations WHERE id = ? AND used_at IS NOT NULL)`,
		net.ID, person.PersonID, net.ID, invitation.ID).Scan(&effects)
	if err != nil || effects != 0 {
		t.Fatalf("refused join effects %d: %v", effects, err)
	}
}
