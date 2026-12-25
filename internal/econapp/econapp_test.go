package econapp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/econ"
	"github.com/djshellshoxxx/circula/internal/econapp"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
)

// Fixed deterministic UTC epoch (QA-041: zero time.Now() calls in tests).
var testEpoch = time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(start time.Time) *fakeClock { return &fakeClock{now: start.UTC()} }
func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type seqIDs struct{ n atomic.Int64 }

func (s *seqIDs) New() string {
	v := s.n.Add(1)
	return fmt.Sprintf("01900000-0000-7000-8000-%012d", v)
}

type harness struct {
	t     *testing.T
	ctx   context.Context
	st    *store.SQLite
	svc   *service.Service
	clock *fakeClock
	ids   *seqIDs
	admin domain.Actor
	net   *domain.Network
}

func newHarness(t *testing.T, defaultLimit int64) *harness {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "econapp-test.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	clk := newFakeClock(testEpoch)
	ids := &seqIDs{}
	svc, err := service.New(st, service.Config{Clock: clk, IDs: ids})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, ctx: ctx, st: st, svc: svc, clock: clk, ids: ids}
	p, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "admin@example.org", Password: "correct horse battery staple"})
	if err != nil {
		t.Fatal(err)
	}
	h.admin = domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	net, _, err := svc.CreateNetwork(ctx, h.admin, service.CreateNetworkInput{
		Name:               "Test Commons",
		Slug:               "test-commons",
		CreatorDisplayName: "Admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	h.net = net
	if _, err := svc.ActivateNetwork(ctx, h.admin, net.ID); err != nil {
		t.Fatal(err)
	}
	if defaultLimit > 0 {
		net2, err := svc.GetNetwork(ctx, h.admin, net.ID)
		if err != nil {
			t.Fatal(err)
		}
		pol := net2.Policy
		pol.DefaultCreditLimit = defaultLimit
		pol.ProposalExpiryDays = 10
		pol.MaxTxAmount = 1_000_000
		if _, err := svc.UpdatePolicy(ctx, h.admin, net.ID, service.PolicyChange{
			Policy:         pol,
			Reason:         "test credit limit",
			IdempotencyKey: h.ids.New(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func (h *harness) addMember(login, name string) (domain.Actor, *domain.Member) {
	h.t.Helper()
	p, err := h.svc.RegisterPerson(h.ctx, service.RegisterInput{Login: login, Password: "correct horse battery staple"})
	if err != nil {
		h.t.Fatal(err)
	}
	actor := domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	tok, _, err := h.svc.CreateInvitation(h.ctx, h.admin, h.net.ID, service.InviteInput{TTL: 7 * 24 * time.Hour})
	if err != nil {
		h.t.Fatal(err)
	}
	m, err := h.svc.RedeemInvitation(h.ctx, actor, tok, name)
	if err != nil {
		h.t.Fatal(err)
	}
	return actor, m
}

func (h *harness) trade(payerActor domain.Actor, payeeActor domain.Actor, payeeMemberID string, amount int64, listingID string) *domain.Transaction {
	h.t.Helper()
	tx, err := h.svc.ProposeTransaction(h.ctx, payerActor, h.net.ID, service.ProposeInput{
		CounterpartyID: payeeMemberID,
		Direction:      service.ProposerPays,
		Amount:         amount,
		ListingID:      listingID,
		Note:           "trade",
		IdempotencyKey: h.ids.New(),
	})
	if err != nil {
		h.t.Fatal(err)
	}
	done, err := h.svc.AcceptTransaction(h.ctx, payeeActor, h.net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: h.ids.New()})
	if err != nil {
		h.t.Fatal(err)
	}
	return done
}

func (h *harness) balance(memberID string) int64 {
	h.t.Helper()
	var bal int64
	if err := h.st.DB().QueryRow(`SELECT balance FROM accounts WHERE network_id = ? AND member_id = ?`, h.net.ID, memberID).Scan(&bal); err != nil {
		h.t.Fatal(err)
	}
	return bal
}

func (h *harness) verifyLedger() {
	h.t.Helper()
	rep, err := h.svc.VerifyLedger(h.ctx, h.admin, h.net.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	if !rep.OK || len(rep.Findings) > 0 {
		h.t.Fatalf("VerifyLedger failed: ok=%v findings=%v", rep.OK, rep.Findings)
	}
}

func testStandingPolicy(refTrade, gradLimit, maxLimit int64) econ.EconomicStandingPolicy {
	prob := econ.Owner20261216ProbationPolicy("v1", refTrade, gradLimit)
	prob.MaxMemberLimitMinor = maxLimit
	prob.MinCompletedTradesForGraduation = 2
	prob.MinDistinctPartnersForGraduation = 2

	return econ.EconomicStandingPolicy{
		Probation: prob,
		TrustLimit: econ.TrustLimitSchedule{
			Enabled:         true,
			Version:         "v1",
			MinLimitMinor:   gradLimit / 2,
			BaselineScoreBP: 5000,
			MaxUpliftBP:     2500,
			MaxReductionBP:  2500,
		},
		Trust: econ.TrustPolicy{
			Version:                "v1",
			MinEligibleTrades:      2,
			PriorPositive:          1,
			PriorTotal:             2,
			ReliabilityWeightBP:    5000,
			BreadthWeightBP:        2000,
			StandingWeightBP:       2000,
			SponsorshipWeightBP:    1000,
			MaxSponsorshipWeightBP: 2000,
			TargetDistinctPartners: 4,
			MaxSponsorshipUpliftBP: 5000,
			DisputePenaltyBP:       2000,
			ReversalPenaltyBP:      1000,
		},
		Sponsorship: econ.SponsorshipPolicy{
			Version: "v1",
			DegreeWeightsBP: econ.DegreeWeightsBP{
				Hop1:          2500,
				Hop2:          5000,
				Hop3Plus:      7500,
				AnonymousPool: 10000,
			},
			MinDistinctRecipients:        1,
			MaxSingleRecipientShareBP:    10000,
			RepeatPairDecayNum:           1,
			RepeatPairDecayDen:           2,
			MaxPairSponsorshipsPerWindow: 2,
			MaxCycleLength:               4,
			MinSponsorSettledTrades:      0,
			MinSponsorAccountDays:        0,
			AllowProbationarySponsor:     true,
			AllowProbationaryRecipient:   true,
			ListingParticipationWeightBP: 2000,
			PointsPerTrustBP:             1,
			MaxTrustUpliftBP:             1000,
		},
		Participation: econ.ParticipationPolicy{
			Activity: econ.ActivityPolicy{
				Version:              "v1",
				ListingWeight:        1,
				TradeWeight:          10,
				NewCounterpartyBonus: 5,
				UniqueItemBonus:      3,
				RepeatDecayNum:       1,
				RepeatDecayDen:       2,
				MaxRepeatsCounted:    2,
				MaxListingsCounted:   5,
			},
			StrictAggregateListingCap:        true,
			MinTradeValueMinor:               100,
			MinDistinctPartnersForActivation: 1,
			MinDistinctPartnersForGraduation: 2,
			DormancyWindowDays:               20,
			ReactivationCooldownDays:         60,
			TargetPartnersForFullDiversity:   4,
			TargetItemsForFullDiversity:      4,
			MinCohort:                        10,
		},
		Abuse: econ.AbusePolicy{
			Version:                   "v1",
			RollingWindowDays:         30,
			MinAccountAgeDays:         0,
			MinDistinctCounterparties: 1,
			MaxPairTradesPerWindow:    4,
			WashAmountToleranceBP:     500,
			MaxCycleLength:            5,
			MaxDustSplitTradesPerDay:  3,
			ListingSpamMinListings:    10,
			MaxInternalClusterRatioBP: 9500,
			CohortMaxAgeDays:          1,
		},
	}
}

func TestDefaultDisabledAndAuditedPolicyConfig(t *testing.T) {
	h := newHarness(t, 1000)
	a, ma := h.addMember("alice@example.org", "Alice")
	b, mb := h.addMember("bob@example.org", "Bob")
	h.trade(b, a, ma.ID, 400, "")

	// Default config is 100% disabled.
	def, err := econapp.GetEconPolicyConfig(h.ctx, h.st.DB(), h.net.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if def.SponsorshipEnabled || def.ProbationEnabled || def.GuaranteesEnabled || def.ReferenceTradeMinor != 0 || def.ProbationDays != 30 {
		t.Fatalf("unexpected default config: %+v", def)
	}

	// Sponsorship fails closed while disabled.
	_, err = econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug:   h.net.ID,
		SponsorMemberID:   ma.ID,
		RecipientMemberID: mb.ID,
		AmountMinor:       100,
	}, h.clock.Now())
	if !errors.Is(err, econapp.ErrDisabled) {
		t.Fatalf("expected ErrDisabled, got %v", err)
	}

	// Missing authorized_by or reason refused.
	if _, err := econapp.SetEconPolicyConfig(h.ctx, h.st.DB(), econapp.SetEconPolicyConfigInput{
		NetworkIDOrSlug: h.net.ID,
		Config:          def,
		Reason:          "attempt without actor",
	}, h.clock.Now()); !errors.Is(err, econapp.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
	if _, err := econapp.SetEconPolicyConfig(h.ctx, h.st.DB(), econapp.SetEconPolicyConfigInput{
		NetworkIDOrSlug: h.net.ID,
		Config:          def,
		AuthorizedBy:    "gov-council",
	}, h.clock.Now()); !errors.Is(err, econapp.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for empty reason, got %v", err)
	}

	// Optional guarantees cannot be enabled silently.
	gCfg := def
	gCfg.GuaranteesEnabled = true
	if _, err := econapp.SetEconPolicyConfig(h.ctx, h.st.DB(), econapp.SetEconPolicyConfigInput{
		NetworkIDOrSlug: h.net.ID,
		Config:          gCfg,
		AuthorizedBy:    "gov-council",
		Reason:          "try guarantees",
	}, h.clock.Now()); !errors.Is(err, econapp.ErrGuaranteesBlocked) {
		t.Fatalf("expected ErrGuaranteesBlocked, got %v", err)
	}

	// Valid approved 2026-12-16 probation config (0.5x reference trade, 30 days).
	cfg := econapp.DefaultEconPolicyConfig(h.net.ID)
	cfg.SponsorshipEnabled = true
	cfg.ProbationEnabled = true
	cfg.ReferenceTradeMinor = 1000
	cfg.ProbationDays = 30
	cfg.GraduatedLimitMinor = 1000
	cfg.MaxMemberLimitMinor = 2000
	cfg.PromoBudgetMinor = 500
	saved, err := econapp.SetEconPolicyConfig(h.ctx, h.st.DB(), econapp.SetEconPolicyConfigInput{
		NetworkIDOrSlug: h.net.Slug,
		Config:          cfg,
		AuthorizedBy:    "gov-council",
		Reason:          "enable approved pilot",
	}, h.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	initAllow, err := saved.InitialAllowanceMinor()
	if err != nil || initAllow != 500 {
		t.Fatalf("InitialAllowanceMinor() = (%d, %v), want (500, nil)", initAllow, err)
	}

	// Verify incentive weighting direction helper.
	pol := testStandingPolicy(1000, 1000, 2000)
	if err := econapp.ValidateIncentiveWeightDirection(pol.Participation.Activity, true); err != nil {
		t.Fatalf("valid activity policy rejected: %v", err)
	}
	badAct := pol.Participation.Activity
	badAct.ListingWeight = 5
	badAct.MaxListingsCounted = 3 // 15 >= TradeWeight(10)
	if err := econapp.ValidateIncentiveWeightDirection(badAct, true); !errors.Is(err, econapp.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for aggregate listing cap violation, got %v", err)
	}

	h.verifyLedger()
}

func TestPostSponsorshipDonationDebtOnlyAndVerifyLedger(t *testing.T) {
	h := newHarness(t, 1000)
	a, ma := h.addMember("alice@example.org", "Alice")
	b, mb := h.addMember("bob@example.org", "Bob")
	_, mc := h.addMember("carol@example.org", "Carol")

	// Trade puts A at +600 and B at -600; C is at 0.
	h.trade(b, a, ma.ID, 600, "")

	cfg := econapp.DefaultEconPolicyConfig(h.net.ID)
	cfg.SponsorshipEnabled = true
	if _, err := econapp.SetEconPolicyConfig(h.ctx, h.st.DB(), econapp.SetEconPolicyConfigInput{
		NetworkIDOrSlug: h.net.ID,
		Config:          cfg,
		AuthorizedBy:    "gov-council",
		Reason:          "enable sponsorship",
	}, h.clock.Now()); err != nil {
		t.Fatal(err)
	}

	spPol := testStandingPolicy(1000, 1000, 2000).Sponsorship
	res, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug:   h.net.ID,
		SponsorMemberID:   ma.ID,
		RecipientMemberID: mb.ID,
		AmountMinor:       400,
		Reason:            "debt relief",
		IdempotencyKey:    "sp-key-1",
		Policy:            &spPol,
	}, h.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if res.RecipientDebtBefore != 600 || res.RecipientBalanceAfter != -200 || res.Tainted || res.PointsAwarded <= 0 || res.SeparationBucket != "hop1" {
		t.Fatalf("unexpected sponsorship result: %+v", res)
	}
	if got := h.balance(ma.ID); got != 200 {
		t.Fatalf("sponsor balance = %d, want 200", got)
	}
	if got := h.balance(mb.ID); got != -200 {
		t.Fatalf("recipient balance = %d, want -200", got)
	}

	// Idempotent replay returns same record without double-posting.
	replay, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug:   h.net.ID,
		SponsorMemberID:   ma.ID,
		RecipientMemberID: mb.ID,
		AmountMinor:       400,
		Reason:            "debt relief",
		IdempotencyKey:    "sp-key-1",
		Policy:            &spPol,
	}, h.clock.Now())
	if err != nil || !replay.Replayed || replay.ID != res.ID {
		t.Fatalf("expected idempotent replay of %s, got (%+v, %v)", res.ID, replay, err)
	}

	// Reusing idempotency key with different amount fails.
	if _, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug:   h.net.ID,
		SponsorMemberID:   ma.ID,
		RecipientMemberID: mb.ID,
		AmountMinor:       100,
		Reason:            "debt relief",
		IdempotencyKey:    "sp-key-1",
	}, h.clock.Now()); !errors.Is(err, econapp.ErrIdempotencyConflict) {
		t.Fatalf("expected ErrIdempotencyConflict, got %v", err)
	}

	// Debt-only refusals: zero balance, positive balance, over-debt, self.
	for name, in := range map[string]econapp.SponsorshipDonationInput{
		"zero-balance":     {NetworkIDOrSlug: h.net.ID, SponsorMemberID: ma.ID, RecipientMemberID: mc.ID, AmountMinor: 100},
		"positive-balance": {NetworkIDOrSlug: h.net.ID, SponsorMemberID: mb.ID, RecipientMemberID: ma.ID, AmountMinor: 50},
		"exceeds-debt":     {NetworkIDOrSlug: h.net.ID, SponsorMemberID: ma.ID, RecipientMemberID: mb.ID, AmountMinor: 201},
		"self-sponsor":     {NetworkIDOrSlug: h.net.ID, SponsorMemberID: mb.ID, RecipientMemberID: mb.ID, AmountMinor: 50},
	} {
		if _, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), in, h.clock.Now()); !errors.Is(err, econapp.ErrDebtOnlyViolation) {
			t.Errorf("%s: expected ErrDebtOnlyViolation, got %v", name, err)
		}
	}

	h.verifyLedger()
	rec, err := econapp.ReconcileNetworkEconomics(h.ctx, h.st.DB(), h.net.ID, h.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !rec.OK || !rec.ZeroSumOK || rec.WitnessedEconDebits != 1 || rec.SponsorshipTotalMinor != 400 {
		t.Fatalf("unexpected reconciliation: %+v", rec)
	}
}

func TestPostSponsorshipDonationCreditCapacityAndReservations(t *testing.T) {
	h := newHarness(t, 500)
	a, ma := h.addMember("alice@example.org", "Alice")
	b, mb := h.addMember("bob@example.org", "Bob")
	_, mc := h.addMember("carol@example.org", "Carol")

	// Put B in debt -500 via trade with C.
	c, _ := h.addMember("carol2@example.org", "Carol2")
	_ = c
	h.trade(b, h.admin, h.adminMemberID(), 500, "")
	_ = mc

	// A has balance 0 and limit 500; propose outgoing trade of 350 (unexpired).
	if _, err := h.svc.ProposeTransaction(h.ctx, a, h.net.ID, service.ProposeInput{
		CounterpartyID: mc.ID,
		Direction:      service.ProposerPays,
		Amount:         350,
		Note:           "reserved",
		IdempotencyKey: h.ids.New(),
	}); err != nil {
		t.Fatal(err)
	}

	cfg := econapp.DefaultEconPolicyConfig(h.net.ID)
	cfg.SponsorshipEnabled = true
	if _, err := econapp.SetEconPolicyConfig(h.ctx, h.st.DB(), econapp.SetEconPolicyConfigInput{
		NetworkIDOrSlug: h.net.ID,
		Config:          cfg,
		AuthorizedBy:    "gov-council",
		Reason:          "enable sponsorship",
	}, h.clock.Now()); err != nil {
		t.Fatal(err)
	}

	// Only 150 remains available after 350 outgoing reservation.
	if _, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug:   h.net.ID,
		SponsorMemberID:   ma.ID,
		RecipientMemberID: mb.ID,
		AmountMinor:       151,
	}, h.clock.Now()); !errors.Is(err, econapp.ErrInsufficientCapacity) {
		t.Fatalf("expected ErrInsufficientCapacity, got %v", err)
	}

	if _, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug:   h.net.ID,
		SponsorMemberID:   ma.ID,
		RecipientMemberID: mb.ID,
		AmountMinor:       150,
	}, h.clock.Now()); err != nil {
		t.Fatalf("expected 150 donation to fit capacity, got %v", err)
	}

	// Verify probation limit (0.5 * 600 = 300) is stricter than network limit 500
	// while the 10-day outgoing reservation is still live (day 9):
	// balance -150, reserved 350 -> exposure 500 > 300 blocks 1 unit.
	prob := econ.Owner20261216ProbationPolicy("v1", 600, 500)
	prob.MaxMemberLimitMinor = 500
	if _, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug:   h.net.ID,
		SponsorMemberID:   ma.ID,
		RecipientMemberID: mb.ID,
		AmountMinor:       1,
		ProbationPolicy:   &prob,
	}, h.clock.Now().Add(9*24*time.Hour)); !errors.Is(err, econapp.ErrInsufficientCapacity) {
		t.Fatalf("expected probation limit refusal at day 9, got %v", err)
	}
	// At day 29 the 10-day reservation has expired (balance -150, limit 300 -> 150 available).
	if _, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug:   h.net.ID,
		SponsorMemberID:   ma.ID,
		RecipientMemberID: mb.ID,
		AmountMinor:       151,
		ProbationPolicy:   &prob,
	}, h.clock.Now().Add(29*24*time.Hour)); !errors.Is(err, econapp.ErrInsufficientCapacity) {
		t.Fatalf("expected probation limit refusal at day 29, got %v", err)
	}
	// At day 30 probation ends (graduated limit 500 -> 350 available), so 151 succeeds.
	if _, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug:   h.net.ID,
		SponsorMemberID:   ma.ID,
		RecipientMemberID: mb.ID,
		AmountMinor:       151,
		ProbationPolicy:   &prob,
	}, h.clock.Now().Add(30*24*time.Hour)); err != nil {
		t.Fatalf("expected day 30 graduated donation to succeed, got %v", err)
	}

	h.verifyLedger()
}

func (h *harness) adminMemberID() string {
	h.t.Helper()
	var id string
	if err := h.st.DB().QueryRow(`SELECT id FROM members WHERE network_id = ? AND person_id = ?`, h.net.ID, h.admin.PersonID).Scan(&id); err != nil {
		h.t.Fatal(err)
	}
	return id
}

func TestConcurrentSponsorshipDonationsSerialized(t *testing.T) {
	h := newHarness(t, 2000)
	recipient, mRecipient := h.addMember("debtor@example.org", "Debtor")

	sponsors := make([]string, 10)
	for i := range 10 {
		act, mem := h.addMember(fmt.Sprintf("sponsor%d@example.org", i), fmt.Sprintf("Sponsor %d", i))
		sponsors[i] = mem.ID
		// Give each sponsor +1000? Total debtor debt = -500 across 10 trades of 50.
		h.trade(recipient, act, mem.ID, 50, "")
	}
	if got := h.balance(mRecipient.ID); got != -500 {
		t.Fatalf("debtor balance = %d, want -500", got)
	}

	cfg := econapp.DefaultEconPolicyConfig(h.net.ID)
	cfg.SponsorshipEnabled = true
	if _, err := econapp.SetEconPolicyConfig(h.ctx, h.st.DB(), econapp.SetEconPolicyConfigInput{
		NetworkIDOrSlug: h.net.ID,
		Config:          cfg,
		AuthorizedBy:    "gov-council",
		Reason:          "concurrency test",
	}, h.clock.Now()); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var okCount, debtErrCount, otherErrCount atomic.Int64
	for i := range 10 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
				NetworkIDOrSlug:   h.net.ID,
				SponsorMemberID:   sponsors[idx],
				RecipientMemberID: mRecipient.ID,
				AmountMinor:       200,
			}, h.clock.Now())
			switch {
			case err == nil:
				okCount.Add(1)
			case errors.Is(err, econapp.ErrDebtOnlyViolation):
				debtErrCount.Add(1)
			default:
				otherErrCount.Add(1)
				t.Errorf("sponsor %d unexpected error: %v", idx, err)
			}
		}(i)
	}
	wg.Wait()

	if okCount.Load() != 2 || debtErrCount.Load() != 8 || otherErrCount.Load() != 0 {
		t.Fatalf("ok=%d debtErr=%d otherErr=%d, want 2/8/0", okCount.Load(), debtErrCount.Load(), otherErrCount.Load())
	}
	if got := h.balance(mRecipient.ID); got != -100 {
		t.Fatalf("debtor balance after concurrent donations = %d, want -100", got)
	}
	h.verifyLedger()
	rec, err := econapp.ReconcileNetworkEconomics(h.ctx, h.st.DB(), h.net.ID, h.clock.Now())
	if err != nil || !rec.OK {
		t.Fatalf("reconcile failed: %+v err=%v", rec, err)
	}
}

func TestSponsorshipReciprocalAndCircularRingTainting(t *testing.T) {
	h := newHarness(t, 2000)
	a, ma := h.addMember("a@example.org", "A")
	b, mb := h.addMember("b@example.org", "B")
	c, mc := h.addMember("c@example.org", "C")
	d, md := h.addMember("d@example.org", "D")
	e, me := h.addMember("e@example.org", "E")
	sink, mSink := h.addMember("sink@example.org", "Sink")

	// Give everyone debt -300 so they can all be sponsored.
	for _, pair := range []struct {
		act domain.Actor
		mem *domain.Member
	}{{a, ma}, {b, mb}, {c, mc}, {d, md}, {e, me}} {
		h.trade(pair.act, sink, mSink.ID, 300, "")
	}

	cfg := econapp.DefaultEconPolicyConfig(h.net.ID)
	cfg.SponsorshipEnabled = true
	if _, err := econapp.SetEconPolicyConfig(h.ctx, h.st.DB(), econapp.SetEconPolicyConfigInput{
		NetworkIDOrSlug: h.net.ID,
		Config:          cfg,
		AuthorizedBy:    "gov-council",
		Reason:          "cycle test",
	}, h.clock.Now()); err != nil {
		t.Fatal(err)
	}

	spPol := testStandingPolicy(1000, 1000, 2000).Sponsorship

	// Reciprocal pair A -> B then B -> A.
	ab, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug: h.net.ID, SponsorMemberID: ma.ID, RecipientMemberID: mb.ID, AmountMinor: 100, Policy: &spPol,
	}, h.clock.Now())
	if err != nil || ab.Tainted || ab.PointsAwarded == 0 {
		t.Fatalf("A->B unexpected: %+v err=%v", ab, err)
	}
	h.clock.Advance(time.Minute)
	ba, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug: h.net.ID, SponsorMemberID: mb.ID, RecipientMemberID: ma.ID, AmountMinor: 100, Policy: &spPol,
	}, h.clock.Now())
	if err != nil || !ba.Tainted || ba.PointsAwarded != 0 || ba.TaintReason != "reciprocal_pair" {
		t.Fatalf("B->A must be tainted reciprocal_pair with 0 points, got %+v err=%v", ba, err)
	}

	// 3-member circular ring C -> D -> E -> C.
	h.clock.Advance(time.Minute)
	if _, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug: h.net.ID, SponsorMemberID: mc.ID, RecipientMemberID: md.ID, AmountMinor: 100, Policy: &spPol,
	}, h.clock.Now()); err != nil {
		t.Fatal(err)
	}
	h.clock.Advance(time.Minute)
	if _, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug: h.net.ID, SponsorMemberID: md.ID, RecipientMemberID: me.ID, AmountMinor: 100, Policy: &spPol,
	}, h.clock.Now()); err != nil {
		t.Fatal(err)
	}
	h.clock.Advance(time.Minute)
	ec, err := econapp.PostSponsorshipDonation(h.ctx, h.st.DB(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug: h.net.ID, SponsorMemberID: me.ID, RecipientMemberID: mc.ID, AmountMinor: 100, Policy: &spPol,
	}, h.clock.Now())
	if err != nil || !ec.Tainted || ec.PointsAwarded != 0 || ec.TaintReason != "cyclic_ring" {
		t.Fatalf("E->C must be tainted cyclic_ring with 0 points, got %+v err=%v", ec, err)
	}

	// Closed-window evaluation zeroes SponsorshipTrustUpliftBP for all 5 ring members.
	rep, err := econapp.EvaluateNetworkEconomics(h.ctx, h.st.DB(), h.net.ID, testStandingPolicy(1000, 1000, 2000), h.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range rep.MemberStandings {
		if st.SponsorshipTrustUpliftBP != 0 {
			t.Errorf("member %s in cycle received uplift %d, want 0", st.MemberID, st.SponsorshipTrustUpliftBP)
		}
	}

	rec, err := econapp.ReconcileNetworkEconomics(h.ctx, h.st.DB(), h.net.ID, h.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !rec.OK || rec.SponsorshipTainted != 2 || rec.SponsorshipCycleLegs != 5 {
		t.Fatalf("unexpected reconcile result: %+v", rec)
	}
	h.verifyLedger()
}

func TestGraphSeparationBucketsFromSettledTrades(t *testing.T) {
	h := newHarness(t, 1000)
	a, ma := h.addMember("a@example.org", "A")
	b, mb := h.addMember("b@example.org", "B")
	c, mc := h.addMember("c@example.org", "C")
	_, me := h.addMember("e@example.org", "E")

	// Chain A - B - C - F; E is isolated.
	f, mf := h.addMember("f@example.org", "F")
	_ = f
	h.trade(a, b, mb.ID, 100, "")
	h.trade(b, c, mc.ID, 100, "")
	h.trade(c, b, mb.ID, 50, "") // keep B liquid
	h.trade(a, b, mb.ID, 10, "") // duplicate edge must not change hop count
	h.trade(c, f, mf.ID, 100, "")

	for _, tc := range []struct {
		name string
		s, r string
		pool bool
		want econ.DegreeBucket
	}{
		{"hop1", ma.ID, mb.ID, false, econ.DegreeHop1},
		{"hop2", ma.ID, mc.ID, false, econ.DegreeHop2},
		{"hop3", ma.ID, mf.ID, false, econ.DegreeHop3Plus},
		{"disconnected", ma.ID, me.ID, false, econ.DegreeHop3Plus},
		{"anonymous_pool", ma.ID, mb.ID, true, econ.DegreeAnonymousPool},
		{"self", ma.ID, ma.ID, false, econ.DegreeSelf},
	} {
		got, err := econapp.ComputeGraphSeparationBucket(h.ctx, h.st.DB(), h.net.ID, tc.s, tc.r, tc.pool)
		if err != nil || got != tc.want {
			t.Errorf("%s: got (%q, %v), want (%q, nil)", tc.name, got, err, tc.want)
		}
	}
}

func TestFundedPromoGrantBudgetConservationAndVerifyLedger(t *testing.T) {
	h := newHarness(t, 1000)
	a, ma := h.addMember("a@example.org", "A")
	b, mb := h.addMember("b@example.org", "B")
	h.trade(b, a, ma.ID, 600, "") // A = +600, B = -600

	cfg := econapp.DefaultEconPolicyConfig(h.net.ID)
	cfg.PromoBudgetMinor = 500
	if _, err := econapp.SetEconPolicyConfig(h.ctx, h.st.DB(), econapp.SetEconPolicyConfigInput{
		NetworkIDOrSlug: h.net.ID, Config: cfg, AuthorizedBy: "treasury", Reason: "fund promo campaign",
	}, h.clock.Now()); err != nil {
		t.Fatal(err)
	}

	// Debt-only grant to positive member refused.
	if _, err := econapp.PostFundedPromoGrant(h.ctx, h.st.DB(), econapp.PromoGrantInput{
		NetworkIDOrSlug: h.net.ID, MemberID: ma.ID, AmountMinor: 100, DebtOnly: true,
		Reason: "relief", AuthorizedBy: "treasury",
	}, h.clock.Now()); !errors.Is(err, econapp.ErrDebtOnlyViolation) {
		t.Fatalf("expected ErrDebtOnlyViolation, got %v", err)
	}

	// Valid debt-only grant 300.
	g1, err := econapp.PostFundedPromoGrant(h.ctx, h.st.DB(), econapp.PromoGrantInput{
		NetworkIDOrSlug: h.net.ID, MemberID: mb.ID, AmountMinor: 300, DebtOnly: true,
		Reason: "relief-1", AuthorizedBy: "treasury", IdempotencyKey: "pg-1",
	}, h.clock.Now())
	if err != nil || g1.BudgetBeforeMinor != 500 || g1.BudgetAfterMinor != 200 {
		t.Fatalf("unexpected g1: %+v err=%v", g1, err)
	}
	replay, err := econapp.PostFundedPromoGrant(h.ctx, h.st.DB(), econapp.PromoGrantInput{
		NetworkIDOrSlug: h.net.ID, MemberID: mb.ID, AmountMinor: 300, DebtOnly: true,
		Reason: "relief-1", AuthorizedBy: "treasury", IdempotencyKey: "pg-1",
	}, h.clock.Now())
	if err != nil || !replay.Replayed || replay.ID != g1.ID {
		t.Fatalf("expected replay, got %+v err=%v", replay, err)
	}

	// Over-budget grant refused and rolled back cleanly.
	if _, err := econapp.PostFundedPromoGrant(h.ctx, h.st.DB(), econapp.PromoGrantInput{
		NetworkIDOrSlug: h.net.ID, MemberID: mb.ID, AmountMinor: 250, DebtOnly: true,
		Reason: "too-big", AuthorizedBy: "treasury",
	}, h.clock.Now()); !errors.Is(err, econapp.ErrBudgetExceeded) {
		t.Fatalf("expected ErrBudgetExceeded, got %v", err)
	}

	// Per-member cap enforced when explicit policy provided.
	pp := econ.PromoGrantPolicy{Version: "v1", CampaignID: "cap-test", PerMemberCapMinor: 350, DebtRepaymentOnly: true, AllowProbationary: true}
	if _, err := econapp.PostFundedPromoGrant(h.ctx, h.st.DB(), econapp.PromoGrantInput{
		NetworkIDOrSlug: h.net.ID, MemberID: mb.ID, AmountMinor: 100, Reason: "over-member-cap",
		AuthorizedBy: "treasury", Policy: &pp,
	}, h.clock.Now()); !errors.Is(err, econapp.ErrBudgetExceeded) {
		t.Fatalf("expected ErrBudgetExceeded for member cap, got %v", err)
	}

	// Cannot shrink promo budget below already-spent total.
	shrink := cfg
	shrink.PromoBudgetMinor = 299
	if _, err := econapp.SetEconPolicyConfig(h.ctx, h.st.DB(), econapp.SetEconPolicyConfigInput{
		NetworkIDOrSlug: h.net.ID, Config: shrink, AuthorizedBy: "treasury", Reason: "shrink",
	}, h.clock.Now()); !errors.Is(err, econapp.ErrBudgetExceeded) {
		t.Fatalf("expected ErrBudgetExceeded on shrink, got %v", err)
	}

	// Exact remaining budget 200 succeeds.
	h.clock.Advance(time.Minute)
	g2, err := econapp.PostFundedPromoGrant(h.ctx, h.st.DB(), econapp.PromoGrantInput{
		NetworkIDOrSlug: h.net.ID, MemberID: mb.ID, AmountMinor: 200, DebtOnly: true,
		Reason: "relief-2", AuthorizedBy: "treasury",
	}, h.clock.Now())
	if err != nil || g2.BudgetBeforeMinor != 200 || g2.BudgetAfterMinor != 0 {
		t.Fatalf("unexpected g2: %+v err=%v", g2, err)
	}

	h.verifyLedger()
	rec, err := econapp.ReconcileNetworkEconomics(h.ctx, h.st.DB(), h.net.ID, h.clock.Now())
	if err != nil || !rec.OK || rec.PromoGrantSpentMinor != 500 || rec.PromoBudgetRemainMinor != 0 || rec.WitnessedEconDebits != 2 {
		t.Fatalf("unexpected reconciliation: %+v err=%v", rec, err)
	}
}

func TestEvaluateNetworkEconomicsDeterminismPrivacyParityAndABU001(t *testing.T) {
	h := newHarness(t, 5000)
	// Clean pair, wash pair (X <-> Y), and 3-member circular ring (R1 -> R2 -> R3 -> R1).
	x, mx := h.addMember("x@example.org", "X-Private-Name")
	y, my := h.addMember("y@example.org", "Y-Private-Name")
	r1, mr1 := h.addMember("r1@example.org", "R1")
	r2, mr2 := h.addMember("r2@example.org", "R2")
	r3, mr3 := h.addMember("r3@example.org", "R3")

	// Listing by Y so listing count is populated.
	if _, err := h.svc.CreateListing(h.ctx, y, h.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Tools", Description: "Hand tools", IdempotencyKey: h.ids.New(),
	}); err != nil {
		t.Fatal(err)
	}

	// Wash reciprocity.
	h.trade(x, y, my.ID, 500, "")
	h.clock.Advance(24 * time.Hour)
	h.trade(y, x, mx.ID, 500, "")

	// 3-member conserved circular ring.
	h.clock.Advance(24 * time.Hour)
	h.trade(r1, r2, mr2.ID, 400, "")
	h.clock.Advance(24 * time.Hour)
	h.trade(r2, r3, mr3.ID, 400, "")
	h.clock.Advance(24 * time.Hour)
	h.trade(r3, r1, mr1.ID, 400, "")

	pol := testStandingPolicy(1000, 1000, 2000)
	evalAt := h.clock.Now().Add(31 * 24 * time.Hour) // past 30-day probation

	repPublic, err := econapp.EvaluateNetworkEconomicsWithOptions(h.ctx, h.st.DB(), h.net.ID, pol, evalAt, econapp.EvalOptions{
		IncludeReviewerCodes: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	repAgain, err := econapp.EvaluateNetworkEconomicsWithOptions(h.ctx, h.st.DB(), h.net.ID, pol, evalAt, econapp.EvalOptions{
		IncludeReviewerCodes: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	b1, _ := json.Marshal(repPublic)
	b2, _ := json.Marshal(repAgain)
	if string(b1) != string(b2) {
		t.Fatal("EvaluateNetworkEconomics is not deterministic across repeated runs")
	}
	// Zero PII in output.
	if strings.Contains(string(b1), "example.org") || strings.Contains(string(b1), "X-Private-Name") {
		t.Fatalf("report leaked PII: %s", string(b1))
	}
	// Cohort suppressed below MinCohort(10), zero-sum still verified.
	if !repPublic.ZeroSumOK || !repPublic.Circulation.Suppressed || !repPublic.Cohort.Suppressed {
		t.Fatalf("expected zero-sum OK with cohort suppression: zeroSum=%v circSup=%v cohortSup=%v",
			repPublic.ZeroSumOK, repPublic.Circulation.Suppressed, repPublic.Cohort.Suppressed)
	}
	// Member-safe view omits ReviewerCodes.
	for _, st := range repPublic.MemberStandings {
		if len(st.ReviewerCodes) != 0 {
			t.Errorf("member-safe report leaked ReviewerCodes for %s: %v", st.MemberID, st.ReviewerCodes)
		}
	}

	// Reviewer view surfaces wash reciprocity & circular ring; PrivacyModeUsed parity holds.
	privFlags := map[string]bool{mx.ID: true, my.ID: true, mr1.ID: true, mr2.ID: true, mr3.ID: true}
	repPriv, err := econapp.EvaluateNetworkEconomicsWithOptions(h.ctx, h.st.DB(), h.net.ID, pol, evalAt, econapp.EvalOptions{
		PrivacyModeByMember:  privFlags,
		IncludeReviewerCodes: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if repPriv.AbuseSummary.ReasonCounts[econ.ReasonWashTradeReciprocity] == 0 {
		t.Fatalf("expected wash_trade_reciprocity in abuse summary: %+v", repPriv.AbuseSummary)
	}
	if repPriv.AbuseSummary.ReasonCounts[econ.ReasonCircularRing] == 0 {
		t.Fatalf("expected circular_ring in abuse summary: %+v", repPriv.AbuseSummary)
	}
	if len(repPublic.MemberStandings) != len(repPriv.MemberStandings) {
		t.Fatal("standing count mismatch")
	}
	for i := range repPublic.MemberStandings {
		aSt, bSt := repPublic.MemberStandings[i], repPriv.MemberStandings[i]
		if aSt.Trust != bSt.Trust || aSt.Limit != bSt.Limit {
			t.Errorf("privacy-mode parity violated for %s: public=(%v,%v) private=(%v,%v)",
				aSt.MemberID, aSt.Trust, aSt.Limit, bSt.Trust, bSt.Limit)
		}
	}
	// Probation boundary check: at day 29 member is still probationary with 0.5x reference trade (500).
	repDay29, err := econapp.EvaluateNetworkEconomics(h.ctx, h.st.DB(), h.net.ID, pol, testEpoch.Add(29*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range repDay29.MemberStandings {
		if !st.Probationary || st.EffectiveLimitMinor != 500 {
			t.Errorf("day 29 member %s: probationary=%v limit=%d, want true/500", st.MemberID, st.Probationary, st.EffectiveLimitMinor)
		}
	}
}
