package service

import (
	"context"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

type fixedIDGen string

func (g fixedIDGen) New() string { return string(g) }

type erasureDeferralProbe struct {
	store.Store
	store.Tx
	erasure         *domain.ErasureRecord
	member          *domain.Member
	txs             []*domain.Transaction
	disputes        []*domain.Dispute
	pending         *domain.ErasureDeferral
	inserted        int
	superseded      int
	audited         int
	notified        int
	queriedErasure  bool
	queriedDisputes bool
}

func (p *erasureDeferralProbe) Update(_ context.Context, fn func(store.Tx) error) error {
	return fn(p)
}

func (p *erasureDeferralProbe) GetNetwork(id string) (*domain.Network, error) {
	return &domain.Network{ID: id, Status: domain.NetworkActive}, nil
}

func (p *erasureDeferralProbe) CountActiveAdmins(string, time.Time) (int, error) {
	return 1, nil
}

func (p *erasureDeferralProbe) GetErasure(_, _ string) (*domain.ErasureRecord, error) {
	p.queriedErasure = true
	return p.erasure, nil
}

func (p *erasureDeferralProbe) GetMember(_, _ string) (*domain.Member, error) {
	if p.member == nil {
		return nil, domain.NotFound("member")
	}
	return p.member, nil
}

func (p *erasureDeferralProbe) ListTransactions(_ string, _ store.TxFilter) ([]*domain.Transaction, error) {
	return p.txs, nil
}

func (p *erasureDeferralProbe) ListDisputes(_ string, _ store.DisputeFilter) ([]*domain.Dispute, error) {
	p.queriedDisputes = true
	return p.disputes, nil
}

func (p *erasureDeferralProbe) GetPendingErasureDeferral(_, _ string) (*domain.ErasureDeferral, error) {
	return p.pending, nil
}

func (p *erasureDeferralProbe) InsertErasureDeferral(*domain.ErasureDeferral) error {
	p.inserted++
	return nil
}

func (p *erasureDeferralProbe) SupersedeErasureDeferral(string, time.Time) error {
	p.superseded++
	return nil
}

func (p *erasureDeferralProbe) AppendAudit(*domain.AuditEvent) error {
	p.audited++
	return nil
}

func (p *erasureDeferralProbe) InsertNotification(store.Notification) (bool, error) {
	p.notified++
	return true, nil
}

func TestRecordErasureDeferralRechecksState(t *testing.T) {
	now := time.Date(2026, 12, 19, 5, 0, 0, 0, time.UTC)
	actor := domain.SystemActor("test")
	req := &erasureDeferralRequest{
		memberID: "mem-1",
		personID: "per-1",
		self:     false,
		blockers: []string{"unresolved dispute d-1"},
	}

	cases := []struct {
		name              string
		erasure           *domain.ErasureRecord
		memberStatus      domain.MemberStatus
		disputes          []*domain.Dispute
		wantQueriedDisput bool
	}{
		{
			name:              "concurrently_erased_skips_deferral",
			erasure:           &domain.ErasureRecord{MemberID: "mem-1", NetworkID: "net-1"},
			memberStatus:      domain.MemberDeparted,
			disputes:          []*domain.Dispute{{ID: "d-1", OpenedBy: "mem-1", Status: domain.DisputeOpen}},
			wantQueriedDisput: false,
		},
		{
			name:              "member_no_longer_departed_skips_deferral",
			memberStatus:      domain.MemberActive,
			disputes:          []*domain.Dispute{{ID: "d-1", OpenedBy: "mem-1", Status: domain.DisputeOpen}},
			wantQueriedDisput: false,
		},
		{
			name:              "dispute_resolved_skips_deferral",
			memberStatus:      domain.MemberDeparted,
			disputes:          []*domain.Dispute{},
			wantQueriedDisput: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe := &erasureDeferralProbe{
				erasure:  tc.erasure,
				member:   &domain.Member{ID: "mem-1", NetworkID: "net-1", PersonID: "per-1", Status: tc.memberStatus},
				disputes: tc.disputes,
			}
			svc, err := New(probe, Config{
				Clock: platformAuditClock{at: now},
				IDs:   fixedIDGen("id-1"),
			})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			if err := svc.recordErasureDeferral(context.Background(), actor, "net-1", req); err != nil {
				t.Fatalf("recordErasureDeferral: %v", err)
			}
			if probe.inserted != 0 || probe.superseded != 0 || probe.audited != 0 || probe.notified != 0 {
				t.Fatalf("unexpected side effects: inserted=%d superseded=%d audited=%d notified=%d",
					probe.inserted, probe.superseded, probe.audited, probe.notified)
			}
			if !probe.queriedErasure {
				t.Fatal("expected GetErasure re-check inside transaction")
			}
			if probe.queriedDisputes != tc.wantQueriedDisput {
				t.Fatalf("queriedDisputes = %v, want %v", probe.queriedDisputes, tc.wantQueriedDisput)
			}
		})
	}
}
