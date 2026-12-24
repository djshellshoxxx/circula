package web

import (
	"errors"
	"html/template"
	"net/http"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/listings/{id}", s.netH(s.listingDetail))
		s.mux.HandleFunc("POST /n/{slug}/listings/{id}/status", s.netH(s.listingStatusPost))
	})
}

func isListingChanged(err error) bool {
	return errors.Is(err, service.ErrListingChanged)
}

type listingDetailData struct {
	Listing   *domain.Listing
	OwnerName string
	OwnerRef  string
	Price     string
	Unit      string
	Own       bool
	Archived  bool
	Direction string
	Rev       string
	CreatedAt template.HTML
	UpdatedAt template.HTML
}

func (c *rc) buildListingDetail(l *domain.Listing) *listingDetailData {
	n := c.memberNames()
	dir := "pay"
	if l.Type == domain.ListingRequest {
		dir = "request"
	}
	d := &listingDetailData{
		Listing:   l,
		OwnerName: n.of(l.MemberID),
		OwnerRef:  memberRef(l.MemberID),
		Own:       l.MemberID == c.Me.ID,
		Archived:  l.Status == domain.ListingArchived,
		Direction: dir,
		Rev:       service.ListingRevision(l),
		CreatedAt: c.when(l.CreatedAt),
		UpdatedAt: c.when(l.UpdatedAt),
	}
	if l.Price != nil {
		d.Price = domain.FormatAmount(*l.Price, c.Net.Policy.Decimals)
		d.Unit = unitFor(c.Net.Policy.CurrencyName, *l.Price, c.Net.Policy.Decimals)
	}
	return d
}

// listingDetail renders a read-only view of one listing (SEC-004).
// Active members see active listings of active owners and any listing of their own.
func (s *server) listingDetail(w http.ResponseWriter, r *http.Request, c *rc) {
	l, err := s.svc.GetListing(r.Context(), c.actor, c.netID(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, c, "listing_detail", http.StatusOK, &page{
		Title: messages.Text("listing.detail.title"),
		D:     c.buildListingDetail(l),
	})
}

// listingStatusPost applies a quick pause, reactivate, or archive transition to
// the caller's own listing with optimistic concurrency checking via rev.
func (s *server) listingStatusPost(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isActive() {
		s.fail(w, r, domain.Forbidden("only active members can edit listings"))
		return
	}
	id := r.PathValue("id")
	l, err := c.myListing(id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	target := domain.ListingStatus(strings.TrimSpace(r.PostFormValue("status")))
	if target != domain.ListingActive && target != domain.ListingPaused && target != domain.ListingArchived {
		s.render(w, r, c, "listing_detail", http.StatusUnprocessableEntity, &page{
			Title:   messages.Text("listing.detail.title"),
			D:       c.buildListingDetail(l),
			Summary: messages.Text("listing.status_action_invalid"),
		})
		return
	}
	rev := strings.TrimSpace(r.PostFormValue("rev"))
	updated, err := s.svc.UpdateListing(r.Context(), c.actor, c.netID(), service.ListingUpdate{
		ListingID:        id,
		Status:           &target,
		ExpectedRevision: rev,
	})
	if err != nil {
		cur, curErr := c.myListing(id)
		if curErr != nil {
			cur = l
		}
		if isListingChanged(err) {
			s.render(w, r, c, "listing_detail", http.StatusConflict, &page{
				Title:   messages.Text("listing.detail.title"),
				D:       c.buildListingDetail(cur),
				Summary: messages.Text("listing.status_action_conflict"),
			})
			return
		}
		s.formFail(w, r, c, "listing_detail", &page{
			Title: messages.Text("listing.detail.title"),
			D:     c.buildListingDetail(cur),
		}, err)
		return
	}
	flash := messages.Text("listing.saved")
	switch updated.Status {
	case domain.ListingPaused:
		flash = messages.Text("listing.status_action_paused")
	case domain.ListingActive:
		flash = messages.Text("listing.status_action_reactivated")
	case domain.ListingArchived:
		flash = messages.Text("listing.status_action_archived")
	}
	s.setFlash(w, r, flash)
	http.Redirect(w, r, c.base()+"/listings/"+updated.ID, http.StatusSeeOther) //nolint:gosec // G710: fixed local prefix, server-generated id
}
