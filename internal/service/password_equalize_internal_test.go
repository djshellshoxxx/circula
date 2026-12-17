package service

import "testing"

// SEC-005, DEC-006: a wrong password against a legacy hash must not return
// faster than an unknown login, which costs one full evaluation under the
// target parameters. equalizeArgonParams may pad by time alone only when the
// stored hash differs from the target in Time alone. For any other difference
// (memory or thread count) the wall time cannot be predicted from memory x time,
// so the padding is a full target-parameter pass.
func TestEqualizeArgonParamsPadsOnlyTimeDifference(t *testing.T) {
	target := Argon2Params{MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 32, SaltLen: 16}
	full := target // the full target-parameter pass

	cases := []struct {
		name   string
		stored Argon2Params
		want   Argon2Params
		need   bool
	}{
		{"same memory and threads, lower time: pad the time difference",
			Argon2Params{MemoryKiB: 64, Time: 2, Threads: 2, KeyLen: 16, SaltLen: 8},
			Argon2Params{MemoryKiB: 64, Time: 4, Threads: 2, KeyLen: 32, SaltLen: 16}, true},
		{"key length is not a cost parameter",
			Argon2Params{MemoryKiB: 64, Time: 5, Threads: 2, KeyLen: 64, SaltLen: 8},
			Argon2Params{MemoryKiB: 64, Time: 1, Threads: 2, KeyLen: 32, SaltLen: 16}, true},
		{"equal parameters: no padding", target, Argon2Params{}, false},
		{"same memory and threads, higher time: no padding",
			Argon2Params{MemoryKiB: 64, Time: 9, Threads: 2, KeyLen: 32, SaltLen: 16}, Argon2Params{}, false},
		{"same threads, more memory and at least the time: stored is slower, no padding",
			Argon2Params{MemoryKiB: 128, Time: 6, Threads: 2, KeyLen: 32, SaltLen: 16}, Argon2Params{}, false},
		{"fewer threads, same memory, lower time: full pass, not a time pad",
			Argon2Params{MemoryKiB: 64, Time: 2, Threads: 1, KeyLen: 16, SaltLen: 8}, full, true},
		{"fewer threads, same memory and time: full pass although memory x time is equal",
			Argon2Params{MemoryKiB: 64, Time: 6, Threads: 1, KeyLen: 32, SaltLen: 16}, full, true},
		{"more threads, same memory and time: full pass",
			Argon2Params{MemoryKiB: 64, Time: 6, Threads: 4, KeyLen: 32, SaltLen: 16}, full, true},
		{"more threads, more memory and time: full pass, stored may be faster in wall time",
			Argon2Params{MemoryKiB: 256, Time: 9, Threads: 16, KeyLen: 32, SaltLen: 16}, full, true},
		{"same threads, less memory, same time: full pass",
			Argon2Params{MemoryKiB: 32, Time: 6, Threads: 2, KeyLen: 32, SaltLen: 16}, full, true},
		{"same threads, more memory, lower time: full pass although memory x time is equal",
			Argon2Params{MemoryKiB: 128, Time: 3, Threads: 2, KeyLen: 32, SaltLen: 16}, full, true},
		{"different memory, lower time: full pass",
			Argon2Params{MemoryKiB: 32, Time: 2, Threads: 2, KeyLen: 32, SaltLen: 16}, full, true},
	}
	for _, tc := range cases {
		got, need := equalizeArgonParams(tc.stored, target)
		if need != tc.need || got != tc.want {
			t.Errorf("%s: stored %+v: got (%+v, %v), want (%+v, %v)", tc.name, tc.stored, got, need, tc.want, tc.need)
		}
	}

	// The padding salt length follows the target, clamped to [8, maxPHCBytes].
	for _, tc := range []struct{ target, want uint32 }{{0, 8}, {4, 8}, {16, 16}, {maxPHCBytes + 100, maxPHCBytes}} {
		tg := target
		tg.SaltLen = tc.target
		got, need := equalizeArgonParams(Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8}, tg)
		if !need || got.SaltLen != tc.want {
			t.Errorf("target salt %d: got (%+v, %v), want salt %d", tc.target, got, need, tc.want)
		}
	}

	// A target that cannot be evaluated is never padded.
	for _, bad := range []Argon2Params{
		{MemoryKiB: 0, Time: 6, Threads: 2, KeyLen: 32}, {MemoryKiB: 64, Time: 0, Threads: 2, KeyLen: 32},
		{MemoryKiB: 64, Time: 6, Threads: 0, KeyLen: 32}, {MemoryKiB: 64, Time: 6, Threads: 2, KeyLen: 0},
	} {
		if got, need := equalizeArgonParams(Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, bad); need || got != (Argon2Params{}) {
			t.Errorf("target %+v: got (%+v, %v), want no padding", bad, got, need)
		}
	}
}
