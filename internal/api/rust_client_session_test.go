package api_test

import (
	"encoding/pem"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/httpx"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// The cookie-only paths use a separate test origin and the same injected
// clock for API token expiry and service validation.
func liveSessionFixture(t *testing.T, w *world, coverage *liveCoverage) []string {
	t.Helper()
	ctx, svc := w.env.Ctx, w.env.Svc
	login := func() string {
		raw, _, err := svc.Login(ctx, "alice", "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	// Two other sign-ins let the SDK exercise single and bulk revocation.
	login()
	login()
	current := login()

	// Reproduce the existing GOV-020 fixture without granting any new role.
	_, err := w.env.Store.DB().ExecContext(ctx, "UPDATE members SET status='suspended' WHERE id=?", w.adminM.ID)
	if err != nil {
		t.Fatal(err)
	}
	request := testutil.Must(svc.RequestAdminRecovery(ctx, w.bob, w.net.ID, service.AdminRecoveryInput{IdempotencyKey: w.key()}))
	for _, operator := range []string{"fixture-one", "fixture-two"} {
		testutil.Must(svc.ApproveAdminRecovery(ctx, domain.SystemActor("cli-admin-recovery"), service.AdminRecoveryDecision{
			Network: w.net.Slug, RequestID: request.ID, Operator: operator, Reason: "Synthetic membership check",
		}))
	}
	h := api.NewHandlerWithOptions(svc, api.Options{CSRFKey: testCSRFKey, Now: w.env.Clock.Now})
	server := httptest.NewTLSServer(coverage.observe(h))
	t.Cleanup(server.Close)
	cert := filepath.Join(t.TempDir(), "loopback.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	return []string{server.URL, cert, httpx.SessionCookieSecure + "=" + current, csrfFor(current), request.ID}
}
