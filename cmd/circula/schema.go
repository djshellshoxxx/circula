package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
)

// This file is the storage boundary of the command (CMD-03, ARC-002). All
// SQLite-specific inspection lives in internal/store; these are the names the
// commands use. Besides serve.go (composition root), it is the only file here
// allowed to import internal/store (depguard rule "cmd" in .golangci.yml).
// Everything else the commands read or change goes through internal/service.

// schemaState describes the on-disk schema relative to this binary.
type schemaState = store.SchemaState

// dbHealthReport describes read-only SQLite health, storage and aggregate
// non-PII operational metrics.
type dbHealthReport = store.DBHealthReport

// operationalCounts describes non-PII operational aggregates from the database.
type operationalCounts = store.OperationalCounts

// Synchronous levels accepted by the db-synchronous setting (SA2-20).
const (
	syncNormal = store.SyncNormal
	syncFull   = store.SyncFull
)

// inspectSchema reads the schema state of the file at path without migrating.
func inspectSchema(ctx context.Context, path string) (schemaState, error) {
	if err := checkInterruptedRestore(ctx, path); err != nil {
		return schemaState{}, err
	}
	return store.InspectSchema(ctx, path)
}

// inspectSchemaReadOnly reads schema state via OpenReadOnly without migrating
// or checkpointing WAL.
func inspectSchemaReadOnly(ctx context.Context, path string) (schemaState, error) {
	if err := checkInterruptedRestore(ctx, path); err != nil {
		return schemaState{}, err
	}
	return store.InspectSchemaReadOnly(ctx, path)
}

// inspectDBHealth reads database integrity, pragmas, page counts and aggregate
// non-PII operational counts without writing, checkpointing WAL, or migrating.
func inspectDBHealth(ctx context.Context, path string) (*dbHealthReport, error) {
	if err := checkInterruptedRestore(ctx, path); err != nil {
		return nil, err
	}
	return store.InspectDBHealth(ctx, path)
}

// inspectDBHealthAt is inspectDBHealth evaluated at a caller-supplied UTC time.
func inspectDBHealthAt(ctx context.Context, path string, now time.Time) (*dbHealthReport, error) {
	if err := checkInterruptedRestore(ctx, path); err != nil {
		return nil, err
	}
	return store.InspectDBHealthAt(ctx, path, now)
}

// openRaw opens a SQLite file without applying migrations (inspection and
// online snapshots only).
func openRaw(path string) (*sql.DB, error) {
	if err := checkInterruptedRestore(context.Background(), path); err != nil {
		return nil, err
	}
	return store.OpenRaw(path)
}

// openReadOnly opens an existing SQLite file without write access (migration
// preflight).
func openReadOnly(path string) (*sql.DB, error) {
	if err := checkInterruptedRestore(context.Background(), path); err != nil {
		return nil, err
	}
	return store.OpenReadOnly(path)
}

// pendingMigrations names the migrations above version applied.
func pendingMigrations(applied int) ([]string, error) { return store.PendingMigrations(applied) }

// binarySchemaVersion is the highest schema version this binary knows.
func binarySchemaVersion() int { return store.SchemaVersion() }

// appliedSchemaVersion reads the schema version recorded in db.
func appliedSchemaVersion(ctx context.Context, db *sql.DB) (int, error) {
	return store.AppliedVersion(ctx, db)
}

// storeOptions maps the configuration to store.Options (SA2-20).
func storeOptions(cfg *Config) store.Options {
	return store.Options{Synchronous: cfg.Synchronous}
}

// openStore opens the database at path, applying pending migrations (the
// storage migration tool, ARC-002), with the configured options.
func openStore(ctx context.Context, path string, cfg *Config) (*store.SQLite, error) {
	if err := checkInterruptedRestore(ctx, path); err != nil {
		return nil, err
	}
	return store.OpenWith(ctx, path, storeOptions(cfg))
}

// openDatabase opens the configured database after checking that it exists
// and has no pending migrations. Commands that must not migrate use it.
// Callers must run the returned cleanup function when done so any open
// password-denylist handle is closed.
func openDatabase(ctx context.Context, cfg *Config) (*store.SQLite, *service.Service, func(), error) {
	state, err := inspectSchema(ctx, cfg.Database)
	if err != nil {
		return nil, nil, nil, err
	}
	if !state.Exists {
		return nil, nil, nil, fmt.Errorf("database %s does not exist", cfg.Database)
	}
	if err := state.CheckNotNewer(); err != nil {
		return nil, nil, nil, err
	}
	if state.Pending() > 0 {
		return nil, nil, nil, fmt.Errorf("database has %d pending migration(s); run `circula migrate` first", state.Pending())
	}
	st, err := openStore(ctx, cfg.Database, cfg)
	if err != nil {
		return nil, nil, nil, err
	}
	svc, cleanupSvc, err := newServiceWithCleanup(st, cfg)
	if err != nil {
		_ = st.Close()
		return nil, nil, nil, err
	}
	return st, svc, cleanupSvc, nil
}

// vacuumInto writes a consistent online snapshot of db to dest (which must
// not exist) without holding the write lock.
func vacuumInto(ctx context.Context, db *sql.DB, dest string) error {
	return store.VacuumInto(ctx, db, dest)
}

// integrityCheck runs PRAGMA integrity_check on a file and returns "ok" or the
// first reported problem.
func integrityCheck(ctx context.Context, path string) (string, error) {
	return store.IntegrityCheck(ctx, path)
}
