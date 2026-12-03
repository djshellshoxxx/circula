package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// DEC-014 two-person rule (addenda/SEC-013 decision 21): a session opened
// before migration 0031 has no request row and can never be confirmed, so an
// open one stops granting access at the upgrade, its grants included, and is
// listed for the lazy close. An ended session keeps its history unchanged.
func TestMigration0031LegacyOpenSessionIsNotLive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	ctx := context.Background()
	legacy := testutil.Must(store.OpenAtVersion(ctx, path, 30))
	seedV1Ledger(t, legacy.DB())
	now := time.Now().UTC().Truncate(time.Millisecond)
	opened, expires := now.Add(-time.Hour).UnixMilli(), now.Add(time.Hour).UnixMilli()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO break_glass_sessions(id,network_id,operator_label,reason,opened_at,expires_at) VALUES ('bg-open','n1','Olga','r',?,?)`, []any{opened, expires}},
		{`INSERT INTO break_glass_sessions(id,network_id,operator_label,reason,opened_at,expires_at,closed_at,closed_reason)
			VALUES ('bg-done','n1','Olga','r',?,?,?,'closed by operator')`, []any{opened - 1, expires, opened + 10}},
		{`INSERT INTO break_glass_grants(id,session_id,network_id,member_id,role,granted_at) VALUES ('g1','bg-open','n1','m1','admin',?)`, []any{opened}},
	} {
		if _, err := legacy.DB().Exec(q.sql, q.args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	testutil.Must(0, legacy.Close())

	st := testutil.Must(store.Open(ctx, path))
	defer func() { _ = st.Close() }()
	if err := st.View(ctx, func(tx store.Tx) error {
		live, err := tx.LiveBreakGlass("n1", now)
		if err != nil {
			return err
		}
		if len(live) != 0 {
			t.Errorf("a legacy open session is live after the upgrade: %+v", live[0])
		}
		roles, err := tx.LiveBreakGlassRoles("n1", "m1", now)
		if err != nil {
			return err
		}
		if len(roles) != 0 {
			t.Errorf("a legacy grant still applies after the upgrade: %v", roles)
		}
		lapsed, err := tx.UnconfirmedOpenBreakGlass(now, 10)
		if err != nil {
			return err
		}
		if len(lapsed) != 1 || lapsed[0].ID != "bg-open" || lapsed[0].ConfirmBy != nil {
			t.Errorf("lapse list = %+v, want only the open legacy session", lapsed)
		}
		done, err := tx.GetBreakGlass("bg-done")
		if err != nil {
			return err
		}
		if done.Status(now) != "closed" || done.ConfirmedAt != nil || done.ClosedAt == nil {
			t.Errorf("ended legacy session changed: %+v", done)
		}
		if got := testutil.Must(tx.CountPlatformOperators()); got != 0 {
			t.Errorf("upgrade enrolled %d operators", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
