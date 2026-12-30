package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
)

func seedDatabaseAdminAndMember(t *testing.T, dir string) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(dir, "circula.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	svc, err := service.New(st, service.Config{})
	if err != nil {
		t.Fatal(err)
	}
	adminP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "founder01", Password: "correct horse battery"})
	if err != nil {
		t.Fatal(err)
	}
	adminActor := domain.Actor{PersonID: adminP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	net, _, err := svc.CreateNetwork(ctx, adminActor, service.CreateNetworkInput{Name: "Test Net", Slug: "test-net", CreatorDisplayName: "Founder"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ActivateNetwork(ctx, adminActor, net.ID); err != nil {
		t.Fatal(err)
	}
	memP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "member01", Password: "correct horse battery"})
	if err != nil {
		t.Fatal(err)
	}
	memActor := domain.Actor{PersonID: memP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	tok, _, err := svc.CreateInvitation(ctx, adminActor, net.ID, service.InviteInput{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RedeemInvitation(ctx, memActor, tok, "Member One"); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAccountStatusCLIMemberAndAdminBreakGlass(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := seedDatabaseAdminAndMember(t, dir)

	// Missing required flags -> exitUsage (2).
	for _, badArgs := range [][]string{
		{"account-status", "-database", db, "-login", "member01", "-reason", "why"},
		{"account-status", "-database", db, "-operator", "Olga", "-reason", "why"},
		{"account-status", "-database", db, "-login", "member01", "-operator", "Olga"},
	} {
		var out, errOut bytes.Buffer
		if code := run(badArgs, &out, &errOut); code != exitUsage {
			t.Errorf("args %v: code = %d, want %d", badArgs, code, exitUsage)
		}
	}

	// Non-admin member succeeds without break-glass, outputs JSON + audit trust notice.
	var out, errOut bytes.Buffer
	code := run([]string{"account-status", "-database", db, "-login", "member01", "-operator", "Olga Op", "-reason", "ticket 501: inspect member", "-json"}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("member account-status code = %d, want 0; err=%s", code, errOut.String())
	}
	var memRep accountStatusCLIReport
	if err := json.Unmarshal(out.Bytes(), &memRep); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if memRep.PersonID == "" || memRep.BreakGlassRequiredForRecovery || memRep.AdminNetworkCount != 0 || memRep.MembershipSummary.Active != 1 {
		t.Errorf("member report = %+v", memRep)
	}
	if !strings.Contains(memRep.AuditTrustNotice, "audit-anchor verify") {
		t.Errorf("missing audit trust notice: %q", memRep.AuditTrustNotice)
	}
	if strings.Contains(out.String(), "$argon2id$") || strings.Contains(out.String(), "correct horse battery") {
		t.Fatalf("account-status leaked credentials: %s", out.String())
	}

	// Text mode also prints summary and audit trust notice.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"account-status", "-database", db, "-login", "member01", "-operator", "Olga Op", "-reason", "ticket 501: text view"}, &out, &errOut); code != exitOK {
		t.Fatalf("text mode code = %d, want 0; err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "audit-anchor verify") || !strings.Contains(out.String(), "mfa_enabled:") {
		t.Errorf("text output missing expected fields:\n%s", out.String())
	}

	// Admin target WITHOUT break-glass -> fails closed (exit 1).
	out.Reset()
	errOut.Reset()
	if code := run([]string{"account-status", "-database", db, "-login", "founder01", "-operator", "Olga Op", "-reason", "ticket 502: admin check"}, &out, &errOut); code != exitFailure {
		t.Fatalf("admin without break-glass code = %d, want %d; out=%s", code, exitFailure, out.String())
	}

	// Open break-glass for test-net, then admin account-status succeeds!
	out.Reset()
	errOut.Reset()
	if code := run([]string{"break-glass", "open", "-database", db, "-network", "test-net", "-operator", "Olga Op", "-second-operator", "Sam App", "-reason", "ticket 502"}, &out, &errOut); code != exitOK {
		t.Fatalf("break-glass open code = %d; err=%s", code, errOut.String())
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{"account-status", "-database", db, "-login", "founder01", "-operator", "Olga Op", "-reason", "ticket 502: admin check", "-json"}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("admin with break-glass code = %d, want 0; err=%s", code, errOut.String())
	}
	var adminRep accountStatusCLIReport
	if err := json.Unmarshal(out.Bytes(), &adminRep); err != nil {
		t.Fatal(err)
	}
	if !adminRep.BreakGlassRequiredForRecovery || adminRep.AdminNetworkCount != 1 || len(adminRep.AdministeredNetworkIDs) != 1 {
		t.Errorf("admin report = %+v", adminRep)
	}

	// Refuses when writer lock is held by another process (since it writes audit rows).
	lock, err := acquireLock(lockPath(db))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()
	out.Reset()
	errOut.Reset()
	if code := run([]string{"account-status", "-database", db, "-login", "member01", "-operator", "Olga Op", "-reason", "ticket 503"}, &out, &errOut); code != exitFailure {
		t.Fatalf("locked DB code = %d, want %d", code, exitFailure)
	}
}
