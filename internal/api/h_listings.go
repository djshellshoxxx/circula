package api

import (
	"encoding/json"
	"errors"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

func parsePriceQuery(c *reqCtx, name string) (*int64, string, error) {
	vals, ok := c.query[name]
	if !ok {
		return nil, "", nil
	}
	if len(vals) > 1 {
		return nil, "", invalidQuery(name + " must not be repeated")
	}
	v, err := parseMinor(name, vals[0], true)
	if err != nil {
		return nil, "", invalidQuery(name + " must be a canonical non-negative integer string of minor units")
	}
	return &v, minor(v), nil
}

func (s *server) listListings(c *reqCtx) error { // API-046
	if err := c.only("limit", "cursor", "kind", "q", "member_id", "min_price_minor", "max_price_minor"); err != nil {
		return err
	}
	kind := domain.ListingType(c.query.Get("kind"))
	if kind != "" && kind != domain.ListingOffer && kind != domain.ListingRequest {
		return invalidQuery("kind must be offer or request")
	}
	q, mid := c.query.Get("q"), c.query.Get("member_id")
	if len(q) > 200 {
		return invalidQuery("q is too long")
	}
	minPrice, minKey, err := parsePriceQuery(c, "min_price_minor")
	if err != nil {
		return err
	}
	maxPrice, maxKey, err := parsePriceQuery(c, "max_price_minor")
	if err != nil {
		return err
	}
	if minPrice != nil && maxPrice != nil && *minPrice > *maxPrice {
		return invalidQuery("max_price_minor must not be below min_price_minor")
	}
	p, err := c.page(string(kind) + "|" + q + "|" + mid + "|" + minKey + "|" + maxKey)
	if err != nil {
		return err
	}
	rows, next, err := collect(c, p, func(pg service.Page) ([]*domain.Listing, error) {
		return s.svc.ListListings(c.r.Context(), c.actor, c.netID,
			service.ListingQuery{Type: kind, Query: q, MemberID: mid, MinPrice: minPrice, MaxPrice: maxPrice, Page: pg})
	}, func(l *domain.Listing) string { return l.ID }, nil)
	if err != nil {
		return err
	}
	out := make([]listingDTO, 0, len(rows))
	for _, l := range rows {
		out = append(out, toListing(l))
	}
	return listOK(c, out, next)
}

type createListingReq struct {
	Kind        string  `json:"kind"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	PriceMinor  *string `json:"price_minor"`
}

func (s *server) createListing(c *reqCtx) error { // API-046
	var in createListingReq
	if err := c.decode(&in); err != nil {
		return err
	}
	var price *int64
	if in.PriceMinor != nil {
		v, err := parseMinor("price_minor", *in.PriceMinor, false)
		if err != nil {
			return err
		}
		price = &v
	}
	l, err := s.svc.CreateListing(c.r.Context(), c.actor, c.netID, service.ListingInput{Type: domain.ListingType(in.Kind),
		Title: in.Title, Description: in.Description, Price: price, IdempotencyKey: c.idemKey})
	if err != nil {
		return err
	}
	c.w.Header().Set("ETag", listingETag(l))
	return ok(c, 201, toListing(l))
}

// ownListing reads one of the caller's listings (any status). Not found
// covers other people's listings (API-017).
func (s *server) ownListing(c *reqCtx, id string) (*domain.Listing, error) {
	l, err := s.svc.GetListing(c.r.Context(), c.actor, c.netID, id)
	if err != nil {
		return nil, err
	}
	if l.MemberID != c.member.ID {
		return nil, notFoundErr()
	}
	return l, nil
}

type patchListingReq struct {
	Title       json.RawMessage `json:"title"`
	Description json.RawMessage `json:"description"`
	PriceMinor  json.RawMessage `json:"price_minor"`
	Status      json.RawMessage `json:"status"`
}

func isNull(r json.RawMessage) bool { return string(r) == "null" }

func rawString(field string, r json.RawMessage) (string, error) {
	var v string
	if isNull(r) || json.Unmarshal(r, &v) != nil {
		return "", validation(field, "invalid-type", "must be a string")
	}
	return v, nil
}

func (s *server) patchListing(c *reqCtx) error { // API-047 (merge-patch + If-Match)
	var in patchListingReq
	if err := c.decode(&in); err != nil {
		return err
	}
	s.casMu.Lock()
	defer s.casMu.Unlock()
	cur, err := s.ownListing(c, c.r.PathValue("id"))
	if err != nil {
		return err
	}
	wildcard, err := c.requireIfMatch(listingETag(cur))
	if err != nil {
		return err
	}
	u := service.ListingUpdate{ListingID: cur.ID, ExpectedRevision: service.ListingRevision(cur)}
	// Wildcard checks existence only. Explicit validators also bind the
	// service write unit, covering owner edits made outside this adapter.
	if wildcard {
		u.ExpectedRevision = ""
	}
	if in.Title != nil {
		v, err := rawString("title", in.Title)
		if err != nil {
			return err
		}
		u.Title = &v
	}
	if in.Description != nil {
		v, err := rawString("description", in.Description)
		if err != nil {
			return err
		}
		u.Description = &v
	}
	if in.Status != nil {
		v, err := rawString("status", in.Status)
		if err != nil {
			return err
		}
		st := domain.ListingStatus(v)
		u.Status = &st
	}
	if in.PriceMinor != nil {
		if isNull(in.PriceMinor) {
			u.ClearPrice = true
		} else {
			v, err := rawString("price_minor", in.PriceMinor)
			if err != nil {
				return err
			}
			n, err := parseMinor("price_minor", v, false)
			if err != nil {
				return err
			}
			u.Price = &n
		}
	}
	l, err := s.svc.UpdateListing(c.r.Context(), c.actor, c.netID, u)
	if errors.Is(err, service.ErrListingChanged) {
		return &apiError{status: 412, code: "precondition-failed", detail: "If-Match does not match the current version"}
	}
	if err != nil {
		return err
	}
	c.w.Header().Set("ETag", listingETag(l))
	return ok(c, 200, toListing(l))
}
