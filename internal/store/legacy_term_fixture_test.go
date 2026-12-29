package store_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/djshellshoxxx/circula/internal/store"
)

// Migrations 0030 and 0035 add the GOV-021 term table and authority delegation
// table, which the service reads during principal resolution and administrator
// counts. A fixture built at an earlier schema version with the service
// therefore needs those tables: addTermTableForFixture creates them for the
// fixture phase only, and dropTermTableBeforeUpgrade removes them before the
// migrations under test run, so each upgrade starts from the exact legacy schema.

func addTermTableForFixture(t *testing.T, s *store.SQLite) {
	t.Helper()
	for _, file := range []string{"0030_admin_recovery_term.sql", "0035_distributed_authority.sql"} {
		ddl, err := os.ReadFile(filepath.Join("migrations", file))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB().Exec(string(ddl)); err != nil {
			t.Fatalf("fixture migration %s: %v", file, err)
		}
	}
}

func dropTermTableBeforeUpgrade(t *testing.T, s *store.SQLite) {
	t.Helper()
	for _, tbl := range []string{"authority_delegations", "operator_auth_approvals", "operator_auth_requests", "operator_identities", "admin_recovery_terms"} {
		if _, err := s.DB().Exec(`DROP TABLE IF EXISTS ` + tbl); err != nil {
			t.Fatalf("drop fixture table %s: %v", tbl, err)
		}
	}
}
