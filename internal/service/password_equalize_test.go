package service

import (
	"context"
	"slices"
	"sync"
	"testing"
)

// SEC-005 / DEC-006 (PR #156 review follow-up): equalizeArgonParams must only
// compute a reduced time-delta pass when MemoryKiB, Threads, and KeyLen match
// target and stored.Time < target.Time. Any parameter shape mismatch that does
// not strictly dominate target on the exact same Threads and KeyLen must run a
// full target-parameter pass so wall-clock time never reveals account existence
// through thread-count or memory/time trade-off differences.
func TestEqualizeArgonParamsMatrix(t *testing.T) {
	target := Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 32, SaltLen: 16}

	cases := []struct {
		name    string
		stored  Argon2Params
		target  Argon2Params
		wantPad Argon2Params
		wantOK  bool
	}{
		{
			name:    "same_shape_lower_time_uses_time_delta",
			stored:  Argon2Params{MemoryKiB: 64, Time: 2, Threads: 2, KeyLen: 32, SaltLen: 16},
			target:  target,
			wantPad: Argon2Params{MemoryKiB: 64, Time: 4, Threads: 2, KeyLen: 32, SaltLen: 16},
			wantOK:  true,
		},
		{
			name:    "same_shape_equal_time_no_padding",
			stored:  Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 32, SaltLen: 16},
			target:  target,
			wantPad: Argon2Params{},
			wantOK:  false,
		},
		{
			name:    "same_shape_higher_time_no_padding",
			stored:  Argon2Params{MemoryKiB: 64, Time: 9, Threads: 2, KeyLen: 32, SaltLen: 16},
			target:  target,
			wantPad: Argon2Params{},
			wantOK:  false,
		},
		{
			// Same Threads and KeyLen with strictly higher MemoryKiB and Time >= target
			// already performs strictly more work per lane across identical lanes
			// (matches TestCIRFND03LegacyArgon2EqualizationEdgeCases/higher_cost_no_extra_padding).
			name:    "same_threads_keylen_dominating_memory_and_time_no_padding",
			stored:  Argon2Params{MemoryKiB: 128, Time: 6, Threads: 2, KeyLen: 32, SaltLen: 16},
			target:  target,
			wantPad: Argon2Params{},
			wantOK:  false,
		},
		{
			name:    "mismatched_threads_1_vs_2_same_m_and_t_runs_full_target",
			stored:  Argon2Params{MemoryKiB: 64, Time: 6, Threads: 1, KeyLen: 32, SaltLen: 16},
			target:  target,
			wantPad: target,
			wantOK:  true,
		},
		{
			name:    "mismatched_threads_4_vs_2_same_m_and_t_runs_full_target",
			stored:  Argon2Params{MemoryKiB: 64, Time: 6, Threads: 4, KeyLen: 32, SaltLen: 16},
			target:  target,
			wantPad: target,
			wantOK:  true,
		},
		{
			name:    "mismatched_threads_4_vs_2_higher_memory_runs_full_target",
			stored:  Argon2Params{MemoryKiB: 128, Time: 6, Threads: 4, KeyLen: 32, SaltLen: 16},
			target:  target,
			wantPad: target,
			wantOK:  true,
		},
		{
			name:    "mismatched_threads_1_vs_2_lower_time_runs_full_target",
			stored:  Argon2Params{MemoryKiB: 64, Time: 3, Threads: 1, KeyLen: 32, SaltLen: 16},
			target:  target,
			wantPad: target,
			wantOK:  true,
		},
		{
			name:    "lower_memory_same_mt_product_runs_full_target",
			stored:  Argon2Params{MemoryKiB: 32, Time: 12, Threads: 2, KeyLen: 32, SaltLen: 16},
			target:  target,
			wantPad: target,
			wantOK:  true,
		},
		{
			name:    "lower_memory_lower_work_runs_full_target",
			stored:  Argon2Params{MemoryKiB: 32, Time: 2, Threads: 2, KeyLen: 32, SaltLen: 16},
			target:  target,
			wantPad: target,
			wantOK:  true,
		},
		{
			name:    "higher_memory_lower_time_same_mt_product_runs_full_target",
			stored:  Argon2Params{MemoryKiB: 128, Time: 3, Threads: 2, KeyLen: 32, SaltLen: 16},
			target:  target,
			wantPad: target,
			wantOK:  true,
		},
		{
			name:    "mismatched_keylen_shorter_runs_full_target",
			stored:  Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 16, SaltLen: 16},
			target:  target,
			wantPad: target,
			wantOK:  true,
		},
		{
			name:    "mismatched_keylen_longer_runs_full_target",
			stored:  Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 64, SaltLen: 16},
			target:  target,
			wantPad: target,
			wantOK:  true,
		},
		{
			name:    "mismatched_keylen_lower_time_runs_full_target_not_delta",
			stored:  Argon2Params{MemoryKiB: 64, Time: 2, Threads: 2, KeyLen: 16, SaltLen: 16},
			target:  target,
			wantPad: target,
			wantOK:  true,
		},
		{
			name:    "salt_len_clamped_minimum_8",
			stored:  Argon2Params{MemoryKiB: 64, Time: 2, Threads: 2, KeyLen: 32, SaltLen: 16},
			target:  Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 32, SaltLen: 4},
			wantPad: Argon2Params{MemoryKiB: 64, Time: 4, Threads: 2, KeyLen: 32, SaltLen: 8},
			wantOK:  true,
		},
		{
			name:    "salt_len_clamped_maximum_maxPHCBytes",
			stored:  Argon2Params{MemoryKiB: 64, Time: 6, Threads: 1, KeyLen: 32, SaltLen: 16},
			target:  Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 32, SaltLen: 128},
			wantPad: Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 32, SaltLen: maxPHCBytes},
			wantOK:  true,
		},
		{
			name:    "invalid_target_zero_threads",
			stored:  Argon2Params{MemoryKiB: 64, Time: 2, Threads: 1, KeyLen: 32, SaltLen: 16},
			target:  Argon2Params{MemoryKiB: 64, Time: 6, Threads: 0, KeyLen: 32, SaltLen: 16},
			wantPad: Argon2Params{},
			wantOK:  false,
		},
		{
			name:    "invalid_target_zero_time",
			stored:  Argon2Params{MemoryKiB: 64, Time: 2, Threads: 2, KeyLen: 32, SaltLen: 16},
			target:  Argon2Params{MemoryKiB: 64, Time: 0, Threads: 2, KeyLen: 32, SaltLen: 16},
			wantPad: Argon2Params{},
			wantOK:  false,
		},
		{
			name:    "invalid_target_zero_memory",
			stored:  Argon2Params{MemoryKiB: 64, Time: 2, Threads: 2, KeyLen: 32, SaltLen: 16},
			target:  Argon2Params{MemoryKiB: 0, Time: 6, Threads: 2, KeyLen: 32, SaltLen: 16},
			wantPad: Argon2Params{},
			wantOK:  false,
		},
		{
			name:    "invalid_target_zero_keylen",
			stored:  Argon2Params{MemoryKiB: 64, Time: 2, Threads: 2, KeyLen: 32, SaltLen: 16},
			target:  Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 0, SaltLen: 16},
			wantPad: Argon2Params{},
			wantOK:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := equalizeArgonParams(tc.stored, tc.target)
			if ok != tc.wantOK {
				t.Fatalf("equalizeArgonParams(%+v, %+v) ok = %v, want %v (pad=%+v)", tc.stored, tc.target, ok, tc.wantOK, got)
			}
			if got != tc.wantPad {
				t.Fatalf("equalizeArgonParams(%+v, %+v) = %+v, want %+v", tc.stored, tc.target, got, tc.wantPad)
			}
		})
	}
}

// End-to-end verification through verifyLoginPassword with ObserveArgon2:
// a wrong password against a legacy hash whose Threads count differs from
// target must execute a full target-parameter padding pass, whereas a right
// password verifies in a single pass and never pads.
func TestEqualizeVerifyLoginPasswordDifferentThreadsRunsFullTargetPass(t *testing.T) {
	ctx := context.Background()
	work := passwordVectorTicket(t)
	target := Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 32, SaltLen: 16}

	dummy, err := hashPassword(ctx, work, "dummy-secret-passphrase", target)
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{
		cfg:       Config{Argon: target},
		dummyHash: dummy,
	}

	for _, tc := range []struct {
		name      string
		stored    Argon2Params
		wantCalls []Argon2Params
	}{
		{
			name:   "legacy_1_thread_vs_target_2_threads_same_mt",
			stored: Argon2Params{MemoryKiB: 64, Time: 6, Threads: 1, KeyLen: 32, SaltLen: 16},
			wantCalls: []Argon2Params{
				{MemoryKiB: 64, Time: 6, Threads: 1, KeyLen: 32, SaltLen: 16},
				target,
			},
		},
		{
			name:   "legacy_4_threads_vs_target_2_threads_same_mt",
			stored: Argon2Params{MemoryKiB: 64, Time: 6, Threads: 4, KeyLen: 32, SaltLen: 16},
			wantCalls: []Argon2Params{
				{MemoryKiB: 64, Time: 6, Threads: 4, KeyLen: 32, SaltLen: 16},
				target,
			},
		},
		{
			name:   "legacy_same_shape_lower_time_uses_delta",
			stored: Argon2Params{MemoryKiB: 64, Time: 2, Threads: 2, KeyLen: 32, SaltLen: 16},
			wantCalls: []Argon2Params{
				{MemoryKiB: 64, Time: 2, Threads: 2, KeyLen: 32, SaltLen: 16},
				{MemoryKiB: 64, Time: 4, Threads: 2, KeyLen: 32, SaltLen: 16},
			},
		},
		{
			name:   "legacy_mismatched_keylen_runs_full_target",
			stored: Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 16, SaltLen: 16},
			wantCalls: []Argon2Params{
				{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 16, SaltLen: 16},
				target,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := hashPassword(ctx, work, "correct horse battery", tc.stored)
			if err != nil {
				t.Fatal(err)
			}

			var mu sync.Mutex
			var calls []Argon2Params
			stop := ObserveArgon2(func(p Argon2Params) {
				mu.Lock()
				calls = append(calls, p)
				mu.Unlock()
			})
			defer stop()

			ok, err := svc.verifyLoginPassword(ctx, work, "wrong horse battery", encoded)
			if err != nil {
				t.Fatalf("wrong password err = %v", err)
			}
			if ok {
				t.Fatal("wrong password verified")
			}
			mu.Lock()
			gotWrong := slices.Clone(calls)
			calls = nil
			mu.Unlock()
			if !slices.Equal(gotWrong, tc.wantCalls) {
				t.Fatalf("wrong password Argon2 calls = %+v, want %+v", gotWrong, tc.wantCalls)
			}

			ok, err = svc.verifyLoginPassword(ctx, work, "correct horse battery", encoded)
			if err != nil {
				t.Fatalf("correct password err = %v", err)
			}
			if !ok {
				t.Fatal("correct password rejected")
			}
			mu.Lock()
			gotRight := slices.Clone(calls)
			mu.Unlock()
			wantRight := []Argon2Params{tc.stored}
			if !slices.Equal(gotRight, wantRight) {
				t.Fatalf("correct password Argon2 calls = %+v, want %+v (must not pad on match)", gotRight, wantRight)
			}
		})
	}
}
