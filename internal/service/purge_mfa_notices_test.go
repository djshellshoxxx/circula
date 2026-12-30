package service_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-007: Purge removes expired and used MFA challenges while retaining live ones.
func TestPurgeMFAChallenges(t *testing.T) {
	e := tu.NewEnv(t)
	a := e.Person("ana@example.org")
	secret, _ := enrol(t, e, a)

	// Two pending login challenges: complete one (marks used_at = now) and leave one live.
	rUsed := login(e, "ana@example.org")
	if rUsed.MFAChallenge == "" {
		t.Fatal("expected MFA challenge for first login")
	}
	rLive := login(e, "ana@example.org")
	if rLive.MFAChallenge == "" {
		t.Fatal("expected MFA challenge for second login")
	}
	tu.Must2(e.Svc.CompleteMFA(e.Ctx, rUsed.MFAChallenge, totpAt(t, secret, now(e))))
	if got := count(t, e, `SELECT COUNT(*) FROM mfa_challenges`); got != 2 {
		t.Fatalf("expected 2 mfa_challenges before purge, got %d", got)
	}

	// Purge at t0 removes the used challenge but preserves the live challenge.
	rep := tu.Must(e.Svc.Purge(e.Ctx))
	if rep.MFAChallenges != 1 {
		t.Fatalf("first purge MFAChallenges = %d, want 1", rep.MFAChallenges)
	}
	if got := count(t, e, `SELECT COUNT(*) FROM mfa_challenges`); got != 1 {
		t.Fatalf("expected 1 live challenge remaining, got %d", got)
	}

	// Still live 4 minutes later: Purge removes nothing.
	e.Clock.Advance(4 * time.Minute)
	rep = tu.Must(e.Svc.Purge(e.Ctx))
	if rep.MFAChallenges != 0 {
		t.Fatalf("purge before expiry removed %d challenges, want 0", rep.MFAChallenges)
	}

	// Past the 5-minute TTL: Purge removes the expired challenge and is idempotent.
	e.Clock.Advance(2 * time.Minute)
	rep = tu.Must(e.Svc.Purge(e.Ctx))
	if rep.MFAChallenges != 1 {
		t.Fatalf("purge after expiry MFAChallenges = %d, want 1", rep.MFAChallenges)
	}
	if got := count(t, e, `SELECT COUNT(*) FROM mfa_challenges`); got != 0 {
		t.Fatalf("expected 0 challenges remaining, got %d", got)
	}
	if again := tu.Must(e.Svc.Purge(e.Ctx)); again.MFAChallenges != 0 {
		t.Fatalf("second purge MFAChallenges = %d, want 0", again.MFAChallenges)
	}
}

// SEC-012: Purge removes acknowledged security notices older than NotificationRetentionDays
// while retaining recently acknowledged and all unseen notices.
func TestPurgeSecurityNotices(t *testing.T) {
	e := tu.NewEnv(t)
	a := e.Person("ana@example.org")

	// Notice 1: created and acknowledged at t0.
	tu.Must2(e.Svc.CreateAPIToken(e.Ctx, a, service.TokenInput{Name: "old-seen", Scopes: []domain.Scope{domain.ScopeRead}}))
	if n := tu.Must(e.Svc.AckSecurityNotices(e.Ctx, a)); n != 1 {
		t.Fatalf("ack first notice = %d, want 1", n)
	}

	// Notice 2: created and acknowledged 10 days later.
	e.Clock.Advance(10 * 24 * time.Hour)
	tu.Must2(e.Svc.CreateAPIToken(e.Ctx, a, service.TokenInput{Name: "recent-seen", Scopes: []domain.Scope{domain.ScopeRead}}))
	if n := tu.Must(e.Svc.AckSecurityNotices(e.Ctx, a)); n != 1 {
		t.Fatalf("ack second notice = %d, want 1", n)
	}

	// Notice 3: created at t0+10d and left unseen.
	tu.Must2(e.Svc.CreateAPIToken(e.Ctx, a, service.TokenInput{Name: "still-unseen", Scopes: []domain.Scope{domain.ScopeRead}}))

	// At exactly t0 + 90d, seen_at == cutoff, so strictly-before retention keeps all three.
	e.Clock.Advance((service.NotificationRetentionDays - 10) * 24 * time.Hour)
	rep := tu.Must(e.Svc.Purge(e.Ctx))
	if rep.SecurityNotices != 0 {
		t.Fatalf("purge at exact boundary SecurityNotices = %d, want 0", rep.SecurityNotices)
	}

	// One second past 90d: only notice 1 is purged; notice 2 (80d old) and notice 3 (unseen) remain.
	e.Clock.Advance(time.Second)
	rep = tu.Must(e.Svc.Purge(e.Ctx))
	if rep.SecurityNotices != 1 {
		t.Fatalf("purge past 90d SecurityNotices = %d, want 1", rep.SecurityNotices)
	}
	remaining := tu.Must(e.Svc.ListSecurityNotices(e.Ctx, a, false))
	if len(remaining) != 2 {
		t.Fatalf("remaining notices = %d, want 2", len(remaining))
	}

	// Advance another 11 days (>90d after notice 2, >100d after notice 3): notice 2 goes, unseen notice 3 stays.
	e.Clock.Advance(11 * 24 * time.Hour)
	rep = tu.Must(e.Svc.Purge(e.Ctx))
	if rep.SecurityNotices != 1 {
		t.Fatalf("purge past 101d SecurityNotices = %d, want 1", rep.SecurityNotices)
	}
	remaining = tu.Must(e.Svc.ListSecurityNotices(e.Ctx, a, false))
	if len(remaining) != 1 || remaining[0].Detail != "still-unseen" || remaining[0].SeenAt != nil {
		t.Fatalf("expected only unseen notice to remain, got %+v", remaining)
	}
}

// SEC-007 / SEC-012: Purge drains more than one purgeBatch (1000 rows) cleanly in bounded batches.
func TestPurgeMFAChallengesAndNoticesBatchLoop(t *testing.T) {
	e := tu.NewEnv(t)
	a := e.Person("ana@example.org")

	const total = 1005
	past := now(e).Add(-(service.NotificationRetentionDays + 5) * 24 * time.Hour).UnixMilli()
	tx, err := e.Store.DB().Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := range total {
		if _, err := tx.Exec(
			`INSERT INTO mfa_challenges(id_hash, person_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
			fmt.Sprintf("expired-ch-%04d", i), a.PersonID, past-60000, past,
		); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
		if _, err := tx.Exec(
			`INSERT INTO security_notices(id, person_id, kind, created_at, seen_at, detail) VALUES (?, ?, ?, ?, ?, ?)`,
			fmt.Sprintf("seen-notice-%04d", i), a.PersonID, domain.NoticeTokenCreated, past-1000, past, "batch",
		); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	rep := tu.Must(e.Svc.Purge(e.Ctx))
	if rep.MFAChallenges != total {
		t.Fatalf("batched purge MFAChallenges = %d, want %d", rep.MFAChallenges, total)
	}
	if rep.SecurityNotices != total {
		t.Fatalf("batched purge SecurityNotices = %d, want %d", rep.SecurityNotices, total)
	}
	if got := count(t, e, `SELECT COUNT(*) FROM mfa_challenges`); got != 0 {
		t.Fatalf("mfa_challenges left after batch purge: %d", got)
	}
	if got := count(t, e, `SELECT COUNT(*) FROM security_notices`); got != 0 {
		t.Fatalf("security_notices left after batch purge: %d", got)
	}
}

// SEC-018: Erasing an unused person deletes all ephemeral mfa_challenges rows for that person.
func TestErasePersonWipesMFAChallenges(t *testing.T) {
	w, _ := erasureWorld(t)
	secret, _ := enrol(t, w.Env, w.a)

	// Issue a live MFA challenge before departing and erasing.
	res := login(w.Env, anaLogin)
	if res.MFAChallenge == "" {
		t.Fatal("expected MFA challenge")
	}
	if got := count(t, w.Env, `SELECT COUNT(*) FROM mfa_challenges WHERE person_id = ?`, w.a.PersonID); got != 1 {
		t.Fatalf("expected 1 mfa_challenge before erasure, got %d", got)
	}

	w.depart(w.admin, w.aM)
	rep := tu.Must(w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "self erasure", pw))
	if !rep.PersonErased {
		t.Fatal("expected PersonErased to be true")
	}

	if got := count(t, w.Env, `SELECT COUNT(*) FROM mfa_challenges WHERE person_id = ?`, w.a.PersonID); got != 0 {
		t.Fatalf("expected 0 mfa_challenges after person erasure, got %d", got)
	}
	// The previously issued challenge must no longer complete login.
	if _, _, err := w.Svc.CompleteMFA(w.Ctx, res.MFAChallenge, totpAt(t, secret, now(w.Env))); err == nil {
		t.Fatal("erased person's MFA challenge still completed login")
	}
}
