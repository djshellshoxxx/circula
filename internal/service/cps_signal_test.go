package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/repository"
	"github.com/djshellshoxxx/circula/internal/store"
)

// TestCPSSignals exercises the production window queries and signal commands
// over synthetic histories. Temporary projections allow independent event
// times and member IDs. The ordinary SEC-026 tests cover real membership,
// migrations, notices and trade commit behavior.
func TestCPSSignals(t *testing.T) {
	var suite struct {
		Protocol string
		Cases    []struct {
			ID    string
			Input struct {
				Kind, Member, Other string
				Enabled             bool
				Now                 int64 `json:"now_ms"`
				Window              int64 `json:"window_ms"`
				Threshold           int
				History             []struct {
					Kind, Network, Creator, Payer, Payee string
					Age                                  int64 `json:"age_ms"`
					Completed                            bool
				}
				Prior []struct {
					Network, Kind, Member, Other string
					Period                       int64 `json:"period_start_ms"`
				}
			}
			Expected struct {
				Observed      int
				Period        int64 `json:"period_start_ms"`
				Member, Other string
				Raised        bool
			}
		}
	}
	raw, err := os.ReadFile("../../docs/protocols/signal-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &suite); err != nil {
		t.Fatal(err)
	}
	if suite.Protocol != "CPS-010" || len(suite.Cases) != 32 {
		t.Fatal("invalid signal suite")
	}
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "signals.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.DB().SetMaxOpenConns(1)
	exec := func(t *testing.T, q string, args ...any) {
		t.Helper()
		if _, err := db.DB().ExecContext(t.Context(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, `
 CREATE TEMP TABLE transactions AS SELECT * FROM main.transactions WHERE 0;
 CREATE TEMP TABLE activity_signals AS SELECT * FROM main.activity_signals WHERE 0;
 CREATE UNIQUE INDEX temp.signal_once ON activity_signals(network_id,kind,member_id,COALESCE(other_member_id,''),period_start);
 CREATE TEMP TABLE audit_events AS SELECT * FROM main.audit_events WHERE 0;
 CREATE TEMP TABLE audit_subjects AS SELECT * FROM main.audit_subjects WHERE 0;
 CREATE TEMP TABLE audit_heads(network_id TEXT PRIMARY KEY,seq INTEGER,hash TEXT);`)
	account := func(member string) string { return "acct-" + member }
	for _, v := range suite.Cases {
		t.Run(v.ID, func(t *testing.T) {
			in, want := v.Input, v.Expected
			exec(t, "DELETE FROM transactions; DELETE FROM activity_signals; DELETE FROM audit_events; DELETE FROM audit_heads;")
			for _, h := range in.History {
				stamp := in.Now - h.Age
				proposed := stamp
				if in.Kind == domain.SignalReciprocal {
					// A proposal outside the window can complete inside it.
					proposed = min(stamp, in.Now-in.Window) - 1
				}
				var completed any
				if h.Completed {
					completed = stamp
				}
				exec(t, `INSERT INTO transactions(kind,network_id,created_by,payer_account_id,payee_account_id,proposed_at,completed_at) VALUES(?,?,?,?,?,?,?)`, h.Kind, h.Network, h.Creator, account(h.Payer), account(h.Payee), proposed, completed)
			}
			for _, p := range in.Prior {
				exec(t, `INSERT INTO activity_signals(id,network_id,kind,member_id,other_member_id,period_start) VALUES('prior',?,?,?,?,?)`, p.Network, p.Kind, p.Member, p.Other, p.Period)
			}
			now := time.UnixMilli(in.Now).UTC()
			window := time.Duration(in.Window) * time.Millisecond
			if got := domain.SignalPeriodStart(now, window).UnixMilli(); got != want.Period {
				t.Fatalf("period %d, want %d", got, want.Period)
			}
			s := &Service{cfg: Config{Clock: cpsFixtureClock{now}, IDs: uuidV7{}}}
			p := &principal{net: &domain.Network{ID: "N", Policy: domain.Policy{ActivitySignalsEnabled: in.Enabled, VelocitySignalProposals: in.Threshold, ReciprocalSignalTrades: in.Threshold, VelocitySignalWindowMinutes: int(window / time.Minute), ReciprocalSignalWindowDays: int(window / (24 * time.Hour))}}}
			err := db.Update(t.Context(), func(tx repository.Tx) error {
				var n int
				switch in.Kind {
				case domain.SignalVelocity:
					count, err := tx.CountProposalsSince("N", in.Member, now.Add(-window), now)
					if err != nil {
						return err
					}
					n = count
					s.velocitySignal(tx, p, in.Member)
				case domain.SignalReciprocal:
					a, b, err := tx.CountCompletedTradesBetween("N", account(in.Member), account(in.Other), now.Add(-window), now)
					if err != nil {
						return err
					}
					n = a + b
					s.reciprocalSignal(tx, p, &domain.Transaction{Kind: domain.KindTrade, PayerMemberID: in.Member, PayeeMemberID: in.Other, PayerAccountID: account(in.Member), PayeeAccountID: account(in.Other)})
				default:
					return fmt.Errorf("unknown kind %s", in.Kind)
				}
				if n != want.Observed {
					return fmt.Errorf("observed %d, want %d", n, want.Observed)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, failure := range s.unit.signalFailures {
				t.Fatal(failure.err)
			}
			var rows, matching, audits int
			err = db.DB().QueryRowContext(t.Context(), `SELECT COUNT(*),COUNT(*) FILTER (WHERE network_id='N' AND kind=? AND member_id=? AND COALESCE(other_member_id,'')=? AND period_start=? AND observed=? AND threshold=?), (SELECT COUNT(*) FROM audit_events WHERE action=?) FROM activity_signals WHERE id!='prior'`, in.Kind, want.Member, want.Other, want.Period, want.Observed, in.Threshold, domain.ActActivitySignalRaised).Scan(&rows, &matching, &audits)
			if err != nil {
				t.Fatal(err)
			}
			expected := 0
			if want.Raised {
				expected = 1
			}
			if rows != expected || matching != expected || audits != expected {
				t.Fatalf("signals %d, matching %d, audits %d, want %d", rows, matching, audits, expected)
			}
		})
	}
}
