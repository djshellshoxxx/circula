package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
	"github.com/djshellshoxxx/circula/internal/store"
)

func execTamperSQL(t *testing.T, st *store.SQLite, stmts ...string) {
	t.Helper()
	db := st.DB()
	if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatalf("disable FKs: %v", err)
	}
	defer func() {
		_, _ = db.Exec(`PRAGMA foreign_keys = ON`)
	}()
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("tamper SQL %q: %v", q, err)
		}
	}
}

func seedTwoNetworks(t *testing.T, st *store.SQLite) {
	t.Helper()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	err := st.Update(context.Background(), func(tx store.Tx) error {
		for _, p := range []string{"p1", "p2", "p3"} {
			if err := tx.InsertPerson(&domain.Person{ID: p, Login: p + "@example.test", CreatedAt: now}, "h"); err != nil {
				return err
			}
		}
		for _, net := range []struct{ id, slug string }{{"n1", "net-one"}, {"n2", "net-two"}} {
			if err := tx.InsertNetwork(&domain.Network{ID: net.id, Name: net.slug, Slug: net.slug, Status: domain.NetworkActive, CreatedAt: now}); err != nil {
				return err
			}
			if err := tx.AppendPolicy(net.id, 1, domain.DefaultPolicy(), "", "", now); err != nil {
				return err
			}
			if err := tx.InsertAccount(&domain.Account{ID: "sys-" + net.id, NetworkID: net.id, IsSystem: true}); err != nil {
				return err
			}
			for _, p := range []string{"p1", "p2", "p3"} {
				mid := "m-" + net.id + "-" + p
				if err := tx.InsertMember(&domain.Member{
					ID: mid, NetworkID: net.id, PersonID: p, DisplayName: p,
					Status: domain.MemberActive, JoinMethod: "invite", JoinedAt: now,
				}); err != nil {
					return err
				}
				aid := "a-" + net.id + "-" + p
				if err := tx.InsertAccount(&domain.Account{ID: aid, NetworkID: net.id, MemberID: mid}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func postTradeWithSeq(t *testing.T, st *store.SQLite, netID, txID, payer, payee string, amount, seq int64) {
	t.Helper()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	exp := now.Add(time.Hour)
	err := st.Update(context.Background(), func(tx store.Tx) error {
		tr := &domain.Transaction{
			ID: txID, NetworkID: netID, Kind: domain.KindTrade,
			PayerAccountID: payer, PayeeAccountID: payee, Amount: amount,
			ProposedAt: now, ExpiresAt: &exp,
		}
		if err := tx.InsertTransaction(tr); err != nil {
			return err
		}
		if err := tx.InsertEntry(&domain.Entry{ID: txID + "-d", NetworkID: netID, TxID: txID, AccountID: payer, Amount: -amount, LedgerSeq: seq, PostedAt: now}); err != nil {
			return err
		}
		if err := tx.InsertEntry(&domain.Entry{ID: txID + "-c", NetworkID: netID, TxID: txID, AccountID: payee, Amount: amount, LedgerSeq: seq, PostedAt: now}); err != nil {
			return err
		}
		if err := tx.AddBalance(netID, payer, -amount); err != nil {
			return err
		}
		if err := tx.AddBalance(netID, payee, amount); err != nil {
			return err
		}
		tr.Status = domain.TxCompleted
		tr.CompletedAt = &now
		tr.LedgerSeq = seq
		deadline := now.Add(30 * 24 * time.Hour)
		tr.DisputeDeadlineAt = &deadline
		tr.DisputePolicyVersion = 1
		return tx.UpdateTransaction(tr)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestHardeningBalanceMismatchesCrossNetworkIsolation(t *testing.T) {
	st := openStore(t)
	seedTwoNetworks(t, st)
	postTradeWithSeq(t, st, "n1", "t1", "a-n1-p1", "a-n1-p2", 100, 1)

	// Tamper: alter a-n1-p1 cached balance to -200, then inject a forged entry
	// in network n2 targeting a-n1-p1 for -100 to try to mask the mismatch,
	// plus a cross-network entry in n2 referencing n1's transaction t1.
	execTamperSQL(t, st,
		`DROP TRIGGER entries_only_for_open_tx`,
		`UPDATE accounts SET balance = -200 WHERE id = 'a-n1-p1'`,
		`INSERT INTO entries(id,network_id,tx_id,account_id,amount,ledger_seq,posted_at) VALUES
			('forged-xnet','n2','tx-xnet','a-n1-p1',-100,1,1000),
			('forged-xnet-tx','n2','t1','a-n2-p3',50,1,1000)`,
	)

	err := st.View(context.Background(), func(tx store.Tx) error {
		mm, err := tx.BalanceMismatches("n1")
		if err != nil {
			return err
		}
		if len(mm) != 1 || mm[0].AccountID != "a-n1-p1" || mm[0].Cached != -200 || mm[0].Summed != -100 {
			t.Fatalf("BalanceMismatches(n1) = %+v, want a-n1-p1 cached=-200 summed=-100", mm)
		}
		// In n1, t1's own two entries are unaffected by n2's forged-xnet-tx.
		probs1, err := tx.TxProblems("n1")
		if err != nil {
			return err
		}
		if len(probs1) != 0 {
			t.Fatalf("TxProblems(n1) = %v, want 0 (n2 entry must not bleed into n1)", probs1)
		}
		// In n2, both forged entries reference missing transactions in n2 -> caught by TxProblems(n2).
		probs2, err := tx.TxProblems("n2")
		if err != nil {
			return err
		}
		joined := strings.Join(probs2, "\n")
		if len(probs2) != 2 || !strings.Contains(joined, "forged-xnet") || !strings.Contains(joined, "forged-xnet-tx") {
			t.Fatalf("TxProblems(n2) = %v, want 2 orphan entry findings", probs2)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestHardeningBalanceMismatchesOverflowFallback(t *testing.T) {
	st := openStore(t)
	seedTwoNetworks(t, st)

	const b = domain.MaxBalance // 2^62; two positive +2^62 entries sum to 2^63 -> SQLite SUM integer overflow
	execTamperSQL(t, st,
		`DROP TRIGGER entries_only_for_open_tx`,
		`INSERT INTO entries(id,network_id,tx_id,account_id,amount,ledger_seq,posted_at) VALUES
			('ov-1','n1','tx-ov-1','a-n1-p1',4611686018427387904,1,1000),
			('ov-2','n1','tx-ov-2','a-n1-p1',4611686018427387904,2,1000),
			('ov-3','n1','tx-ov-3','a-n1-p1',-4611686018427387904,3,1000)`,
		`UPDATE accounts SET balance = 4611686018427387904 WHERE id = 'a-n1-p1'`,
	)

	// Exact sum is +2^62, matching cached balance despite intermediate SQL SUM overflow.
	if err := st.View(context.Background(), func(tx store.Tx) error {
		mm, err := tx.BalanceMismatches("n1")
		if err != nil {
			return err
		}
		if len(mm) != 0 {
			t.Fatalf("expected 0 mismatches when exact big.Int sum cancels to +2^62, got %+v", mm)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Now tamper cached balance by -1 -> must detect mismatch cleanly via big.Int fallback.
	execTamperSQL(t, st, `UPDATE accounts SET balance = 4611686018427387903 WHERE id = 'a-n1-p1'`)
	if err := st.View(context.Background(), func(tx store.Tx) error {
		mm, err := tx.BalanceMismatches("n1")
		if err != nil {
			return err
		}
		if len(mm) != 1 || mm[0].AccountID != "a-n1-p1" || mm[0].Cached != b-1 || mm[0].Summed != b {
			t.Fatalf("BalanceMismatches after tamper = %+v, want cached=%d summed=%d", mm, b-1, b)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestHardeningTxProblemsLegsSeqOverflowAndOrphans(t *testing.T) {
	t.Run("wrong_leg_amounts_still_summing_to_zero", func(t *testing.T) {
		st := openStore(t)
		seedTwoNetworks(t, st)
		postTradeWithSeq(t, st, "n1", "t1", "a-n1-p1", "a-n1-p2", 100, 1)

		// Tamper entries to -50/+50 (still 2 entries summing to 0, but wrong vs tx.amount=100).
		execTamperSQL(t, st,
			`DROP TRIGGER entries_no_update`,
			`UPDATE entries SET amount = -50 WHERE id = 't1-d'`,
			`UPDATE entries SET amount = 50 WHERE id = 't1-c'`,
		)
		if err := st.View(context.Background(), func(tx store.Tx) error {
			probs, err := tx.TxProblems("n1")
			if err != nil {
				return err
			}
			if len(probs) != 1 || !strings.Contains(probs[0], "payer/payee legs") {
				t.Fatalf("TxProblems = %v, want payer/payee legs violation", probs)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("swapped_payer_payee_accounts", func(t *testing.T) {
		st := openStore(t)
		seedTwoNetworks(t, st)
		postTradeWithSeq(t, st, "n1", "t1", "a-n1-p1", "a-n1-p2", 100, 1)

		// Tamper entries so payer gets +100 and payee gets -100 (inverted signs).
		execTamperSQL(t, st,
			`DROP TRIGGER entries_no_update`,
			`UPDATE entries SET amount = 100 WHERE id = 't1-d'`,
			`UPDATE entries SET amount = -100 WHERE id = 't1-c'`,
		)
		if err := st.View(context.Background(), func(tx store.Tx) error {
			probs, err := tx.TxProblems("n1")
			if err != nil {
				return err
			}
			if len(probs) != 1 || !strings.Contains(probs[0], "payer/payee legs") {
				t.Fatalf("TxProblems = %v, want payer/payee legs violation", probs)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("mismatched_ledger_seq", func(t *testing.T) {
		st := openStore(t)
		seedTwoNetworks(t, st)
		postTradeWithSeq(t, st, "n1", "t1", "a-n1-p1", "a-n1-p2", 100, 1)

		// Tamper entry ledger_seq to 9 while transaction ledger_seq is 1.
		execTamperSQL(t, st,
			`DROP TRIGGER entries_no_update`,
			`UPDATE entries SET ledger_seq = 9 WHERE id = 't1-d'`,
		)
		if err := st.View(context.Background(), func(tx store.Tx) error {
			probs, err := tx.TxProblems("n1")
			if err != nil {
				return err
			}
			if len(probs) != 1 || !strings.Contains(probs[0], "ledger_seq mismatch") {
				t.Fatalf("TxProblems = %v, want ledger_seq mismatch", probs)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("sql_sum_overflow_fallback", func(t *testing.T) {
		st := openStore(t)
		seedTwoNetworks(t, st)
		postTradeWithSeq(t, st, "n1", "t1", "a-n1-p1", "a-n1-p2", 100, 1)

		// Tamper both entries to +2^62 -> SQL SUM(e.amount) overflows int64!
		execTamperSQL(t, st,
			`DROP TRIGGER entries_no_update`,
			`UPDATE entries SET amount = 4611686018427387904 WHERE tx_id = 't1'`,
		)
		if err := st.View(context.Background(), func(tx store.Tx) error {
			probs, err := tx.TxProblems("n1")
			if err != nil {
				return err
			}
			if len(probs) != 1 || !strings.Contains(probs[0], "9223372036854775808") {
				t.Fatalf("TxProblems overflow = %v, want exact big.Int sum 9223372036854775808", probs)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("orphan_entry_in_network", func(t *testing.T) {
		st := openStore(t)
		seedTwoNetworks(t, st)
		execTamperSQL(t, st,
			`DROP TRIGGER entries_only_for_open_tx`,
			`INSERT INTO entries(id,network_id,tx_id,account_id,amount,ledger_seq,posted_at)
			 VALUES ('e-orphan','n1','tx-ghost','a-n1-p1',-50,1,1000)`,
		)
		if err := st.View(context.Background(), func(tx store.Tx) error {
			probs, err := tx.TxProblems("n1")
			if err != nil {
				return err
			}
			if len(probs) != 1 || !strings.Contains(probs[0], "e-orphan") || !strings.Contains(probs[0], "tx-ghost") {
				t.Fatalf("TxProblems orphan = %v, want e-orphan finding", probs)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestHardeningReversalMismatchesCrossNetworkOverflowAndStatus(t *testing.T) {
	t.Run("cross_network_reversal_ignored", func(t *testing.T) {
		st := openStore(t)
		seedTwoNetworks(t, st)
		postTradeWithSeq(t, st, "n1", "t1", "a-n1-p1", "a-n1-p2", 100, 1)

		// Forge reversed_total=50 in n1 and plant a fake reversal in n2 referencing t1.
		execTamperSQL(t, st,
			`DROP TRIGGER tx_insert_proposed`,
			`UPDATE transactions SET reversed_total = 50 WHERE id = 't1'`,
			`INSERT INTO transactions(id,network_id,kind,status,payer_account_id,payee_account_id,amount,reason,original_tx_id,proposed_at,completed_at,ledger_seq)
			 VALUES ('rev-xnet','n2','reversal','completed','a-n2-p2','a-n2-p1',50,'forged','t1',1000,1000,1)`,
		)
		if err := st.View(context.Background(), func(tx store.Tx) error {
			rev1, err := tx.ReversalMismatches("n1")
			if err != nil {
				return err
			}
			if len(rev1) != 1 || !strings.Contains(rev1[0], "reversed_total 50 but reversals sum to 0") {
				t.Fatalf("ReversalMismatches(n1) = %v, want mismatch showing 0 in n1", rev1)
			}
			rev2, err := tx.ReversalMismatches("n2")
			if err != nil {
				return err
			}
			if len(rev2) != 1 || !strings.Contains(rev2[0], "rev-xnet") {
				t.Fatalf("ReversalMismatches(n2) = %v, want orphan reversal finding for rev-xnet", rev2)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("status_reversed_mismatch_partial_and_full", func(t *testing.T) {
		st := openStore(t)
		seedTwoNetworks(t, st)
		postTradeWithSeq(t, st, "n1", "t-part", "a-n1-p1", "a-n1-p2", 100, 1)
		postTradeWithSeq(t, st, "n1", "t-full", "a-n1-p1", "a-n1-p2", 100, 2)

		// Case 1: t-part has status='reversed' with reversed_total=40 (< 100).
		// Case 2: t-full has status='completed' with reversed_total=100 (== 100).
		execTamperSQL(t, st,
			`DROP TRIGGER tx_insert_proposed`,
			`UPDATE transactions SET status = 'reversed', reversed_total = 40 WHERE id = 't-part'`,
			`INSERT INTO transactions(id,network_id,kind,status,payer_account_id,payee_account_id,amount,reason,original_tx_id,proposed_at,completed_at,ledger_seq)
			 VALUES ('r-part','n1','reversal','completed','a-n1-p2','a-n1-p1',40,'partial','t-part',1000,1000,3)`,
			`UPDATE transactions SET reversed_total = 100 WHERE id = 't-full'`,
			`INSERT INTO transactions(id,network_id,kind,status,payer_account_id,payee_account_id,amount,reason,original_tx_id,proposed_at,completed_at,ledger_seq)
			 VALUES ('r-full','n1','reversal','completed','a-n1-p2','a-n1-p1',100,'full','t-full',1000,1000,4)`,
		)

		if err := st.View(context.Background(), func(tx store.Tx) error {
			rev, err := tx.ReversalMismatches("n1")
			if err != nil {
				return err
			}
			joined := strings.Join(rev, "\n")
			if len(rev) != 2 || !strings.Contains(joined, "t-part") || !strings.Contains(joined, "t-full") {
				t.Fatalf("ReversalMismatches = %v, want findings for both t-part and t-full", rev)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("sql_sum_overflow_fallback", func(t *testing.T) {
		st := openStore(t)
		seedTwoNetworks(t, st)
		postTradeWithSeq(t, st, "n1", "t1", "a-n1-p1", "a-n1-p2", 100, 1)

		// Two completed reversals of 2^62 each -> SQL SUM(r.amount) = 2^63 overflows int64!
		execTamperSQL(t, st,
			`DROP TRIGGER tx_insert_proposed`,
			`INSERT INTO transactions(id,network_id,kind,status,payer_account_id,payee_account_id,amount,reason,original_tx_id,proposed_at,completed_at,ledger_seq)
			 VALUES
			 ('r-ov-1','n1','reversal','completed','a-n1-p2','a-n1-p1',4611686018427387904,'ov1','t1',1000,1000,2),
			 ('r-ov-2','n1','reversal','completed','a-n1-p2','a-n1-p1',4611686018427387904,'ov2','t1',1000,1000,3)`,
		)
		if err := st.View(context.Background(), func(tx store.Tx) error {
			rev, err := tx.ReversalMismatches("n1")
			if err != nil {
				return err
			}
			if len(rev) != 1 || !strings.Contains(rev[0], "9223372036854775808") {
				t.Fatalf("ReversalMismatches overflow = %v, want exact big.Int sum 9223372036854775808", rev)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("check_ledger_integration_emits_structured_findings", func(t *testing.T) {
		st := openStore(t)
		seedTwoNetworks(t, st)
		postTradeWithSeq(t, st, "n1", "t1", "a-n1-p1", "a-n1-p2", 100, 1)
		execTamperSQL(t, st,
			`DROP TRIGGER entries_no_update`,
			`UPDATE entries SET ledger_seq = 7 WHERE id = 't1-d'`,
		)
		if err := st.View(context.Background(), func(tx store.Tx) error {
			opts := integrity.Options{
				LegacyAuditWithoutHead:           true,
				LegacyCreditLimitsWithoutWitness: true,
			}
			rep, err := integrity.CheckLedgerStructured(tx, "n1", opts)
			if err != nil {
				return err
			}
			if len(rep.Findings) != 1 || len(rep.StructuredFindings) != 1 {
				t.Fatalf("expected 1 finding, got legacy=%v structured=%+v", rep.Findings, rep.StructuredFindings)
			}
			if rep.StructuredFindings[0].Class != integrity.FailureLedgerDoubleEntryViolation {
				t.Fatalf("class = %q, want %q", rep.StructuredFindings[0].Class, integrity.FailureLedgerDoubleEntryViolation)
			}
			legacy, err := integrity.CheckLedger(tx, "n1", opts)
			if err != nil {
				return err
			}
			if len(legacy.Findings) != 1 || legacy.Findings[0] != rep.Findings[0] {
				t.Fatalf("legacy CheckLedger mismatch: got %v, want %v", legacy.Findings, rep.Findings)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}
