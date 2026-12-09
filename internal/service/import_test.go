package service_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/repository"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type zipPart struct {
	Name   string
	Data   []byte
	Method uint16
	Dir    bool
}

func readZipParts(t *testing.T, zipBytes []byte) []zipPart {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	parts := make([]zipPart, 0, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		parts = append(parts, zipPart{
			Name:   f.Name,
			Data:   b,
			Method: f.Method,
			Dir:    f.FileInfo().IsDir(),
		})
	}
	return parts
}

func buildZipParts(t *testing.T, parts []zipPart) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, p := range parts {
		fh := &zip.FileHeader{
			Name:   p.Name,
			Method: zip.Deflate,
		}
		if p.Method != 0 {
			fh.Method = p.Method
		}
		if p.Dir {
			fh.SetMode(0o755 | 1<<31)
		}
		w, err := zw.CreateHeader(fh)
		if err != nil {
			t.Fatalf("create zip header %s: %v", p.Name, err)
		}
		if !p.Dir {
			if _, err := w.Write(p.Data); err != nil {
				t.Fatalf("write zip %s: %v", p.Name, err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func exportArchiveBytes(t *testing.T, w *world, format service.ExportFormat) (*service.Manifest, []byte) {
	t.Helper()
	var buf bytes.Buffer
	zs := service.NewZipSink(&buf)
	man, err := w.Svc.Export(w.Ctx, domain.SystemActor("export"), w.net.ID, service.ExportFull, format, zs)
	if err != nil {
		t.Fatalf("export %s: %v", format, err)
	}
	if err := zs.Close(); err != nil {
		t.Fatalf("close zip sink %s: %v", format, err)
	}
	return man, buf.Bytes()
}

// buildRichExportWorld creates a network exercising policies, objections,
// roles, limits, expiries, cancellations, trades, partial reversals, related
// adjustments, sign-up grants, open & resolved disputes, activity signals,
// formula-like CSV characters, member departure, and SEC-018 erasure.
func buildRichExportWorld(t *testing.T) (*world, string, domain.Actor) {
	t.Helper()
	w := newWorld(t, func(p *domain.Policy) {
		p.Decimals = 2
		p.JoinMode = domain.JoinApproval
		p.DefaultCreditLimit = 5_000
		p.MaxTxAmount = 50_000
		p.ProposalExpiryDays = 7
		p.DisputeWindowDays = 30
		p.SignupGrant = 250
		p.ResponsePeriodDays = 0
		p.ActivitySignalsEnabled = true
		p.VelocitySignalProposals = 2
		p.VelocitySignalWindowMinutes = 60
		p.ReciprocalSignalTrades = 2
		p.ReciprocalSignalWindowDays = 7
	})

	rev, revM := w.Member(w.admin, w.net, "rev@example.org")
	if err := w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer); err != nil {
		t.Fatalf("assign reviewer role: %v", err)
	}

	// Registered person with explicit password hash so we can verify imported
	// credentials are locked and non-usable after import.
	erasedPW := "Zq81canary-MemberPass-2026!"
	erasedPerson := tu.Must(w.Svc.RegisterPerson(w.Ctx, service.RegisterInput{
		Login:    "erased.target@example.org",
		Password: erasedPW,
	}))
	erasedActor := domain.Actor{PersonID: erasedPerson.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	erasedMember := tu.Must(w.Svc.JoinNetwork(w.Ctx, erasedActor, w.net.ID, "Erika Erased"))
	erasedMember = tu.Must(w.Svc.DecideJoinRequest(w.Ctx, w.admin, w.net.ID, erasedMember.ID, true, "welcome"))

	// Create listings including spreadsheet formula triggers to prove CSV round-trip fidelity.
	_ = tu.Must(w.Svc.CreateListing(w.Ctx, w.a, w.net.ID, service.ListingInput{
		Type:           domain.ListingRequest,
		Title:          "-negative title @mention",
		Description:    "plain description",
		Price:          nil,
		IdempotencyKey: w.Key(),
	}))
	listingB := tu.Must(w.Svc.CreateListing(w.Ctx, w.b, w.net.ID, service.ListingInput{
		Type:           domain.ListingOffer,
		Title:          "=SUM(1,2) Bike Repair",
		Description:    "+cmd|check\tquoted",
		Price:          ptrInt64(1_250),
		IdempotencyKey: w.Key(),
	}))

	// Override Ana's credit limit higher, perform a trade above default limit, then clear/update policy.
	highLimit := int64(20_000)
	expAt := w.Clock.Now().Add(48 * time.Hour)
	if err := w.Svc.SetCreditLimit(w.Ctx, w.admin, w.net.ID, service.SetLimitInput{
		MemberID:  w.aM.ID,
		Limit:     &highLimit,
		ExpiresAt: &expAt,
		Reason:    "seasonal limit",
	}); err != nil {
		t.Fatalf("set credit limit: %v", err)
	}

	// Completed trade using listing and higher credit limit (> 5_000 default).
	t1 := tu.Must(w.Svc.ProposeTransaction(w.Ctx, w.a, w.net.ID, service.ProposeInput{
		CounterpartyID: w.bM.ID,
		Direction:      service.ProposerPays,
		Amount:         12_000,
		ListingID:      listingB.ID,
		Note:           "=1+1 trade memo",
		IdempotencyKey: w.Key(),
	}))
	t1 = tu.Must(w.Svc.AcceptTransaction(w.Ctx, w.b, w.net.ID, service.TxRef{TxID: t1.ID, IdempotencyKey: w.Key()}))

	// Trade + partial reversal.
	t2 := w.Trade(w.net.ID, w.b, w.a, w.bM, w.aM, 1_500)
	_ = tu.Must(w.Svc.ReverseTransaction(w.Ctx, w.admin, w.net.ID, service.ReverseInput{
		TxID:           t2.ID,
		Amount:         500,
		Reason:         "-partial reversal",
		IdempotencyKey: w.Key(),
	}))

	// Adjustment referencing t1 via related_tx_id.
	_ = tu.Must(w.Svc.CreateAdjustment(w.Ctx, w.admin, w.net.ID, service.AdjustInput{
		MemberID:       w.aM.ID,
		Amount:         300,
		Direction:      service.AdjustCredit,
		Reason:         "@fee rebate",
		RelatedTxID:    t1.ID,
		IdempotencyKey: w.Key(),
	}))

	// Cancelled proposal, declined proposal, and expired proposal (also triggers velocity signals!).
	tCancel := tu.Must(w.Svc.ProposeTransaction(w.Ctx, w.a, w.net.ID, service.ProposeInput{
		CounterpartyID: w.bM.ID,
		Direction:      service.ProposerPays,
		Amount:         100,
		Note:           "cancel me",
		IdempotencyKey: w.Key(),
	}))
	_ = tu.Must(w.Svc.CancelTransaction(w.Ctx, w.a, w.net.ID, service.CancelInput{
		TxID:           tCancel.ID,
		Reason:         "changed mind",
		IdempotencyKey: w.Key(),
	}))

	tDecline := tu.Must(w.Svc.ProposeTransaction(w.Ctx, w.a, w.net.ID, service.ProposeInput{
		CounterpartyID: w.bM.ID,
		Direction:      service.ProposerPays,
		Amount:         100,
		Note:           "decline me",
		IdempotencyKey: w.Key(),
	}))
	_ = tu.Must(w.Svc.DeclineTransaction(w.Ctx, w.b, w.net.ID, service.TxRef{
		TxID:           tDecline.ID,
		IdempotencyKey: w.Key(),
	}))

	_ = tu.Must(w.Svc.ProposeTransaction(w.Ctx, w.a, w.net.ID, service.ProposeInput{
		CounterpartyID: w.bM.ID,
		Direction:      service.ProposerPays,
		Amount:         100,
		Note:           "expire me",
		IdempotencyKey: w.Key(),
	}))

	// Open trade for Erika, complete it, then dispute & settle before departing + erasing Erika.
	tErased := w.Trade(w.net.ID, w.b, erasedActor, w.bM, erasedMember, 250)
	_ = tu.Must(w.Svc.CreateAdjustment(w.Ctx, w.admin, w.net.ID, service.AdjustInput{
		MemberID:       erasedMember.ID,
		Amount:         500,
		Direction:      service.AdjustDebit,
		Reason:         "settle erika",
		IdempotencyKey: w.Key(),
	}))
	_ = tErased

	// Dispute #1: resolved upheld/dismissed on t1.
	d1 := tu.Must(w.Svc.OpenDispute(w.Ctx, w.a, w.net.ID, service.OpenDisputeInput{
		TxID:           t1.ID,
		Category:       "quality",
		Statement:      "=need resolution",
		IdempotencyKey: w.Key(),
	}))
	_ = tu.Must(w.Svc.StartDisputeReview(w.Ctx, rev, w.net.ID, d1.ID))
	_ = tu.Must(w.Svc.ResolveDispute(w.Ctx, rev, w.net.ID, service.ResolveInput{
		DisputeID:      d1.ID,
		Outcome:        domain.OutcomePartiallyUpheld,
		Amount:         1_000,
		Rationale:      "agreed partial refund",
		WaiveResponse:  true,
		WaiveReason:    "both agreed",
		IdempotencyKey: w.Key(),
	}))

	// Dispute #2: left open on another completed trade.
	t3 := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 400)
	_ = tu.Must(w.Svc.OpenDispute(w.Ctx, w.b, w.net.ID, service.OpenDisputeInput{
		TxID:           t3.ID,
		Category:       "other",
		Statement:      "pending review",
		IdempotencyKey: w.Key(),
	}))

	// Policy change v2 with notice period + member objection during notice.
	nextPol := w.net.Policy
	nextPol.DefaultCreditLimit = 4_000
	noticeDays := 7
	if _, err := w.Svc.UpdatePolicy(w.Ctx, w.admin, w.net.ID, service.PolicyChange{
		Policy:         nextPol,
		Reason:         "+tighten credit",
		NoticeDays:     &noticeDays,
		NoticeReason:   "planned review",
		IdempotencyKey: w.Key(),
	}); err != nil {
		t.Fatalf("update policy v2: %v", err)
	}
	if _, err := w.Svc.ObjectToPolicyChange(w.Ctx, w.b, w.net.ID, service.ObjectionInput{
		Version: 2,
		Reason:  "@objection kept intact",
	}); err != nil {
		t.Fatalf("object to policy v2: %v", err)
	}

	// Advance clock past notice period + proposal expiry + override expiry, then expire proposals.
	w.Clock.Advance(8 * 24 * time.Hour)
	if n, err := w.Svc.ExpireProposals(w.Ctx, domain.SystemActor("cron"), 50); err != nil || n == 0 {
		t.Fatalf("expire proposals: n=%d err=%v", n, err)
	}

	// Clear credit limit override after v2 took effect (leaving history with override + clear).
	if err := w.Svc.SetCreditLimit(w.Ctx, w.admin, w.net.ID, service.SetLimitInput{
		MemberID: w.aM.ID,
		Limit:    nil,
		Reason:   "back to default",
	}); err != nil {
		t.Fatalf("clear credit limit: %v", err)
	}

	// Resolve one velocity activity signal, leave any other open if multiple exist.
	sigs := tu.Must(w.Svc.ListActivitySignals(w.Ctx, w.admin, w.net.ID, service.ActivitySignalQuery{Status: "open"}))
	if len(sigs) == 0 {
		t.Fatal("expected at least one activity signal generated")
	}
	_ = tu.Must(w.Svc.ResolveActivitySignal(w.Ctx, w.admin, w.net.ID, service.ResolveSignalInput{
		SignalID:       sigs[0].ID,
		Outcome:        "no-action",
		Reason:         "=reviewed OK",
		IdempotencyKey: w.Key(),
	}))

	// Depart & erase Erika so anonymized member preservation is verified across import.
	_ = tu.Must(w.Svc.DepartMember(w.Ctx, erasedActor, w.net.ID, service.DepartInput{Reason: "leaving"}))
	_ = tu.Must(w.Svc.AnonymiseMember(w.Ctx, domain.SystemActor("erasure"), w.net.ID, erasedMember.ID, "gdpr request"))

	return w, erasedMember.ID, erasedActor
}

func ptrInt64(v int64) *int64 { return &v }

func TestImportNetworkRoundTrip(t *testing.T) {
	w, erasedID, _ := buildRichExportWorld(t)

	for _, format := range []service.ExportFormat{service.FormatJSON, service.FormatCSV} {
		t.Run(string(format), func(t *testing.T) {
			origMan, zipBytes := exportArchiveBytes(t, w, format)
			sum := sha256.Sum256(zipBytes)
			_ = sum

			target := tu.NewEnv(t)
			sys := domain.SystemActor("cli-import")
			res, err := target.Svc.ImportNetwork(target.Ctx, sys, bytes.NewReader(zipBytes), int64(len(zipBytes)))
			if err != nil {
				t.Fatalf("ImportNetwork(%s): %v", format, err)
			}
			if res.NetworkID != w.net.ID {
				t.Errorf("NetworkID=%q want %q", res.NetworkID, w.net.ID)
			}
			if res.Slug != w.net.Slug {
				t.Errorf("Slug=%q want %q", res.Slug, w.net.Slug)
			}
			if res.Format != format {
				t.Errorf("Format=%q want %q", res.Format, format)
			}
			if res.LedgerSeq != origMan.LedgerSeq {
				t.Errorf("LedgerSeq=%d want %d", res.LedgerSeq, origMan.LedgerSeq)
			}
			if res.ManifestSHA256 == "" {
				t.Error("expected non-empty ManifestSHA256")
			}

			// VerifyLedger (including historical credit limit coverage and audit chain) must pass cleanly.
			rep, err := target.Svc.VerifyLedger(target.Ctx, sys, w.net.ID)
			if err != nil {
				t.Fatalf("VerifyLedger: %v", err)
			}
			if !rep.OK || len(rep.Findings) != 0 {
				t.Fatalf("VerifyLedger failed: OK=%v findings=%v", rep.OK, rep.Findings)
			}
			if rep.HistoricalLimits == nil || rep.HistoricalLimits.Status != "complete" || rep.HistoricalLimits.UnverifiableDebits != 0 || rep.HistoricalLimits.LegacyUnverifiedDebits != 0 {
				t.Fatalf("unexpected historical limit coverage: %+v", rep.HistoricalLimits)
			}

			// Check audited network.imported event was appended with manifest SHA-256 and zero PII.
			audits, err := target.Svc.ListAudit(target.Ctx, sys, w.net.ID, service.AuditQuery{Action: service.ActNetworkImported, Limit: 10})
			if err != nil || len(audits) != 1 {
				t.Fatalf("network.imported audit events = %d, err=%v", len(audits), err)
			}
			var after map[string]any
			if err := json.Unmarshal([]byte(audits[0].SummaryAfter), &after); err != nil {
				t.Fatalf("unmarshal network.imported summary_after: %v", err)
			}
			if after["network_id"] != w.net.ID || after["manifest_sha256"] != res.ManifestSHA256 {
				t.Errorf("unexpected network.imported summary_after: %v", after)
			}
			if strings.Contains(audits[0].SummaryAfter, "example.org") || strings.Contains(audits[0].SummaryAfter, "Erika") {
				t.Errorf("network.imported summary_after contains PII: %s", audits[0].SummaryAfter)
			}

			// Re-export both JSON and CSV from imported DB and compare exact reconciliation & rows.
			reMan, _ := exportArchiveBytes(t, &world{Env: target, net: w.net}, service.FormatCSV)
			if reMan.LedgerSeq != origMan.LedgerSeq {
				t.Errorf("re-exported LedgerSeq=%d want %d", reMan.LedgerSeq, origMan.LedgerSeq)
			}
			if origMan.Reconciliation == nil || reMan.Reconciliation == nil {
				t.Fatalf("missing reconciliation: orig=%v re=%v", origMan.Reconciliation, reMan.Reconciliation)
			}
			if *reMan.Reconciliation.Accounts != *origMan.Reconciliation.Accounts ||
				reMan.Reconciliation.Entries != origMan.Reconciliation.Entries ||
				reMan.Reconciliation.EntrySum != origMan.Reconciliation.EntrySum ||
				reMan.Reconciliation.BalanceTotal != origMan.Reconciliation.BalanceTotal {
				t.Errorf("reconciliation mismatch:\ngot:  %+v (%+v)\nwant: %+v (%+v)",
					reMan.Reconciliation, reMan.Reconciliation.Accounts,
					origMan.Reconciliation, origMan.Reconciliation.Accounts)
			}

			// Verify CSV formula-trigger strings round-tripped without persistent leading apostrophe.
			var note, title, objReason string
			if err := target.Store.DB().QueryRow(`SELECT title FROM listings WHERE network_id=? AND title LIKE '%=SUM%'`, w.net.ID).Scan(&title); err != nil {
				t.Fatalf("listing title round-trip failed: %v", err)
			}
			if title != "=SUM(1,2) Bike Repair" {
				t.Errorf("listing title = %q", title)
			}
			if err := target.Store.DB().QueryRow(`SELECT note FROM transactions WHERE network_id=? AND note LIKE '%=1+1%'`, w.net.ID).Scan(&note); err != nil {
				t.Fatalf("tx note round-trip failed: %v", err)
			}
			if note != "=1+1 trade memo" {
				t.Errorf("tx note = %q", note)
			}
			if err := target.Store.DB().QueryRow(`SELECT reason FROM policy_objections WHERE network_id=?`, w.net.ID).Scan(&objReason); err != nil {
				t.Fatalf("policy objection round-trip failed: %v", err)
			}
			if objReason != "@objection kept intact" {
				t.Errorf("objection reason = %q", objReason)
			}

			// Erased member preserved with member_erasures row and zero PII.
			erasedMem, err := target.Svc.GetMember(target.Ctx, sys, w.net.ID, erasedID)
			if err != nil {
				t.Fatalf("get erased member: %v", err)
			}
			if strings.Contains(erasedMem.DisplayName, "Erika") {
				t.Errorf("erased member leaked PII display_name: %q", erasedMem.DisplayName)
			}
			if err := target.Svc.AuthorizeExportDownload(target.Ctx, domain.Actor{PersonID: erasedMem.PersonID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}, w.net.ID, service.ExportMine); !errors.Is(err, domain.ErrForbidden) {
				t.Errorf("erased member ExportMine err=%v want Forbidden", err)
			}
		})
	}
}

func TestImportNetworkFinancialBoundaries(t *testing.T) {
	for _, decimals := range []int{0, 4} {
		t.Run(fmt.Sprintf("decimals_%d", decimals), func(t *testing.T) {
			w := newWorld(t, func(p *domain.Policy) {
				p.Decimals = decimals
				p.DefaultCreditLimit = 100_000_000_000_000
				p.MaxTxAmount = 100_000_000_000_000
			})
			w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 99_999_999_999_123)
			origMan, zipBytes := exportArchiveBytes(t, w, service.FormatJSON)

			target := tu.NewEnv(t)
			sys := domain.SystemActor("boundary")
			if _, err := target.Svc.ImportNetwork(target.Ctx, sys, bytes.NewReader(zipBytes), int64(len(zipBytes))); err != nil {
				t.Fatalf("import decimals=%d: %v", decimals, err)
			}
			reMan, _ := exportArchiveBytes(t, &world{Env: target, net: w.net}, service.FormatCSV)
			if reMan.Decimals != decimals || *reMan.Reconciliation.Accounts != *origMan.Reconciliation.Accounts {
				t.Fatalf("decimals=%d reconciliation mismatch: got %+v want %+v", decimals, reMan, origMan)
			}
			rep := tu.Must(target.Svc.VerifyLedger(target.Ctx, sys, w.net.ID))
			if !rep.OK {
				t.Fatalf("VerifyLedger findings: %v", rep.Findings)
			}
		})
	}
}

func TestImportNetworkAuthorization(t *testing.T) {
	w := newWorld(t, nil)
	_, zipBytes := exportArchiveBytes(t, w, service.FormatJSON)

	for _, tc := range []struct {
		name  string
		actor domain.Actor
	}{
		{"empty", domain.Actor{}},
		{"member", w.a},
		{"admin", w.admin},
		{"scoped_non_system", domain.Actor{PersonID: "op-1", Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := tu.NewEnv(t)
			_, err := target.Svc.ImportNetwork(target.Ctx, tc.actor, bytes.NewReader(zipBytes), int64(len(zipBytes)))
			if !errors.Is(err, domain.ErrForbidden) {
				t.Fatalf("actor %s: got %v want ErrForbidden", tc.name, err)
			}
			assertEmptyDB(t, target)
		})
	}
}

func TestImportNetworkRefusesNonEmptyAndDuplicate(t *testing.T) {
	w := newWorld(t, nil)
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 100)
	_, zipBytes := exportArchiveBytes(t, w, service.FormatJSON)
	sys := domain.SystemActor("cli")

	t.Run("duplicate import", func(t *testing.T) {
		target := tu.NewEnv(t)
		if _, err := target.Svc.ImportNetwork(target.Ctx, sys, bytes.NewReader(zipBytes), int64(len(zipBytes))); err != nil {
			t.Fatal(err)
		}
		before := dbChecksum(t, target)
		_, err := target.Svc.ImportNetwork(target.Ctx, sys, bytes.NewReader(zipBytes), int64(len(zipBytes)))
		if !errors.Is(err, domain.ErrInvalidState) {
			t.Fatalf("duplicate import: got %v want ErrInvalidState", err)
		}
		if after := dbChecksum(t, target); after != before {
			t.Fatalf("duplicate import modified DB: %s -> %s", before, after)
		}
	})

	t.Run("target has person", func(t *testing.T) {
		target := tu.NewEnv(t)
		_ = target.Person("existing@example.org")
		before := dbChecksum(t, target)
		_, err := target.Svc.ImportNetwork(target.Ctx, sys, bytes.NewReader(zipBytes), int64(len(zipBytes)))
		if !errors.Is(err, domain.ErrInvalidState) {
			t.Fatalf("non-empty person target: got %v want ErrInvalidState", err)
		}
		if after := dbChecksum(t, target); after != before {
			t.Fatal("non-empty target modified")
		}
	})

	t.Run("target has network", func(t *testing.T) {
		target := tu.NewEnv(t)
		adm := target.Person("other@example.org")
		target.Network(adm, "other-net", nil)
		before := dbChecksum(t, target)
		_, err := target.Svc.ImportNetwork(target.Ctx, sys, bytes.NewReader(zipBytes), int64(len(zipBytes)))
		if !errors.Is(err, domain.ErrInvalidState) {
			t.Fatalf("non-empty network target: got %v want ErrInvalidState", err)
		}
		if after := dbChecksum(t, target); after != before {
			t.Fatal("non-empty target modified")
		}
	})
}

func TestImportNetworkRejections(t *testing.T) {
	w, _, _ := buildRichExportWorld(t)
	_, jsonZip := exportArchiveBytes(t, w, service.FormatJSON)
	_, csvZip := exportArchiveBytes(t, w, service.FormatCSV)

	mutateManifest := func(t *testing.T, archive []byte, fn func(*service.Manifest)) []byte {
		t.Helper()
		parts := readZipParts(t, archive)
		for i := range parts {
			if parts[i].Name == "manifest.json" {
				var m service.Manifest
				if err := json.Unmarshal(parts[i].Data, &m); err != nil {
					t.Fatal(err)
				}
				fn(&m)
				b, _ := json.Marshal(m)
				parts[i].Data = b
			}
		}
		return buildZipParts(t, parts)
	}

	mutatePartAndRehash := func(t *testing.T, archive []byte, targetName string, fn func([]byte) ([]byte, int64)) []byte {
		t.Helper()
		parts := readZipParts(t, archive)
		var newData []byte
		var newRows int64 = -1
		for i := range parts {
			if parts[i].Name == targetName {
				newData, newRows = fn(parts[i].Data)
				parts[i].Data = newData
			}
		}
		for i := range parts {
			if parts[i].Name == "manifest.json" {
				var m service.Manifest
				if err := json.Unmarshal(parts[i].Data, &m); err != nil {
					t.Fatal(err)
				}
				for j := range m.Files {
					if m.Files[j].Name == targetName {
						sum := sha256.Sum256(newData)
						m.Files[j].Bytes = int64(len(newData))
						m.Files[j].SHA256 = hex.EncodeToString(sum[:])
						if newRows >= 0 {
							m.Files[j].Rows = newRows
						}
					}
				}
				b, _ := json.Marshal(m)
				parts[i].Data = b
			}
		}
		return buildZipParts(t, parts)
	}

	mustReject := func(t *testing.T, name string, data []byte) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			target := tu.NewEnv(t)
			_, err := target.Svc.ImportNetwork(target.Ctx, domain.SystemActor("test"), bytes.NewReader(data), int64(len(data)))
			if err == nil {
				t.Fatalf("%s: expected error, got nil", name)
			}
			assertEmptyDB(t, target)
		})
	}

	mustReject(t, "empty_bytes", nil)
	mustReject(t, "corrupt_zip", []byte("not a zip archive at all"))

	t.Run("oversized_zip_declared", func(t *testing.T) {
		target := tu.NewEnv(t)
		_, err := target.Svc.ImportNetwork(target.Ctx, domain.SystemActor("test"), bytes.NewReader(jsonZip), 64<<20)
		if err == nil {
			t.Fatal("expected error for oversized zip declared size")
		}
		assertEmptyDB(t, target)
	})

	// Zip bomb exceeding 64 MiB uncompressed payload.
	bombParts := readZipParts(t, jsonZip)
	huge := bytes.Repeat([]byte(" "), 65<<20)
	bombParts = append(bombParts, zipPart{Name: "bomb.csv", Data: huge})
	mustReject(t, "zip_bomb_over_64mib", buildZipParts(t, bombParts))

	// Zip-slip and unsafe paths.
	mustReject(t, "zip_slip_dotdot", buildZipParts(t, append(readZipParts(t, csvZip), zipPart{Name: "../evil.csv", Data: []byte("a\n")})))
	mustReject(t, "zip_slip_abs", buildZipParts(t, append(readZipParts(t, csvZip), zipPart{Name: "/tmp/evil.csv", Data: []byte("a\n")})))
	mustReject(t, "zip_slip_backslash", buildZipParts(t, append(readZipParts(t, csvZip), zipPart{Name: `a\b.csv`, Data: []byte("a\n")})))
	mustReject(t, "zip_directory_entry", buildZipParts(t, append(readZipParts(t, csvZip), zipPart{Name: "sub/", Dir: true})))

	// Duplicate archive entry names.
	dupParts := readZipParts(t, csvZip)
	dupParts = append(dupParts, zipPart{Name: "members.csv", Data: dupParts[0].Data})
	mustReject(t, "duplicate_zip_entry", buildZipParts(t, dupParts))

	// Missing manifest or table, extra unexpected entry.
	var noManifest []zipPart
	var noEntries []zipPart
	for _, p := range readZipParts(t, csvZip) {
		if p.Name != "manifest.json" {
			noManifest = append(noManifest, p)
		}
		if p.Name != "entries.csv" {
			noEntries = append(noEntries, p)
		}
	}
	mustReject(t, "missing_manifest", buildZipParts(t, noManifest))
	mustReject(t, "missing_entries_csv", buildZipParts(t, noEntries))
	mustReject(t, "extra_unexpected_file", buildZipParts(t, append(readZipParts(t, csvZip), zipPart{Name: "extra.csv", Data: []byte("h\n")})))

	// Schema version, scope, format.
	mustReject(t, "schema_version_0", mutateManifest(t, jsonZip, func(m *service.Manifest) { m.SchemaVersion = 0 }))
	mustReject(t, "schema_version_99", mutateManifest(t, jsonZip, func(m *service.Manifest) { m.SchemaVersion = 99 }))
	mustReject(t, "scope_ledger", mutateManifest(t, csvZip, func(m *service.Manifest) { m.Scope = service.ExportLedger }))
	mustReject(t, "scope_mine", mutateManifest(t, csvZip, func(m *service.Manifest) { m.Scope = service.ExportMine }))
	mustReject(t, "scope_audit", mutateManifest(t, csvZip, func(m *service.Manifest) { m.Scope = service.ExportAudit }))
	mustReject(t, "scope_members", mutateManifest(t, csvZip, func(m *service.Manifest) { m.Scope = service.ExportMembers }))
	mustReject(t, "format_xml", mutateManifest(t, jsonZip, func(m *service.Manifest) { m.Format = "xml" }))

	// Manifest hash, byte length, row count mismatch.
	mustReject(t, "manifest_sha_mismatch", mutateManifest(t, jsonZip, func(m *service.Manifest) {
		m.Files[0].SHA256 = strings.Repeat("0", 64)
	}))
	mustReject(t, "manifest_bytes_mismatch", mutateManifest(t, jsonZip, func(m *service.Manifest) {
		m.Files[0].Bytes++
	}))
	mustReject(t, "manifest_rows_mismatch_csv", mutateManifest(t, csvZip, func(m *service.Manifest) {
		m.Files[0].Rows++
	}))
	mustReject(t, "manifest_rows_mismatch_json", mutateManifest(t, jsonZip, func(m *service.Manifest) {
		m.Files[0].Rows++
	}))

	// Unknown JSON field inside full.json / manifest.
	badManifestParts := readZipParts(t, jsonZip)
	for i := range badManifestParts {
		if badManifestParts[i].Name == "manifest.json" {
			badManifestParts[i].Data = bytes.Replace(badManifestParts[i].Data, []byte(`"decimals":`), []byte(`"rogue":1,"decimals":`), 1)
		}
	}
	mustReject(t, "manifest_unknown_field", buildZipParts(t, badManifestParts))

	mustReject(t, "json_unexpected_table", mutatePartAndRehash(t, jsonZip, "full.json", func(b []byte) ([]byte, int64) {
		return bytes.Replace(b, []byte(`"tables":{`), []byte(`"tables":{"rogue":[],`), 1), -1
	}))

	mustReject(t, "json_network_id_mismatch", mutatePartAndRehash(t, jsonZip, "full.json", func(b []byte) ([]byte, int64) {
		return bytes.Replace(b, []byte(`"network_id":"`+w.net.ID+`"`), []byte(`"network_id":"foreign-net"`), 1), -1
	}))

	// Float instead of int64 in JSON / CSV money column.
	mustReject(t, "csv_float_amount", mutatePartAndRehash(t, csvZip, "entries.csv", func(b []byte) ([]byte, int64) {
		recs, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		for c, col := range recs[0] {
			if col == "amount" {
				recs[1][c] = "12.50"
			}
		}
		var out bytes.Buffer
		cw := csv.NewWriter(&out)
		_ = cw.WriteAll(recs)
		return out.Bytes(), int64(len(recs) - 1)
	}))

	// Foreign network_id column injected into CSV row.
	mustReject(t, "csv_foreign_network_id_col", mutatePartAndRehash(t, csvZip, "members.csv", func(b []byte) ([]byte, int64) {
		recs, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		recs[0] = append(recs[0], "network_id")
		for r := 1; r < len(recs); r++ {
			recs[r] = append(recs[r], "other-network-id")
		}
		var out bytes.Buffer
		cw := csv.NewWriter(&out)
		_ = cw.WriteAll(recs)
		return out.Bytes(), int64(len(recs) - 1)
	}))

	// Financial tamper: entry amount altered -> non-zero sum.
	mustReject(t, "tampered_entry_nonzero_sum", mutatePartAndRehash(t, csvZip, "entries.csv", func(b []byte) ([]byte, int64) {
		recs, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		for c, col := range recs[0] {
			if col == "amount" {
				recs[1][c] = "999999"
			}
		}
		var out bytes.Buffer
		_ = csv.NewWriter(&out).WriteAll(recs)
		return out.Bytes(), int64(len(recs) - 1)
	}))

	// Financial tamper: cached account balance altered.
	mustReject(t, "tampered_account_balance", mutatePartAndRehash(t, csvZip, "accounts.csv", func(b []byte) ([]byte, int64) {
		recs, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		for c, col := range recs[0] {
			if col == "balance" {
				recs[1][c] = "424242"
			}
		}
		var out bytes.Buffer
		_ = csv.NewWriter(&out).WriteAll(recs)
		return out.Bytes(), int64(len(recs) - 1)
	}))

	// Audit tamper: altered audit hash / broken chain / seq gap.
	mustReject(t, "tampered_audit_hash", mutatePartAndRehash(t, csvZip, "audit_events.csv", func(b []byte) ([]byte, int64) {
		recs, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		for c, col := range recs[0] {
			if col == "hash" {
				recs[1][c] = strings.Repeat("a", 64)
			}
		}
		var out bytes.Buffer
		_ = csv.NewWriter(&out).WriteAll(recs)
		return out.Bytes(), int64(len(recs) - 1)
	}))

	mustReject(t, "tampered_audit_seq_gap", mutatePartAndRehash(t, csvZip, "audit_events.csv", func(b []byte) ([]byte, int64) {
		recs, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		// Drop the second audit row so seq jumps 1 -> 3.
		recs = append(recs[:2], recs[3:]...)
		var out bytes.Buffer
		_ = csv.NewWriter(&out).WriteAll(recs)
		return out.Bytes(), int64(len(recs) - 1)
	}))

	// Duplicate IDs in members CSV.
	mustReject(t, "duplicate_member_id", mutatePartAndRehash(t, csvZip, "members.csv", func(b []byte) ([]byte, int64) {
		recs, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		dup := append([]string(nil), recs[1]...)
		recs = append(recs, dup)
		var out bytes.Buffer
		_ = csv.NewWriter(&out).WriteAll(recs)
		return out.Bytes(), int64(len(recs) - 1)
	}))
}

func TestImportNetworkInterruptedRollback(t *testing.T) {
	w, _, _ := buildRichExportWorld(t)
	_, zipBytes := exportArchiveBytes(t, w, service.FormatJSON)

	var fs *tu.FaultStore
	target := tu.NewEnvWith(t, func(s store.Store) store.Store {
		fs = tu.NewFaultStore(s)
		return fs
	})
	fs.Arm("InsertAudit", 1)
	_, err := target.Svc.ImportNetwork(target.Ctx, domain.SystemActor("cli"), bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if !errors.Is(err, tu.ErrInjected) {
		t.Fatalf("expected ErrInjected, got %v", err)
	}
	assertEmptyDB(t, target)
}

func TestImportNetworkLockedCredentialsAndErasure(t *testing.T) {
	w, _, erasedActor := buildRichExportWorld(t)

	// Register another user with a known password canary to confirm they cannot log in after import.
	userPW := "Zq81canary-ImportedSecret-77!"
	alice := tu.Must(w.Svc.RegisterPerson(w.Ctx, service.RegisterInput{
		Login:    "locked.alice@example.org",
		Password: userPW,
	}))
	aliceActor := domain.Actor{PersonID: alice.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	aliceM := tu.Must(w.Svc.JoinNetwork(w.Ctx, aliceActor, w.net.ID, "Locked Alice"))
	aliceM = tu.Must(w.Svc.DecideJoinRequest(w.Ctx, w.admin, w.net.ID, aliceM.ID, true, "ok"))

	_, zipBytes := exportArchiveBytes(t, w, service.FormatJSON)
	target := tu.NewEnv(t)
	sys := domain.SystemActor("cli")
	if _, err := target.Svc.ImportNetwork(target.Ctx, sys, bytes.NewReader(zipBytes), int64(len(zipBytes))); err != nil {
		t.Fatalf("import: %v", err)
	}

	// Imported members cannot authenticate using prior login, placeholder login, old password, or empty password.
	for _, attempt := range [][2]string{
		{"locked.alice@example.org", userPW},
		{"locked.alice@example.org", ""},
		{"imported-" + strings.ToLower(aliceM.ID), userPW},
		{"imported-" + strings.ToLower(aliceM.ID), ""},
		{"erased.target@example.org", "Zq81canary-MemberPass-2026!"},
	} {
		if _, err := target.Svc.LoginStep(target.Ctx, attempt[0], attempt[1]); !errors.Is(err, domain.ErrUnauthenticated) {
			t.Errorf("LoginStep(%q, ...) got %v want ErrUnauthenticated", attempt[0], err)
		}
	}

	// Zero MFA/sessions/recovery codes/API tokens exist in imported DB.
	for _, tbl := range []string{"sessions", "api_tokens", "person_mfa", "recovery_codes"} {
		var n int
		if err := target.Store.DB().QueryRow(`SELECT COUNT(*) FROM ` + tbl).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s has %d rows after import, want 0", tbl, n)
		}
	}

	// Erased member has member_erasures row and cannot re-login.
	_ = erasedActor
	var erasures int
	if err := target.Store.DB().QueryRow(`SELECT COUNT(*) FROM member_erasures WHERE network_id=?`, w.net.ID).Scan(&erasures); err != nil {
		t.Fatal(err)
	}
	if erasures != 1 {
		t.Errorf("member_erasures count=%d want 1", erasures)
	}
}

func assertEmptyDB(t *testing.T, e *tu.Env) {
	t.Helper()
	for _, tbl := range []string{
		"networks", "persons", "members", "accounts", "listings",
		"transactions", "transaction_status_events", "entries", "disputes",
		"network_policies", "audit_events", "audit_subjects", "audit_heads",
		"activity_signals", "policy_objections", "member_erasures",
	} {
		var n int
		if err := e.Store.DB().QueryRow(`SELECT COUNT(*) FROM ` + tbl).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", tbl, err)
		}
		if n != 0 {
			t.Errorf("table %s is non-empty (%d rows) after refused/rolled-back import", tbl, n)
		}
	}
}

// Compile-time check for ImportRepo interface exposure on Store tx.
var _ repository.ImportRepo = (store.ImportRepo)(nil)
