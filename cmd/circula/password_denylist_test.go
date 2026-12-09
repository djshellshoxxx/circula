package main

import (
	"context"
	"crypto/sha1" //nolint:gosec // the list format is SHA-1 digests
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
)

func writeDenylist(t *testing.T, pws ...string) string {
	t.Helper()
	var ds []string
	for _, p := range pws {
		s := sha1.Sum([]byte(p)) //nolint:gosec // list format
		ds = append(ds, strings.ToUpper(hex.EncodeToString(s[:]))+":42")
	}
	sort.Strings(ds)
	path := filepath.Join(t.TempDir(), "pwned.txt")
	if err := os.WriteFile(path, []byte(strings.Join(ds, "\r\n")+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// SEC-002: with password-denylist-file set, the service refuses a listed
// password at registration and accepts an unlisted one; without it the same
// password is accepted.
func TestPasswordDenylistRefusesListedPasswords(t *testing.T) {
	const listed, unlisted = "listed breached passphrase", "an unlisted long passphrase"
	list := writeDenylist(t, listed, "another listed passphrase")
	ctx := context.Background()
	for _, tc := range []struct {
		name       string
		file       string
		wantRefuse bool
	}{{"with list", list, true}, {"without list", "", false}} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, _, err := resolveWith(t, nil, baseEnv(t, map[string]string{envName("password-denylist-file"): tc.file}))
			if err != nil {
				t.Fatal(err)
			}
			st, err := store.Open(ctx, filepath.Join(t.TempDir(), "c.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			svc, cleanup, err := newServiceWithCleanup(st, cfg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(cleanup)
			_, err = svc.RegisterPerson(ctx, service.RegisterInput{Login: "denied01", Password: listed})
			if refused := domain.CodeOf(err) == domain.CodeValidation; refused != tc.wantRefuse || (err != nil && !refused) {
				t.Fatalf("listed password: err = %v, want refused = %v", err, tc.wantRefuse)
			}
			if _, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "allowed01", Password: unlisted}); err != nil {
				t.Fatalf("unlisted password refused: %v", err)
			}
		})
	}
}

// A file that is not a sorted digest list is a configuration error, so a
// wrong path (for example a plaintext word list) cannot silently do nothing.
func TestPasswordDenylistRejectsMalformedFile(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "words.txt")
	if err := os.WriteFile(bad, []byte("password\n123456\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bad, filepath.Join(t.TempDir(), "missing.txt")} {
		_, _, err := resolveWith(t, nil, baseEnv(t, map[string]string{envName("password-denylist-file"): path}))
		if err == nil || !strings.Contains(err.Error(), "password-denylist-file") {
			t.Fatalf("%s: err = %v, want a password-denylist-file error", path, err)
		}
	}
}

// A lookup failure after start-up (the file was overwritten with garbage)
// refuses the password instead of skipping the check.
func TestPasswordDenylistFailsClosed(t *testing.T) {
	path := writeDenylist(t, "one listed passphrase", "two listed passphrase", "three listed phrase")
	l, err := openPasswordDenylist(path)
	if err != nil {
		t.Fatal(err)
	}
	// Closed before the temporary directory is removed (Windows cannot delete an open file).
	t.Cleanup(func() { _ = l.Close() })
	denied := denylistLookup(l)
	if denied("not on the list at all") {
		t.Fatal("unlisted password denied before damage")
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("z", int(fi.Size()))), 0o600); err != nil {
		t.Fatal(err)
	}
	if !denied("not on the list at all") {
		t.Fatal("lookup error did not refuse the password")
	}
}
