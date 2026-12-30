package statebridge_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/statebridge"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

func testSigner(t *testing.T, id string, fill byte) *statecommit.Ed25519CheckpointSigner {
	t.Helper()
	var seed [ed25519.SeedSize]byte
	for i := range seed {
		seed[i] = fill + byte(i)
	}
	s, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(seed, id)
	if err != nil {
		t.Fatalf("new signer %s: %v", id, err)
	}
	t.Cleanup(s.Close)
	return s
}

func cloneDBFile(t *testing.T, st *store.SQLite) string {
	t.Helper()
	dest := filepath.Join(t.TempDir(), "clone.db")
	if err := store.VacuumInto(context.Background(), st.DB(), dest); err != nil {
		t.Fatalf("vacuum clone: %v", err)
	}
	return dest
}

func openRWCopy(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := store.OpenRaw(path)
	if err != nil {
		t.Fatalf("open raw copy: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func dropAllTriggers(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'trigger'`)
	if err != nil {
		t.Fatalf("list triggers: %v", err)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close()
			t.Fatal(err)
		}
		names = append(names, name)
	}
	_ = rows.Close()
	for _, name := range names {
		if _, err := db.Exec(`DROP TRIGGER IF EXISTS "` + name + `"`); err != nil {
			t.Fatalf("drop trigger %s: %v", name, err)
		}
	}
}

func mustContainCode(t *testing.T, res *verifyevidence.VerificationResult, want verifyevidence.FailureCode) {
	t.Helper()
	if res == nil {
		t.Fatalf("expected failure code %s, got nil VerificationResult", want)
	}
	if res.OK {
		t.Fatalf("expected failure code %s, got OK=true", want)
	}
	if res.FailureSummary[want] == 0 {
		t.Fatalf("expected failure code %s, got summary=%+v failures=%+v", want, res.FailureSummary, res.Failures)
	}
}

func mustContainAnomaly(t *testing.T, anoms []statebridge.Anomaly, want string) {
	t.Helper()
	for _, a := range anoms {
		if a.Code == want {
			return
		}
	}
	t.Fatalf("expected anomaly code %s, got %+v", want, anoms)
}

func mustHex32(t *testing.T, s string) [32]byte {
	t.Helper()
	raw, err := hex.DecodeString(s)
	if err != nil || len(raw) != 32 {
		t.Fatalf("invalid hex32 %q: %v", s, err)
	}
	var out [32]byte
	copy(out[:], raw)
	return out
}

func TestBuildStateCommitmentRealLedgerLifecycle(t *testing.T) {
	env := testutil.NewEnv(t)
	admin := env.Person("admin")
	net, _ := env.Network(admin, "commons", func(p *domain.Policy) {
		p.DefaultCreditLimit = 10000
	})
	alice, aliceM := env.Member(admin, net, "alice")
	bob, bobM := env.Member(admin, net, "bob")
	carol, carolM := env.Member(admin, net, "carol")

	// Multi-member trades.
	tx1 := env.Trade(net.ID, alice, bob, aliceM, bobM, 2000)
	tx2 := env.Trade(net.ID, bob, carol, bobM, carolM, 1200)
	_ = env.Trade(net.ID, carol, alice, carolM, aliceM, 500)

	// Open a dispute on tx1 and partially reverse tx2 via admin reversal.
	_ = testutil.Must(env.Svc.OpenDispute(env.Ctx, alice, net.ID, service.OpenDisputeInput{
		TxID:           tx1.ID,
		Category:       "quality",
		Statement:      "partial delivery",
		IdempotencyKey: env.Key(),
	}))
	_ = testutil.Must(env.Svc.ReverseTransaction(env.Ctx, admin, net.ID, service.ReverseInput{
		TxID:           tx2.ID,
		Amount:         400,
		Reason:         "agreed partial reversal",
		IdempotencyKey: env.Key(),
	}))

	// DEC-035 reservations:
	// 1) Payer-proposed trade (alice pays bob 1500) DOES reserve alice's credit.
	_ = testutil.Must(env.Svc.ProposeTransaction(env.Ctx, alice, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         1500,
		IdempotencyKey: env.Key(),
	}))
	// 2) Payee-proposed request (carol requests 900 from alice) must NOT reserve alice's credit.
	_ = testutil.Must(env.Svc.ProposeTransaction(env.Ctx, carol, net.ID, service.ProposeInput{
		CounterpartyID: aliceM.ID,
		Direction:      service.ProposerIsPaid,
		Amount:         900,
		IdempotencyKey: env.Key(),
	}))

	opts := statebridge.ExtractOptions{
		InstanceID: "inst-alpha",
		AsOf:       env.Clock.Now(),
	}
	state, err := statebridge.ExtractNetworkSnapshot(env.Ctx, env.Store.DB(), net.Slug, opts)
	if err != nil {
		t.Fatalf("ExtractNetworkSnapshot: %v", err)
	}

	// Verify DEC-035 reservation calculations.
	resByMember := map[string]statebridge.AccountReservationSummary{}
	for _, r := range state.Reservations {
		if r.MemberID != "" {
			resByMember[r.MemberID] = r
		}
	}
	aliceRes := resByMember[aliceM.ID]
	if aliceRes.ReconstructedBalance != "-1500" || aliceRes.CachedBalance != -1500 || !aliceRes.BalanceMatches {
		t.Fatalf("alice balance mismatch: %+v", aliceRes)
	}
	if aliceRes.ReservedOutgoing != "1500" {
		t.Fatalf("DEC-035 violation: alice reserved_outgoing = %s, want 1500", aliceRes.ReservedOutgoing)
	}
	if aliceRes.AvailableCredit != "7000" { // -1500 + 10000 - 1500 = 7000
		t.Fatalf("alice available_credit = %s, want 7000", aliceRes.AvailableCredit)
	}
	bobRes := resByMember[bobM.ID]
	if bobRes.PendingIncoming != "1500" {
		t.Fatalf("bob pending_incoming = %s, want 1500", bobRes.PendingIncoming)
	}
	carolRes := resByMember[carolM.ID]
	if carolRes.PendingIncoming != "900" {
		t.Fatalf("carol pending_incoming = %s, want 900", carolRes.PendingIncoming)
	}

	// Advance AsOf past proposal expiry and confirm reservations drop to 0.
	expiredState, err := statebridge.ExtractNetworkSnapshot(env.Ctx, env.Store.DB(), net.ID, statebridge.ExtractOptions{
		InstanceID: "inst-alpha",
		AsOf:       env.Clock.Now().Add(30 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("ExtractNetworkSnapshot expired: %v", err)
	}
	for _, r := range expiredState.Reservations {
		if r.ReservedOutgoing != "0" || r.PendingIncoming != "0" {
			t.Fatalf("expected expired reservations to be 0, got %+v", r)
		}
	}

	// Full commitment + transition chain + VerifySnapshot.
	rep, err := statebridge.BuildStateCommitmentFromDB(env.Ctx, env.Store.DB(), net.Slug, opts)
	if err != nil {
		t.Fatalf("BuildStateCommitmentFromDB: %v", err)
	}
	if !rep.VerificationResult.OK {
		t.Fatalf("verification failed: %+v", rep.VerificationResult.Failures)
	}
	if rep.VerificationResult.GuaranteeLevel != verifyevidence.GuaranteeSelfConsistentOnly {
		t.Fatalf("guarantee_level = %s, want self_consistent_only", rep.VerificationResult.GuaranteeLevel)
	}
	if len(rep.Anomalies) != 0 {
		t.Fatalf("unexpected anomalies: %+v", rep.Anomalies)
	}
	if len(rep.Transitions) != int(rep.Commitment.LedgerSeq) {
		t.Fatalf("transitions=%d ledger_seq=%d", len(rep.Transitions), rep.Commitment.LedgerSeq)
	}
	if err := statecommit.VerifyTransitionChain(rep.GenesisCommitment, rep.Context, rep.Transitions); err != nil {
		t.Fatalf("VerifyTransitionChain: %v", err)
	}
	if rep.Transitions[len(rep.Transitions)-1].NextCommitmentHash != rep.Commitment.CommitmentHash {
		t.Fatal("final transition commitment hash mismatch")
	}

	// RFC 6962 inclusion proofs for accounts, entries, and audit events.
	acctRoot := mustHex32(t, rep.Commitment.AccountsRoot)
	for _, a := range state.CommitInput.Accounts {
		proof, err := statebridge.ComputeAccountInclusionProof(state.CommitInput, a.AccountID)
		if err != nil {
			t.Fatalf("account proof %s: %v", a.AccountID, err)
		}
		if err := statecommit.VerifyInclusionProofAgainst(proof, int(rep.Commitment.AccountCount), acctRoot); err != nil {
			t.Fatalf("verify account proof %s: %v", a.AccountID, err)
		}
	}
	entRoot := mustHex32(t, rep.Commitment.EntriesRoot)
	for _, e := range state.CommitInput.Entries {
		proof, err := statebridge.ComputeEntryInclusionProof(state.CommitInput, e.EntryID)
		if err != nil {
			t.Fatalf("entry proof %s: %v", e.EntryID, err)
		}
		if err := statecommit.VerifyInclusionProofAgainst(proof, int(rep.Commitment.EntryCount), entRoot); err != nil {
			t.Fatalf("verify entry proof %s: %v", e.EntryID, err)
		}
	}
	audRoot := mustHex32(t, rep.Commitment.AuditRoot)
	for _, p := range state.CommitInput.Audit {
		proof, err := statebridge.ComputeAuditInclusionProof(state.CommitInput, p.Seq)
		if err != nil {
			t.Fatalf("audit proof %d: %v", p.Seq, err)
		}
		if err := statecommit.VerifyInclusionProofAgainst(proof, int(rep.Commitment.AuditSeq), audRoot); err != nil {
			t.Fatalf("verify audit proof %d: %v", p.Seq, err)
		}
	}

	// RFC 6962 consistency proofs from smaller prefixes.
	entCons, err := statebridge.ComputeEntriesConsistencyProof(state.CommitInput, 2)
	if err != nil {
		t.Fatalf("entries consistency proof: %v", err)
	}
	if err := statecommit.VerifyConsistencyProof(entCons); err != nil {
		t.Fatalf("verify entries consistency proof: %v", err)
	}
	audCons, err := statebridge.ComputeAuditConsistencyProof(state.CommitInput, 2)
	if err != nil {
		t.Fatalf("audit consistency proof: %v", err)
	}
	if err := statecommit.VerifyConsistencyProof(audCons); err != nil {
		t.Fatalf("verify audit consistency proof: %v", err)
	}

	// Evidence bundle path.
	bundle, bRes, err := statebridge.BuildEvidenceBundleFromDB(env.Ctx, env.Store.DB(), net.Slug, opts)
	if err != nil {
		t.Fatalf("BuildEvidenceBundleFromDB: %v", err)
	}
	if !bRes.OK || bundle.SchemaVersion != verifyevidence.EvidenceSchemaVersion {
		t.Fatalf("evidence bundle verification failed: ok=%t failures=%+v", bRes.OK, bRes.Failures)
	}
}

func TestConcurrentTradesDeterministicCommitment(t *testing.T) {
	env := testutil.NewEnv(t)
	admin := env.Person("admin")
	net, _ := env.Network(admin, "race-net", func(p *domain.Policy) {
		p.DefaultCreditLimit = 100000
	})
	alice, aliceM := env.Member(admin, net, "alice")
	bob, bobM := env.Member(admin, net, "bob")

	opts := statebridge.ExtractOptions{
		InstanceID: "inst-race",
		AsOf:       env.Clock.Now(),
	}

	const pairs = 8
	var wg sync.WaitGroup
	errCh := make(chan error, pairs*2+4)
	for i := 0; i < pairs; i++ {
		wg.Add(2)
		go func(n int) {
			defer wg.Done()
			tx, err := env.Svc.ProposeTransaction(env.Ctx, alice, net.ID, service.ProposeInput{
				CounterpartyID: bobM.ID,
				Direction:      service.ProposerPays,
				Amount:         int64(10 + n),
				IdempotencyKey: env.Key(),
			})
			if err != nil {
				errCh <- err
				return
			}
			if _, err := env.Svc.AcceptTransaction(env.Ctx, bob, net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: env.Key()}); err != nil {
				errCh <- err
			}
		}(i)
		go func(n int) {
			defer wg.Done()
			tx, err := env.Svc.ProposeTransaction(env.Ctx, bob, net.ID, service.ProposeInput{
				CounterpartyID: aliceM.ID,
				Direction:      service.ProposerPays,
				Amount:         int64(5 + n),
				IdempotencyKey: env.Key(),
			})
			if err != nil {
				errCh <- err
				return
			}
			if _, err := env.Svc.AcceptTransaction(env.Ctx, alice, net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: env.Key()}); err != nil {
				errCh <- err
			}
		}(i)
	}
	// Concurrent read-only snapshot builders while writes execute.
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rep, err := statebridge.BuildStateCommitmentFromDB(env.Ctx, env.Store.DB(), net.ID, opts)
			if err != nil {
				errCh <- err
				return
			}
			if !rep.VerificationResult.OK {
				errCh <- errors.New("concurrent read snapshot failed verification")
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent error: %v", err)
	}

	r1, err := statebridge.BuildStateCommitmentFromDB(env.Ctx, env.Store.DB(), net.ID, opts)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := statebridge.BuildStateCommitmentFromDB(env.Ctx, env.Store.DB(), net.ID, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !r1.VerificationResult.OK || !r2.VerificationResult.OK {
		t.Fatalf("final verification failed: %+v / %+v", r1.VerificationResult.Failures, r2.VerificationResult.Failures)
	}
	if r1.Commitment.CommitmentHash != r2.Commitment.CommitmentHash ||
		r1.Commitment.AccountsRoot != r2.Commitment.AccountsRoot ||
		r1.Commitment.EntriesRoot != r2.Commitment.EntriesRoot ||
		r1.Commitment.AuditRoot != r2.Commitment.AuditRoot {
		t.Fatalf("non-deterministic commitment: %+v vs %+v", r1.Commitment, r2.Commitment)
	}
	if r1.Commitment.LedgerSeq != int64(pairs*2) {
		t.Fatalf("ledger_seq = %d, want %d", r1.Commitment.LedgerSeq, pairs*2)
	}
}

func TestDirectSQLiteTamperingDetected(t *testing.T) {
	env := testutil.NewEnv(t)
	admin := env.Person("admin")
	net, _ := env.Network(admin, "tamper-net", func(p *domain.Policy) {
		p.DefaultCreditLimit = 10000
	})
	alice, aliceM := env.Member(admin, net, "alice")
	bob, bobM := env.Member(admin, net, "bob")
	_ = env.Trade(net.ID, alice, bob, aliceM, bobM, 500)
	_ = env.Trade(net.ID, bob, alice, bobM, aliceM, 200)

	opts := statebridge.ExtractOptions{InstanceID: "inst-t", AsOf: env.Clock.Now()}
	baseRep, err := statebridge.BuildStateCommitmentFromDB(env.Ctx, env.Store.DB(), net.ID, opts)
	if err != nil || !baseRep.VerificationResult.OK {
		t.Fatalf("baseline failed: err=%v res=%+v", err, baseRep)
	}
	signer := testSigner(t, "witness-1", 0x21)
	cp, err := statebridge.SignCommitmentSingle(baseRep.Commitment, signer, 1, env.Clock.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	keys, err := statebridge.NewSingleTrustedKeys(signer.SignerID(), signer.PublicKey().Hex())
	if err != nil {
		t.Fatal(err)
	}
	logEntries := []statebridge.CheckpointLogEntry{{Format: "single", Single: &cp}}

	cases := []struct {
		name     string
		tamper   func(t *testing.T, db *sql.DB)
		wantCode verifyevidence.FailureCode
	}{
		{
			name: "update_accounts_balance",
			tamper: func(t *testing.T, db *sql.DB) {
				if _, err := db.Exec(`UPDATE accounts SET balance = balance + 100 WHERE is_system = 0 LIMIT 1`); err != nil {
					if _, err2 := db.Exec(`UPDATE accounts SET balance = balance + 100 WHERE id = (SELECT id FROM accounts WHERE is_system = 0 ORDER BY id LIMIT 1)`); err2 != nil {
						t.Fatal(err2)
					}
				}
			},
			wantCode: verifyevidence.ErrBalanceMismatch,
		},
		{
			name: "edit_entry_amount",
			tamper: func(t *testing.T, db *sql.DB) {
				if _, err := db.Exec(`UPDATE entries SET amount = amount + 1 WHERE id = (SELECT id FROM entries ORDER BY ledger_seq, id LIMIT 1)`); err != nil {
					t.Fatal(err)
				}
			},
			wantCode: verifyevidence.ErrDoubleEntryViolation,
		},
		{
			name: "delete_entry",
			tamper: func(t *testing.T, db *sql.DB) {
				if _, err := db.Exec(`DELETE FROM entries WHERE id = (SELECT id FROM entries ORDER BY ledger_seq, id LIMIT 1)`); err != nil {
					t.Fatal(err)
				}
			},
			wantCode: verifyevidence.ErrDoubleEntryViolation,
		},
		{
			name: "forge_credit_witness_limit",
			tamper: func(t *testing.T, db *sql.DB) {
				if _, err := db.Exec(`UPDATE posting_credit_checks SET effective_limit = effective_limit + 500 WHERE entry_id = (SELECT entry_id FROM posting_credit_checks ORDER BY entry_id LIMIT 1)`); err != nil {
					t.Fatal(err)
				}
			},
			wantCode: verifyevidence.ErrCreditWitnessInvalid,
		},
		{
			name: "retag_credit_witness_network",
			tamper: func(t *testing.T, db *sql.DB) {
				if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`UPDATE posting_credit_checks SET network_id = 'other-net' WHERE entry_id = (SELECT entry_id FROM posting_credit_checks ORDER BY entry_id LIMIT 1)`); err != nil {
					t.Fatal(err)
				}
			},
			wantCode: verifyevidence.ErrCreditWitnessInvalid,
		},
		{
			name: "alter_audit_event",
			tamper: func(t *testing.T, db *sql.DB) {
				if _, err := db.Exec(`UPDATE audit_events SET reason = 'tampered' WHERE seq = 1`); err != nil {
					t.Fatal(err)
				}
			},
			wantCode: verifyevidence.ErrAuditHashMismatch,
		},
		{
			name: "truncate_audit_tail",
			tamper: func(t *testing.T, db *sql.DB) {
				if _, err := db.Exec(`DELETE FROM audit_subjects WHERE audit_id = (SELECT id FROM audit_events WHERE seq = (SELECT MAX(seq) FROM audit_events))`); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`DELETE FROM audit_events WHERE seq = (SELECT MAX(seq) FROM audit_events)`); err != nil {
					t.Fatal(err)
				}
			},
			wantCode: verifyevidence.ErrAuditHeadMismatch,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := cloneDBFile(t, env.Store)
			db := openRWCopy(t, path)
			dropAllTriggers(t, db)
			tc.tamper(t, db)

			rep, err := statebridge.BuildStateCommitmentFromDB(env.Ctx, db, net.ID, opts)
			if err != nil {
				t.Fatalf("BuildStateCommitmentFromDB error: %v", err)
			}
			mustContainCode(t, rep.VerificationResult, tc.wantCode)

			cpRep, err := statebridge.ReconcileDBAgainstCheckpoints(env.Ctx, db, net.ID, opts, logEntries, keys)
			if err != nil {
				t.Fatalf("ReconcileDBAgainstCheckpoints error: %v", err)
			}
			mustContainCode(t, cpRep.VerificationResult, tc.wantCode)
			if cpRep.VerificationResult.GuaranteeLevel != verifyevidence.GuaranteeFailed {
				t.Fatalf("guarantee_level = %s, want failed", cpRep.VerificationResult.GuaranteeLevel)
			}
		})
	}
}

func TestInterruptedAndOrphanTxAnomalies(t *testing.T) {
	env := testutil.NewEnv(t)
	admin := env.Person("admin")
	net, _ := env.Network(admin, "anom-net", func(p *domain.Policy) {
		p.DefaultCreditLimit = 10000
	})
	alice, aliceM := env.Member(admin, net, "alice")
	bob, bobM := env.Member(admin, net, "bob")
	tx1 := env.Trade(net.ID, alice, bob, aliceM, bobM, 300)
	prop := testutil.Must(env.Svc.ProposeTransaction(env.Ctx, alice, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         100,
		IdempotencyKey: env.Key(),
	}))
	opts := statebridge.ExtractOptions{InstanceID: "inst-a", AsOf: env.Clock.Now()}

	cases := []struct {
		name string
		sql  []string
		want string
	}{
		{
			name: "completed_tx_missing_entries",
			sql:  []string{`DELETE FROM entries WHERE tx_id = '` + tx1.ID + `'`},
			want: "E_INTERRUPTED_TX",
		},
		{
			name: "completed_tx_missing_completed_at",
			sql:  []string{`UPDATE transactions SET completed_at = NULL WHERE id = '` + tx1.ID + `'`},
			want: "E_INTERRUPTED_TX",
		},
		{
			name: "completed_tx_missing_ledger_seq",
			sql:  []string{`UPDATE transactions SET ledger_seq = NULL WHERE id = '` + tx1.ID + `'`},
			want: "E_INTERRUPTED_TX",
		},
		{
			name: "proposed_tx_with_entry",
			sql: []string{
				`PRAGMA foreign_keys = OFF`,
				`INSERT INTO entries(id,network_id,tx_id,account_id,amount,ledger_seq,posted_at) VALUES ('orphan-e','` + net.ID + `','` + prop.ID + `',(SELECT id FROM accounts WHERE is_system=1 LIMIT 1),100,99,1000)`,
			},
			want: "E_ORPHAN_TX_ENTRIES",
		},
		{
			name: "orphan_entry_missing_tx",
			sql: []string{
				`PRAGMA foreign_keys = OFF`,
				`INSERT INTO entries(id,network_id,tx_id,account_id,amount,ledger_seq,posted_at) VALUES ('dangling-e','` + net.ID + `','no-such-tx',(SELECT id FROM accounts WHERE is_system=1 LIMIT 1),50,99,1000)`,
			},
			want: "E_ORPHAN_ENTRY",
		},
		{
			name: "network_ledger_seq_mismatch",
			sql:  []string{`UPDATE networks SET ledger_seq = ledger_seq + 5 WHERE id = '` + net.ID + `'`},
			want: string(verifyevidence.ErrLedgerSeqViolation),
		},
		{
			name: "reversed_total_mismatch",
			sql:  []string{`UPDATE transactions SET reversed_total = 10 WHERE id = '` + tx1.ID + `'`},
			want: string(verifyevidence.ErrReversalMismatch),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := cloneDBFile(t, env.Store)
			db := openRWCopy(t, path)
			dropAllTriggers(t, db)
			for _, q := range tc.sql {
				if _, err := db.Exec(q); err != nil {
					t.Fatalf("exec %q: %v", q, err)
				}
			}
			rep, err := statebridge.BuildStateCommitmentFromDB(env.Ctx, db, net.ID, opts)
			if err != nil {
				t.Fatalf("BuildStateCommitmentFromDB: %v", err)
			}
			if rep.VerificationResult.OK {
				t.Fatalf("expected failure for %s", tc.name)
			}
			mustContainAnomaly(t, rep.Anomalies, tc.want)
		})
	}
}

func TestExternalCheckpointsQuorumRollbackAndEquivocation(t *testing.T) {
	env := testutil.NewEnv(t)
	admin := env.Person("admin")
	net, _ := env.Network(admin, "cp-net", func(p *domain.Policy) {
		p.DefaultCreditLimit = 10000
	})
	alice, aliceM := env.Member(admin, net, "alice")
	bob, bobM := env.Member(admin, net, "bob")

	w1 := testSigner(t, "w1", 0x31)
	w2 := testSigner(t, "w2", 0x41)
	w3 := testSigner(t, "w3", 0x51)
	qKeys, err := statebridge.NewQuorumTrustedKeys(2, map[string]string{
		"w1": w1.PublicKey().Hex(),
		"w2": w2.PublicKey().Hex(),
		"w3": w3.PublicKey().Hex(),
	})
	if err != nil {
		t.Fatal(err)
	}
	opts := statebridge.ExtractOptions{InstanceID: "inst-cp", AsOf: env.Clock.Now()}

	// Checkpoint 1 after 2 trades.
	_ = env.Trade(net.ID, alice, bob, aliceM, bobM, 400)
	_ = env.Trade(net.ID, bob, alice, bobM, aliceM, 100)
	snap1Path := cloneDBFile(t, env.Store)
	rep1, err := statebridge.BuildStateCommitmentFromDB(env.Ctx, env.Store.DB(), net.ID, opts)
	if err != nil || !rep1.VerificationResult.OK {
		t.Fatalf("rep1 failed: %v %+v", err, rep1)
	}
	qc1, err := statebridge.SignCommitmentQuorum(rep1.Commitment, []*statecommit.Ed25519CheckpointSigner{w1, w2}, 1, env.Clock.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "checkpoints.jsonl")
	cpLog, err := statebridge.OpenFileCheckpointLog(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := cpLog.AppendQuorum(qc1); err != nil {
		t.Fatalf("append qc1: %v", err)
	}

	// Checkpoint 2 after 2 more trades.
	env.Clock.Advance(time.Minute)
	_ = env.Trade(net.ID, alice, bob, aliceM, bobM, 250)
	_ = env.Trade(net.ID, bob, alice, bobM, aliceM, 50)
	rep2, err := statebridge.BuildStateCommitmentFromDB(env.Ctx, env.Store.DB(), net.ID, opts)
	if err != nil || !rep2.VerificationResult.OK {
		t.Fatalf("rep2 failed: %v %+v", err, rep2)
	}
	qc2, err := statebridge.SignCommitmentQuorum(rep2.Commitment, []*statecommit.Ed25519CheckpointSigner{w2, w3}, 2, env.Clock.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if err := cpLog.AppendQuorum(qc2); err != nil {
		t.Fatalf("append qc2: %v", err)
	}

	// Advance live DB legitimately with 1 more trade (ahead of qc2).
	env.Clock.Advance(time.Minute)
	_ = env.Trade(net.ID, alice, bob, aliceM, bobM, 75)

	entries, err := cpLog.ReadAll()
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	okRep, err := statebridge.ReconcileDBAgainstCheckpoints(env.Ctx, env.Store.DB(), net.ID, opts, entries, qKeys)
	if err != nil {
		t.Fatal(err)
	}
	if !okRep.VerificationResult.OK || okRep.VerificationResult.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("quorum reconcile failed: level=%s failures=%+v", okRep.VerificationResult.GuaranteeLevel, okRep.VerificationResult.Failures)
	}
	if !okRep.EntriesConsistent || !okRep.AuditConsistent {
		t.Fatalf("expected RFC 6962 consistency ok: entries=%t audit=%t", okRep.EntriesConsistent, okRep.AuditConsistent)
	}

	// Insufficient quorum (1-of-3 when 2-of-3 required).
	qcLow, err := statebridge.SignCommitmentQuorum(rep2.Commitment, []*statecommit.Ed25519CheckpointSigner{w1}, 3, env.Clock.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	lowRep, err := statebridge.ReconcileDBAgainstCheckpoints(env.Ctx, env.Store.DB(), net.ID, opts,
		[]statebridge.CheckpointLogEntry{{Format: "quorum", Quorum: &qcLow}}, qKeys)
	if err != nil {
		t.Fatal(err)
	}
	mustContainCode(t, lowRep.VerificationResult, verifyevidence.ErrCheckpointSignatureInvalid)

	// Rollback detection against older DB snapshot (snap1Path < qc2).
	snap1DB := openRWCopy(t, snap1Path)
	rbRep, err := statebridge.ReconcileDBAgainstCheckpoints(env.Ctx, snap1DB, net.ID, opts, entries, qKeys)
	if err != nil {
		t.Fatal(err)
	}
	mustContainCode(t, rbRep.VerificationResult, verifyevidence.ErrRollbackDetected)

	// Cross-instance replay rejected.
	wrongInst := statebridge.ExtractOptions{InstanceID: "other-instance", AsOf: env.Clock.Now()}
	xiRep, err := statebridge.ReconcileDBAgainstCheckpoints(env.Ctx, env.Store.DB(), net.ID, wrongInst, entries, qKeys)
	if err != nil {
		t.Fatal(err)
	}
	mustContainCode(t, xiRep.VerificationResult, verifyevidence.ErrCheckpointSignatureInvalid)

	// Equivocation detection: conflicting valid signed checkpoint at same ledger_seq=4.
	altCommit := *rep2.Commitment
	altCommit.AccountsRoot = hex.EncodeToString(bytes.Repeat([]byte{0xaa}, 32))
	altCommit.CommitmentHash = statecommit.ComputeCommitmentHash(altCommit)
	qcEquiv, err := statebridge.SignCommitmentQuorum(&altCommit, []*statecommit.Ed25519CheckpointSigner{w1, w3}, 2, env.Clock.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	// FileCheckpointLog itself refuses equivocating append.
	if err := cpLog.AppendQuorum(qcEquiv); !errors.Is(err, statecommit.ErrCommitmentEquivocation) {
		t.Fatalf("expected ErrCommitmentEquivocation on append, got %v", err)
	}
	// Even if injected directly into the log entries, reconciliation catches it.
	equivEntries := append(append([]statebridge.CheckpointLogEntry(nil), entries...), statebridge.CheckpointLogEntry{Format: "quorum", Quorum: &qcEquiv})
	eqRep, err := statebridge.ReconcileDBAgainstCheckpoints(env.Ctx, env.Store.DB(), net.ID, opts, equivEntries, qKeys)
	if err != nil {
		t.Fatal(err)
	}
	mustContainCode(t, eqRep.VerificationResult, verifyevidence.ErrEquivocationDetected)

	// FileCheckpointLog rejects symlinks.
	symPath := filepath.Join(t.TempDir(), "sym.jsonl")
	if err := os.Symlink(logPath, symPath); err != nil {
		t.Fatal(err)
	}
	symLog, err := statebridge.OpenFileCheckpointLog(symPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := symLog.ReadAll(); err == nil {
		t.Fatal("expected symlink rejection on ReadAll")
	}
	if err := symLog.AppendQuorum(qc2); err == nil {
		t.Fatal("expected symlink rejection on AppendQuorum")
	}

	// FileCheckpointLog rejects oversized file reads.
	if err := cpLog.SetMaxBytes(16); err != nil {
		t.Fatal(err)
	}
	if _, err := cpLog.ReadAll(); err == nil {
		t.Fatal("expected oversized rejection on ReadAll")
	}
}

func TestExportAndVerifyAuthenticatedStateOffline(t *testing.T) {
	env := testutil.NewEnv(t)
	admin := env.Person("admin")
	net, _ := env.Network(admin, "exp-net", func(p *domain.Policy) {
		p.DefaultCreditLimit = 10000
	})
	alice, aliceM := env.Member(admin, net, "alice")
	bob, bobM := env.Member(admin, net, "bob")
	_ = env.Trade(net.ID, alice, bob, aliceM, bobM, 300)

	baseOpts := statebridge.ExtractOptions{InstanceID: "inst-exp", AsOf: env.Clock.Now()}

	// 1. Unsigned export -> self_consistent_only.
	unsigned, err := statebridge.ExportAuthenticatedState(env.Ctx, env.Store.DB(), net.Slug, statebridge.ExportOptions{
		ExtractOptions: baseOpts,
	})
	if err != nil {
		t.Fatal(err)
	}
	uRes, err := statebridge.VerifyAuthenticatedStateExport(unsigned, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !uRes.OK || uRes.GuaranteeLevel != verifyevidence.GuaranteeSelfConsistentOnly {
		t.Fatalf("unsigned offline verify failed: level=%s failures=%+v", uRes.GuaranteeLevel, uRes.Failures)
	}

	// Unsigned export verified with trusted keys MUST fail closed.
	w1 := testSigner(t, "w1", 0x61)
	singleKeys, err := statebridge.NewSingleTrustedKeys("w1", w1.PublicKey().Hex())
	if err != nil {
		t.Fatal(err)
	}
	if res, err := statebridge.VerifyAuthenticatedStateExport(unsigned, singleKeys); err != nil || res.OK {
		t.Fatalf("expected failure when keys supplied for unsigned export: err=%v res=%+v", err, res)
	}

	// 2. Single-signed export -> externally_checkpointed.
	signed, err := statebridge.ExportAuthenticatedState(env.Ctx, env.Store.DB(), net.Slug, statebridge.ExportOptions{
		ExtractOptions: baseOpts,
		BackupSeq:      7,
		Signer:         w1,
	})
	if err != nil {
		t.Fatal(err)
	}
	sRes, err := statebridge.VerifyAuthenticatedStateExport(signed, singleKeys)
	if err != nil || !sRes.OK || sRes.GuaranteeLevel != verifyevidence.GuaranteeExternallyCheckpointed {
		t.Fatalf("single offline verify failed: err=%v level=%s failures=%+v", err, sRes.GuaranteeLevel, sRes.Failures)
	}

	// Signed export without keys is capped at self_consistent_only.
	noKeyRes, err := statebridge.VerifyAuthenticatedStateExport(signed, nil)
	if err != nil || !noKeyRes.OK || noKeyRes.GuaranteeLevel != verifyevidence.GuaranteeSelfConsistentOnly {
		t.Fatalf("signed-without-keys level = %s, want self_consistent_only", noKeyRes.GuaranteeLevel)
	}

	// 3. 2-of-3 Quorum-signed export -> quorum_attested.
	w2 := testSigner(t, "w2", 0x71)
	w3 := testSigner(t, "w3", 0x81)
	qKeys, err := statebridge.NewQuorumTrustedKeys(2, map[string]string{
		"w1": w1.PublicKey().Hex(),
		"w2": w2.PublicKey().Hex(),
		"w3": w3.PublicKey().Hex(),
	})
	if err != nil {
		t.Fatal(err)
	}
	qExp, err := statebridge.ExportAuthenticatedState(env.Ctx, env.Store.DB(), net.Slug, statebridge.ExportOptions{
		ExtractOptions: baseOpts,
		BackupSeq:      8,
		QuorumSigners:  []*statecommit.Ed25519CheckpointSigner{w1, w2},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Round-trip through JSON to simulate real offline transfer.
	raw, err := json.Marshal(qExp)
	if err != nil {
		t.Fatal(err)
	}
	var decoded statebridge.AuthenticatedStateExport
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	qRes, err := statebridge.VerifyAuthenticatedStateExport(&decoded, qKeys)
	if err != nil || !qRes.OK || qRes.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("quorum offline verify failed: err=%v level=%s failures=%+v", err, qRes.GuaranteeLevel, qRes.Failures)
	}

	// 4. Tampering detection (even when embedded verification_result claims OK=true).
	tamperedBal := decoded
	tamperedBal.Snapshot.Accounts = append([]verifyevidence.AccountSnapshot(nil), decoded.Snapshot.Accounts...)
	tamperedBal.Snapshot.Accounts[0].Balance += 10
	tamperedBal.VerificationResult = &verifyevidence.VerificationResult{OK: true, GuaranteeLevel: verifyevidence.GuaranteeQuorumAttested}
	if res, err := statebridge.VerifyAuthenticatedStateExport(&tamperedBal, qKeys); err != nil || res.OK {
		t.Fatalf("expected tampered balance failure: err=%v ok=%t", err, res.OK)
	}

	tamperedRes := decoded
	tamperedRes.Reservations = append([]statebridge.AccountReservationSummary(nil), decoded.Reservations...)
	tamperedRes.Reservations[0].ReconstructedBalance = "999999"
	if res, err := statebridge.VerifyAuthenticatedStateExport(&tamperedRes, qKeys); err != nil || res.OK {
		t.Fatalf("expected tampered reservation failure: err=%v ok=%t", err, res.OK)
	}

	tamperedSig := decoded
	qcCopy := *decoded.QuorumCheckpoint
	qcCopy.Attestations = append([]statecommit.CheckpointAttestation(nil), qcCopy.Attestations...)
	b, _ := hex.DecodeString(qcCopy.Attestations[0].SignatureHex)
	b[0] ^= 0xff
	qcCopy.Attestations[0].SignatureHex = hex.EncodeToString(b)
	tamperedSig.QuorumCheckpoint = &qcCopy
	if res, err := statebridge.VerifyAuthenticatedStateExport(&tamperedSig, qKeys); err != nil || res.OK {
		t.Fatalf("expected tampered signature failure: err=%v ok=%t", err, res.OK)
	}
	_ = io.Discard
}
