package web

import (
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// UX-047: English policy details equal their catalogue text, so use a distinct
// existing message to prove that the UI actually dispatches through the catalogue.
// This test must stay serial: it temporarily replaces one package-level rule.
func TestPolicyBoundDetailRoutingUsesCatalogueAndPreservesLiterals(t *testing.T) {
	const detail = "must be >= 0 and within platform maximum"
	const sentinelKey = "validation.detail.choice_required"
	sentinel := messages.Text(sentinelKey)
	if sentinel == detail {
		t.Fatal("routing sentinel must differ from the literal service detail")
	}

	originalRules := boundDetailRules
	boundDetailRules = append(boundDetailRules[:0:0], boundDetailRules...)
	t.Cleanup(func() { boundDetailRules = originalRules })
	matched := 0
	for i := range boundDetailRules {
		parts := boundDetailRules[i].re.FindStringSubmatch(detail)
		if parts == nil {
			continue
		}
		if len(parts) != 1 {
			t.Fatal("routing sentinel requires a rule without formatting arguments")
		}
		boundDetailRules[i].key = sentinelKey
		matched++
	}
	if matched != 1 {
		t.Fatalf("expected one policy-bound rule, got %d", matched)
	}

	for _, tc := range []struct {
		name, field, detail, want string
	}{
		{"policy detail uses catalogue", "default_credit_limit", detail, sentinel},
		{"unrelated field stays literal", "description", detail, detail},
		{"title with a different constraint stays literal", "title", detail, detail},
		{"body with a different constraint stays literal", "body", detail, detail},
		{"unknown field stays literal", "future_policy_field", detail, detail},
		{"field name is exact", "default_credit_limit ", detail, detail},
		{"prefixed detail stays literal", "default_credit_limit", "Notice: " + detail, "Notice: " + detail},
		{"suffixed detail stays literal", "default_credit_limit", detail + ".", detail + "."},
		{"trailing newline stays literal", "default_credit_limit", detail + "\n", detail + "\n"},
		{"changed bound stays literal", "default_credit_limit", "must be >= 00 and within platform maximum", "must be >= 00 and within platform maximum"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := domain.FieldError{Field: tc.field, Detail: tc.detail}
			if got := fieldDetail(f); got != tc.want {
				t.Fatalf("fieldDetail(%q, %q) = %q, want %q", tc.field, tc.detail, got, tc.want)
			}
		})
	}
}
