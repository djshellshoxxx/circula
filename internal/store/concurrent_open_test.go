package store_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"

	"github.com/djshellshoxxx/circula/internal/store"
)

// Several processes (or goroutines) may open one file that still needs
// migrating, for example a read-only operator command started while the
// server upgrades. Exactly one applies each migration; the others must see it
// recorded under the write lock and carry on instead of re-running its SQL,
// which fails with "duplicate column name" and aborts their start.
func TestConcurrentOpenAppliesEachMigrationOnce(t *testing.T) {
	for round := 0; round < 3; round++ {
		path := filepath.Join(t.TempDir(), "c.db")
		// Switching a brand-new file to WAL can fail at once with SQLITE_BUSY
		// when several connections race to do it (seen on Windows); that is
		// not what this test checks. Start from a WAL file that has no
		// migrations applied, as a server upgrade leaves it.
		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec(`PRAGMA journal_mode=WAL`); err != nil {
			t.Fatal(err)
		}
		if err := raw.Close(); err != nil {
			t.Fatal(err)
		}
		const openers = 6
		stores := make([]*store.SQLite, openers)
		errs := make([]error, openers)
		var wg sync.WaitGroup
		for i := 0; i < openers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				stores[i], errs[i] = store.Open(context.Background(), path)
			}()
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Errorf("round %d: concurrent open %d: %v", round, i, err)
			}
		}
		for _, s := range stores {
			if s != nil {
				_ = s.Close()
			}
		}
		s, err := store.Open(context.Background(), path)
		if err != nil {
			t.Fatalf("round %d: reopen: %v", round, err)
		}
		var n, max int
		if err := s.DB().QueryRow(`SELECT COUNT(*), MAX(version) FROM schema_migrations`).Scan(&n, &max); err != nil {
			t.Fatal(err)
		}
		if want := store.SchemaVersion(); n != want || max != want {
			t.Errorf("round %d: %d migration rows, max %d; want %d each", round, n, max, want)
		}
		_ = s.Close()
	}
}
