package netimport_test

import (
	"archive/zip"
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/netimport"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

func seedValidExportZip(tb testing.TB) []byte {
	tb.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(tb.TempDir(), "seed.db"))
	if err != nil {
		tb.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	clk := fixedClock{t: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)}
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   &tu.IDs{},
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		tb.Fatal(err)
	}
	p := tu.Must(svc.RegisterPerson(ctx, service.RegisterInput{Login: "fuzz-founder@example.org", Password: "correct horse battery"}))
	admin := domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 5000
	net, _, err := svc.CreateNetwork(ctx, admin, service.CreateNetworkInput{
		Name: "Fuzz Net", Slug: "fuzz-net", Policy: &pol, CreatorDisplayName: "Founder",
	})
	if err != nil {
		tb.Fatal(err)
	}
	tu.Must(svc.ActivateNetwork(ctx, admin, net.ID))
	p2 := tu.Must(svc.RegisterPerson(ctx, service.RegisterInput{Login: "fuzz-alice@example.org", Password: "correct horse battery"}))
	alice := domain.Actor{PersonID: p2.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	tok, _ := tu.Must2(svc.CreateInvitation(ctx, admin, net.ID, service.InviteInput{}))
	aliceM := tu.Must(svc.RedeemInvitation(ctx, alice, tok, "Alice"))
	prop := tu.Must(svc.ProposeTransaction(ctx, admin, net.ID, service.ProposeInput{
		CounterpartyID: aliceM.ID, Direction: service.ProposerPays, Amount: 250, IdempotencyKey: "fuzz-prop-1",
	}))
	tu.Must(svc.AcceptTransaction(ctx, alice, net.ID, service.TxRef{TxID: prop.ID, IdempotencyKey: "fuzz-acc-1"}))

	var zb bytes.Buffer
	zs := service.NewZipSink(&zb)
	tu.Must(svc.Export(ctx, domain.SystemActor("fuzz-seed"), net.ID, service.ExportFull, service.FormatJSON, zs))
	if err := zs.Close(); err != nil {
		tb.Fatal(err)
	}
	return zb.Bytes()
}

func zipOne(name string, content []byte) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if w, err := zw.Create(name); err == nil {
		_, _ = w.Write(content)
	}
	_ = zw.Close()
	return buf.Bytes()
}

// FuzzVerifyArchive asserts that VerifyZipBytes never panics on arbitrary
// untrusted ZIP/JSON inputs and always preserves core invariants whenever an
// archive is accepted.
func FuzzVerifyArchive(f *testing.F) {
	f.Add(seedValidExportZip(f))
	f.Add([]byte{})
	f.Add([]byte("not a zip"))
	f.Add(zipOne("manifest.json", []byte(`null`)))
	f.Add(zipOne("manifest.json", []byte(`{}`)))
	f.Add(zipOne("manifest.json", []byte(`{"schema_version":1,"network_id":"n","scope":"full","format":"json","decimals":2,"ledger_seq":0,"generated_at":"2026-03-01T12:00:00Z","files":[{"name":"full.json","rows":0,"bytes":2,"sha256":"44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"}],"reconciliation":{"entries":0,"entry_sum":0,"balance_total":0,"accounts":{"nonzero":0,"sha256":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}}}`)))
	f.Add(zipOne("../escape.json", []byte(`{}`)))

	opts := netimport.VerifyOptions{MaxBytes: 1 << 20, MaxFiles: 32}
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := netimport.VerifyZipBytes(data, opts)
		if err != nil {
			if v != nil {
				t.Fatalf("VerifyZipBytes returned both non-nil VerifiedArchive and err=%v", err)
			}
			return
		}
		if v == nil {
			t.Fatal("VerifyZipBytes returned nil VerifiedArchive with nil error")
		}
		if v.Manifest.SchemaVersion != netimport.ExportSchemaVersion {
			t.Fatalf("accepted schema_version %d", v.Manifest.SchemaVersion)
		}
		if v.Manifest.Scope != "full" || v.Manifest.Format != "json" {
			t.Fatalf("accepted scope=%q format=%q", v.Manifest.Scope, v.Manifest.Format)
		}
		if v.Manifest.Reconciliation == nil || v.Manifest.Reconciliation.EntrySum != 0 || v.Manifest.Reconciliation.BalanceTotal != 0 {
			t.Fatalf("accepted non-zero reconciliation: %+v", v.Manifest.Reconciliation)
		}
	})
}
