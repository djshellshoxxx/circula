package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"
)

// OperationalCounts holds aggregate, non-PII operational counts read from a
// database. No member names, logins, emails, balances, or transaction payloads
// are read or returned.
type OperationalCounts struct {
	TotalNetworks           int64 `json:"total_networks"`
	ActiveNetworks          int64 `json:"active_networks"`
	SuspendedNetworks       int64 `json:"suspended_networks"`
	ClosedNetworks          int64 `json:"closed_networks"`
	LiveBreakGlassSessions  int64 `json:"live_break_glass_sessions"`
	OpenAdminRecoveryReqs   int64 `json:"open_admin_recovery_requests"`
	PendingDeferredErasures int64 `json:"pending_deferred_erasures"`
}

// DBHealthReport summarizes read-only SQLite integrity, pragma, storage page,
// schema, and aggregate non-PII operational metrics.
type DBHealthReport struct {
	Schema               SchemaState       `json:"schema"`
	IntegrityCheck       string            `json:"integrity_check"`
	IntegrityOK          bool              `json:"integrity_ok"`
	ForeignKeyViolations int64             `json:"foreign_key_violations"`
	JournalMode          string            `json:"journal_mode"`
	ForeignKeys          bool              `json:"foreign_keys"`
	SecureDelete         int               `json:"secure_delete"`
	PageSize             int64             `json:"page_size"`
	PageCount            int64             `json:"page_count"`
	FreelistCount        int64             `json:"freelist_count"`
	StorageBytes         int64             `json:"storage_bytes"`
	FreelistBytes        int64             `json:"freelist_bytes"`
	Counts               OperationalCounts `json:"operational_counts"`
}

// InspectSchemaReadOnly reads schema_migrations using OpenReadOnly(path), so
// it never writes, checkpoints WAL, or runs migrations. A missing file is
// reported with Exists false.
func InspectSchemaReadOnly(ctx context.Context, path string) (SchemaState, error) {
	known := SchemaVersion()
	if known < 0 {
		return SchemaState{}, errors.New("embedded migrations are invalid")
	}
	st := SchemaState{Known: known}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return st, nil
	} else if err != nil {
		return st, err
	}
	st.Exists = true
	db, err := OpenReadOnly(path)
	if err != nil {
		return st, err
	}
	defer func() { _ = db.Close() }()
	conn, err := db.Conn(ctx)
	if err != nil {
		return st, fmt.Errorf("connect read-only %s: %w", path, err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, `PRAGMA query_only = ON`); err != nil {
		return st, fmt.Errorf("enable query_only on %s: %w", path, err)
	}
	var applied int
	err = conn.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&applied)
	if err != nil && strings.Contains(err.Error(), "no such table") {
		applied, err = 0, nil
	}
	if err != nil {
		return st, fmt.Errorf("read schema version of %s: %w", path, err)
	}
	st.Applied = applied
	return st, nil
}

// InspectDBHealth inspects database integrity, pragmas, page counts, schema
// version, and aggregate non-PII operational counts using OpenReadOnly(path).
// It never writes, checkpoints WAL, or runs migrations.
func InspectDBHealth(ctx context.Context, path string) (*DBHealthReport, error) {
	return InspectDBHealthAt(ctx, path, time.Now().UTC())
}

// InspectDBHealthAt is InspectDBHealth evaluated at a caller-supplied UTC time.
func InspectDBHealthAt(ctx context.Context, path string, now time.Time) (*DBHealthReport, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	known := SchemaVersion()
	if known < 0 {
		return nil, errors.New("embedded migrations are invalid")
	}
	db, err := OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()

	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("connect read-only %s: %w", path, err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, `PRAGMA query_only = ON`); err != nil {
		return nil, fmt.Errorf("enable query_only on %s: %w", path, err)
	}

	rep := &DBHealthReport{
		Schema: SchemaState{Exists: true, Known: known},
	}

	// PRAGMA integrity_check: read first row and check whether additional rows exist.
	icRows, err := conn.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return nil, fmt.Errorf("integrity_check of %s: %w", path, err)
	}
	icCount := 0
	for icRows.Next() {
		var line string
		if err := icRows.Scan(&line); err != nil {
			_ = icRows.Close()
			return nil, fmt.Errorf("scan integrity_check of %s: %w", path, err)
		}
		if icCount == 0 {
			rep.IntegrityCheck = line
		}
		icCount++
	}
	if err := icRows.Err(); err != nil {
		_ = icRows.Close()
		return nil, fmt.Errorf("integrity_check rows of %s: %w", path, err)
	}
	_ = icRows.Close()
	rep.IntegrityOK = icCount == 1 && rep.IntegrityCheck == "ok"

	// PRAGMA foreign_key_check: count violations only (zero row identifiers / PII).
	fkRows, err := conn.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return nil, fmt.Errorf("foreign_key_check of %s: %w", path, err)
	}
	for fkRows.Next() {
		var tbl, rowid, parent, fkid sql.NullString
		if err := fkRows.Scan(&tbl, &rowid, &parent, &fkid); err != nil {
			_ = fkRows.Close()
			return nil, fmt.Errorf("scan foreign_key_check of %s: %w", path, err)
		}
		rep.ForeignKeyViolations++
	}
	if err := fkRows.Err(); err != nil {
		_ = fkRows.Close()
		return nil, fmt.Errorf("foreign_key_check rows of %s: %w", path, err)
	}
	_ = fkRows.Close()

	// Pragmas and storage page statistics.
	var jm string
	if err := conn.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&jm); err != nil {
		return nil, fmt.Errorf("PRAGMA journal_mode: %w", err)
	}
	rep.JournalMode = strings.ToLower(strings.TrimSpace(jm))

	var fk int
	if err := conn.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil {
		return nil, fmt.Errorf("PRAGMA foreign_keys: %w", err)
	}
	rep.ForeignKeys = fk == 1

	if err := conn.QueryRowContext(ctx, `PRAGMA secure_delete`).Scan(&rep.SecureDelete); err != nil {
		return nil, fmt.Errorf("PRAGMA secure_delete: %w", err)
	}
	if err := conn.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&rep.PageSize); err != nil {
		return nil, fmt.Errorf("PRAGMA page_size: %w", err)
	}
	if err := conn.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&rep.PageCount); err != nil {
		return nil, fmt.Errorf("PRAGMA page_count: %w", err)
	}
	if err := conn.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&rep.FreelistCount); err != nil {
		return nil, fmt.Errorf("PRAGMA freelist_count: %w", err)
	}
	rep.StorageBytes = rep.PageSize * rep.PageCount
	rep.FreelistBytes = rep.PageSize * rep.FreelistCount

	// Schema version (read-only).
	if hasMigrations, err := tableExistsRO(ctx, conn, "schema_migrations"); err != nil {
		return nil, err
	} else if hasMigrations {
		var applied int
		if err := conn.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&applied); err != nil {
			return nil, fmt.Errorf("read schema version: %w", err)
		}
		rep.Schema.Applied = applied
	}

	// Aggregate non-PII operational counts; missing tables on older schemas yield 0.
	if err := readOperationalCountsRO(ctx, conn, now.UTC(), &rep.Counts); err != nil {
		return nil, err
	}
	return rep, nil
}

func tableExistsRO(ctx context.Context, conn *sql.Conn, table string) (bool, error) {
	var n int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n); err != nil {
		return false, fmt.Errorf("check table %s: %w", table, err)
	}
	return n > 0, nil
}

func readOperationalCountsRO(ctx context.Context, conn *sql.Conn, now time.Time, out *OperationalCounts) error {
	if hasNets, err := tableExistsRO(ctx, conn, "networks"); err != nil {
		return err
	} else if hasNets {
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM networks`).Scan(&out.TotalNetworks); err != nil {
			return fmt.Errorf("count networks: %w", err)
		}
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM networks WHERE status = 'closed'`).Scan(&out.ClosedNetworks); err != nil {
			return fmt.Errorf("count closed networks: %w", err)
		}
		hasSusp, err := tableExistsRO(ctx, conn, "network_suspensions")
		if err != nil {
			return err
		}
		if hasSusp {
			if err := conn.QueryRowContext(ctx, `SELECT COUNT(DISTINCT ns.network_id) FROM network_suspensions ns
				JOIN networks n ON n.id = ns.network_id WHERE n.status != 'closed'`).Scan(&out.SuspendedNetworks); err != nil {
				return fmt.Errorf("count suspended networks: %w", err)
			}
			if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM networks n
				WHERE n.status = 'active' AND NOT EXISTS (SELECT 1 FROM network_suspensions ns WHERE ns.network_id = n.id)`).Scan(&out.ActiveNetworks); err != nil {
				return fmt.Errorf("count active networks: %w", err)
			}
		} else {
			if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM networks WHERE status = 'active'`).Scan(&out.ActiveNetworks); err != nil {
				return fmt.Errorf("count active networks: %w", err)
			}
		}
	}

	if hasBG, err := tableExistsRO(ctx, conn, "break_glass_sessions"); err != nil {
		return err
	} else if hasBG {
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM break_glass_sessions WHERE closed_at IS NULL AND expires_at > ?`,
			now.UnixMilli()).Scan(&out.LiveBreakGlassSessions); err != nil {
			return fmt.Errorf("count live break-glass sessions: %w", err)
		}
	}

	if hasAR, err := tableExistsRO(ctx, conn, "admin_recovery_requests"); err != nil {
		return err
	} else if hasAR {
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_recovery_requests WHERE status IN ('requested','approved','objection_period')`).Scan(&out.OpenAdminRecoveryReqs); err != nil {
			return fmt.Errorf("count open admin recovery requests: %w", err)
		}
	}

	if hasED, err := tableExistsRO(ctx, conn, "erasure_deferrals"); err != nil {
		return err
	} else if hasED {
		hasEDO, err := tableExistsRO(ctx, conn, "erasure_deferral_outcomes")
		if err != nil {
			return err
		}
		if hasEDO {
			if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM erasure_deferrals d
				WHERE NOT EXISTS (SELECT 1 FROM erasure_deferral_outcomes o WHERE o.deferral_id = d.id)`).Scan(&out.PendingDeferredErasures); err != nil {
				return fmt.Errorf("count pending deferred erasures: %w", err)
			}
		} else {
			if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM erasure_deferrals`).Scan(&out.PendingDeferredErasures); err != nil {
				return fmt.Errorf("count deferred erasures: %w", err)
			}
		}
	}
	return nil
}
