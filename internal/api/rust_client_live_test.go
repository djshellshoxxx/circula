package api_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestRustClientLive exercises the public SDK against the production API handler.
// The protocol CI gate opts in so ordinary Go tests require no Rust toolchain.
func TestRustClientLive(t *testing.T) {
	if os.Getenv("CIRCULA_RUST_CLIENT_LIVE") != "1" {
		t.Skip("run via scripts/run-protocol-conformance.sh with Rust installed")
	}
	w := newWorld(t)
	server := httptest.NewServer(w.h)
	defer server.Close()

	cmd := exec.CommandContext(t.Context(), "cargo", "run", "--locked", "--quiet", "-p", "circula-client", "--example", "live_contract")
	cmd.Dir = "../../sdk/rust"
	// Ephemeral credentials travel via stdin, never arguments or environment.
	cmd.Stdin = strings.NewReader(fmt.Sprintf("%s\n%s\n%s\n", server.URL, w.aliceT, w.bobT))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("live Rust client: %v\n%s", err, output)
	}

	// Independently verify ledger and audit consistency after all client writes.
	check := w.post(w.adminT, "/admin/consistency-checks", nil, w.key())
	wantStatus(t, check, 201)
	if !decode[struct{ OK bool }](t, check).OK {
		t.Fatal("consistency check failed after Rust client workflow")
	}
}
