package service

import (
	"math"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
)

func TestProposalCreditBoundaries(t *testing.T) {
	for _, tc := range []struct{ balance, limit, reserved, want int64 }{
		{-100, 50, 20, -70},
		{0, 100, 40, 60},
		{-1, 0, math.MaxInt64, math.MinInt64},
	} {
		if got, err := availableCredit(tc.balance, tc.limit, tc.reserved); err != nil || got != tc.want {
			t.Fatalf("projection %+v = %d, %v", tc, got, err)
		}
	}
	for _, v := range [][3]int64{{-2, 0, math.MaxInt64}, {math.MaxInt64, 1, 0}, {0, 0, math.MinInt64}, {0, -1, 0}} {
		if got, err := availableCredit(v[0], v[1], v[2]); got != 0 || domain.CodeOf(err) != domain.CodeInternal {
			t.Fatalf("invalid projection %v yielded %d, %v", v, got, err)
		}
	}
	if !coversProposal(100, 60, 40) || coversProposal(99, 60, 40) ||
		coversProposal(math.MaxInt64, 1, math.MaxInt64) || coversProposal(0, 1, -1) {
		t.Fatal("incorrect same-pair request exposure")
	}
}
