package store_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/store"
)

var inspectOpsNow = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

func fileHashIfExists(t *testing.T, path string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), true
}

func TestInspectDBHealthMissingFile(t *testing.T) {
	ctx := context.Background()
	_, err := store.InspectDBHealthAt(ctx, filepath.Join(t.TempDir(), "missing.db"), inspectOpsNow)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing file: got err=%v, want fs.ErrNotExist", err)
	}
}

func TestInspectDBHealthHealthyAndReadOnly(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "circula.db")

	s, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	db := s.DB()
	nowMS := inspectOpsNow.UnixMilli()

	// Seed a person, 3 networks (active, suspended, closed), members, break-glass,
	// admin recovery requests, and deferred erasures.
	secretCanaryLogin := "canary_member_login_9842"
	secretCanaryName := "Canary Private Display Name"
	stmts := []struct {
		q    string
		args []any
	}{
		{`INSERT INTO persons(id,login,password_hash,created_at) VALUES ('p1', ?, '$argon2id$dummy', ?)`, []any{secretCanaryLogin, nowMS}},
		{`INSERT INTO networks(id,name,slug,status,ledger_seq,created_at) VALUES ('n-act','Active Net','active-net','active',0,?)`, []any{nowMS}},
		{`INSERT INTO networks(id,name,slug,status,ledger_seq,created_at) VALUES ('n-sus','Suspended Net','suspended-net','active',0,?)`, []any{nowMS}},
		{`INSERT INTO networks(id,name,slug,status,ledger_seq,created_at) VALUES ('n-cls','Closed Net','closed-net','closed',0,?)`, []any{nowMS}},
		{`INSERT INTO network_suspensions(network_id,kind,category,reason,suspended_by,suspended_at) VALUES ('n-sus','platform','safety','audit hold','op1',?)`, []any{nowMS}},
		{`INSERT INTO members(id,network_id,person_id,display_name,status,join_method,joined_at) VALUES ('m1','n-act','p1',?,'active','founder',?)`, []any{secretCanaryName, nowMS}},
		{`INSERT INTO members(id,network_id,person_id,display_name,status,join_method,joined_at) VALUES ('m2','n-sus','p1',?,'active','founder',?)`, []any{secretCanaryName, nowMS}},
		// Break-glass: 1 live, 1 expired, 1 closed.
		{`INSERT INTO break_glass_sessions(id,network_id,operator_label,reason,opened_at,expires_at) VALUES ('bg-live','n-act','op1','incident',?,?)`, []any{nowMS - 1000, nowMS + 3600_000}},
		{`INSERT INTO break_glass_sessions(id,network_id,operator_label,reason,opened_at,expires_at) VALUES ('bg-exp','n-act','op1','old',?,?)`, []any{nowMS - 7200_000, nowMS - 1000}},
		{`INSERT INTO break_glass_sessions(id,network_id,operator_label,reason,opened_at,expires_at,closed_at,closed_reason) VALUES ('bg-cls','n-act','op1','done',?,?,?,'closed')`, []any{nowMS - 1000, nowMS + 3600_000, nowMS - 500}},
		// Admin recovery: 1 open (requested), 1 closed (denied).
		{`INSERT INTO admin_recovery_requests(id,network_id,requester_member_id,status,requested_at,expires_at) VALUES ('ar-open','n-act','m1','requested',?,?)`, []any{nowMS - 1000, nowMS + 86400_000}},
		{`INSERT INTO admin_recovery_requests(id,network_id,requester_member_id,status,requested_at,expires_at) VALUES ('ar-done','n-sus','m2','requested',?,?)`, []any{nowMS - 2000, nowMS + 86400_000}},
		{`UPDATE admin_recovery_requests SET status='refused', closed_by='op1', closed_reason='no', closed_at=? WHERE id='ar-done'`, []any{nowMS - 1000}},
		// Deferred erasures: 1 pending, 1 completed.
		{`INSERT INTO erasure_deferrals(id,network_id,member_id,person_id,requested_at,reason_code,requested_by) VALUES ('ed-pend','n-act','m1','p1',?,'open_dispute','self')`, []any{nowMS}},
		{`INSERT INTO erasure_deferrals(id,network_id,member_id,person_id,requested_at,reason_code,requested_by) VALUES ('ed-done','n-sus','m2','p1',?,'open_dispute','self')`, []any{nowMS}},
		{`INSERT INTO erasure_deferral_outcomes(deferral_id,outcome,done_at) VALUES ('ed-done','done',?)`, []any{nowMS}},
	}
	for _, st := range stmts {
		if _, err := db.ExecContext(ctx, st.q, st.args...); err != nil {
			t.Fatalf("seed %q: %v", st.q, err)
		}
	}

	// Keep the writer connection open so uncheckpointed WAL frames remain on disk,
	// proving InspectDBHealthAt never checkpoints WAL or writes to the database.
	dbBefore, _ := fileHashIfExists(t, path)
	walBefore, walExisted := fileHashIfExists(t, path+"-wal")

	rep, err := store.InspectDBHealthAt(ctx, path, inspectOpsNow)
	if err != nil {
		t.Fatalf("InspectDBHealthAt: %v", err)
	}
	dbAfter, _ := fileHashIfExists(t, path)
	walAfter, _ := fileHashIfExists(t, path+"-wal")
	if dbBefore != dbAfter {
		t.Fatalf("InspectDBHealthAt modified database file bytes")
	}
	if walExisted && walBefore != walAfter {
		t.Fatalf("InspectDBHealthAt modified or checkpointed WAL file")
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	if !rep.IntegrityOK || rep.IntegrityCheck != "ok" {
		t.Errorf("integrity = %q (ok=%v), want ok", rep.IntegrityCheck, rep.IntegrityOK)
	}
	if rep.ForeignKeyViolations != 0 {
		t.Errorf("fk violations = %d, want 0", rep.ForeignKeyViolations)
	}
	if rep.JournalMode != "wal" {
		t.Errorf("journal_mode = %q, want wal", rep.JournalMode)
	}
	if rep.PageSize <= 0 || rep.PageCount <= 0 {
		t.Errorf("page_size=%d page_count=%d, want > 0", rep.PageSize, rep.PageCount)
	}
	if rep.StorageBytes != rep.PageSize*rep.PageCount {
		t.Errorf("storage_bytes=%d, want %d", rep.StorageBytes, rep.PageSize*rep.PageCount)
	}
	if rep.FreelistBytes != rep.PageSize*rep.FreelistCount {
		t.Errorf("freelist_bytes=%d, want %d", rep.FreelistBytes, rep.PageSize*rep.FreelistCount)
	}
	if !rep.Schema.Exists || rep.Schema.Applied != store.SchemaVersion() || rep.Schema.Pending() != 0 {
		t.Errorf("schema = %+v, want current v%d", rep.Schema, store.SchemaVersion())
	}
	want := store.OperationalCounts{
		TotalNetworks:           3,
		ActiveNetworks:          1,
		SuspendedNetworks:       1,
		ClosedNetworks:          1,
		LiveBreakGlassSessions:  1,
		OpenAdminRecoveryReqs:   1,
		PendingDeferredErasures: 1,
	}
	if rep.Counts != want {
		t.Errorf("counts = %+v, want %+v", rep.Counts, want)
	}

	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, forbidden := range []string{secretCanaryLogin, secretCanaryName, "Active Net", "active-net", "$argon2id$"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("DBHealthReport leaked %q in JSON output: %s", forbidden, body)
		}
	}

	// On Unix, prove InspectDBHealthAt works even on a chmod 0400 read-only file.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o400); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
		roRep, err := store.InspectDBHealthAt(ctx, path, inspectOpsNow)
		if err != nil {
			t.Fatalf("InspectDBHealthAt on 0400 db failed: %v", err)
		}
		if !roRep.IntegrityOK || roRep.Counts != want {
			t.Fatalf("0400 report mismatch: %+v", roRep)
		}
	}
}

func TestInspectDBHealthOlderSchemaGraceful(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v1.db")

	s, err := store.OpenAtVersion(ctx, path, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO networks(id,name,slug,status,ledger_seq,created_at) VALUES ('n1','Legacy','legacy','active',0,?)`, inspectOpsNow.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	rep, err := store.InspectDBHealthAt(ctx, path, inspectOpsNow)
	if err != nil {
		t.Fatalf("InspectDBHealthAt on v1 schema: %v", err)
	}
	if !rep.IntegrityOK {
		t.Errorf("integrity = %q, want ok", rep.IntegrityCheck)
	}
	if rep.Schema.Applied != 1 || rep.Schema.Pending() != store.SchemaVersion()-1 {
		t.Errorf("schema = %+v, want applied=1 pending=%d", rep.Schema, store.SchemaVersion()-1)
	}
	if rep.Counts.TotalNetworks != 1 || rep.Counts.ActiveNetworks != 1 || rep.Counts.SuspendedNetworks != 0 {
		t.Errorf("counts = %+v, want total=1 active=1 suspended=0", rep.Counts)
	}
	if rep.Counts.LiveBreakGlassSessions != 0 || rep.Counts.OpenAdminRecoveryReqs != 0 || rep.Counts.PendingDeferredErasures != 0 {
		t.Errorf("newer-table counts should be 0 on v1 schema: %+v", rep.Counts)
	}
	// Verify DB was NOT migrated.
	afterSchema, err := store.InspectSchema(ctx, path)
	if err != nil || afterSchema.Applied != 1 {
		t.Fatalf("schema after inspect = %+v err=%v; must stay at v1", afterSchema, err)
	}
}

func TestInspectDBHealthDetectsForeignKeyViolation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "fk.db")

	s, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := store.OpenRaw(path)
	if err != nil {
		t.Fatal(err)
	}
	// OpenRaw has foreign_keys=0; insert a broken foreign key reference.
	if _, err := raw.ExecContext(ctx, `INSERT INTO accounts(id,network_id,member_id,is_system,balance) VALUES ('acc-orphan','no-such-net',NULL,1,0)`); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	rep, err := store.InspectDBHealthAt(ctx, path, inspectOpsNow)
	if err != nil {
		t.Fatalf("InspectDBHealthAt: %v", err)
	}
	if rep.ForeignKeyViolations < 1 {
		t.Fatalf("ForeignKeyViolations = %d, want >= 1", rep.ForeignKeyViolations)
	}
	b, _ := json.Marshal(rep)
	if strings.Contains(string(b), "acc-orphan") || strings.Contains(string(b), "no-such-net") {
		t.Fatalf("foreign key check leaked row identifiers: %s", string(b))
	}
}

func TestInspectDBHealthDetectsCorruption(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "corrupt.db")
	if err := os.WriteFile(path, []byte("not a valid sqlite database file contents"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := store.InspectDBHealthAt(ctx, path, inspectOpsNow)
	if err == nil && rep.IntegrityOK {
		t.Fatalf("corrupt database unexpectedly passed: %+v", rep)
	}
}

func TestInspectSchemaReadOnlyQueryOnly(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	// Missing file.
	missing, err := store.InspectSchemaReadOnly(ctx, filepath.Join(dir, "missing.db"))
	if err != nil || missing.Exists || missing.Applied != 0 || missing.Known != store.SchemaVersion() {
		t.Fatalf("missing InspectSchemaReadOnly = %+v, err=%v", missing, err)
	}

	// Empty SQLite file without schema_migrations table.
	emptyPath := filepath.Join(dir, "empty.db")
	raw, err := store.OpenRaw(emptyPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `CREATE TABLE t (id INTEGER PRIMARY KEY)`); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	emptyState, err := store.InspectSchemaReadOnly(ctx, emptyPath)
	if err != nil || !emptyState.Exists || emptyState.Applied != 0 {
		t.Fatalf("empty InspectSchemaReadOnly = %+v, err=%v", emptyState, err)
	}

	// Live WAL database + chmod 0400 read-only file.
	path := filepath.Join(dir, "live.db")
	s, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO networks(id,name,slug,status,ledger_seq,created_at) VALUES ('n1','Net','net','active',0,?)`, inspectOpsNow.UnixMilli()); err != nil {
		_ = s.Close()
		t.Fatal(err)
	}
	dbBefore, _ := fileHashIfExists(t, path)
	walBefore, walExisted := fileHashIfExists(t, path+"-wal")

	liveState, err := store.InspectSchemaReadOnly(ctx, path)
	if err != nil || !liveState.Exists || liveState.Applied != store.SchemaVersion() {
		_ = s.Close()
		t.Fatalf("live InspectSchemaReadOnly = %+v, err=%v", liveState, err)
	}
	dbAfter, _ := fileHashIfExists(t, path)
	walAfter, _ := fileHashIfExists(t, path+"-wal")
	if dbBefore != dbAfter || (walExisted && walBefore != walAfter) {
		_ = s.Close()
		t.Fatal("InspectSchemaReadOnly modified database or WAL")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o400); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
		roState, err := store.InspectSchemaReadOnly(ctx, path)
		if err != nil || !roState.Exists || roState.Applied != store.SchemaVersion() {
			t.Fatalf("0400 InspectSchemaReadOnly = %+v, err=%v", roState, err)
		}
	}
}
