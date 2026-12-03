package service_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/passwordwork"
	store "github.com/djshellshoxxx/circula/internal/repository"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"golang.org/x/crypto/argon2"
)

// SEC-001 / SEC-005: a correct sign-in replaces a hash written with other
// Argon2id parameters than the current ones; nothing else changes.

const zqRehashPW = "Zq81canary rehash passphrase"

var legacyParams = service.Argon2Params{MemoryKiB: 64, Time: 2, Threads: 1, KeyLen: 16, SaltLen: 8}

// oldHash is a PHC string for password under p, as an earlier release wrote it.
func oldHash(t *testing.T, password string, p service.Argon2Params) string {
	t.Helper()
	salt := make([]byte, p.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		t.Fatal(err)
	}
	key := argon2.IDKey([]byte(password), salt, p.Time, p.MemoryKiB, p.Threads, p.KeyLen)
	enc := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.MemoryKiB, p.Time, p.Threads, enc(salt), enc(key))
}

func storedHash(t *testing.T, e *tu.Env, id string) string {
	t.Helper()
	var h string
	if err := e.Store.DB().QueryRow(`SELECT password_hash FROM persons WHERE id = ?`, id).Scan(&h); err != nil {
		t.Fatal(err)
	}
	return h
}

func setHash(t *testing.T, e *tu.Env, id, h string) {
	t.Helper()
	if err := e.Store.Update(e.Ctx, func(tx store.Tx) error { return tx.SetPasswordHash(id, h) }); err != nil {
		t.Fatal(err)
	}
}

func TestSignInUpgradesOldParameterHash(t *testing.T) {
	e := tu.NewEnv(t)
	a := e.Person("ana@example.org")
	old := oldHash(t, pw, legacyParams)
	setHash(t, e, a.PersonID, old)
	tok, _, err := e.Svc.Login(e.Ctx, "ana@example.org", pw)
	if err != nil {
		t.Fatal(err)
	}
	got := storedHash(t, e, a.PersonID)
	if got == old || !strings.Contains(got, "m=64,t=1,p=1$") {
		t.Fatalf("hash not upgraded to the current parameters: %q", got)
	}
	// Same password, so the session just issued and a second sign-in still work.
	if _, err := e.Svc.Authenticate(e.Ctx, tok); err != nil {
		t.Fatalf("session revoked by the upgrade: %v", err)
	}
	if _, _, err := e.Svc.Login(e.Ctx, "ana@example.org", pw); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT COUNT(*) FROM audit_events WHERE action LIKE '%password%'`); n != 0 {
		t.Errorf("the upgrade wrote %d password audit rows", n)
	}
}

func TestSignInKeepsCurrentParameterHash(t *testing.T) {
	e := tu.NewEnv(t)
	a := e.Person("ana@example.org")
	before := storedHash(t, e, a.PersonID)
	var evals atomic.Int32
	stop := service.ObserveArgon2(func(service.Argon2Params) { evals.Add(1) })
	_, _, err := e.Svc.Login(e.Ctx, "ana@example.org", pw)
	stop()
	if err != nil {
		t.Fatal(err)
	}
	if storedHash(t, e, a.PersonID) != before {
		t.Error("a current-parameter hash was replaced")
	}
	if evals.Load() != 1 {
		t.Errorf("argon2 evaluations = %d, want 1", evals.Load())
	}
}

func TestWrongPasswordDoesNotUpgrade(t *testing.T) {
	e := tu.NewEnv(t)
	a := e.Person("ana@example.org")
	old := oldHash(t, pw, legacyParams)
	setHash(t, e, a.PersonID, old)
	if _, _, err := e.Svc.Login(e.Ctx, "ana@example.org", zqRehashPW); err == nil {
		t.Fatal("wrong password accepted")
	}
	if storedHash(t, e, a.PersonID) != old {
		t.Error("a wrong password changed the stored hash")
	}
}

func TestMFAPendingSignInUpgradesOnlyAfterCorrectPassword(t *testing.T) {
	e := tu.NewEnv(t)
	a := e.Person("ana@example.org")
	enrol(t, e, a)
	old := oldHash(t, pw, legacyParams)
	setHash(t, e, a.PersonID, old)
	if _, err := e.Svc.LoginStep(e.Ctx, "ana@example.org", zqRehashPW); err == nil {
		t.Fatal("wrong password accepted")
	}
	if storedHash(t, e, a.PersonID) != old {
		t.Fatal("a wrong password upgraded the hash")
	}
	r, err := e.Svc.LoginStep(e.Ctx, "ana@example.org", pw)
	if err != nil || r.MFAChallenge == "" {
		t.Fatalf("login step: %v %+v", err, r)
	}
	if got := storedHash(t, e, a.PersonID); got == old || !strings.Contains(got, "t=1,p=1$") {
		t.Errorf("hash not upgraded while the second factor is pending: %q", got)
	}
}

func TestSignInUpgradeUsesTheHeldAdmissionSlot(t *testing.T) {
	// One slot only: a second Acquire inside the upgrade would never return.
	e := tu.NewEnvConfig(t, nil, func(c *service.Config) { c.PasswordWork = tu.Must(passwordwork.New(1)) })
	a := e.Person("ana@example.org")
	setHash(t, e, a.PersonID, oldHash(t, pw, legacyParams))
	var evals atomic.Int32
	stop := service.ObserveArgon2(func(service.Argon2Params) { evals.Add(1) })
	defer stop()
	ctx, cancel := context.WithTimeout(e.Ctx, 10*time.Second)
	defer cancel()
	if _, err := e.Svc.LoginStep(ctx, "ana@example.org", pw); err != nil {
		t.Fatal(err)
	}
	if evals.Load() != 2 { // verify + re-hash, one ticket
		t.Errorf("argon2 evaluations = %d, want 2", evals.Load())
	}
	if !strings.Contains(storedHash(t, e, a.PersonID), "t=1,p=1$") {
		t.Error("hash not upgraded")
	}
}

func TestSignInUpgradeDoesNotOverwriteConcurrentPasswordChange(t *testing.T) {
	e := tu.NewEnvConfig(t, nil, func(c *service.Config) { c.PasswordWork = tu.Must(passwordwork.New(2)) })
	a := e.Person("ana@example.org")
	setHash(t, e, a.PersonID, oldHash(t, pw, legacyParams))
	var n atomic.Int32
	var changeErr error
	stop := service.ObserveArgon2(func(service.Argon2Params) {
		// The second evaluation is the re-hash (current parameters): a
		// password change commits while it runs.
		if n.Add(1) == 2 {
			changeErr = e.Store.Update(e.Ctx, func(tx store.Tx) error {
				return tx.SetPasswordHash(a.PersonID, oldHash(t, zqRehashPW, legacyParams))
			})
		}
	})
	_, _, err := e.Svc.Login(e.Ctx, "ana@example.org", pw)
	stop()
	if changeErr != nil || err != nil {
		t.Fatalf("change %v, login %v", changeErr, err)
	}
	if _, _, err := e.Svc.Login(e.Ctx, "ana@example.org", zqRehashPW); err != nil {
		t.Fatalf("the concurrent change was overwritten: %v", err)
	}
	if _, _, err := e.Svc.Login(e.Ctx, "ana@example.org", pw); domain.CodeOf(err) != domain.CodeUnauthenticated {
		t.Fatalf("old password works again: %v", err)
	}
}
