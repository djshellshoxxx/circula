package store_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/djshellshoxxx/circula/internal/store"
)

// Migration 0030 adds the GOV-021 term table, and the service reads it on every
// administrator count. A fixture built at an earlier schema version with the
// service therefore needs the table: addTermTableForFixture creates it for the
// fixture phase only, and dropTermTableBeforeUpgrade removes it before the
// migrations under test run, so each upgrade starts from the exact legacy schema.

func addTermTableForFixture(t *testing.T, s *store.SQLite) {
	t.Helper()
	ddl, err := os.ReadFile(filepath.Join("migrations", "0030_admin_recovery_term.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(string(ddl)); err != nil {
		t.Fatalf("fixture term table: %v", err)
	}
}

func dropTermTableBeforeUpgrade(t *testing.T, s *store.SQLite) {
	t.Helper()
	if _, err := s.DB().Exec(`DROP TABLE IF EXISTS admin_recovery_terms`); err != nil {
		t.Fatalf("drop fixture term table: %v", err)
	}
}
