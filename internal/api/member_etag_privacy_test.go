package api_test

import (
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// An ordinary member must not learn that another member's hidden state (default
// flag, roles) changed: GET /members/{id} returns the revision validator only to
// administrators and to the member themself.
func TestMemberETagDoesNotLeakHiddenStateToPeers(t *testing.T) {
	w := newWorld(t)
	path := "/members/" + w.bobM.ID
	etag := func(token string) string {
		t.Helper()
		r := w.get(token, path)
		wantStatus(t, r, 200)
		return r.Header().Get("ETag")
	}
	peerBefore, adminBefore, selfBefore := etag(w.aliceT), etag(w.adminT), etag(w.bobT)

	testutil.Must(0, w.env.Svc.SetDefaultFlag(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID, true, "audit regression"))
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID, domain.RoleReviewer))

	if got := etag(w.aliceT); got != peerBefore {
		t.Fatalf("peer ETag changed with hidden state: %s -> %s", peerBefore, got)
	}
	current := testutil.Must(w.env.Svc.GetMember(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID))
	full := `"` + service.MemberRevision(current) + `"`
	if peerBefore == full || etag(w.aliceT) == full {
		t.Fatal("peer received the full membership revision validator")
	}
	if got := etag(w.adminT); got != full || got == adminBefore {
		t.Fatalf("admin ETag must track the full revision: got %s want %s (before %s)", got, full, adminBefore)
	}
	if got := etag(w.bobT); got != full || got == selfBefore {
		t.Fatalf("self ETag must track the full revision: got %s want %s (before %s)", got, full, selfBefore)
	}
}
