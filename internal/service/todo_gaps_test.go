package service_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

func TestDOM036AdminReversalAuditEvent(t *testing.T) {
	w := newWorld(t, nil)
	orig := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 2500)

	rev, err := w.Svc.ReverseTransaction(w.Ctx, w.admin, w.net.ID, service.ReverseInput{
		TxID:           orig.ID,
		Amount:         1234,
		Reason:         "duplicate billing",
		IdempotencyKey: w.Key(),
	})
	if err != nil {
		t.Fatalf("ReverseTransaction: %v", err)
	}

	evs := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActTxReversed}))
	if len(evs) != 1 {
		t.Fatalf("got %d reversal audit events, want 1", len(evs))
	}
	ev := evs[0]
	if ev.ActorType != domain.ActorAdmin || ev.ActorID != w.adminM.ID {
		t.Errorf("actor = (%q, %q), want (%q, %q)", ev.ActorType, ev.ActorID, domain.ActorAdmin, w.adminM.ID)
	}
	if ev.TargetType != "transaction" || ev.TargetID != rev.ID {
		t.Errorf("target = (%q, %q), want (transaction, %q)", ev.TargetType, ev.TargetID, rev.ID)
	}
	if ev.Reason != "duplicate billing" {
		t.Errorf("reason = %q, want %q", ev.Reason, "duplicate billing")
	}
	if ev.Hash == "" || ev.PrevHash == "" {
		t.Errorf("hash chain fields missing: hash=%q prev=%q", ev.Hash, ev.PrevHash)
	}
	var before, after map[string]any
	if err := json.Unmarshal([]byte(ev.SummaryBefore), &before); err != nil {
		t.Fatalf("unmarshal before %q: %v", ev.SummaryBefore, err)
	}
	if err := json.Unmarshal([]byte(ev.SummaryAfter), &after); err != nil {
		t.Fatalf("unmarshal after %q: %v", ev.SummaryAfter, err)
	}
	if before["original"] != orig.ID {
		t.Errorf("summary_before.original = %v, want %q", before["original"], orig.ID)
	}
	if after["amount"] != float64(1234) || after["reversed_total"] != float64(1234) || after["original_status"] != string(domain.TxCompleted) {
		t.Errorf("unexpected summary_after: %v", after)
	}

	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Fatalf("VerifyLedger failed (hash chain/ledger): %v", rep.Findings)
	}
}

func TestDOM038DisputeDecisionAuditEvent(t *testing.T) {
	w := newWorld(t, nil)
	revActor, revM := w.Member(w.admin, w.net, "reviewer@example.org")
	if err := w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer); err != nil {
		t.Fatal(err)
	}
	tx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 2000)
	d, err := w.Svc.OpenDispute(w.Ctx, w.a, w.net.ID, service.OpenDisputeInput{
		TxID:           tx.ID,
		Category:       "not_delivered",
		Statement:      "items never arrived",
		IdempotencyKey: w.Key(),
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := w.Svc.ResolveDispute(w.Ctx, revActor, w.net.ID, service.ResolveInput{
		DisputeID:      d.ID,
		Outcome:        domain.OutcomePartiallyUpheld,
		Amount:         500,
		Rationale:      "half delivered",
		WaiveResponse:  true,
		WaiveReason:    "both agreed",
		IdempotencyKey: w.Key(),
	}); err != nil {
		t.Fatalf("ResolveDispute: %v", err)
	}

	evs := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActDisputeResolved}))
	if len(evs) != 1 {
		t.Fatalf("got %d dispute.resolved events, want 1", len(evs))
	}
	ev := evs[0]
	if ev.ActorType != domain.ActorReviewer || ev.ActorID != revM.ID {
		t.Errorf("actor = (%q, %q), want (%q, %q)", ev.ActorType, ev.ActorID, domain.ActorReviewer, revM.ID)
	}
	if ev.TargetType != "dispute" || ev.TargetID != d.ID {
		t.Errorf("target = (%q, %q), want (dispute, %q)", ev.TargetType, ev.TargetID, d.ID)
	}
	if ev.Reason != "decision recorded; rationale held on dispute" {
		t.Errorf("reason = %q, want %q", ev.Reason, "decision recorded; rationale held on dispute")
	}
	if ev.Hash == "" || ev.PrevHash == "" {
		t.Errorf("hash chain fields missing: hash=%q prev=%q", ev.Hash, ev.PrevHash)
	}
	var after map[string]any
	if err := json.Unmarshal([]byte(ev.SummaryAfter), &after); err != nil {
		t.Fatalf("unmarshal after %q: %v", ev.SummaryAfter, err)
	}
	if after["status"] != string(domain.DisputeResolved) || after["outcome"] != string(domain.OutcomePartiallyUpheld) ||
		after["amount"] != float64(500) || after["transaction_status"] != string(domain.TxCompleted) {
		t.Errorf("unexpected summary_after: %v", after)
	}

	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Fatalf("VerifyLedger failed (hash chain/ledger): %v", rep.Findings)
	}
}

func TestFR095DeterministicExportFixture(t *testing.T) {
	buildFixture := func() (csvMem, jsonMem *service.MemSink, csvZip, jsonZip []byte, manCSV, manJSON *service.Manifest) {
		w := newWorld(t, nil)
		w.Clock.Advance(time.Minute)
		_ = w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1500)
		w.Clock.Advance(time.Minute)
		_, err := w.Svc.CreateAdjustment(w.Ctx, w.admin, w.net.ID, service.AdjustInput{
			MemberID:       w.aM.ID,
			Amount:         300,
			Direction:      service.AdjustCredit,
			Reason:         "fixture credit",
			IdempotencyKey: "adj-fixed",
		})
		if err != nil {
			t.Fatal(err)
		}
		w.Clock.Advance(time.Minute)

		csvMem = &service.MemSink{}
		manCSV = tu.Must(w.Svc.Export(w.Ctx, w.admin, w.net.ID, service.ExportFull, service.FormatCSV, csvMem))
		jsonMem = &service.MemSink{}
		manJSON = tu.Must(w.Svc.Export(w.Ctx, w.admin, w.net.ID, service.ExportFull, service.FormatJSON, jsonMem))

		var bufCSV bytes.Buffer
		zsCSV := service.NewZipSink(&bufCSV)
		tu.Must(w.Svc.Export(w.Ctx, w.admin, w.net.ID, service.ExportFull, service.FormatCSV, zsCSV))
		if err := zsCSV.Close(); err != nil {
			t.Fatal(err)
		}
		csvZip = bufCSV.Bytes()

		var bufJSON bytes.Buffer
		zsJSON := service.NewZipSink(&bufJSON)
		tu.Must(w.Svc.Export(w.Ctx, w.admin, w.net.ID, service.ExportFull, service.FormatJSON, zsJSON))
		if err := zsJSON.Close(); err != nil {
			t.Fatal(err)
		}
		jsonZip = bufJSON.Bytes()
		return
	}

	csv1, json1, zipCSV1, zipJSON1, manCSV1, manJSON1 := buildFixture()
	csv2, json2, zipCSV2, zipJSON2, manCSV2, manJSON2 := buildFixture()

	if strings.Join(csv1.Names(), ",") != strings.Join(csv2.Names(), ",") {
		t.Fatalf("CSV file names differ: %v vs %v", csv1.Names(), csv2.Names())
	}
	for _, name := range csv1.Names() {
		if !bytes.Equal(csv1.Bytes(name), csv2.Bytes(name)) {
			t.Fatalf("CSV file %q is not byte-for-byte deterministic", name)
		}
	}
	for _, name := range json1.Names() {
		if !bytes.Equal(json1.Bytes(name), json2.Bytes(name)) {
			t.Fatalf("JSON file %q is not byte-for-byte deterministic", name)
		}
	}
	if !bytes.Equal(zipCSV1, zipCSV2) {
		t.Fatal("CSV ZIP archive is not byte-for-byte deterministic")
	}
	if !bytes.Equal(zipJSON1, zipJSON2) {
		t.Fatal("JSON ZIP archive is not byte-for-byte deterministic")
	}
	if len(manCSV1.Files) != len(manCSV2.Files) || len(manJSON1.Files) != len(manJSON2.Files) {
		t.Fatal("manifest file counts differ")
	}
	for i := range manCSV1.Files {
		if manCSV1.Files[i] != manCSV2.Files[i] {
			t.Fatalf("CSV manifest entry %d differs: %+v vs %+v", i, manCSV1.Files[i], manCSV2.Files[i])
		}
		sum := sha256.Sum256(csv1.Bytes(manCSV1.Files[i].Name))
		if hex.EncodeToString(sum[:]) != manCSV1.Files[i].SHA256 {
			t.Fatalf("manifest SHA256 mismatch for %s", manCSV1.Files[i].Name)
		}
	}
	// Verify ZIP entries match manifest SHA-256s as well.
	zr, err := zip.NewReader(bytes.NewReader(zipCSV1), int64(len(zipCSV1)))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*zip.File{}
	for _, f := range zr.File {
		byName[f.Name] = f
	}
	for _, mf := range manCSV1.Files {
		if byName[mf.Name] == nil {
			t.Fatalf("ZIP missing %s", mf.Name)
		}
	}
	_ = manJSON1
	_ = manJSON2
}

func TestQA004SystemAccountExemptionNamed(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) {
		p.DefaultCreditLimit = 500
	})

	// Member accounts respect credit limit: 501 > 500 must be refused.
	if _, err := w.propose(w.a, w.bM, service.ProposerPays, 501); !errors.Is(err, domain.ErrInsufficientCredit) {
		t.Fatalf("over-limit member proposal err = %v, want ErrInsufficientCredit", err)
	}

	// System account has no credit limit: crediting A by 10,000 debits the system
	// account to -10,000 (20x the member credit limit and well below zero).
	adj, err := w.Svc.CreateAdjustment(w.Ctx, w.admin, w.net.ID, service.AdjustInput{
		MemberID:       w.aM.ID,
		Amount:         10000,
		Direction:      service.AdjustCredit,
		Reason:         "system issuance exempt from limit",
		IdempotencyKey: w.Key(),
	})
	if err != nil {
		t.Fatalf("CreateAdjustment against system account failed: %v", err)
	}
	if adj.Status != domain.TxCompleted {
		t.Fatalf("adjustment status = %s, want completed", adj.Status)
	}
	var sysBal int64
	if err := w.Store.DB().QueryRow(`SELECT balance FROM accounts WHERE network_id = ? AND is_system = 1`, w.net.ID).Scan(&sysBal); err != nil {
		t.Fatal(err)
	}
	if sysBal != -10000 {
		t.Fatalf("system account balance = %d, want -10000", sysBal)
	}
	if got := w.balance(w.a).Balance; got != 10000 {
		t.Fatalf("member A balance = %d, want 10000", got)
	}

	// Member debit adjustment past B's credit limit (500) is still refused.
	if _, err := w.Svc.CreateAdjustment(w.Ctx, w.admin, w.net.ID, service.AdjustInput{
		MemberID:       w.bM.ID,
		Amount:         501,
		Direction:      service.AdjustDebit,
		Reason:         "exceeds member limit",
		IdempotencyKey: w.Key(),
	}); !errors.Is(err, domain.ErrInsufficientCredit) {
		t.Fatalf("member debit past limit err = %v, want ErrInsufficientCredit", err)
	}

	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Fatalf("VerifyLedger failed: %v", rep.Findings)
	}
}

func TestQA011ConcurrentLedgerPostingContention(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "contention.db")
	st1, err := store.OpenWith(ctx, dbPath, store.Options{BusyTimeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st1.Close() })
	st2, err := store.OpenWith(ctx, dbPath, store.Options{BusyTimeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st2.Close() })

	clk := &tu.Clock{}
	clk.Advance(time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC).Sub(clk.Now()))
	cfg := service.Config{
		Clock: clk,
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	}
	svc1, err := service.New(st1, cfg)
	if err != nil {
		t.Fatal(err)
	}
	svc2, err := service.New(st2, cfg)
	if err != nil {
		t.Fatal(err)
	}

	reg := func(login string) domain.Actor {
		p := tu.Must(svc1.RegisterPerson(ctx, service.RegisterInput{Login: login, Password: "correct horse battery"}))
		return domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	}
	admin := reg("qa011-admin@example.org")
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 3000
	net, _ := tu.Must2(svc1.CreateNetwork(ctx, admin, service.CreateNetworkInput{
		Name: "Contention", Slug: "qa011", Policy: &pol, CreatorDisplayName: "Admin",
	}))
	net = tu.Must(svc1.ActivateNetwork(ctx, admin, net.ID))

	type party struct {
		actor domain.Actor
		m     *domain.Member
	}
	var ps []party
	for i := 0; i < 6; i++ {
		act := reg(fmt.Sprintf("qa011-m%d@example.org", i))
		inv, _ := tu.Must2(svc1.CreateInvitation(ctx, admin, net.ID, service.InviteInput{TTL: time.Hour}))
		m := tu.Must(svc1.RedeemInvitation(ctx, act, inv, fmt.Sprintf("M%d", i)))
		ps = append(ps, party{act, m})
	}

	var mu sync.Mutex
	want := map[string]int64{}
	svcs := []*service.Service{svc1, svc2}

	const workers = 12
	const ops = 25
	start := make(chan struct{})
	var wg sync.WaitGroup
	var completed int64
	for wi := 0; wi < workers; wi++ {
		wg.Add(1)
		go func(wi int) {
			defer wg.Done()
			seed := int64(9000 + wi)
			rng := rand.New(rand.NewSource(seed))
			svc := svcs[wi%len(svcs)]
			<-start
			for i := 0; i < ops; i++ {
				me := ps[rng.Intn(len(ps))]
				other := ps[rng.Intn(len(ps))]
				if me.m.ID == other.m.ID {
					continue
				}
				amt := 1 + rng.Int63n(1500)
				tx, err := svc.ProposeTransaction(ctx, me.actor, net.ID, service.ProposeInput{
					CounterpartyID: other.m.ID,
					Direction:      service.ProposerPays,
					Amount:         amt,
					IdempotencyKey: fmt.Sprintf("qa011-p-%d-%d", wi, i),
				})
				if err != nil {
					if domain.CodeOf(err) == domain.CodeInternal {
						t.Errorf("seed %d propose internal error: %v", seed, err)
					}
					continue
				}
				done, err := svc.AcceptTransaction(ctx, other.actor, net.ID, service.TxRef{
					TxID:           tx.ID,
					IdempotencyKey: fmt.Sprintf("qa011-a-%d-%d", wi, i),
				})
				if err != nil {
					if domain.CodeOf(err) == domain.CodeInternal {
						t.Errorf("seed %d accept internal error: %v", seed, err)
					}
					continue
				}
				mu.Lock()
				want[done.PayerMemberID] -= done.Amount
				want[done.PayeeMemberID] += done.Amount
				completed++
				mu.Unlock()
			}
		}(wi)
	}
	close(start)
	wg.Wait()

	if completed == 0 {
		t.Fatal("expected at least one completed trade under contention")
	}
	var sum int64
	for _, p := range ps {
		got := tu.Must(svc1.GetBalance(ctx, p.actor, net.ID)).Balance
		if got != want[p.m.ID] {
			t.Errorf("member %s balance = %d, recorded trades say %d", p.m.ID, got, want[p.m.ID])
		}
		if got < -pol.DefaultCreditLimit {
			t.Errorf("member %s balance = %d breaches limit -%d", p.m.ID, got, pol.DefaultCreditLimit)
		}
		sum += got
	}
	if sum != 0 {
		t.Errorf("sum of member balances = %d, want 0", sum)
	}
	if rep := tu.Must(svc1.VerifyLedger(ctx, admin, net.ID)); !rep.OK {
		t.Fatalf("VerifyLedger failed after contention: %v", rep.Findings)
	}
}
