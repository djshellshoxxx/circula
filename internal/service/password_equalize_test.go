package service_test

import (
	"fmt"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-005, DEC-006: a wrong password against a legacy hash whose parameters
// differ from the current ones in more than the time cost (here the thread
// count) must run a full target-parameter pass after the stored hash's own
// evaluation. Padding by memory x time left a wall-time difference from the
// unknown-login dummy pass. The test compares the Argon2id evaluations seen
// through ObserveArgon2, not the clock.
func TestEqualizeArgonLegacyHashLoginPadding(t *testing.T) {
	current := service.Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 16, SaltLen: 8}
	e := tu.NewEnvConfig(t, nil, func(c *service.Config) { c.Argon = current })

	cases := []struct {
		name   string
		stored service.Argon2Params
		pad    *service.Argon2Params // nil: no padding pass
	}{
		{"other threads, lower time",
			service.Argon2Params{MemoryKiB: 64, Time: 2, Threads: 1, KeyLen: 16, SaltLen: 8},
			&service.Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 16, SaltLen: 8}},
		{"other threads, equal memory times time",
			service.Argon2Params{MemoryKiB: 64, Time: 6, Threads: 1, KeyLen: 16, SaltLen: 8},
			&service.Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 16, SaltLen: 8}},
		{"same memory and threads, lower time pads only the time difference",
			service.Argon2Params{MemoryKiB: 64, Time: 2, Threads: 2, KeyLen: 16, SaltLen: 8},
			&service.Argon2Params{MemoryKiB: 64, Time: 4, Threads: 2, KeyLen: 16, SaltLen: 8}},
		{"same memory and threads, equal time needs no padding",
			current, nil},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			login := fmt.Sprintf("legacy%d@example.org", i)
			p := e.Person(login)
			setHash(t, e, p.PersonID, oldHash(t, "the right passphrase 12345", tc.stored))
			log := observeArgon(t)
			_, err := e.Svc.LoginStep(e.Ctx, login, "wrong-passphrase-12345")
			wantCode(t, err, domain.ErrUnauthenticated)
			got := log.take()
			want := []service.Argon2Params{tc.stored}
			if tc.pad != nil {
				want = append(want, *tc.pad)
			}
			if len(got) != len(want) {
				t.Fatalf("evaluations %+v, want %+v", got, want)
			}
			for i := range want {
				if got[i].MemoryKiB != want[i].MemoryKiB || got[i].Time != want[i].Time ||
					got[i].Threads != want[i].Threads || got[i].KeyLen != want[i].KeyLen {
					t.Fatalf("evaluation %d is %+v, want %+v (all: %+v)", i, got[i], want[i], got)
				}
			}
		})
	}
}
