package service_test

// Seeded property and state-machine tests for the ledger invariants.
//
// Trust assumption (documented, not changed here): the audit hash chain is
// unkeyed. Whoever can write the database can recompute it, so VerifyLedger
// detects accidental or partial corruption, and detects tail truncation against
// the recorded head, but it does not give tamper resistance independent of the
// operator. The properties below therefore check behaviour through the service
// and through raw SQL, and never rely on the chain as a security control.
//
// Every seed is fixed, every random choice comes from a math/rand/v2 PCG
// generator seeded from the test seed, and time comes only from the injected
// clock. Goroutine interleavings in the concurrency property vary, so that
// property asserts invariants that hold for every interleaving.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

const lpSeeds = 20

// lpPCG returns a deterministic generator for a test seed and a stream.
func lpPCG(t *testing.T, seed int64, stream uint64) *rand.Rand {
	t.Logf("seed=%d stream=%d", seed, stream)
	return rand.New(rand.NewPCG(uint64(seed), 0x9e3779b97f4a7c15^stream))
}

// lpProposal is the model's view of an open proposal.
type lpProposal struct {
	proposer, cp int // indexes into the member list
	payer, payee string
	amount       int64
}

// lpTrade is the model's view of an accepted trade and what has been reversed.
type lpTrade struct {
	payer, payee string
	amount       int64
	reversed     int64
}

// lpModel is an independent reference model. It is updated only from
// operations the service reported as successful, and it never reads the
// service's own balance or entry state.
type lpModel struct {
	bal    map[string]int64 // member ID -> expected balance
	props  map[string]lpProposal
	trades map[string]*lpTrade
}

func newLPModel(members []*domain.Member) *lpModel {
	m := &lpModel{bal: map[string]int64{}, props: map[string]lpProposal{}, trades: map[string]*lpTrade{}}
	for _, mem := range members {
		m.bal[mem.ID] = 0
	}
	return m
}

// lpRun drives random trade, settlement and reversal sequences on one network.
type lpRun struct {
	w       *world
	netID   string
	admin   domain.Actor
	actors  []domain.Actor
	members []*domain.Member
	rng     *rand.Rand
	model   *lpModel
	// counters of successful operations, used for coverage checks
	accepts, reversals, refusals int
	lastOp                       int // operation performed by the last step
}

func newLPRun(t *testing.T, w *world, netID string, actors []domain.Actor, members []*domain.Member, seed int64, stream uint64) *lpRun {
	return &lpRun{w: w, netID: netID, admin: w.admin, actors: actors, members: members,
		rng: lpPCG(t, seed, stream), model: newLPModel(members)}
}

func (r *lpRun) ctx() context.Context { return r.w.Ctx }

func (r *lpRun) sortedKeys(keys func(func(string))) []string {
	var out []string
	keys(func(k string) { out = append(out, k) })
	sort.Strings(out)
	return out
}

// balanceOf is the service-reported balance of member i.
func (r *lpRun) balanceOf(i int) int64 {
	return tu.Must(r.w.Svc.GetBalance(r.ctx(), r.actors[i], r.netID)).Balance
}

// step performs one random operation and updates the model when it succeeded.
func (r *lpRun) step(t *testing.T) {
	t.Helper()
	svc, ctx, n := r.w.Svc, r.ctx(), len(r.members)
	op := r.rng.IntN(12)
	r.lastOp = op
	switch op {
	case 0, 1, 2: // propose
		i := r.rng.IntN(n)
		j := r.rng.IntN(n - 1)
		if j >= i {
			j++
		}
		dir := service.ProposerPays
		if r.rng.IntN(2) == 0 {
			dir = service.ProposerIsPaid
		}
		amt := 1 + r.rng.Int64N(3000)
		tx, err := svc.ProposeTransaction(ctx, r.actors[i], r.netID, service.ProposeInput{CounterpartyID: r.members[j].ID,
			Direction: dir, Amount: amt, IdempotencyKey: r.w.Key()})
		if err != nil {
			r.refuse(t, "propose", err)
			return
		}
		payer, payee := r.members[i].ID, r.members[j].ID
		if dir == service.ProposerIsPaid {
			payer, payee = payee, payer
		}
		if tx.Amount != amt || tx.PayerMemberID != payer || tx.PayeeMemberID != payee {
			t.Fatalf("propose reported %+v, model expected payer %s payee %s amount %d", tx, payer, payee, amt)
		}
		r.model.props[tx.ID] = lpProposal{proposer: i, cp: j, payer: payer, payee: payee, amount: amt}
	case 3, 4, 5: // accept, i.e. settlement, by the counterparty
		ids := r.sortedKeys(func(f func(string)) {
			for id := range r.model.props {
				f(id)
			}
		})
		if len(ids) == 0 {
			return
		}
		id := ids[r.rng.IntN(len(ids))]
		p := r.model.props[id]
		tx, err := svc.AcceptTransaction(ctx, r.actors[p.cp], r.netID, service.TxRef{TxID: id, IdempotencyKey: r.w.Key()})
		if err != nil {
			r.refuse(t, "accept", err)
			return
		}
		if tx.Status != domain.TxCompleted || tx.Amount != p.amount {
			t.Fatalf("accept of %s reported %+v, model expected amount %d", id, tx, p.amount)
		}
		r.model.bal[p.payer] -= p.amount
		r.model.bal[p.payee] += p.amount
		r.model.trades[id] = &lpTrade{payer: p.payer, payee: p.payee, amount: p.amount}
		delete(r.model.props, id)
		r.accepts++
	case 6: // decline or cancel
		ids := r.sortedKeys(func(f func(string)) {
			for id := range r.model.props {
				f(id)
			}
		})
		if len(ids) == 0 {
			return
		}
		id := ids[r.rng.IntN(len(ids))]
		p := r.model.props[id]
		var err error
		if r.rng.IntN(2) == 0 {
			_, err = svc.DeclineTransaction(ctx, r.actors[p.cp], r.netID, service.TxRef{TxID: id, IdempotencyKey: r.w.Key()})
		} else {
			_, err = svc.CancelTransaction(ctx, r.actors[p.proposer], r.netID, service.CancelInput{TxID: id, IdempotencyKey: r.w.Key()})
		}
		if err != nil {
			r.refuse(t, "decline/cancel", err)
			return
		}
		delete(r.model.props, id)
	case 7: // time passes, sweep expired proposals, then prune the model's open set
		r.w.Clock.Advance(time.Duration(r.rng.Int64N(int64(50 * time.Hour))))
		if _, err := svc.ExpireProposals(ctx, domain.SystemActor("sweep"), 100); err != nil {
			t.Fatalf("expire: %v", err)
		}
		open := tu.Must(svc.AdminListTransactions(ctx, r.admin, r.netID, "", []domain.TxStatus{domain.TxProposed}, service.Page{Limit: 500}))
		still := map[string]bool{}
		for _, tx := range open {
			still[tx.ID] = true
		}
		for id := range r.model.props {
			if !still[id] {
				delete(r.model.props, id)
			}
		}
	case 8: // full or partial reversal by the administrator
		ids := r.sortedKeys(func(f func(string)) {
			for id, tr := range r.model.trades {
				if tr.reversed < tr.amount {
					f(id)
				}
			}
		})
		if len(ids) == 0 {
			return
		}
		id := ids[r.rng.IntN(len(ids))]
		tr := r.model.trades[id]
		remaining := tr.amount - tr.reversed
		req := int64(0) // 0 means the full remaining amount
		if r.rng.IntN(2) == 0 {
			req = 1 + r.rng.Int64N(remaining)
		}
		want := req
		if req == 0 {
			want = remaining
		}
		rv, err := svc.ReverseTransaction(ctx, r.admin, r.netID, service.ReverseInput{TxID: id, Amount: req, Reason: "r", IdempotencyKey: r.w.Key()})
		if err != nil {
			r.refuse(t, "reverse", err)
			return
		}
		if rv.Amount != want {
			t.Fatalf("reversal of %s posted %d, model expected %d", id, rv.Amount, want)
		}
		// the original payee is debited and the original payer credited back
		r.model.bal[tr.payee] -= want
		r.model.bal[tr.payer] += want
		tr.reversed += want
		r.reversals++
	case 9: // credit limit change (affects only whether later operations succeed)
		l := r.rng.Int64N(8000)
		err := svc.SetCreditLimit(ctx, r.admin, r.netID, service.SetLimitInput{MemberID: r.members[r.rng.IntN(n)].ID, Limit: &l, Reason: "r"})
		r.mustNotBeInternal(t, "set limit", err)
	case 10: // suspend or restore a member
		m := r.members[r.rng.IntN(n)]
		var err error
		if r.rng.IntN(2) == 0 {
			err = svc.SuspendMember(ctx, r.admin, r.netID, m.ID, "r")
		} else {
			err = svc.RestoreMember(ctx, r.admin, r.netID, m.ID, "r")
		}
		r.mustNotBeInternal(t, "suspend/restore", err)
	case 11: // no-op tick, so that checks also run between state changes
	}
}

func (r *lpRun) refuse(t *testing.T, what string, err error) {
	t.Helper()
	if domain.CodeOf(err) == domain.CodeInternal {
		t.Fatalf("%s: internal error: %v", what, err)
	}
	r.refusals++
}

func (r *lpRun) mustNotBeInternal(t *testing.T, what string, err error) {
	t.Helper()
	if err != nil && domain.CodeOf(err) == domain.CodeInternal {
		t.Fatalf("%s: internal error: %v", what, err)
	}
}

// lpConserved checks LED-1 and LED-3 for one network with raw SQL: balances and
// entries each sum to zero, every cached balance equals its entries, and every
// transaction has exactly two entries that sum to zero.
func lpConserved(t *testing.T, db *sql.DB, netID, ctx string) {
	t.Helper()
	var sumBal, sumEnt, bad int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(balance),0) FROM accounts WHERE network_id = ?`, netID).Scan(&sumBal); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COALESCE(SUM(amount),0) FROM entries WHERE network_id = ?`, netID).Scan(&sumEnt); err != nil {
		t.Fatal(err)
	}
	if sumBal != 0 || sumEnt != 0 {
		t.Fatalf("%s: conservation broken: balances %d, entries %d", ctx, sumBal, sumEnt)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM accounts a WHERE a.network_id = ? AND a.balance <>
		(SELECT COALESCE(SUM(e.amount),0) FROM entries e WHERE e.account_id = a.id)`, netID).Scan(&bad); err != nil || bad != 0 {
		t.Fatalf("%s: cached balance differs from entries for %d accounts (err=%v)", ctx, bad, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM (SELECT tx_id FROM entries WHERE network_id = ? GROUP BY tx_id
		HAVING COUNT(*) <> 2 OR SUM(amount) <> 0)`, netID).Scan(&bad); err != nil || bad != 0 {
		t.Fatalf("%s: %d transactions without two balanced entries (err=%v)", ctx, bad, err)
	}
}

// lpDigest is a SHA-256 over the balances and entries of one network, read
// with raw SQL, and optionally the transaction states. Equal digests mean no
// visible change.
func lpDigest(t *testing.T, db *sql.DB, netID string, withStatus bool) string {
	t.Helper()
	h := sha256.New()
	queries := []string{
		`SELECT id, balance FROM accounts WHERE network_id = ? ORDER BY id`,
		`SELECT tx_id, account_id, amount FROM entries WHERE network_id = ? ORDER BY rowid`,
	}
	if withStatus {
		queries = append(queries, `SELECT id, status FROM transactions WHERE network_id = ? ORDER BY id`)
	}
	for _, q := range queries {
		rows, err := db.Query(q, netID)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(h, "%v\x1f", vals)
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(h, "\x1e")
	}
	return hex.EncodeToString(h.Sum(nil))
}

func lpCount(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// lpWorld is a network with four trading members (A, B and two more).
func lpWorld(t *testing.T) (*world, []domain.Actor, []*domain.Member) {
	t.Helper()
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000; p.ProposalExpiryDays = 2 })
	actors := []domain.Actor{w.a, w.b}
	members := []*domain.Member{w.aM, w.bM}
	for _, login := range []string{"c@example.org", "d@example.org"} {
		a, m := w.Member(w.admin, w.net, login)
		actors, members = append(actors, a), append(members, m)
	}
	return w, actors, members
}

// P1: after any random sequence of trades, settlements and reversals, balances
// sum to zero, every transaction balances, and VerifyLedger passes.
func TestLedgerPropertyConservation(t *testing.T) {
	steps := 200
	if raceOn {
		steps = 60
	}
	var accepts, reversals int
	for seed := int64(1); seed <= lpSeeds; seed++ {
		t.Run(fmt.Sprintf("seed%d", seed), func(t *testing.T) {
			w, actors, members := lpWorld(t)
			r := newLPRun(t, w, w.net.ID, actors, members, seed, 1)
			for i := 0; i < steps; i++ {
				r.step(t)
				lpConserved(t, w.Store.DB(), w.net.ID, fmt.Sprintf("seed%d step%d", seed, i))
				if i%40 == 39 {
					if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
						t.Fatalf("step %d: VerifyLedger: %v", i, rep.Findings)
					}
				}
			}
			if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
				t.Fatalf("final VerifyLedger: %v", rep.Findings)
			}
			accepts += r.accepts
			reversals += r.reversals
		})
	}
	if accepts < 50 || reversals < 5 {
		t.Errorf("weak coverage: %d accepts, %d reversals across seeds", accepts, reversals)
	}
}

// P2: an independent model, updated only from successful operations, equals
// the service-reported balance of every member after every step.
func TestLedgerPropertyReferenceModel(t *testing.T) {
	steps := 200
	if raceOn {
		steps = 60
	}
	for seed := int64(1); seed <= lpSeeds; seed++ {
		t.Run(fmt.Sprintf("seed%d", seed), func(t *testing.T) {
			w, actors, members := lpWorld(t)
			r := newLPRun(t, w, w.net.ID, actors, members, seed, 2)
			for i := 0; i < steps; i++ {
				r.step(t)
				var sum int64
				for k, m := range members {
					got, want := r.balanceOf(k), r.model.bal[m.ID]
					if got != want {
						t.Fatalf("seed%d step%d: member %d balance %d, model %d", seed, i, k, got, want)
					}
					sum += want
				}
				if sum != 0 {
					t.Fatalf("seed%d step%d: model does not conserve value: %d", seed, i, sum)
				}
			}
		})
	}
}

// P3: refused operations change nothing. Each refusal below is checked with the
// full testutil.Snapshot, which covers every table and the audit event count.
func TestLedgerPropertyFailedOpsNoChange(t *testing.T) {
	for seed := int64(1); seed <= lpSeeds; seed++ {
		t.Run(fmt.Sprintf("seed%d", seed), func(t *testing.T) {
			rng := lpPCG(t, seed, 3)
			w, actors, members := lpWorld(t)
			db := w.Store.DB()
			a, b := actors[0], actors[1]
			amt := 1000 + rng.Int64N(1500)

			// over the credit limit: the payer's limit drops below the amount owed
			p := tu.Must(w.Svc.ProposeTransaction(w.Ctx, a, w.net.ID, service.ProposeInput{CounterpartyID: members[1].ID,
				Direction: service.ProposerPays, Amount: amt, IdempotencyKey: w.Key()}))
			low := int64(0)
			if err := w.Svc.SetCreditLimit(w.Ctx, w.admin, w.net.ID, service.SetLimitInput{MemberID: members[0].ID, Limit: &low, Reason: "r"}); err != nil {
				t.Fatal(err)
			}
			before := tu.Snapshot(t, db)
			_, err := w.Svc.AcceptTransaction(w.Ctx, b, w.net.ID, service.TxRef{TxID: p.ID, IdempotencyKey: w.Key()})
			wantCode(t, err, domain.ErrInsufficientCredit)
			if ch := before.Changed(tu.Snapshot(t, db)); len(ch) > 0 {
				t.Fatalf("refused over-limit accept changed %v", ch)
			}

			// non-member: a person with no membership in this network
			eve := w.Person(fmt.Sprintf("eve%d@example.org", seed))
			before = tu.Snapshot(t, db)
			if _, err := w.Svc.ProposeTransaction(w.Ctx, eve, w.net.ID, service.ProposeInput{CounterpartyID: members[1].ID,
				Direction: service.ProposerPays, Amount: 100, IdempotencyKey: w.Key()}); err == nil {
				t.Fatal("non-member propose was accepted")
			}
			if ch := before.Changed(tu.Snapshot(t, db)); len(ch) > 0 {
				t.Fatalf("refused non-member propose changed %v", ch)
			}

			// suspended member: propose and accept are refused while suspended
			if err := w.Svc.SuspendMember(w.Ctx, w.admin, w.net.ID, members[0].ID, "r"); err != nil {
				t.Fatal(err)
			}
			before = tu.Snapshot(t, db)
			if _, err := w.Svc.ProposeTransaction(w.Ctx, a, w.net.ID, service.ProposeInput{CounterpartyID: members[1].ID,
				Direction: service.ProposerPays, Amount: 100, IdempotencyKey: w.Key()}); err == nil {
				t.Fatal("suspended member proposed")
			}
			if ch := before.Changed(tu.Snapshot(t, db)); len(ch) > 0 {
				t.Fatalf("refused suspended propose changed %v", ch)
			}
			if err := w.Svc.RestoreMember(w.Ctx, w.admin, w.net.ID, members[0].ID, "r"); err != nil {
				t.Fatal(err)
			}

			// wrong network: a member of one network acts in another, and a
			// transaction from one network is accepted in the other
			other, _ := w.Network(w.admin, fmt.Sprintf("other%d", seed), nil)
			before = tu.Snapshot(t, db)
			if _, err := w.Svc.ProposeTransaction(w.Ctx, a, other.ID, service.ProposeInput{CounterpartyID: members[1].ID,
				Direction: service.ProposerPays, Amount: 100, IdempotencyKey: w.Key()}); err == nil {
				t.Fatal("member of one network proposed in another")
			}
			if _, err := w.Svc.AcceptTransaction(w.Ctx, b, other.ID, service.TxRef{TxID: p.ID, IdempotencyKey: w.Key()}); err == nil {
				t.Fatal("transaction from one network accepted in another")
			}
			if ch := before.Changed(tu.Snapshot(t, db)); len(ch) > 0 {
				t.Fatalf("refused cross-network operations changed %v", ch)
			}
			if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
				t.Fatalf("VerifyLedger: %v", rep.Findings)
			}
		})
	}
}

// P4: replaying a command with the same idempotency key yields one posting.
func TestLedgerPropertyIdempotentReplay(t *testing.T) {
	for seed := int64(1); seed <= lpSeeds; seed++ {
		t.Run(fmt.Sprintf("seed%d", seed), func(t *testing.T) {
			rng := lpPCG(t, seed, 4)
			w, actors, members := lpWorld(t)
			db := w.Store.DB()
			amt := 1 + rng.Int64N(2500)
			in := service.ProposeInput{CounterpartyID: members[1].ID, Direction: service.ProposerPays, Amount: amt, IdempotencyKey: fmt.Sprintf("p-%d", seed)}
			p1 := tu.Must(w.Svc.ProposeTransaction(w.Ctx, actors[0], w.net.ID, in))
			for i := 0; i < 3; i++ {
				p2 := tu.Must(w.Svc.ProposeTransaction(w.Ctx, actors[0], w.net.ID, in))
				if p2.ID != p1.ID {
					t.Fatalf("replay %d created %s, original %s", i, p2.ID, p1.ID)
				}
			}
			if n := lpCount(t, db, `SELECT COUNT(*) FROM transactions WHERE network_id = ?`, w.net.ID); n != 1 {
				t.Fatalf("%d transactions after proposal replays, want 1", n)
			}

			ref := service.TxRef{TxID: p1.ID, IdempotencyKey: fmt.Sprintf("a-%d", seed)}
			first := tu.Must(w.Svc.AcceptTransaction(w.Ctx, actors[1], w.net.ID, ref))
			for i := 0; i < 3; i++ {
				again := tu.Must(w.Svc.AcceptTransaction(w.Ctx, actors[1], w.net.ID, ref))
				if again.ID != first.ID {
					t.Fatalf("accept replay returned %s, original %s", again.ID, first.ID)
				}
			}
			if got := tu.Must(w.Svc.GetBalance(w.Ctx, actors[0], w.net.ID)).Balance; got != -amt {
				t.Fatalf("payer balance %d after accept replays, want %d", got, -amt)
			}
			if n := lpCount(t, db, `SELECT COUNT(*) FROM entries WHERE network_id = ?`, w.net.ID); n != 2 {
				t.Fatalf("%d entries after accept replays, want 2", n)
			}

			// reversal replays with one key: one reversal posting
			rk := service.ReverseInput{TxID: first.ID, Amount: amt / 2, Reason: "r", IdempotencyKey: fmt.Sprintf("r-%d", seed)}
			r1 := tu.Must(w.Svc.ReverseTransaction(w.Ctx, w.admin, w.net.ID, rk))
			r2 := tu.Must(w.Svc.ReverseTransaction(w.Ctx, w.admin, w.net.ID, rk))
			if r1.ID != r2.ID {
				t.Fatalf("reversal replay returned %s, original %s", r2.ID, r1.ID)
			}
			if n := lpCount(t, db, `SELECT COUNT(*) FROM transactions WHERE network_id = ? AND kind = 'reversal'`, w.net.ID); n != 1 {
				t.Fatalf("%d reversal postings, want 1", n)
			}
			if got := tu.Must(w.Svc.GetBalance(w.Ctx, actors[0], w.net.ID)).Balance; got != -amt+amt/2 {
				t.Fatalf("payer balance %d after reversal replays, want %d", got, -amt+amt/2)
			}
			lpConserved(t, db, w.net.ID, fmt.Sprintf("seed%d replays", seed))
		})
	}
}

// P5: operations in one network never change balances, transactions or entries
// of another network.
func TestLedgerPropertyNetworkIsolation(t *testing.T) {
	steps := 120
	if raceOn {
		steps = 40
	}
	for seed := int64(1); seed <= lpSeeds; seed++ {
		t.Run(fmt.Sprintf("seed%d", seed), func(t *testing.T) {
			w, actors, members := lpWorld(t)
			db := w.Store.DB()
			other, _ := w.Network(w.admin, fmt.Sprintf("iso%d", seed), nil)
			x, xm := w.Member(w.admin, other, fmt.Sprintf("x%d@example.org", seed))
			y, ym := w.Member(w.admin, other, fmt.Sprintf("y%d@example.org", seed))
			oActors, oMembers := []domain.Actor{x, y}, []*domain.Member{xm, ym}

			// one trade in each network so both have state to disturb
			tu.Must(w.Svc.ProposeTransaction(w.Ctx, actors[0], w.net.ID, service.ProposeInput{CounterpartyID: members[1].ID,
				Direction: service.ProposerPays, Amount: 300, IdempotencyKey: w.Key()}))
			tu.Must(w.Svc.ProposeTransaction(w.Ctx, x, other.ID, service.ProposeInput{CounterpartyID: ym.ID,
				Direction: service.ProposerPays, Amount: 400, IdempotencyKey: w.Key()}))

			// a cross-network proposal (w.net member, other-network counterparty) is refused
			beforeOther := lpDigest(t, db, other.ID, true)
			if _, err := w.Svc.ProposeTransaction(w.Ctx, actors[0], w.net.ID, service.ProposeInput{CounterpartyID: ym.ID,
				Direction: service.ProposerPays, Amount: 50, IdempotencyKey: w.Key()}); err == nil {
				t.Fatal("cross-network counterparty accepted")
			}
			if lpDigest(t, db, other.ID, true) != beforeOther {
				t.Fatal("refused cross-network proposal changed the other network")
			}

			// Drive one network and watch the other. Balances and entries of the
			// watched network must never change. Transaction states may change
			// only across the platform-wide expiry sweep (ExpireProposals scans
			// every network by design), so the state digest is re-based after it.
			isolated := func(driven, watched string, r *lpRun, from int) {
				ledger := lpDigest(t, db, watched, false)
				full := lpDigest(t, db, watched, true)
				for i := 0; i < steps; i++ {
					r.step(t)
					if d := lpDigest(t, db, watched, false); d != ledger {
						t.Fatalf("seed%d step%d: operations in %s changed balances or entries of %s", seed, from+i, driven, watched)
					}
					if r.lastOp == 7 {
						full = lpDigest(t, db, watched, true)
						continue
					}
					if d := lpDigest(t, db, watched, true); d != full {
						t.Fatalf("seed%d step%d: operations in %s changed transactions of %s (op %d)", seed, from+i, driven, watched, r.lastOp)
					}
				}
			}
			isolated(w.net.ID, other.ID, newLPRun(t, w, w.net.ID, actors, members, seed, 5), 0)
			isolated(other.ID, w.net.ID, newLPRun(t, w, other.ID, oActors, oMembers, seed, 6), steps)
			lpConserved(t, db, w.net.ID, "main network")
			lpConserved(t, db, other.ID, "other network")
		})
	}
}

// P6: concurrent proposals and accepts, from K goroutines, keep conservation
// and VerifyLedger, and no proposal is settled more than once.
func TestLedgerPropertyConcurrentTrades(t *testing.T) {
	const goroutines = 8
	perG := 25
	if raceOn {
		perG = 8
	}
	for seed := int64(1); seed <= 5; seed++ {
		t.Run(fmt.Sprintf("seed%d", seed), func(t *testing.T) {
			w, actors, members := lpWorld(t)
			db := w.Store.DB()

			var mu sync.Mutex
			type open struct {
				id       string
				cp       int
				proposer int
			}
			var pending []open
			settled := map[string]int{}
			var successes atomic.Int64

			var wg sync.WaitGroup
			for g := 0; g < goroutines; g++ {
				wg.Add(1)
				go func(g int) {
					defer wg.Done()
					rng := lpPCG(t, seed, uint64(100+g))
					for k := 0; k < perG; k++ {
						if rng.IntN(2) == 0 {
							i := rng.IntN(len(members))
							j := rng.IntN(len(members) - 1)
							if j >= i {
								j++
							}
							tx, err := w.Svc.ProposeTransaction(w.Ctx, actors[i], w.net.ID, service.ProposeInput{CounterpartyID: members[j].ID,
								Direction: service.ProposerPays, Amount: 1 + rng.Int64N(2000), IdempotencyKey: w.Key()})
							if err != nil {
								if domain.CodeOf(err) == domain.CodeInternal {
									t.Errorf("propose: %v", err)
								}
								continue
							}
							mu.Lock()
							pending = append(pending, open{id: tx.ID, cp: j, proposer: i})
							mu.Unlock()
							continue
						}
						mu.Lock()
						if len(pending) == 0 {
							mu.Unlock()
							continue
						}
						p := pending[rng.IntN(len(pending))]
						mu.Unlock()
						_, err := w.Svc.AcceptTransaction(w.Ctx, actors[p.cp], w.net.ID, service.TxRef{TxID: p.id, IdempotencyKey: w.Key()})
						if err == nil {
							successes.Add(1)
							mu.Lock()
							settled[p.id]++
							mu.Unlock()
						} else if domain.CodeOf(err) == domain.CodeInternal {
							t.Errorf("accept: %v", err)
						}
					}
				}(g)
			}
			wg.Wait()

			for id, n := range settled {
				if n != 1 {
					t.Fatalf("proposal %s settled %d times", id, n)
				}
			}
			if got := lpCount(t, db, `SELECT COUNT(*) FROM transactions WHERE network_id = ? AND kind = 'trade' AND status = 'completed'`, w.net.ID); int64(got) != successes.Load() {
				t.Fatalf("%d completed trades, %d successful accepts", got, successes.Load())
			}
			lpConserved(t, db, w.net.ID, fmt.Sprintf("seed%d concurrent", seed))
			if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
				t.Fatalf("VerifyLedger: %v", rep.Findings)
			}
		})
	}
}
