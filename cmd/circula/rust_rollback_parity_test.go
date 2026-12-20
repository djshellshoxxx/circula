package main

import (
	"testing"
	"time"
)

// These signed fixtures also drive the Rust anchored-backup verifier.
func TestRustRollbackParity(t *testing.T) {
	const base = "../../sdk/rust/crates/circula-crypto/tests/rollback-"
	key := []byte("rollback-parity-fixture")
	m, err := readManifest(base + "manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := checkManifestAuth(m, key); err != nil || !ok {
		t.Fatalf("manifest authentication: %v", err)
	}
	check := func(candidate Manifest, want bool) {
		t.Helper()
		err := CheckRestoreRollback(base+"anchor.json", &candidate, key, false)
		if (err == nil) != want {
			t.Fatalf("seq %d at %v: expected accepted=%t, got %v", candidate.BackupSeq, candidate.CreatedAt, want, err)
		}
	}
	check(*m, true)
	changed := *m
	changed.BackupSeq--
	check(changed, false)
	changed = *m
	changed.SchemaVersion++
	check(changed, false)
	changed.BackupSeq++
	check(changed, true)
	changed.CreatedAt = changed.CreatedAt.Add(-time.Nanosecond)
	check(changed, false)
}
