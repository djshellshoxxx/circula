package web

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/histbal"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

const perPage = 25

func (s *server) homeRoutes() {
	s.mux.HandleFunc("GET /{$}", s.home)
	s.mux.HandleFunc("GET /n/{slug}/{$}", s.netH(s.dashboard))
	s.mux.HandleFunc("GET /n/{slug}/about", s.netH(s.aboutNetwork))
	s.mux.HandleFunc("GET /n/{slug}/history", s.netH(s.history))
	s.mux.HandleFunc("GET /n/{slug}/audit", s.netH(s.myAuditPage)) // FR-082
	s.mux.HandleFunc("POST /n/{slug}/export", s.netH(s.exportMine))
	s.mux.HandleFunc("GET /n/{slug}/directory", s.netH(s.directory))
	s.mux.HandleFunc("GET /n/{slug}/members/{id}", s.netH(s.profile))
	s.mux.HandleFunc("GET /n/{slug}/listings", s.netH(s.listings))
	s.mux.HandleFunc("GET /n/{slug}/listings/new", s.netH(s.listingForm))
	s.mux.HandleFunc("POST /n/{slug}/listings/new", s.netH(s.listingCreate))
	s.mux.HandleFunc("GET /n/{slug}/listings/{id}/edit", s.netH(s.listingEditForm))
	s.mux.HandleFunc("POST /n/{slug}/listings/{id}/edit", s.netH(s.listingEdit))
}

// VIS-002: network information uses the same read boundary as its history.
func (s *server) aboutNetwork(w http.ResponseWriter, r *http.Request, c *rc) {
	s.render(w, r, c, "about", 200, &page{Title: messages.Text("about.title", c.Net.Name), D: &aboutData{Rules: buildPolicySummary(c)}})
}

// netLink is one picker row. Balance and Role are the viewer's own, set only
// when they belong to several networks (E20); both are empty otherwise.
type netLink struct{ Name, Slug, Status, Balance, Role string }

// pickerRole names the viewer's role in one network from their own membership.
func pickerRole(m *domain.Member) string {
	var parts []string
	if m.HasRole(domain.RoleAdmin) {
		parts = append(parts, messages.Text("onboarding.networks.role.admin"))
	}
	if m.HasRole(domain.RoleReviewer) {
		parts = append(parts, messages.Text("onboarding.networks.role.reviewer"))
	}
	if len(parts) == 0 {
		return messages.Text("onboarding.networks.role.member")
	}
	return strings.Join(parts, ", ")
}

func (s *server) home(w http.ResponseWriter, r *http.Request) {
	a, _, ok := s.authenticate(r)
	if !ok {
		s.toLogin(w, r)
		return
	}
	if a.MustChangePassword { // SEC-008 also applies before choosing a network.
		s.mustChange(w, r)
		return
	}
	mems, err := s.svc.MyMemberships(r.Context(), a)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var active, past []netLink
	for _, m := range mems {
		n, err := s.svc.GetNetwork(r.Context(), a, m.NetworkID)
		if err != nil {
			continue
		}
		link := netLink{Name: n.Name, Slug: n.Slug, Status: string(m.Status)}
		if m.Status == domain.MemberDeparted {
			past = append(past, link)
			continue
		}
		if len(mems) > 1 {
			link.Role = pickerRole(m)
			if b, err := s.svc.GetBalance(r.Context(), a, m.NetworkID); err == nil { // pending members have no account
				link.Balance = messages.Text("balance.amount", minus(plainAmt(b.Balance, b.Decimals)), unitFor(n.Policy.CurrencyName, b.Balance, b.Decimals))
			}
		}
		active = append(active, link)
	}
	if len(active) == 1 && len(past) == 0 {
		http.Redirect(w, r, "/n/"+active[0].Slug, http.StatusSeeOther)
		return
	}
	links := append(active, past...)
	s.render(w, r, nil, "networks", 200, &page{Title: messages.Text("onboarding.networks.title"), D: links})
}

type dash struct {
	Card        *balanceCard
	CardContext *balanceContext // read-only personal credit limit and restriction notes
	Needs       []txRow
	Outgoing    []txRow
	Recent      []txRow
	Notices     []annRow
	Activity    *activitySummary // the viewing member's own last-30-days trades; nil when unavailable
	Onboard     *onboardList     // E03 "Get started" checklist; nil once every step is done or unknown
	Err         string
}

// onboardItem is one step of the E03 checklist. Done is read from existing service reads.
type onboardItem struct {
	Done        bool
	Label, Href string
}

// onboardList is the member's incomplete-only onboarding checklist (E03).
type onboardList struct{ Items []onboardItem }

// onboarding builds the viewer's checklist from existing reads only. Joining
// terms are always accepted by the time a member reads the dashboard. It returns
// nil when every step is done, or when a read fails: the block is then hidden
// rather than showing a wrong state. act is the 30-day summary, if known.
func (c *rc) onboarding(act *activitySummary) *onboardList {
	ctx := c.ctx
	hasActive, err := c.hasActiveListing()
	if err != nil {
		return nil
	}
	traded, err := c.hasTrade(act)
	if err != nil {
		return nil
	}
	remaining, err := c.s.svc.RecoveryCodesRemaining(ctx, c.actor)
	if err != nil {
		return nil
	}
	items := []onboardItem{
		{Done: true, Label: messages.Text("dashboard.onboard_terms"), Href: c.base() + "/policy"},
		{Done: hasActive, Label: messages.Text("dashboard.onboard_listing"), Href: c.base() + "/listings/new"},
		{Done: traded, Label: messages.Text("dashboard.onboard_trade"), Href: c.base() + "/listings"},
		{Done: remaining > 0, Label: messages.Text("dashboard.onboard_recovery"), Href: "/account/recovery-codes"},
	}
	for _, it := range items {
		if !it.Done {
			return &onboardList{Items: items}
		}
	}
	return nil
}

// hasActiveListing reports whether the viewer has at least one active listing,
// scanning newest first in bounded pages so older active listings are not
// hidden behind paused or archived ones.
func (c *rc) hasActiveListing() (bool, error) {
	const pageLimit = 100
	after := ""
	for i := 0; i < activityMaxPages; i++ {
		listed, err := c.s.svc.ListListings(c.ctx, c.actor, c.netID(), service.ListingQuery{MemberID: c.Me.ID, Page: service.Page{AfterID: after, Limit: pageLimit}})
		if err != nil {
			return false, err
		}
		for _, l := range listed {
			after = l.ID
			if l.Status == domain.ListingActive {
				return true, nil
			}
		}
		if len(listed) < pageLimit {
			break
		}
	}
	return false, nil
}

// hasTrade reports whether the viewer ever completed a trade on this network. A
// recent trade in act settles it; otherwise the viewer's own history is scanned
// newest first, bounded by activityMaxPages.
func (c *rc) hasTrade(act *activitySummary) (bool, error) {
	if act != nil && act.InCount+act.OutCount > 0 {
		return true, nil
	}
	const pageLimit = 100
	after := ""
	for i := 0; i < activityMaxPages; i++ {
		txs, err := c.s.svc.ListTransactions(c.ctx, c.actor, c.netID(), []domain.TxStatus{domain.TxCompleted, domain.TxDisputed},
			service.Page{AfterID: after, Limit: pageLimit})
		if err != nil {
			return false, err
		}
		for _, t := range txs {
			after = t.ID
			if t.Kind == domain.KindTrade && (t.PayeeMemberID == c.Me.ID || t.PayerMemberID == c.Me.ID) {
				return true, nil
			}
		}
		if len(txs) < pageLimit {
			break
		}
	}
	return false, nil
}

// activityDays is the window of the dashboard trade summary.
const activityDays = 30

// activityMaxPages bounds the history scan of one dashboard view.
const activityMaxPages = 4

// activitySummary counts and totals the viewing member's completed trades in
// the window. Totals are exact minor units, net of any reversals.
// It reads history only and never writes to the ledger.
type activitySummary struct {
	InCount, OutCount int
	In, Out           int64
	Partial           bool // the bounded scan stopped before reaching older history
}

// memberActivity summarises the viewer's trades completed within activityDays
// of now from the existing member-scoped history read. Open proposals complete
// no later than MaxProposalExpiryDays after they were proposed, so the scan can
// stop once proposals are older than the window plus that bound.
func (s *server) memberActivity(ctx context.Context, c *rc, now time.Time) (*activitySummary, error) {
	cutoff := now.AddDate(0, 0, -activityDays)
	stop := cutoff.AddDate(0, 0, -domain.MaxProposalExpiryDays)
	const pageLimit = 500
	sum := &activitySummary{}
	after := ""
	for i := 0; ; i++ {
		txs, err := s.svc.ListTransactions(ctx, c.actor, c.netID(), []domain.TxStatus{domain.TxCompleted, domain.TxDisputed},
			service.Page{AfterID: after, Limit: pageLimit})
		if err != nil {
			return nil, err
		}
		for _, t := range txs {
			after = t.ID
			if t.ProposedAt.Before(stop) {
				return sum, nil
			}
			if t.Kind != domain.KindTrade || t.CompletedAt == nil || t.CompletedAt.Before(cutoff) || t.CompletedAt.After(now) {
				continue
			}
			net := t.Amount - t.ReversedTotal
			switch {
			case net <= 0:
			case t.PayeeMemberID == c.Me.ID:
				sum.InCount++
				sum.In += net
			case t.PayerMemberID == c.Me.ID:
				sum.OutCount++
				sum.Out += net
			}
		}
		if len(txs) < pageLimit {
			return sum, nil
		}
		if i+1 >= activityMaxPages {
			sum.Partial = true
			return sum, nil
		}
	}
}

// annRow is one announcement on the dashboard.
type annRow struct {
	ID, Title, Body string
	At              template.HTML
}

// announcementRows loads the announcements in force. A failure shows none: they are
// secondary to the balance and the trades waiting for the member.
func (c *rc) announcementRows() []annRow {
	as, err := c.s.svc.ListAnnouncements(c.ctx, c.actor, c.netID(), service.Page{Limit: 5})
	if err != nil {
		return nil
	}
	var out []annRow
	for _, a := range as {
		out = append(out, annRow{ID: a.ID, Title: a.Title, Body: a.Body, At: c.when(a.EffectiveAt)})
	}
	return out
}

// allPending returns every open proposal of the caller, oldest included, by paging the filtered
// query to its end (WEB-02): the dashboard never stops at a fixed window.
func (c *rc) allPending() ([]*domain.Transaction, error) {
	const page = 500
	var out []*domain.Transaction
	after := ""
	for {
		ts, err := c.s.svc.ListPendingForActor(c.ctx, c.actor, c.netID(), service.PendingQuery{Page: service.Page{AfterID: after, Limit: page}})
		if err != nil {
			return out, err
		}
		out = append(out, ts...)
		if len(ts) < page {
			return out, nil
		}
		after = ts[len(ts)-1].ID
	}
}

func (s *server) dashboard(w http.ResponseWriter, r *http.Request, c *rc) {
	d := &dash{}
	b, err := s.svc.GetBalance(r.Context(), c.actor, c.netID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d.Card = makeCard(b, c.Net.Policy.CurrencyName)
	d.CardContext = buildBalanceContext(c, b)
	// Open proposals come from a filtered query, so an old proposal is never
	// hidden behind a window of newer activity (WEB-02, FR-053).
	pending, perr := c.allPending()
	d.Notices = c.announcementRows()
	recent, rerr := s.svc.ListTransactions(r.Context(), c.actor, c.netID(), nil, service.Page{Limit: 30})
	if perr != nil || rerr != nil {
		d.Err = messages.Text("home.activity_unavailable")
	}
	if act, aerr := s.memberActivity(r.Context(), c, s.opts.Clock.Now()); aerr != nil {
		d.Err = messages.Text("home.activity_unavailable")
	} else {
		d.Activity = act
	}
	d.Onboard = c.onboarding(d.Activity)
	n := c.memberNames()
	for _, t := range pending {
		row := c.row(t, n)
		if row.Needs {
			d.Needs = append(d.Needs, row)
		} else {
			d.Outgoing = append(d.Outgoing, row)
		}
	}
	for _, t := range recent {
		row := c.row(t, n)
		if !row.Needs && !row.Pending && len(d.Recent) < 5 {
			d.Recent = append(d.Recent, row)
		}
	}
	s.render(w, r, c, "dashboard", 200, &page{Title: messages.Text("navigation.home"), D: d, Warn: c.limitNotice()})
}

type historyData struct {
	Pending, Done []txRow
	Filter        string
	Next          string
	Statuses      []string
	HistBal       histBalanceVM // UX-061 lookup; only queried when ?at= is present
}

func (s *server) history(w http.ResponseWriter, r *http.Request, c *rc) {
	const pageSize = 50
	f := r.URL.Query().Get("status")
	var st []domain.TxStatus
	for _, x := range domain.AllTxStatuses {
		if string(x) == f && x != domain.TxAccepted {
			st = []domain.TxStatus{x}
		}
	}
	txs, err := s.svc.ListTransactions(r.Context(), c.actor, c.netID(), st, service.Page{AfterID: r.URL.Query().Get("after"), Limit: pageSize + 1})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	hb, err := buildHistBalanceVM(r.Context(), r.URL.Query().Get("at"), s.opts.Clock.Now(), s.svc, c.actor, c.netID(), c.Net.Policy.CurrencyName)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if _, asked := r.URL.Query()["at"]; asked && hb.Raw == "" {
		hb.FieldError = histBalanceReason(histbal.ReasonMissing) // submitted blank: say so rather than show the bare form
	}
	n := c.memberNames()
	h := &historyData{Filter: f, HistBal: hb}
	if len(txs) > pageSize {
		h.Next = txs[pageSize-1].ID
		txs = txs[:pageSize]
	}
	for _, t := range txs {
		row := c.row(t, n)
		if row.Pending {
			h.Pending = append(h.Pending, row)
		} else {
			row.ReversedBy = n.reversedBy(t, c.Net.Policy.CurrencyName, c.Net.Policy.Decimals) // UX-017
			h.Done = append(h.Done, row)
		}
	}
	s.render(w, r, c, "history", 200, &page{Title: messages.Text("trade.history.title"), D: h, V: map[string]string{"status": f}})
}

// activeMembers returns every active member, paging through the directory without a cap.
func (c *rc) activeMembers() ([]service.DirectoryEntry, error) {
	var out []service.DirectoryEntry
	after := ""
	for {
		pg, err := c.s.svc.ListDirectoryPage(c.ctx, c.actor, c.netID(), service.MemberPageQuery{AfterID: after, Limit: 500})
		if err != nil {
			return nil, err
		}
		out = append(out, pg.Entries...)
		if !pg.HasNext || len(pg.Entries) == 0 {
			return out, nil
		}
		after = pg.Entries[len(pg.Entries)-1].MemberID
	}
}

// activeOther returns the display name of an active member other than the caller. It reads
// one member, so it does not depend on any list.
func (c *rc) activeOther(id string) (string, bool) {
	if id == "" || id == c.Me.ID {
		return "", false
	}
	m, err := c.s.svc.GetMember(c.ctx, c.actor, c.netID(), id)
	if err != nil || m.Status != domain.MemberActive {
		return "", false
	}
	return m.DisplayName, true
}

type dirData struct {
	Entries []service.DirectoryEntry
	Q       string
	Pages   pageNav
}

func (s *server) directory(w http.ResponseWriter, r *http.Request, c *rc) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	total, err := s.svc.CountDirectory(r.Context(), c.actor, c.netID(), q)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	mq := service.MemberPageQuery{Name: q, Limit: perPage}
	cur := r.URL.Query()
	paged := false
	switch {
	case cur.Get("after") != "":
		mq.AfterID, paged = cur.Get("after"), true
	case cur.Get("before") != "":
		mq.BeforeID, paged = cur.Get("before"), true
	}
	pg, err := s.svc.ListDirectoryPage(r.Context(), c.actor, c.netID(), mq)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	base := c.base() + "/directory?" + url.Values{"q": {q}}.Encode()
	d := &dirData{Entries: pg.Entries, Q: q, Pages: pageNav{Total: total}}
	if paged {
		d.Pages.First = base
	}
	if n := len(pg.Entries); n > 0 {
		if pg.HasPrev {
			d.Pages.Prev = base + "&before=" + url.QueryEscape(pg.Entries[0].MemberID)
		}
		if pg.HasNext {
			d.Pages.Next = base + "&after=" + url.QueryEscape(pg.Entries[n-1].MemberID)
		}
	}
	s.render(w, r, c, "directory", 200, &page{Title: messages.Text("directory.title"), D: d, V: map[string]string{"q": q}})
}

type profileData struct {
	ID, Name string
	Listings []*domain.Listing
	Self     bool
}

func (s *server) profile(w http.ResponseWriter, r *http.Request, c *rc) {
	id := r.PathValue("id")
	name, ok := c.activeOther(id)
	if id == c.Me.ID {
		name, ok = c.Me.DisplayName, true
	}
	if !ok {
		s.fail(w, r, domain.NotFound("member"))
		return
	}
	ls, err := s.svc.ListListings(r.Context(), c.actor, c.netID(), service.ListingQuery{MemberID: id, Page: service.Page{Limit: 100}})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, c, "profile", 200, &page{Title: name, D: &profileData{ID: id, Name: name, Listings: ls, Self: id == c.Me.ID}})
}

type listingsData struct {
	Items     []listingRow
	Mine      bool
	HasFilter bool
	Next      string
}

type listingRow struct {
	*domain.Listing
	Owner    string
	Price    string
	Own      bool
	Archived bool
}

func (s *server) listings(w http.ResponseWriter, r *http.Request, c *rc) {
	const pageSize = 50
	q := r.URL.Query()
	in := service.ListingQuery{Type: domain.ListingType(q.Get("type")), Query: strings.TrimSpace(q.Get("q")),
		Page: service.Page{AfterID: q.Get("after"), Limit: pageSize + 1}}
	mine := q.Get("mine") == "1"
	var statusFilter domain.ListingStatus
	var errs []fieldErr
	if mine {
		in.MemberID = c.Me.ID
		switch domain.ListingStatus(q.Get("status")) {
		case domain.ListingActive, domain.ListingPaused, domain.ListingArchived:
			statusFilter = domain.ListingStatus(q.Get("status"))
		}
	} else {
		in.MinPrice, in.MaxPrice, errs = listingPriceBounds(q.Get("min_price"), q.Get("max_price"), c.Net.Policy.Decimals)
	}
	var ls []*domain.Listing
	var err error
	if mine && statusFilter != "" {
		const batchSize = 100
		const maxBatches = 50
		after := q.Get("after")
		for round := 0; round < maxBatches && len(ls) <= pageSize; round++ {
			batchQuery := in
			batchQuery.Page = service.Page{AfterID: after, Limit: batchSize}
			batch, berr := s.svc.ListListings(r.Context(), c.actor, c.netID(), batchQuery)
			if berr != nil {
				err = berr
				break
			}
			for _, l := range batch {
				after = l.ID
				if l.Status == statusFilter {
					ls = append(ls, l)
					if len(ls) > pageSize {
						break
					}
				}
			}
			if len(batch) < batchSize {
				break
			}
		}
	} else {
		ls, err = s.svc.ListListings(r.Context(), c.actor, c.netID(), in)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	n := c.memberNames()
	d := &listingsData{
		Mine:      mine,
		HasFilter: in.Type != "" || in.Query != "" || statusFilter != "" || in.MinPrice != nil || in.MaxPrice != nil,
	}
	if len(ls) > pageSize {
		// Preserve the selected view across every page. In particular, mine
		// uses the same value as the request parser, and query text is encoded
		// once before html/template escapes the complete link.
		next := url.Values{"after": {ls[pageSize-1].ID}}
		if mine {
			next.Set("mine", "1")
		}
		if in.Type != "" {
			next.Set("type", string(in.Type))
		}
		if statusFilter != "" {
			next.Set("status", string(statusFilter))
		}
		if in.Query != "" {
			next.Set("q", in.Query)
		}
		// Only validated bounds travel on, in canonical form, so a continuation
		// shows exactly the rows the first page filtered.
		if in.MinPrice != nil {
			next.Set("min_price", domain.FormatAmount(*in.MinPrice, c.Net.Policy.Decimals))
		}
		if in.MaxPrice != nil {
			next.Set("max_price", domain.FormatAmount(*in.MaxPrice, c.Net.Policy.Decimals))
		}
		d.Next = c.base() + "/listings?" + next.Encode()
		ls = ls[:pageSize]
	}
	for _, l := range ls {
		row := listingRow{Listing: l, Owner: n.of(l.MemberID), Own: l.MemberID == c.Me.ID, Archived: l.Status == domain.ListingArchived}
		if l.Price != nil {
			row.Price = domain.FormatAmount(*l.Price, c.Net.Policy.Decimals)
		}
		d.Items = append(d.Items, row)
	}
	s.render(w, r, c, "listings", 200, &page{Title: messages.Text("listing.title"), D: d, Errors: errs,
		V: map[string]string{"type": q.Get("type"), "status": string(statusFilter), "q": in.Query,
			"min_price": strings.TrimSpace(q.Get("min_price")), "max_price": strings.TrimSpace(q.Get("max_price"))}})
}

// listingPriceBounds parses the optional price limits of the listings filter
// (minor units, inclusive). A blank limit is open. A malformed or inverted pair
// is refused with a field message and filters nothing, so a typo never hides
// listings silently. Reads only; no ledger or policy rule is involved.
func listingPriceBounds(minRaw, maxRaw string, decimals int) (lo, hi *int64, errs []fieldErr) {
	parse := func(field, raw string) *int64 {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return nil
		}
		v, err := domain.ParseAmount(raw, decimals)
		if err != nil {
			errs = append(errs, fieldErr{field, messages.Text("listing.filter_price_invalid", decimals, domain.FormatAmount(1, decimals))})
			return nil
		}
		return &v
	}
	lo, hi = parse("min_price", minRaw), parse("max_price", maxRaw)
	if len(errs) == 0 && lo != nil && hi != nil && *lo > *hi {
		return nil, nil, []fieldErr{{"max_price", messages.Text("listing.filter_price_order")}}
	}
	if len(errs) > 0 {
		return nil, nil, errs
	}
	return lo, hi, nil
}

func (s *server) listingForm(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isActive() {
		s.fail(w, r, domain.Forbidden("only active members can create listings"))
		return
	}
	s.render(w, r, c, "listing_form", 200, &page{Title: messages.Text("listing.new"), V: map[string]string{"type": "offer"}})
}

func (s *server) listingCreate(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isActive() {
		s.fail(w, r, domain.Forbidden("only active members can create listings"))
		return
	}
	v := formValues(r)
	p := &page{Title: messages.Text("listing.new"), V: v}
	in := service.ListingInput{Type: domain.ListingType(v["type"]), Title: v["title"], Description: v["description"],
		IdempotencyKey: idemKey(r)}
	if strings.TrimSpace(v["price"]) != "" {
		pr, err := domain.ParseAmount(v["price"], c.Net.Policy.Decimals)
		if err != nil || pr <= 0 {
			p.Errors = []fieldErr{{"price", priceHelp(c)}}
			p.Summary = messages.Text("listing.invalid")
			s.render(w, r, c, "listing_form", 422, p)
			return
		}
		in.Price = &pr
	}
	if _, err := s.svc.CreateListing(r.Context(), c.actor, c.netID(), in); err != nil {
		s.formFail(w, r, c, "listing_form", p, err)
		return
	}
	s.setFlash(w, r, messages.Text("listing.published"))
	http.Redirect(w, r, c.base()+"/listings?mine=1", http.StatusSeeOther)
}

func priceHelp(c *rc) string {
	return messages.Text("listing.price_help", c.Net.Policy.Decimals, domain.FormatAmount(1250, c.Net.Policy.Decimals))
}

// formFail re-renders a form with the refusal, or falls back to a page error.
func (s *server) formFail(w http.ResponseWriter, r *http.Request, c *rc, tmpl string, p *page, err error) {
	sum, fe, ok := c.refuse(err)
	if !ok {
		s.fail(w, r, err)
		return
	}
	p.Summary, p.Errors = sum, append(p.Errors, fe...)
	st := http.StatusUnprocessableEntity
	if domain.CodeOf(err) == domain.CodeInvalidState || domain.CodeOf(err) == domain.CodeBlocked {
		st = http.StatusConflict
	}
	s.render(w, r, c, tmpl, st, p)
}

func (c *rc) myListing(id string) (*domain.Listing, error) {
	l, err := c.s.svc.GetListing(c.ctx, c.actor, c.netID(), id) // by id: no page cap can hide an old listing (A3-08)
	if err != nil {
		return nil, err
	}
	if l.MemberID != c.Me.ID {
		return nil, domain.NotFound("listing")
	}
	return l, nil
}

func (s *server) listingEditForm(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isActive() {
		s.fail(w, r, domain.Forbidden("only active members can edit listings"))
		return
	}
	l, err := c.myListing(r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := map[string]string{
		"type":        string(l.Type),
		"title":       l.Title,
		"description": l.Description,
		"status":      string(l.Status),
		"rev":         service.ListingRevision(l),
	}
	if l.Status == domain.ListingArchived {
		v["archived"] = "1"
	}
	if l.Price != nil {
		v["price"] = domain.FormatAmount(*l.Price, c.Net.Policy.Decimals)
	}
	s.render(w, r, c, "listing_edit", 200, &page{Title: messages.Text("listing.edit_title"), V: v, D: l.ID})
}

func (s *server) listingEdit(w http.ResponseWriter, r *http.Request, c *rc) {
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
	v := formValues(r)
	// Kind is immutable and omitted from the edit form. Never redisplay a
	// missing or forged request value when another field needs correction.
	v["type"] = string(l.Type)
	p := &page{Title: messages.Text("listing.edit_title"), V: v, D: id}
	st := domain.ListingStatus(v["status"])
	title, desc := v["title"], v["description"]
	up := service.ListingUpdate{
		ListingID:        id,
		Title:            &title,
		Description:      &desc,
		Status:           &st,
		ExpectedRevision: strings.TrimSpace(v["rev"]),
	}
	if strings.TrimSpace(v["price"]) == "" {
		up.ClearPrice = true
	} else {
		pr, err := domain.ParseAmount(v["price"], c.Net.Policy.Decimals)
		if err != nil || pr <= 0 {
			p.Errors = []fieldErr{{"price", priceHelp(c)}}
			p.Summary = messages.Text("listing.invalid")
			s.render(w, r, c, "listing_edit", 422, p)
			return
		}
		up.Price = &pr
	}
	if _, err := s.svc.UpdateListing(r.Context(), c.actor, c.netID(), up); err != nil {
		if isListingChanged(err) {
			if cur, curErr := c.myListing(id); curErr == nil && cur.Status == domain.ListingArchived {
				v["archived"] = "1"
			}
			p.Summary = messages.Text("listing.status_action_conflict")
			s.render(w, r, c, "listing_edit", http.StatusConflict, p)
			return
		}
		if cur, curErr := c.myListing(id); curErr == nil && cur.Status == domain.ListingArchived {
			v["archived"] = "1"
		}
		s.formFail(w, r, c, "listing_edit", p, err)
		return
	}
	s.setFlash(w, r, messages.Text("listing.saved"))
	http.Redirect(w, r, c.base()+"/listings?mine=1", http.StatusSeeOther)
}
