package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/service"
)

// PER-016/FR-014: an administrator blocked by required MFA must get a
// reachable next action without bypassing the administrative capability gate.
func TestDepartureAdminBlockerMFAEnrolment(t *testing.T) {
	w := newWorld(t)
	svc, err := service.New(w.env.Store, service.Config{
		Clock: w.env.Clock, RequireMFAForAdmins: true,
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		t.Fatal("could not prepare MFA-required departure fixture")
	}
	w.env.Svc = svc
	w.srv.Close()
	w.srv = httptest.NewServer(NewHandlerWith(svc, Options{
		CSRFKey: []byte("0123456789abcdef0123456789abcdef"), Clock: w.env.Clock,
	}))
	t.Cleanup(w.srv.Close)
	br := w.browser(t)
	br.login("admin@example.org")
	members := w.base() + "/admin/members"
	if br.get(members).Status != http.StatusForbidden {
		t.Fatal("MFA administrator gate was not enforced")
	}
	leave := br.get(w.base() + "/leave")
	if leave.Status != http.StatusOK || strings.Contains(leave.Body, "action=\""+w.base()+"/leave\"") {
		t.Fatal("blocked departure preview lost its refusal")
	}
	match := regexp.MustCompile(`<a href="([^"]+)">last active administrator</a>`).FindStringSubmatch(leave.Body)
	if len(match) != 2 {
		t.Fatal("last administrator blocker has no next-action link")
	}
	href := html.UnescapeString(match[1])
	if href != "/account/security/mfa/enrol" {
		t.Fatal("MFA-gated administrator link does not lead to enrollment")
	}
	enrol := br.get(href)
	if enrol.Status != http.StatusOK || enrol.URL != href || !strings.Contains(enrol.Body, `autocomplete="current-password"`) {
		t.Fatal("MFA enrollment destination is not reachable")
	}
	if br.get(members).Status != http.StatusForbidden {
		t.Fatal("following the blocker link changed the MFA gate")
	}
}
