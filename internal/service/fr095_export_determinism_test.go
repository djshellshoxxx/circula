package service_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

func fr095OpenClone(t *testing.T, srcDB string, clk time.Time) (*service.Service, func()) {
	t.Helper()
	dstDB := filepath.Join(t.TempDir(), "clone.db")
	in, err := os.Open(srcDB)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dstDB, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), dstDB)
	if err != nil {
		t.Fatal(err)
	}
	fixedClock := &tu.Clock{}
	fixedClock.Advance(clk.Sub(fixedClock.Now()))
	svc, err := service.New(st, service.Config{
		Clock: fixedClock,
		IDs:   &tu.IDs{},
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	return svc, func() { _ = st.Close() }
}

func fr095AssertSameSink(t *testing.T, label string, s1, s2 *service.MemSink) {
	t.Helper()
	n1, n2 := s1.Names(), s2.Names()
	if !reflect.DeepEqual(n1, n2) {
		t.Fatalf("%s file lists differ: %v vs %v", label, n1, n2)
	}
	for _, name := range n1 {
		b1, b2 := s1.Bytes(name), s2.Bytes(name)
		if !bytes.Equal(b1, b2) {
			t.Fatalf("%s file %s differs byte-for-byte (len %d vs %d)", label, name, len(b1), len(b2))
		}
	}
}

// FR-095: exporting the same fixed-clock ledger snapshot twice produces
// byte-for-byte identical files, manifests, checksums, and reconciliation
// digests across all export scopes and formats.
func TestFR095ExportDeterminism(t *testing.T) {
	ctx := context.Background()
	srcDir := t.TempDir()
	srcDB := filepath.Join(srcDir, "fixture.db")
	st, err := store.Open(ctx, srcDB)
	if err != nil {
		t.Fatal(err)
	}
	fixedTime := time.Date(2026, 6, 15, 9, 30, 0, 0, time.UTC)
	clk := &tu.Clock{}
	clk.Advance(fixedTime.Sub(clk.Now()))
	ids := &tu.IDs{}
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   ids,
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	env := &tu.Env{T: t, Ctx: ctx, Store: st, Svc: svc, Clock: clk}
	admin := env.Person("admin@example.org")
	net, _ := env.Network(admin, "det", nil)
	alice, aliceM := env.Member(admin, net, "alice@example.org")
	bob, bobM := env.Member(admin, net, "bob@example.org")

	// Populate trades, adjustment, listing, and a resolved dispute.
	tx := tu.Must(svc.ProposeTransaction(ctx, alice, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID, Direction: service.ProposerPays, Amount: 1800, Note: "bread", IdempotencyKey: env.Key(),
	}))
	tu.Must(svc.AcceptTransaction(ctx, bob, net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: env.Key()}))
	tu.Must(svc.CreateAdjustment(ctx, admin, net.ID, service.AdjustInput{
		MemberID: aliceM.ID, Amount: 450, Direction: service.AdjustCredit, Reason: "opening credit", IdempotencyKey: env.Key(),
	}))
	price := int64(300)
	tu.Must(svc.CreateListing(ctx, bob, net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Apples", Description: "crate", Price: &price, IdempotencyKey: env.Key(),
	}))
	d := tu.Must(svc.OpenDispute(ctx, alice, net.ID, service.OpenDisputeInput{
		TxID: tx.ID, Category: "other", Statement: "bruised", IdempotencyKey: env.Key(),
	}))
	tu.Must(svc.StartDisputeReview(ctx, admin, net.ID, d.ID))
	tu.Must(svc.ResolveDispute(ctx, admin, net.ID, service.ResolveInput{
		DisputeID: d.ID, Outcome: domain.OutcomeDismissed, Rationale: "fine", IdempotencyKey: env.Key(),
	}))

	// 1. Scopes without the audit table are byte-for-byte identical on repeated
	// calls against the very same database under a fixed clock.
	for _, sc := range []struct {
		scope service.ExportScope
		actor domain.Actor
	}{
		{service.ExportMine, alice},
		{service.ExportLedger, admin},
		{service.ExportMembers, admin},
	} {
		for _, format := range []service.ExportFormat{service.FormatCSV, service.FormatJSON} {
			t.Run("same_db/"+string(sc.scope)+"/"+string(format), func(t *testing.T) {
				s1, s2 := &service.MemSink{}, &service.MemSink{}
				m1 := tu.Must(svc.Export(ctx, sc.actor, net.ID, sc.scope, format, s1))
				m2 := tu.Must(svc.Export(ctx, sc.actor, net.ID, sc.scope, format, s2))
				if !reflect.DeepEqual(m1, m2) {
					t.Fatalf("manifests differ:\n%+v\nvs\n%+v", m1, m2)
				}
				fr095AssertSameSink(t, string(sc.scope)+"/"+string(format), s1, s2)
			})
		}
	}

	// Checkpoint and close so identical file snapshots include all WAL pages
	// for scopes that include the audit table (where each Export appends ActExport).
	if _, err := st.DB().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// 2. Audit and Full scopes are byte-for-byte identical across two exports
	// from the same database snapshot with identical fixed clock and ID stream.
	for _, sc := range []service.ExportScope{service.ExportAudit, service.ExportFull} {
		for _, format := range []service.ExportFormat{service.FormatCSV, service.FormatJSON} {
			t.Run("snapshot/"+string(sc)+"/"+string(format), func(t *testing.T) {
				svc1, close1 := fr095OpenClone(t, srcDB, fixedTime)
				defer close1()
				svc2, close2 := fr095OpenClone(t, srcDB, fixedTime)
				defer close2()
				s1, s2 := &service.MemSink{}, &service.MemSink{}
				m1 := tu.Must(svc1.Export(ctx, admin, net.ID, sc, format, s1))
				m2 := tu.Must(svc2.Export(ctx, admin, net.ID, sc, format, s2))
				if !reflect.DeepEqual(m1, m2) {
					t.Fatalf("manifests differ:\n%+v\nvs\n%+v", m1, m2)
				}
				fr095AssertSameSink(t, string(sc)+"/"+string(format), s1, s2)
			})
		}
	}
}
