package api

import (
	"fmt"
	"testing"
	"time"
)

func completeIdem(t *testing.T, st *idemStore, key, person string, at time.Time) {
	t.Helper()
	state, rec := st.begin(key, "fp", person, "net1", at)
	if state != idemNew {
		t.Fatalf("begin(%s) = %v, want new", key, state)
	}
	st.finish(key, rec, 201, nil, []byte("{}"), true)
}

// One person cannot fill the store and push out another person's completed
// record: at their quota they lose their own oldest record instead, and a
// full store drops the oldest completed record, never an arbitrary one.
func TestIdemEvictionIsFairAndOldestFirst(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	st := newIdemStore(time.Hour, 10, 4)
	completeIdem(t, st, "bob\x00k1", "bob", t0)
	for i := 0; i < 50; i++ {
		completeIdem(t, st, fmt.Sprintf("alice\x00k%d", i), "alice", t0.Add(time.Duration(i+1)*time.Second))
	}
	if st.count["alice"] != 4 || len(st.m) != 5 {
		t.Fatalf("alice holds %d records, store %d; want 4 and 5", st.count["alice"], len(st.m))
	}
	if state, _ := st.begin("bob\x00k1", "fp", "bob", "net1", t0.Add(time.Minute)); state != idemReplay {
		t.Fatalf("bob's record was evicted: state %v", state)
	}
	if _, ok := st.m["alice\x00k49"]; !ok {
		t.Fatal("alice's newest record was evicted")
	}
	if _, ok := st.m["alice\x00k45"]; ok {
		t.Fatal("alice's older record survived beyond her quota")
	}

	// Fill the store with other people: the globally oldest completed record goes first.
	for i := 0; i < 5; i++ {
		completeIdem(t, st, fmt.Sprintf("p%d\x00k", i), fmt.Sprintf("p%d", i), t0.Add(time.Duration(100+i)*time.Second))
	}
	if len(st.m) != 10 {
		t.Fatalf("store holds %d, want 10", len(st.m))
	}
	completeIdem(t, st, "carol\x00k", "carol", t0.Add(200*time.Second))
	if _, ok := st.m["bob\x00k1"]; ok {
		t.Fatal("the oldest completed record (bob's) should be the one evicted from a full store")
	}
	if len(st.m) != 10 {
		t.Fatalf("store holds %d after eviction, want 10", len(st.m))
	}
	total := 0
	for _, n := range st.count {
		total += n
	}
	if total != len(st.m) {
		t.Fatalf("per-person counts sum to %d, store holds %d", total, len(st.m))
	}
}

// In-flight records are never evicted; expired ones go before live ones;
// counts stay consistent through finish(keep=false) and erasure drops.
func TestIdemEvictionKeepsInFlightAndCounts(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	st := newIdemStore(time.Hour, 3, 3)
	_, inflight := st.begin("a\x00busy", "fp", "a", "n", t0)
	completeIdem(t, st, "b\x00old", "b", t0.Add(-2*time.Hour)) // already expired at insert time + 1h
	completeIdem(t, st, "c\x00live", "c", t0)
	completeIdem(t, st, "d\x00new", "d", t0.Add(time.Second))
	if _, ok := st.m["a\x00busy"]; !ok {
		t.Fatal("in-flight record evicted")
	}
	if _, ok := st.m["b\x00old"]; ok {
		t.Fatal("expired record kept while a live one could be dropped")
	}
	if _, ok := st.m["c\x00live"]; !ok {
		t.Fatal("live record dropped although an expired one was available")
	}
	st.finish("a\x00busy", inflight, 0, nil, nil, false)
	st.dropErased("", "c")
	if len(st.m) != 1 || st.count["a"] != 0 || st.count["c"] != 0 || st.count["d"] != 1 {
		t.Fatalf("store %d, counts %v", len(st.m), st.count)
	}
}
