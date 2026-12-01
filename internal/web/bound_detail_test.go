package web

import (
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// UX-047: each bound phrase the policy validation can produce keeps its English wording
// and is rendered from the catalogue, so translators receive complete sentences.
func TestBoundDetailsMatchServicePolicyPhrases(t *testing.T) {
	bad := domain.DefaultPolicy()
	bad.CurrencyName = ""
	bad.Decimals = domain.MaxDecimals + 1
	bad.DefaultCreditLimit = -1
	bad.MaxTxAmount = 0
	bad.ProposalExpiryDays = 0
	bad.DisputeWindowDays = 0
	bad.JoinMode = "bogus"
	bad.DepartureRule = "bogus"
	bad.SignupGrant = -1
	bad.LimitWarningDays = -1
	bad.DualControlThreshold = -1
	bad.ResponsePeriodDays = -1
	bad.ReReviewWindowDays = 0
	bad.LimitWarningPercent = 0
	bad.InactivityDays = 1
	bad.DirectoryVisibility = "public"
	err := bad.Validate()
	de, ok := err.(*domain.Error)
	if !ok || len(de.Fields) == 0 {
		t.Fatalf("expected policy field errors, got %v", err)
	}
	for _, f := range de.Fields {
		text, matched := boundDetail(f.Detail)
		if !matched {
			t.Errorf("%s: no catalogue rule for %q", f.Field, f.Detail)
			continue
		}
		if text != f.Detail {
			t.Errorf("%s: catalogue text %q differs from service wording %q", f.Field, text, f.Detail)
		}
		if fieldDetail(f) != f.Detail {
			t.Errorf("%s: fieldDetail changed wording to %q", f.Field, fieldDetail(f))
		}
	}
}

func TestBoundDetailLeavesUnlistedWordingAlone(t *testing.T) {
	if _, ok := boundDetail("must be 1 minute"); ok {
		t.Fatal("unlisted phrase matched a bound rule")
	}
	// A policy-bound phrase on an unrelated field is literal data and keeps its
	// wording. Known title constraints have their own catalogue mapping.
	f := domain.FieldError{Field: "description", Detail: "must be 1 to 40 characters"}
	if got := fieldDetail(f); got != f.Detail {
		t.Fatalf("non-policy field was translated: %q", got)
	}
	if !policyFields["decimals"] || policyFields["title"] {
		t.Fatal("policy field scope is wrong")
	}
}
