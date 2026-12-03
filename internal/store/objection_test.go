package store_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/repository"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-006 (migration 29): one objection per member per policy version, rows
// cannot be deleted, and the only permitted change is emptying the reason.
func TestPolicyObjectionStore(t *testing.T) {
	e := testutil.NewEnv(t)
	admin := e.Person("admin")
	net, _ := e.Network(admin, "obj", func(p *domain.Policy) {})
	_, a := e.Member(admin, net, "alice")
	_, b := e.Member(admin, net, "bob")
	at := time.UnixMilli(1_700_000_000_000)
	row := func(id string, m *domain.Member, v int) repository.PolicyObjection {
		return repository.PolicyObjection{ID: id, NetworkID: net.ID, MemberID: m.ID, PolicyVersion: v, Reason: "r " + id, CreatedAt: at}
	}
	run := func(f func(tx store.Tx) error) error {
		return e.Store.Update(e.Ctx, func(tx store.Tx) error { return f(tx) })
	}
	repo := func(tx store.Tx) repository.ObjectionRepo { return tx.(repository.ObjectionRepo) }

	// The objected version must exist (foreign key to network_policies).
	if err := run(func(tx store.Tx) error { return repo(tx).InsertPolicyObjection(row("o0", a, 2)) }); err == nil {
		t.Fatal("objection to a policy version that does not exist was stored")
	}
	if err := run(func(tx store.Tx) error {
		for v := 2; v <= 3; v++ {
			if err := tx.(repository.GovRepo).AppendPolicyNotice(net.ID, v, net.Policy, a.ID, "x", at, at.AddDate(0, 0, 14), 14, ""); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := run(func(tx store.Tx) error {
		for _, o := range []repository.PolicyObjection{row("o1", a, 2), row("o2", b, 2), row("o3", a, 3)} {
			if err := repo(tx).InsertPolicyObjection(o); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A second objection by the same member to the same version is a conflict.
	if err := run(func(tx store.Tx) error { return repo(tx).InsertPolicyObjection(row("o4", a, 2)) }); domain.CodeOf(err) != domain.CodeConflict {
		t.Fatalf("duplicate = %v", err)
	}
	// Version zero is not a policy version.
	if err := run(func(tx store.Tx) error { return repo(tx).InsertPolicyObjection(row("o5", b, 0)) }); err == nil {
		t.Fatal("version 0 accepted")
	}

	if err := run(func(tx store.Tx) error {
		r := repo(tx)
		if n, err := r.CountPolicyObjections(net.ID, 2); err != nil || n != 2 {
			t.Fatalf("count = %d %v", n, err)
		}
		if got, err := r.ListPolicyObjections(net.ID, 0, "", "", 100); err != nil || len(got) != 3 {
			t.Fatalf("all = %d %v", len(got), err)
		}
		if got, err := r.ListPolicyObjections(net.ID, 2, a.ID, "", 100); err != nil || len(got) != 1 || got[0].ID != "o1" {
			t.Fatalf("a on v2 = %+v %v", got, err)
		}
		if got, err := r.ListPolicyObjections(net.ID, 0, "", "o1", 100); err != nil || len(got) != 2 || got[0].ID != "o2" {
			t.Fatalf("after o1 = %+v %v", got, err)
		}
		if got, err := r.ListPolicyObjections(net.ID, 0, "", "", 2); err != nil || len(got) != 2 {
			t.Fatalf("limit = %+v %v", got, err)
		}
		if o, err := r.GetPolicyObjectionOf(net.ID, b.ID, 2); err != nil || o == nil || o.ID != "o2" || !o.CreatedAt.Equal(at) {
			t.Fatalf("get = %+v %v", o, err)
		}
		if o, err := r.GetPolicyObjectionOf(net.ID, b.ID, 3); err != nil || o != nil {
			t.Fatalf("missing = %+v %v", o, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Rows are never deleted; no column but the reason can change, and the
	// reason can only be emptied.
	for _, q := range []string{
		`DELETE FROM policy_objections`,
		`UPDATE policy_objections SET policy_version = 9 WHERE id = 'o1'`,
		`UPDATE policy_objections SET member_id = '` + b.ID + `' WHERE id = 'o1'`,
		`UPDATE policy_objections SET created_at = 1 WHERE id = 'o1'`,
		`UPDATE policy_objections SET reason = 'rewritten' WHERE id = 'o1'`,
	} {
		if _, err := e.Store.DB().Exec(q); err == nil {
			t.Errorf("allowed: %s", q)
		}
	}

	// Redaction empties only the member's own text and keeps the rows.
	if err := run(func(tx store.Tx) error {
		n, err := repo(tx).RedactPolicyObjections(net.ID, a.ID)
		if err != nil || n != 2 {
			t.Fatalf("redacted %d %v", n, err)
		}
		if n, _ := repo(tx).RedactPolicyObjections(net.ID, a.ID); n != 0 {
			t.Fatalf("second redaction touched %d rows", n)
		}
		got, err := repo(tx).ListPolicyObjections(net.ID, 0, "", "", 100)
		if err != nil || len(got) != 3 {
			t.Fatalf("rows after redaction: %d %v", len(got), err)
		}
		for _, o := range got {
			if (o.MemberID == a.ID) != (o.Reason == "") {
				t.Errorf("redaction wrong for %+v", o)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
