package api_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// TestRustClientLive exercises the public SDK against the production API handler.
// The protocol CI gate opts in so ordinary Go tests require no Rust toolchain.
func TestRustClientLive(t *testing.T) {
	if os.Getenv("CIRCULA_RUST_CLIENT_LIVE") != "1" {
		t.Skip("run via scripts/run-protocol-conformance.sh with Rust installed")
	}
	w := newWorld(t)
	second, member := w.env.Member(w.admin, w.net, "independent")
	testutil.Must(0, w.env.Svc.AssignRole(w.env.Ctx, domain.SystemActor("fixture"), w.net.ID, member.ID, domain.RoleAdmin))
	w.env.Clock.Advance(25 * time.Hour)
	secondToken := w.token(second, domain.ScopeRead, domain.ScopeWrite)
	guestToken := w.token(w.env.Person("guest"), domain.ScopeRead, domain.ScopeWrite)
	// Queue pending requests in a second network without changing acme's policy.
	approver := w.env.Person("approver")
	approvals, _ := w.env.Network(approver, "approvals", func(p *domain.Policy) { p.JoinMode = domain.JoinApproval })
	for _, name := range []string{"applicant1", "applicant2"} {
		testutil.Must(w.env.Svc.JoinNetwork(t.Context(), w.env.Person(name), approvals.ID, name))
	}
	approvalsToken := w.token(approver, domain.ScopeRead, domain.ScopeWrite)
	server := httptest.NewServer(w.h)
	defer server.Close()

	cmd := exec.CommandContext(t.Context(), "cargo", "run", "--locked", "--quiet", "-p", "circula-client", "--example", "live_contract")
	cmd.Dir = "../../sdk/rust"
	// Ephemeral credentials travel via stdin, never arguments or environment.
	cmd.Stdin = strings.NewReader(fmt.Sprintf("%s\n%s\n%s\n%s\n%s\n%s\n%s\n", server.URL, w.aliceT, w.bobT, w.adminT, guestToken, secondToken, approvalsToken))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("live Rust client: %v\n%s", err, output)
	}

	// Independently verify ledger and audit consistency after all client writes.
	for _, token := range []string{w.adminT, approvalsToken} {
		check := w.post(token, "/admin/consistency-checks", nil, w.key())
		wantStatus(t, check, 201)
		if !decode[struct{ OK bool }](t, check).OK {
			t.Fatal("consistency check failed after Rust client workflow")
		}
	}
}
