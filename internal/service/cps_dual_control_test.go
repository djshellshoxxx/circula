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

type cpsFixtureClock struct{ now time.Time }

func (c cpsFixtureClock) Now() time.Time { return c.now }

// TestCPSDualControl checks the actual decision helpers and SQLite predicates.
// Temporary projections on one connection represent the already-resolved facts
// in the vectors. No authorization, migrations or posting semantics are inferred
// from synthetic rows. The regular service tests exercise those paths.
func TestCPSDualControl(t *testing.T) {
	raw, err := os.ReadFile("../../docs/protocols/dual-control-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var suite struct {
		Protocol string
		Cases    []struct {
			ID, Expected string
			Input        struct {
				Command   string
				Amount    int64 `json:"amount,string"`
				Threshold int64 `json:"threshold,string"`
				Admins    int   `json:"active_admins"`
				Operator  bool
				History   []struct {
					Kind        string
					Amount      int64 `json:"amount,string"`
					Age         int64 `json:"age_ms"`
					SameAdmin   *bool `json:"same_admin"`
					SameNetwork *bool `json:"same_network"`
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &suite); err != nil {
		t.Fatal(err)
	}
	if suite.Protocol != "CPS-011" || len(suite.Cases) != 34 {
		t.Fatal("unexpected dual-control suite")
	}
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "dual.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.DB().SetMaxOpenConns(1)
	exec := func(t *testing.T, sql string, args ...any) {
		t.Helper()
		if _, err := db.DB().ExecContext(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, `
 CREATE TEMP TABLE transactions AS SELECT * FROM main.transactions WHERE 0;
 CREATE TEMP TABLE pending_adjustments AS SELECT * FROM main.pending_adjustments WHERE 0;
 CREATE TEMP TABLE members AS SELECT * FROM main.members WHERE 0;
 CREATE TEMP TABLE role_assignments AS SELECT * FROM main.role_assignments WHERE 0;
 CREATE TEMP TABLE audit_events AS SELECT * FROM main.audit_events WHERE 0;
 CREATE TEMP TABLE audit_subjects AS SELECT * FROM main.audit_subjects WHERE 0;
 CREATE TEMP TABLE audit_heads(network_id TEXT PRIMARY KEY,seq INTEGER,hash TEXT);
 `)
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	s := &Service{cfg: Config{Clock: cpsFixtureClock{now}, IDs: uuidV7{}, PendingAdjustmentTTL: 7 * 24 * time.Hour}}
	for _, v := range suite.Cases {
		t.Run(v.ID, func(t *testing.T) {
			in := v.Input
			p := &principal{net: &domain.Network{ID: v.ID, Policy: domain.Policy{DualControlThreshold: in.Threshold}}, member: &domain.Member{ID: v.ID + "-0"}}
			if in.Operator {
				p.actor.System = true
				p.member = nil
			}
			for i := range in.Admins {
				id := fmt.Sprintf("%s-%d", v.ID, i)
				exec(t, "INSERT INTO members(id,status) VALUES(?,'active')", id)
				exec(t, "INSERT INTO role_assignments(id,network_id,member_id,role) VALUES(?,?,?,'admin')", id, v.ID, id)
			}
			for i, r := range in.History {
				net, actor := v.ID, v.ID+"-0"
				if r.SameNetwork != nil && !*r.SameNetwork {
					net = "other"
				}
				if r.SameAdmin != nil && !*r.SameAdmin {
					actor = "other"
				}
				id := fmt.Sprintf("%s-h%d", v.ID, i)
				kind, orig := "adjustment", ""
				switch r.Kind {
				case "credit", "debit":
				case "approved":
					exec(t, "INSERT INTO pending_adjustments(network_id,tx_id) VALUES(?,?)", net, id)
				case "trade":
					kind = "trade"
				case "trade-reversal", "adjustment-reversal":
					kind, orig = "reversal", id+"-original"
					originalKind := "adjustment"
					if r.Kind == "trade-reversal" {
						originalKind = "trade"
					}
					exec(t, "INSERT INTO transactions(network_id,id,kind) VALUES(?,?,?)", net, orig, originalKind)
				default:
					t.Fatalf("unknown history kind %q", r.Kind)
				}
				exec(t, "INSERT INTO transactions(network_id,id,kind,original_tx_id,created_by,amount,completed_at) VALUES(?,?,?,?,?,?,?)", net, id, kind, orig, actor, r.Amount, now.UnixMilli()-r.Age)
			}
			got := "pass"
			err := db.Update(t.Context(), func(tx repository.Tx) error {
				switch in.Command {
				case "raise":
					return checkLimitRaise(tx, p, now, "credit limit", "credit-limit", 0, in.Amount)
				case "reverse":
					return s.checkAdjustmentReversal(tx, p, &domain.Transaction{Kind: domain.KindAdjustment, Amount: in.Amount}, in.Amount)
				case "direct", "request":
					needs, why, err := s.adjustmentNeedsApproval(tx, p, in.Amount)
					if err != nil || !needs {
						return err
					}
					if in.Command == "direct" {
						return errApprovalRequired(why)
					}
					_, err = s.proposeAdjustment(tx, p, &domain.Member{ID: "target"}, AdjustInput{Amount: in.Amount, Direction: AdjustCredit, Reason: "fixture", IdempotencyKey: v.ID})
					got = "pending"
					return err
				default:
					return fmt.Errorf("unknown command %q", in.Command)
				}
			})
			if err != nil {
				got = string(domain.CodeOf(err))
			}
			if got != v.Expected {
				t.Fatalf("got %q (%v), want %q", got, err, v.Expected)
			}
		})
	}
}
