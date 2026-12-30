package contract

import (
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func TestListingPriceFilterMatchesOpenAPI(t *testing.T) {
	h := newHarness(t)
	admin := h.env.Person("admin")
	net, _ := h.env.Network(admin, "acme", nil)
	alice, _ := h.env.Member(admin, net, "alice")
	tok := h.token(alice, domain.ScopeRead)

	p500 := int64(500)
	p2000 := int64(2000)
	testutil.Must(h.env.Svc.CreateListing(h.env.Ctx, admin, net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Budget", Price: &p500, IdempotencyKey: h.key(),
	}))
	testutil.Must(h.env.Svc.CreateListing(h.env.Ctx, admin, net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Premium", Price: &p2000, IdempotencyKey: h.key(),
	}))

	// Valid requests & responses match docs/api/openapi.yaml.
	h.do(200, call{method: "GET", path: "/listings?min_price_minor=0&max_price_minor=2000", token: tok})
	h.do(200, call{method: "GET", path: "/listings?min_price_minor=500", token: tok})
	h.do(200, call{method: "GET", path: "/listings?max_price_minor=1000", token: tok})

	// Invalid bounds produce OpenAPI-compliant 400 Problem responses.
	h.do(400, call{method: "GET", path: "/listings?min_price_minor=-1", token: tok, skipRequest: true})
	h.do(400, call{method: "GET", path: "/listings?min_price_minor=2000&max_price_minor=500", token: tok})
	h.do(400, call{method: "GET", path: "/listings?max_price_minor=12.50", token: tok, skipRequest: true})
}
