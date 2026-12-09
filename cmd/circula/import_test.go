package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type fixedCLIClock struct{ t time.Time }

func (c *fixedCLIClock) Now() time.Time { return c.t }

func writeSampleExportZip(t *testing.T, format service.ExportFormat) (zipPath, netID, slug string) {
	t.Helper()
	ctx := context.Background()
	srcDB := filepath.Join(t.TempDir(), "src.db")
	st, err := store.Open(ctx, srcDB)
	if err != nil {
		t.Fatalf("open source db: %v", err)
	}
	defer func() { _ = st.Close() }()

	clk := &fixedCLIClock{t: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)}
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   &tu.IDs{},
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}

	admin, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "cli-admin@example.org", Password: "Zq81canary-CLIPass-1!"})
	if err != nil {
		t.Fatalf("register admin: %v", err)
	}
	adminActor := domain.Actor{PersonID: admin.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 1000
	pol.JoinMode = domain.JoinOpen
	net, _, err := svc.CreateNetwork(ctx, adminActor, service.CreateNetworkInput{
		Name:               "cli-import-net",
		Slug:               "cli-import-net",
		CreatorDisplayName: "Admin",
		Policy:             &pol,
	})
	if err != nil {
		t.Fatalf("create network: %v", err)
	}
	net, err = svc.ActivateNetwork(ctx, adminActor, net.ID)
	if err != nil {
		t.Fatalf("activate network: %v", err)
	}

	alice, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "cli-alice@example.org", Password: "Zq81canary-CLIPass-2!"})
	if err != nil {
		t.Fatalf("register alice: %v", err)
	}
	bob, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "cli-bob@example.org", Password: "Zq81canary-CLIPass-3!"})
	if err != nil {
		t.Fatalf("register bob: %v", err)
	}
	aliceActor := domain.Actor{PersonID: alice.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	bobActor := domain.Actor{PersonID: bob.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	if _, err := svc.JoinNetwork(ctx, aliceActor, net.ID, "Alice"); err != nil {
		t.Fatalf("join alice: %v", err)
	}
	bobM, err := svc.JoinNetwork(ctx, bobActor, net.ID, "Bob")
	if err != nil {
		t.Fatalf("join bob: %v", err)
	}
	tx, err := svc.ProposeTransaction(ctx, aliceActor, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         350,
		IdempotencyKey: "cli-trade-1",
	})
	if err != nil {
		t.Fatalf("propose tx: %v", err)
	}
	if _, err := svc.AcceptTransaction(ctx, bobActor, net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: "cli-accept-1"}); err != nil {
		t.Fatalf("accept tx: %v", err)
	}

	var buf bytes.Buffer
	zs := service.NewZipSink(&buf)
	if _, err := svc.Export(ctx, domain.SystemActor("cli-test"), net.ID, service.ExportFull, format, zs); err != nil {
		t.Fatalf("export: %v", err)
	}
	if err := zs.Close(); err != nil {
		t.Fatalf("close zip sink: %v", err)
	}

	zipPath = filepath.Join(t.TempDir(), "export.zip")
	if err := os.WriteFile(zipPath, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write export zip: %v", err)
	}
	return zipPath, net.ID, net.Slug
}

func TestImportNetworkCLI(t *testing.T) {
	for _, format := range []service.ExportFormat{service.FormatJSON, service.FormatCSV} {
		t.Run("happy_"+string(format), func(t *testing.T) {
			zipPath, netID, slug := writeSampleExportZip(t, format)
			targetDB := filepath.Join(t.TempDir(), "target.db")

			code, out, errOut := runCLI("migrate", "-database", targetDB)
			if code != exitOK {
				t.Fatalf("migrate failed (%d): %s\n%s", code, out, errOut)
			}

			code, out, errOut = runCLI("import-network", "-file", zipPath, "-database", targetDB)
			if code != exitOK {
				t.Fatalf("import-network failed (%d): out=%s\nerr=%s", code, out, errOut)
			}
			for _, want := range []string{netID, slug, "ledger_seq", "manifest_sha256", "locked credentials", "reset"} {
				if !strings.Contains(strings.ToLower(out), strings.ToLower(want)) {
					t.Errorf("stdout missing %q:\n%s", want, out)
				}
			}

			code, vOut, vErr := runCLI("verify-ledger", "-database", targetDB)
			if code != exitOK {
				t.Fatalf("verify-ledger after import failed (%d): %s\n%s", code, vOut, vErr)
			}
		})
	}

	zipPath, _, _ := writeSampleExportZip(t, service.FormatJSON)

	t.Run("non_empty_db_refused", func(t *testing.T) {
		targetDB := filepath.Join(t.TempDir(), "nonempty.db")
		if code, _, errOut := runCLI("migrate", "-database", targetDB); code != exitOK {
			t.Fatalf("migrate: %d %s", code, errOut)
		}
		if code, _, errOut := runCLI("import-network", "-file", zipPath, "-database", targetDB); code != exitOK {
			t.Fatalf("first import: %d %s", code, errOut)
		}
		code, _, errOut := runCLI("import-network", "-file", zipPath, "-database", targetDB)
		if code != exitFailure {
			t.Fatalf("second import exit=%d want %d (stderr=%s)", code, exitFailure, errOut)
		}
	})

	t.Run("stray_args", func(t *testing.T) {
		targetDB := filepath.Join(t.TempDir(), "stray.db")
		code, _, _ := runCLI("import-network", "-file", zipPath, "-database", targetDB, "extra")
		if code != exitUsage {
			t.Fatalf("stray args exit=%d want %d", code, exitUsage)
		}
	})

	t.Run("missing_file_flag", func(t *testing.T) {
		targetDB := filepath.Join(t.TempDir(), "noflag.db")
		code, _, _ := runCLI("import-network", "-database", targetDB)
		if code != exitUsage {
			t.Fatalf("missing -file flag exit=%d want %d", code, exitUsage)
		}
	})

	t.Run("missing_archive_file", func(t *testing.T) {
		targetDB := filepath.Join(t.TempDir(), "missingfile.db")
		if code, _, errOut := runCLI("migrate", "-database", targetDB); code != exitOK {
			t.Fatalf("migrate: %d %s", code, errOut)
		}
		code, _, _ := runCLI("import-network", "-file", filepath.Join(t.TempDir(), "absent.zip"), "-database", targetDB)
		if code != exitFailure {
			t.Fatalf("missing archive file exit=%d want %d", code, exitFailure)
		}
	})

	t.Run("lock_contention", func(t *testing.T) {
		targetDB := filepath.Join(t.TempDir(), "locked.db")
		if code, _, errOut := runCLI("migrate", "-database", targetDB); code != exitOK {
			t.Fatalf("migrate: %d %s", code, errOut)
		}
		lk, err := acquireLock(lockPath(targetDB))
		if err != nil {
			t.Fatalf("acquire test lock: %v", err)
		}
		defer func() { _ = lk.Release() }()

		code, _, errOut := runCLI("import-network", "-file", zipPath, "-database", targetDB)
		if code != exitFailure {
			t.Fatalf("lock contention exit=%d want %d (stderr=%s)", code, exitFailure, errOut)
		}
	})
}
