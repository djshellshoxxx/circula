package verifyevidence_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
	"github.com/djshellshoxxx/circula/internal/repository"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
	_ "modernc.org/sqlite"
)

type richDBFixture struct {
	dbPath  string
	net1ID  string
	net1Sl  string
	net2ID  string
	tx1ID   string
	tx2ID   string
	txFull  string
	acctAID string
	acctBID string
	net2Tx  string
	net2Acc string
}

func buildRichCirculaDB(t *testing.T) richDBFixture {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "circula-rich.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	clk := &tu.Clock{}
	clk.Advance(time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC).Sub(time.Time{}))
	ids := &tu.IDs{}
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   ids,
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("service.New: %v", err)
	}

	var keySeq int
	nextKey := func() string {
		keySeq++
		return "diff-key-" + string(rune('a'+keySeq/26)) + string(rune('a'+keySeq%26))
	}
	regPerson := func(login string) domain.Actor {
		p, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: login, Password: "correct horse battery"})
		if err != nil {
			t.Fatalf("RegisterPerson(%s): %v", login, err)
		}
		return domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	}
	inviteMember := func(adm domain.Actor, netID, login string) (domain.Actor, *domain.Member) {
		a := regPerson(login)
		tok, _, err := svc.CreateInvitation(ctx, adm, netID, service.InviteInput{})
		if err != nil {
			t.Fatalf("CreateInvitation: %v", err)
		}
		m, err := svc.RedeemInvitation(ctx, a, tok, login)
		if err != nil {
			t.Fatalf("RedeemInvitation: %v", err)
		}
		return a, m
	}
	trade := func(netID string, payer, payee domain.Actor, payeeM *domain.Member, amt int64) *domain.Transaction {
		prop, err := svc.ProposeTransaction(ctx, payer, netID, service.ProposeInput{
			CounterpartyID: payeeM.ID, Direction: service.ProposerPays, Amount: amt, IdempotencyKey: nextKey(),
		})
		if err != nil {
			t.Fatalf("ProposeTransaction: %v", err)
		}
		done, err := svc.AcceptTransaction(ctx, payee, netID, service.TxRef{TxID: prop.ID, IdempotencyKey: nextKey()})
		if err != nil {
			t.Fatalf("AcceptTransaction: %v", err)
		}
		return done
	}

	admin1 := regPerson("admin1@example.org")
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 50000
	pol.DualControlThreshold = 500
	pol.ResponsePeriodDays = 0
	net1, _, err := svc.CreateNetwork(ctx, admin1, service.CreateNetworkInput{
		Name: "Primary Net", Slug: "primary-net", Policy: &pol, CreatorDisplayName: "Founder",
	})
	if err != nil {
		t.Fatalf("CreateNetwork net1: %v", err)
	}
	net1, err = svc.ActivateNetwork(ctx, admin1, net1.ID)
	if err != nil {
		t.Fatalf("ActivateNetwork net1: %v", err)
	}

	admin2, admin2M := inviteMember(admin1, net1.ID, "admin2@example.org")
	if err := svc.AssignRole(ctx, admin1, net1.ID, admin2M.ID, domain.RoleAdmin); err != nil {
		t.Fatalf("AssignRole admin2: %v", err)
	}
	reviewer, reviewerM := inviteMember(admin1, net1.ID, "reviewer@example.org")
	if err := svc.AssignRole(ctx, admin1, net1.ID, reviewerM.ID, domain.RoleReviewer); err != nil {
		t.Fatalf("AssignRole reviewer: %v", err)
	}
	alice, aliceM := inviteMember(admin1, net1.ID, "alice@example.org")
	bob, bobM := inviteMember(admin1, net1.ID, "bob@example.org")
	carol, carolM := inviteMember(admin1, net1.ID, "carol@example.org")

	// Advance clock past 24h new-admin approval delay.
	clk.Advance(25 * time.Hour)

	// Multi-party trades.
	tx1 := trade(net1.ID, alice, bob, bobM, 2500)
	tx2 := trade(net1.ID, bob, carol, carolM, 1200)
	txFull := trade(net1.ID, carol, alice, aliceM, 600)

	// Partial reversal on tx1.
	if _, err := svc.ReverseTransaction(ctx, admin1, net1.ID, service.ReverseInput{
		TxID: tx1.ID, Amount: 500, Reason: "partial correction", IdempotencyKey: nextKey(),
	}); err != nil {
		t.Fatalf("partial ReverseTransaction: %v", err)
	}
	// Full reversal on txFull.
	if _, err := svc.ReverseTransaction(ctx, admin1, net1.ID, service.ReverseInput{
		TxID: txFull.ID, Amount: 600, Reason: "full cancellation", IdempotencyKey: nextKey(),
	}); err != nil {
		t.Fatalf("full ReverseTransaction: %v", err)
	}

	// Direct adjustment within dual-control threshold.
	if _, err := svc.CreateAdjustment(ctx, admin1, net1.ID, service.AdjustInput{
		MemberID: aliceM.ID, Amount: 200, Direction: service.AdjustCredit,
		Reason: "direct credit", IdempotencyKey: nextKey(),
	}); err != nil {
		t.Fatalf("CreateAdjustment: %v", err)
	}

	// Dual-control adjustment above threshold proposed by admin2 and approved by founder admin1 (A3-01).
	adjReq, err := svc.CreateAdjustmentRequest(ctx, admin2, net1.ID, service.AdjustInput{
		MemberID: bobM.ID, Amount: 900, Direction: service.AdjustCredit,
		Reason: "dual control grant", IdempotencyKey: nextKey(),
	})
	if err != nil || adjReq.Pending == nil {
		t.Fatalf("CreateAdjustmentRequest: %v %+v", err, adjReq)
	}
	if _, err := svc.ApproveAdjustment(ctx, admin1, net1.ID, adjReq.Pending.ID); err != nil {
		t.Fatalf("ApproveAdjustment: %v", err)
	}

	// Dispute opened by bob on tx2 and resolved cleanly by independent reviewer.
	disp, err := svc.OpenDispute(ctx, bob, net1.ID, service.OpenDisputeInput{
		TxID: tx2.ID, Category: "quality", Statement: "service mismatch", IdempotencyKey: nextKey(),
	})
	if err != nil {
		t.Fatalf("OpenDispute: %v", err)
	}
	if _, err := svc.ResolveDispute(ctx, reviewer, net1.ID, service.ResolveInput{
		DisputeID: disp.ID, Outcome: domain.OutcomePartiallyUpheld, Amount: 300,
		Rationale: "partial credit agreed", IdempotencyKey: nextKey(),
	}); err != nil {
		t.Fatalf("ResolveDispute: %v", err)
	}

	// Policy update v2 by lasting admin1 (increase within dual_control_threshold of 500).
	pol2 := pol
	pol2.DefaultCreditLimit = 50400
	if _, err := svc.UpdatePolicy(ctx, admin1, net1.ID, service.PolicyChange{
		Policy: pol2, Reason: "expand community credit line", IdempotencyKey: nextKey(),
	}); err != nil {
		t.Fatalf("UpdatePolicy: %v", err)
	}

	// Break-glass session opened with distinct second operator and closed cleanly.
	bg, err := svc.OpenBreakGlass(ctx, domain.SystemActor("ops-cli"), service.OpenBreakGlassInput{
		Network: net1.Slug, Operator: "ops-primary@example.test", SecondOperator: "ops-second@example.test",
		Reason: "incident inspection", TTL: time.Hour,
	})
	if err != nil {
		t.Fatalf("OpenBreakGlass: %v", err)
	}
	if _, err := svc.CloseBreakGlass(ctx, domain.SystemActor("ops-cli"), bg.ID, "inspection complete"); err != nil {
		t.Fatalf("CloseBreakGlass: %v", err)
	}

	// Second independent network for cross-network injection testing.
	adminNet2 := regPerson("net2-founder@example.org")
	net2, _, err := svc.CreateNetwork(ctx, adminNet2, service.CreateNetworkInput{
		Name: "Secondary Net", Slug: "secondary-net", Policy: &pol, CreatorDisplayName: "Founder2",
	})
	if err != nil {
		t.Fatalf("CreateNetwork net2: %v", err)
	}
	net2, err = svc.ActivateNetwork(ctx, adminNet2, net2.ID)
	if err != nil {
		t.Fatalf("ActivateNetwork net2: %v", err)
	}
	d1, d1M := inviteMember(adminNet2, net2.ID, "dan@example.org")
	e1, e1M := inviteMember(adminNet2, net2.ID, "erin@example.org")
	net2Tx := trade(net2.ID, d1, e1, e1M, 400)

	// Close store so SQLite checkpoints WAL cleanly into dbPath.
	if err := st.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	return richDBFixture{
		dbPath:  dbPath,
		net1ID:  net1.ID,
		net1Sl:  net1.Slug,
		net2ID:  net2.ID,
		tx1ID:   tx1.ID,
		tx2ID:   tx2.ID,
		txFull:  txFull.ID,
		acctAID: aliceM.AccountID,
		acctBID: bobM.AccountID,
		net2Tx:  net2Tx.ID,
		net2Acc: d1M.AccountID,
	}
}

func cloneFile(t *testing.T, src string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), filepath.Base(src))
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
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
	return dst
}

func sha256File(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func tamperSQLite(t *testing.T, dbPath string, stmts ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open tamper sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatalf("disable foreign_keys: %v", err)
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("tamper SQL %q failed: %v", s, err)
		}
	}
	// Ensure clean checkpoint into main db file.
	_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
}

func runLiveIntegrityCheck(t *testing.T, dbPath, netID string) (*integrity.Report, *integrity.StructuredReport) {
	t.Helper()
	liveCopy := cloneFile(t, dbPath)
	ctx := context.Background()
	st, err := store.Open(ctx, liveCopy)
	if err != nil {
		t.Fatalf("live store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	var rep *integrity.Report
	var srep *integrity.StructuredReport
	if err := st.View(ctx, func(tx repository.Tx) error {
		var err error
		rep, err = integrity.CheckLedger(tx, netID, integrity.Options{})
		if err != nil {
			return err
		}
		srep, err = integrity.CheckLedgerStructured(tx, netID, integrity.Options{})
		return err
	}); err != nil {
		t.Fatalf("live integrity check: %v", err)
	}
	return rep, srep
}

func hasStructuredClass(rep *integrity.StructuredReport, want integrity.FailureClass) bool {
	for _, f := range rep.StructuredFindings {
		if f.Class == want {
			return true
		}
	}
	return false
}

func TestDifferentialOracleLiveVsOfflineSQLite(t *testing.T) {
	sch := compileVerificationResultSchema(t)
	fx := buildRichCirculaDB(t)

	// Scenario 1: Clean DB — both live and offline pass, DB SHA-256 unchanged,
	// AdminTransitionEvidence passes, and StateCommitment builds cleanly.
	t.Run("01_clean_db_and_readonly_non_mutation", func(t *testing.T) {
		cleanCopy := cloneFile(t, fx.dbPath)
		beforeHash := sha256File(t, cleanCopy)

		data, err := verifyevidence.LoadSQLiteSnapshot(cleanCopy, fx.net1ID)
		if err != nil {
			t.Fatalf("LoadSQLiteSnapshot clean: %v", err)
		}
		afterLoadHash := sha256File(t, cleanCopy)
		if beforeHash != afterLoadHash {
			t.Fatalf("LoadSQLiteSnapshot mutated DB file: %s -> %s", beforeHash, afterLoadHash)
		}
		if len(data.DBID) != 16 {
			t.Fatalf("expected 16-hex DBID, got %q", data.DBID)
		}
		if _, err := statecommit.BuildStateCommitment(data.StateInput); err != nil {
			t.Fatalf("BuildStateCommitment from real DB snapshot failed: %v", err)
		}

		offRes, commitment := verifyevidence.VerifySQLiteSnapshotDetailed(cleanCopy, verifyevidence.SQLiteVerifyOptions{
			NetworkID:      fx.net1ID,
			CheckAdmin:     true,
			EmitCommitment: true,
		})
		assertSchemaValidResult(t, sch, "clean-db", offRes)
		afterVerifyHash := sha256File(t, cleanCopy)
		if beforeHash != afterVerifyHash {
			t.Fatalf("VerifySQLiteSnapshot mutated DB file: %s -> %s", beforeHash, afterVerifyHash)
		}
		if !offRes.OK {
			t.Fatalf("offline clean DB failed: %+v", offRes.Failures)
		}
		if offRes.GuaranteeLevel != verifyevidence.GuaranteeSelfConsistentOnly {
			t.Fatalf("guarantee_level = %q, want self_consistent_only", offRes.GuaranteeLevel)
		}
		if commitment == nil || len(commitment.CommitmentHash) != 64 {
			t.Fatalf("expected valid StateCommitment, got %+v", commitment)
		}
		if !strings.Contains(strings.Join(offRes.TrustAssumptions, "\n"), verifyevidence.WarnLocalHashChainOnly) {
			t.Errorf("missing WarnLocalHashChainOnly in TrustAssumptions")
		}

		liveRep, liveStruct := runLiveIntegrityCheck(t, cleanCopy, fx.net1ID)
		if len(liveRep.Findings) != 0 || len(liveStruct.StructuredFindings) != 0 {
			t.Fatalf("live CheckLedger clean DB had findings: %v", liveRep.Findings)
		}

		// Verify safety guards: symlink and missing file rejected without creating any file.
		sym := filepath.Join(t.TempDir(), "sym.db")
		if err := os.Symlink(cleanCopy, sym); err != nil {
			t.Fatal(err)
		}
		if _, err := verifyevidence.LoadSQLiteSnapshot(sym, fx.net1ID); err == nil {
			t.Fatal("expected symlink DB to be rejected")
		}
		missing := filepath.Join(t.TempDir(), "does-not-exist.db")
		if _, err := verifyevidence.LoadSQLiteSnapshot(missing, fx.net1ID); err == nil {
			t.Fatal("expected missing DB to be rejected")
		}
		if _, statErr := os.Stat(missing); !os.IsNotExist(statErr) {
			t.Fatalf("LoadSQLiteSnapshot must NEVER create missing DB file, statErr=%v", statErr)
		}
	})

	// Scenario 2: Tampered cached balance (accounts.balance).
	t.Run("02_tampered_cached_balance", func(t *testing.T) {
		c := cloneFile(t, fx.dbPath)
		tamperSQLite(t, c, `UPDATE accounts SET balance = balance + 777 WHERE id = '`+fx.acctAID+`'`)
		off := verifyevidence.VerifySQLiteSnapshot(c, verifyevidence.SQLiteVerifyOptions{NetworkID: fx.net1ID})
		assertSchemaValidResult(t, sch, "tampered-balance", off)
		liveRep, liveStruct := runLiveIntegrityCheck(t, c, fx.net1ID)
		if off.OK || off.FailureSummary[verifyevidence.ErrBalanceMismatch] == 0 {
			t.Fatalf("offline missed balance tamper: %+v", off)
		}
		if len(liveRep.Findings) == 0 || !hasStructuredClass(liveStruct, integrity.FailureLedgerBalanceMismatch) {
			t.Fatalf("live missed balance tamper: %+v", liveStruct.StructuredFindings)
		}
	})

	// Scenario 3: Deleted ledger entry (after dropping trigger on test copy).
	t.Run("03_deleted_ledger_entry", func(t *testing.T) {
		c := cloneFile(t, fx.dbPath)
		tamperSQLite(t, c,
			`DROP TRIGGER entries_no_delete`,
			`DELETE FROM entries WHERE tx_id = '`+fx.tx1ID+`' AND amount < 0`,
		)
		off := verifyevidence.VerifySQLiteSnapshot(c, verifyevidence.SQLiteVerifyOptions{NetworkID: fx.net1ID})
		assertSchemaValidResult(t, sch, "deleted-entry", off)
		liveRep, liveStruct := runLiveIntegrityCheck(t, c, fx.net1ID)
		if off.OK || off.FailureSummary[verifyevidence.ErrDoubleEntryViolation] == 0 || off.FailureSummary[verifyevidence.ErrConservationViolation] == 0 {
			t.Fatalf("offline missed deleted entry: %+v", off)
		}
		if len(liveRep.Findings) == 0 || !hasStructuredClass(liveStruct, integrity.FailureLedgerDoubleEntryViolation) {
			t.Fatalf("live missed deleted entry: %+v", liveStruct.StructuredFindings)
		}
	})

	// Scenario 4: Cross-network entry injection.
	t.Run("04_cross_network_entry_injection", func(t *testing.T) {
		c := cloneFile(t, fx.dbPath)
		tamperSQLite(t, c,
			`DROP TRIGGER entries_only_for_open_tx`,
			`INSERT INTO entries(id, network_id, tx_id, account_id, amount, ledger_seq, posted_at)
			 VALUES ('ent-cross-inject', '`+fx.net1ID+`', '`+fx.net2Tx+`', '`+fx.acctAID+`', 123, 1, 1772366400000)`,
		)
		off := verifyevidence.VerifySQLiteSnapshot(c, verifyevidence.SQLiteVerifyOptions{NetworkID: fx.net1ID})
		assertSchemaValidResult(t, sch, "cross-net-inject", off)
		liveRep, liveStruct := runLiveIntegrityCheck(t, c, fx.net1ID)
		if off.OK || off.FailureSummary[verifyevidence.ErrDoubleEntryViolation] == 0 || off.FailureSummary[verifyevidence.ErrConservationViolation] == 0 {
			t.Fatalf("offline missed cross-network entry injection: %+v", off)
		}
		if len(liveRep.Findings) == 0 || !hasStructuredClass(liveStruct, integrity.FailureLedgerDoubleEntryViolation) {
			t.Fatalf("live missed cross-network entry injection: %+v", liveStruct.StructuredFindings)
		}

		// Reverse cross-network direction: entry carries net2's network_id while targeting net1's tx and net2's account!
		c2 := cloneFile(t, fx.dbPath)
		tamperSQLite(t, c2,
			`DROP TRIGGER entries_only_for_open_tx`,
			`INSERT INTO entries(id, network_id, tx_id, account_id, amount, ledger_seq, posted_at)
			 VALUES ('ent-cross-rev', '`+fx.net2ID+`', '`+fx.tx1ID+`', '`+fx.net2Acc+`', 50, 1, 1772366400000)`,
		)
		off2 := verifyevidence.VerifySQLiteSnapshot(c2, verifyevidence.SQLiteVerifyOptions{NetworkID: fx.net1ID})
		assertSchemaValidResult(t, sch, "cross-net-reverse", off2)
		if off2.OK || off2.FailureSummary[verifyevidence.ErrInputInvalid] == 0 {
			t.Fatalf("offline missed reverse cross-network entry injection: %+v", off2)
		}
	})

	// Scenario 5: Swapped entry leg amount.
	t.Run("05_swapped_entry_leg_amount", func(t *testing.T) {
		c := cloneFile(t, fx.dbPath)
		tamperSQLite(t, c,
			`DROP TRIGGER entries_no_update`,
			`UPDATE entries SET amount = -amount WHERE tx_id = '`+fx.tx1ID+`'`,
		)
		off := verifyevidence.VerifySQLiteSnapshot(c, verifyevidence.SQLiteVerifyOptions{NetworkID: fx.net1ID})
		assertSchemaValidResult(t, sch, "swapped-legs", off)
		liveRep, liveStruct := runLiveIntegrityCheck(t, c, fx.net1ID)
		if off.OK || off.FailureSummary[verifyevidence.ErrDoubleEntryViolation] == 0 {
			t.Fatalf("offline missed swapped entry leg amount: %+v", off)
		}
		if len(liveRep.Findings) == 0 || !hasStructuredClass(liveStruct, integrity.FailureLedgerDoubleEntryViolation) {
			t.Fatalf("live missed swapped entry leg amount: %+v", liveStruct.StructuredFindings)
		}
	})

	// Scenario 6: Altered posting_credit_checks witness (balance_before & effective_limit).
	t.Run("06_altered_credit_witness", func(t *testing.T) {
		c := cloneFile(t, fx.dbPath)
		tamperSQLite(t, c,
			`DROP TRIGGER posting_credit_checks_no_update`,
			`UPDATE posting_credit_checks SET balance_before = 12345, effective_limit = 99999
			 WHERE entry_id IN (SELECT id FROM entries WHERE tx_id = '`+fx.tx1ID+`' AND amount < 0)`,
		)
		off := verifyevidence.VerifySQLiteSnapshot(c, verifyevidence.SQLiteVerifyOptions{NetworkID: fx.net1ID})
		assertSchemaValidResult(t, sch, "altered-witness", off)
		liveRep, liveStruct := runLiveIntegrityCheck(t, c, fx.net1ID)
		if off.OK || off.FailureSummary[verifyevidence.ErrCreditWitnessInvalid] == 0 {
			t.Fatalf("offline missed altered credit witness: %+v", off)
		}
		if len(liveRep.Findings) == 0 || !hasStructuredClass(liveStruct, integrity.FailureLedgerCreditWitnessInvalid) {
			t.Fatalf("live missed altered credit witness: %+v", liveStruct.StructuredFindings)
		}
	})

	// Scenario 7: Tampered reversed_total / status='reversed' mismatch.
	t.Run("07_tampered_reversed_total_and_status", func(t *testing.T) {
		c := cloneFile(t, fx.dbPath)
		tamperSQLite(t, c,
			`DROP TRIGGER tx_status_flow`,
			`UPDATE transactions SET reversed_total = 100, status = 'completed' WHERE id = '`+fx.txFull+`'`,
		)
		off := verifyevidence.VerifySQLiteSnapshot(c, verifyevidence.SQLiteVerifyOptions{NetworkID: fx.net1ID})
		assertSchemaValidResult(t, sch, "tampered-reversal", off)
		liveRep, liveStruct := runLiveIntegrityCheck(t, c, fx.net1ID)
		if off.OK || off.FailureSummary[verifyevidence.ErrReversalMismatch] == 0 {
			t.Fatalf("offline missed reversal mismatch: %+v", off)
		}
		if len(liveRep.Findings) == 0 || !hasStructuredClass(liveStruct, integrity.FailureLedgerReversalMismatch) {
			t.Fatalf("live missed reversal mismatch: %+v", liveStruct.StructuredFindings)
		}
	})

	// Scenario 8: Truncated audit tail (mismatch vs audit_heads).
	t.Run("08_truncated_audit_tail", func(t *testing.T) {
		c := cloneFile(t, fx.dbPath)
		tamperSQLite(t, c,
			`DROP TRIGGER audit_no_delete`,
			`DROP TRIGGER audit_subjects_no_delete`,
			`DELETE FROM audit_subjects WHERE audit_id IN (SELECT id FROM audit_events WHERE network_id = '`+fx.net1ID+`' AND seq = (SELECT MAX(seq) FROM audit_events WHERE network_id = '`+fx.net1ID+`'))`,
			`DELETE FROM audit_events WHERE network_id = '`+fx.net1ID+`' AND seq = (SELECT MAX(seq) FROM audit_events WHERE network_id = '`+fx.net1ID+`')`,
		)
		off := verifyevidence.VerifySQLiteSnapshot(c, verifyevidence.SQLiteVerifyOptions{NetworkID: fx.net1ID})
		assertSchemaValidResult(t, sch, "truncated-audit-tail", off)
		liveRep, liveStruct := runLiveIntegrityCheck(t, c, fx.net1ID)
		if off.OK || off.FailureSummary[verifyevidence.ErrAuditHeadMismatch] == 0 {
			t.Fatalf("offline missed truncated audit tail: %+v", off)
		}
		if len(liveRep.Findings) == 0 || !hasStructuredClass(liveStruct, integrity.FailureAuditHeadMismatch) {
			t.Fatalf("live missed truncated audit tail: %+v", liveStruct.StructuredFindings)
		}
	})

	// Scenario 9: Altered audit_events content row (AuditHash mismatch).
	t.Run("09_altered_audit_event_content", func(t *testing.T) {
		c := cloneFile(t, fx.dbPath)
		tamperSQLite(t, c,
			`DROP TRIGGER audit_no_update`,
			`UPDATE audit_events SET reason = 'silently rewritten reason' WHERE network_id = '`+fx.net1ID+`' AND seq = 1`,
		)
		off := verifyevidence.VerifySQLiteSnapshot(c, verifyevidence.SQLiteVerifyOptions{NetworkID: fx.net1ID})
		assertSchemaValidResult(t, sch, "altered-audit-content", off)
		liveRep, liveStruct := runLiveIntegrityCheck(t, c, fx.net1ID)
		if off.OK || off.FailureSummary[verifyevidence.ErrAuditHashMismatch] == 0 {
			t.Fatalf("offline missed altered audit content: %+v", off)
		}
		if len(liveRep.Findings) == 0 || !hasStructuredClass(liveStruct, integrity.FailureAuditHashMismatch) {
			t.Fatalf("live missed altered audit content: %+v", liveStruct.StructuredFindings)
		}
	})

	// Scenario 10: Tampered audit_heads hash.
	t.Run("10_tampered_audit_heads_hash", func(t *testing.T) {
		c := cloneFile(t, fx.dbPath)
		tamperSQLite(t, c,
			`DROP TRIGGER audit_heads_only_advance`,
			`UPDATE audit_heads SET hash = '`+strings.Repeat("f", 64)+`' WHERE network_id = '`+fx.net1ID+`'`,
		)
		off := verifyevidence.VerifySQLiteSnapshot(c, verifyevidence.SQLiteVerifyOptions{NetworkID: fx.net1ID})
		assertSchemaValidResult(t, sch, "tampered-audit-head", off)
		liveRep, liveStruct := runLiveIntegrityCheck(t, c, fx.net1ID)
		if off.OK || off.FailureSummary[verifyevidence.ErrAuditHeadMismatch] == 0 {
			t.Fatalf("offline missed tampered audit_heads hash: %+v", off)
		}
		if len(liveRep.Findings) == 0 || !hasStructuredClass(liveStruct, integrity.FailureAuditHeadMismatch) {
			t.Fatalf("live missed tampered audit_heads hash: %+v", liveStruct.StructuredFindings)
		}
	})

	// Scenario 11: Tampered networks.ledger_seq lower than MAX(entries.ledger_seq).
	// Differential oracle finding: offline verifier catches E_LEDGER_SEQ_VIOLATION
	// whereas live CheckLedger does not compare networks.ledger_seq vs MAX(entries.ledger_seq)!
	t.Run("11_tampered_network_ledger_seq_caught_by_offline", func(t *testing.T) {
		c := cloneFile(t, fx.dbPath)
		tamperSQLite(t, c, `UPDATE networks SET ledger_seq = 1 WHERE id = '`+fx.net1ID+`'`)
		off := verifyevidence.VerifySQLiteSnapshot(c, verifyevidence.SQLiteVerifyOptions{NetworkID: fx.net1ID})
		assertSchemaValidResult(t, sch, "tampered-network-ledger-seq", off)
		if off.OK || off.FailureSummary[verifyevidence.ErrLedgerSeqViolation] == 0 {
			t.Fatalf("offline verifier must catch networks.ledger_seq < MAX(entries.ledger_seq), got %+v", off)
		}
		liveRep, _ := runLiveIntegrityCheck(t, c, fx.net1ID)
		t.Logf("differential finding: live CheckLedger findings=%d (does not cross-check networks.ledger_seq against MAX(entries.ledger_seq)), offline E_LEDGER_SEQ_VIOLATION=%d",
			len(liveRep.Findings), off.FailureSummary[verifyevidence.ErrLedgerSeqViolation])
	})

	// Scenario 12: External Ed25519 2-of-3 quorum checkpoint (valid growth vs rollback vs equivocation) + keyed anchor v2.
	t.Run("12_external_quorum_checkpoints_and_keyed_anchor_v2", func(t *testing.T) {
		cleanCopy := cloneFile(t, fx.dbPath)
		data, err := verifyevidence.LoadSQLiteSnapshot(cleanCopy, fx.net1ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(data.Snapshot.AuditEvents) < 3 {
			t.Fatalf("expected >= 3 audit events, got %d", len(data.Snapshot.AuditEvents))
		}
		earlierEv := data.Snapshot.AuditEvents[1]
		latestEv := data.Snapshot.AuditEvents[len(data.Snapshot.AuditEvents)-1]

		s1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(exportSeed(0x61), "w-alpha")
		defer s1.Close()
		s2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(exportSeed(0x62), "w-beta")
		defer s2.Close()
		s3, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(exportSeed(0x63), "w-gamma")
		defer s3.Close()

		quorumV, err := verifyevidence.NewQuorumCheckpointVerifier(2, map[string]string{
			s1.SignerID(): s1.PublicKey().Hex(),
			s2.SignerID(): s2.PublicKey().Hex(),
			s3.SignerID(): s3.PublicKey().Hex(),
		})
		if err != nil {
			t.Fatal(err)
		}

		signQuorum := func(p statecommit.CheckpointPayload) verifyevidence.CheckpointObservation {
			sig1, err := s1.SignCheckpoint(p)
			if err != nil {
				t.Fatal(err)
			}
			sig2, err := s2.SignCheckpoint(p)
			if err != nil {
				t.Fatal(err)
			}
			return verifyevidence.CheckpointObservation{
				Source: "witness-quorum",
				Payload: verifyevidence.CheckpointPayload{
					NetworkID:   p.NetworkID,
					AuditSeq:    p.AuditSeq,
					AuditHash:   p.AuditHash,
					LedgerSeq:   p.LedgerSeq,
					BackupSeq:   p.BackupSeq,
					CreatedAtMs: p.CreatedAtMs,
				},
				Attestations: []verifyevidence.CheckpointAttestation{
					{SignerID: sig1.SignerID, SignatureHex: sig1.SignatureHex},
					{SignerID: sig2.SignerID, SignatureHex: sig2.SignatureHex},
				},
			}
		}

		// 12a. Valid growth (quorum attested earlier point -> DB has legitimately grown past it).
		growthObs := signQuorum(statecommit.CheckpointPayload{
			NetworkID:   fx.net1ID,
			AuditSeq:    earlierEv.Seq,
			AuditHash:   earlierEv.Hash,
			LedgerSeq:   0,
			BackupSeq:   1,
			CreatedAtMs: 1772370000000,
		})
		growthRes := verifyevidence.VerifySQLiteSnapshot(cleanCopy, verifyevidence.SQLiteVerifyOptions{
			NetworkID:   fx.net1ID,
			Checkpoints: []verifyevidence.CheckpointObservation{growthObs},
			SigVerifier: quorumV,
		})
		assertSchemaValidResult(t, sch, "sqlite-quorum-growth", growthRes)
		if !growthRes.OK || growthRes.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
			t.Fatalf("expected GuaranteeQuorumAttested on valid growth, got ok=%v level=%s failures=%+v",
				growthRes.OK, growthRes.GuaranteeLevel, growthRes.Failures)
		}

		// 12b. Rollback (quorum attested higher audit_seq than present in DB).
		rollbackObs := signQuorum(statecommit.CheckpointPayload{
			NetworkID:   fx.net1ID,
			AuditSeq:    latestEv.Seq + 5,
			AuditHash:   strings.Repeat("b", 64),
			LedgerSeq:   data.Snapshot.NetworkLedgerSeq + 2,
			BackupSeq:   2,
			CreatedAtMs: 1772470000000,
		})
		rbRes := verifyevidence.VerifySQLiteSnapshot(cleanCopy, verifyevidence.SQLiteVerifyOptions{
			NetworkID:   fx.net1ID,
			Checkpoints: []verifyevidence.CheckpointObservation{rollbackObs},
			SigVerifier: quorumV,
		})
		assertSchemaValidResult(t, sch, "sqlite-quorum-rollback", rbRes)
		if rbRes.OK || rbRes.FailureSummary[verifyevidence.ErrRollbackDetected] == 0 {
			t.Fatalf("expected E_ROLLBACK_DETECTED on rolled-back DB, got %+v", rbRes)
		}

		// 12c. Equivocation (quorum attested different audit_hash at latestEv.Seq).
		equivObs := signQuorum(statecommit.CheckpointPayload{
			NetworkID:   fx.net1ID,
			AuditSeq:    latestEv.Seq,
			AuditHash:   strings.Repeat("d", 64),
			LedgerSeq:   data.Snapshot.NetworkLedgerSeq,
			BackupSeq:   2,
			CreatedAtMs: 1772470000000,
		})
		eqRes := verifyevidence.VerifySQLiteSnapshot(cleanCopy, verifyevidence.SQLiteVerifyOptions{
			NetworkID:   fx.net1ID,
			Checkpoints: []verifyevidence.CheckpointObservation{equivObs},
			SigVerifier: quorumV,
		})
		assertSchemaValidResult(t, sch, "sqlite-quorum-equivocation", eqRes)
		if eqRes.OK || eqRes.FailureSummary[verifyevidence.ErrEquivocationDetected] == 0 {
			t.Fatalf("expected E_EQUIVOCATION_DETECTED on split-view DB, got %+v", eqRes)
		}

		// 12d. Valid keyed audit-anchor v2 covering both platform and net1.
		var platSeq int64
		var platHash string
		for _, ev := range data.AllAuditEvents {
			if ev.NetworkID == "" && ev.Seq > platSeq {
				platSeq = ev.Seq
				platHash = ev.Hash
			}
		}
		hmacMaterial := []byte("synthetic-sqlite-anchor-hmac-material")
		anchor := verifyevidence.AuditAnchorV2{
			Version:   2,
			CreatedAt: "2026-03-02T15:00:00Z",
			DBID:      data.DBID,
			Networks: []verifyevidence.AnchorNetwork{
				{NetworkID: fx.net1ID, Slug: fx.net1Sl, Seq: latestEv.Seq, Hash: latestEv.Hash},
			},
			Platform: &verifyevidence.AnchorCheckpoint{Seq: platSeq, Hash: platHash},
		}
		mac, err := verifyevidence.ComputeAnchorMAC(anchor, hmacMaterial)
		if err != nil {
			t.Fatal(err)
		}
		anchor.MAC = mac
		anchorRaw, _ := json.Marshal(anchor)
		ancRes := verifyevidence.VerifySQLiteSnapshot(cleanCopy, verifyevidence.SQLiteVerifyOptions{
			NetworkID:     fx.net1ID,
			AnchorJSON:    anchorRaw,
			AnchorHMACKey: hmacMaterial,
		})
		assertSchemaValidResult(t, sch, "sqlite-keyed-anchor", ancRes)
		if !ancRes.OK || ancRes.GuaranteeLevel != verifyevidence.GuaranteeHMACAnchored {
			t.Fatalf("expected GuaranteeHMACAnchored on valid anchor, got ok=%v level=%s failures=%+v",
				ancRes.OK, ancRes.GuaranteeLevel, ancRes.Failures)
		}
	})
}
