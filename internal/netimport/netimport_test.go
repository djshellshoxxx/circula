package netimport_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/netimport"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type exportedFixture struct {
	env     *tu.Env
	net     *domain.Network
	admin   domain.Actor
	adminM  *domain.Member
	alice   domain.Actor
	aliceM  *domain.Member
	bob     domain.Actor
	bobM    *domain.Member
	rev     domain.Actor
	revM    *domain.Member
	zipPath string
	dirPath string
	zipData []byte
	man     *service.Manifest
}

// buildRichExportFixture creates a real Circula network exercising members,
// roles, temporary/replaced credit overrides, listings, completed/declined/
// proposed trades, linked adjustments, partial and full reversals, open and
// resolved disputes, velocity activity signals (open + resolved), and policy
// updates, then exports ExportFull (FormatJSON) to both a .zip and a directory.
func buildRichExportFixture(t *testing.T) *exportedFixture {
	t.Helper()
	e := tu.NewEnv(t)
	admin := e.Person("founder@example.org")
	net, adminM := e.Network(admin, "harbor-exchange", func(p *domain.Policy) {
		p.DefaultCreditLimit = 5000
		p.SignupGrant = 250
		p.ActivitySignalsEnabled = true
		p.VelocitySignalProposals = 2
		p.VelocitySignalWindowMinutes = 60
	})
	alice, aliceM := e.Member(admin, net, "alice@example.org")
	bob, bobM := e.Member(admin, net, "bob@example.org")
	carol, carolM := e.Member(admin, net, "carol@example.org")
	rev, revM := e.Member(admin, net, "reviewer@example.org")
	tu.Must(0, e.Svc.AssignRole(e.Ctx, admin, net.ID, revM.ID, domain.RoleReviewer))

	// Temporary credit limit override used for a large debit, then expired and
	// replaced by a lower limit (verifies historical credit-limit reconstruction).
	highLimit := int64(25000)
	highUntil := e.Clock.Now().Add(time.Hour)
	tu.Must(0, e.Svc.SetCreditLimit(e.Ctx, admin, net.ID, service.SetLimitInput{
		MemberID:  aliceM.ID,
		Limit:     &highLimit,
		ExpiresAt: &highUntil,
		Reason:    "seasonal project credit",
	}))

	// Listings (priced offer + unpriced request).
	price := int64(1200)
	listing := tu.Must(e.Svc.CreateListing(e.Ctx, bob, net.ID, service.ListingInput{
		Type:           domain.ListingOffer,
		Title:          "Bicycle repair",
		Description:    "Tune-up and brake pads",
		Price:          &price,
		IdempotencyKey: e.Key(),
	}))
	tu.Must(e.Svc.CreateListing(e.Ctx, alice, net.ID, service.ListingInput{
		Type:           domain.ListingRequest,
		Title:          "Sourdough starter",
		Description:    "Small jar",
		IdempotencyKey: e.Key(),
	}))

	// Large trade relying on alice's temporary override.
	bigTrade := tu.Must(e.Svc.ProposeTransaction(e.Ctx, alice, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         9000,
		ListingID:      listing.ID,
		Note:           "seasonal tools",
		IdempotencyKey: e.Key(),
	}))
	bigTrade = tu.Must(e.Svc.AcceptTransaction(e.Ctx, bob, net.ID, service.TxRef{
		TxID: bigTrade.ID, IdempotencyKey: e.Key(),
	}))

	// Advance past temporary override and replace it with a smaller override.
	e.Clock.Advance(2 * time.Hour)
	lowerLimit := int64(2000)
	tu.Must(0, e.Svc.SetCreditLimit(e.Ctx, admin, net.ID, service.SetLimitInput{
		MemberID: aliceM.ID,
		Limit:    &lowerLimit,
		Reason:   "return to ordinary limit",
	}))

	// Additional trades: one for partial+full reversal, one for resolved
	// dispute, one for open dispute, plus a declined and an open proposal.
	txReverse := e.Trade(net.ID, bob, carol, bobM, carolM, 1500)
	txDisputeResolved := e.Trade(net.ID, bob, alice, bobM, aliceM, 1200)
	txDisputeOpen := e.Trade(net.ID, carol, bob, carolM, bobM, 400)

	// Open proposal and declined proposal (non-posted transactions).
	tu.Must(e.Svc.ProposeTransaction(e.Ctx, bob, net.ID, service.ProposeInput{
		CounterpartyID: aliceM.ID, Direction: service.ProposerPays, Amount: 100, IdempotencyKey: e.Key(),
	}))
	declinedProp := tu.Must(e.Svc.ProposeTransaction(e.Ctx, bob, net.ID, service.ProposeInput{
		CounterpartyID: carolM.ID, Direction: service.ProposerPays, Amount: 150, IdempotencyKey: e.Key(),
	}))
	tu.Must(e.Svc.DeclineTransaction(e.Ctx, carol, net.ID, service.TxRef{
		TxID: declinedProp.ID, IdempotencyKey: e.Key(),
	}))

	// Trigger a velocity activity signal for bob (>2 proposals in 60 min) and
	// resolve it so resolved signals are also exercised.
	sigs := tu.Must(e.Svc.ListActivitySignals(e.Ctx, rev, net.ID, service.ActivitySignalQuery{Status: "open"}))
	if len(sigs) == 0 {
		t.Fatal("fixture expected at least one velocity activity signal")
	}
	tu.Must(e.Svc.ResolveActivitySignal(e.Ctx, rev, net.ID, service.ResolveSignalInput{
		SignalID:       sigs[0].ID,
		Outcome:        "no-action",
		Reason:         "routine seasonal trades",
		IdempotencyKey: e.Key(),
	}))

	// Partial reversal followed by remaining full reversal on txReverse.
	tu.Must(e.Svc.ReverseTransaction(e.Ctx, admin, net.ID, service.ReverseInput{
		TxID: txReverse.ID, Amount: 500, Reason: "partial refund", IdempotencyKey: e.Key(),
	}))
	tu.Must(e.Svc.ReverseTransaction(e.Ctx, admin, net.ID, service.ReverseInput{
		TxID: txReverse.ID, Amount: 0, Reason: "complete refund", IdempotencyKey: e.Key(),
	}))

	// Adjustment linked to bigTrade via RelatedTxID (tests optional column).
	tu.Must(e.Svc.CreateAdjustment(e.Ctx, admin, net.ID, service.AdjustInput{
		MemberID:       aliceM.ID,
		Amount:         300,
		Direction:      service.AdjustCredit,
		Reason:         "community credit rebate",
		RelatedTxID:    bigTrade.ID,
		IdempotencyKey: e.Key(),
	}))

	// Dispute #1: opened and resolved with partial reversal.
	d1 := tu.Must(e.Svc.OpenDispute(e.Ctx, bob, net.ID, service.OpenDisputeInput{
		TxID:           txDisputeResolved.ID,
		Category:       "quality",
		Statement:      "item arrived chipped",
		IdempotencyKey: e.Key(),
	}))
	tu.Must(e.Svc.ResolveDispute(e.Ctx, rev, net.ID, service.ResolveInput{
		DisputeID:      d1.ID,
		Outcome:        domain.OutcomePartiallyUpheld,
		Amount:         400,
		Rationale:      "agreed partial refund",
		IdempotencyKey: e.Key(),
	}))

	// Dispute #2: left open so disputed transaction status is also covered.
	tu.Must(e.Svc.OpenDispute(e.Ctx, carol, net.ID, service.OpenDisputeInput{
		TxID:           txDisputeOpen.ID,
		Category:       "not_delivered",
		Statement:      "pending delivery",
		IdempotencyKey: e.Key(),
	}))

	// Policy update (policy v2).
	e.Clock.Advance(time.Hour)
	newPol := net.Policy
	newPol.DefaultCreditLimit = 6000
	zero := 0
	tu.Must(e.Svc.UpdatePolicy(e.Ctx, admin, net.ID, service.PolicyChange{
		Policy:         newPol,
		Reason:         "annual limit increase",
		NoticeDays:     &zero,
		NoticeReason:   "beneficial change",
		IdempotencyKey: e.Key(),
	}))

	// Export full JSON package to both ZIP and directory using system actor so
	// all activity_signals are included (SEC-026).
	var zb bytes.Buffer
	zs := service.NewZipSink(&zb)
	man := tu.Must(e.Svc.Export(e.Ctx, domain.SystemActor("test-export"), net.ID, service.ExportFull, service.FormatJSON, zs))
	if err := zs.Close(); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "full-export.zip")
	if err := os.WriteFile(zipPath, zb.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	dirPath := t.TempDir()
	tu.Must(e.Svc.Export(e.Ctx, domain.SystemActor("test-export-dir"), net.ID, service.ExportFull, service.FormatJSON, service.DirSink{Dir: dirPath}))

	return &exportedFixture{
		env: e, net: net, admin: admin, adminM: adminM, alice: alice, aliceM: aliceM,
		bob: bob, bobM: bobM, rev: rev, revM: revM,
		zipPath: zipPath, dirPath: dirPath, zipData: zb.Bytes(), man: man,
	}
}

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func openFreshTarget(t *testing.T) (*store.SQLite, *service.Service, fixedClock) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "target.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clk := fixedClock{t: time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC)}
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   &tu.IDs{},
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		t.Fatal(err)
	}
	return st, svc, clk
}

func accountBalances(t *testing.T, db *sql.DB, netID string) map[string]int64 {
	t.Helper()
	rows, err := db.Query(`SELECT id, balance FROM accounts WHERE network_id = ? ORDER BY id`, netID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var bal int64
		if err := rows.Scan(&id, &bal); err != nil {
			t.Fatal(err)
		}
		out[id] = bal
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func tableCount(t *testing.T, db *sql.DB, table, netID string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE network_id = ?`, netID).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func TestRoundTripFullNetworkImport(t *testing.T) {
	fx := buildRichExportFixture(t)
	ctx := context.Background()

	// Verify both ZIP and unpacked directory forms.
	verified, err := netimport.VerifyArchive(fx.zipPath, netimport.VerifyOptions{})
	if err != nil {
		t.Fatalf("VerifyArchive(zip): %v", err)
	}
	if _, err := netimport.VerifyArchive(fx.dirPath, netimport.VerifyOptions{}); err != nil {
		t.Fatalf("VerifyArchive(dir): %v", err)
	}
	if verified.Manifest.NetworkID != fx.net.ID || verified.Manifest.LedgerSeq != fx.man.LedgerSeq {
		t.Fatalf("verified manifest mismatch: got %+v, want net=%s seq=%d", verified.Manifest, fx.net.ID, fx.man.LedgerSeq)
	}
	if verified.DerivedSlug != "harbor-exchange" || verified.DerivedStatus != string(domain.NetworkActive) {
		t.Fatalf("derived metadata: slug=%q status=%q", verified.DerivedSlug, verified.DerivedStatus)
	}

	// Import into a fresh migrated target database with platform operator audit.
	targetSt, targetSvc, targetClk := openFreshTarget(t)
	ids := &tu.IDs{}
	res, err := netimport.ImportVerified(ctx, targetSt.DB(), verified, netimport.ImportOptions{
		NetworkName: "Harbor Exchange Restored",
		NetworkSlug: "harbor-restored",
		Operator:    "ops-alice",
		Now:         targetClk.Now,
		NewID:       ids.New,
	})
	if err != nil {
		t.Fatalf("ImportVerified: %v", err)
	}
	if res.NetworkID != fx.net.ID || res.NetworkSlug != "harbor-restored" || res.NetworkName != "Harbor Exchange Restored" {
		t.Fatalf("unexpected ImportResult: %+v", res)
	}

	// Full service-level verification of both network ledger and platform audit.
	srcRep := tu.Must(fx.env.Svc.VerifyLedger(ctx, domain.SystemActor("src-verify"), fx.net.ID))
	dstRep := tu.Must(targetSvc.VerifyLedger(ctx, domain.SystemActor("dst-verify"), fx.net.ID))
	if !dstRep.OK || len(dstRep.Findings) != 0 {
		t.Fatalf("imported VerifyLedger failed: ok=%v findings=%v", dstRep.OK, dstRep.Findings)
	}
	if dstRep.LedgerSeq != fx.man.LedgerSeq {
		t.Fatalf("imported LedgerSeq=%d, want %d", dstRep.LedgerSeq, fx.man.LedgerSeq)
	}
	// Note: fx.dirPath export added 1 extra export.created audit event after
	// fx.zipPath export, so compare against verified.Summary.AuditEvents.
	if dstRep.AuditEvents != int64(verified.Summary.AuditEvents) {
		t.Fatalf("imported AuditEvents=%d, want %d (src current=%d)", dstRep.AuditEvents, verified.Summary.AuditEvents, srcRep.AuditEvents)
	}
	platRep := tu.Must(targetSvc.VerifyPlatformAudit(ctx, domain.SystemActor("dst-plat")))
	if !platRep.OK || len(platRep.Findings) != 0 || platRep.AuditEvents != 1 {
		t.Fatalf("imported VerifyPlatformAudit failed: %+v", platRep)
	}

	// Exact account balances match source 1-to-1.
	srcBal := accountBalances(t, fx.env.Store.DB(), fx.net.ID)
	dstBal := accountBalances(t, targetSt.DB(), fx.net.ID)
	if !reflect.DeepEqual(dstBal, srcBal) {
		t.Fatalf("balances differ:\n got: %v\nwant: %v", dstBal, srcBal)
	}

	// Exact row counts across every exported table.
	checks := []struct {
		table string
		want  int
	}{
		{"members", verified.Summary.Members},
		{"role_assignments", verified.Summary.Roles},
		{"accounts", verified.Summary.Accounts},
		{"listings", verified.Summary.Listings},
		{"transactions", verified.Summary.Transactions},
		{"transaction_status_events", verified.Summary.StatusEvents},
		{"entries", verified.Summary.Entries},
		{"disputes", verified.Summary.Disputes},
		{"network_policies", verified.Summary.Policies},
		{"audit_events", verified.Summary.AuditEvents},
		{"activity_signals", verified.Summary.Signals},
	}
	for _, c := range checks {
		if got := tableCount(t, targetSt.DB(), c.table, fx.net.ID); got != c.want {
			t.Errorf("table %s: got %d rows, want %d", c.table, got, c.want)
		}
	}

	// Placeholder persons must never carry usable passwords (SEC-017).
	var usable int
	if err := targetSt.DB().QueryRow(
		`SELECT COUNT(*) FROM persons WHERE password_hash NOT LIKE '!%'`).Scan(&usable); err != nil {
		t.Fatal(err)
	}
	if usable != 0 {
		t.Fatalf("imported %d placeholder persons with potentially usable password hashes", usable)
	}
}

// buildZipFromFiles builds an in-memory zip archive from name->content pairs.
func buildZipFromFiles(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// extractZipMap extracts all entries from a valid zip byte slice.
func extractZipMap(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if _, err := b.ReadFrom(rc); err != nil {
			t.Fatal(err)
		}
		_ = rc.Close()
		out[f.Name] = b.Bytes()
	}
	return out
}

// rehashManifest updates manifest.json bytes/sha256/rows for full.json so
// downstream semantic/ledger/audit tamper tests reach past file checksums.
func rehashManifest(t *testing.T, files map[string][]byte, mutateMan func(*netimport.Manifest)) []byte {
	t.Helper()
	var man netimport.Manifest
	if err := json.Unmarshal(files["manifest.json"], &man); err != nil {
		t.Fatal(err)
	}
	fullBytes := files["full.json"]
	var doc struct {
		Tables map[string][]json.RawMessage `json:"tables"`
	}
	if err := json.Unmarshal(fullBytes, &doc); err != nil {
		t.Fatal(err)
	}
	var rows int64
	for _, r := range doc.Tables {
		rows += int64(len(r))
	}
	sum := sha256.Sum256(fullBytes)
	man.Files[0].Bytes = int64(len(fullBytes))
	man.Files[0].SHA256 = hex.EncodeToString(sum[:])
	man.Files[0].Rows = rows
	if mutateMan != nil {
		mutateMan(&man)
	}
	mb, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	cp := map[string][]byte{"manifest.json": mb, "full.json": fullBytes}
	return buildZipFromFiles(t, cp)
}

func mutateFullJSONTable(t *testing.T, baseZip []byte, table string, fn func(rows []map[string]any) []map[string]any, mutateMan func(*netimport.Manifest)) []byte {
	t.Helper()
	files := extractZipMap(t, baseZip)
	dec := json.NewDecoder(bytes.NewReader(files["full.json"]))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	tables := doc["tables"].(map[string]any)
	rawRows := tables[table].([]any)
	rows := make([]map[string]any, len(rawRows))
	for i, r := range rawRows {
		rows[i] = r.(map[string]any)
	}
	updated := fn(rows)
	tables[table] = updated
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	files["full.json"] = b
	return rehashManifest(t, files, mutateMan)
}

func TestVerifyArchiveRejectsTamperingAndUnsafeArchives(t *testing.T) {
	fx := buildRichExportFixture(t)

	t.Run("corrupted_entry_amount", func(t *testing.T) {
		tampered := mutateFullJSONTable(t, fx.zipData, "entries", func(rows []map[string]any) []map[string]any {
			rows[0]["amount"] = json.Number("999999")
			rows[0]["amount_formatted"] = "9999.99"
			return rows
		}, nil)
		_, err := netimport.VerifyZipBytes(tampered, netimport.VerifyOptions{})
		if !errors.Is(err, netimport.ErrReconciliation) {
			t.Fatalf("want ErrReconciliation, got %v", err)
		}
	})

	t.Run("corrupted_account_balance", func(t *testing.T) {
		tampered := mutateFullJSONTable(t, fx.zipData, "accounts", func(rows []map[string]any) []map[string]any {
			rows[0]["balance"] = json.Number("123456")
			rows[0]["balance_formatted"] = "1234.56"
			return rows
		}, nil)
		_, err := netimport.VerifyZipBytes(tampered, netimport.VerifyOptions{})
		if !errors.Is(err, netimport.ErrReconciliation) {
			t.Fatalf("want ErrReconciliation, got %v", err)
		}
	})

	t.Run("broken_audit_hash", func(t *testing.T) {
		tampered := mutateFullJSONTable(t, fx.zipData, "audit_events", func(rows []map[string]any) []map[string]any {
			rows[len(rows)-1]["reason"] = "tampered reason"
			return rows
		}, nil)
		_, err := netimport.VerifyZipBytes(tampered, netimport.VerifyOptions{})
		if !errors.Is(err, netimport.ErrAuditChain) {
			t.Fatalf("want ErrAuditChain, got %v", err)
		}
	})

	t.Run("audit_sequence_gap", func(t *testing.T) {
		tampered := mutateFullJSONTable(t, fx.zipData, "audit_events", func(rows []map[string]any) []map[string]any {
			// Remove the middle event so sequence jumps past a missing seq.
			return append(rows[:1], rows[2:]...)
		}, nil)
		_, err := netimport.VerifyZipBytes(tampered, netimport.VerifyOptions{})
		if !errors.Is(err, netimport.ErrAuditChain) {
			t.Fatalf("want ErrAuditChain, got %v", err)
		}
	})

	t.Run("mismatched_manifest_sha256", func(t *testing.T) {
		files := extractZipMap(t, fx.zipData)
		var man netimport.Manifest
		if err := json.Unmarshal(files["manifest.json"], &man); err != nil {
			t.Fatal(err)
		}
		man.Files[0].SHA256 = strings.Repeat("0", 64)
		mb, _ := json.Marshal(man)
		files["manifest.json"] = mb
		_, err := netimport.VerifyZipBytes(buildZipFromFiles(t, files), netimport.VerifyOptions{})
		if !errors.Is(err, netimport.ErrFileIntegrity) {
			t.Fatalf("want ErrFileIntegrity, got %v", err)
		}
	})

	t.Run("unlisted_extra_file", func(t *testing.T) {
		files := extractZipMap(t, fx.zipData)
		files["stray.txt"] = []byte("unexpected")
		_, err := netimport.VerifyZipBytes(buildZipFromFiles(t, files), netimport.VerifyOptions{})
		if !errors.Is(err, netimport.ErrFileIntegrity) {
			t.Fatalf("want ErrFileIntegrity, got %v", err)
		}
	})

	t.Run("path_traversal_zip_entry", func(t *testing.T) {
		for _, badName := range []string{"../evil.json", "/etc/passwd", `sub\file.json`, "C:drive.json"} {
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			w, err := zw.CreateHeader(&zip.FileHeader{Name: badName, Method: zip.Deflate})
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte("{}"))
			_ = zw.Close()
			_, err = netimport.VerifyZipBytes(buf.Bytes(), netimport.VerifyOptions{})
			if !errors.Is(err, netimport.ErrUnsafeArchive) {
				t.Fatalf("%q: want ErrUnsafeArchive, got %v", badName, err)
			}
		}
	})

	t.Run("duplicate_zip_member", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for range 2 {
			w, _ := zw.Create("manifest.json")
			_, _ = w.Write([]byte("{}"))
		}
		_ = zw.Close()
		_, err := netimport.VerifyZipBytes(buf.Bytes(), netimport.VerifyOptions{})
		if !errors.Is(err, netimport.ErrUnsafeArchive) {
			t.Fatalf("want ErrUnsafeArchive, got %v", err)
		}
	})

	t.Run("non_regular_symlink_member", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		h := &zip.FileHeader{Name: "manifest.json", Method: zip.Store}
		h.SetMode(fs.ModeSymlink | 0o777)
		w, _ := zw.CreateHeader(h)
		_, _ = w.Write([]byte("/etc/passwd"))
		_ = zw.Close()
		_, err := netimport.VerifyZipBytes(buf.Bytes(), netimport.VerifyOptions{})
		if !errors.Is(err, netimport.ErrUnsafeArchive) {
			t.Fatalf("want ErrUnsafeArchive, got %v", err)
		}
	})

	t.Run("zip_bomb_exceeds_max_bytes", func(t *testing.T) {
		// Highly compressible 2 MiB payload compressed to a tiny ZIP, verified
		// with a 64 KiB cap.
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create("full.json")
		_, _ = w.Write(bytes.Repeat([]byte("A"), 2<<20))
		_ = zw.Close()
		_, err := netimport.VerifyZipBytes(buf.Bytes(), netimport.VerifyOptions{MaxBytes: 64 << 10})
		if !errors.Is(err, netimport.ErrArchiveTooLarge) {
			t.Fatalf("want ErrArchiveTooLarge, got %v", err)
		}
	})

	t.Run("wrong_scope_mine", func(t *testing.T) {
		var zb bytes.Buffer
		zs := service.NewZipSink(&zb)
		tu.Must(fx.env.Svc.Export(fx.env.Ctx, fx.alice, fx.net.ID, service.ExportMine, service.FormatJSON, zs))
		_ = zs.Close()
		_, err := netimport.VerifyZipBytes(zb.Bytes(), netimport.VerifyOptions{})
		if !errors.Is(err, netimport.ErrUnsupportedScope) {
			t.Fatalf("want ErrUnsupportedScope, got %v", err)
		}
	})

	t.Run("wrong_format_csv", func(t *testing.T) {
		var zb bytes.Buffer
		zs := service.NewZipSink(&zb)
		tu.Must(fx.env.Svc.Export(fx.env.Ctx, domain.SystemActor("csv-test"), fx.net.ID, service.ExportFull, service.FormatCSV, zs))
		_ = zs.Close()
		_, err := netimport.VerifyZipBytes(zb.Bytes(), netimport.VerifyOptions{})
		if !errors.Is(err, netimport.ErrUnsupportedFormat) {
			t.Fatalf("want ErrUnsupportedFormat, got %v", err)
		}
	})
}

func TestImportRefusesNonEmptyTargetAndLeavesDBUnchanged(t *testing.T) {
	fx := buildRichExportFixture(t)
	ctx := context.Background()
	verified, err := netimport.VerifyArchive(fx.zipPath, netimport.VerifyOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: Re-importing the exact same network ID into an already populated DB.
	targetSt, _, clk := openFreshTarget(t)
	if _, err := netimport.ImportVerified(ctx, targetSt.DB(), verified, netimport.ImportOptions{
		NetworkSlug: "harbor-one",
		Now:         clk.Now,
	}); err != nil {
		t.Fatalf("initial import failed: %v", err)
	}
	before := tu.Snapshot(t, targetSt.DB())

	_, err = netimport.ImportVerified(ctx, targetSt.DB(), verified, netimport.ImportOptions{
		NetworkSlug: "harbor-two", // different slug, same network_id
		Now:         clk.Now,
	})
	if !errors.Is(err, netimport.ErrTargetNotEmpty) {
		t.Fatalf("want ErrTargetNotEmpty on duplicate network_id, got %v", err)
	}
	if after := tu.Snapshot(t, targetSt.DB()); !reflect.DeepEqual(after, before) {
		t.Fatal("refused import mutated the target database")
	}

	// Case 2: Different network ID already owns the target slug.
	otherEnv := tu.NewEnv(t)
	otherAdmin := otherEnv.Person("other-admin@example.org")
	otherEnv.Network(otherAdmin, "taken-slug", nil)
	beforeOther := tu.Snapshot(t, otherEnv.Store.DB())

	_, err = netimport.ImportVerified(ctx, otherEnv.Store.DB(), verified, netimport.ImportOptions{
		NetworkSlug: "taken-slug",
		Now:         otherEnv.Clock.Now,
	})
	if !errors.Is(err, netimport.ErrTargetNotEmpty) {
		t.Fatalf("want ErrTargetNotEmpty on slug collision, got %v", err)
	}
	if afterOther := tu.Snapshot(t, otherEnv.Store.DB()); !reflect.DeepEqual(afterOther, beforeOther) {
		t.Fatal("refused slug-collision import mutated the target database")
	}
}

func TestImportRollsBackCompletelyOnMidTransactionFault(t *testing.T) {
	fx := buildRichExportFixture(t)
	ctx := context.Background()

	for _, table := range []string{"entries", "audit_events", "activity_signals"} {
		t.Run("fault_on_"+table, func(t *testing.T) {
			targetSt, targetSvc, clk := openFreshTarget(t)
			before := tu.Snapshot(t, targetSt.DB())

			trigName := "test_fault_" + table
			if _, err := targetSt.DB().Exec(`CREATE TRIGGER ` + trigName + ` BEFORE INSERT ON ` + table + `
				BEGIN SELECT RAISE(ABORT, 'injected mid-import fault'); END`); err != nil {
				t.Fatal(err)
			}

			_, err := netimport.ImportArchive(ctx, targetSt.DB(), fx.zipPath, netimport.ImportOptions{
				NetworkSlug: "fault-test-net",
				Operator:    "ops-fault",
				Now:         clk.Now,
				NewID:       (&tu.IDs{}).New,
			})
			if err == nil || !strings.Contains(err.Error(), "injected mid-import fault") {
				t.Fatalf("expected injected mid-import fault error, got %v", err)
			}

			if _, err := targetSt.DB().Exec(`DROP TRIGGER ` + trigName); err != nil {
				t.Fatal(err)
			}
			if after := tu.Snapshot(t, targetSt.DB()); !reflect.DeepEqual(after, before) {
				t.Fatalf("mid-import fault on %s committed partial rows", table)
			}

			// Confirm zero rows exist in networks, persons, accounts, entries, audit_events.
			for _, tbl := range []string{"networks", "persons", "members", "accounts", "transactions", "entries", "audit_events", "audit_heads"} {
				var n int
				if err := targetSt.DB().QueryRow(`SELECT COUNT(*) FROM ` + tbl).Scan(&n); err != nil {
					t.Fatal(err)
				}
				if n != 0 {
					t.Fatalf("table %s has %d leftover rows after rollback", tbl, n)
				}
			}

			// Clean retry after clearing the fault succeeds completely.
			res, err := netimport.ImportArchive(ctx, targetSt.DB(), fx.zipPath, netimport.ImportOptions{
				NetworkSlug: "fault-test-net",
				Operator:    "ops-fault",
				Now:         clk.Now,
				NewID:       (&tu.IDs{}).New,
			})
			if err != nil {
				t.Fatalf("retry after rollback failed: %v", err)
			}
			rep := tu.Must(targetSvc.VerifyLedger(ctx, domain.SystemActor("retry-verify"), res.NetworkID))
			if !rep.OK || len(rep.Findings) != 0 {
				t.Fatalf("VerifyLedger after retry failed: %+v", rep)
			}
		})
	}
}

func TestImportRollsBackOnPostVerifyFailure(t *testing.T) {
	fx := buildRichExportFixture(t)
	ctx := context.Background()
	verified, err := netimport.VerifyArchive(fx.zipPath, netimport.VerifyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Corrupt an account's cached balance AFTER VerifyArchive to prove
	// ImportVerified's in-transaction CheckLedger catches faults before COMMIT.
	verified.Accounts[0].Balance += 1

	targetSt, _, clk := openFreshTarget(t)
	before := tu.Snapshot(t, targetSt.DB())

	_, err = netimport.ImportVerified(ctx, targetSt.DB(), verified, netimport.ImportOptions{
		NetworkSlug: "corrupt-post-verify",
		Now:         clk.Now,
	})
	if !errors.Is(err, netimport.ErrPostVerifyFailed) {
		t.Fatalf("want ErrPostVerifyFailed, got %v", err)
	}
	if after := tu.Snapshot(t, targetSt.DB()); !reflect.DeepEqual(after, before) {
		t.Fatal("failed post-import verification left partial rows in target database")
	}
}
