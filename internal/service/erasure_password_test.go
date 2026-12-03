package service_test

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/passwordwork"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-018 step-up: self erasure needs the current password, so a stolen
// session cannot destroy the owner's login.

func (w *world) notErased(t *testing.T) {
	t.Helper()
	m := tu.Must(w.Svc.GetMember(w.Ctx, w.admin, w.net.ID, w.aM.ID))
	if strings.HasPrefix(m.DisplayName, "Former member") {
		t.Fatal("the member was anonymised")
	}
	if _, _, err := w.Svc.Login(w.Ctx, anaLogin, pw); err != nil {
		t.Fatalf("login lost: %v", err)
	}
}

func TestEraseMyDataNeedsPassword(t *testing.T) {
	w, _ := erasureWorld(t)
	w.depart(w.admin, w.aM)
	for _, bad := range []string{"", "wrong wrong wrong"} {
		_, err := w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", bad)
		wantCode(t, err, domain.ErrValidation)
		var de *domain.Error
		if !errors.As(err, &de) || len(de.Fields) != 1 || de.Fields[0].Field != "password" {
			t.Fatalf("error not on the password field: %v", err)
		}
	}
	w.notErased(t)
	if n := count(t, w.Env, `SELECT COUNT(*) FROM member_erasures`); n != 0 {
		t.Fatalf("erasure records after refusals: %d", n)
	}
	if n := count(t, w.Env, `SELECT COUNT(*) FROM audit_events WHERE action = '`+domain.ActMemberAnonymised+`'`); n != 0 {
		t.Fatalf("audit events after refusals: %d", n)
	}
	rep := tu.Must(w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", pw))
	if !rep.PersonErased {
		t.Error("correct password did not erase")
	}
}

func TestEraseMyDataPasswordThrottle(t *testing.T) {
	w, _ := erasureWorld(t)
	w.depart(w.admin, w.aM)
	for i := 0; i < 5; i++ {
		_, err := w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", "wrong wrong wrong")
		wantCode(t, err, domain.ErrValidation)
	}
	// Locked: even the right password is refused unevaluated.
	_, err := w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", pw)
	wantCode(t, err, domain.ErrRateLimited)
	w.notErased(t)
	w.Clock.Advance(16 * time.Minute)
	tu.Must(w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", pw))
}

func TestEraseMyDataRefusesTokenAndSystemActors(t *testing.T) {
	w, _ := erasureWorld(t)
	w.depart(w.admin, w.aM)
	readOnly := domain.Actor{PersonID: w.a.PersonID, Scopes: []domain.Scope{domain.ScopeRead}}
	for name, a := range map[string]domain.Actor{
		"read-only token": readOnly,
		"system":          domain.SystemActor("cli"),
		"no person":       {Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}},
	} {
		if _, err := w.Svc.EraseMyData(w.Ctx, a, w.net.ID, "", pw); domain.CodeOf(err) != domain.CodeForbidden {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.notErased(t)
}

// The password can change while it is being hashed; the erasure then refuses.
func TestEraseMyDataStraddlingPasswordChange(t *testing.T) {
	w := newWorldCfg(t, nil, func(c *service.Config) { c.PasswordWork = tu.Must(passwordwork.New(2)) })
	w.depart(w.admin, w.aM)
	var fired atomic.Bool
	var changeErr error
	stop := service.ObserveArgon2(func(service.Argon2Params) {
		if fired.CompareAndSwap(false, true) {
			changeErr = w.Svc.ChangePassword(w.Ctx, w.a, pw, "a brand new password 99")
		}
	})
	_, err := w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", pw)
	stop()
	if changeErr != nil {
		t.Fatal(changeErr)
	}
	wantCode(t, err, domain.ErrValidation)
	m := tu.Must(w.Svc.GetMember(w.Ctx, w.admin, w.net.ID, w.aM.ID))
	if strings.HasPrefix(m.DisplayName, "Former member") {
		t.Fatal("erasure applied after the password changed")
	}
}
