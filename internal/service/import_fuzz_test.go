package service_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type fixedFuzzClock struct{ t time.Time }

func (c *fixedFuzzClock) Now() time.Time { return c.t }

func FuzzImportNetwork(f *testing.F) {
	ctx := context.Background()
	tmplDir, err := os.MkdirTemp("", "circula-import-fuzz-*")
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { _ = os.RemoveAll(tmplDir) })

	clk := &fixedFuzzClock{t: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}
	testArgon := service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8}

	seedEnv := func() ([]byte, []byte) {
		dbPath := filepath.Join(tmplDir, "seed.db")
		st, err := store.Open(ctx, dbPath)
		if err != nil {
			f.Fatal(err)
		}
		defer func() { _ = st.Close() }()
		svc, err := service.New(st, service.Config{Clock: clk, IDs: &tu.IDs{}, Argon: testArgon})
		if err != nil {
			f.Fatal(err)
		}
		sys := domain.SystemActor("seed")
		admin := svcMustPerson(f, ctx, svc, "seed-admin@example.org", "Zq81canary-PassPhrase-1!")
		adminActor := domain.Actor{PersonID: admin.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
		pol := domain.DefaultPolicy()
		pol.DefaultCreditLimit = 1000
		pol.JoinMode = domain.JoinOpen
		net, _ := mustCreateActive(f, ctx, svc, adminActor, "seednet", pol)
		alice := svcMustPerson(f, ctx, svc, "seed-alice@example.org", "Zq81canary-PassPhrase-2!")
		aliceActor := domain.Actor{PersonID: alice.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
		if _, err := svc.JoinNetwork(ctx, aliceActor, net.ID, "Alice"); err != nil {
			f.Fatal(err)
		}
		bob := svcMustPerson(f, ctx, svc, "seed-bob@example.org", "Zq81canary-PassPhrase-3!")
		bobActor := domain.Actor{PersonID: bob.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
		bobM, err := svc.JoinNetwork(ctx, bobActor, net.ID, "Bob")
		if err != nil {
			f.Fatal(err)
		}
		tx, err := svc.ProposeTransaction(ctx, aliceActor, net.ID, service.ProposeInput{
			CounterpartyID: bobM.ID,
			Direction:      service.ProposerPays,
			Amount:         200,
			IdempotencyKey: "k1",
		})
		if err != nil {
			f.Fatal(err)
		}
		if _, err := svc.AcceptTransaction(ctx, bobActor, net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: "k2"}); err != nil {
			f.Fatal(err)
		}

		exportFmt := func(fmt service.ExportFormat) []byte {
			var buf bytes.Buffer
			zs := service.NewZipSink(&buf)
			if _, err := svc.Export(ctx, sys, net.ID, service.ExportFull, fmt, zs); err != nil {
				f.Fatal(err)
			}
			if err := zs.Close(); err != nil {
				f.Fatal(err)
			}
			return buf.Bytes()
		}
		return exportFmt(service.FormatJSON), exportFmt(service.FormatCSV)
	}

	jsonSeed, csvSeed := seedEnv()
	f.Add(jsonSeed)
	f.Add(csvSeed)
	f.Add([]byte{})
	f.Add([]byte("PK\x03\x04corrupt"))

	// Pre-migrate an empty template DB once and reuse an empty DB handle across
	// rejected inputs; only reset the DB file when an import succeeds.
	emptyDBPath := filepath.Join(tmplDir, "empty.db")
	stEmpty, err := store.Open(ctx, emptyDBPath)
	if err != nil {
		f.Fatal(err)
	}
	if err := stEmpty.Close(); err != nil {
		f.Fatal(err)
	}
	emptyTemplate, err := os.ReadFile(emptyDBPath)
	if err != nil {
		f.Fatal(err)
	}

	var curSt *store.SQLite
	var curSvc *service.Service
	var curDir string
	openFresh := func(tb testing.TB) {
		tb.Helper()
		if curSt != nil {
			_ = curSt.Close()
			curSt = nil
			curSvc = nil
		}
		if curDir == "" {
			var mkErr error
			curDir, mkErr = os.MkdirTemp("", "circula-fuzz-work-*")
			if mkErr != nil {
				tb.Fatal(mkErr)
			}
		}
		iterPath := filepath.Join(curDir, "fuzz.db")
		for _, suffix := range []string{"", "-wal", "-shm"} {
			_ = os.Remove(iterPath + suffix)
		}
		if err := os.WriteFile(iterPath, emptyTemplate, 0o600); err != nil {
			tb.Fatal(err)
		}
		st, err := store.Open(ctx, iterPath)
		if err != nil {
			tb.Fatal(err)
		}
		svc, err := service.New(st, service.Config{Clock: clk, IDs: &tu.IDs{}, Argon: testArgon})
		if err != nil {
			_ = st.Close()
			tb.Fatal(err)
		}
		curSt, curSvc = st, svc
	}
	f.Cleanup(func() {
		if curSt != nil {
			_ = curSt.Close()
		}
		if curDir != "" {
			_ = os.RemoveAll(curDir)
		}
	})

	sys := domain.SystemActor("fuzz")
	f.Fuzz(func(t *testing.T, data []byte) {
		if curSvc == nil {
			openFresh(t)
		}
		res, err := curSvc.ImportNetwork(ctx, sys, bytes.NewReader(data), int64(len(data)))
		if err != nil {
			var n int
			if qerr := curSt.DB().QueryRow(`SELECT (SELECT COUNT(*) FROM networks) + (SELECT COUNT(*) FROM persons) + (SELECT COUNT(*) FROM members) + (SELECT COUNT(*) FROM accounts) + (SELECT COUNT(*) FROM transactions) + (SELECT COUNT(*) FROM audit_events)`).Scan(&n); qerr != nil {
				t.Fatalf("empty check query: %v", qerr)
			}
			if n != 0 {
				t.Fatalf("failed import left %d rows behind (err=%v)", n, err)
			}
			return
		}
		rep, err := curSvc.VerifyLedger(ctx, sys, res.NetworkID)
		if err != nil {
			t.Fatalf("VerifyLedger after successful fuzz import: %v", err)
		}
		if !rep.OK {
			t.Fatalf("VerifyLedger findings after fuzz import: %v", rep.Findings)
		}
		openFresh(t)
	})
}

func svcMustPerson(f *testing.F, ctx context.Context, svc *service.Service, login, pw string) *domain.Person {
	f.Helper()
	p, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: login, Password: pw})
	if err != nil {
		f.Fatal(err)
	}
	return p
}

func mustCreateActive(f *testing.F, ctx context.Context, svc *service.Service, actor domain.Actor, slug string, pol domain.Policy) (*domain.Network, *domain.Member) {
	f.Helper()
	net, m, err := svc.CreateNetwork(ctx, actor, service.CreateNetworkInput{Name: slug, Slug: slug, CreatorDisplayName: "SeedAdmin", Policy: &pol})
	if err != nil {
		f.Fatal(err)
	}
	net, err = svc.ActivateNetwork(ctx, actor, net.ID)
	if err != nil {
		f.Fatal(err)
	}
	return net, m
}
