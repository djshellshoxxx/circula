package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// ARC-010 (TB2, adapters to domain services): the values an adapter hands a
// command are attacker input. Whatever they are, the command does not panic,
// and a command that returns an error leaves the ledger, the audit log and
// every other table exactly as it was (testutil.Snapshot). Accepted commands
// change state by design; after each one the ledger must still verify.

func FuzzServiceCommands(f *testing.F) {
	fx := testutil.NewFixture(f)
	db := fx.Store.DB()
	lst, err := fx.Svc.CreateListing(fx.Ctx, fx.Alice, fx.Net.ID, service.ListingInput{Type: domain.ListingOffer, Title: "Bike repair", IdempotencyKey: fx.Key()})
	if err != nil {
		f.Fatal(err)
	}
	done, err := fx.Svc.ProposeTransaction(fx.Ctx, fx.Alice, fx.Net.ID, service.ProposeInput{CounterpartyID: fx.BobM.ID,
		Direction: service.ProposerPays, Amount: 100, IdempotencyKey: fx.Key()})
	if err != nil {
		f.Fatal(err)
	}
	if _, err := fx.Svc.AcceptTransaction(fx.Ctx, fx.Bob, fx.Net.ID, service.TxRef{TxID: done.ID, IdempotencyKey: fx.Key()}); err != nil {
		f.Fatal(err)
	}

	// ops: 0 create listing, 1 update listing, 2 propose, 3 adjustment,
	// 4 credit limit, 5 announcement, 6 open dispute, 7 policy change.
	seeds := []struct {
		op   uint8
		a, b string
		n    int64
	}{
		{0, "Eggs", "offer", 100}, {1, "Bike repairs", "paused", 5}, {2, "", "thanks", 100},
		{3, "gift", "credit", 5}, {4, "risk review", "", 500}, {5, "Market day", "Saturday", 0},
		{6, "broken", "quality", 0}, {7, "raise limit", "", 20000},
		{0, "a\u200bb", "x", -1}, {0, "", "", 0}, {2, "x", "y", -9223372036854775808}, {3, "", "", 9223372036854775807},
		{7, "\x00", "", -5}, {5, "\xff\xfe", "\xed\xa0\x80", 1}, {6, "s", "nope", 1}, {1, "\u202etitle", "d", -7},
	}
	for _, s := range seeds {
		f.Add(s.op, s.a, s.b, s.n)
	}

	f.Fuzz(func(t *testing.T, op uint8, a, b string, n int64) {
		before := testutil.Snapshot(t, db)
		var err error
		ctx := fx.Ctx
		switch op % 8 {
		case 0:
			_, err = fx.Svc.CreateListing(ctx, fx.Alice, fx.Net.ID, service.ListingInput{Type: domain.ListingType(b), Title: a, Description: b, Price: &n, IdempotencyKey: fx.Key()})
		case 1:
			st := domain.ListingStatus(b)
			_, err = fx.Svc.UpdateListing(ctx, fx.Alice, fx.Net.ID, service.ListingUpdate{ListingID: lst.ID, Title: &a, Description: &b, Price: &n, Status: &st})
		case 2:
			dir := service.ProposerPays
			if n%2 != 0 {
				dir = service.Direction(b)
			}
			cp := fx.BobM.ID
			if len(a)%3 == 0 {
				cp = a
			}
			_, err = fx.Svc.ProposeTransaction(ctx, fx.Alice, fx.Net.ID, service.ProposeInput{CounterpartyID: cp, Direction: dir, Amount: n, ListingID: a, Note: b, IdempotencyKey: fx.Key()})
		case 3:
			_, err = fx.Svc.CreateAdjustment(ctx, fx.Admin, fx.Net.ID, service.AdjustInput{MemberID: fx.BobM.ID, Amount: n, Direction: service.AdjustDirection(b), Reason: a, RelatedTxID: b, IdempotencyKey: fx.Key()})
		case 4:
			exp := fx.Clock.Now().Add(time.Duration(n))
			_, err = fx.Svc.SetCreditLimitView(ctx, fx.Admin, fx.Net.ID, service.SetLimitInput{MemberID: fx.AliceM.ID, Limit: &n, ExpiresAt: &exp, Reason: a})
		case 5:
			_, err = fx.Svc.CreateAnnouncement(ctx, fx.Admin, fx.Net.ID, service.AnnouncementInput{Title: a, Body: b, EffectiveAt: fx.Clock.Now().Add(time.Duration(n)), SupersedesID: b, IdempotencyKey: fx.Key()})
		case 6:
			_, err = fx.Svc.OpenDispute(ctx, fx.Admin, fx.Net.ID, service.OpenDisputeInput{TxID: done.ID, Category: b, Statement: a, IdempotencyKey: fx.Key()})
		case 7:
			pol := domain.DefaultPolicy()
			pol.DefaultCreditLimit = n
			pol.ResponsePeriodDays = int(n % 400)
			_, err = fx.Svc.UpdatePolicy(ctx, fx.Admin, fx.Net.ID, service.PolicyChange{Policy: pol, Reason: a})
		}
		if err == nil {
			// An accepted command keeps every ledger invariant (LED-1..LED-5,
			// audit chain); VerifyLedger is read-only.
			rep, verr := fx.Svc.VerifyLedger(ctx, fx.Admin, fx.Net.ID)
			if verr != nil || !rep.OK {
				t.Fatalf("op %d (%q, %q, %d) accepted, then ledger verification: %v %+v", op%8, a, b, n, verr, rep)
			}
			return
		}
		if ch := before.Changed(testutil.Snapshot(t, db)); len(ch) > 0 {
			t.Fatalf("op %d (%q, %q, %d) refused with %v but changed %v", op%8, a, b, n, err, ch)
		}
	})
}
